package webhooks

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/tursodb"
)

// Input creates or changes a webhook. Nil fields keep their value.
type Input struct {
	Name    *string            `json:"name"`
	URL     *string            `json:"url"`
	Table   *string            `json:"table"`
	Events  *[]string          `json:"events"`
	Headers *map[string]string `json:"headers"`
	Enabled *bool              `json:"enabled"`
}

// Created is a new webhook with its signing secret, shown once.
type Created struct {
	models.Webhook
	Secret string `json:"secret"`
}

func List(ctx context.Context, project *models.Project) ([]models.Webhook, error) {
	return model.Query[models.Webhook]().WhereEq("project_id", project.ID).OrderBy("id").Get(ctx)
}

func Find(ctx context.Context, project *models.Project, id int64) (models.Webhook, error) {
	wh, err := model.Query[models.Webhook]().WhereEq("project_id", project.ID).WhereEq("id", id).First(ctx)
	if errors.As(err, new(*db.NotFoundError)) {
		return wh, fmt.Errorf("%w: webhook %d does not exist", tursodb.ErrNotFound, id)
	}
	return wh, err
}

// Create stores a webhook with a fresh secret. It defaults to every table
// and every event.
func Create(ctx context.Context, project *models.Project, in Input) (Created, error) {
	wh := models.Webhook{ProjectID: project.ID, Table: "*", Enabled: true, Secret: newSecret()}
	wh.Events.V = Events
	wh.Headers.V = map[string]string{}
	if in.URL == nil {
		return Created{}, fmt.Errorf("%w: url is required", tursodb.ErrInvalid)
	}
	if err := apply(&wh, in); err != nil {
		return Created{}, err
	}
	if wh.Name == "" {
		wh.Name = wh.URL
	}
	if err := model.Create(ctx, &wh); err != nil {
		return Created{}, err
	}
	return Created{Webhook: wh, Secret: wh.Secret}, nil
}

// RotateSecret gives the webhook a new signing secret, returned once.
func RotateSecret(ctx context.Context, wh models.Webhook) (Created, error) {
	wh.Secret = newSecret()
	if err := model.Save(ctx, &wh); err != nil {
		return Created{}, err
	}
	return Created{Webhook: wh, Secret: wh.Secret}, nil
}

func newSecret() string {
	return "whsec_" + rand.Text()
}

func Update(ctx context.Context, wh models.Webhook, in Input) (models.Webhook, error) {
	if err := apply(&wh, in); err != nil {
		return wh, err
	}
	return wh, model.Save(ctx, &wh)
}

func Delete(ctx context.Context, wh models.Webhook) error {
	if _, err := model.Query[models.WebhookDelivery]().WhereEq("webhook_id", wh.ID).Delete(ctx); err != nil {
		return err
	}
	return model.Delete(ctx, &wh)
}

// Deliveries returns a project's latest deliveries, newest first, for one
// webhook when webhookID is not zero.
func Deliveries(ctx context.Context, project *models.Project, webhookID int64, limit int) ([]models.WebhookDelivery, error) {
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	return model.Query[models.WebhookDelivery]().
		WhereEq("project_id", project.ID).
		When(webhookID != 0, func(q *model.Builder[models.WebhookDelivery]) *model.Builder[models.WebhookDelivery] {
			return q.WhereEq("webhook_id", webhookID)
		}).
		OrderByDesc("id").
		Limit(limit).
		Get(ctx)
}

func apply(wh *models.Webhook, in Input) error {
	if in.Name != nil {
		wh.Name = strings.TrimSpace(*in.Name)
	}
	if in.URL != nil {
		if err := checkURL(*in.URL); err != nil {
			return err
		}
		wh.URL = *in.URL
	}
	if in.Table != nil {
		if *in.Table != "*" && !tursodb.ValidIdent(*in.Table) {
			return fmt.Errorf("%w: table %q must be a table name or \"*\"", tursodb.ErrInvalid, *in.Table)
		}
		wh.Table = *in.Table
	}
	if in.Events != nil {
		events := []string{}
		for _, e := range *in.Events {
			e = strings.ToUpper(e)
			if !slices.Contains(Events, e) {
				return fmt.Errorf("%w: event %q must be one of %v", tursodb.ErrInvalid, e, Events)
			}
			if !slices.Contains(events, e) {
				events = append(events, e)
			}
		}
		if len(events) == 0 {
			return fmt.Errorf("%w: a webhook needs at least one event", tursodb.ErrInvalid)
		}
		wh.Events.V = events
	}
	if in.Headers != nil {
		wh.Headers.V = *in.Headers
		if wh.Headers.V == nil {
			wh.Headers.V = map[string]string{}
		}
	}
	if in.Enabled != nil {
		wh.Enabled = *in.Enabled
	}
	return nil
}

func checkURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%w: url must be an absolute http or https URL", tursodb.ErrInvalid)
	}
	return nil
}
