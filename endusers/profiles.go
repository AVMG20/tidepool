package endusers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"app/tursodb"
)

// End users' credentials stay in the internal _tp_users table; their
// profiles live in the project's users table, which works like any other
// table (Table Editor, REST, realtime, hooks, MCP). Its id, email,
// created_at, last_sign_in_at and email_confirmed_at columns are system
// columns that Tidepool Auth keeps in sync and nobody else can set; id is
// the owner column, so a signed-in user reads and updates only their own
// row. Auth adds the row on sign-up (in the same transaction, running the
// table's insert hooks) and deletes it with the user.
//
// A project that already had a table called users when profiles came
// keeps it as it is; its users keep their profile in Data.

// EnsureProfiles creates the users table if it's missing, with name and
// avatar_url to start with, and gives every end user without a profile row
// one, filled from their Data where a key matches a column. It runs when a
// project database opens.
func EnsureProfiles(ctx context.Context, db *tursodb.DB) error {
	if err := ensureIdentities(ctx, db); err != nil {
		return err
	}
	t, err := db.Schema(ctx, tursodb.UsersTable)
	if errors.Is(err, tursodb.ErrNotFound) {
		t, err = db.CreateTable(ctx, tursodb.TableDef{Name: tursodb.UsersTable, Columns: profileColumns()})
		if err != nil {
			// Someone else may have created it first.
			if t, err = db.Schema(ctx, tursodb.UsersTable); err != nil {
				return fmt.Errorf("create the users table: %w", err)
			}
		}
	}
	if err != nil {
		return err
	}
	if !t.HasSystemColumns() {
		return nil
	}
	return backfill(ctx, db, t)
}

func profileColumns() []tursodb.ColumnDef {
	return []tursodb.ColumnDef{
		{Name: "id", Type: tursodb.KindUUID, PrimaryKey: true, NotNull: true, Owner: true, ReadOnly: true, System: true},
		{Name: "email", Type: tursodb.KindText, NotNull: true, Unique: true, ReadOnly: true, System: true},
		{Name: "name", Type: tursodb.KindText},
		{Name: "avatar_url", Type: tursodb.KindText},
		{Name: "created_at", Type: tursodb.KindDatetime, NotNull: true, ReadOnly: true, System: true},
		{Name: "last_sign_in_at", Type: tursodb.KindDatetime, ReadOnly: true, System: true},
		{Name: "email_confirmed_at", Type: tursodb.KindDatetime, ReadOnly: true, System: true},
	}
}

