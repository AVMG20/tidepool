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

// Update renames a column when the body only has a name, and otherwise
// changes it (rebuilding the table); fields left out keep their value.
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

	if _, ok := fields["name"]; ok && len(fields) == 1 {
		var in struct {
			Name string `json:"name"`
		}
		json.Unmarshal(raw, &in)
		table, err = db.RenameColumn(r, tableName, name, in.Name)
	} else {
		def := current(*col)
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

func current(c tursodb.Column) tursodb.ColumnDef {
	def := tursodb.ColumnDef{Name: c.Name, Type: c.Kind, Dimensions: c.Dimensions, NotNull: c.NotNull, PrimaryKey: c.PrimaryKey, Unique: c.Unique, References: c.References}
	if c.Default != nil {
		raw := "(" + *c.Default + ")"
		def.Default = &raw
	}
	return def
}
