// Package rest is the PostgREST-style data API at /rest/v1/{ref}/{table}.
package rest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/models"
	"app/openapi"
	"app/projects"
	"app/quotas"
	"app/restapi"
	"app/tursodb"
)

// Index reads rows: ?select=a,b&order=a.desc&limit=10&offset=0&col=op.value.
// Keys with the auth:admin scope can read the system tables (_tp_sessions, ...)
// too. With count=exact (or Prefer: count=exact) it sends X-Total-Count.
func Index(r *web.Request) *web.Response {
	q, err := restapi.Parse(r.URL.Query())
	if err != nil {
		return apierr.Response(err)
	}
	q.Count = q.Count || PrefersCount(r)
	q.Actor = access.From(r).Actor("rest")

	q.System = access.From(r).Can(models.ScopeAuthAdmin)

	db, err := projects.DB(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}

	rows, total, err := db.Select(r, r.PathValue("table"), q)
	if err != nil {
		return apierr.Response(err)
	}

	res := web.JSON(rows)
	if q.Count {
		res = WithCount(res, q.Offset, len(rows), total)
	}
	return res
}

// Store inserts an object or an array of objects and returns the stored rows,
// or what select picks from them, as the other writes do.
func Store(r *web.Request) *web.Response {
	records, res := records(r)
	if res != nil {
		return res
	}
	db, table, err := open(r)
	if err != nil {
		return apierr.Response(err)
	}
	pick, err := returning(r, db, table)
	if err != nil {
		return apierr.Response(err)
	}
	if err := quotas.CheckStorage(r, access.From(r).Project); err != nil {
		return apierr.Response(err)
	}

	rows, err := db.Insert(r, table.Name, records, access.From(r).Actor("rest"))
	if err == nil {
		rows, err = pick(rows)
	}
	if err != nil {
		return apierr.Response(err)
	}

	return web.Created(rows)
}

// Update changes the rows matching the query's filters.
func Update(r *web.Request) *web.Response {
	values, res := apierr.Decode[map[string]any](r)
	if res != nil {
		return res
	}
	db, table, filters, err := filtered(r)
	if err != nil {
		return apierr.Response(err)
	}
	pick, err := returning(r, db, table)
	if err != nil {
		return apierr.Response(err)
	}
	if err := quotas.CheckStorage(r, access.From(r).Project); err != nil {
		return apierr.Response(err)
	}

	rows, err := db.Update(r, table.Name, filters, values, access.From(r).Actor("rest"))
	if err == nil {
		rows, err = pick(rows)
	}
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(rows)
}

// Destroy deletes the rows matching the query's filters and returns them.
func Destroy(r *web.Request) *web.Response {
	db, table, filters, err := filtered(r)
	if err != nil {
		return apierr.Response(err)
	}
	pick, err := returning(r, db, table)
	if err != nil {
		return apierr.Response(err)
	}

	rows, err := db.Delete(r, table.Name, filters, access.From(r).Actor("rest"))
	if err == nil {
		rows, err = pick(rows)
	}
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(rows)
}

// Schema is the project's OpenAPI document, describing every table.
func Schema(r *web.Request) *web.Response {
	doc, err := openapi.Document(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(doc)
}

// PrefersCount reports whether the request asks for the total row count
// with a Prefer: count=exact header.
func PrefersCount(r *web.Request) bool {
	return strings.Contains(r.Header.Get("Prefer"), "count=exact")
}

// WithCount adds the X-Total-Count and Content-Range headers.
func WithCount(res *web.Response, offset, n int, total int64) *web.Response {
	rng := "*"
	if n > 0 {
		rng = fmt.Sprintf("%d-%d", offset, offset+n-1)
	}
	return res.WithHeader("X-Total-Count", strconv.FormatInt(total, 10)).
		WithHeader("Content-Range", rng+"/"+strconv.FormatInt(total, 10))
}

func open(r *web.Request) (*tursodb.DB, *tursodb.Table, error) {
	db, err := projects.DB(r, access.From(r).Project)
	if err != nil {
		return nil, nil, err
	}
	table, err := db.Schema(r, r.PathValue("table"))
	return db, table, err
}

// returning checks a write's select before anything is written.
func returning(r *web.Request, db *tursodb.DB, table *tursodb.Table) (func([]map[string]any) ([]map[string]any, error), error) {
	cols, embeds, err := restapi.Select(r.URL.Query().Get("select"))
	if err != nil {
		return nil, err
	}
	if len(embeds) > 0 && !access.From(r).Can(models.ScopeDataRead) {
		return nil, &tursodb.RejectedError{Status: http.StatusForbidden, Message: "this key lacks the data:read scope, which selecting related rows needs"}
	}
	return db.Returning(r, table.Name, tursodb.Query{Columns: cols, Embeds: embeds, Actor: access.From(r).Actor("rest")})
}

func filtered(r *web.Request) (*tursodb.DB, *tursodb.Table, []tursodb.Filter, error) {
	params := r.URL.Query()
	for _, name := range []string{"limit", "offset", "order"} {
		if params.Has(name) {
			return nil, nil, nil, fmt.Errorf("%w: %s doesn't apply to updates and deletes; they change every row the filters match", tursodb.ErrInvalid, name)
		}
	}
	filters, err := restapi.Filters(params)
	if err != nil {
		return nil, nil, nil, err
	}
	db, table, err := open(r)
	if err != nil {
		return nil, nil, nil, err
	}
	return db, table, filters, nil
}

func records(r *web.Request) ([]map[string]any, *web.Response) {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, access.Deny(http.StatusBadRequest, "could not read the request body")
	}
	var one map[string]any
	if err := json.Unmarshal(raw, &one); err == nil && one != nil {
		return []map[string]any{one}, nil
	}
	var many []map[string]any
	if err := json.Unmarshal(raw, &many); err != nil {
		return nil, access.Deny(http.StatusBadRequest, "the body must be a JSON object or an array of objects")
	}
	return many, nil
}
