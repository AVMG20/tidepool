package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// OAuth clients used to belong to an account and be switched on per project.
// Now each project has its own; the old ones are not carried over.
func moveOAuthToProjects(ctx context.Context) error {
	for _, table := range []string{"project_oauth_providers", "oauth_connections"} {
		if err := schema.Drop(ctx, table); err != nil {
			return err
		}
	}

	return schema.Create(ctx, "oauth_providers", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("project_id").Constrained().CascadeOnDelete()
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
		table.Boolean("enabled").Default(true)
		table.Boolean("trust_email").Default(false)
		table.Timestamps()
		table.Unique("project_id", "slug")
	})
}
