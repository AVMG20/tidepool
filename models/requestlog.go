package models

import (
	"time"

	"go.laravel.com/model"
)

// RequestLog is a failed request (status 400 or more) to one of a project's
// client APIs: REST, auth, storage or functions.
type RequestLog struct {
	model.Model

	ID         int64     `json:"id"`
	ProjectID  int64     `json:"project_id"`
	Method     string    `json:"method"`
	Path       string    `json:"path"`
	Status     int64     `json:"status"`
	Message    string    `json:"message"`
	DurationMS float64   `json:"duration_ms"`
	Surface    string    `json:"surface"`
	Role       string    `json:"role"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}
