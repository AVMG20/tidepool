// Package sqlqueries runs raw SQL against a project's database.
package sqlqueries

import (
	"errors"
	"net/http"

	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/projects"
	"app/quotas"
	"app/tursodb"
)

type query struct {
	Query  string `json:"query"`
	Params []any  `json:"params"`
}

// Store runs one or more statements and returns a result per statement. A
// failing statement stops the run: the 400 response carries its index and
// the results of the statements before it.
func Store(r *web.Request) *web.Response {
	in, res := apierr.Decode[query](r)
	if res != nil {
		return res
	}
	db, err := projects.DB(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}

	if tursodb.AddsData(in.Query) {
		if err := quotas.CheckStorage(r, access.From(r).Project); err != nil {
			return apierr.Response(err)
		}
	}
	results, err := db.Run(r, in.Query, in.Params, "sql")
	if results == nil {
		results = []tursodb.Result{}
	}
	var stmt *tursodb.StatementError
	if errors.As(err, &stmt) {
		return web.JSON(map[string]any{"error": apierr.Statement(stmt), "results": results}).WithStatus(http.StatusBadRequest)
	}
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(map[string]any{"results": results})
}
