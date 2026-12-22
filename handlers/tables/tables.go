// Package tables is the management API's table resource.
package tables

import (
	"net/http"

	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/models"
	"app/projects"
	"app/tursodb"
)

// Index lists the tables, or with ?system=true Tidepool's own ones, which
// takes the auth:admin scope.
func Index(r *web.Request) *web.Response {
	db, err := projects.DB(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}
	if r.URL.Query().Get("system") == "true" {
		if !access.From(r).Can(models.ScopeAuthAdmin) {
			return access.Deny(http.StatusForbidden, "listing system tables takes the auth:admin scope")
		}
		tables, err := db.SystemTables(r)
		if err != nil {
			return apierr.Response(err)
		}
		return web.JSON(tables)
	}
	tables, err := db.Tables(r)
	if err != nil {
		return apierr.Response(err)
	}
	if tables == nil {
		tables = []tursodb.Table{}
	}
	if isClient(r) {
		for i, t := range tables {
			tables[i] = t.ForClients()
		}
	}

	return web.JSON(tables)
}

func Store(r *web.Request) *web.Response {
	def, res := apierr.Decode[tursodb.TableDef](r)
	if res != nil {
		return res
	}
	db, err := projects.DB(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}

	table, err := db.CreateTable(r, def)
	if err != nil {
		return apierr.Response(err)
	}

	return web.Created(table)
}

func Show(r *web.Request) *web.Response {
	db, err := projects.DB(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}
	if name := r.PathValue("table"); tursodb.IsSystemTable(name) && access.From(r).Can(models.ScopeAuthAdmin) {
		table, err := db.SystemTable(r, name)
		if err != nil {
			return apierr.Response(err)
		}
		return web.JSON(table)
	}
	table, err := db.Table(r, r.PathValue("table"))
	if err != nil {
		return apierr.Response(err)
	}
	if isClient(r) {
		return web.JSON(table.ForClients())
	}

	return web.JSON(table)
}

func Update(r *web.Request) *web.Response {
	in, res := apierr.Decode[struct {
		Name string `json:"name"`
	}](r)
	if res != nil {
		return res
	}
	db, err := projects.DB(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}

	if err := db.RenameTable(r, r.PathValue("table"), in.Name); err != nil {
		return apierr.Response(err)
	}
	table, err := db.Table(r, in.Name)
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
	if err := db.DropTable(r, r.PathValue("table")); err != nil {
		return apierr.Response(err)
	}

	return web.NoContent()
}

// isClient reports an anon key, which sees tables without their hidden
// columns, as the REST API shows them.
func isClient(r *web.Request) bool {
	return access.From(r).Actor("api").IsClient()
}
