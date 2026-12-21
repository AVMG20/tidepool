package mcp

import (
	"fmt"

	"app/backups"
	"app/models"
	"app/openapi"
	"app/projects"
	"app/services"
)

// Saved queries and database backups: both need the sql scope, like
// execute_sql, since a backup holds every row and a restore replaces them.

var savedQueryTools = []tool{
	{
		name:        "list_saved_queries",
		description: `List the project's saved SQL queries [{id, name, sql, created_at, updated_at}] by name. They are the snippets in the dashboard's SQL editor sidebar; run one by passing its sql to execute_sql.`,
		scope:       models.ScopeSQL,
		run: func(c *call) (any, error) {
			return projects.SavedQueries(c.ctx, c.project)
		},
	},
	{
		name:        "create_saved_query",
		description: `Save a named SQL query, so people find it in the dashboard's SQL editor. Returns the saved query with its id. Example: {"name":"Signups this week","sql":"SELECT COUNT(*) FROM _tp_users WHERE created_at > date('now','-7 days')"}.`,
		params:      object{"name": str("A name of at most 255 characters."), "sql": str("The SQL text; it isn't run or checked.")},
		required:    []string{"name", "sql"},
		scope:       models.ScopeSQL,
		run: func(c *call) (any, error) {
			var in projects.QueryInput
			if err := c.decode(&in); err != nil {
				return nil, err
			}
			return projects.SaveQuery(c.ctx, c.project, in)
		},
	},
	{
		name:        "update_saved_query",
		description: "Rename a saved query or replace its SQL. Pass its id (see list_saved_queries) and the fields to change. Returns the saved query.",
		params:      object{"id": integer("The saved query's id."), "name": str("A new name."), "sql": str("New SQL text.")},
		required:    []string{"id"},
		scope:       models.ScopeSQL,
		run: func(c *call) (any, error) {
			id, err := c.id("id")
			if err != nil {
				return nil, err
			}
			var in projects.QueryInput
			if err := c.decode(&in); err != nil {
				return nil, err
			}
			q, err := projects.UpdateQuery(c.ctx, c.project, id, in)
			if err != nil {
				return nil, fmt.Errorf("%w (see list_saved_queries)", err)
			}
			return q, nil
		},
	},
	{
		name:        "delete_saved_query",
		description: "Delete a saved query by id (see list_saved_queries).",
		params:      object{"id": integer("The saved query's id.")},
		required:    []string{"id"},
		scope:       models.ScopeSQL,
		run: func(c *call) (any, error) {
			id, err := c.id("id")
			if err != nil {
				return nil, err
			}
			if err := projects.DeleteQuery(c.ctx, c.project, id); err != nil {
				return nil, fmt.Errorf("%w (see list_saved_queries)", err)
			}
			return object{"deleted": id}, nil
		},
	},
}

var backupTools = []tool{
	{
		name: "list_backups",
		description: "List the project's database backups, newest first: {backups: [{id, kind (auto, manual or pre_restore), created_at, size_bytes, download_url}], automatic: {enabled, retention}}. " +
			"Each backup is a standard SQLite file; download_url needs the same key (Authorization: Bearer). GET /api/v1/projects/{ref}/database/download gives a fresh copy of the live database.",
		scope: models.ScopeSQL,
		run: func(c *call) (any, error) {
			list, err := services.From(c.ctx).Backups.List(c.project.Ref)
			if err != nil {
				return nil, err
			}
			out := make([]object, len(list))
			for i, b := range list {
				out[i] = backupView(c, b)
			}
			return object{
				"backups":      out,
				"automatic":    projects.AutoBackups(c.ctx),
				"manual_limit": backups.MaxManual,
				"note":         "Automatic daily backups are an install-wide setting an admin turns on; manual backups always work, and the oldest manual one goes past the limit.",
			}, nil
		},
	},
	{
		name:        "create_backup",
		description: "Back up the project's database now (a consistent snapshot; writes carry on). Take one before a risky migration. Returns the backup.",
		scope:       models.ScopeSQL,
		run: func(c *call) (any, error) {
			b, err := projects.CreateBackup(c.ctx, c.project)
			if err != nil {
				return nil, err
			}
			return backupView(c, b), nil
		},
	},
	{
		name: "restore_backup",
		description: "Replace the project's whole database (every table, row, end user and column setting) with a backup. The current database is backed up first, as a pre_restore backup returned in safety_backup, " +
			"so restoring that one undoes this. Writes made after the backup are lost. Confirm with the user before you call it.",
		params:   object{"id": str("The backup's id (see list_backups).")},
		required: []string{"id"},
		scope:    models.ScopeSQL,
		run: func(c *call) (any, error) {
			id, err := c.str("id")
			if err != nil {
				return nil, err
			}
			safety, err := projects.RestoreBackup(c.ctx, c.project, id, "mcp")
			if err != nil {
				return nil, err
			}
			return object{"restored": id, "safety_backup": backupView(c, safety)}, nil
		},
	},
	{
		name:        "delete_backup",
		description: "Delete a stored backup by id (see list_backups). The database itself is not touched.",
		params:      object{"id": str("The backup's id.")},
		required:    []string{"id"},
		scope:       models.ScopeSQL,
		run: func(c *call) (any, error) {
			id, err := c.str("id")
			if err != nil {
				return nil, err
			}
			if err := services.From(c.ctx).Backups.Delete(c.project.Ref, id); err != nil {
				return nil, err
			}
			return object{"deleted": id}, nil
		},
	},
}

func backupView(c *call, b backups.Backup) object {
	return object{
		"id":           b.ID,
		"kind":         b.Kind,
		"created_at":   b.CreatedAt,
		"size_bytes":   b.SizeBytes,
		"download_url": openapi.BaseURL(c.ctx) + "/api/v1/projects/" + c.project.Ref + "/backups/" + b.ID + "/download",
	}
}
