// Package nearest is vector search over a table at
// /rest/v1/{ref}/{table}/nearest.
package nearest

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/handlers/rest"
	"app/projects"
	"app/restapi"
	"app/tursodb"
)

type search struct {
	Column string    `json:"column"`
	Vector []float32 `json:"vector"`
	K      int       `json:"k"`
	Metric string    `json:"metric"`
	Select string    `json:"select"`
}

var params = []string{"column", "vector", "k", "metric"}

// Index searches with ?column=embedding&vector=[...]&k=10&metric=cosine,
// plus the usual select and filters.
func Index(r *web.Request) *web.Response {
	qs := r.URL.Query()
	s := search{Column: qs.Get("column"), Metric: qs.Get("metric"), Select: qs.Get("select")}
	if v := qs.Get("k"); v != "" {
		k, err := strconv.Atoi(v)
		if err != nil {
			return access.Deny(http.StatusBadRequest, "k must be a whole number")
		}
		s.K = k
	}
	vec := strings.TrimSpace(qs.Get("vector"))
	if !strings.HasPrefix(vec, "[") {
		vec = "[" + vec + "]"
	}
	if err := json.Unmarshal([]byte(vec), &s.Vector); err != nil {
		return access.Deny(http.StatusBadRequest, "vector must be a JSON array of numbers")
	}

	return run(r, s)
}

// Store searches with a JSON body {column, vector, k, metric, select}; the
// query string may carry filters.
func Store(r *web.Request) *web.Response {
	s, res := apierr.Decode[search](r)
	if res != nil {
		return res
	}

	return run(r, s)
}

func run(r *web.Request, s search) *web.Response {
	if s.Column == "" || len(s.Vector) == 0 {
		return access.Deny(http.StatusBadRequest, "nearest needs a vector column and a vector")
	}
	if s.K <= 0 {
		s.K = 10
	}
	filters, err := restapi.Filters(r.URL.Query(), params...)
	if err != nil {
		return apierr.Response(err)
	}

	db, err := projects.DB(r, access.From(r).Project)
	if err != nil {
		return apierr.Response(err)
	}
	table, err := db.Schema(r, r.PathValue("table"))
	if err != nil {
		return apierr.Response(err)
	}
	restapi.Coerce(table, filters)

	rows, total, err := db.Select(r, table.Name, tursodb.Query{
		Columns: restapi.Select(s.Select),
		Filters: filters,
		Limit:   s.K,
		Count:   rest.PrefersCount(r),
		Nearest: &tursodb.Nearest{Column: s.Column, Vector: s.Vector, Metric: s.Metric},
		Actor:   access.From(r).Actor("rest"),
	})
	if err != nil {
		return apierr.Response(err)
	}

	res := web.JSON(rows)
	if total >= 0 {
		res = rest.WithCount(res, 0, len(rows), total)
	}
	return res
}
