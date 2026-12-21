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
	"maps"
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

	// perWebhook is how many deliveries a webhook makes at once, and
	// maxPending how many may wait for their turn.
	perWebhook = 8
	maxPending = 10_000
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
// run starts delivering what was committed since the last one and the
// retries that are due, in the background, so an endpoint that is slow only
// holds up its own deliveries.
type Dispatcher struct {
	changes *tursodb.Queue
	client  *http.Client
	// Backoff is the wait before the second and third attempts.
	Backoff []time.Duration

	mu      sync.Mutex
	pending map[int64][]delivery // by webhook
	running map[int64]int
}

type delivery struct {
	webhookID int64
	id        string
	event     string
	body      []byte
	attempt   int
	due       time.Time
}

type outcome struct {
	status   int
	response string
	err      error
	duration time.Duration
}

// NewDispatcher delivers the bus's changes with client.
func NewDispatcher(bus *tursodb.Bus, client *http.Client) *Dispatcher {
	return &Dispatcher{
		changes: bus.Queue(),
		client:  client,
		Backoff: []time.Duration{5 * time.Second, 30 * time.Second},
		pending: map[int64][]delivery{},
		running: map[int64]int{},
	}
}

// Run starts the deliveries of new changes and the retries that are due.
func (d *Dispatcher) Run(ctx context.Context) error {
	fresh, err := d.fresh(ctx)

	d.mu.Lock()
	dropped := 0
	for _, dl := range fresh {
		if len(d.pending[dl.webhookID]) >= maxPending {
			dropped++
			continue
		}
		d.pending[dl.webhookID] = append(d.pending[dl.webhookID], dl)
	}
	ids := slices.Collect(maps.Keys(d.pending))
	d.mu.Unlock()

	for _, id := range ids {
		d.start(context.WithoutCancel(ctx), id)
	}
	if dropped > 0 {
		err = errors.Join(err, fmt.Errorf("dropped %d webhook deliveries: their endpoints can't keep up", dropped))
	}
	return err
}

// Wait waits until no delivery is under way, or ctx ends. Retries that
// aren't due yet don't count.
func (d *Dispatcher) Wait(ctx context.Context) error {
	for {
		d.mu.Lock()
		running := len(d.running)
		d.mu.Unlock()
		if running == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// start begins the webhook's due deliveries, up to its free workers.
func (d *Dispatcher) start(ctx context.Context, webhookID int64) {
	d.mu.Lock()
	defer d.mu.Unlock()

	now := time.Now()
	var later []delivery
	for i, dl := range d.pending[webhookID] {
		if d.running[webhookID] >= perWebhook {
			later = append(later, d.pending[webhookID][i:]...)
			break
		}
		if dl.due.After(now) {
			later = append(later, dl)
			continue
		}
		d.running[webhookID]++
		go d.deliver(db.Concurrent(ctx), dl)
	}
	if d.pending[webhookID] = later; len(later) == 0 {
		delete(d.pending, webhookID)
	}
}

// deliver makes one attempt, with the webhook as it is now: one that was
// changed, disabled or deleted since the change must not get it the old way.
func (d *Dispatcher) deliver(ctx context.Context, dl delivery) {
	retry := false
	wh, err := model.Query[models.Webhook]().WhereEq("id", dl.webhookID).WhereEq("enabled", true).First(ctx)
	if err == nil {
		out := d.send(ctx, wh, dl)
		retry = out.err != nil && dl.attempt < Attempts
		_, err = record(ctx, wh, dl, out)
	}
	if err != nil && !db.IsNotFound(err) {
		laravel.Report(ctx, err)
	}

	d.mu.Lock()
	if retry {
		dl.attempt++
		dl.due = time.Now().Add(d.Backoff[min(dl.attempt-2, len(d.Backoff)-1)])
		d.pending[dl.webhookID] = append(d.pending[dl.webhookID], dl)
	}
	if d.running[dl.webhookID]--; d.running[dl.webhookID] == 0 {
		delete(d.running, dl.webhookID)
	}
	d.mu.Unlock()
	d.start(ctx, dl.webhookID)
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
	dl := delivery{webhookID: wh.ID, id: newID(), event: "TEST", body: body, attempt: 1}
	return record(ctx, wh, dl, d.send(ctx, wh, dl))
}

// fresh returns the deliveries of the changes since the last call. An error
// leaves out one project's changes, not the others'.
func (d *Dispatcher) fresh(ctx context.Context) ([]delivery, error) {
	var out []delivery
	var errs error
	hooks := map[string][]models.Webhook{}
	for _, c := range d.changes.Drain() {
		if !slices.Contains(Events, c.Type) {
			continue
		}
		whs, ok := hooks[c.Project]
		if !ok {
			var err error
			whs, err = enabled(ctx, c.Project)
			errs = errors.Join(errs, err)
			hooks[c.Project] = whs
		}
		for _, wh := range whs {
			if !matches(wh, c.Table, c.Type) {
				continue
			}
			body, err := json.Marshal(Payload{Type: c.Type, Table: c.Table, Record: c.Record, OldRecord: c.OldRecord, Project: c.Project, CommitTimestamp: c.CommitTimestamp})
			if err != nil {
				errs = errors.Join(errs, err)
				continue
			}
			out = append(out, delivery{webhookID: wh.ID, id: newID(), event: c.Type, body: body, attempt: 1})
		}
	}
	return out, errs
}

func (d *Dispatcher) send(ctx context.Context, wh models.Webhook, dl delivery) outcome {
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, wh.URL, bytes.NewReader(dl.body))
	if err != nil {
		return outcome{err: err}
	}
	for k, v := range wh.Headers.V {
		req.Header.Set(k, v)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Tidepool-Webhooks/1")
	req.Header.Set("X-Tidepool-Signature", Sign(wh.Secret, dl.body))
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

func record(ctx context.Context, wh models.Webhook, dl delivery, out outcome) (models.WebhookDelivery, error) {
	row := models.WebhookDelivery{
		WebhookID:  wh.ID,
		ProjectID:  wh.ProjectID,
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
		trim(ctx, wh.ID)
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

func newID() string {
	return cryptorand.Text()
}
