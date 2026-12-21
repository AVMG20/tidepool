package activity

import (
	"context"
	"fmt"
	"time"

	"go.laravel.com/db"

	"app/models"
	"app/tursodb"
)

// MaxBuckets caps the length of a histogram.
const MaxBuckets = 200

// HistogramFilter narrows Histogram like Filter narrows List, to the
// activity from Since (rounded down to a whole bucket) until Until.
type HistogramFilter struct {
	Source string
	Level  string
	Since  time.Time
	Until  time.Time
	Bucket time.Duration
}

// Bucket counts the activity of each source that happened in the Bucket
// long span starting at At.
type Bucket struct {
	At       time.Time `json:"at"`
	API      Counts    `json:"api"`
	Function Counts    `json:"function"`
	Job      Counts    `json:"job"`
	Webhook  Counts    `json:"webhook"`
}

// Histogram counts a project's activity per bucket, oldest first, with a
// bucket for every span between Since and Until, empty or not.
func Histogram(ctx context.Context, project *models.Project, f HistogramFilter) ([]Bucket, error) {
	if err := validate(f.Source, f.Level); err != nil {
		return nil, err
	}
	if f.Bucket < time.Minute || f.Bucket%time.Second != 0 {
		return nil, fmt.Errorf("%w: bucket must be a whole number of seconds, at least a minute", tursodb.ErrInvalid)
	}
	if !f.Until.After(f.Since) {
		return nil, fmt.Errorf("%w: until must be after since", tursodb.ErrInvalid)
	}
	secs := int64(f.Bucket / time.Second)
	first := f.Since.Unix() / secs
	n := (f.Until.Add(-time.Nanosecond).Unix())/secs - first + 1
	if n > MaxBuckets {
		return nil, fmt.Errorf("%w: at most %d buckets; pick a larger bucket or a shorter range", tursodb.ErrInvalid, MaxBuckets)
	}

	out := make([]Bucket, n)
	for i := range out {
		out[i].At = time.Unix((first+int64(i))*secs, 0).UTC()
	}
	since := out[0].At
	wants := func(source string) bool { return f.Source == "" || f.Source == source }

	var queries []*db.Query
	scoped := func(table string) *db.Query {
		return db.Table(table).
			SelectRaw("cast(strftime('%s', created_at) as integer) / ? as slot", secs).
			WhereEq("project_id", project.ID).
			WhereGe("created_at", since).
			WhereLt("created_at", f.Until)
	}
	if wants(SourceAPI) && f.Level != LevelOK {
		queries = append(queries, scoped("request_logs").SelectRaw("'api' as src, 'error' as lvl"))
	}
	if wants(SourceFunction) || wants(SourceJob) {
		q := scoped("function_logs").
			SelectRaw(`case when "trigger" in (?) then 'job' else 'function' end as src`, db.In(jobTriggers)).
			SelectRaw("case when level = 'error' then 'error' else 'ok' end as lvl")
		switch f.Level {
		case LevelOK:
			q = q.WhereEq("level", "info")
		case LevelError:
			q = q.WhereEq("level", "error")
		default:
			q = q.WhereIn("level", []string{"info", "error"})
		}
		switch f.Source {
		case SourceFunction:
			q = q.WhereNotIn("trigger", jobTriggers)
		case SourceJob:
			q = q.WhereIn("trigger", jobTriggers)
		}
		queries = append(queries, q)
	}
	if wants(SourceWebhook) {
		q := scoped("webhook_deliveries").SelectRaw("'webhook' as src, case when error is null then 'ok' else 'error' end as lvl")
		switch f.Level {
		case LevelOK:
			q = q.WhereNull("error")
		case LevelError:
			q = q.WhereNotNull("error")
		}
		queries = append(queries, q)
	}

	type group struct {
		Slot int64
		Src  string
		Lvl  string
		N    int
	}
	for _, q := range queries {
		groups, err := q.SelectRaw("count(*) as n").GroupBy("slot", "src", "lvl").Get[group](ctx)
		if err != nil {
			return nil, err
		}
		for _, g := range groups {
			i := g.Slot - first
			if i < 0 || i >= n {
				continue
			}
			b := &out[i]
			c := map[string]*Counts{SourceAPI: &b.API, SourceFunction: &b.Function, SourceJob: &b.Job, SourceWebhook: &b.Webhook}[g.Src]
			if g.Lvl == LevelError {
				c.Error += g.N
			} else {
				c.OK += g.N
			}
		}
	}
	return out, nil
}
