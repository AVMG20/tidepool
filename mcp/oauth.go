package mcp

import (
	"app/models"
	"app/oauth"
)

var oauthParams = object{
	"provider":      object{"type": "string", "enum": models.OAuthProviders, "description": "The OAuth provider; custom is any OAuth 2.0 / OpenID Connect provider."},
	"slug":          str("The name apps sign in with, e.g. github (default: the provider's; required for custom)."),
	"name":          str("Display name (default: the provider's)."),
	"client_id":     str("The OAuth app's client ID."),
	"client_secret": str("The OAuth app's client secret. Stored encrypted, never shown."),
	"scopes":        stringList("Scopes to ask for instead of the provider's defaults (email and profile)."),
	"issuer":        str("custom only: the OpenID Connect issuer to discover the URLs below from."),
	"authorize_url": str("custom only."),
	"token_url":     str("custom only."),
	"userinfo_url":  str("custom only."),
	"trust_email":   boolean("Let verified emails from it join OAuth-only accounts with the same email (default true, false for custom)."),
	"enabled":       boolean("Whether end users can sign in with it (default true)."),
}

var oauthTools = []tool{
	{
		name:        "list_oauth_providers",
		description: "The OAuth providers end users of this project can sign in with (client secrets are never shown), the redirect URL allowlist, and the callback URL to register with every provider. End users sign in at GET /auth/v1/{ref}/authorize?provider=<slug>&redirect_to=<url>&code_challenge=<S256>, or with tp.auth.signInWithOAuth({ provider }).",
		scope:       models.ScopeAuthAdmin,
		run: func(c *call) (any, error) {
			providers, err := oauth.Providers(c.ctx, c.project)
			if err != nil {
				return nil, err
			}
			redirects, err := oauth.Redirects(c.ctx, c.project)
			if err != nil {
				return nil, err
			}
			return object{"providers": providers, "redirect_urls": redirects.RedirectURLs, "allow_localhost": redirects.AllowLocalhost, "callback_url": oauth.CallbackURL(c.ctx)}, nil
		},
	},
	{
		name:        "create_oauth_provider",
		description: "Let end users sign in with GitHub, Google, Discord or a custom provider, using an OAuth app registered there with the callback URL from list_oauth_providers. Also add the app's URL with set_auth_redirect_urls, or sign-ins can't redirect back.",
		params:      oauthParams,
		required:    []string{"provider", "client_id", "client_secret"},
		scope:       models.ScopeAuthAdmin,
		run: func(c *call) (any, error) {
			var in oauth.ProviderInput
			if err := c.decode(&in); err != nil {
				return nil, err
			}
			return oauth.CreateProvider(c.ctx, c.project, in)
		},
	},
	{
		name:        "update_oauth_provider",
		description: "Change an OAuth provider, or switch it on or off with enabled (only the arguments you pass change).",
		params:      oauthParams,
		required:    []string{"slug"},
		scope:       models.ScopeAuthAdmin,
		run: func(c *call) (any, error) {
			p, err := c.oauthProvider()
			if err != nil {
				return nil, err
			}
			in := oauth.InputOf(p)
			if err := c.decode(&in); err != nil {
				return nil, err
			}
			err = oauth.UpdateProvider(c.ctx, &p, in)
			return p, err
		},
	},
	{
		name:        "delete_oauth_provider",
		description: "Remove an OAuth provider. Users who signed in with it keep their accounts.",
		params:      object{"slug": str("The provider's slug (see list_oauth_providers).")},
		required:    []string{"slug"},
		scope:       models.ScopeAuthAdmin,
		run: func(c *call) (any, error) {
			p, err := c.oauthProvider()
			if err != nil {
				return nil, err
			}
			return object{"deleted": p.Slug}, oauth.DeleteProvider(c.ctx, &p)
		},
	},
	{
		name:        "set_auth_redirect_urls",
		description: "Replace the URLs OAuth sign-ins may redirect end users back to (prevents open redirects). A redirect_to matches an entry with the same scheme and host and a path at or below the entry's path. allow_localhost also allows any http://localhost or 127.0.0.1 URL, for development.",
		params: object{
			"redirect_urls":   stringList("Absolute URLs without query or fragment, e.g. https://app.example.com/auth/callback, or an app scheme like myapp://callback."),
			"allow_localhost": boolean("Also allow localhost URLs (default false)."),
		},
		required: []string{"redirect_urls"},
		scope:    models.ScopeAuthAdmin,
		run: func(c *call) (any, error) {
			var in oauth.RedirectSettings
			if err := c.decode(&in); err != nil {
				return nil, err
			}
			return oauth.SetRedirects(c.ctx, c.project, in)
		},
	},
}

func (c *call) oauthProvider() (models.OAuthProvider, error) {
	slug, err := c.str("slug")
	if err != nil {
		return models.OAuthProvider{}, err
	}
	return oauth.FindProvider(c.ctx, c.project, slug)
}
