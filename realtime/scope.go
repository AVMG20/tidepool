package realtime

import (
	"context"
	"errors"
	"slices"

	"app/tursodb"
)

// tableScope is a client connection's read scope for one table: the
// table's owner column and before_select hooks, run once as the
// connection's actor when it subscribes to the table (or at the first
// change for a "*" subscription), and again after a schema change of the
// table or a new identity. A scope that failed denies every change.
type tableScope struct {
	scope tursodb.Scope
	err   error
}

// authenticate sets who the connection acts as and drops the read scopes
// of the previous identity, so they are computed again for the new one.
// Call it whenever the connection (re-)authenticates.
func (c *conn) authenticate(actor tursodb.Actor) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.actor, c.client = actor, actor.IsClient()
	c.scopes = map[string]tableScope{}
	c.identity++
}

// rescope computes the connection's read scope of table. Its error (such as
// a hook's rejection) refuses a subscription to the table.
func (c *conn) rescope(ctx context.Context, table string) (tableScope, error) {
	c.mu.Lock()
	actor, identity := c.actor, c.identity
	c.mu.Unlock()
	if !actor.IsClient() {
		return tableScope{}, nil
	}

	var s tableScope
	db, err := c.hub.turso.Open(ctx, c.ref)
	if err != nil {
		return tableScope{}, err
	}
	t, err := db.Schema(ctx, table)
	if errors.Is(err, tursodb.ErrNotFound) {
		// Nothing to scope until the table exists; its first change does.
		return tableScope{}, nil
	}
	if err != nil {
		s.err = err
	} else {
		s.scope, s.err = db.ReadScope(ctx, t, actor)
	}

	c.mu.Lock()
	if c.identity == identity {
		c.scopes[table] = s
	}
	c.mu.Unlock()
	return s, s.err
}

// scoped returns a change as the connection may see it: for a client, only
// changes of rows in its read scope of the table, with the record nil when
// the row left the scope (see tursodb.Scope.Visible).
func (c *conn) scoped(ctx context.Context, ch tursodb.Change) (tursodb.Change, bool) {
	c.mu.Lock()
	if ch.Type == "SCHEMA" {
		// The table's owner column may have changed.
		delete(c.scopes, ch.Table)
	}
	s, known := c.scopes[ch.Table]
	skip := !c.client || (ch.Record == nil && ch.OldRecord == nil) || !c.wants(ch)
	c.mu.Unlock()
	if skip {
		return ch, true
	}

	if !known {
		s, _ = c.rescope(ctx, ch.Table)
	}
	if s.err != nil {
		return ch, false
	}
	return s.scope.Visible(ch)
}

// wants reports whether a subscription may receive the change, so scopes
// are only computed for tables someone listens to. c.mu must be held.
func (c *conn) wants(ch tursodb.Change) bool {
	for _, s := range c.subs {
		if slices.Contains(s.events, ch.Type) && (s.table == "*" || s.table == ch.Table) {
			return true
		}
	}
	return false
}
