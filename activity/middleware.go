package activity

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	laravel "go.laravel.com"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/access"
	"app/models"
)

const (
	keepRequests = 1000
	maxMessage   = 500
)

// RecordFailures records the client API requests of a {ref} project that
// fail (status 400 or more) in request_logs, keeping the newest 1000 per
// project. Put it before access.Client so that rejected keys are recorded
// too.
type RecordFailures struct{}

func (RecordFailures) Handle(r *web.Request, next web.Next) *web.Response {
	start := time.Now()
	res := next(r)
	status := cmp.Or(res.Status, http.StatusOK)
	if status < http.StatusBadRequest {
		return res
	}
	if err := recordFailure(r, res, status, time.Since(start)); err != nil {
		laravel.Report(r, fmt.Errorf("recording a failed request: %w", err))
	}
	return res
}

func recordFailure(r *web.Request, res *web.Response, status int, took time.Duration) error {
	project, err := model.Query[models.Project]().WhereEq("ref", r.PathValue("ref")).First(r)
	if err != nil {
		return nil // an unknown project has nobody to show the failure to
	}
	surface, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	row := models.RequestLog{
		ProjectID:  project.ID,
		Method:     r.Method,
		Path:       Truncate(r.URL.Path, maxMessage),
		Status:     int64(status),
		Message:    Truncate(messageOf(res), maxMessage),
		DurationMS: float64(took.Microseconds()) / 1000,
		Surface:    surface,
		Role:       roleOf(r, &project),
	}
	if err := model.Create(r, &row); err != nil {
		return err
	}

	ids, err := model.Query[models.RequestLog]().WhereEq("project_id", project.ID).
		OrderByDesc("id").Offset(keepRequests).Limit(1).Pluck[int64](r, "id")
	if err != nil || len(ids) == 0 {
		return err
	}
	_, err = model.Query[models.RequestLog]().WhereEq("project_id", project.ID).WhereLe("id", ids[0]).Delete(r)
	return err
}

// messageOf reads the message of Tidepool's JSON error envelope, or of the
// common {"error": "..."} and {"message": "..."} shapes a function may
// answer, or a plain-text body.
func messageOf(res *web.Response) string {
	var body struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
	}
	if json.Unmarshal(res.Body, &body) == nil {
		var envelope struct {
			Message string `json:"message"`
		}
		var text string
		switch {
		case json.Unmarshal(body.Error, &envelope) == nil && envelope.Message != "":
			return envelope.Message
		case json.Unmarshal(body.Error, &text) == nil && text != "":
			return text
		}
		return body.Message
	}
	if strings.HasPrefix(res.Header.Get("Content-Type"), "text/plain") {
		return strings.TrimSpace(string(res.Body))
	}
	return ""
}

// roleOf names the caller without failing on a bad key: anon, authenticated
// or service, "none" without a key, and "invalid" for a key that isn't
// valid for the project.
func roleOf(r *web.Request, project *models.Project) string {
	key := access.Bearer(r)
	switch {
	case key == "":
		return "none"
	case strings.Count(key, ".") == 2:
		user, err := access.VerifyJWT(project, key)
		if err != nil {
			return "invalid"
		}
		return user.Role
	}
	tok, err := model.Query[models.Token]().WhereEq("hash", models.HashToken(key)).First(r)
	if err != nil || tok.UserID != project.UserID || (tok.ProjectID != nil && *tok.ProjectID != project.ID) {
		return "invalid"
	}
	return cmp.Or(tok.Role, models.RoleService)
}

// Truncate cuts s to at most n bytes plus an ellipsis, at a rune boundary.
// Invalid UTF-8 in what is kept becomes U+FFFD.
func Truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for i := 0; i < utf8.UTFMax-1 && n > 0 && !utf8.RuneStart(s[n]); i++ {
		n--
	}
	return strings.ToValidUTF8(s[:n], "\uFFFD") + "…"
}
