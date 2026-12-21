package models

import (
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// Bucket access rules. ReadAccess is one of public, authenticated, owner or
// service; WriteAccess one of authenticated, owner or service. "owner"
// means an end user's own folder: object names that start with
// "{user_id}/". The service role (service keys, the dashboard, account
// tokens) always has access.
const (
	AccessPublic        = "public"
	AccessAuthenticated = "authenticated"
	AccessOwner         = "owner"
	AccessService       = "service"
)

var (
	ReadAccessRules  = []string{AccessPublic, AccessAuthenticated, AccessOwner, AccessService}
	WriteAccessRules = []string{AccessOwner, AccessAuthenticated, AccessService}
)

// Bucket is a folder of stored files in a project with its own access
// rules and abuse limits. Public mirrors ReadAccess "public".
// AllowedMimeTypes may hold wildcards like "image/*"; empty allows any type.
//
// A nil limit uses the default from the objects package; 0 means no limit
// (for FileSizeLimit: up to the install-wide upload ceiling).
type Bucket struct {
	model.Model

	ID                     int64             `json:"id"`
	ProjectID              int64             `json:"project_id"`
	Name                   string            `json:"name"`
	Public                 bool              `json:"public"`
	ReadAccess             string            `json:"read_access"`
	WriteAccess            string            `json:"write_access"`
	FileSizeLimit          *int64            `json:"file_size_limit"`
	AllowedMimeTypes       db.JSON[[]string] `json:"allowed_mime_types"`
	UserUploadsPerMinute   *int64            `json:"user_uploads_per_minute"`
	BucketUploadsPerMinute *int64            `json:"bucket_uploads_per_minute"`
	MaxObjectsPerUser      *int64            `json:"max_objects_per_user"`
	MaxBytesPerUser        *int64            `json:"max_bytes_per_user"`
	CreatedAt              time.Time         `json:"created_at"`
	UpdatedAt              time.Time         `json:"updated_at"`
}

// StorageObject records who uploaded a stored file, for per-user limits.
// The files themselves live on disk.
type StorageObject struct {
	model.Model

	ID        int64     `json:"id"`
	BucketID  int64     `json:"bucket_id"`
	Name      string    `json:"name"`
	OwnerID   *string   `json:"owner_id"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
