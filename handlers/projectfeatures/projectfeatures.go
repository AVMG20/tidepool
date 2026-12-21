// Package projectfeatures switches a project's optional dashboard sections
// on and off. The APIs behind them work either way.
package projectfeatures

import (
	"net/http"

	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/projects"
)

func Show(r *web.Request) *web.Response {
	states, err := projects.FeatureStates(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(states)
}

func Update(r *web.Request) *web.Response {
	p := access.From(r)
	if !projects.CanManage(p) {
		return access.Deny(http.StatusForbidden, "project keys cannot change the project's features")
	}
	in, res := apierr.Decode[map[string]bool](r)
	if res != nil {
		return res
	}

	if err := projects.SetFeatures(r, p.Project, in); err != nil {
		return apierr.Response(err)
	}

	return Show(r)
}
