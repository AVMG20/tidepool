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

// ProviderInput creates or changes a provider. On update an empty
// ClientSecret keeps the stored one. A custom provider needs an Issuer to
// discover its endpoints from, or all three endpoint URLs.
type ProviderInput struct {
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
	Enabled      *bool    `json:"enabled"`
	TrustEmail   *bool    `json:"trust_email"`
}

// InputOf is a provider's current settings (without its secret), the
// starting point of a partial update.
func InputOf(p models.OAuthProvider) ProviderInput {
	return ProviderInput{
		Provider: p.Provider, Slug: p.Slug, Name: p.Name, ClientID: p.ClientID, Scopes: p.Scopes.V,
		Issuer: deref(p.Issuer), AuthorizeURL: deref(p.AuthorizeURL), TokenURL: deref(p.TokenURL), UserinfoURL: deref(p.UserinfoURL),
		Enabled: &p.Enabled, TrustEmail: &p.TrustEmail,
	}
}

// Providers lists the project's providers.
func Providers(ctx context.Context, project *models.Project) ([]models.OAuthProvider, error) {
	return model.Query[models.OAuthProvider]().WhereEq("project_id", project.ID).OrderBy("name").OrderBy("id").Get(ctx)
}

// Elsewhere is a provider of another project, which can be copied.
type Elsewhere struct {
	Project string `json:"project"`
	Slug    string `json:"slug"`
	Name    string `json:"name"`
}

// ProvidersElsewhere lists the providers of the user's other projects.
func ProvidersElsewhere(ctx context.Context, user *models.User, project *models.Project) ([]Elsewhere, error) {
	return db.Select[Elsewhere](ctx, `SELECT projects.ref AS project, oauth_providers.slug, oauth_providers.name
		FROM oauth_providers JOIN projects ON projects.id = oauth_providers.project_id
		WHERE projects.user_id = ? AND projects.id <> ?
		ORDER BY projects.name, projects.id, oauth_providers.name`, user.ID, project.ID)
}

// FindProvider returns one of the project's providers by its slug.
func FindProvider(ctx context.Context, project *models.Project, slug string) (models.OAuthProvider, error) {
	p, err := model.Query[models.OAuthProvider]().WhereEq("project_id", project.ID).WhereEq("slug", slug).First(ctx)
	if db.IsNotFound(err) {
		return p, fmt.Errorf("%w: OAuth provider %q", tursodb.ErrNotFound, slug)
	}
	return p, err
}

// CreateProvider adds a provider to the project, enabled unless in says otherwise.
func CreateProvider(ctx context.Context, project *models.Project, in ProviderInput) (models.OAuthProvider, error) {
	if strings.TrimSpace(in.ClientSecret) == "" {
		return models.OAuthProvider{}, invalid("client_secret is required")
	}
	p := models.OAuthProvider{ProjectID: project.ID, Enabled: true}
	if err := fill(ctx, &p, in); err != nil {
		return p, err
	}
	err := model.Create(ctx, &p)
	return p, slugTaken(err, p.Slug)
}

// CopyProvider adds a copy of another project's provider to the project,
// secret included. The two are independent from then on.
func CopyProvider(ctx context.Context, p models.OAuthProvider, to *models.Project) error {
	copied := models.OAuthProvider{
		ProjectID: to.ID, Provider: p.Provider, Slug: p.Slug, Name: p.Name, ClientID: p.ClientID, ClientSecret: p.ClientSecret, Scopes: p.Scopes,
		Issuer: p.Issuer, AuthorizeURL: p.AuthorizeURL, TokenURL: p.TokenURL, UserinfoURL: p.UserinfoURL, Enabled: true, TrustEmail: p.TrustEmail,
	}
	return slugTaken(model.Create(ctx, &copied), p.Slug)
}

