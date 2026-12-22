package mcp

import (
	"errors"
	"fmt"

	"app/models"
	"app/quotas"
	"app/restapi"
	"app/tursodb"
)

var columnDef = object{
	"type":        "object",
	"description": "A column definition.",
	"properties": object{
		"name":        str("Column name: letters, digits and underscores."),
		"type":        object{"type": "string", "enum": tursodb.Kinds, "description": "Column type. vector needs dimensions; json stores any JSON value; boolean is stored as 0/1."},
		"dimensions":  integer("Number of dimensions, for vector columns (e.g. 1536)."),
		"not_null":    boolean("Reject NULL values. Adding a not_null column to a table that has rows needs a default."),
		"default":     object{"type": []string{"string", "number", "boolean"}, "description": "Default value: a number, true/false, null, now() (datetime/date), uuid() (random v4), uuid7() (time-ordered), a plain string such as draft, or a parenthesized SQL expression such as (lower(hex(randomblob(4)))). For datetime/date columns, created() sets the time on insert and updated() sets it on insert and refreshes it on every update (not on raw SQL updates); both make the column read-only for clients."},
		"primary_key": boolean("Make this the primary key. Without one, an integer id primary key is added."),
		"unique":      boolean("Add a UNIQUE constraint."),
		"hidden":      boolean("Never show this column to clients (anon key, end users): for internal fields. The service role, hooks and webhooks still see it."),
		"read_only":   boolean("Clients can't set this column; before hooks and the service role can. Use it with a before_insert hook for server-computed fields."),
		"owner":       boolean(ownerHelp),
		"rules":       rulesParam,
		"references": object{
			"type":        "object",
			"description": "A foreign key.",
			"properties": object{
				"table":     str("Referenced table. The foreign key is enforced: a value must match a row there (add the rule exists:<table>,id for a per-field 422 message instead of a 400 foreign_key_violation)."),
				"column":    str("Referenced column (default id)."),
				"on_delete": object{"type": "string", "enum": []string{"cascade", "set null", "restrict", "set default", "no action"}, "description": "What happens to this row when the referenced row is deleted: cascade deletes it, set null clears the column, restrict and no action (the default) refuse the delete."},
			},
			"required": []string{"table"},
		},
	},
	"required": []string{"name", "type"},
}

const ownerHelp = "Make this the table's owner column (one per table, type text or uuid): a client insert sets it to the signed-in end user's id, clients can never set or change it, and clients only read, update, delete and get realtime changes of their own rows (the anon key sees none and gets 401 on writes). The service role, functions and MCP with a service key see everything. Zero-code \"only your own rows\"; for other read rules use a before_select hook."

const rulesHelp = "Laravel-style validation rules checked on every insert and update (after before hooks, for every role; raw SQL skips them). " +
	"Presence: required, nullable. Types: string, integer, numeric, boolean, array, json, date, email, url, uuid. " +
	"Size (string length, number value, or array count): min:N, max:N, between:A,B, size:N, gt:N, gte:N, lt:N, lte:N. " +
	"Text: alpha, alpha_num, alpha_dash, lowercase, uppercase, regex:/^[a-z]+$/i, starts_with:a,b, ends_with:a,b. " +
	"Sets: in:draft,published, not_in:a,b. Database: exists:table,column (default column: this one), unique (in this table). " +
	`Examples: ["required","string","max:120"], ["nullable","numeric","min:0"], ["required","email","unique"], ["exists:users,id"]. ` +
	"A failing write answers 422 validation_failed with Laravel-style messages per field."

var rulesParam = object{"type": "array", "items": object{"type": "string"}, "description": rulesHelp}

const columnsHelp = `Columns to return (default all). Related tables go along through foreign keys: "comments(id,body)" adds a list, "author:users!author_id(name)" one row under another name, "tags(name)" a many-to-many through its link table, "comments(count)" a count. "*" keeps every column beside them. Filters and order reach them with a dot, like "comments.approved"; "comments!inner(id)" keeps only rows with a match.`

