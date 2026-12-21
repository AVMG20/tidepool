package models

import (
	"time"

	"go.laravel.com/model"
)

// SavedQuery is a named snippet in a project's SQL editor.
type SavedQuery struct {
	model.Model

	ID        int64     `json:"id"`
	ProjectID int64     `json:"project_id"`
	Name      string    `json:"name"`
	SQL       string    `json:"sql" db:"sql"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
