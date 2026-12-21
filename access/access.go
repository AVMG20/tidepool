// Package access decides who is calling and what they may do. The dashboard
// authenticates with the session; agents and apps send a token or an
// end-user JWT as "Authorization: Bearer ..." (or an "apikey" header).
package access

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/tursodb"
)

// Principal is the caller of a request.
type Principal struct {
	User    *models.User    // the account owner, when known
	Token   *models.Token   // the API token used, if any
	EndUser *EndUser        // the project end user, for end-user JWTs
	Project *models.Project // set by the Project and Client middleware
}

// EndUser is a project's own user, or the dashboard acting through a JWT
// with Role "service".
type EndUser struct {
	ID     string         `json:"id"`
	Email  string         `json:"email"`
	Role   string         `json:"role"` // authenticated or service
	Claims map[string]any `json:"claims"`
}

var EndUserScopes = []string{models.ScopeDataRead, models.ScopeDataWrite, models.ScopeRealtime}

// Can reports whether the principal holds scope.
func (p *Principal) Can(scope string) bool {
	switch {
	case p.EndUser != nil && p.EndUser.Role == models.RoleService:
		return true
	case p.EndUser != nil:
		return slices.Contains(EndUserScopes, scope)
	case p.Token == nil:
		return p.User != nil
	case p.Token.Kind == models.TokenAccount:
		return slices.Contains(models.ProjectScopes, scope) || p.Token.Can(scope)
	}
	return p.Token.Can(scope)
}

// Role is the tursodb actor role: service, anon or authenticated.
func (p *Principal) Role() string {
	switch {
	case p.EndUser != nil:
		return p.EndUser.Role
	case p.Token != nil && p.Token.Role == models.RoleAnon:
		return models.RoleAnon
	}
	return models.RoleService
}

// Actor describes the principal to the data plane.
func (p *Principal) Actor(source string) tursodb.Actor {
	a := tursodb.Actor{Role: p.Role(), Source: source}
	if p.EndUser != nil {
		a.UserID = p.EndUser.ID
		a.Claims = p.EndUser.Claims
	}
	return a
}

type contextKey struct{}

func From(ctx context.Context) *Principal {
	p, _ := ctx.Value(contextKey{}).(*Principal)
	return p
}

func with(r *web.Request, p *Principal) *web.Request {
	return r.WithContext(context.WithValue(r.Context(), contextKey{}, p))
}

// Account requires a signed-in dashboard user or an account token.
type Account struct{}

func (Account) Handle(r *web.Request, next web.Next) *web.Response {
	if u := models.CurrentUser(r); u != nil {
		return next(with(r, &Principal{User: u}))
	}

	tok, user, err := tokenFor(r, Bearer(r))
	if err != nil || tok.Kind != models.TokenAccount {
		return deny(http.StatusUnauthorized, "an account token or signed-in session is required")
	}
	return next(with(r, &Principal{User: user, Token: tok}))
}

// Project resolves the {ref} route parameter to a project the caller owns,
// for the dashboard (session) and the management API (account token, project
// token, or the dashboard's short-lived service JWT).
type Project struct{}

func (Project) Handle(r *web.Request, next web.Next) *web.Response {
	project, err := projectByRef(r, r.PathValue("ref"))
	if err != nil {
		return deny(http.StatusNotFound, "project not found")
	}

	if u := models.CurrentUser(r); u != nil {
		if u.ID != project.UserID {
			return deny(http.StatusNotFound, "project not found")
		}
		return next(with(r, &Principal{User: u, Project: project}))
	}

	p, ok := tokenPrincipal(r, project)
	if !ok || (p.EndUser != nil && p.EndUser.Role != models.RoleService) {
		return deny(http.StatusUnauthorized, "a valid token for this project is required")
	}
	return next(with(r, p))
}

// Client resolves {ref} for the public project surfaces (REST, auth,
// realtime, functions, MCP). It accepts project tokens, the owner's account
// tokens and end-user JWTs. Requests without a key continue with no
// principal; use Scope to require one.
type Client struct{}

