// Package oauth lets a project's end users sign in with an OAuth provider.
// An account owner registers an OAuth client once (a connection) and
// enables it on any of their projects. Every project shares one callback
// URL, so the flow keeps what it needs (project, connection, where to send
// the user back, PKCE verifier) in an encrypted state parameter.
package oauth

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"go.laravel.com/httpclient"

	"app/models"
	"app/services"
)

// endpoints are a provider's OAuth URLs and the scopes it asks for by default.
type endpoints struct {
	authorize, token, userinfo string
	scopes                     []string
}

var builtin = map[string]endpoints{
	models.OAuthGitHub: {
		authorize: "https://github.com/login/oauth/authorize",
		token:     "https://github.com/login/oauth/access_token",
		userinfo:  "https://api.github.com/user",
		scopes:    []string{"read:user", "user:email"},
	},
	models.OAuthGoogle: {
		authorize: "https://accounts.google.com/o/oauth2/v2/auth",
		token:     "https://oauth2.googleapis.com/token",
		userinfo:  "https://openidconnect.googleapis.com/v1/userinfo",
		scopes:    []string{"openid", "email", "profile"},
	},
	models.OAuthDiscord: {
		authorize: "https://discord.com/oauth2/authorize",
		token:     "https://discord.com/api/oauth2/token",
		userinfo:  "https://discord.com/api/users/@me",
		scopes:    []string{"identify", "email"},
	},
}

var customScopes = []string{"openid", "email", "profile"}

// Titles are the providers' display names.
var Titles = map[string]string{
	models.OAuthGitHub:  "GitHub",
	models.OAuthGoogle:  "Google",
	models.OAuthDiscord: "Discord",
	models.OAuthCustom:  "Custom (OAuth 2.0 / OIDC)",
}

func endpointsOf(c *models.OAuthConnection) endpoints {
	if e, ok := builtin[c.Provider]; ok {
		return e
	}
	return endpoints{authorize: deref(c.AuthorizeURL), token: deref(c.TokenURL), userinfo: deref(c.UserinfoURL), scopes: customScopes}
}

func scopesOf(c *models.OAuthConnection) []string {
	if len(c.Scopes.V) > 0 {
		return c.Scopes.V
	}
	return endpointsOf(c).scopes
}

// profile is who the provider says signed in.
type profile struct {
	ID            string
	Email         string
	EmailVerified bool
	Name          string
	Username      string
	AvatarURL     string
}

func (p profile) data() map[string]any {
	data := map[string]any{}
	for k, v := range map[string]string{"name": p.Name, "user_name": p.Username, "avatar_url": p.AvatarURL} {
		if v != "" {
			data[k] = v
		}
	}
	return data
}

// fetchProfile asks the provider who the access token belongs to.
func fetchProfile(ctx context.Context, c *models.OAuthConnection, token string) (profile, error) {
	api := client(ctx).Token(token).AcceptJSON()
	e := endpointsOf(c)

	switch c.Provider {
	case models.OAuthGitHub:
		api = api.Accept("application/vnd.github+json")
		u, err := getJSON[map[string]any](ctx, api, e.userinfo)
		if err != nil {
			return profile{}, err
		}
		p := profile{ID: str(u["id"]), Name: str(u["name"]), Username: str(u["login"]), AvatarURL: str(u["avatar_url"])}
		emails, err := getJSON[[]struct {
			Email    string `json:"email"`
			Primary  bool   `json:"primary"`
			Verified bool   `json:"verified"`
		}](ctx, api, strings.TrimSuffix(e.userinfo, "/user")+"/user/emails")
		if err != nil {
			return profile{}, err
		}
		for _, m := range emails {
			if m.Verified && (m.Primary || p.Email == "") {
				p.Email, p.EmailVerified = m.Email, true
			}
		}
		return p, nil

	case models.OAuthDiscord:
		u, err := getJSON[map[string]any](ctx, api, e.userinfo)
		if err != nil {
			return profile{}, err
		}
		p := profile{ID: str(u["id"]), Email: str(u["email"]), EmailVerified: u["verified"] == true, Name: str(u["global_name"]), Username: str(u["username"])}
		if avatar := str(u["avatar"]); avatar != "" && p.ID != "" {
			p.AvatarURL = "https://cdn.discordapp.com/avatars/" + p.ID + "/" + avatar + ".png"
		}
		return p, nil
	}

	// Google and custom providers: OpenID Connect userinfo.
	u, err := getJSON[map[string]any](ctx, api, e.userinfo)
	if err != nil {
		return profile{}, err
	}
	verified := u["email_verified"] == true || u["email_verified"] == "true"
	return profile{
		ID:            cmp.Or(str(u["sub"]), str(u["id"])),
		Email:         str(u["email"]),
		EmailVerified: verified,
		Name:          str(u["name"]),
		Username:      cmp.Or(str(u["preferred_username"]), str(u["nickname"])),
		AvatarURL:     str(u["picture"]),
	}, nil
}

// discover reads an OpenID Connect issuer's endpoints.
func discover(ctx context.Context, issuer string) (authorize, token, userinfo string, err error) {
	doc, err := getJSON[struct {
		Issuer    string `json:"issuer"`
		Authorize string `json:"authorization_endpoint"`
		Token     string `json:"token_endpoint"`
		Userinfo  string `json:"userinfo_endpoint"`
	}](ctx, client(ctx).AcceptJSON(), strings.TrimSuffix(issuer, "/")+"/.well-known/openid-configuration")
	if err != nil {
		return "", "", "", err
	}
	if strings.TrimSuffix(doc.Issuer, "/") != strings.TrimSuffix(issuer, "/") {
		return "", "", "", fmt.Errorf("the discovery document names issuer %q, not %q", doc.Issuer, issuer)
	}
	if doc.Authorize == "" || doc.Token == "" || doc.Userinfo == "" {
		return "", "", "", fmt.Errorf("the discovery document lacks an authorization, token or userinfo endpoint")
	}
	return doc.Authorize, doc.Token, doc.Userinfo, nil
}

func client(ctx context.Context) *httpclient.Client {
	if s := services.From(ctx); s != nil && s.OAuth != nil {
		return s.OAuth
	}
	return httpclient.Timeout(0)
}

func getJSON[T any](ctx context.Context, api *httpclient.Client, rawURL string) (T, error) {
	var zero T
	res, err := api.Get(ctx, rawURL)
	if err != nil {
		return zero, err
	}
	if !res.Successful() {
		return zero, fmt.Errorf("%s answered %d: %s", host(rawURL), res.Status, truncate(res.Text(), 200))
	}
	v, err := res.JSON[T]()
	if err != nil {
		return zero, fmt.Errorf("%s answered with unexpected JSON: %w", host(rawURL), err)
	}
	return v, nil
}

func host(rawURL string) string {
	if u, err := url.Parse(rawURL); err == nil && u.Host != "" {
		return u.Host
	}
	return "the provider"
}

func str(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case nil:
		return ""
	}
	return fmt.Sprint(v)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func truncate(s string, n int) string {
	if len(s) > n {
		return strings.ToValidUTF8(s[:n], "") + "…"
	}
	return s
}
