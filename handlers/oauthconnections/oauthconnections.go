// Package oauthconnections is the dashboard's Account → OAuth connections
// page: the OAuth clients the signed-in user registers once and enables on
// any of their projects.
package oauthconnections

import (
	"errors"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
	"app/oauth"
)

type ConnectionForm struct {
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

func (f *ConnectionForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Provider, rule.Required, rule.In(models.OAuthProviders...)),
		rule.Field(&f.Name, rule.Max(100)),
		rule.Field(&f.Slug, rule.Max(40)),
		rule.Field(&f.ClientID, rule.Required, rule.Max(255)),
		rule.Field(&f.ClientSecret, rule.Max(2048)),
	)
}

func (f *ConnectionForm) input() oauth.ConnectionInput {
	return oauth.ConnectionInput(*f)
}

func Index(r *web.Request) *web.Response {
	list, err := oauth.Connections(r, models.CurrentUser(r))
	if err != nil {
		return web.Fail(err)
	}
	providers := make([]map[string]string, len(models.OAuthProviders))
	for i, p := range models.OAuthProviders {
		providers[i] = map[string]string{"value": p, "label": oauth.Titles[p]}
	}

	return inertia.Render("Account/OAuth", inertia.Props{
		"connections":  list,
		"providers":    providers,
		"callback_url": oauth.CallbackURL(r),
	})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[ConnectionForm]()
	if err != nil {
		return web.Fail(err)
	}
	if _, err := oauth.CreateConnection(r, models.CurrentUser(r), form.input()); err != nil {
		return failed(err)
	}

	return saved(r, "OAuth connection added.")
}

func Update(r *web.Request) *web.Response {
	id, err := r.PathInt("id")
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[ConnectionForm]()
	if err != nil {
		return web.Fail(err)
	}
	c, err := oauth.FindConnection(r, models.CurrentUser(r), id)
	if err != nil {
		return web.Abort(404)
	}
	if err := oauth.UpdateConnection(r, &c, form.input()); err != nil {
		return failed(err)
	}

	return saved(r, "OAuth connection saved.")
}

func Destroy(r *web.Request) *web.Response {
	id, err := r.PathInt("id")
	if err != nil {
		return web.Fail(err)
	}
	c, err := oauth.FindConnection(r, models.CurrentUser(r), id)
	if err != nil {
		return web.Abort(404)
	}
	if err := oauth.DeleteConnection(r, &c); err != nil {
		return web.Fail(err)
	}

	return saved(r, "OAuth connection deleted.")
}

func failed(err error) *web.Response {
	var field *oauth.FieldError
	if errors.As(err, &field) {
		return web.Invalid(field.Field, field.Message)
	}
	return web.Fail(err)
}

func saved(r *web.Request, status string) *web.Response {
	r.Session().Flash("status", status)
	inertia.Flash(r, "status", status)
	return web.Redirect("/account/oauth")
}
