package models

import (
	"encoding/json"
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
// answers at /functions/v1/{ref}/{slug}; its hooks run on row writes. Tests
// is optional Go source with its tests, "" when it has none.
type Function struct {
	model.Model

	ID          int64                   `json:"id"`
	ProjectID   int64                   `json:"project_id"`
	Slug        string                  `json:"slug"`
	Description string                  `json:"description"`
	Source      string                  `json:"source"`
	Tests       string                  `json:"tests"`
	HTTP        bool                    `json:"http" db:"http"`
	Public      bool                    `json:"public"`
	Hooks       db.JSON[[]FunctionHook] `json:"hooks"`
	Schedules   db.JSON[[]string]       `json:"schedules"`
	Enabled     bool                    `json:"enabled"`
	Version     int64                   `json:"version"`
	BuildError  *string                 `json:"build_error"`
	CreatedAt   time.Time               `json:"created_at"`
	UpdatedAt   time.Time               `json:"updated_at"`
}

// Job statuses. A job is pending until a worker claims it, running while
// its Job runs, and failed once it used up its attempts. Successful jobs are
// deleted, except schedule firings: they are kept as done for a few minutes
// to dedupe the firing, and never listed.
const (
	JobPending = "pending"
	JobRunning = "running"
	JobFailed  = "failed"
	JobDone    = "done"
)

// FunctionJob is a queued run of a function's Job: queued by ctx.Queue, the
// API, or a schedule firing (Schedule set, UniqueKey deduping the firing).
type FunctionJob struct {
	model.Model

	ID          int64                    `json:"id"`
	ProjectID   int64                    `json:"project_id"`
	FunctionID  int64                    `json:"function_id"`
	Schedule    string                   `json:"schedule"`
	Payload     db.JSON[json.RawMessage] `json:"payload"`
	Status      string                   `json:"status"`
	Attempts    int64                    `json:"attempts"`
	MaxAttempts int64                    `json:"max_attempts"`
	RunAt       time.Time                `json:"run_at"`
	StartedAt   *time.Time               `json:"started_at"`
	LastError   *string                  `json:"last_error"`
	UniqueKey   *string                  `json:"-"`
	CreatedAt   time.Time                `json:"created_at"`
	UpdatedAt   time.Time                `json:"updated_at"`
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