var filtersParam = object{
	"type":        "array",
	"description": `Conditions that must all hold, e.g. [{"column":"status","op":"eq","value":"open"}].`,
	"items": object{
		"type": "object",
		"properties": object{
			"column": str("Column name."),
			"op":     object{"type": "string", "description": "eq, neq, gt, gte, lt, lte, like (case-sensitive, * wildcard), ilike, is (value null, true or false), in (value is an array); prefix with not. to negate."},
			"value":  object{"description": "The value to compare with."},
		},
		"required": []string{"column", "op"},
	},
}

var schemaTools = []tool{
	{
		name:        "list_tables",
		description: "List the project's tables and views with their columns, indexes and row counts. With system, list Tidepool's own tables instead (sessions, connected OAuth accounts, column settings, ...): read them with select_rows; secrets are masked and nobody can write them. That takes the auth:admin scope.",
		params:      object{"system": boolean("List the system tables instead.")},
		scope:       models.ScopeDataRead,
		run: func(c *call) (any, error) {
			db, err := c.db()
			if err != nil {
				return nil, err
			}
			var in struct {
				System bool `json:"system"`
			}
			if err := c.decode(&in); err != nil {
				return nil, err
			}
			if in.System {
				if !c.principal.Can(models.ScopeAuthAdmin) {
					return nil, errors.New("listing system tables takes a token with the auth:admin scope")
				}
				return db.SystemTables(c.ctx)
			}
			tables, err := db.Tables(c.ctx)
			if tables == nil && err == nil {
				tables = []tursodb.Table{}
			}
			if c.principal.Actor("mcp").IsClient() {
				for i, t := range tables {
					tables[i] = t.ForClients()
				}
			}
			return tables, err
		},
	},
	{
		name:        "describe_table",
		description: "Describe one table: columns (name, type, kind, constraints, foreign keys), indexes, row count and its CREATE statement.",
		params:      object{"table": str("Table name.")},
		required:    []string{"table"},
		scope:       models.ScopeDataRead,
		run: func(c *call) (any, error) {
			db, table, err := c.table()
			if err != nil {
				return nil, err
			}
			if tursodb.IsSystemTable(table) && c.principal.Can(models.ScopeAuthAdmin) {
				return db.SystemTable(c.ctx, table)
			}
			t, err := db.Table(c.ctx, table)
			if err != nil || !c.principal.Actor("mcp").IsClient() {
				return t, err
			}
			return t.ForClients(), nil
		},
	},
	{
		name:        "create_table",
		description: "Create a table. Without a primary_key column an `id` primary key is added: an auto-increment integer, or with id_type uuid a UUIDv7 string generated on insert; timestamps adds created_at (set on insert) and updated_at (refreshed on every update), both read-only for clients. Use type vector with dimensions for embeddings.",
		params: object{
			"name":       str("Table name."),
			"columns":    object{"type": "array", "items": columnDef, "description": "The columns."},
			"timestamps": boolean("Add created_at (default created()) and updated_at (default updated()) datetime columns."),
			"id_type":    object{"type": "string", "enum": []string{"integer", "uuid"}, "description": "Type of the id primary key added when no column is the primary key: integer (default, auto-increment) or uuid (time-ordered UUIDv7, generated on insert)."},
		},
		required: []string{"name", "columns"},
		scope:    models.ScopeSchemaWrite,
		run: func(c *call) (any, error) {
			var def tursodb.TableDef
			if err := c.decode(&def); err != nil {
				return nil, err
			}
			db, err := c.db()
			if err != nil {
				return nil, err
			}
			return db.CreateTable(c.ctx, def)
		},
	},
	{
		name:        "drop_table",
		description: "Drop a table and all its rows. This cannot be undone. A table that other tables reference with a foreign key can't be dropped until those columns are dropped or changed.",
		params:      object{"table": str("Table name.")},
		required:    []string{"table"},
		scope:       models.ScopeSchemaWrite,
		run: func(c *call) (any, error) {
			db, table, err := c.table()
			if err != nil {
				return nil, err
			}
			if err := db.DropTable(c.ctx, table); err != nil {
				return nil, err
			}
			return object{"dropped": table}, nil
		},
	},
	{
		name:        "rename_table",
		description: "Rename a table. Its rows, indexes and foreign keys move with it.",
		params:      object{"table": str("Current name."), "new_name": str("New name.")},
		required:    []string{"table", "new_name"},
		scope:       models.ScopeSchemaWrite,
		run: func(c *call) (any, error) {
			db, table, err := c.table()
			if err != nil {
				return nil, err
			}
			to, err := c.str("new_name")
			if err != nil {
				return nil, err
			}
			if err := db.RenameTable(c.ctx, table, to); err != nil {
				return nil, err
			}
			return db.Table(c.ctx, to)
		},
	},
	{
		name:        "add_column",
		description: "Add a column to a table.",
		params:      object{"table": str("Table name."), "column": columnDef},
		required:    []string{"table", "column"},
		scope:       models.ScopeSchemaWrite,
		run: func(c *call) (any, error) {
			db, table, err := c.table()
			if err != nil {
				return nil, err
			}
			var col tursodb.ColumnDef
			if err := c.arg("column", &col); err != nil {
				return nil, err
			}
			return db.AddColumn(c.ctx, table, col)
		},
	},
	{
		name:        "alter_column",
		description: "Change a column's definition (name, type, constraints, default, hidden, read_only, owner, rules). Fields you leave out of definition keep their current value. The table is rebuilt and existing values are kept; for flags or rules alone, set_column_access and set_column_rules skip the rebuild.",
		params: object{"table": str("Table name."), "column": str("Current column name."), "definition": func() object {
			def := object{}
			for k, v := range columnDef {
				def[k] = v
			}
			delete(def, "required")
			return def
		}()},
		required: []string{"table", "column", "definition"},
		scope:    models.ScopeSchemaWrite,
		run: func(c *call) (any, error) {
			db, table, err := c.table()
			if err != nil {
				return nil, err
			}
			name, err := c.str("column")
			if err != nil {
				return nil, err
			}
			t, err := db.Table(c.ctx, table)
			if err != nil {
				return nil, err
			}
			current := t.Column(name)
			if current == nil {
				return nil, fmt.Errorf("column %q does not exist on %s (see describe_table)", name, table)
			}
			col := current.Def()
			if err := c.arg("definition", &col); err != nil {
				return nil, err
			}
			return db.AlterColumn(c.ctx, table, name, col)
		},
	},
	{
		name:        "set_column_rules",
		description: "Replace a column's validation rules without rebuilding the table (an empty list removes them). " + rulesHelp,
		params:      object{"table": str("Table name."), "column": str("Column name."), "rules": rulesParam},
		required:    []string{"table", "column", "rules"},
		scope:       models.ScopeSchemaWrite,
		run: func(c *call) (any, error) {
			db, table, err := c.table()
			if err != nil {
				return nil, err
			}
			column, err := c.str("column")
			if err != nil {
				return nil, err
			}
			var rules []string
			if err := c.arg("rules", &rules); err != nil {
				return nil, err
			}
			return db.SetColumnRules(c.ctx, table, column, rules)
		},
	},
	{
		name:        "set_column_access",
		description: "Set a column's access flags without rebuilding the table. hidden: clients (anon key, end users) never see the column, and can't select, filter or order on it. read_only: clients can't set it; before hooks and the service role can (for slugs, computed fields). owner: the column holds the end user a row belongs to, and clients only see and change their own rows. Omitted flags keep their value.",
		params: object{
			"table":     str("Table name."),
			"column":    str("Column name."),
			"hidden":    boolean("Hide the column from clients."),
			"read_only": boolean("Stop clients from setting the column."),
			"owner":     boolean(ownerHelp),
		},
		required: []string{"table", "column"},
		scope:    models.ScopeSchemaWrite,
		run: func(c *call) (any, error) {
			db, table, err := c.table()
			if err != nil {
				return nil, err
			}
			column, err := c.str("column")
			if err != nil {
				return nil, err
			}
			var flags struct {
				Hidden   *bool `json:"hidden"`
				ReadOnly *bool `json:"read_only"`
				Owner    *bool `json:"owner"`
			}
			if err := c.decode(&flags); err != nil {
				return nil, err
			}
			if flags.Owner != nil {
				if _, err := db.SetColumnOwner(c.ctx, table, column, *flags.Owner); err != nil {
					return nil, err
				}
			}
			return db.SetColumnAccess(c.ctx, table, column, flags.Hidden, flags.ReadOnly)
		},
	},
	{
		name:        "rename_column",
		description: "Rename a column, keeping its data, type and constraints.",
		params:      object{"table": str("Table name."), "column": str("Current column name."), "new_name": str("New column name.")},
		required:    []string{"table", "column", "new_name"},
		scope:       models.ScopeSchemaWrite,
		run: func(c *call) (any, error) {
			db, table, err := c.table()
			if err != nil {
				return nil, err
			}
			from, err := c.str("column")
			if err != nil {
				return nil, err
			}
			to, err := c.str("new_name")
			if err != nil {
				return nil, err
			}
			return db.RenameColumn(c.ctx, table, from, to)
		},
	},
	{
		name:        "drop_column",
		description: "Drop a column and its data.",
		params:      object{"table": str("Table name."), "column": str("Column name.")},
		required:    []string{"table", "column"},
		scope:       models.ScopeSchemaWrite,
		run: func(c *call) (any, error) {
			db, table, err := c.table()
			if err != nil {
				return nil, err
			}
			name, err := c.str("column")
			if err != nil {
				return nil, err
			}
			return db.DropColumn(c.ctx, table, name)
		},
	},
	{
		name:        "create_index",
		description: "Create an index (optionally unique) on one or more columns.",
		params: object{
			"table":   str("Table name."),
			"columns": stringList("Columns to index, in order."),
			"unique":  boolean("Make it a unique index."),
			"name":    str("Index name (default: <table>_<columns>_idx)."),
		},
		required: []string{"table", "columns"},
		scope:    models.ScopeSchemaWrite,
		run: func(c *call) (any, error) {
			db, table, err := c.table()
			if err != nil {
				return nil, err
			}
			var cols []string
			if err := c.arg("columns", &cols); err != nil {
				return nil, err
			}
			unique, _ := c.args["unique"].(bool)
			return db.CreateIndex(c.ctx, table, c.optStr("name"), cols, unique)
		},
	},
	{
		name:        "drop_index",
		description: "Drop an index by name (see describe_table for index names).",
		params:      object{"name": str("Index name.")},
		required:    []string{"name"},
		scope:       models.ScopeSchemaWrite,
		run: func(c *call) (any, error) {
			name, err := c.str("name")
			if err != nil {
				return nil, err
			}
			db, err := c.db()
			if err != nil {
				return nil, err
			}
			if err := db.DropIndex(c.ctx, name); err != nil {
				return nil, err
			}
			return object{"dropped": name}, nil
		},
	},
}

