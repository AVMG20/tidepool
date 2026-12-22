package tursodb

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

// System tables are the tables Tidepool keeps for itself in a project's
// database. They stay out of Tables and Schema, and nothing but Tidepool
// (and raw SQL) writes them, but the project's admins may read them: list
// them with SystemTables and select from them with Query.System. Their
// secrets read as SecretMask.

type systemTable struct {
	about   string
	secrets []string
}

// systemTables lists the tables admins may see. A new internal table stays
// unseen until it is added here with its secrets.
var systemTables = map[string]systemTable{
	"_tp_users":       {"The accounts people sign in with. Their profiles are in the users table.", []string{"password_hash"}},
	"_tp_sessions":    {"One row for each device a user is signed in on. A session ends when it goes unused for 30 days.", []string{"token_hash"}},
	"_tp_identities":  {"The OAuth accounts (GitHub, Google, ...) connected to users.", nil},
	"_tp_auth_codes":  {"One-time codes of OAuth sign-ins that are still in progress.", []string{"code_hash", "challenge"}},
	"_tp_column_meta": {"Column settings the database itself can't store: hidden, read-only, owner, rules and automatic timestamps.", nil},
}

// SecretMask stands in for a secret's value in a system table. An empty
// secret (such as the password hash of a user with only OAuth) stays empty.
const SecretMask = "••••••••"

// IsSystemTable reports whether name is a system table admins may read.
func IsSystemTable(name string) bool {
	_, ok := systemTables[name]
	return ok
}

// SystemTables lists the project's system tables with columns, indexes and
// row counts. Only show them to the project's admins.
func (d *DB) SystemTables(ctx context.Context) ([]Table, error) {
	names := make([]string, 0, len(systemTables))
	for name := range systemTables {
		names = append(names, name)
	}
	slices.Sort(names)

	tables := []Table{}
	for _, name := range names {
		t, err := d.SystemTable(ctx, name)
		if errors.Is(err, ErrNotFound) {
			continue // made on first use
		}
		if err != nil {
			return nil, err
		}
		tables = append(tables, *t)
	}
	return tables, nil
}

// SystemTable describes one system table with its row count.
func (d *DB) SystemTable(ctx context.Context, name string) (*Table, error) {
	if !IsSystemTable(name) {
		return nil, fmt.Errorf("%w: system table %q does not exist", ErrNotFound, name)
	}
	t, err := d.schema(ctx, name, true)
	if err != nil {
		return nil, err
	}
	return t, d.countRows(ctx, t)
}

// describeSystem adds what only system tables have.
func describeSystem(t *Table) {
	info := systemTables[t.Name]
	t.System, t.About = true, info.about
	for i := range t.Columns {
		t.Columns[i].Secret = slices.Contains(info.secrets, t.Columns[i].Name)
	}
}

// checkSystemQuery refuses what would tell a secret's value (filtering or
// ordering on it), and related rows, which system tables don't have.
func checkSystemQuery(t *Table, q Query) error {
	if !t.System {
		return nil
	}
	if len(q.Embeds) > 0 {
		return fmt.Errorf("%w: system table %s has no related rows to select", ErrInvalid, t.Name)
	}
	used := make([]string, 0, len(q.Filters)+len(q.Order))
	for _, f := range q.Filters {
		used = append(used, f.Column)
	}
	for _, o := range q.Order {
		used = append(used, o.Column)
	}
	for _, name := range used {
		if c := t.Column(name); c != nil && c.Secret {
			return fmt.Errorf("%w: %s.%s is a secret; you can't filter or order on it", ErrInvalid, t.Name, name)
		}
	}
	return nil
}

func maskSecrets(t *Table, rows []map[string]any) {
	for _, c := range t.Columns {
		if !c.Secret {
			continue
		}
		for _, row := range rows {
			if v, ok := row[c.Name]; ok && v != nil && v != "" {
				row[c.Name] = SecretMask
			}
		}
	}
}
