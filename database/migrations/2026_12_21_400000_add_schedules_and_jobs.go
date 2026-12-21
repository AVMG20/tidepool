package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addSchedulesAndJobs(ctx context.Context) error {
	err := schema.Alter(ctx, "functions", func(table *schema.Blueprint) {
		table.JSON("schedules").Default("[]")
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "function_jobs", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("project_id").Constrained().CascadeOnDelete()
		table.ForeignID("function_id").Constrained().CascadeOnDelete()
		table.String("schedule").Default("")
		table.Text("payload")
		table.String("status").Default("pending")
		table.Integer("attempts").Default(0)
		table.Integer("max_attempts").Default(3)
		table.Timestamp("run_at")
		table.Timestamp("started_at").Nullable()
		table.Text("last_error").Nullable()
		table.String("unique_key").Nullable()
		table.Timestamps()

		table.Unique("function_id", "unique_key")
		table.Index("status", "run_at")
		table.Index("project_id")
	})
}
