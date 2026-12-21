package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createRequestLogsTable(ctx context.Context) error {
	return schema.Create(ctx, "request_logs", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("project_id").Constrained().CascadeOnDelete()
		table.String("method")
		table.Text("path")
		table.Integer("status")
		table.Text("message").Default("")
		table.Double("duration_ms").Default(0)
		table.String("surface").Default("")
		table.String("role").Default("")
		table.Timestamps()

		table.Index("project_id", "id")
		table.Index("project_id", "created_at")
	})
}
