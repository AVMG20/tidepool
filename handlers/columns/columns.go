// Package columns is the management API's column resource.
package columns

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/projects"
	"app/tursodb"
)

func Store(r *web.Request) *web.Response {
	def, res := apierr.Decode[tursodb.ColumnDef](r)
	if res != nil {
		return res
	}
	db, err := projects.DB(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}

	table, err := db.AddColumn(r, r.PathValue("table"), def)
	if err != nil {
		return apierr.Response(err)
	}

	return web.Created(table)
}

// Update renames a column when the body only has a name, sets its access
// flags and rules when it only has hidden, read_only, owner and/or rules, and
// otherwise changes it (rebuilding the table); fields left out keep their
// value.
func Update(r *web.Request) *web.Response {
	tableName, name := r.PathValue("table"), r.PathValue("column")
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return access.Deny(http.StatusBadRequest, "could not read the request body")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return access.Deny(http.StatusBadRequest, "the body must be a JSON object")
	}

	db, err := projects.DB(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}
	table, err := db.Table(r, tableName)
	if err != nil {
		return apierr.Response(err)
	}
	col := table.Column(name)
	if col == nil {
		return apierr.Response(fmt.Errorf("%w: column %q does not exist on %s", tursodb.ErrNotFound, name, tableName))
	}

	switch _, rename := fields["name"]; {
	case rename && len(fields) == 1:
		var in struct {
			Name string `json:"name"`
		}
		json.Unmarshal(raw, &in)
		table, err = db.RenameColumn(r, tableName, name, in.Name)
	case onlyMeta(fields):
		var in struct {
			Hidden   *bool     `json:"hidden"`
			ReadOnly *bool     `json:"read_only"`
			Owner    *bool     `json:"owner"`
			Rules    *[]string `json:"rules"`
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			return access.Deny(http.StatusBadRequest, "hidden, read_only and owner must be booleans and rules a list of strings")
		}
		if in.Owner != nil {
			if table, err = db.SetColumnOwner(r, tableName, name, *in.Owner); err != nil {
				return apierr.Response(err)
			}
		}
		if in.Rules != nil {
			if table, err = db.SetColumnRules(r, tableName, name, *in.Rules); err != nil {
				return apierr.Response(err)
			}
		}
		if in.Hidden != nil || in.ReadOnly != nil {
			table, err = db.SetColumnAccess(r, tableName, name, in.Hidden, in.ReadOnly)
		}
	default:
		def := col.Def()
		if err := json.Unmarshal(raw, &def); err != nil {
			return access.Deny(http.StatusBadRequest, "invalid column definition: "+err.Error())
		}
		table, err = db.AlterColumn(r, tableName, name, def)
	}
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(table)
}

func Destroy(r *web.Request) *web.Response {
	db, err := projects.DB(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}
	table, err := db.DropColumn(r, r.PathValue("table"), r.PathValue("column"))
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(table)
}

// onlyMeta reports whether a change only touches what is kept beside the
// table (access flags and rules), so it needs no rebuild.
func onlyMeta(fields map[string]json.RawMessage) bool {
	for k := range fields {
		if k != "hidden" && k != "read_only" && k != "owner" && k != "rules" {
			return false
		}
	}
	return len(fields) > 0
}
