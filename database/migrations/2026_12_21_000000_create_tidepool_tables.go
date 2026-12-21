package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createTidepoolTables(ctx context.Context) error {
	err := schema.Create(ctx, "projects", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.String("ref").Unique()
		table.String("name")
		table.String("jwt_secret")
		table.Timestamps()
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "tokens", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.ForeignID("project_id").Nullable().Constrained().CascadeOnDelete()
		table.String("kind")
		table.String("role")
		table.String("name")
		table.String("prefix")
		table.String("hash").Unique()
		table.Text("plaintext").Nullable()
		table.JSON("scopes")
		table.Timestamp("last_used_at").Nullable()
		table.Timestamp("expires_at").Nullable()
		table.Timestamps()
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "saved_queries", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("project_id").Constrained().CascadeOnDelete()
		table.String("name")
		table.Text("sql")
		table.Timestamps()
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "functions", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("project_id").Constrained().CascadeOnDelete()
		table.String("slug")
		table.Text("description").Default("")
		table.Text("source")
		table.Boolean("http").Default(true)
		table.Boolean("public").Default(false)
		table.JSON("hooks").Default("[]")
		table.Boolean("enabled").Default(true)
		table.Integer("version").Default(1)
		table.Text("build_error").Nullable()
		table.Timestamps()
		table.Unique("project_id", "slug")
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "function_logs", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("project_id").Constrained().CascadeOnDelete()
		table.ForeignID("function_id").Constrained().CascadeOnDelete()
		table.String("trigger")
		table.String("level")
		table.Text("message")
		table.Integer("status").Default(0)
		table.Double("duration_ms").Default(0)
		table.Timestamps()
		table.Index("function_id", "created_at")
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "secrets", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("project_id").Constrained().CascadeOnDelete()
		table.String("name")
		table.Text("value")
		table.Timestamps()
		table.Unique("project_id", "name")
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "webhooks", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("project_id").Constrained().CascadeOnDelete()
		table.String("name")
		table.Text("url")
		table.String("table_name").Default("*")
		table.JSON("events")
		table.JSON("headers").Default("{}")
		table.String("secret")
		table.Boolean("enabled").Default(true)
		table.Timestamps()
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "webhook_deliveries", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("webhook_id").Constrained().CascadeOnDelete()
		table.ForeignID("project_id").Constrained().CascadeOnDelete()
		table.String("event")
		table.Text("payload")
		table.Integer("status_code").Nullable()
		table.Text("response").Nullable()
		table.Text("error").Nullable()
		table.Integer("attempt").Default(1)
		table.Double("duration_ms").Default(0)
		table.Timestamps()
		table.Index("webhook_id", "created_at")
	})
}
