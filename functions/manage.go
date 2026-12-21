package functions

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/tursodb"
)

var (
	slugPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)
	handlePattern = regexp.MustCompile(`(?m)^func\s+Handle\s*\(`)
	hookPattern   = regexp.MustCompile(`(?m)^func\s+Hook\s*\(`)
	secretPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)

	// ErrConflict is returned when a slug is already taken.
	ErrConflict = errors.New("conflict")
)

// Input creates or changes a function. Nil fields keep their value.
type Input struct {
	Slug        *string                `json:"slug"`
	Description *string                `json:"description"`
	Source      *string                `json:"source"`
	HTTP        *bool                  `json:"http"`
	Public      *bool                  `json:"public"`
	Enabled     *bool                  `json:"enabled"`
	Hooks       *[]models.FunctionHook `json:"hooks"`
	// Schedules are cron expressions (UTC); each firing queues a job for
	// the function's Job.
	Schedules *[]string `json:"schedules"`
	// Template starts a new function from one of Templates (its source and
	// triggers) when no source is given.
	Template *string `json:"template"`
}

// Find returns the function slug of a project.
func Find(ctx context.Context, project *models.Project, slug string) (models.Function, error) {
	fn, err := model.Query[models.Function]().WhereEq("project_id", project.ID).WhereEq("slug", slug).First(ctx)
	if errors.As(err, new(*db.NotFoundError)) {
		return fn, fmt.Errorf("%w: function %q does not exist", tursodb.ErrNotFound, slug)
	}
	return fn, err
}

// List returns a project's functions by slug.
func List(ctx context.Context, project *models.Project) ([]models.Function, error) {
	return model.Query[models.Function]().WhereEq("project_id", project.ID).OrderBy("slug").Get(ctx)
}

// Create stores a new function, using the default template when no source
// is given. A source that does not build is saved with its build_error.
func (rt *Runtime) Create(ctx context.Context, project *models.Project, in Input) (models.Function, error) {
	fn := models.Function{ProjectID: project.ID, Source: Templates[0].Source, HTTP: true, Enabled: true, Version: 1}
	fn.Hooks.V = []models.FunctionHook{}
	fn.Schedules.V = []string{}
	if in.Slug == nil {
		return fn, fmt.Errorf("%w: slug is required", tursodb.ErrInvalid)
	}
	if in.Template != nil {
		t, ok := FindTemplate(*in.Template)
		if !ok {
			return fn, fmt.Errorf("%w: unknown template %q (use one of %s)", tursodb.ErrInvalid, *in.Template, templateNames())
		}
		fn.Source, fn.HTTP, fn.Hooks.V, fn.Schedules.V = t.Source, t.HTTP, t.Hooks, t.Schedules
	} else if in.Source == nil && in.HTTP != nil && !*in.HTTP {
		fn.Source = hookTemplate
		if in.Schedules != nil && len(*in.Schedules) > 0 && in.Hooks == nil {
			fn.Source = jobTemplate
		}
	} else if in.Source != nil && in.HTTP == nil && !handlePattern.MatchString(*in.Source) &&
		(hookPattern.MatchString(*in.Source) || jobPattern.MatchString(*in.Source)) {
		// Source with only a Hook or Job doesn't serve HTTP.
		fn.HTTP = false
	}
	if err := apply(&fn, in); err != nil {
		return fn, err
	}

	taken, err := model.Query[models.Function]().WhereEq("project_id", project.ID).WhereEq("slug", fn.Slug).Exists(ctx)
	if err != nil {
		return fn, err
	}
	if taken {
		return fn, fmt.Errorf("%w: a function named %q already exists", ErrConflict, fn.Slug)
	}

	fn.BuildError = buildErrorOf(fn)
	if err := model.Create(ctx, &fn); err != nil {
		return fn, err
	}
	rt.Forget(project.Ref)
	return fn, nil
}

// Update changes a function, bumping its version when the code changes.
func (rt *Runtime) Update(ctx context.Context, project *models.Project, fn models.Function, in Input) (models.Function, error) {
	oldSlug, oldSource := fn.Slug, fn.Source
	if err := apply(&fn, in); err != nil {
		return fn, err
	}
	if fn.Slug != oldSlug {
		taken, err := model.Query[models.Function]().WhereEq("project_id", project.ID).WhereEq("slug", fn.Slug).Exists(ctx)
		if err != nil {
			return fn, err
		}
		if taken {
			return fn, fmt.Errorf("%w: a function named %q already exists", ErrConflict, fn.Slug)
		}
	}
	if fn.Source != oldSource {
		fn.Version++
	}

	fn.BuildError = buildErrorOf(fn)
	if err := model.Save(ctx, &fn); err != nil {
		return fn, err
	}
	rt.Forget(project.Ref)
	return fn, nil
}

// Delete removes a function, its logs and its jobs.
func (rt *Runtime) Delete(ctx context.Context, project *models.Project, fn models.Function) error {
	if _, err := model.Query[models.FunctionLog]().WhereEq("function_id", fn.ID).Delete(ctx); err != nil {
		return err
	}
	if _, err := model.Query[models.FunctionJob]().WhereEq("function_id", fn.ID).Delete(ctx); err != nil {
		return err
	}
	if err := model.Delete(ctx, &fn); err != nil {
		return err
	}
	rt.Forget(project.Ref)
	return nil
}

