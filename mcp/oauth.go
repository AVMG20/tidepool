package mcp

import (
	"app/models"
	"app/oauth"
)

var oauthTools = []tool{
	{
		name:        "list_oauth_connections",
		description: "List your account's OAuth connections (GitHub, Google, Discord or custom OAuth 2.0/OIDC clients) with the projects that enable each and the callback URL to register with the provider. Client secrets are never shown. Create connections in the dashboard (Account → OAuth connections) or with POST /api/v1/oauth/connections.",
		scope:       models.ScopeAuthAdmin,
		account:     true,
		run: func(c *call) (any, error) {
			return oauth.Connections(c.ctx, c.principal.User)
		},
	},
	{
		name:        "list_oauth_providers",
		description: "The OAuth sign-in providers this project can offer (the owner's OAuth connections, by slug) and whether each is enabled, the redirect URL allowlist, and the shared callback URL. End users sign in at GET /auth/v1/{ref}/authorize?provider=<slug>&redirect_to=<url>&code_challenge=<S256>, or with tp.auth.signInWithOAuth({ provider }).",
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
		name:        "enable_oauth_provider",
		description: "Let end users sign in with one of the owner's OAuth connections. Also add the app's URL with set_auth_redirect_urls, or sign-ins can't redirect back.",
		params:      object{"provider": str("The connection's slug (see list_oauth_providers), e.g. github.")},
		required:    []string{"provider"},
		scope:       models.ScopeAuthAdmin,
		run: func(c *call) (any, error) {
			return setProvider(c, true)
		},
	},
	{
		name:        "disable_oauth_provider",
		description: "Stop offering sign-in with an OAuth connection. Users who signed in with it keep their accounts.",
		params:      object{"provider": str("The connection's slug (see list_oauth_providers).")},
		required:    []string{"provider"},
		scope:       models.ScopeAuthAdmin,
		run: func(c *call) (any, error) {
			return setProvider(c, false)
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

func setProvider(c *call, enabled bool) (any, error) {
	slug, err := c.str("provider")
	if err != nil {
		return nil, err
	}
	return oauth.SetEnabled(c.ctx, c.project, slug, enabled)
}
