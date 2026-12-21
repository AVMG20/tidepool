// Package indexes is the management API's index resource.
package indexes

import (
	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/projects"
)

type newIndex struct {
	Name    string   `json:"name"`
	Columns []string `json:"columns"`
	Unique  bool     `json:"unique"`
}

func Store(r *web.Request) *web.Response {
	in, res := apierr.Decode[newIndex](r)
	if res != nil {
		return res
	}
	db, err := projects.DB(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}

	table, err := db.CreateIndex(r, r.PathValue("table"), in.Name, in.Columns, in.Unique)
	if err != nil {
		return apierr.Response(err)
	}

	return web.Created(table)
}

func Destroy(r *web.Request) *web.Response {
	name := r.PathValue("name")
	db, err := projects.DB(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}

	if err := db.DropIndex(r, name); err != nil {
		return apierr.Response(err)
	}

	return web.NoContent()
}