// UpdateProvider changes a provider.
func UpdateProvider(ctx context.Context, p *models.OAuthProvider, in ProviderInput) error {
	next := *p
	if err := fill(ctx, &next, in); err != nil {
		return err
	}
	if p.Provider == models.OAuthCustom && next.IdentityProvider() != p.IdentityProvider() {
		// End users' identities are stored under it: they could not sign in.
		return invalid("a custom provider keeps its slug, which its users' accounts are tied to; add another provider instead")
	}
	values := db.Values{
		"provider": next.Provider, "slug": next.Slug, "name": next.Name, "client_id": next.ClientID, "scopes": next.Scopes,
		"issuer": next.Issuer, "authorize_url": next.AuthorizeURL, "token_url": next.TokenURL, "userinfo_url": next.UserinfoURL,
		"enabled": next.Enabled, "trust_email": next.TrustEmail,
	}
	if strings.TrimSpace(in.ClientSecret) != "" {
		values["client_secret"] = next.ClientSecret.Value
	} else if next.Provider != p.Provider || deref(next.TokenURL) != deref(p.TokenURL) || deref(next.Issuer) != deref(p.Issuer) {
		// The secret goes to the token endpoint: whoever moves it must know it.
		return invalid("enter the client_secret again to change the provider, issuer or token URL")
	}
	return slugTaken(model.Update(ctx, p, values), next.Slug)
}

// DeleteProvider removes a provider. End users keep their accounts.
func DeleteProvider(ctx context.Context, p *models.OAuthProvider) error {
	return model.Delete(ctx, p)
}

var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

func fill(ctx context.Context, p *models.OAuthProvider, in ProviderInput) error {
	provider := strings.ToLower(strings.TrimSpace(in.Provider))
	if !slices.Contains(models.OAuthProviders, provider) {
		return invalid("provider must be one of " + strings.Join(models.OAuthProviders, ", "))
	}
	slug := strings.ToLower(strings.TrimSpace(in.Slug))
	if slug == "" && provider != models.OAuthCustom {
		slug = provider
	}
	if !slugPattern.MatchString(slug) {
		return invalid("slug must be 1-40 lowercase letters, digits and dashes (end users pick the provider by it, as ?provider=" + cmp.Or(slug, "my-idp") + ")")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = Titles[provider]
		if provider == models.OAuthCustom {
			name = slug
		}
	}
	if utf8.RuneCountInString(name) > 100 {
		return invalid("name must be at most 100 characters")
	}
	clientID := strings.TrimSpace(in.ClientID)
	if clientID == "" || len(clientID) > 255 {
		return invalid("client_id is required (at most 255 characters)")
	}
	secret := strings.TrimSpace(in.ClientSecret)
	if len(secret) > 2048 {
		return invalid("client_secret must be at most 2048 characters")
	}
	scopes := []string{}
	for _, s := range in.Scopes {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if len(s) > 200 || strings.ContainsAny(s, " \t\n,") {
			return invalid(fmt.Sprintf("scope %q is not valid: list scopes as separate strings", s))
		}
		if !slices.Contains(scopes, s) {
			scopes = append(scopes, s)
		}
	}
	if len(scopes) > 30 {
		return invalid("at most 30 scopes")
	}

	p.Provider, p.Slug, p.Name, p.ClientID, p.Scopes = provider, slug, name, clientID, db.NewJSON(scopes)
	switch {
	case in.TrustEmail != nil:
		p.TrustEmail = *in.TrustEmail
	case p.ID == 0:
		p.TrustEmail = provider != models.OAuthCustom
	}
	if in.Enabled != nil {
		p.Enabled = *in.Enabled
	}
	if secret != "" {
		p.ClientSecret = crypt.NewEncrypted(secret)
	}
	p.Issuer, p.AuthorizeURL, p.TokenURL, p.UserinfoURL = nil, nil, nil, nil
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
				return invalid("could not discover the issuer's endpoints: " + err.Error())
			}
			authorize, token, userinfo = cmp.Or(authorize, a), cmp.Or(token, t), cmp.Or(userinfo, u)
		}
		p.Issuer = &issuer
	}
	for name, v := range map[string]string{"authorize_url": authorize, "token_url": token, "userinfo_url": userinfo} {
		if v == "" {
			return invalid("a custom provider needs an issuer (to discover its endpoints) or authorize_url, token_url and userinfo_url")
		}
		if err := checkURL(name, v); err != nil {
			return err
		}
	}
	p.AuthorizeURL, p.TokenURL, p.UserinfoURL = &authorize, &token, &userinfo
	return nil
}

func checkURL(name, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || len(raw) > 2048 {
		return invalid(name + " must be an absolute http(s) URL")
	}
	return nil
}

func slugTaken(err error, slug string) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return invalid(fmt.Sprintf("the project already has a provider with slug %q", slug))
	}
	return err
}

func invalid(msg string) error {
	return fmt.Errorf("%w: %s", tursodb.ErrInvalid, msg)
}
