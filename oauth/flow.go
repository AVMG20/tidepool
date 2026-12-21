package oauth

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/model"

	"app/endusers"
	"app/models"
	"app/projects"
	"app/tursodb"
)

// StateTTL is how long a user has to finish signing in at the provider.
const StateTTL = 10 * time.Minute

// ErrInvalidState means a callback's state was not issued by this install,
// was changed, or can't be read. With no trustworthy redirect URL, the
// callback can only show the error.
var ErrInvalidState = errors.New("the sign-in state is missing, invalid or was tampered with; start signing in again from the app")

// state travels to the provider and back, encrypted and signed with APP_KEY.
type state struct {
	Ref        string `json:"r"`
	Provider   int64  `json:"p"`
	RedirectTo string `json:"u"`
	Verifier   string `json:"v"`
	Nonce      string `json:"n"`
	Challenge  string `json:"h"`
	Expires    int64  `json:"e"`
	// Link is the signed-in end user who connects the provider to their
	// account, rather than signing in with it. That happens when
	// the app exchanges the code with its verifier (endusers.IssueLinkCode).
	Link string `json:"l,omitempty"`
}

// AuthorizeRequest starts a sign-in: the provider's slug, where to send
// the user back to, and the app's PKCE challenge for the one-time code.
type AuthorizeRequest struct {
	Provider            string
	RedirectTo          string
	CodeChallenge       string
	CodeChallengeMethod string
	Scopes              string

	// LinkUserID connects the provider account to this end user, who is
	// signed in, instead of signing in with it.
	LinkUserID string
}

var challengePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43,128}$`)

// Authorize returns the provider URL to send the user to.
func Authorize(ctx context.Context, project *models.Project, in AuthorizeRequest) (string, error) {
	if in.Provider == "" {
		return "", invalid("pass the provider to sign in with as ?provider=<slug>")
	}
	if m := in.CodeChallengeMethod; m != "" && !strings.EqualFold(m, "S256") {
		return "", invalid("code_challenge_method must be S256")
	}
	if !challengePattern.MatchString(in.CodeChallenge) {
		return "", invalid("pass code_challenge: the base64url SHA-256 of a random code_verifier (43-128 characters) that you send with the code to /token?grant_type=pkce")
	}
	settings, err := Redirects(ctx, project)
	if err != nil {
		return "", err
	}
	redirectTo := in.RedirectTo
	if redirectTo == "" && len(settings.RedirectURLs) > 0 {
		redirectTo = settings.RedirectURLs[0]
	}
	if !settings.allowed(redirectTo) {
		if redirectTo == "" {
			return "", invalid("pass redirect_to, or add a redirect URL to the project's auth settings")
		}
		return "", invalid(fmt.Sprintf("redirect_to %q is not in the project's redirect URL allowlist", redirectTo))
	}
	c, err := FindProvider(ctx, project, in.Provider)
	if errors.Is(err, tursodb.ErrNotFound) || (err == nil && !c.Enabled) {
		return "", invalid(fmt.Sprintf("sign-in with %q is not enabled for this project", in.Provider))
	}
	if err != nil {
		return "", err
	}

	s := state{
		Ref: project.Ref, Provider: c.ID, RedirectTo: redirectTo, Verifier: random(32), Nonce: random(16),
		Challenge: in.CodeChallenge, Expires: time.Now().Add(StateTTL).Unix(), Link: in.LinkUserID,
	}
	sealed, err := crypt.Encrypt(ctx, s)
	if err != nil {
		return "", err
	}

	scopes := slices.Clone(scopesOf(&c))
	for _, extra := range strings.Fields(in.Scopes) {
		if !slices.Contains(scopes, extra) {
			scopes = append(scopes, extra)
		}
	}
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {c.ClientID},
		"redirect_uri":          {CallbackURL(ctx)},
		"scope":                 {strings.Join(scopes, " ")},
		"state":                 {sealed},
		"code_challenge":        {endusers.Challenge(s.Verifier)},
		"code_challenge_method": {"S256"},
	}
	if slices.Contains(scopes, "openid") {
		q.Set("nonce", s.Nonce)
	}
	return withQuery(endpointsOf(&c).authorize, q), nil
}

// providerErrors are the error codes of RFC 6749 section 4.1.2.1 that the
// callback passes on to the app.
var providerErrors = []string{"access_denied", "invalid_request", "unauthorized_client", "unsupported_response_type", "invalid_scope", "server_error", "temporarily_unavailable"}

// Callback finishes a sign-in at the shared callback URL and returns where
// to send the user: the app's redirect URL with a one-time ?code=, or with
// ?error= and error_description. Only ErrInvalidState comes back as an
// error, since then there is no URL to trust.
func Callback(ctx context.Context, query url.Values, userAgent string) (string, error) {
	s, err := crypt.Decrypt[state](ctx, query.Get("state"))
	if err != nil || s.Ref == "" || s.RedirectTo == "" {
		return "", ErrInvalidState
	}
	fail := func(code, description string) (string, error) {
		return withQuery(s.RedirectTo, url.Values{"error": {code}, "error_description": {description}}), nil
	}
	if time.Now().Unix() > s.Expires {
		return fail("invalid_request", "the sign-in took too long; try again")
	}
	// Anyone can start a sign-in and send a victim to the callback with an
	// error of their own, so the provider's text never reaches the app.
	if e := query.Get("error"); e != "" {
		if !slices.Contains(providerErrors, e) {
			e = "access_denied"
		}
		return fail(e, "the provider did not sign you in")
	}
	code := query.Get("code")
	if code == "" {
		return fail("invalid_request", "the provider sent no authorization code")
	}

	project, err := model.Query[models.Project]().WhereEq("ref", s.Ref).First(ctx)
	if err != nil {
		return fail("invalid_request", "the project no longer exists")
	}
	if settings, err := Redirects(ctx, &project); err != nil || !settings.allowed(s.RedirectTo) {
		return "", ErrInvalidState
	}
	c, err := model.Query[models.OAuthProvider]().WhereEq("id", s.Provider).WhereEq("project_id", project.ID).WhereEq("enabled", true).First(ctx)
	if err != nil {
		return fail("provider_disabled", "this sign-in method is no longer enabled for the app")
	}

	token, err := exchange(ctx, &c, code, s)
	if err != nil {
		return fail("server_error", err.Error())
	}
	p, err := fetchProfile(ctx, &c, token)
	if err != nil {
		return fail("server_error", "could not read your profile: "+err.Error())
	}
	if p.ID == "" {
		return fail("server_error", "the provider did not say who you are")
	}

	db, err := projects.DB(ctx, &project)
	if err != nil {
		return fail("server_error", "the app's database is unavailable")
	}
	identity := endusers.Identity{
		Provider: c.IdentityProvider(), ProviderUserID: p.ID, Email: p.Email, EmailVerified: p.EmailVerified, TrustEmail: c.TrustEmail, Data: p.data(),
	}
	var authCode string
	if s.Link != "" {
		authCode, err = endusers.IssueLinkCode(ctx, db, s.Link, s.Challenge, identity)
	} else {
		var user endusers.User
		if user, err = endusers.SignInWithIdentity(ctx, db, identity); err == nil {
			authCode, err = endusers.IssueAuthCode(ctx, db, user.ID, s.Challenge)
		}
	}
	switch {
	case errors.Is(err, endusers.ErrEmailNotVerified):
		return fail("email_not_verified", "your account at "+c.Name+" has no verified email address; verify one there and try again")
	case errors.Is(err, endusers.ErrAccountExists):
		return fail("account_exists", "An account with this email already exists. Sign in with your password (or the provider you used before), then connect "+c.Name+" from your account.")
	case errors.Is(err, endusers.ErrIdentityTaken):
		return fail("identity_already_linked", "this "+c.Name+" account is already connected to another user")
	case errors.Is(err, tursodb.ErrNotFound):
		return fail("invalid_request", "the user to connect "+c.Name+" to no longer exists")
	case errors.Is(err, tursodb.ErrInvalid) || errors.As(err, new(*tursodb.ValidationError)):
		return fail("invalid_request", err.Error())
	}
	if rejected, ok := tursodb.IsRejected(err); ok {
		return fail("access_denied", rejected.Message) // a hook on users refused the sign-up
	}
	if err != nil {
		return fail("server_error", "could not sign you in")
	}
	return withQuery(s.RedirectTo, url.Values{"code": {authCode}}), nil
}

// exchange trades the provider's authorization code for an access token.
func exchange(ctx context.Context, c *models.OAuthProvider, code string, s state) (string, error) {
	res, err := client(ctx).AcceptJSON().Form(url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {CallbackURL(ctx)},
		"client_id":     {c.ClientID},
		"client_secret": {c.ClientSecret.Value},
		"code_verifier": {s.Verifier},
	}).Post(ctx, endpointsOf(c).token)
	if err != nil {
		return "", fmt.Errorf("could not reach %s", host(endpointsOf(c).token))
	}
	var body struct {
		AccessToken      string `json:"access_token"`
		IDToken          string `json:"id_token"`
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	if err := json.Unmarshal(res.Body, &body); err != nil {
		if form, ferr := url.ParseQuery(res.Text()); ferr == nil {
			body.AccessToken, body.Error, body.ErrorDescription = form.Get("access_token"), form.Get("error"), form.Get("error_description")
		}
	}
	if body.Error != "" || body.AccessToken == "" {
		return "", fmt.Errorf("the provider refused the sign-in: %s", cmp.Or(body.ErrorDescription, cmp.Or(body.Error, fmt.Sprintf("status %d", res.Status))))
	}
	if body.IDToken != "" && !nonceMatches(body.IDToken, s.Nonce) {
		return "", errors.New("the ID token's nonce does not match this sign-in")
	}
	return body.AccessToken, nil
}

// nonceMatches checks an ID token's nonce. The token came straight from the
// provider's token endpoint over TLS, which OpenID Connect accepts in place
// of checking its signature.
func nonceMatches(idToken, nonce string) bool {
	parts := strings.Split(idToken, ".")
	if len(parts) != 3 {
		return false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return false
	}
	var claims struct {
		Nonce *string `json:"nonce"`
	}
	if json.Unmarshal(raw, &claims) != nil {
		return false
	}
	return claims.Nonce == nil || *claims.Nonce == nonce
}

func withQuery(raw string, q url.Values) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	merged := u.Query()
	for k, v := range q {
		merged[k] = v
	}
	u.RawQuery = merged.Encode()
	return u.String()
}

func random(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
