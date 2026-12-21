package models

import (
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// Webhook POSTs committed row changes to URL. Table "*" matches every
// table; Events holds INSERT, UPDATE and/or DELETE.
type Webhook struct {
	model.Model

	ID        int64                      `json:"id"`
	ProjectID int64                      `json:"project_id"`
	Name      string                     `json:"name"`
	URL       string                     `json:"url" db:"url"`
	Table     string                     `json:"table" db:"table_name"`
	Events    db.JSON[[]string]          `json:"events"`
	Headers   db.JSON[map[string]string] `json:"headers"`
	Secret    string                     `json:"-"`
	Enabled   bool                       `json:"enabled"`
	CreatedAt time.Time                  `json:"created_at"`
	UpdatedAt time.Time                  `json:"updated_at"`
}

type WebhookDelivery struct {
	model.Model

	ID         int64     `json:"id"`
	WebhookID  int64     `json:"webhook_id"`
	ProjectID  int64     `json:"project_id"`
	Event      string    `json:"event"`
	Payload    string    `json:"payload"`
	StatusCode *int64    `json:"status_code"`
	Response   *string   `json:"response"`
	Error      *string   `json:"error"`
	Attempt    int64     `json:"attempt"`
	DurationMS float64   `json:"duration_ms"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}
