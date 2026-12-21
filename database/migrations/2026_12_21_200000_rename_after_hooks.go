package migrations

import (
	"context"

	"go.laravel.com/db"
)

// renameAfterHooks keeps existing after_* hooks asynchronous: they used to
// run after commit, which the on_* events do now that after_* runs in the
// write's transaction.
func renameAfterHooks(ctx context.Context) error {
	_, err := db.Exec(ctx, `UPDATE functions SET hooks = REPLACE(hooks, '"after_', '"on_') WHERE hooks LIKE '%"after_%'`)
	return err
}
