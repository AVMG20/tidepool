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
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/endusers"
	"app/models"
	"app/projects"
)

const (
	appCallback = "https://app.example.com/auth/callback"
	verifier    = "a-long-random-code-verifier-made-by-the-sdk-0123456789"
)

// oauthApp is a project with a GitHub connection enabled and app.example.com
// allowed as a redirect target.
type oauthApp struct {
	fixture
	account    string
	connection map[string]any
}

func newOAuthApp(t *testing.T, client *laraveltest.Client) oauthApp {
	t.Helper()
	f := newProject(t, client)
	_, account, err := projects.CreateAccountToken(client.Context(), &f.user, projects.NewToken{Name: "agent"})
	if err != nil {
		t.Fatal(err)
	}
	conn := client.WithToken(account).PostJSON("/api/v1/oauth/connections", map[string]any{
		"provider": "github", "client_id": "gh-client", "client_secret": "gh-secret",
	}).AssertCreated().JSON[map[string]any]()

	api := client.WithToken(f.service)
	base := "/api/v1/projects/" + f.project.Ref + "/auth"
	api.PutJSON(base+"/providers/github", map[string]any{"enabled": true}).AssertOK().AssertJSONPath("enabled", true)
	api.PutJSON(base+"/redirect-urls", map[string]any{"redirect_urls": []string{appCallback}}).AssertOK()
	return oauthApp{fixture: f, account: account, connection: conn}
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
	if q.Get("client_id") != "gh-client" || q.Get("redirect_uri") != app.connection["callback_url"] || q.Get("code_challenge_method") != "S256" || q.Get("scope") != "read:user user:email" {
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

	// An untrusted connection can't join the account by email.
	connection := "/api/v1/oauth/connections/" + itoa(int64(app.connection["id"].(float64)))
	client.WithToken(app.account).PatchJSON(connection, map[string]any{"trust_email": false}).AssertOK().AssertJSONPath("trust_email", false)
	fakeGitHub(client, verifiedEmail("ada@example.com"))
	if back := signInWithGitHub(t, client, app.project.Ref); back.Query().Get("error") != "account_exists" {
		t.Fatalf("an untrusted provider joined an account by email: %s", back)
	}

	client.WithToken(app.account).PatchJSON(connection, map[string]any{"trust_email": true}).AssertOK()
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

	conn := int64(app.connection["id"].(float64))
	expired, err := crypt.Encrypt(client.Context(), map[string]any{
		"r": app.project.Ref, "c": conn, "u": appCallback, "v": "v", "n": "n", "h": endusers.Challenge(verifier), "e": time.Now().Add(-time.Minute).Unix(),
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

func TestOAuthProvidersAreEnabledPerProject(t *testing.T) {
	client := platform(t)
	app := newOAuthApp(t, client)
	fakeGitHub(client, verifiedEmail("ada@example.com"))

	other, _, service, err := projects.Create(client.Context(), &app.user, "Other")
	if err != nil {
		t.Fatal(err)
	}
	q := url.Values{"provider": {"github"}, "redirect_to": {appCallback}, "code_challenge": {endusers.Challenge(verifier)}}
	client.WithoutRedirects().Get("/auth/v1/" + other.Ref + "/authorize?" + q.Encode()).AssertBadRequest()

	stranger := newProject(t, client)
	client.WithToken(stranger.service).PutJSON("/api/v1/projects/"+stranger.project.Ref+"/auth/providers/github", map[string]any{"enabled": true}).AssertNotFound()
	client.WithToken(service).GetJSON("/api/v1/projects/"+other.Ref+"/auth/providers").AssertOK().
		AssertJSONPath("providers.0.slug", "github").AssertJSONPath("providers.0.enabled", false)
	client.WithToken(app.anon).GetJSON("/api/v1/projects/" + app.project.Ref + "/auth/providers").AssertForbidden()

	// Disabling a provider mid-flight stops the sign-in.
	provider := authorize(t, client, app.project.Ref, url.Values{"provider": {"github"}})
	client.WithToken(app.service).PutJSON("/api/v1/projects/"+app.project.Ref+"/auth/providers/github", map[string]any{"enabled": false}).AssertOK()
	back := callback(t, client, url.Values{"code": {"x"}, "state": {provider.Query().Get("state")}})
	if back.Query().Get("error") != "provider_disabled" {
		t.Fatalf("a disabled provider went to %s", back)
	}
}

func TestOAuthConnectionSecretsAreNeverShown(t *testing.T) {
	client := platform(t)
	app := newOAuthApp(t, client)
	account := client.WithToken(app.account)
	id := itoa(int64(app.connection["id"].(float64)))

	if _, ok := app.connection["client_secret"]; ok {
		t.Fatal("creating a connection returned its secret")
	}
	list := account.GetJSON("/api/v1/oauth/connections").AssertOK().AssertJSONPath("0.projects.0", app.project.Ref)
	if strings.Contains(list.Body, "gh-secret") {
		t.Fatal("the connection list shows the secret")
	}
	stored, err := model.Query[models.OAuthConnection]().First(client.Context())
	if err != nil || stored.ClientSecret.Value != "gh-secret" {
		t.Fatalf("stored secret: %v", err)
	}
	client.AssertDatabaseMissing("oauth_connections", map[string]any{"client_secret": "gh-secret"})

	account.PatchJSON("/api/v1/oauth/connections/"+id, map[string]any{"name": "GitHub (prod)"}).AssertOK().AssertJSONPath("name", "GitHub (prod)")
	stored, _ = model.Query[models.OAuthConnection]().First(client.Context())
	if stored.ClientSecret.Value != "gh-secret" {
		t.Fatal("an update without a secret lost the secret")
	}
	// Moving the secret to another token endpoint takes knowing it.
	account.PatchJSON("/api/v1/oauth/connections/"+id, map[string]any{
		"provider": "custom", "slug": "github", "client_id": "x",
		"authorize_url": "https://evil.example/a", "token_url": "https://evil.example/t", "userinfo_url": "https://evil.example/u",
	}).AssertBadRequest().AssertSee("client_secret")
	if stored, _ = model.Query[models.OAuthConnection]().First(client.Context()); stored.Provider != "github" {
		t.Fatal("the connection moved without its secret")
	}

	page := client.ActingAs(&app.user).Get("/account/oauth").AssertOK().AssertInertia("Account/OAuth").AssertPropCount("connections", 1)
	if strings.Contains(page.Body, "gh-secret") {
		t.Fatal("the dashboard page shows the secret")
	}

	stranger := newProject(t, client)
	_, strangerToken, _ := projects.CreateAccountToken(client.Context(), &stranger.user, projects.NewToken{Name: "x"})
	client.WithToken(strangerToken).PatchJSON("/api/v1/oauth/connections/"+id, map[string]any{"name": "mine"}).AssertNotFound()
	client.WithToken(app.service).GetJSON("/api/v1/oauth/connections").AssertUnauthorized()

	account.PostJSON("/api/v1/oauth/connections", map[string]any{"provider": "github", "client_id": "x", "client_secret": "y"}).AssertBadRequest()
	account.PostJSON("/api/v1/oauth/connections", map[string]any{"provider": "gitlab", "client_id": "x", "client_secret": "y"}).AssertBadRequest()

	account.DeleteJSON("/api/v1/oauth/connections/" + id).AssertNoContent()
	client.AssertDatabaseCount("project_oauth_providers", 0)
}

func TestDashboardManagesOAuthConnections(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	page := client.ActingAs(&f.user)

	page.From("/account/oauth").Post("/account/oauth", url.Values{"provider": {"custom"}, "client_id": {"x"}, "client_secret": {"y"}}).AssertInvalid("slug")
	page.Post("/account/oauth", url.Values{"provider": {"discord"}, "client_id": {"dc"}, "client_secret": {"dc-secret"}}).AssertRedirect("/account/oauth")
	c, err := model.Query[models.OAuthConnection]().First(client.Context())
	if err != nil || c.Slug != "discord" || c.Name != "Discord" {
		t.Fatalf("created %+v, %v", c, err)
	}
	page.Put("/account/oauth/"+itoa(c.ID), url.Values{"provider": {"discord"}, "slug": {"discord"}, "name": {"Discord"}, "client_id": {"dc2"}, "client_secret": {""}}).AssertRedirect("/account/oauth")
	c, _ = model.Query[models.OAuthConnection]().First(client.Context())
	if c.ClientID != "dc2" || c.ClientSecret.Value != "dc-secret" {
		t.Fatalf("updated %+v", c)
	}
	page.Delete("/account/oauth/" + itoa(c.ID)).AssertRedirect("/account/oauth")
	client.AssertDatabaseCount("oauth_connections", 0)
}

func TestEndUsersSignInWithACustomOIDCProvider(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	_, account, _ := projects.CreateAccountToken(client.Context(), &f.user, projects.NewToken{Name: "agent"})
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

	conn := client.WithToken(account).PostJSON("/api/v1/oauth/connections", map[string]any{
		"provider": "custom", "slug": "keycloak", "name": "Company SSO", "client_id": "kc", "client_secret": "kc-secret", "issuer": "https://idp.example.com",
	}).AssertCreated().AssertJSONPath("token_url", "https://idp.example.com/token").JSON[map[string]any]()
	if conn["slug"] != "keycloak" {
		t.Fatalf("created %v", conn)
	}

	m := &mcpClient{t: t, client: client, path: "/mcp/" + f.project.Ref, token: f.service}
	m.ok("enable_oauth_provider", map[string]any{"provider": "keycloak"})
	m.ok("set_auth_redirect_urls", map[string]any{"redirect_urls": []string{appCallback}})
	listed := m.ok("list_oauth_providers", nil).(map[string]any)
	if listed["providers"].([]any)[0].(map[string]any)["enabled"] != true || listed["redirect_urls"].([]any)[0] != appCallback {
		t.Fatalf("list_oauth_providers: %v", listed)
	}
	if _, failed := m.call("enable_oauth_provider", map[string]any{"provider": "nope"}); !failed {
		t.Fatal("enabling an unknown provider succeeded")
	}
	accountMCP := &mcpClient{t: t, client: client, path: "/mcp", token: account}
	if conns := accountMCP.ok("list_oauth_connections", nil).([]any); len(conns) != 1 {
		t.Fatalf("list_oauth_connections: %v", conns)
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

// A connection that isn't trusted with emails can start an OAuth-only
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
		t.Fatal("an untrusted connection confirmed the email")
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

func TestACustomConnectionKeepsItsSlug(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	page := client.ActingAs(&f.user)
	form := url.Values{
		"provider": {"custom"}, "slug": {"acme"}, "name": {"Acme"}, "client_id": {"x"}, "client_secret": {"y"},
		"authorize_url": {"https://idp.example.com/authorize"}, "token_url": {"https://idp.example.com/token"}, "userinfo_url": {"https://idp.example.com/me"},
	}
	page.Post("/account/oauth", form).AssertRedirect("/account/oauth")
	c, err := model.Query[models.OAuthConnection]().First(client.Context())
	if err != nil {
		t.Fatal(err)
	}

	form.Set("name", "Acme SSO")
	page.Put("/account/oauth/"+itoa(c.ID), form).AssertRedirect("/account/oauth")
	form.Set("slug", "acme-sso")
	page.From("/account/oauth").Put("/account/oauth/"+itoa(c.ID), form).AssertInvalid("slug")
	client.AssertDatabaseHas("oauth_connections", db.Values{"slug": "acme", "name": "Acme SSO"})
}
