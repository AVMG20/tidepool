package feature_test

import (
	"testing"
	"time"
)

func TestRESTWritesKeepTimestamps(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	api := client.WithToken(f.service)
	rest := "/rest/v1/" + f.project.Ref + "/notes"

	api.PostJSON("/api/v1/projects/"+f.project.Ref+"/tables", map[string]any{"name": "notes", "timestamps": true, "columns": []map[string]any{{"name": "body", "type": "text"}}}).
		AssertCreated().
		AssertJSONPath("columns.2.name", "created_at").AssertJSONPath("columns.2.auto", "created").AssertJSONPath("columns.2.read_only", true).
		AssertJSONPath("columns.3.name", "updated_at").AssertJSONPath("columns.3.auto", "updated").
		AssertJSONPath("columns.1.auto", nil)

	jwt := client.WithToken(f.anon).PostJSON("/auth/v1/"+f.project.Ref+"/signup", map[string]any{"email": "ada@example.com", "password": "hunter22"}).
		AssertCreated().JSON[map[string]any]()["access_token"].(string)
	user := client.WithToken(jwt)

	user.PostJSON(rest, map[string]any{"body": "x", "created_at": "2000-01-01T00:00:00Z"}).AssertBadRequest().AssertJSONPath("error.code", "read_only_column")
	row := user.PostJSON(rest, map[string]any{"body": "first"}).AssertCreated().JSON[[]map[string]any]()[0]
	time.Sleep(5 * time.Millisecond)
	user.PatchJSON(rest+"?id=eq.1", map[string]any{"updated_at": "2000-01-01T00:00:00Z"}).AssertBadRequest().AssertJSONPath("error.code", "read_only_column")
	edited := user.PatchJSON(rest+"?id=eq.1", map[string]any{"body": "second"}).AssertOK().JSON[[]map[string]any]()[0]

	if edited["created_at"] != row["created_at"] || edited["updated_at"].(string) <= row["updated_at"].(string) {
		t.Fatalf("an update should bump updated_at and keep created_at: %v then %v", row, edited)
	}
	client.WithToken(f.anon).GetJSON("/rest/v1/"+f.project.Ref+"/").AssertJSONPath("components.schemas.Notes.properties.updated_at.readOnly", true).
		AssertJSONMissingPath("components.schemas.NotesInsert.properties.updated_at")
}
