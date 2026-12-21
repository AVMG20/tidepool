// Package savedqueries keeps a project's named SQL snippets.
package savedqueries

import (
	"fmt"
	"net/http"
	"strings"

	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/access"
	"app/apierr"
	"app/models"
	"app/tursodb"
)

type snippet struct {
	Name *string `json:"name"`
	SQL  *string `json:"sql"`
}

func Index(r *web.Request) *web.Response {
	queries, err := model.Query[models.SavedQuery]().WhereEq("project_id", access.From(r).Project.ID).OrderBy("name").Get(r)
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(queries)
}

func Store(r *web.Request) *web.Response {
	in, res := apierr.Decode[snippet](r)
	if res != nil {
		return res
	}
	q := models.SavedQuery{ProjectID: access.From(r).Project.ID}
	if res := fill(&q, in); res != nil {
		return res
	}
	if q.Name == "" {
		return access.Deny(http.StatusUnprocessableEntity, "a saved query needs a name")
	}

	if err := model.Create(r, &q); err != nil {
		return apierr.Response(err)
	}

	return web.Created(q)
}

func Update(r *web.Request) *web.Response {
	q, res := find(r)
	if res != nil {
		return res
	}
	in, res := apierr.Decode[snippet](r)
	if res != nil {
		return res
	}
	if res := fill(&q, in); res != nil {
		return res
	}

	if err := model.Save(r, &q); err != nil {
		return apierr.Response(err)
	}

	return web.JSON(q)
}

func Destroy(r *web.Request) *web.Response {
	q, res := find(r)
	if res != nil {
		return res
	}
	if err := model.Delete(r, &q); err != nil {
		return apierr.Response(err)
	}

	return web.NoContent()
}

func find(r *web.Request) (models.SavedQuery, *web.Response) {
	id, err := r.PathInt("id")
	if err != nil {
		return models.SavedQuery{}, access.Deny(http.StatusNotFound, "saved query not found")
	}
	q, err := model.Query[models.SavedQuery]().WhereEq("project_id", access.From(r).Project.ID).WhereEq("id", id).First(r)
	if err != nil {
		return q, apierr.Response(fmt.Errorf("%w: saved query %d", tursodb.ErrNotFound, id))
	}
	return q, nil
}

func fill(q *models.SavedQuery, in snippet) *web.Response {
	if in.Name != nil {
		q.Name = strings.TrimSpace(*in.Name)
		if q.Name == "" || len(q.Name) > 255 {
			return access.Deny(http.StatusUnprocessableEntity, "a saved query needs a name of at most 255 characters")
		}
	}
	if in.SQL != nil {
		q.SQL = *in.SQL
	}
	return nil
}