// Logs returns a function's latest log lines, newest first.
func Logs(ctx context.Context, fn models.Function, limit int) ([]models.FunctionLog, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	return model.Query[models.FunctionLog]().WhereEq("function_id", fn.ID).OrderByDesc("id").Limit(limit).Get(ctx)
}

// Secrets lists a project's secrets (values stay hidden).
func Secrets(ctx context.Context, project *models.Project) ([]models.Secret, error) {
	return model.Query[models.Secret]().WhereEq("project_id", project.ID).OrderBy("name").Get(ctx)
}

// SetSecret creates or replaces a secret.
func (rt *Runtime) SetSecret(ctx context.Context, project *models.Project, name, value string) (models.Secret, error) {
	if !secretPattern.MatchString(name) {
		return models.Secret{}, fmt.Errorf("%w: secret names use letters, digits and underscores and start with a letter or underscore", tursodb.ErrInvalid)
	}
	secret, _, err := model.UpdateOrCreate[models.Secret](ctx, db.Values{"project_id": project.ID, "name": name}, db.Values{"value": value})
	if err != nil {
		return secret, err
	}
	rt.Forget(project.Ref)
	return secret, nil
}

// DeleteSecret removes a secret.
func (rt *Runtime) DeleteSecret(ctx context.Context, project *models.Project, name string) error {
	n, err := model.Query[models.Secret]().WhereEq("project_id", project.ID).WhereEq("name", name).Delete(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("%w: secret %q does not exist", tursodb.ErrNotFound, name)
	}
	rt.Forget(project.Ref)
	return nil
}

func apply(fn *models.Function, in Input) error {
	if in.Slug != nil {
		if !slugPattern.MatchString(*in.Slug) {
			return fmt.Errorf("%w: slug must be 1-63 lowercase letters, digits, dashes or underscores", tursodb.ErrInvalid)
		}
		fn.Slug = *in.Slug
	}
	if in.Description != nil {
		fn.Description = *in.Description
	}
	if in.Source != nil {
		if len(*in.Source) > 256<<10 {
			return fmt.Errorf("%w: source is limited to 256 KiB", tursodb.ErrInvalid)
		}
		fn.Source = *in.Source
	}
	if in.HTTP != nil {
		fn.HTTP = *in.HTTP
	}
	if in.Public != nil {
		fn.Public = *in.Public
	}
	if in.Enabled != nil {
		fn.Enabled = *in.Enabled
	}
	if in.Hooks != nil {
		hooks := []models.FunctionHook{}
		for _, h := range *in.Hooks {
			if !slices.Contains(Events, h.Event) {
				return fmt.Errorf("%w: hook event %q must be one of %v", tursodb.ErrInvalid, h.Event, Events)
			}
			if h.Table != "*" && !tursodb.ValidIdent(h.Table) {
				return fmt.Errorf("%w: hook table %q must be a table name or \"*\"", tursodb.ErrInvalid, h.Table)
			}
			if !slices.Contains(hooks, h) {
				hooks = append(hooks, h)
			}
		}
		fn.Hooks.V = hooks
	}
	if in.Schedules != nil {
		schedules := []string{}
		for _, expr := range *in.Schedules {
			s, err := ParseSchedule(expr)
			if err != nil {
				return fmt.Errorf("%w: %w", tursodb.ErrInvalid, err)
			}
			if !slices.Contains(schedules, s.Expr) {
				schedules = append(schedules, s.Expr)
			}
		}
		if len(schedules) > MaxSchedules {
			return fmt.Errorf("%w: a function may have at most %d schedules", tursodb.ErrInvalid, MaxSchedules)
		}
		fn.Schedules.V = schedules
	}
	return nil
}

func templateNames() string {
	names := make([]string, len(Templates))
	for i, t := range Templates {
		names[i] = t.Name
	}
	return strings.Join(names, ", ")
}

func buildErrorOf(fn models.Function) *string {
	if err := Check(fn.Source, fn.HTTP, len(fn.Hooks.V) > 0, len(fn.Schedules.V) > 0); err != nil {
		msg := err.Error()
		return &msg
	}
	return nil
}

// Trigger is one {table, event} a function runs for, for listing which
// tables have which hooks.
type Trigger struct {
	Table      string  `json:"table"`
	Event      string  `json:"event"`
	Phase      string  `json:"phase"`
	Op         string  `json:"op"`
	Function   string  `json:"function"`
	Enabled    bool    `json:"enabled"`
	BuildError *string `json:"build_error"`
}

// Triggers lists every hook of a project's functions by table, then in the
// order they run (before, after, on) and by operation.
func Triggers(ctx context.Context, project *models.Project) ([]Trigger, error) {
	fns, err := List(ctx, project)
	if err != nil {
		return nil, err
	}
	out := []Trigger{}
	for _, fn := range fns {
		for _, h := range fn.Hooks.V {
			phase, op, _ := strings.Cut(h.Event, "_")
			out = append(out, Trigger{Table: h.Table, Event: h.Event, Phase: phase, Op: op, Function: fn.Slug, Enabled: fn.Enabled, BuildError: fn.BuildError})
		}
	}
	slices.SortStableFunc(out, func(a, b Trigger) int {
		return cmp.Or(
			strings.Compare(a.Table, b.Table),
			slices.Index(Events, a.Event)-slices.Index(Events, b.Event),
			strings.Compare(a.Function, b.Function),
		)
	})
	return out, nil
}
