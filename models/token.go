package models

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// Token kinds. Account tokens act for a user across all of their projects
// (and may create projects); project tokens act within one project.
const (
	TokenAccount = "account"
	TokenProject = "project"
)

// Project token roles. anon is the publishable key a browser app may hold;
// service is a secret key that acts with full access within its scopes.
const (
	RoleAnon    = "anon"
	RoleService = "service"
)

// Scopes. Account tokens use the projects:* scopes; project tokens use the rest.
const (
	ScopeProjectsRead   = "projects:read"
	ScopeProjectsCreate = "projects:create"
	ScopeProjectsDelete = "projects:delete"
	ScopeDataRead       = "data:read"
	ScopeDataWrite      = "data:write"
	ScopeSchemaWrite    = "schema:write"
	ScopeSQL            = "sql"
	ScopeFunctions      = "functions:write"
	ScopeWebhooks       = "webhooks:write"
	ScopeRealtime       = "realtime"
	ScopeAuthAdmin      = "auth:admin"
)

var (
	AccountScopes = []string{ScopeProjectsRead, ScopeProjectsCreate, ScopeProjectsDelete}
	ProjectScopes = []string{ScopeDataRead, ScopeDataWrite, ScopeSchemaWrite, ScopeSQL, ScopeFunctions, ScopeWebhooks, ScopeRealtime, ScopeAuthAdmin}
	AnonScopes    = []string{ScopeDataRead, ScopeRealtime}
	// AnonAllowedScopes are the only scopes an anon key may hold: it ships
	// to browsers, so anything that bypasses hooks (sql, schema:write, ...)
	// would hand the project to anyone who opens the app.
	AnonAllowedScopes = []string{ScopeDataRead, ScopeDataWrite, ScopeRealtime}
)

// Token is an API key. Only a SHA-256 hash of the secret is stored, except
// for anon keys, which are publishable and kept in Plaintext for display.
// An account token holds every project scope on each project its user owns.
type Token struct {
	model.Model

	ID         int64             `json:"id"`
	UserID     int64             `json:"user_id"`
	ProjectID  *int64            `json:"project_id"`
	Kind       string            `json:"kind"`
	Role       string            `json:"role"`
	Name       string            `json:"name"`
	Prefix     string            `json:"prefix"`
	Hash       string            `json:"-"`
	Plaintext  *string           `json:"plaintext,omitempty"`
	Scopes     db.JSON[[]string] `json:"scopes"`
	LastUsedAt *time.Time        `json:"last_used_at"`
	ExpiresAt  *time.Time        `json:"expires_at"`
	CreatedAt  time.Time         `json:"created_at"`
	UpdatedAt  time.Time         `json:"updated_at"`
}

func (t Token) Can(scope string) bool {
	if t.Role == RoleAnon && !slices.Contains(AnonAllowedScopes, scope) {
		return false
	}
	return slices.Contains(t.Scopes.V, scope)
}

func (t Token) Expired() bool {
	return t.ExpiresAt != nil && t.ExpiresAt.Before(time.Now())
}

// NewTokenSecret returns a fresh secret such as "tp_sk_..." and its hash.
func NewTokenSecret(kind, role string) (secret, hash string) {
	prefix := "tp_pat_"
	if kind == TokenProject {
		prefix = "tp_sk_"
		if role == RoleAnon {
			prefix = "tp_anon_"
		}
	}
	secret = prefix + randomString("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789", 40)
	return secret, HashToken(secret)
}

func HashToken(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}