var rowTools = []tool{
	{
		name:        "select_rows",
		description: `Read rows from a table with optional columns, filters, order, limit (default 100, max 1000) and offset. Returns {"rows": [...]}, plus "total" (all matching rows) when count is set. Example: {"table":"orders","filters":[{"column":"status","op":"eq","value":"paid"}],"order":[{"column":"created_at","desc":true}],"limit":20}.`,
		params: object{
			"table":   str("Table name."),
			"columns": stringList(columnsHelp),
			"filters": filtersParam,
			"order": object{"type": "array", "description": `Sort order, e.g. [{"column":"created_at","desc":true}].`, "items": object{
				"type": "object", "properties": object{"column": str("Column."), "desc": boolean("Descending.")}, "required": []string{"column"},
			}},
			"limit":  integer("At most this many rows."),
			"offset": integer("Skip this many rows."),
			"count":  boolean("Also return the total count of matching rows."),
		},
		required: []string{"table"},
		scope:    models.ScopeDataRead,
		run: func(c *call) (any, error) {
			db, table, err := c.table()
			if err != nil {
				return nil, err
			}
			var q tursodb.Query
			if err := c.decode(&q); err != nil {
				return nil, err
			}
			if err := restapi.Nest(&q); err != nil {
				return nil, err
			}
			q.Nearest, q.Actor, q.System = nil, c.actor(), c.principal.Can(models.ScopeAuthAdmin)
			rows, total, err := db.Select(c.ctx, table, q)
			if err != nil {
				return nil, err
			}
			out := object{"rows": orEmpty(rows)}
			if q.Count {
				out["total"] = total
			}
			return out, nil
		},
	},
	{
		name:        "insert_rows",
		description: `Insert rows into a table. Returns {"rows": [...], "count": n} as stored, with ids and defaults. The write runs like any data write, in one transaction: before_insert hooks (may change or reject a row), validation rules, the insert, after_insert hooks; any failure rolls back every row. on_insert hooks, webhooks and realtime follow after commit. ` + trustedWrites,
		params:      object{"table": str("Table name."), "rows": object{"type": "array", "items": anyObject("A row: column → value."), "description": `Rows to insert, e.g. [{"title":"Hello","done":false}]. Vectors are arrays of numbers, json columns take any JSON value.`}},
		required:    []string{"table", "rows"},
		scope:       models.ScopeDataWrite,
		run: func(c *call) (any, error) {
			db, table, err := c.table()
			if err != nil {
				return nil, err
			}
			var rows []map[string]any
			if err := c.arg("rows", &rows); err != nil {
				return nil, err
			}
			if err := quotas.CheckStorage(c.ctx, c.project); err != nil {
				return nil, err
			}
			return written(db.Insert(c.ctx, table, rows, c.actor()))
		},
	},
	{
		name:        "update_rows",
		description: `Set values on every row matching the filters (at least one filter is required). Returns {"rows": [...], "count": n} with the updated rows (count 0 when nothing matched). before_update hooks, validation rules and after_update hooks run in one transaction; updated() timestamp columns are refreshed. ` + trustedWrites,
		params:      object{"table": str("Table name."), "filters": filtersParam, "values": anyObject("Column → new value.")},
		required:    []string{"table", "filters", "values"},
		scope:       models.ScopeDataWrite,
		run: func(c *call) (any, error) {
			db, table, err := c.table()
			if err != nil {
				return nil, err
			}
			var filters []tursodb.Filter
			if err := c.arg("filters", &filters); err != nil {
				return nil, err
			}
			var values map[string]any
			if err := c.arg("values", &values); err != nil {
				return nil, err
			}
			if err := quotas.CheckStorage(c.ctx, c.project); err != nil {
				return nil, err
			}
			return written(db.Update(c.ctx, table, filters, values, c.actor()))
		},
	},
	{
		name:        "delete_rows",
		description: `Delete every row matching the filters (at least one filter is required). Returns {"rows": [...], "count": n} with the deleted rows. before_delete and after_delete hooks run in the same transaction and may reject the delete.`,
		params:      object{"table": str("Table name."), "filters": filtersParam},
		required:    []string{"table", "filters"},
		scope:       models.ScopeDataWrite,
		run: func(c *call) (any, error) {
			db, table, err := c.table()
			if err != nil {
				return nil, err
			}
			var filters []tursodb.Filter
			if err := c.arg("filters", &filters); err != nil {
				return nil, err
			}
			return written(db.Delete(c.ctx, table, filters, c.actor()))
		},
	},
	{
		name:        "vector_search",
		description: `Find the rows whose vector column is nearest to a vector. Returns {"rows": [...]}, nearest first, each with a _distance (smaller is closer). Filters narrow the candidates first.`,
		params: object{
			"table":   str("Table name."),
			"column":  str("The vector column."),
			"vector":  object{"type": "array", "items": object{"type": "number"}, "description": "The query vector; its length must match the column's dimensions."},
			"k":       integer("How many rows (default 10)."),
			"metric":  object{"type": "string", "enum": []string{"cosine", "l2", "dot"}, "description": "Distance metric (default cosine)."},
			"filters": filtersParam,
			"columns": stringList(columnsHelp),
		},
		required: []string{"table", "column", "vector"},
		scope:    models.ScopeDataRead,
		run: func(c *call) (any, error) {
			db, table, err := c.table()
			if err != nil {
				return nil, err
			}
			var q tursodb.Query
			if err := c.decode(&q); err != nil {
				return nil, err
			}
			q.Order = nil
			if err := restapi.Nest(&q); err != nil {
				return nil, err
			}
			var n tursodb.Nearest
			if err := c.decode(&n); err != nil {
				return nil, err
			}
			if q.Limit, err = c.int("k", 10); err != nil {
				return nil, err
			}
			q.Offset, q.Nearest, q.Actor = 0, &n, c.actor()
			rows, _, err := db.Select(c.ctx, table, q)
			if err != nil {
				return nil, err
			}
			return object{"rows": orEmpty(rows)}, nil
		},
	},
	{
		name:        "execute_sql",
		description: `Run SQL (SQLite dialect, Turso). Several statements separated by semicolons run in order on one connection and return {"results": [{statement, columns, rows (arrays in column order), rows_affected, last_insert_id}]}, one per statement. params binds ? placeholders (single statement only). Raw SQL skips hooks (before, after and on), validation rules and read-only checks, and doesn't refresh updated() columns: use insert_rows/update_rows to go through them. Column settings (hidden, read_only, rules, timestamps) follow ALTER TABLE renames and drops.`,
		params:      object{"query": str("The SQL."), "params": object{"type": "array", "items": object{}, "description": "Values for ? placeholders."}},
		required:    []string{"query"},
		scope:       models.ScopeSQL,
		run: func(c *call) (any, error) {
			query, err := c.str("query")
			if err != nil {
				return nil, err
			}
			var params []any
			if _, ok := c.args["params"]; ok {
				if err := c.arg("params", &params); err != nil {
					return nil, err
				}
			}
			db, err := c.db()
			if err != nil {
				return nil, err
			}
			if tursodb.AddsData(query) {
				if err := quotas.CheckStorage(c.ctx, c.project); err != nil {
					return nil, err
				}
			}
			results, err := db.Run(c.ctx, query, params, "mcp")
			var stmt *tursodb.StatementError
			if errors.As(err, &stmt) {
				return nil, fmt.Errorf("statement %d failed: %v (%d earlier statements ran and were not rolled back unless you used a transaction): %s", stmt.Index+1, stmt.Err, len(results), stmt.Statement)
			}
			if err != nil {
				return nil, err
			}
			return object{"results": results}, nil
		},
	},
}

const trustedWrites = "MCP acts with the key's role: with an account token or a service key the write is trusted, so read_only columns may be set and hidden columns come back. To check what an app's users can do, call REST with the anon key or an end user's token from issue_user_token."

// written is the result of a write: its rows and how many there are.
func written(rows []map[string]any, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return object{"rows": orEmpty(rows), "count": len(rows)}, nil
}

func orEmpty(rows []map[string]any) []map[string]any {
	if rows == nil {
		return []map[string]any{}
	}
	return rows
}

func (c *call) table() (*tursodb.DB, string, error) {
	table, err := c.str("table")
	if err != nil {
		return nil, "", err
	}
	db, err := c.db()
	return db, table, err
}
