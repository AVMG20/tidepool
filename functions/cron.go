package functions

import (
	"fmt"
	"math/bits"
	"strconv"
	"strings"
	"time"
)

// Schedule is a parsed 5-field cron expression (minute, hour, day of month,
// month, day of week), evaluated in UTC.
type Schedule struct {
	Expr string

	minute, hour, dom, month, dow uint64
	// When both day fields are restricted (don't start with "*"), a day
	// matches if either does, as in standard cron.
	domAny, dowAny bool
}

var cronMacros = map[string]string{
	"@yearly":   "0 0 1 1 *",
	"@annually": "0 0 1 1 *",
	"@monthly":  "0 0 1 * *",
	"@weekly":   "0 0 * * 0",
	"@daily":    "0 0 * * *",
	"@midnight": "0 0 * * *",
	"@hourly":   "0 * * * *",
}

type cronField struct {
	name     string
	min, max int
	names    []string
}

var cronFields = [5]cronField{
	{name: "minute", min: 0, max: 59},
	{name: "hour", min: 0, max: 23},
	{name: "day of month", min: 1, max: 31},
	{name: "month", min: 1, max: 12, names: []string{"jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"}},
	{name: "day of week", min: 0, max: 7, names: []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}},
}

// ParseSchedule parses a cron expression such as "*/5 * * * *",
// "0 9 * * mon-fri" or "@daily". Fields accept *, numbers, names (months
// and weekdays), ranges a-b, lists a,b and steps */n or a-b/n; day of week
// 7 is Sunday too.
func ParseSchedule(expr string) (Schedule, error) {
	expr = strings.Join(strings.Fields(expr), " ")
	s := Schedule{Expr: expr}
	spec := expr
	if strings.HasPrefix(spec, "@") {
		m, ok := cronMacros[strings.ToLower(spec)]
		if !ok {
			return s, fmt.Errorf("unknown schedule %q (macros are @hourly, @daily, @weekly, @monthly, @yearly)", expr)
		}
		spec = m
	}
	parts := strings.Fields(spec)
	if len(parts) != 5 {
		return s, fmt.Errorf("schedule %q must have 5 fields (minute hour day-of-month month day-of-week), not %d", expr, len(parts))
	}
	sets := [5]*uint64{&s.minute, &s.hour, &s.dom, &s.month, &s.dow}
	for i, part := range parts {
		set, err := parseCronField(part, cronFields[i])
		if err != nil {
			return s, fmt.Errorf("schedule %q: %w", expr, err)
		}
		*sets[i] = set
	}
	if s.dow&(1<<7) != 0 {
		s.dow = s.dow&^(1<<7) | 1
	}
	s.domAny = strings.HasPrefix(parts[2], "*")
	s.dowAny = strings.HasPrefix(parts[4], "*")
	return s, nil
}

func parseCronField(field string, f cronField) (uint64, error) {
	var set uint64
	for item := range strings.SplitSeq(field, ",") {
		rng, stepText, hasStep := strings.Cut(item, "/")
		step := 1
		if hasStep {
			n, err := strconv.Atoi(stepText)
			if err != nil || n < 1 || n > f.max {
				return 0, fmt.Errorf("invalid step %q in the %s field (1-%d)", stepText, f.name, f.max)
			}
			step = n
		}

		lo, hi := f.min, f.max
		if rng != "*" {
			a, b, isRange := strings.Cut(rng, "-")
			var err error
			if lo, err = cronValue(a, f); err != nil {
				return 0, err
			}
			hi = lo
			if isRange {
				if hi, err = cronValue(b, f); err != nil {
					return 0, err
				}
				if hi < lo {
					return 0, fmt.Errorf("range %q in the %s field runs backwards", rng, f.name)
				}
			} else if hasStep {
				hi = f.max
			}
		}
		for v := lo; v <= hi; v += step {
			set |= 1 << v
		}
	}
	return set, nil
}

func cronValue(text string, f cronField) (int, error) {
	for i, name := range f.names {
		if strings.EqualFold(text, name) {
			return i + f.min, nil
		}
	}
	n, err := strconv.Atoi(text)
	if err != nil || n < f.min || n > f.max {
		return 0, fmt.Errorf("%q is not a valid %s (%d-%d)", text, f.name, f.min, f.max)
	}
	return n, nil
}

// Matches reports whether the schedule fires in t's minute (in UTC).
func (s Schedule) Matches(t time.Time) bool {
	t = t.UTC()
	return s.minute&(1<<t.Minute()) != 0 && s.hour&(1<<t.Hour()) != 0 && s.matchesDay(t)
}

func (s Schedule) matchesDay(t time.Time) bool {
	if s.month&(1<<int(t.Month())) == 0 {
		return false
	}
	dom := s.dom&(1<<t.Day()) != 0
	dow := s.dow&(1<<int(t.Weekday())) != 0
	if !s.domAny && !s.dowAny {
		return dom || dow
	}
	return dom && dow
}

// Next returns the first minute after after in which the schedule fires,
// and false when it never fires within five years (such as "0 0 30 2 *").
func (s Schedule) Next(after time.Time) (time.Time, bool) {
	t := after.UTC().Truncate(time.Minute).Add(time.Minute)
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	for range 5 * 366 {
		if s.matchesDay(day) {
			from := 0
			if day.Equal(time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)) {
				from = t.Hour()*60 + t.Minute()
			}
			for h := from / 60; h < 24; h++ {
				if s.hour&(1<<h) == 0 {
					continue
				}
				m := 0
				if h == from/60 {
					m = from % 60
				}
				if mins := s.minute >> m << m; mins != 0 {
					return day.Add(time.Duration(h)*time.Hour + time.Duration(bits.TrailingZeros64(mins))*time.Minute), true
				}
			}
		}
		day = day.AddDate(0, 0, 1)
	}
	return time.Time{}, false
}

func (s Schedule) String() string { return s.Expr }
