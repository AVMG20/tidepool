// Package tables is the management API's table resource.
package tables

import (
	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/projects"
	"app/tursodb"
)

func Index(r *web.Request) *web.Response {
	db, err := projects.DB(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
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
