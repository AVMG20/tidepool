package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createBucketsTable(ctx context.Context) error {
	return schema.Create(ctx, "buckets", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("project_id").Constrained().CascadeOnDelete()
		table.String("name")
		table.Boolean("public").Default(false)
		table.BigInteger("file_size_limit").Nullable()
		table.JSON("allowed_mime_types").Default("[]")
		table.Timestamps()
		table.Unique("project_id", "name")
	})
}
