// Package webhooks POSTs committed row changes to the URLs projects register,
// signed with each webhook's secret, retrying failed deliveries.
package webhooks

import (
	"bytes"
	"context"
	"crypto/hmac"
	cryptorand "crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"slices"
	"sync"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/tursodb"
)

const (
	Attempts     = 3
	Timeout      = 10 * time.Second
	keepResponse = 2 << 10
	keep         = 200
)

// Events a webhook may subscribe to.
var Events = []string{"INSERT", "UPDATE", "DELETE"}

// Payload is the JSON body of a delivery.
type Payload struct {
	Type            string         `json:"type"`
	Table           string         `json:"table"`
	Record          map[string]any `json:"record"`
	OldRecord       map[string]any `json:"old_record"`
	Project         string         `json:"project"`
	CommitTimestamp time.Time      `json:"commit_timestamp"`
}

// Dispatcher turns changes from the bus into deliveries. Run it often: each
// run delivers what was committed since the last one and retries the
// deliveries that are due.
type Dispatcher struct {
	changes <-chan tursodb.Change
	client  *http.Client
	// Backoff is the wait before the second and third attempts.
	Backoff []time.Duration

	mu      sync.Mutex
	pending []delivery
}

type delivery struct {
	webhook models.Webhook
	id      string
	event   string
	body    []byte
	attempt int
	due     time.Time
}

type outcome struct {
	status   int
	response string
	err      error
	duration time.Duration
}

// NewDispatcher delivers the bus's changes with client.
func NewDispatcher(bus *tursodb.Bus, client *http.Client) *Dispatcher {
	changes, _ := bus.Subscribe("")
	return &Dispatcher{
		changes: changes,
		client:  client,
		Backoff: []time.Duration{5 * time.Second, 30 * time.Second},
	}
}

// Run delivers new changes and due retries, waiting for their attempts.
func (d *Dispatcher) Run(ctx context.Context) error {
	batch, err := d.fresh(ctx)
	if err != nil {
		return err
	}
	batch = append(batch, d.due()...)

	outcomes := make([]outcome, len(batch))
	var wg sync.WaitGroup
	for i := range batch {
		wg.Go(func() { outcomes[i] = d.send(ctx, batch[i]) })
	}
	wg.Wait()

	for i, dl := range batch {
		if _, err := record(ctx, dl, outcomes[i]); err != nil {
			laravel.Report(ctx, err)
		}
		if outcomes[i].err != nil && dl.attempt < Attempts {
			dl.attempt++
			dl.due = time.Now().Add(d.Backoff[min(dl.attempt-2, len(d.Backoff)-1)])
			d.mu.Lock()
			d.pending = append(d.pending, dl)
			d.mu.Unlock()
		}
	}
	return nil
}

// Test sends a sample event to the webhook once and records the delivery.
func (d *Dispatcher) Test(ctx context.Context, project *models.Project, wh models.Webhook) (models.WebhookDelivery, error) {
	table := wh.Table
	if table == "*" {
		table = "example"
	}
	body, err := json.Marshal(Payload{
		Type:            "TEST",
		Table:           table,
		Record:          map[string]any{"id": 1, "message": "This is a test event from Tidepool."},
		Project:         project.Ref,
		CommitTimestamp: time.Now().UTC(),
	})
	if err != nil {
		return models.WebhookDelivery{}, err
	}
	dl := delivery{webhook: wh, id: newID(), event: "TEST", body: body, attempt: 1}
	return record(ctx, dl, d.send(ctx, dl))
}

func (d *Dispatcher) fresh(ctx context.Context) ([]delivery, error) {
	var out []delivery
	hooks := map[string][]models.Webhook{}
	for _, c := range drain(d.changes) {
		if !slices.Contains(Events, c.Type) {
			continue
		}
		whs, ok := hooks[c.Project]
		if !ok {
			var err error
			if whs, err = enabled(ctx, c.Project); err != nil {
				return nil, err
			}
			hooks[c.Project] = whs
		}
		for _, wh := range whs {
			if !matches(wh, c.Table, c.Type) {
				continue
			}
			body, err := json.Marshal(Payload{Type: c.Type, Table: c.Table, Record: c.Record, OldRecord: c.OldRecord, Project: c.Project, CommitTimestamp: c.CommitTimestamp})
			if err != nil {
				return nil, err
			}
			out = append(out, delivery{webhook: wh, id: newID(), event: c.Type, body: body, attempt: 1})
		}
	}
	return out, nil
}

