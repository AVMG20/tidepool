package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// SQLite doesn't index foreign keys by itself, and every API request looks
// up its project's keys, webhooks and logs by these columns (as do the
// cascading deletes of a project).
func addProjectLookupIndexes(ctx context.Context) error {
	for table, columns := range map[string][]string{
		"projects":           {"user_id"},
		"tokens":             {"project_id", "user_id"},
		"saved_queries":      {"project_id"},
		"function_logs":      {"project_id"},
		"webhooks":           {"project_id"},
		"webhook_deliveries": {"project_id"},
	} {
		err := schema.Alter(ctx, table, func(t *schema.Blueprint) {
			for _, c := range columns {
				t.Index(c)
			}
		})
		if err != nil {
			return err
		}
	}
	return nil
}
