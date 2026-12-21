// Package dashboard renders project pages with the props every project page
// shares: the project, the project switcher list and a short-lived service
// JWT the frontend uses to call the management, REST and realtime APIs.
package dashboard

import (
	"strings"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/access"
	"app/models"
	"app/projects"
)

const TokenTTL = 12 * time.Hour

// Render renders a page under /project/{ref}. The route must run
// auth.Authenticate{} and access.Project{}.
func Render(r *web.Request, page string, props inertia.Props) *web.Response {
	shared, err := Props(r)
	if err != nil {
		return web.Fail(err)
	}
	for k, v := range props {
		shared[k] = v
	}
	return inertia.Render(page, shared)
}

// Props returns the shared project props for the current request.
func Props(r *web.Request) (inertia.Props, error) {
	p := access.From(r)
	project := p.Project

	owned, err := model.Query[models.Project]().Where("user_id", "=", project.UserID).OrderBy("name").Get(r)
	if err != nil {
		return nil, err
	}
	switcher := make([]map[string]string, len(owned))
	for i, pr := range owned {
		switcher[i] = map[string]string{"ref": pr.Ref, "name": pr.Name}
	}

	anonKey := ""
	anon, err := model.Query[models.Token]().
		Where("project_id", "=", project.ID).
		Where("role", "=", models.RoleAnon).
		WhereNotNull("plaintext").
		OrderBy("id").
		First(r)
	if err == nil && anon.Plaintext != nil {
		anonKey = *anon.Plaintext
	}

	token, err := access.SignJWT(project, map[string]any{"sub": "dashboard", "role": models.RoleService}, TokenTTL)
	if err != nil {
		return nil, err
	}
	features, err := projects.FeatureStates(r, project)
	if err != nil {
		return nil, err
	}

	return inertia.Props{
		"project": map[string]any{
			"ref":        project.Ref,
			"name":       project.Name,
			"created_at": project.CreatedAt,
			"api_url":    BaseURL(r),
			"anon_key":   anonKey,
			"features":   features,
		},
		"projects": switcher,
		"token":    token,
	}, nil
}

// BaseURL is the public origin of this Tidepool install (APP_URL).
func BaseURL(r *web.Request) string {
	return strings.TrimRight(config.From(r).App.URL, "/")
}