func (d *Dispatcher) due() []delivery {
	d.mu.Lock()
	defer d.mu.Unlock()

	now := time.Now()
	var due, later []delivery
	for _, dl := range d.pending {
		if dl.due.After(now) {
			later = append(later, dl)
		} else {
			due = append(due, dl)
		}
	}
	d.pending = later
	return due
}

func (d *Dispatcher) send(ctx context.Context, dl delivery) outcome {
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, dl.webhook.URL, bytes.NewReader(dl.body))
	if err != nil {
		return outcome{err: err}
	}
	for k, v := range dl.webhook.Headers.V {
		req.Header.Set(k, v)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Tidepool-Webhooks/1")
	req.Header.Set("X-Tidepool-Signature", Sign(dl.webhook.Secret, dl.body))
	req.Header.Set("X-Tidepool-Event", dl.event)
	req.Header.Set("X-Tidepool-Delivery", dl.id)

	res, err := d.client.Do(req)
	if err != nil {
		return outcome{err: err, duration: time.Since(start)}
	}
	defer res.Body.Close()

	data, _ := io.ReadAll(io.LimitReader(res.Body, keepResponse))
	out := outcome{status: res.StatusCode, response: string(data), duration: time.Since(start)}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		out.err = fmt.Errorf("the endpoint answered %d", res.StatusCode)
	}
	return out
}

// Sign returns the X-Tidepool-Signature header for body: "sha256=" and the
// hex HMAC-SHA256 of the body keyed with the webhook's secret.
func Sign(secret string, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write(body)
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

func record(ctx context.Context, dl delivery, out outcome) (models.WebhookDelivery, error) {
	row := models.WebhookDelivery{
		WebhookID:  dl.webhook.ID,
		ProjectID:  dl.webhook.ProjectID,
		Event:      dl.event,
		Payload:    string(dl.body),
		Attempt:    int64(dl.attempt),
		DurationMS: float64(out.duration.Microseconds()) / 1000,
	}
	if out.status != 0 {
		status := int64(out.status)
		row.StatusCode = &status
		row.Response = &out.response
	}
	if out.err != nil {
		msg := out.err.Error()
		row.Error = &msg
	}
	if err := model.Create(ctx, &row); err != nil {
		return row, fmt.Errorf("recording a webhook delivery: %w", err)
	}
	if rand.IntN(20) == 0 {
		trim(ctx, dl.webhook.ID)
	}
	return row, nil
}

func trim(ctx context.Context, webhookID int64) {
	ids, err := model.Query[models.WebhookDelivery]().WhereEq("webhook_id", webhookID).OrderByDesc("id").Offset(keep).Limit(1).Pluck[int64](ctx, "id")
	if err != nil || len(ids) == 0 {
		return
	}
	model.Query[models.WebhookDelivery]().WhereEq("webhook_id", webhookID).WhereLe("id", ids[0]).Delete(ctx)
}

func enabled(ctx context.Context, ref string) ([]models.Webhook, error) {
	project, err := model.Query[models.Project]().WhereEq("ref", ref).First(ctx)
	if errors.As(err, new(*db.NotFoundError)) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return model.Query[models.Webhook]().WhereEq("project_id", project.ID).WhereEq("enabled", true).Get(ctx)
}

func matches(wh models.Webhook, table, event string) bool {
	return (wh.Table == "*" || wh.Table == table) && slices.Contains(wh.Events.V, event)
}

func drain(ch <-chan tursodb.Change) []tursodb.Change {
	var out []tursodb.Change
	for {
		select {
		case c, ok := <-ch:
			if !ok {
				return out
			}
			out = append(out, c)
		default:
			return out
		}
	}
}

func newID() string {
	return cryptorand.Text()
}
