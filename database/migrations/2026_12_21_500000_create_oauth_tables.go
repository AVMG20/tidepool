package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createOAuthTables(ctx context.Context) error {
	err := schema.Create(ctx, "oauth_connections", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.String("provider")
		table.String("slug")
		table.String("name")
		table.String("client_id")
		table.Text("client_secret")
		table.JSON("scopes").Default("[]")
		table.String("issuer").Nullable()
		table.String("authorize_url").Nullable()
		table.String("token_url").Nullable()
		table.String("userinfo_url").Nullable()
		table.Timestamps()
		table.Unique("user_id", "slug")
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "project_oauth_providers", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("project_id").Constrained().CascadeOnDelete()
		table.ForeignID("oauth_connection_id").Constrained().CascadeOnDelete()
		table.Boolean("enabled").Default(true)
		table.Timestamps()
		table.Unique("project_id", "oauth_connection_id")
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "project_auth_settings", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("project_id").Constrained().CascadeOnDelete()
		table.JSON("redirect_urls").Default("[]")
		table.Boolean("allow_localhost").Default(false)
		table.Timestamps()
		table.Unique("project_id")
	})
}
