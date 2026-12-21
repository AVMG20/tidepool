package oauth

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"go.laravel.com/config"
	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/tursodb"
)

// CallbackPath is the one callback every project's sign-ins come back to.
const CallbackPath = "/auth/v1/oauth/callback"

// CallbackURL is the URL to register with every provider.
func CallbackURL(ctx context.Context) string {
	return strings.TrimRight(config.From(ctx).App.URL, "/") + CallbackPath
}

// Connection is a connection as the APIs show it: never with its secret,
// but with the callback URL to register and the projects that use it.
type Connection struct {
	models.OAuthConnection
	CallbackURL string   `json:"callback_url"`
	Projects    []string `json:"projects"`
}

// ConnectionInput creates or changes a connection. On update an empty
// ClientSecret keeps the stored one. A custom provider needs an Issuer to
// discover its endpoints from, or all three endpoint URLs.
type ConnectionInput struct {
	Provider     string   `json:"provider"`
	Slug         string   `json:"slug"`
	Name         string   `json:"name"`
	ClientID     string   `json:"client_id"`
	ClientSecret string   `json:"client_secret"`
	Scopes       []string `json:"scopes"`
	Issuer       string   `json:"issuer"`
	AuthorizeURL string   `json:"authorize_url"`
	TokenURL     string   `json:"token_url"`
	UserinfoURL  string   `json:"userinfo_url"`
	TrustEmail   *bool    `json:"trust_email"`
}

// InputOf is a connection's current settings (without its secret), the
// starting point of a partial update.
func InputOf(c models.OAuthConnection) ConnectionInput {
	return ConnectionInput{
		Provider: c.Provider, Slug: c.Slug, Name: c.Name, ClientID: c.ClientID, Scopes: c.Scopes.V,
		Issuer: deref(c.Issuer), AuthorizeURL: deref(c.AuthorizeURL), TokenURL: deref(c.TokenURL), UserinfoURL: deref(c.UserinfoURL),
		TrustEmail: &c.TrustEmail,
	}
}

// Connections lists the user's connections.
func Connections(ctx context.Context, user *models.User) ([]Connection, error) {
	list, err := model.Query[models.OAuthConnection]().WhereEq("user_id", user.ID).OrderBy("name").Get(ctx)
	if err != nil {
		return nil, err
	}
	links, err := model.Query[models.ProjectOAuthProvider]().
		Join("projects", "projects.id", "=", "project_oauth_providers.project_id").
		WhereEq("projects.user_id", user.ID).
		WhereEq("project_oauth_providers.enabled", true).
		Get(ctx)
	if err != nil {
		return nil, err
	}
	projects, err := model.Query[models.Project]().WhereEq("user_id", user.ID).Get(ctx)
	if err != nil {
		return nil, err
	}
	refs := map[int64]string{}
	for _, p := range projects {
		refs[p.ID] = p.Ref
	}

	callback := CallbackURL(ctx)
	out := make([]Connection, len(list))
	for i, c := range list {
		out[i] = Connection{OAuthConnection: c, CallbackURL: callback, Projects: []string{}}
		for _, l := range links {
			if l.OAuthConnectionID == c.ID {
				out[i].Projects = append(out[i].Projects, refs[l.ProjectID])
			}
		}
	}
	return out, nil
}

// FindConnection returns one of the user's connections by id.
func FindConnection(ctx context.Context, user *models.User, id int64) (models.OAuthConnection, error) {
	c, err := model.Query[models.OAuthConnection]().WhereEq("user_id", user.ID).WhereEq("id", id).First(ctx)
	if db.IsNotFound(err) {
		return c, fmt.Errorf("%w: OAuth connection %d", tursodb.ErrNotFound, id)
	}
	return c, err
}

// View is a connection as the APIs show it.
func View(ctx context.Context, user *models.User, c models.OAuthConnection) (Connection, error) {
	list, err := Connections(ctx, user)
	if err != nil {
		return Connection{}, err
	}
	for _, v := range list {
		if v.ID == c.ID {
			return v, nil
		}
	}
	return Connection{OAuthConnection: c, CallbackURL: CallbackURL(ctx), Projects: []string{}}, nil
}

// CreateConnection registers an OAuth client for the user.
func CreateConnection(ctx context.Context, user *models.User, in ConnectionInput) (models.OAuthConnection, error) {
	if strings.TrimSpace(in.ClientSecret) == "" {
		return models.OAuthConnection{}, invalidField("client_secret", "client_secret is required")
	}
	c := models.OAuthConnection{UserID: user.ID}
	if err := fill(ctx, &c, in); err != nil {
		return c, err
	}
	if err := model.Create(ctx, &c); err != nil {
		return c, slugTaken(err, c.Slug)
	}
	return c, nil
}

