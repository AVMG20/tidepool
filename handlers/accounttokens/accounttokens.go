// Package accounttokens manages the signed-in user's personal access
// tokens (tp_pat_...), which agents use to manage every project.
package accounttokens

import (
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
	"app/projects"
)

type NewToken struct {
	Name      string     `json:"name"`
	Scopes    []string   `json:"scopes"`
	ExpiresAt *time.Time `json:"expires_at"`
}

func (f *NewToken) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(100)),
		rule.Field(&f.Scopes, rule.Each(rule.In(models.AccountScopes...))),
	)
}

func Index(r *web.Request) *web.Response {
	tokens, err := projects.AccountTokens(r, models.CurrentUser(r))
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Account/Tokens", inertia.Props{"tokens": tokens, "scopes": models.AccountScopes})
}

// Store creates a token and flashes its secret, which is shown once.
func Store(r *web.Request) *web.Response {
	form, err := r.Validate[NewToken]()
	if err != nil {
		return web.Fail(err)
	}

	_, secret, err := projects.CreateAccountToken(r, models.CurrentUser(r), projects.NewToken{Name: form.Name, Scopes: form.Scopes, ExpiresAt: form.ExpiresAt})
	if err != nil {
		return web.Fail(err)
	}

	r.Session().Flash("token", secret)
	inertia.Flash(r, "token", secret)

	return web.Redirect("/account/tokens")
}

func Destroy(r *web.Request) *web.Response {
	id, err := r.PathInt("id")
	if err != nil {
		return web.Fail(err)
	}

	if err := projects.DeleteAccountToken(r, models.CurrentUser(r), id); err != nil {
		return web.Abort(404)
	}

	r.Session().Flash("status", "Token revoked.")
	inertia.Flash(r, "status", "Token revoked.")

	return web.Redirect("/account/tokens")
}
