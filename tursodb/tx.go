package tursodb

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
)

// MaxHookDepth is how deeply hooks may nest writes (a hook writing to a
// table whose hooks write again, and so on).
const MaxHookDepth = 8

// A write's transaction travels in the context its hooks receive, so a
// hook that writes through Insert, Update or Delete joins the outer
// transaction: its rows commit or roll back with the outer write, its own
// hooks run, and its changes are published after the outer commit.
type txScope struct {
	db      *DB
	tx      *sql.Tx
	depth   int
	dry     bool
	pending *[]Change
}

type txKey struct{}

// begin starts a write in a new transaction, or joins the transaction of
// the hook that makes it, one level deeper.
func (d *DB) begin(ctx context.Context) (context.Context, *txScope, error) {
	if outer, ok := ctx.Value(txKey{}).(*txScope); ok && outer.db == d {
		if outer.depth >= MaxHookDepth {
			return nil, nil, &RejectedError{
				Status:  http.StatusUnprocessableEntity,
				Message: fmt.Sprintf("hooks nested writes more than %d levels deep: a hook probably triggers itself (check its table and event)", MaxHookDepth),
			}
		}
		s := &txScope{db: d, tx: outer.tx, depth: outer.depth + 1, dry: outer.dry, pending: outer.pending}
		return context.WithValue(ctx, txKey{}, s), s, nil
	}

	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	s := &txScope{db: d, tx: tx, pending: &[]Change{}}
	return context.WithValue(ctx, txKey{}, s), s, nil
}

func (s *txScope) record(c Change) {
	*s.pending = append(*s.pending, c)
}

// commit commits a top-level write and publishes every change made in it,
// nested writes included. A nested write commits with its outer write.
func (s *txScope) commit() error {
	if s.depth > 0 || s.dry {
		return nil
	}
	if err := s.tx.Commit(); err != nil {
		return err
	}
	for _, c := range *s.pending {
		s.db.manager.Bus.Publish(c)
	}
	return nil
}

func (s *txScope) rollback() {
	if s.depth == 0 && !s.dry {
		s.tx.Rollback()
	}
}

// reader is the connection reads should use: the transaction of a hook's
// write when ctx carries one, so hooks see the rows written so far.
func (d *DB) reader(ctx context.Context) interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
} {
	if s, ok := ctx.Value(txKey{}).(*txScope); ok && s.db == d {
		return s.tx
	}
	return d.SQL
}

// DryRun runs fn in a transaction that is always rolled back, publishing
// nothing. Writes fn makes through ctx (and the hooks they run) join it.
func (d *DB) DryRun(ctx context.Context, fn func(ctx context.Context, tx *sql.Tx) error) error {
	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	s := &txScope{db: d, tx: tx, dry: true, pending: &[]Change{}}
	return fn(context.WithValue(ctx, txKey{}, s), tx)
}
