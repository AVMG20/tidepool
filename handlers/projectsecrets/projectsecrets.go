// Package projectsecrets manages the secrets functions read with ctx.Env.
// Values can be set but never read back.
package projectsecrets

import (
	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/functions"
	"app/services"
)

type secretValue struct {
	Value string `json:"value"`
}

func Index(r *web.Request) *web.Response {
	secrets, err := functions.Secrets(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(secrets)
}

func Update(r *web.Request) *web.Response {
	in, res := apierr.Decode[secretValue](r)
	if res != nil {
		return res
	}

	secret, err := services.From(r).Functions.SetSecret(r, access.From(r).Project, r.PathValue("name"), in.Value)
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(secret)
}

func Destroy(r *web.Request) *web.Response {
	if err := services.From(r).Functions.DeleteSecret(r, access.From(r).Project, r.PathValue("name")); err != nil {
		return apierr.Response(err)
	}

	return web.NoContent()
}
