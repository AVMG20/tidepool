// Package apierr renders errors in Tidepool's JSON error envelope,
// {"error": {"code", "message"}}, and maps data-plane errors to statuses.
package apierr

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/access"
	"app/endusers"
	"app/objects"
	"app/projects"
	"app/quotas"
	"app/tursodb"
)

// New is an error response with an explicit code, such as "invalid_credentials".
func New(status int, code, message string) *web.Response {
	return web.JSON(map[string]any{"error": map[string]any{"code": code, "message": message}}).WithStatus(status)
}

// Response maps an error from the data plane or the control plane to its
// status: rejected writes keep their hook's status, statement errors are 400
// with statement_index, missing things are 404, duplicates 409, and files
// that are too large or of the wrong type 413 and 415, and exceeded quotas
// 507 (storage) or 403 (projects) with code quota_exceeded, and per-user
// bucket limits 403 with code limit_exceeded.
// Other database errors are blamed on the request (400).
func Response(err error) *web.Response {
	if rejected, ok := tursodb.IsRejected(err); ok {
		status := rejected.Status
		if status == 0 {
			status = http.StatusUnprocessableEntity
		}
		return New(status, "rejected", rejected.Message)
	}

	var readOnly *tursodb.ReadOnlyError
	if errors.As(err, &readOnly) {
		return New(http.StatusBadRequest, "read_only_column", readOnly.Error())
	}

	var invalid *tursodb.ValidationError
	if errors.As(err, &invalid) {
		body := map[string]any{"code": "validation_failed", "message": invalid.Error(), "fields": invalid.Fields}
		if invalid.Row >= 0 {
			body["row"] = invalid.Row
		}
		return web.JSON(map[string]any{"error": body}).WithStatus(http.StatusUnprocessableEntity)
	}

	var stmt *tursodb.StatementError
	if errors.As(err, &stmt) {
		return web.JSON(map[string]any{"error": Statement(stmt)}).WithStatus(http.StatusBadRequest)
	}

	switch {
	case errors.Is(err, quotas.ErrStorage):
		return New(http.StatusInsufficientStorage, "quota_exceeded", err.Error())
	case errors.Is(err, quotas.ErrProjects):
		return New(http.StatusForbidden, "quota_exceeded", err.Error())
	case errors.Is(err, objects.ErrTooLarge):
		return access.Deny(http.StatusRequestEntityTooLarge, err.Error())
	case errors.Is(err, objects.ErrLimit):
		return New(http.StatusForbidden, "limit_exceeded", err.Error())
	case errors.Is(err, objects.ErrMimeType) || errors.Is(err, objects.ErrNotImage):
		return access.Deny(http.StatusUnsupportedMediaType, err.Error())
	case errors.Is(err, projects.ErrAnonScope):
		return New(http.StatusUnprocessableEntity, "invalid_scope", err.Error())
	case errors.Is(err, endusers.ErrExists):
		return access.Deny(http.StatusConflict, err.Error())
	case errors.Is(err, endusers.ErrInvalidGrant):
		return New(http.StatusBadRequest, "invalid_grant", err.Error())
	case errors.Is(err, endusers.ErrCredentials):
		return New(http.StatusBadRequest, "invalid_credentials", err.Error())
	case errors.Is(err, tursodb.ErrNotFound) || db.IsNotFound(err):
		return access.Deny(http.StatusNotFound, err.Error())
	case errors.Is(err, tursodb.ErrInvalid):
		return access.Deny(http.StatusBadRequest, err.Error())
	case strings.Contains(err.Error(), "FOREIGN KEY constraint failed"):
		return New(http.StatusBadRequest, "foreign_key_violation", "FOREIGN KEY constraint failed: a referenced row doesn't exist, or other rows still reference the row being deleted")
	case strings.Contains(err.Error(), "UNIQUE constraint failed"):
		return access.Deny(http.StatusConflict, err.Error())
	}
	return access.Deny(http.StatusBadRequest, err.Error())
}

// Statement is the error object of a failed SQL statement.
func Statement(err *tursodb.StatementError) map[string]any {
	return map[string]any{"code": "sql_error", "message": err.Err.Error(), "statement_index": err.Index}
}

// Decode reads a JSON request body into T, answering 400 when it's malformed.
func Decode[T any](r *web.Request) (T, *web.Response) {
	var v T
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return v, access.Deny(http.StatusBadRequest, "could not read the request body")
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return v, access.Deny(http.StatusBadRequest, "the request body must be JSON")
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return v, access.Deny(http.StatusBadRequest, "invalid JSON body: "+err.Error())
	}
	return v, nil
}
