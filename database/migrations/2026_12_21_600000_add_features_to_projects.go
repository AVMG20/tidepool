package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// Projects that exist before features keep every section in their sidebar;
// only new projects start with the basics.
func addFeaturesToProjects(ctx context.Context) error {
	err := schema.Alter(ctx, "projects", func(table *schema.Blueprint) {
		table.JSON("features").Default("[]")
	})
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `UPDATE projects SET features = '["auth","storage","functions","realtime","webhooks","logs","docs","mcp"]'`)
	return err
}