// backfill adds the profile rows end users are missing: all of them when
// the table is new, or the ones created while it was gone. Keys of their
// Data that match a column fill it; Data itself stays as it is. Hooks and
// rules don't run, and a row the table refuses (a NOT NULL column without
// a default) is skipped.
func backfill(ctx context.Context, db *tursodb.DB, t *tursodb.Table) error {
	rows, err := db.SQL.QueryContext(ctx, `SELECT id, email, data, created_at, last_sign_in_at, email_confirmed_at FROM _tp_users WHERE id NOT IN (SELECT id FROM `+t.Name+`)`)
	if err != nil {
		return err
	}
	type missing struct {
		values map[string]any
	}
	var todo []missing
	for rows.Next() {
		var id, email, data, created string
		var last, confirmed sql.NullString
		if err := rows.Scan(&id, &email, &data, &created, &last, &confirmed); err != nil {
			rows.Close()
			return err
		}
		values := map[string]any{}
		var blob map[string]any
		json.Unmarshal([]byte(data), &blob)
		for k, v := range blob {
			if c := t.Column(k); c != nil && !c.System && scalar(v) {
				values[k] = v
			}
		}
		values["id"], values["email"], values["created_at"] = id, email, created
		values["last_sign_in_at"], values["email_confirmed_at"] = nullable(last), nullable(confirmed)
		todo = append(todo, missing{values})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for _, m := range todo {
		var names, marks []string
		var args []any
		for k, v := range m.values {
			names = append(names, `"`+k+`"`)
			marks = append(marks, "?")
			args = append(args, v)
		}
		db.SQL.ExecContext(ctx, "INSERT INTO "+t.Name+" ("+strings.Join(names, ", ")+") VALUES ("+strings.Join(marks, ", ")+")", args...)
	}
	return nil
}

// profileTable returns the users table, creating it again if it's gone, or
// nil when the project has a users table of its own.
func profileTable(ctx context.Context, db *tursodb.DB) (*tursodb.Table, error) {
	t, err := db.Schema(ctx, tursodb.UsersTable)
	if errors.Is(err, tursodb.ErrNotFound) {
		if err := EnsureProfiles(ctx, db); err != nil {
			return nil, err
		}
		t, err = db.Schema(ctx, tursodb.UsersTable)
	}
	if err != nil {
		return nil, err
	}
	if !t.HasSystemColumns() {
		return nil, nil
	}
	return t, nil
}

// authActor is Tidepool Auth writing a user's profile row; source says why
// (signup, oauth, admin).
func authActor(userID, source string) tursodb.Actor {
	return tursodb.Actor{Role: tursodb.RoleAuth, UserID: userID, Source: source}
}

// insertProfile adds a new user's profile row inside their sign-up's
// transaction, running the table's insert hooks and rules.
func insertProfile(ctx context.Context, db *tursodb.DB, t *tursodb.Table, u User, data map[string]any, source string) error {
	if t == nil {
		return nil
	}
	rec := make(map[string]any, len(data)+4)
	for k, v := range data {
		rec[k] = v
	}
	rec["id"], rec["email"], rec["created_at"] = u.ID, u.Email, u.CreatedAt
	if u.EmailConfirmedAt != nil {
		rec["email_confirmed_at"] = *u.EmailConfirmedAt
	}
	_, err := db.Insert(ctx, t.Name, []map[string]any{rec}, authActor(u.ID, source))
	return err
}

// syncProfile copies system columns from _tp_users to the profile row,
// without hooks or rules, so signing in never fails on a profile.
func syncProfile(ctx context.Context, db *tursodb.DB, id string, values map[string]any) error {
	t, err := profileTable(ctx, db)
	if err != nil || t == nil {
		return err
	}
	var sets []string
	var args []any
	for k, v := range values {
		sets = append(sets, `"`+k+`" = ?`)
		args = append(args, v)
	}
	_, err = db.SQL.ExecContext(ctx, "UPDATE "+t.Name+" SET "+strings.Join(sets, ", ")+" WHERE id = ?", append(args, id)...)
	return err
}

// withProfiles reads the users' profile rows into their Profile.
func withProfiles(ctx context.Context, db *tursodb.DB, users []User) error {
	if len(users) == 0 {
		return nil
	}
	t, err := profileTable(ctx, db)
	if err != nil || t == nil {
		return err
	}
	ids := make([]any, len(users))
	for i, u := range users {
		ids[i] = u.ID
	}
	rows, _, err := db.Select(ctx, t.Name, tursodb.Query{Filters: []tursodb.Filter{{Column: "id", Op: "in", Value: ids}}, Limit: tursodb.MaxLimit})
	if err != nil {
		return err
	}
	byID := make(map[string]map[string]any, len(rows))
	for _, row := range rows {
		if id, ok := row["id"].(string); ok {
			byID[id] = row
		}
	}
	for i := range users {
		users[i].Profile = byID[users[i].ID]
	}
	return nil
}

// ForClient returns the user as they may see themselves: without the
// profile's hidden columns.
func ForClient(ctx context.Context, db *tursodb.DB, u User) (User, error) {
	if len(u.Profile) == 0 {
		return u, nil
	}
	t, err := profileTable(ctx, db)
	if err != nil || t == nil {
		return u, err
	}
	u.Profile = tursodb.StripRecord(u.Profile, t.HiddenColumns())
	return u, nil
}

// UpdateProfile changes the user's own profile row as actor, with the same
// checks as a REST update: an end user can't set read-only, owner or
// system columns, and the table's update hooks and rules run. A project
// without the users table merges data into the user's Data instead.
func UpdateProfile(ctx context.Context, db *tursodb.DB, id string, data map[string]any, actor tursodb.Actor) (User, error) {
	if err := ensureTable(ctx, db); err != nil {
		return User{}, err
	}
	t, err := profileTable(ctx, db)
	if err != nil {
		return User{}, err
	}
	if t == nil {
		if err := mergeData(ctx, db, id, data); err != nil {
			return User{}, err
		}
		return Find(ctx, db, id)
	}
	if len(data) > 0 {
		rows, err := db.Update(ctx, t.Name, []tursodb.Filter{{Column: "id", Op: "eq", Value: id}}, data, actor)
		if err != nil {
			return User{}, err
		}
		if len(rows) == 0 {
			return User{}, fmt.Errorf("%w: user %q has no profile row", tursodb.ErrNotFound, id)
		}
	}
	return Find(ctx, db, id)
}

func mergeData(ctx context.Context, db *tursodb.DB, id string, data map[string]any) error {
	var raw string
	if err := db.SQL.QueryRowContext(ctx, `SELECT data FROM _tp_users WHERE id = ?`, id).Scan(&raw); err != nil {
		return fmt.Errorf("%w: user %q", tursodb.ErrNotFound, id)
	}
	blob := map[string]any{}
	json.Unmarshal([]byte(raw), &blob)
	for k, v := range data {
		blob[k] = v
	}
	merged, err := json.Marshal(blob)
	if err != nil {
		return fmt.Errorf("%w: data must be a JSON object", tursodb.ErrInvalid)
	}
	_, err = db.SQL.ExecContext(ctx, `UPDATE _tp_users SET data = ? WHERE id = ?`, string(merged), id)
	return err
}

// fillFromProvider sets profile columns an OAuth provider knows (name,
// avatar_url, username) where the user's row has them empty. It's best
// effort: a value the column's rules or hooks refuse is left out.
func fillFromProvider(ctx context.Context, db *tursodb.DB, id string, data map[string]any) {
	t, err := profileTable(ctx, db)
	if err != nil || t == nil {
		return
	}
	rows, _, err := db.Select(ctx, t.Name, tursodb.Query{Filters: []tursodb.Filter{{Column: "id", Op: "eq", Value: id}}, Limit: 1})
	if err != nil || len(rows) == 0 {
		return
	}
	for column, key := range map[string]string{"name": "name", "avatar_url": "avatar_url", "username": "user_name"} {
		v, ok := data[key].(string)
		c := t.Column(column)
		if !ok || v == "" || c == nil || c.System || (c.Kind != tursodb.KindText) {
			continue
		}
		if current, _ := rows[0][column].(string); current != "" {
			continue
		}
		db.Update(ctx, t.Name, []tursodb.Filter{{Column: "id", Op: "eq", Value: id}}, map[string]any{column: v}, authActor(id, "oauth"))
	}
}

func scalar(v any) bool {
	switch v.(type) {
	case string, float64, bool:
		return true
	}
	return false
}

func nullable(s sql.NullString) any {
	if s.Valid {
		return s.String
	}
	return nil
}
