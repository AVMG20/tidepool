package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createInvitesTable(ctx context.Context) error {
	return schema.Create(ctx, "invites", func(table *schema.Blueprint) {
		table.ID()
		table.String("token").Unique()
		table.String("email").Nullable()
		table.Integer("uses").Default(0)
		table.Integer("max_uses").Nullable()
		table.Timestamp("expires_at").Nullable()
		table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
		table.Timestamps()
	})
}
