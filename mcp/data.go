package mcp

import (
	"errors"
	"fmt"

	"app/models"
	"app/tursodb"
)

var columnDef = object{
	"type":        "object",
	"description": "A column definition.",
	"properties": object{
		"name":        str("Column name: letters, digits and underscores."),
		"type":        object{"type": "string", "enum": tursodb.Kinds, "description": "Column type. vector needs dimensions; json stores any JSON value; boolean is stored as 0/1."},
		"dimensions":  integer("Number of dimensions, for vector columns (e.g. 1536)."),
		"not_null":    boolean("Reject NULL values."),
		"default":     str("Default value as SQL text, e.g. 0, 'draft', now() (for datetime) or true."),
		"primary_key": boolean("Make this the primary key. Without one, an integer id primary key is added."),
		"unique":      boolean("Add a UNIQUE constraint."),
		"references": object{
			"type":        "object",
			"description": "A foreign key.",
			"properties":  object{"table": str("Referenced table."), "column": str("Referenced column (usually id)."), "on_delete": str("cascade, set null, restrict or no action.")},
			"required":    []string{"table", "column"},
		},
	},
	"required": []string{"name", "type"},
}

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
		description: "List the project's tables and views with their columns, indexes and row counts.",
		scope:       models.ScopeDataRead,
		run: func(c *call) (any, error) {
			db, err := c.db()
			if err != nil {
				return nil, err
			}
			tables, err := db.Tables(c.ctx)
			if tables == nil && err == nil {
				tables = []tursodb.Table{}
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
			return db.Table(c.ctx, table)
		},
	},
	{
		name:        "create_table",
		description: "Create a table. Without a primary_key column an integer `id` primary key is added; timestamps adds created_at. Use type vector with dimensions for embeddings.",
		params: object{
			"name":       str("Table name."),
			"columns":    object{"type": "array", "items": columnDef, "description": "The columns."},
			"timestamps": boolean("Add a created_at column defaulting to now."),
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
		description: "Drop a table and all its rows. This cannot be undone.",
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
		description: "Change a column's definition (type, name, constraints, default). The table is rebuilt and existing values are converted.",
		params:      object{"table": str("Table name."), "column": str("Current column name."), "definition": columnDef},
		required:    []string{"table", "column", "definition"},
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
			var col tursodb.ColumnDef
			if err := c.arg("definition", &col); err != nil {
				return nil, err
			}
			return db.AlterColumn(c.ctx, table, name, col)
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
			"name":    str("Index name (default: idx_<table>_<columns>)."),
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
		description: "Read rows from a table with optional columns, filters, order, limit (default 100, max 1000) and offset. Set count to get the total number of matching rows.",
		params: object{
			"table":   str("Table name."),
			"columns": stringList("Columns to return (default all)."),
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
			q.Nearest = nil
			rows, total, err := db.Select(c.ctx, table, q)
			if err != nil {
				return nil, err
			}
			out := object{"rows": rows}
			if q.Count {
				out["total"] = total
			}
			return out, nil
		},
	},
	{
		name:        "insert_rows",
		description: "Insert rows into a table and return them as stored. Before-insert hooks run and may reject or change rows.",
		params:      object{"table": str("Table name."), "rows": object{"type": "array", "items": anyObject("A row: column → value."), "description": "Rows to insert."}},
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
			return db.Insert(c.ctx, table, rows, c.actor())
		},
	},
	{
		name:        "update_rows",
		description: "Set values on every row matching the filters (at least one filter is required) and return the updated rows.",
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
			return db.Update(c.ctx, table, filters, values, c.actor())
		},
	},
	{
		name:        "delete_rows",
		description: "Delete every row matching the filters (at least one filter is required) and return the deleted rows.",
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
			return db.Delete(c.ctx, table, filters, c.actor())
		},
	},
	{
		name:        "vector_search",
		description: "Find the rows whose vector column is nearest to a vector. Rows come back nearest first with a _distance.",
		params: object{
			"table":   str("Table name."),
			"column":  str("The vector column."),
			"vector":  object{"type": "array", "items": object{"type": "number"}, "description": "The query vector; its length must match the column's dimensions."},
			"k":       integer("How many rows (default 10)."),
			"metric":  object{"type": "string", "enum": []string{"cosine", "l2", "dot"}, "description": "Distance metric (default cosine)."},
			"filters": filtersParam,
			"columns": stringList("Columns to return (default all)."),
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
			var n tursodb.Nearest
			if err := c.decode(&n); err != nil {
				return nil, err
			}
			if q.Limit, err = c.int("k", 10); err != nil {
				return nil, err
			}
			q.Order, q.Offset, q.Nearest = nil, 0, &n
			rows, _, err := db.Select(c.ctx, table, q)
			return rows, err
		},
	},
	{
		name:        "execute_sql",
		description: "Run SQL (SQLite dialect, Turso). Several statements separated by semicolons run in order on one connection and return one result each. params binds ? placeholders (single statement only). Raw SQL does not run hooks.",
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

func (c *call) table() (*tursodb.DB, string, error) {
	table, err := c.str("table")
	if err != nil {
		return nil, "", err
	}
	db, err := c.db()
	return db, table, err
}
