package models

import (
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// Bucket is a folder of stored files in a project. Objects in a public
// bucket (and their image renders) can be read without a key.
// AllowedMimeTypes may hold wildcards like "image/*"; empty allows any type.
type Bucket struct {
	model.Model

	ID               int64             `json:"id"`
	ProjectID        int64             `json:"project_id"`
	Name             string            `json:"name"`
	Public           bool              `json:"public"`
	FileSizeLimit    *int64            `json:"file_size_limit"`
	AllowedMimeTypes db.JSON[[]string] `json:"allowed_mime_types"`
	CreatedAt        time.Time         `json:"created_at"`
	UpdatedAt        time.Time         `json:"updated_at"`
}