// UpdateConnection changes a connection.
func UpdateConnection(ctx context.Context, c *models.OAuthConnection, in ConnectionInput) error {
	next := *c
	if err := fill(ctx, &next, in); err != nil {
		return err
	}
	if c.Provider == models.OAuthCustom && next.IdentityProvider() != c.IdentityProvider() {
		// End users' identities are stored under it: they could not sign in.
		return invalidField("slug", "a custom connection keeps its provider and slug, which its users' accounts are tied to; create another connection instead")
	}
	values := db.Values{
		"provider": next.Provider, "slug": next.Slug, "name": next.Name, "client_id": next.ClientID, "scopes": next.Scopes,
		"issuer": next.Issuer, "authorize_url": next.AuthorizeURL, "token_url": next.TokenURL, "userinfo_url": next.UserinfoURL,
		"trust_email": next.TrustEmail,
	}
	if strings.TrimSpace(in.ClientSecret) != "" {
		values["client_secret"] = next.ClientSecret.Value
	} else if next.Provider != c.Provider || deref(next.TokenURL) != deref(c.TokenURL) || deref(next.Issuer) != deref(c.Issuer) {
		// The secret goes to the token endpoint: whoever moves it must know it.
		return invalidField("client_secret", "enter the client_secret again to change the provider, issuer or token URL")
	}
	return slugTaken(model.Update(ctx, c, values), next.Slug)
}

// DeleteConnection removes a connection; projects that used it stop
// offering it. End users keep their accounts.
func DeleteConnection(ctx context.Context, c *models.OAuthConnection) error {
	return model.Delete(ctx, c)
}

var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

func fill(ctx context.Context, c *models.OAuthConnection, in ConnectionInput) error {
	provider := strings.ToLower(strings.TrimSpace(in.Provider))
	if !slices.Contains(models.OAuthProviders, provider) {
		return invalidField("provider", "provider must be one of "+strings.Join(models.OAuthProviders, ", "))
	}
	slug := strings.ToLower(strings.TrimSpace(in.Slug))
	if slug == "" && provider != models.OAuthCustom {
		slug = provider
	}
	if !slugPattern.MatchString(slug) {
		return invalidField("slug", "slug must be 1-40 lowercase letters, digits and dashes (end users pick the provider by it, as ?provider="+cmp.Or(slug, "my-idp")+")")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = Titles[provider]
		if provider == models.OAuthCustom {
			name = slug
		}
	}
	if utf8.RuneCountInString(name) > 100 {
		return invalidField("name", "name must be at most 100 characters")
	}
	clientID := strings.TrimSpace(in.ClientID)
	if clientID == "" || len(clientID) > 255 {
		return invalidField("client_id", "client_id is required (at most 255 characters)")
	}
	secret := strings.TrimSpace(in.ClientSecret)
	if len(secret) > 2048 {
		return invalidField("client_secret", "client_secret must be at most 2048 characters")
	}
	scopes := []string{}
	for _, s := range in.Scopes {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if len(s) > 200 || strings.ContainsAny(s, " \t\n,") {
			return invalidField("scopes", fmt.Sprintf("scope %q is not valid: list scopes as separate strings", s))
		}
		if !slices.Contains(scopes, s) {
			scopes = append(scopes, s)
		}
	}
	if len(scopes) > 30 {
		return invalidField("scopes", "at most 30 scopes")
	}

	c.Provider, c.Slug, c.Name, c.ClientID, c.Scopes = provider, slug, name, clientID, db.NewJSON(scopes)
	switch {
	case in.TrustEmail != nil:
		c.TrustEmail = *in.TrustEmail
	case c.ID == 0:
		c.TrustEmail = provider != models.OAuthCustom
	}
	if secret != "" {
		c.ClientSecret = crypt.NewEncrypted(secret)
	}
	c.Issuer, c.AuthorizeURL, c.TokenURL, c.UserinfoURL = nil, nil, nil, nil
	if provider != models.OAuthCustom {
		return nil
	}

	authorize, token, userinfo := strings.TrimSpace(in.AuthorizeURL), strings.TrimSpace(in.TokenURL), strings.TrimSpace(in.UserinfoURL)
	if issuer := strings.TrimSpace(in.Issuer); issuer != "" {
		if err := checkURL("issuer", issuer); err != nil {
			return err
		}
		if authorize == "" || token == "" || userinfo == "" {
			a, t, u, err := discover(ctx, issuer)
			if err != nil {
				return invalidField("issuer", "could not discover the issuer's endpoints: "+err.Error())
			}
			authorize, token, userinfo = cmp.Or(authorize, a), cmp.Or(token, t), cmp.Or(userinfo, u)
		}
		c.Issuer = &issuer
	}
	for name, v := range map[string]string{"authorize_url": authorize, "token_url": token, "userinfo_url": userinfo} {
		if v == "" {
			return invalidField("issuer", "a custom provider needs an issuer (to discover its endpoints) or authorize_url, token_url and userinfo_url")
		}
		if err := checkURL(name, v); err != nil {
			return err
		}
	}
	c.AuthorizeURL, c.TokenURL, c.UserinfoURL = &authorize, &token, &userinfo
	return nil
}

func checkURL(name, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || len(raw) > 2048 {
		return invalidField(name, name+" must be an absolute http(s) URL")
	}
	return nil
}

func slugTaken(err error, slug string) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return invalidField("slug", fmt.Sprintf("you already have a connection with slug %q; pick another slug", slug))
	}
	return err
}

func invalid(msg string) error {
	return fmt.Errorf("%w: %s", tursodb.ErrInvalid, msg)
}

// FieldError is invalid input for one field of a connection.
type FieldError struct {
	Field   string
	Message string
}

func (e *FieldError) Error() string { return tursodb.ErrInvalid.Error() + ": " + e.Message }
func (e *FieldError) Unwrap() error { return tursodb.ErrInvalid }

func invalidField(field, msg string) error {
	return &FieldError{Field: field, Message: msg}
}
