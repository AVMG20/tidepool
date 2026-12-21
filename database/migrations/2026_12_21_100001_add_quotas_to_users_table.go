package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addQuotasToUsersTable(ctx context.Context) error {
	return schema.Alter(ctx, "users", func(table *schema.Blueprint) {
		table.BigInteger("quota_bytes").Nullable()
		table.Integer("max_projects").Nullable()
	})
}
