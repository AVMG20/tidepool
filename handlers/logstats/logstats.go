// Package logstats is a histogram of a project's activity log: how much ran
// and failed per span of time, by source.
package logstats

import (
	"net/http"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/web"

	"app/access"
	"app/activity"
	"app/apierr"
)

// ranges are the spans a histogram covers, each with a bucket size that
// gives it a few dozen bars.
var ranges = map[string]struct{ span, bucket time.Duration }{
	"1h":  {time.Hour, time.Minute},
	"24h": {24 * time.Hour, 30 * time.Minute},
	"7d":  {7 * 24 * time.Hour, 3 * time.Hour},
}

func Index(r *web.Request) *web.Response {
	q := r.URL.Query()
	name := q.Get("range")
	if name == "" {
		name = "24h"
	}
	rng, ok := ranges[name]
	if !ok {
		return access.Deny(http.StatusBadRequest, "range must be 1h, 24h or 7d")
	}

	until := date.Now(r).UTC()
	buckets, err := activity.Histogram(r, access.From(r).Project, activity.HistogramFilter{
		Source: q.Get("source"),
		Level:  q.Get("level"),
		Since:  until.Add(-rng.span),
		Until:  until,
		Bucket: rng.bucket,
	})
	if err != nil {
		return apierr.Response(err)
	}

	return web.JSON(map[string]any{
		"range":          name,
		"bucket_seconds": int(rng.bucket / time.Second),
		"buckets":        buckets,
	})
}
