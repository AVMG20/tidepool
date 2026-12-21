package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// The Logs page reads and counts a project's newest rows of these tables.
func indexLogsByProjectAndTime(ctx context.Context) error {
	for _, name := range []string{"function_logs", "webhook_deliveries"} {
		err := schema.Alter(ctx, name, func(table *schema.Blueprint) {
			table.Index("project_id", "created_at")
			table.DropIndex(name + "_project_id_index")
		})
		if err != nil {
			return err
		}
	}
	return nil
}
