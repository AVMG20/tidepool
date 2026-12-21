// Package apioauthconnections is the management API's account-level OAuth
// connections: the OAuth clients an owner registers once and enables per
// project. Client secrets are write-only.
package apioauthconnections

import (
	"encoding/json"
	"io"
	"net/http"

	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/oauth"
)

func Index(r *web.Request) *web.Response {
	list, err := oauth.Connections(r, access.From(r).User)
	if err != nil {
		return apierr.Response(err)
	}
	return web.JSON(list)
}

func Store(r *web.Request) *web.Response {
	in, res := apierr.Decode[oauth.ConnectionInput](r)
	if res != nil {
		return res
	}
	user := access.From(r).User
	c, err := oauth.CreateConnection(r, user, in)
	if err != nil {
		return apierr.Response(err)
	}
	view, err := oauth.View(r, user, c)
	if err != nil {
		return apierr.Response(err)
	}
	return web.Created(view)
}

// Update changes only the fields the body sends.
func Update(r *web.Request) *web.Response {
	user := access.From(r).User
	id, err := r.PathInt("id")
	if err != nil {
		return access.Deny(http.StatusNotFound, "OAuth connection not found")
	}
	c, err := oauth.FindConnection(r, user, id)
	if err != nil {
		return apierr.Response(err)
	}
	in := oauth.InputOf(c)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return access.Deny(http.StatusBadRequest, "could not read the request body")
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return access.Deny(http.StatusBadRequest, "invalid JSON body: "+err.Error())
	}
	if err := oauth.UpdateConnection(r, &c, in); err != nil {
		return apierr.Response(err)
	}
	view, err := oauth.View(r, user, c)
	if err != nil {
		return apierr.Response(err)
	}
	return web.JSON(view)
}

func Destroy(r *web.Request) *web.Response {
	user := access.From(r).User
	id, err := r.PathInt("id")
	if err != nil {
		return access.Deny(http.StatusNotFound, "OAuth connection not found")
	}
	c, err := oauth.FindConnection(r, user, id)
	if err != nil {
		return apierr.Response(err)
	}
	if err := oauth.DeleteConnection(r, &c); err != nil {
		return apierr.Response(err)
	}
	return web.NoContent()
}
