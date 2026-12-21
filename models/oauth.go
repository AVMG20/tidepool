package models

import (
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

// OAuth providers a project can register a client for. Custom is any
// OAuth 2.0 / OpenID Connect provider, configured by its endpoints or by
// an issuer to discover them from.
const (
	OAuthGitHub  = "github"
	OAuthGoogle  = "google"
	OAuthDiscord = "discord"
	OAuthCustom  = "custom"
)

var OAuthProviders = []string{OAuthGitHub, OAuthGoogle, OAuthDiscord, OAuthCustom}

// OAuthProvider is a project's OAuth client at a provider: a way for its end
// users to sign in, which they pick by Slug.
type OAuthProvider struct {
	model.Model

	ID           int64                   `json:"id"`
	ProjectID    int64                   `json:"-"`
	Provider     string                  `json:"provider"`
	Slug         string                  `json:"slug"`
	Name         string                  `json:"name"`
	ClientID     string                  `json:"client_id"`
	ClientSecret crypt.Encrypted[string] `json:"-"`
	Scopes       db.JSON[[]string]       `json:"scopes"`
	Issuer       *string                 `json:"issuer"`
	AuthorizeURL *string                 `json:"authorize_url" db:"authorize_url"`
	TokenURL     *string                 `json:"token_url" db:"token_url"`
	UserinfoURL  *string                 `json:"userinfo_url" db:"userinfo_url"`
	Enabled      bool                    `json:"enabled"`
	// TrustEmail lets the provider's verified emails confirm end users'
	// addresses and join OAuth-only accounts that have them.
	TrustEmail bool      `json:"trust_email" db:"trust_email"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func (OAuthProvider) TableName() string { return "oauth_providers" }

// IdentityProvider is the name end-user identities are stored under. The
// built-in providers keep theirs whatever the client or slug (a GitHub user
// has the same id in every GitHub OAuth app); a custom provider is its own.
func (p OAuthProvider) IdentityProvider() string {
	if p.Provider == OAuthCustom {
		return "custom:" + p.Slug
	}
	return p.Provider
}

// ProjectAuthSettings holds where a project's OAuth sign-ins may send end
// users back to.
type ProjectAuthSettings struct {
	model.Model

	ID             int64             `json:"-"`
	ProjectID      int64             `json:"-"`
	RedirectURLs   db.JSON[[]string] `json:"redirect_urls" db:"redirect_urls"`
	AllowLocalhost bool              `json:"allow_localhost"`
	CreatedAt      time.Time         `json:"-"`
	UpdatedAt      time.Time         `json:"-"`
}

func (ProjectAuthSettings) TableName() string { return "project_auth_settings" }
