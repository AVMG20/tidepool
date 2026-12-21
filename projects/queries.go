package projects

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"go.laravel.com/model"

	"app/models"
	"app/tursodb"
)

// ErrQueryName is a saved query's missing or too long name.
var ErrQueryName = errors.New("a saved query needs a name of at most 255 characters")

// QueryInput changes a saved query; nil leaves a field as it is.
type QueryInput struct {
	Name *string `json:"name"`
	SQL  *string `json:"sql"`
}

// SavedQueries lists the project's saved SQL queries by name.
func SavedQueries(ctx context.Context, project *models.Project) ([]models.SavedQuery, error) {
	return model.Query[models.SavedQuery]().WhereEq("project_id", project.ID).OrderBy("name").OrderBy("id").Get(ctx)
}

// SaveQuery stores a new named query.
func SaveQuery(ctx context.Context, project *models.Project, in QueryInput) (models.SavedQuery, error) {
	q := models.SavedQuery{ProjectID: project.ID}
	if in.Name == nil {
		return q, ErrQueryName
	}
	if err := fillQuery(&q, in); err != nil {
		return q, err
	}
	return q, model.Create(ctx, &q)
}

// UpdateQuery renames a saved query or replaces its SQL.
func UpdateQuery(ctx context.Context, project *models.Project, id int64, in QueryInput) (models.SavedQuery, error) {
	q, err := FindQuery(ctx, project, id)
	if err != nil {
		return q, err
	}
	if err := fillQuery(&q, in); err != nil {
		return q, err
	}
	return q, model.Save(ctx, &q)
}

// DeleteQuery removes a saved query.
func DeleteQuery(ctx context.Context, project *models.Project, id int64) error {
	q, err := FindQuery(ctx, project, id)
	if err != nil {
		return err
	}
	return model.Delete(ctx, &q)
}

// FindQuery returns the project's saved query with id, or a not-found error.
func FindQuery(ctx context.Context, project *models.Project, id int64) (models.SavedQuery, error) {
	q, err := model.Query[models.SavedQuery]().WhereEq("project_id", project.ID).WhereEq("id", id).First(ctx)
	if err != nil {
		return q, fmt.Errorf("%w: saved query %d", tursodb.ErrNotFound, id)
	}
	return q, nil
}

func fillQuery(q *models.SavedQuery, in QueryInput) error {
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" || len(name) > 255 {
			return ErrQueryName
		}
		q.Name = name
	}
	if in.SQL != nil {
		q.SQL = *in.SQL
	}
	return nil
}
