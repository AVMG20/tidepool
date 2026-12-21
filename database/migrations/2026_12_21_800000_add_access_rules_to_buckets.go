package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// Existing buckets keep who could read them, but end users may now only
// write under their own folder, and a missing size limit keeps meaning "no
// limit" (new buckets get a default instead). storage_objects records who
// uploaded each file, for the per-user limits.
func addAccessRulesToBuckets(ctx context.Context) error {
	err := schema.Alter(ctx, "buckets", func(table *schema.Blueprint) {
		table.String("read_access").Default("owner")
		table.String("write_access").Default("owner")
		table.Integer("user_uploads_per_minute").Nullable()
		table.Integer("bucket_uploads_per_minute").Nullable()
		table.BigInteger("max_objects_per_user").Nullable()
		table.BigInteger("max_bytes_per_user").Nullable()
	})
	if err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `UPDATE buckets SET read_access = CASE WHEN public THEN 'public' ELSE 'authenticated' END`); err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `UPDATE buckets SET file_size_limit = 0 WHERE file_size_limit IS NULL`); err != nil {
		return err
	}

	return schema.Create(ctx, "storage_objects", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("bucket_id").Constrained().CascadeOnDelete()
		table.String("name").Length(1024)
		table.String("owner_id").Nullable()
		table.BigInteger("size").Default(0)
		table.Timestamps()
		table.Unique("bucket_id", "name")
		table.Index("bucket_id", "owner_id")
	})
}