func (Client) Handle(r *web.Request, next web.Next) *web.Response {
	project, err := projectByRef(r, r.PathValue("ref"))
	if err != nil {
		return deny(http.StatusNotFound, "project not found")
	}
	if Bearer(r) == "" {
		return next(with(r, &Principal{Project: project}))
	}
	p, ok := tokenPrincipal(r, project)
	if !ok {
		return deny(http.StatusUnauthorized, "invalid API key or JWT for this project")
	}
	return next(with(r, p))
}

// Scope requires the principal to hold a scope.
type Scope string

func (s Scope) Handle(r *web.Request, next web.Next) *web.Response {
	p := From(r)
	if p == nil || (p.User == nil && p.Token == nil && p.EndUser == nil) {
		return deny(http.StatusUnauthorized, "missing API key: send Authorization: Bearer <key>")
	}
	if !p.Can(string(s)) {
		return deny(http.StatusForbidden, "this key lacks the "+string(s)+" scope")
	}
	return next(r)
}

// Bearer returns the key the request carries, from the Authorization
// header, the apikey header, or the apikey query parameter.
func Bearer(r *web.Request) string {
	if h := r.Header.Get("Authorization"); h != "" {
		if v, ok := strings.CutPrefix(h, "Bearer "); ok {
			return strings.TrimSpace(v)
		}
	}
	if h := r.Header.Get("apikey"); h != "" {
		return strings.TrimSpace(h)
	}
	return r.URL.Query().Get("apikey")
}

// Deny is the JSON error every Tidepool API returns: {"error": {"code", "message"}}.
func Deny(status int, message string) *web.Response {
	return deny(status, message)
}

func deny(status int, message string) *web.Response {
	codes := map[int]string{400: "bad_request", 401: "unauthorized", 403: "forbidden", 404: "not_found", 405: "method_not_allowed", 409: "conflict",
		413: "payload_too_large", 415: "unsupported_media_type", 422: "unprocessable", 429: "too_many_requests", 500: "server_error"}
	code := codes[status]
	if code == "" {
		code = "error"
	}
	return web.JSON(map[string]any{"error": map[string]any{"code": code, "message": message}}).WithStatus(status)
}

func projectByRef(ctx context.Context, ref string) (*models.Project, error) {
	if ref == "" {
		return nil, errors.New("missing ref")
	}
	p, err := model.Query[models.Project]().Where("ref", "=", ref).First(ctx)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func tokenPrincipal(r *web.Request, project *models.Project) (*Principal, bool) {
	key := Bearer(r)
	if key == "" {
		return nil, false
	}

	if strings.Count(key, ".") == 2 {
		eu, err := VerifyJWT(project, key)
		if err != nil {
			return nil, false
		}
		return &Principal{EndUser: eu, Project: project}, true
	}

	tok, user, err := tokenFor(r, key)
	if err != nil || user.ID != project.UserID {
		return nil, false
	}
	if tok.Kind == models.TokenProject && (tok.ProjectID == nil || *tok.ProjectID != project.ID) {
		return nil, false
	}
	return &Principal{User: user, Token: tok, Project: project}, true
}

func tokenFor(ctx context.Context, secret string) (*models.Token, *models.User, error) {
	if !strings.HasPrefix(secret, "tp_") {
		return nil, nil, errors.New("not a token")
	}
	tok, err := model.Query[models.Token]().Where("hash", "=", models.HashToken(secret)).First(ctx)
	if err != nil {
		return nil, nil, err
	}
	if tok.Expired() {
		return nil, nil, errors.New("token expired")
	}
	user, err := model.Find[models.User](ctx, tok.UserID)
	if err != nil {
		return nil, nil, err
	}

	if tok.LastUsedAt == nil || time.Since(*tok.LastUsedAt) > time.Minute {
		now := time.Now()
		tok.LastUsedAt = &now
		_ = model.Save(ctx, &tok)
	}
	return &tok, &user, nil
}
