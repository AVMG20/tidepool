package projects

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.laravel.com/model"

	"app/access"
	"app/models"
	"app/tursodb"
)

// NewToken describes a project or account token to create. Without scopes,
// an anon token gets models.AnonScopes and a service token every project
// scope; an account token gets every account scope.
type NewToken struct {
	Name      string     `json:"name"`
	Role      string     `json:"role"`
	Scopes    []string   `json:"scopes"`
	ExpiresAt *time.Time `json:"expires_at"`
}

// CreateToken makes a project token and returns it with its secret, which is
// not stored (except for anon keys, which are publishable).
func CreateToken(ctx context.Context, project *models.Project, in NewToken) (models.Token, string, error) {
	if in.Role == "" {
		in.Role = models.RoleService
	}
	if in.Role != models.RoleAnon && in.Role != models.RoleService {
		return models.Token{}, "", fmt.Errorf("%w: role must be anon or service", tursodb.ErrInvalid)
	}
	if len(in.Scopes) == 0 {
		in.Scopes = models.ProjectScopes
		if in.Role == models.RoleAnon {
			in.Scopes = models.AnonScopes
		}
	}
	if err := checkScopes(in.Scopes, models.ProjectScopes); err != nil {
		return models.Token{}, "", err
	}
	if in.Role == models.RoleAnon {
		if err := checkAnonScopes(in.Scopes); err != nil {
			return models.Token{}, "", err
		}
	}

	tok, secret, err := newToken(models.TokenProject, project.UserID, in)
	if err != nil {
		return models.Token{}, "", err
	}
	tok.ProjectID = &project.ID
	if in.Role == models.RoleAnon {
		tok.Plaintext = &secret
	}
	if err := model.Create(ctx, &tok); err != nil {
		return models.Token{}, "", fmt.Errorf("create token: %w", err)
	}
	return tok, secret, nil
}

// CreateAccountToken makes a personal access token (tp_pat_...) for user.
func CreateAccountToken(ctx context.Context, user *models.User, in NewToken) (models.Token, string, error) {
	if len(in.Scopes) == 0 {
		in.Scopes = models.AccountScopes
	}
	if err := checkScopes(in.Scopes, models.AccountScopes); err != nil {
		return models.Token{}, "", err
	}
	in.Role = models.RoleService

	tok, secret, err := newToken(models.TokenAccount, user.ID, in)
	if err != nil {
		return models.Token{}, "", err
	}
	if err := model.Create(ctx, &tok); err != nil {
		return models.Token{}, "", fmt.Errorf("create token: %w", err)
	}
	return tok, secret, nil
}

// Tokens lists a project's tokens.
func Tokens(ctx context.Context, project *models.Project) ([]models.Token, error) {
	return model.Query[models.Token]().WhereEq("project_id", project.ID).OrderBy("id").Get(ctx)
}

// AccountTokens lists the user's account tokens.
func AccountTokens(ctx context.Context, user *models.User) ([]models.Token, error) {
	return model.Query[models.Token]().WhereEq("user_id", user.ID).WhereEq("kind", models.TokenAccount).OrderBy("id").Get(ctx)
}

// DeleteToken revokes one of the project's tokens.
func DeleteToken(ctx context.Context, project *models.Project, id int64) error {
	n, err := model.Query[models.Token]().WhereEq("project_id", project.ID).WhereEq("id", id).Delete(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("%w: token %d", tursodb.ErrNotFound, id)
	}
	return nil
}

// DeleteAccountToken revokes one of the user's account tokens.
func DeleteAccountToken(ctx context.Context, user *models.User, id int64) error {
	n, err := model.Query[models.Token]().WhereEq("user_id", user.ID).WhereEq("kind", models.TokenAccount).WhereEq("id", id).Delete(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("%w: token %d", tursodb.ErrNotFound, id)
	}
	return nil
}

func newToken(kind string, userID int64, in NewToken) (models.Token, string, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 100 {
		return models.Token{}, "", fmt.Errorf("%w: a token needs a name of at most 100 characters", tursodb.ErrInvalid)
	}
	secret, hash := models.NewTokenSecret(kind, in.Role)
	tok := models.Token{
		UserID:    userID,
		Kind:      kind,
		Role:      in.Role,
		Name:      name,
		Prefix:    secret[:strings.LastIndex(secret, "_")+5],
		Hash:      hash,
		ExpiresAt: in.ExpiresAt,
	}
	tok.Scopes.V = slices.Compact(slices.Sorted(slices.Values(in.Scopes)))
	return tok, secret, nil
}

// ErrAnonScope refuses a scope an anon key may not hold.
var ErrAnonScope = errors.New("scope not allowed on an anon key")

func checkAnonScopes(scopes []string) error {
	var bad []string
	for _, s := range scopes {
		if !slices.Contains(models.AnonAllowedScopes, s) {
			bad = append(bad, s)
		}
	}
	if len(bad) == 0 {
		return nil
	}
	return fmt.Errorf("%w: anon keys are public (they ship to browsers), so they may only hold %s; %s needs a service key, kept on a server",
		ErrAnonScope, strings.Join(models.AnonAllowedScopes, ", "), strings.Join(bad, ", "))
}

func checkScopes(scopes, allowed []string) error {
	for _, s := range scopes {
		if !slices.Contains(allowed, s) {
			return fmt.Errorf("%w: unknown scope %q (use any of %s)", tursodb.ErrInvalid, s, strings.Join(allowed, ", "))
		}
	}
	return nil
}

// CanManage reports whether the caller may manage keys and the project
// itself: a signed-in user, an account token or the dashboard's service JWT,
// but never a project token or an end user.
func CanManage(p *access.Principal) bool {
	switch {
	case p == nil:
		return false
	case p.EndUser != nil:
		return p.EndUser.Role == models.RoleService
	case p.Token != nil:
		return p.Token.Kind == models.TokenAccount
	}
	return p.User != nil
}
