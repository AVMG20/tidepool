package tursodb

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

// System columns are the columns Tidepool keeps in sync itself: the id,
// email and sign-in times of a project's users table, which mirror its end
// users. Only Tidepool Auth (RoleAuth) writes them, and only it adds or
// removes the rows of a table that has them. Nobody can drop, rename or
// change them (only hide them from clients), nor drop or rename their table.
// Raw SQL is the one way around this, as it is for every other rule.

// RoleAuth is the role of Tidepool Auth when it writes a user's profile row:
// on sign-up, and when the user is deleted. Hooks see it as the writer.
const RoleAuth = "auth"

// UsersTable is the table that holds end users' profiles.
const UsersTable = "users"

// ReservedUserColumns can't be added to a table with system columns: they
// are fields of the user object the auth API returns, or credentials that
// never belong in a table clients can read.
var ReservedUserColumns = []string{"password", "password_hash", "data", "identities", "has_password"}

// HasSystemColumns reports whether the table's rows mirror end users.
func (t *Table) HasSystemColumns() bool {
	return slices.ContainsFunc(t.Columns, func(c Column) bool { return c.System })
}

// Transaction runs fn in one write transaction. Rows written through ctx
// with Insert, Update and Delete join it (their hooks run as usual) and
// their changes are published once it commits; fn may also use tx directly.
// Inside a hook's write, it joins that write's transaction.
func (d *DB) Transaction(ctx context.Context, fn func(ctx context.Context, tx *sql.Tx) error) error {
	ctx, scope, err := d.begin(ctx)
	if err != nil {
		return err
	}
	defer scope.rollback()
	if err := fn(ctx, scope.tx); err != nil {
		return err
	}
	return scope.commit()
}

func (a Actor) isAuth() bool { return a.Role == RoleAuth }

// systemRows refuses an insert or delete into a table with system columns
// by anyone but Tidepool Auth.
func systemRows(t *Table, actor Actor, op string) error {
	if actor.isAuth() || !t.HasSystemColumns() {
		return nil
	}
	verb := map[string]string{"insert": "added when end users sign up", "delete": "deleted with their end user"}[op]
	return &RejectedError{
		Status: http.StatusForbidden,
		Message: fmt.Sprintf("rows of %s are %s: sign users up with POST /auth/v1/{ref}/signup (or add them from the table editor) "+
			"and delete them with DELETE /api/v1/projects/{ref}/users/{id} (or from the table editor)", t.Name, verb),
	}
}

// systemWrite refuses a write to a system column by anyone but Tidepool Auth.
func systemWrite(t *Table, actor Actor, rec map[string]any) error {
	if actor.isAuth() {
		return nil
	}
	for _, c := range t.Columns {
		if _, ok := rec[c.Name]; ok && c.System {
			return &ReadOnlyError{Column: c.Name, System: true}
		}
	}
	return nil
}

// lockedTable refuses dropping or renaming a table with system columns.
func lockedTable(t *Table, change string) error {
	if !t.HasSystemColumns() {
		return nil
	}
	return fmt.Errorf("%w: %s holds your end users' profiles and can't be %s; add, change or remove its other columns instead", ErrInvalid, t.Name, change)
}

// lockedColumn refuses changing a system column's definition.
func lockedColumn(t *Table, c *Column, change string) error {
	if c == nil || !c.System {
		return nil
	}
	return fmt.Errorf("%w: column %s.%s is kept in sync by Tidepool Auth and can't be %s (you can hide it from clients)", ErrInvalid, t.Name, c.Name, change)
}

// reservedColumn refuses adding a column the users table can't have.
func reservedColumn(t *Table, def ColumnDef) error {
	if !t.HasSystemColumns() {
		return nil
	}
	if slices.Contains(ReservedUserColumns, strings.ToLower(def.Name)) {
		return fmt.Errorf("%w: %s can't have a column named %s: it's reserved for Tidepool Auth (reserved: %s)", ErrInvalid, t.Name, def.Name, strings.Join(ReservedUserColumns, ", "))
	}
	if def.Owner {
		return fmt.Errorf("%w: the owner column of %s is id, the user the row belongs to", ErrInvalid, t.Name)
	}
	return nil
}

// lockedMeta allows only the hidden flag of a system column to change.
func lockedMeta(t *Table, before, after ColumnDef) error {
	if !before.System {
		return nil
	}
	if before.ReadOnly != after.ReadOnly || before.Owner != after.Owner || !slices.Equal(before.Rules, after.Rules) {
		return fmt.Errorf("%w: column %s.%s is kept in sync by Tidepool Auth; only its hidden flag can change", ErrInvalid, t.Name, before.Name)
	}
	return nil
}

// CheckWrite reports what Insert and Update would refuse about the columns
// a write sets, before running any hook: columns that don't exist, system
// columns and, for clients, read-only columns and the owner column.
func CheckWrite(t *Table, actor Actor, rec map[string]any) error {
	if err := unknownColumns(t, rec); err != nil {
		return err
	}
	return writable(t, actor, rec)
}
