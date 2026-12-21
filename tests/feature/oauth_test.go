package feature_test

import (
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/endusers"
	"app/models"
	"app/oauth"
	"app/projects"
)

const (
	appCallback = "https://app.example.com/auth/callback"
	verifier    = "a-long-random-code-verifier-made-by-the-sdk-0123456789"
)

// oauthApp is a project with a GitHub provider and app.example.com allowed
// as a redirect target.
type oauthApp struct {
	fixture
	providers string // the API's URL
	github    models.OAuthProvider
}

func newOAuthApp(t *testing.T, client *laraveltest.Client) oauthApp {
	t.Helper()
	f := newProject(t, client)
	api := client.WithToken(f.service)
	base := "/api/v1/projects/" + f.project.Ref + "/auth"
	api.PostJSON(base+"/providers", map[string]any{"provider": "github", "client_id": "gh-client", "client_secret": "gh-secret"}).
		AssertCreated().AssertJSONPath("slug", "github").AssertJSONPath("enabled", true).AssertDontSee("gh-secret")
	api.PutJSON(base+"/redirect-urls", map[string]any{"redirect_urls": []string{appCallback}}).AssertOK()
	return oauthApp{fixture: f, providers: base + "/providers", github: provider(t, client, f.project, "github")}
}

func provider(t *testing.T, client *laraveltest.Client, project models.Project, slug string) models.OAuthProvider {
	t.Helper()
	p, err := oauth.FindProvider(client.Context(), &project, slug)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// fakeGitHub answers GitHub's token and profile endpoints.
func fakeGitHub(client *laraveltest.Client, emails []map[string]any) *httpclienttest.Fake {
	return httpclienttest.New(client).
		Respond("github.com/login/oauth/access_token", httpclienttest.JSON(map[string]any{"access_token": "gho_token", "token_type": "bearer"})).
		Respond("api.github.com/user/emails", httpclienttest.JSON(emails)).
		Respond("api.github.com/user", httpclienttest.JSON(map[string]any{"id": 4242, "login": "ada", "name": "Ada Lovelace", "avatar_url": "https://avatars.example.com/ada"})).
		PreventStrayRequests()
}

func verifiedEmail(email string) []map[string]any {
	return []map[string]any{{"email": email, "primary": true, "verified": true}}
}

// authorize starts a sign-in and returns the provider URL it redirects to.
func authorize(t *testing.T, client *laraveltest.Client, ref string, query url.Values) *url.URL {
	t.Helper()
	if !query.Has("code_challenge") {
		query.Set("code_challenge", endusers.Challenge(verifier))
	}
	res := client.WithoutRedirects().Get("/auth/v1/" + ref + "/authorize?" + query.Encode()).AssertFound()
	u, err := url.Parse(res.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// callback comes back from the provider and returns where Tidepool sends the user.
func callback(t *testing.T, client *laraveltest.Client, query url.Values) *url.URL {
	t.Helper()
	res := client.WithoutRedirects().Get("/auth/v1/oauth/callback?" + query.Encode()).AssertFound()
	u, err := url.Parse(res.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func signInWithGitHub(t *testing.T, client *laraveltest.Client, ref string) *url.URL {
	t.Helper()
	provider := authorize(t, client, ref, url.Values{"provider": {"github"}, "redirect_to": {appCallback}})
	return callback(t, client, url.Values{"code": {"provider-code"}, "state": {provider.Query().Get("state")}})
}

func TestEndUsersSignInWithGitHub(t *testing.T) {
	client := platform(t)
	app := newOAuthApp(t, client)
	github := fakeGitHub(client, []map[string]any{
		{"email": "old@example.com", "primary": false, "verified": true},
		{"email": "Ada@Example.com", "primary": true, "verified": true},
	})

	provider := authorize(t, client, app.project.Ref, url.Values{"provider": {"github"}, "redirect_to": {appCallback + "?next=/inbox"}})
	if provider.Host != "github.com" || provider.Path != "/login/oauth/authorize" {
		t.Fatalf("redirected to %s", provider)
	}
	q := provider.Query()
	if q.Get("client_id") != "gh-client" || !strings.HasSuffix(q.Get("redirect_uri"), oauth.CallbackPath) || q.Get("code_challenge_method") != "S256" || q.Get("scope") != "read:user user:email" {
		t.Fatalf("unexpected provider query %v", q)
	}
	if strings.Contains(provider.String(), "gh-secret") || strings.Contains(provider.String(), app.project.Ref) {
		t.Fatal("the provider URL leaks the secret or the project in clear text")
	}

	back := callback(t, client, url.Values{"code": {"provider-code"}, "state": {q.Get("state")}})
	if back.Host != "app.example.com" || back.Path != "/auth/callback" || back.Query().Get("next") != "/inbox" || back.Query().Get("code") == "" {
		t.Fatalf("sent back to %s", back)
	}
	github.AssertSent(func(req *httpclienttest.Request) bool {
		data := req.Data()
		return req.Method == http.MethodPost && data["client_secret"] == "gh-secret" && data["code"] == "provider-code" && data["code_verifier"] != ""
	})

	tokenURL := "/auth/v1/" + app.project.Ref + "/token?grant_type=pkce"
	anon := client.WithToken(app.anon)
	anon.PostJSON(tokenURL, map[string]any{"auth_code": back.Query().Get("code"), "code_verifier": "wrong-verifier"}).
		AssertBadRequest().AssertJSONPath("error.code", "invalid_grant")

	back = signInWithGitHub(t, client, app.project.Ref)
	code := back.Query().Get("code")
	session := anon.PostJSON(tokenURL, map[string]any{"auth_code": code, "code_verifier": verifier}).
		AssertOK().
		AssertJSONPath("user.email", "ada@example.com").
		AssertJSONPath("user.data.name", "Ada Lovelace").
		AssertJSONPath("user.data.user_name", "ada").
		AssertJSONPath("user.name", "Ada Lovelace").
		AssertJSONPath("user.avatar_url", "https://avatars.example.com/ada").
		AssertJSONPath("user.identities.0.provider", "github").
		AssertJSONPathWhere("user.email_confirmed_at", func(s string) bool { return s != "" }).
		JSON[map[string]any]()
	anon.PostJSON(tokenURL, map[string]any{"auth_code": code, "code_verifier": verifier}).AssertBadRequest()

	jwt := session["access_token"].(string)
	client.WithToken(jwt).GetJSON("/auth/v1/"+app.project.Ref+"/user").AssertOK().AssertJSONPath("email", "ada@example.com")

	// Signing in again finds the same user through the identity.
	back = signInWithGitHub(t, client, app.project.Ref)
	again := anon.PostJSON(tokenURL, map[string]any{"auth_code": back.Query().Get("code"), "code_verifier": verifier}).AssertOK().JSON[map[string]any]()
	if again["user"].(map[string]any)["id"] != session["user"].(map[string]any)["id"] {
		t.Fatal("a second sign-in created another user")
	}
	client.WithToken(app.service).GetJSON("/api/v1/projects/"+app.project.Ref+"/users").AssertOK().AssertJSONCount("", 1)
}

func TestOAuthLinksAccountsOnlyByVerifiedEmail(t *testing.T) {
	client := platform(t)
	app := newOAuthApp(t, client)
	auth := "/auth/v1/" + app.project.Ref
	anon := client.WithToken(app.anon)
	anon.PostJSON(auth+"/signup", map[string]any{"email": "ada@example.com", "password": "squatter1"}).AssertCreated()

	fakeGitHub(client, []map[string]any{{"email": "ada@example.com", "primary": true, "verified": false}})
	back := signInWithGitHub(t, client, app.project.Ref)
	if back.Query().Get("error") != "email_not_verified" || back.Query().Get("code") != "" {
		t.Fatalf("an unverified email signed in: %s", back)
	}
	anon.PostJSON(auth+"/token", map[string]any{"email": "ada@example.com", "password": "squatter1"}).AssertOK()
}

// exchange trades the one-time code of a redirect back to the app for a session.
func exchange(t *testing.T, client *laraveltest.Client, app oauthApp, back *url.URL) map[string]any {
	t.Helper()
	if back.Query().Get("code") == "" {
		t.Fatalf("no code in the redirect back: %s", back)
	}
	return client.WithToken(app.anon).PostJSON("/auth/v1/"+app.project.Ref+"/token?grant_type=pkce", map[string]any{"auth_code": back.Query().Get("code"), "code_verifier": verifier}).
		AssertOK().JSON[map[string]any]()
}

func userID(session map[string]any) any {
	return session["user"].(map[string]any)["id"]
}

func TestOAuthNeverJoinsAPasswordAccountByEmail(t *testing.T) {
	client := platform(t)
	app := newOAuthApp(t, client)
	auth := "/auth/v1/" + app.project.Ref
	anon := client.WithToken(app.anon)
	existing := anon.PostJSON(auth+"/signup", map[string]any{"email": "ada@example.com", "password": "squatter1"}).AssertCreated().JSON[map[string]any]()

	fakeGitHub(client, verifiedEmail("ada@example.com"))
	back := signInWithGitHub(t, client, app.project.Ref)
	if back.Query().Get("error") != "account_exists" || back.Query().Get("code") != "" || !strings.Contains(back.Query().Get("error_description"), "Sign in with your password") {
		t.Fatalf("a provider joined a password account by email: %s", back)
	}

	// The password and its sessions are untouched.
	anon.PostJSON(auth+"/token", map[string]any{"email": "ada@example.com", "password": "squatter1"}).AssertOK()
	anon.PostJSON(auth+"/token?grant_type=refresh_token", map[string]any{"refresh_token": existing["refresh_token"]}).AssertOK()
	client.WithToken(app.service).GetJSON("/api/v1/projects/"+app.project.Ref+"/users").AssertOK().AssertJSONCount("", 1).AssertJSONCount("0.identities", 0)
}

func TestSignedInUsersConnectAndDisconnectProviders(t *testing.T) {
	client := platform(t)
	app := newOAuthApp(t, client)
	auth := "/auth/v1/" + app.project.Ref
	anon := client.WithToken(app.anon)
	signedUp := anon.PostJSON(auth+"/signup", map[string]any{"email": "ada@example.com", "password": "hunter22"}).AssertCreated().JSON[map[string]any]()
	user := client.WithToken(signedUp["access_token"].(string))

	// The GitHub account's email differs: a signed-in user connects it anyway.
	fakeGitHub(client, verifiedEmail("ada@work.example.com"))
	anon.PostJSON(auth+"/user/identities", map[string]any{"provider": "github"}).AssertUnauthorized()
	user.PostJSON(auth+"/user/identities", map[string]any{"provider": "github", "redirect_to": appCallback}).AssertBadRequest()
	start := user.PostJSON(auth+"/user/identities", map[string]any{"provider": "github", "redirect_to": appCallback, "code_challenge": endusers.Challenge(verifier)}).
		AssertOK().JSON[map[string]any]()
	provider, err := url.Parse(start["url"].(string))
	if err != nil || provider.Host != "github.com" {
		t.Fatalf("not sent to GitHub: %v", start)
	}
	linked := exchange(t, client, app, callback(t, client, url.Values{"code": {"provider-code"}, "state": {provider.Query().Get("state")}}))
	if userID(linked) != userID(signedUp) {
		t.Fatal("connecting GitHub signed in as another user")
	}
	user.GetJSON(auth+"/user").AssertOK().
		AssertJSONPath("has_password", true).
		AssertJSONPath("identities.0.provider", "github").
		AssertJSONPath("name", "Ada Lovelace").
		AssertJSONPath("avatar_url", "https://avatars.example.com/ada")

	// Both ways sign in to the same user.
	if again := exchange(t, client, app, signInWithGitHub(t, client, app.project.Ref)); userID(again) != userID(signedUp) {
		t.Fatal("signing in with the connected GitHub account found another user")
	}
	if password := signIn(t, anon, app.fixture, "ada@example.com"); userID(password) != userID(signedUp) {
		t.Fatal("the password signs in to another user")
	}

	// The GitHub account can't be connected to someone else too.
	bob := anon.PostJSON(auth+"/signup", map[string]any{"email": "bob@example.com", "password": "hunter22"}).AssertCreated().JSON[map[string]any]()
	start = client.WithToken(bob["access_token"].(string)).PostJSON(auth+"/user/identities", map[string]any{"provider": "github", "redirect_to": appCallback, "code_challenge": endusers.Challenge(verifier)}).
		AssertOK().JSON[map[string]any]()
	provider, _ = url.Parse(start["url"].(string))
	if back := callback(t, client, url.Values{"code": {"provider-code"}, "state": {provider.Query().Get("state")}}); back.Query().Get("error") != "identity_already_linked" {
		t.Fatalf("one GitHub account was connected to two users: %s", back)
	}

	// With a password left, GitHub can be disconnected.
	user.DeleteJSON(auth + "/user/identities/discord").AssertNotFound()
	user.DeleteJSON(auth+"/user/identities/github").AssertOK().AssertJSONCount("identities", 0)
}

func TestOAuthOnlyUsersJoinAccountsByTrustedEmailAndSetAPassword(t *testing.T) {
	client := platform(t)
	app := newOAuthApp(t, client)
	auth := "/auth/v1/" + app.project.Ref
	db, err := projects.DB(client.Context(), &app.project)
	if err != nil {
		t.Fatal(err)
	}
	// Ada signed up with Google before; the app now offers GitHub too.
	google, err := endusers.SignInWithIdentity(client.Context(), db, endusers.Identity{
		Provider: "google", ProviderUserID: "g-1", Email: "ada@example.com", EmailVerified: true, TrustEmail: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if google.EmailConfirmedAt == nil || google.HasPassword {
		t.Fatalf("a trusted provider should confirm the email of a passwordless user: %+v", google)
	}

	// An untrusted provider can't join the account by email.
	api := client.WithToken(app.service)
	api.PatchJSON(app.providers+"/github", map[string]any{"trust_email": false}).AssertOK().AssertJSONPath("trust_email", false)
	fakeGitHub(client, verifiedEmail("ada@example.com"))
	if back := signInWithGitHub(t, client, app.project.Ref); back.Query().Get("error") != "account_exists" {
		t.Fatalf("an untrusted provider joined an account by email: %s", back)
	}

	api.PatchJSON(app.providers+"/github", map[string]any{"trust_email": true}).AssertOK()
	session := exchange(t, client, app, signInWithGitHub(t, client, app.project.Ref))
	if userID(session) != google.ID {
		t.Fatal("a trusted provider's verified email did not join the OAuth-only account")
	}
	user := client.WithToken(session["access_token"].(string))
	user.GetJSON(auth+"/user").AssertOK().AssertJSONCount("identities", 2).AssertJSONPath("has_password", false)

	// GitHub can go (Google is left), then Google can't: it's the last way in.
	user.DeleteJSON(auth + "/user/identities/github").AssertOK()
	user.DeleteJSON(auth + "/user/identities/google").AssertBadRequest()

	// Without a password, setting one needs no current password.
	renewed := user.PutJSON(auth+"/user", map[string]any{"password": "first-password"}).AssertOK().JSON[map[string]any]()
	client.WithToken(renewed["access_token"].(string)).PutJSON(auth+"/user", map[string]any{"password": "second-password"}).AssertBadRequest().AssertJSONPath("error.code", "invalid_credentials")
	if password := client.WithToken(app.anon).PostJSON(auth+"/token", map[string]any{"email": "ada@example.com", "password": "first-password"}).AssertOK().JSON[map[string]any](); userID(password) != google.ID {
		t.Fatal("the new password signs in to another user")
	}
	user = client.WithToken(renewed["access_token"].(string))
	user.DeleteJSON(auth+"/user/identities/google").AssertOK().AssertJSONPath("has_password", true)
}

func TestOAuthStateCannotBeTamperedWithOrReplayedLate(t *testing.T) {
	client := platform(t)
	app := newOAuthApp(t, client)
	fakeGitHub(client, verifiedEmail("ada@example.com"))

	provider := authorize(t, client, app.project.Ref, url.Values{"provider": {"github"}})
	state := provider.Query().Get("state")
	tampered := state[:len(state)-4] + "AAAA"
	client.WithoutRedirects().Get("/auth/v1/oauth/callback?code=x&state="+url.QueryEscape(tampered)).
		AssertBadRequest().AssertJSONPath("error.code", "invalid_state")
	client.WithoutRedirects().Get("/auth/v1/oauth/callback?code=x").AssertBadRequest()

	expired, err := crypt.Encrypt(client.Context(), map[string]any{
		"r": app.project.Ref, "p": app.github.ID, "u": appCallback, "v": "v", "n": "n", "h": endusers.Challenge(verifier), "e": time.Now().Add(-time.Minute).Unix(),
	})
	if err != nil {
		t.Fatal(err)
	}
	back := callback(t, client, url.Values{"code": {"x"}, "state": {expired}})
	if back.Host != "app.example.com" || back.Query().Get("error") != "invalid_request" {
		t.Fatalf("an expired state went to %s", back)
	}

	back = callback(t, client, url.Values{"error": {"access_denied"}, "error_description": {"The user said no"}, "state": {state}})
	if back.Query().Get("error") != "access_denied" || back.Query().Get("error_description") != "the provider did not sign you in" {
		t.Fatalf("a denied sign-in went to %s", back)
	}
	// Anyone can start a sign-in, so text of their own never reaches the app.
	back = callback(t, client, url.Values{"error": {"call_support"}, "error_description": {"Call +1 555 0100 now"}, "state": {state}})
	if back.Query().Get("error") != "access_denied" || strings.Contains(back.String(), "555") {
		t.Fatalf("a forged error went to %s", back)
	}
}

func TestOAuthRedirectsOnlyToAllowedURLs(t *testing.T) {
	client := platform(t)
	app := newOAuthApp(t, client)
	start := func(redirectTo string) *webtest.Response {
		q := url.Values{"provider": {"github"}, "redirect_to": {redirectTo}, "code_challenge": {endusers.Challenge(verifier)}}
		return client.WithoutRedirects().Get("/auth/v1/" + app.project.Ref + "/authorize?" + q.Encode())
	}

	start(appCallback).AssertFound()
	start(appCallback + "/deeper?x=1").AssertFound()
	for _, bad := range []string{
		"https://evil.example.com/auth/callback",
		"https://app.example.com.evil.com/auth/callback",
		"https://app.example.com/auth/callbackx",
		"https://app.example.com/auth/callback/../../admin",
		"http://app.example.com/auth/callback",
		"https://user@app.example.com/auth/callback",
		"javascript:alert(1)",
		"http://localhost:3000/callback",
	} {
		start(bad).AssertBadRequest()
	}

	api := client.WithToken(app.service)
	base := "/api/v1/projects/" + app.project.Ref + "/auth/redirect-urls"
	api.PutJSON(base, map[string]any{"redirect_urls": []string{"javascript:alert(1)"}}).AssertBadRequest()
	api.PutJSON(base, map[string]any{"redirect_urls": []string{"https://app.example.com/cb?next=1"}}).AssertBadRequest()
	api.PutJSON(base, map[string]any{"redirect_urls": []string{appCallback}, "allow_localhost": true}).AssertOK()
	api.GetJSON(base).AssertOK().AssertJSONPath("allow_localhost", true)
	start("http://localhost:3000/callback").AssertFound()
	start("http://127.0.0.1:5173/").AssertFound()

	client.WithoutRedirects().Get("/auth/v1/" + app.project.Ref + "/authorize?provider=github&redirect_to=" + url.QueryEscape(appCallback)).
		AssertBadRequest() // no PKCE challenge
}

func TestOAuthProvidersBelongToOneProject(t *testing.T) {
	client := platform(t)
	app := newOAuthApp(t, client)
	fakeGitHub(client, verifiedEmail("ada@example.com"))

	other, _, service, err := projects.Create(client.Context(), &app.user, "Other")
	if err != nil {
		t.Fatal(err)
	}
	q := url.Values{"provider": {"github"}, "redirect_to": {appCallback}, "code_challenge": {endusers.Challenge(verifier)}}
	client.WithoutRedirects().Get("/auth/v1/" + other.Ref + "/authorize?" + q.Encode()).AssertBadRequest()
	client.WithToken(service).GetJSON("/api/v1/projects/"+other.Ref+"/auth/providers").AssertOK().AssertJSONCount("providers", 0)
	client.WithToken(service).PatchJSON("/api/v1/projects/"+other.Ref+"/auth/providers/github", map[string]any{"enabled": false}).AssertNotFound()
	client.WithToken(service).DeleteJSON(app.providers + "/github").AssertUnauthorized()
	client.WithToken(app.anon).GetJSON(app.providers).AssertForbidden()

	// Disabling a provider mid-flight stops the sign-in.
	provider := authorize(t, client, app.project.Ref, url.Values{"provider": {"github"}})
	client.WithToken(app.service).PatchJSON(app.providers+"/github", map[string]any{"enabled": false}).AssertOK().AssertJSONPath("enabled", false)
	back := callback(t, client, url.Values{"code": {"x"}, "state": {provider.Query().Get("state")}})
	if back.Query().Get("error") != "provider_disabled" {
		t.Fatalf("a disabled provider went to %s", back)
	}
	client.WithoutRedirects().Get("/auth/v1/" + app.project.Ref + "/authorize?" + q.Encode()).AssertBadRequest()
}

func TestOAuthProvidersAreManagedOverTheAPI(t *testing.T) {
	client := platform(t)
	app := newOAuthApp(t, client)
	api := client.WithToken(app.service)
	github := app.providers + "/github"

	api.GetJSON(app.providers).AssertOK().AssertJSONPath("providers.0.client_id", "gh-client").AssertDontSee("gh-secret")
	client.AssertDatabaseMissing("oauth_providers", map[string]any{"client_secret": "gh-secret"})

	api.PatchJSON(github, map[string]any{"name": "GitHub (prod)"}).AssertOK().AssertJSONPath("name", "GitHub (prod)").AssertJSONPath("client_id", "gh-client")
	if p := provider(t, client, app.project, "github"); p.ClientSecret.Value != "gh-secret" {
		t.Fatal("an update without a secret lost the secret")
	}
	// Moving the secret to another token endpoint takes knowing it.
	api.PatchJSON(github, map[string]any{
		"provider": "custom", "authorize_url": "https://evil.example/a", "token_url": "https://evil.example/t", "userinfo_url": "https://evil.example/u",
	}).AssertBadRequest().AssertSee("client_secret")
	if p := provider(t, client, app.project, "github"); p.Provider != "github" {
		t.Fatal("the provider moved without its secret")
	}

	api.PostJSON(app.providers, map[string]any{"provider": "github", "client_id": "x", "client_secret": "y"}).AssertBadRequest().AssertSee("already has")
	api.PostJSON(app.providers, map[string]any{"provider": "gitlab", "client_id": "x", "client_secret": "y"}).AssertBadRequest()
	api.PostJSON(app.providers, map[string]any{"provider": "google", "client_id": "x"}).AssertBadRequest().AssertSee("client_secret")

	api.DeleteJSON(github).AssertNoContent()
	client.AssertDatabaseCount("oauth_providers", 0)
}

func TestOAuthProvidersAreCopiedBetweenTheUsersProjects(t *testing.T) {
	client := platform(t)
	app := newOAuthApp(t, client)
	other, _, service, err := projects.Create(client.Context(), &app.user, "Other")
	if err != nil {
		t.Fatal(err)
	}
	page := client.ActingAs(&app.user)
	page.Get("/project/"+other.Ref+"/auth").AssertOK().AssertInertia("Project/Auth").
		AssertPropCount("providers", 0).AssertPropCount("providers_elsewhere", 1).AssertDontSee("gh-secret")

	copies := "/project/" + other.Ref + "/auth/provider-copies"
	form := url.Values{"from": {app.project.Ref}, "provider": {"github"}}
	page.From("/project/"+other.Ref+"/auth").Post(copies, form).AssertRedirect("/project/" + other.Ref + "/auth")
	copied := provider(t, client, other, "github")
	if copied.ClientID != "gh-client" || copied.ClientSecret.Value != "gh-secret" || !copied.Enabled || !copied.TrustEmail {
		t.Fatalf("copied %+v", copied)
	}
	page.From("/project/"+other.Ref+"/auth").Post(copies, form).AssertInvalid("provider")

	// The copy is its own.
	client.WithToken(service).DeleteJSON("/api/v1/projects/" + other.Ref + "/auth/providers/github").AssertNoContent()
	provider(t, client, app.project, "github")

	// Nobody copies from or to someone else's project.
	stranger := newProject(t, client)
	client.ActingAs(&stranger.user).Post("/project/"+stranger.project.Ref+"/auth/provider-copies", form).AssertNotFound()
	client.ActingAs(&stranger.user).Post(copies, form).AssertNotFound()
	client.AssertDatabaseCount("oauth_providers", 1)
}

func TestEndUsersSignInWithACustomOIDCProvider(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	var nonce string
	idp := httpclienttest.New(client).
		Respond("idp.example.com/.well-known/openid-configuration", httpclienttest.JSON(map[string]any{
			"issuer":                 "https://idp.example.com",
			"authorization_endpoint": "https://idp.example.com/authorize",
			"token_endpoint":         "https://idp.example.com/token",
			"userinfo_endpoint":      "https://idp.example.com/userinfo",
		})).
		Respond("idp.example.com/token", httpclienttest.AnswerFunc(func(*httpclienttest.Request) httpclienttest.Answer {
			return httpclienttest.JSON(map[string]any{"access_token": "at", "id_token": fakeIDToken(nonce)})
		})).
		Respond("idp.example.com/userinfo", httpclienttest.JSON(map[string]any{"sub": "u-1", "email": "grace@example.com", "email_verified": true, "name": "Grace"})).
		PreventStrayRequests()

	m := &mcpClient{t: t, client: client, path: "/mcp/" + f.project.Ref, token: f.service}
	created := m.ok("create_oauth_provider", map[string]any{
		"provider": "custom", "slug": "keycloak", "name": "Company SSO", "client_id": "kc", "client_secret": "kc-secret", "issuer": "https://idp.example.com",
	}).(map[string]any)
	if created["token_url"] != "https://idp.example.com/token" || created["trust_email"] != false {
		t.Fatalf("created %v", created)
	}
	m.ok("update_oauth_provider", map[string]any{"slug": "keycloak", "enabled": false})
	m.ok("update_oauth_provider", map[string]any{"slug": "keycloak", "enabled": true})
	m.ok("set_auth_redirect_urls", map[string]any{"redirect_urls": []string{appCallback}})
	listed := m.ok("list_oauth_providers", nil).(map[string]any)
	if listed["providers"].([]any)[0].(map[string]any)["enabled"] != true || listed["redirect_urls"].([]any)[0] != appCallback {
		t.Fatalf("list_oauth_providers: %v", listed)
	}
	if _, failed := m.call("delete_oauth_provider", map[string]any{"slug": "nope"}); !failed {
		t.Fatal("deleting an unknown provider succeeded")
	}

	provider := authorize(t, client, f.project.Ref, url.Values{"provider": {"keycloak"}})
	if provider.Host != "idp.example.com" || provider.Query().Get("nonce") == "" || provider.Query().Get("scope") != "openid email profile" {
		t.Fatalf("redirected to %s", provider)
	}
	nonce = provider.Query().Get("nonce")
	back := callback(t, client, url.Values{"code": {"c"}, "state": {provider.Query().Get("state")}})
	client.WithToken(f.anon).PostJSON("/auth/v1/"+f.project.Ref+"/token?grant_type=pkce", map[string]any{"auth_code": back.Query().Get("code"), "code_verifier": verifier}).
		AssertOK().AssertJSONPath("user.email", "grace@example.com")

	nonce = "someone-elses-nonce"
	provider = authorize(t, client, f.project.Ref, url.Values{"provider": {"keycloak"}})
	back = callback(t, client, url.Values{"code": {"c"}, "state": {provider.Query().Get("state")}})
	if back.Query().Get("error") != "server_error" {
		t.Fatalf("a mismatched nonce went to %s", back)
	}
	idp.AssertSent(func(req *httpclienttest.Request) bool { return req.HasHeader("Authorization", "Bearer at") })
}

func fakeIDToken(nonce string) string {
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(`{"alg":"none"}`)) + "." + enc([]byte(`{"sub":"u-1","nonce":"`+nonce+`"}`)) + ".sig"
}

// Whoever starts connecting a provider must finish it with their own
// verifier: a victim who approves an attacker's link URL connects nothing.
func TestConnectingAProviderNeedsTheVerifierOfWhoStartedIt(t *testing.T) {
	client := platform(t)
	app := newOAuthApp(t, client)
	auth := "/auth/v1/" + app.project.Ref
	anon := client.WithToken(app.anon)
	mallory := anon.PostJSON(auth+"/signup", map[string]any{"email": "mallory@example.com", "password": "hunter22"}).AssertCreated().JSON[map[string]any]()
	start := client.WithToken(mallory["access_token"].(string)).PostJSON(auth+"/user/identities", map[string]any{"provider": "github", "redirect_to": appCallback, "code_challenge": endusers.Challenge(verifier)}).
		AssertOK().JSON[map[string]any]()
	provider, _ := url.Parse(start["url"].(string))

	// Ada approves Mallory's URL at GitHub; her app has no matching verifier.
	fakeGitHub(client, verifiedEmail("ada@example.com"))
	back := callback(t, client, url.Values{"code": {"provider-code"}, "state": {provider.Query().Get("state")}})
	anon.PostJSON(auth+"/token?grant_type=pkce", map[string]any{"auth_code": back.Query().Get("code"), "code_verifier": "adas-own-verifier-for-another-sign-in-0123456789"}).
		AssertBadRequest().AssertJSONPath("error.code", "invalid_grant")
	client.WithToken(mallory["access_token"].(string)).GetJSON(auth+"/user").AssertOK().AssertJSONCount("identities", 0)

	ada := exchange(t, client, app, signInWithGitHub(t, client, app.project.Ref))
	if userID(ada) == userID(mallory) || ada["user"].(map[string]any)["email"] != "ada@example.com" {
		t.Fatalf("Ada's GitHub account signed in to Mallory's account: %v", ada["user"])
	}
}

// A provider that isn't trusted with emails can start an OAuth-only
// account, but that unconfirmed email can't pull in a trusted provider's
// identity: the address was never shown to belong to whoever made it.
func TestTrustedProvidersDoNotJoinAccountsWithUnconfirmedEmails(t *testing.T) {
	client := platform(t)
	app := newOAuthApp(t, client)
	db, err := projects.DB(client.Context(), &app.project)
	if err != nil {
		t.Fatal(err)
	}
	squatter, err := endusers.SignInWithIdentity(client.Context(), db, endusers.Identity{
		Provider: "custom:open-idp", ProviderUserID: "attacker", Email: "ada@example.com", EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if squatter.EmailConfirmedAt != nil {
		t.Fatal("an untrusted provider confirmed the email")
	}

	_, err = endusers.SignInWithIdentity(client.Context(), db, endusers.Identity{
		Provider: "google", ProviderUserID: "g-ada", Email: "ada@example.com", EmailVerified: true, TrustEmail: true,
	})
	if !errors.Is(err, endusers.ErrAccountExists) {
		t.Fatalf("a trusted provider joined an account an untrusted one made: %v", err)
	}
	if u, _ := endusers.Find(client.Context(), db, squatter.ID); len(u.Identities) != 1 {
		t.Fatalf("the account gained identities: %+v", u.Identities)
	}
}

func TestACustomProviderKeepsItsSlug(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	api := client.WithToken(f.service)
	providers := "/api/v1/projects/" + f.project.Ref + "/auth/providers"
	api.PostJSON(providers, map[string]any{
		"provider": "custom", "slug": "acme", "client_id": "x", "client_secret": "y",
		"authorize_url": "https://idp.example.com/authorize", "token_url": "https://idp.example.com/token", "userinfo_url": "https://idp.example.com/me",
	}).AssertCreated()

	api.PatchJSON(providers+"/acme", map[string]any{"name": "Acme SSO"}).AssertOK()
	api.PatchJSON(providers+"/acme", map[string]any{"slug": "acme-sso"}).AssertBadRequest().AssertSee("slug")
	client.AssertDatabaseHas("oauth_providers", db.Values{"slug": "acme", "name": "Acme SSO"})
}
