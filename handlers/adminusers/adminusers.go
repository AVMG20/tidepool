// Package adminusers lets admins change users' quotas and remove users.
package adminusers

import (
	"net/http"

	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/admin"
	"app/models"
	"app/quotas"
)

// Limits are a user's overrides; null goes back to the install's default.
type Limits struct {
	QuotaBytes  validation.Sometimes[*int64] `json:"quota_bytes"`
	MaxProjects validation.Sometimes[*int64] `json:"max_projects"`
}

func (f *Limits) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.QuotaBytes, rule.Min(0)),
		rule.Field(&f.MaxProjects, rule.Min(0)),
	)
}

func Update(r *web.Request) *web.Response {
	user, res := find(r)
	if res != nil {
		return res
	}
	form, err := r.Validate[Limits]()
	if err != nil {
		return web.Fail(err)
	}

	if v, ok := form.QuotaBytes.Get(); ok {
		user.QuotaBytes = v
	}
	if v, ok := form.MaxProjects.Get(); ok {
		user.MaxProjects = v
	}
	if err := model.Save(r, &user); err != nil {
		return web.Fail(err)
	}
	quotas.Forget(r, user.ID)

	summary, err := admin.Summary(r, &user)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(summary)
}

// Destroy removes a user and all of their projects. Admins can't remove
// themselves.
func Destroy(r *web.Request) *web.Response {
	user, res := find(r)
	if res != nil {
		return res
	}
	if user.ID == models.CurrentUser(r).ID {
		return web.Abortf(http.StatusUnprocessableEntity, "You can't delete your own account here.")
	}

	if err := admin.DeleteUser(r, &user); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func find(r *web.Request) (models.User, *web.Response) {
	id, err := r.PathInt("id")
	if err != nil {
		return models.User{}, web.Fail(err)
	}
	user, err := model.Find[models.User](r, id)
	if err != nil {
		return user, web.Fail(err)
	}
	return user, nil
}
