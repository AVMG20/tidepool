// Package projects holds the project lifecycle shared by the dashboard, the
// management API and MCP: creating and deleting projects with their Turso
// database, keys and files, and summarising what they hold.
package projects

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/model"

	"app/endusers"
	"app/models"
	"app/quotas"
	"app/services"
	"app/tursodb"
)

// Create makes a project for user: its row, its Turso database, an anon key
// (kept in plaintext so the dashboard can show it) and a service key whose
// secret is only ever returned here. It fails with quotas.ErrProjects when
// the user has reached their project limit.
func Create(ctx context.Context, user *models.User, name string) (models.Project, string, string, error) {
	name, err := cleanName(name)
	if err != nil {
		return models.Project{}, "", "", err
	}
	if err := quotas.CheckProjects(ctx, user); err != nil {
		return models.Project{}, "", "", err
	}

	project := models.Project{UserID: user.ID, Ref: models.NewRef(), Name: name, JWTSecret: newSecret()}
	if err := model.Create(ctx, &project); err != nil {
		return models.Project{}, "", "", fmt.Errorf("create project: %w", err)
	}

	anon, service, err := provision(ctx, &project)
	if err != nil {
		return models.Project{}, "", "", errors.Join(err, Delete(ctx, &project))
	}
	return project, anon, service, nil
}

// Delete removes the project, its keys and metadata, its database, its
// backups and its files.
func Delete(ctx context.Context, project *models.Project) error {
	if err := model.Delete(ctx, project); err != nil {
		return fmt.Errorf("delete project: %w", err)
	}
	svc := services.From(ctx)
	return errors.Join(svc.Turso.Delete(project.Ref), svc.Objects.RemoveProject(project.Ref), svc.Backups.RemoveProject(project.Ref))
}

// Rename changes the project's display name.
func Rename(ctx context.Context, project *models.Project, name string) error {
	name, err := cleanName(name)
	if err != nil {
		return err
	}
	project.Name = name
	return model.Save(ctx, project)
}

// List returns the user's projects by name.
func List(ctx context.Context, user *models.User) ([]models.Project, error) {
	return model.Query[models.Project]().WhereEq("user_id", user.ID).OrderBy("name").OrderBy("id").Get(ctx)
}

// Find returns the user's project with ref, or a not-found error.
func Find(ctx context.Context, user *models.User, ref string) (models.Project, error) {
	p, err := model.Query[models.Project]().WhereEq("user_id", user.ID).WhereEq("ref", ref).First(ctx)
	if err != nil {
		return p, fmt.Errorf("%w: project %q", tursodb.ErrNotFound, ref)
	}
	return p, nil
}

// DB opens the project's Turso database.
func DB(ctx context.Context, project *models.Project) (*tursodb.DB, error) {
	return services.From(ctx).Turso.Open(ctx, project.Ref)
}

// Stats summarises what a project holds.
type Stats struct {
	Tables    int   `json:"tables"`
	Rows      int64 `json:"rows"`
	SizeBytes int64 `json:"size_bytes"`
	Functions int   `json:"functions"`
	Webhooks  int   `json:"webhooks"`
	Buckets   int   `json:"buckets"`
	Users     int64 `json:"users"`
}

func ProjectStats(ctx context.Context, project *models.Project) (Stats, error) {
	db, err := DB(ctx, project)
	if err != nil {
		return Stats{}, err
	}
	tables, err := db.Tables(ctx)
	if err != nil {
		return Stats{}, err
	}

	s := Stats{Tables: len(tables), SizeBytes: db.Size()}
	for _, t := range tables {
		if t.Type == "table" {
			s.Rows += t.RowCount
		}
	}
	if s.Users, err = endusers.Count(ctx, db); err != nil {
		return Stats{}, err
	}
	if s.Functions, err = model.Query[models.Function]().WhereEq("project_id", project.ID).Count(ctx); err != nil {
		return Stats{}, err
	}
	if s.Webhooks, err = model.Query[models.Webhook]().WhereEq("project_id", project.ID).Count(ctx); err != nil {
		return Stats{}, err
	}
	if s.Buckets, err = model.Query[models.Bucket]().WhereEq("project_id", project.ID).Count(ctx); err != nil {
		return Stats{}, err
	}
	return s, nil
}

// Summary is a project as the projects list shows it.
type Summary struct {
	Ref       string    `json:"ref"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	Tables    int       `json:"tables"`
	SizeBytes int64     `json:"size_bytes"`
}

// Summaries lists the user's projects with their table count and size.
func Summaries(ctx context.Context, user *models.User) ([]Summary, error) {
	list, err := List(ctx, user)
	if err != nil {
		return nil, err
	}
	out := make([]Summary, len(list))
	for i, p := range list {
		out[i] = Summary{Ref: p.Ref, Name: p.Name, CreatedAt: p.CreatedAt}
		db, err := DB(ctx, &p)
		if err != nil {
			continue
		}
		out[i].SizeBytes = db.Size()
		if names, err := db.TableNames(ctx); err == nil {
			out[i].Tables = len(names)
		}
	}
	return out, nil
}

func provision(ctx context.Context, project *models.Project) (anon, service string, err error) {
	if _, err := services.From(ctx).Turso.Create(ctx, project.Ref); err != nil {
		return "", "", fmt.Errorf("create database: %w", err)
	}
	if _, anon, err = CreateToken(ctx, project, NewToken{Name: "anon", Role: models.RoleAnon}); err != nil {
		return "", "", err
	}
	if _, service, err = CreateToken(ctx, project, NewToken{Name: "service", Role: models.RoleService}); err != nil {
		return "", "", err
	}
	return anon, service, nil
}

func cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 64 {
		return "", fmt.Errorf("%w: a project name must be 1-64 characters", tursodb.ErrInvalid)
	}
	return name, nil
}

func newSecret() string {
	b := make([]byte, 32)
	rand.Read(b)
	return hex.EncodeToString(b)
}
