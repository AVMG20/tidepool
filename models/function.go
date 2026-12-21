package models

import (
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// FunctionHook attaches a function to row writes on a table. Event is one of
// before_insert, before_update, before_delete, after_insert, after_update,
// after_delete. Table "*" matches every table.
type FunctionHook struct {
	Table string `json:"table"`
	Event string `json:"event"`
}

// Function is Go source run by the functions runtime. With HTTP set it
// answers at /functions/v1/{ref}/{slug}; its hooks run on row writes.
type Function struct {
	model.Model

	ID          int64                   `json:"id"`
	ProjectID   int64                   `json:"project_id"`
	Slug        string                  `json:"slug"`
	Description string                  `json:"description"`
	Source      string                  `json:"source"`
	HTTP        bool                    `json:"http" db:"http"`
	Public      bool                    `json:"public"`
	Hooks       db.JSON[[]FunctionHook] `json:"hooks"`
	Enabled     bool                    `json:"enabled"`
	Version     int64                   `json:"version"`
	BuildError  *string                 `json:"build_error"`
	CreatedAt   time.Time               `json:"created_at"`
	UpdatedAt   time.Time               `json:"updated_at"`
}

// FunctionLog is one invocation or log line of a function.
type FunctionLog struct {
	model.Model

	ID         int64     `json:"id"`
	ProjectID  int64     `json:"project_id"`
	FunctionID int64     `json:"function_id"`
	Trigger    string    `json:"trigger"`
	Level      string    `json:"level"`
	Message    string    `json:"message"`
	Status     int64     `json:"status"`
	DurationMS float64   `json:"duration_ms"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// Secret is a project environment variable that functions read with
// tidepool.Env. Values are never sent to the dashboard after saving.
type Secret struct {
	model.Model

	ID        int64     `json:"id"`
	ProjectID int64     `json:"project_id"`
	Name      string    `json:"name"`
	Value     string    `json:"-"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
