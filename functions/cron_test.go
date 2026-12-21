package functions

import (
	"strings"
	"testing"
	"time"
)

func at(s string) time.Time {
	t, err := time.Parse("2006-01-02 15:04", s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestSchedulesMatchTheirMinutes(t *testing.T) {
	cases := []struct {
		expr  string
		match []string
		miss  []string
	}{
		{"*/5 * * * *", []string{"2026-12-21 10:00", "2026-12-21 10:55"}, []string{"2026-12-21 10:01"}},
		{"0 9 * * mon-fri", []string{"2026-12-21 09:00", "2026-12-25 09:00"}, []string{"2026-12-26 09:00", "2026-12-21 09:01"}},
		{"15,45 8-10/2 * * *", []string{"2026-12-21 08:15", "2026-12-21 10:45"}, []string{"2026-12-21 09:15", "2026-12-21 11:15"}},
		{"0 0 1 jan,JUL *", []string{"2027-01-01 00:00", "2027-07-01 00:00"}, []string{"2027-02-01 00:00"}},
		{"30 12 * * 7", []string{"2026-12-27 12:30"}, []string{"2026-12-28 12:30"}},
		{"5/20 * * * *", []string{"2026-12-21 10:05", "2026-12-21 10:25", "2026-12-21 10:45"}, []string{"2026-12-21 10:00"}},
		// Both day fields restricted: either matches (the 13th, or any Friday).
		{"0 0 13 * fri", []string{"2026-12-13 00:00", "2026-12-18 00:00"}, []string{"2026-12-14 00:00"}},
		// One day field restricted: both must match.
		{"0 0 */2 * fri", []string{"2026-12-25 00:00"}, []string{"2026-12-18 00:00", "2026-12-13 00:00"}},
		{"@hourly", []string{"2026-12-21 10:00"}, []string{"2026-12-21 10:30"}},
		{"@daily", []string{"2026-12-21 00:00"}, []string{"2026-12-21 01:00"}},
		{"@weekly", []string{"2026-12-20 00:00"}, []string{"2026-12-21 00:00"}},
		{"@monthly", []string{"2027-01-01 00:00", "2026-12-01 00:00"}, []string{"2026-12-02 00:00"}},
		{"@yearly", []string{"2027-01-01 00:00"}, []string{"2026-12-01 00:00"}},
		{"@annually", []string{"2027-01-01 00:00"}, []string{"2027-01-02 00:00"}},
	}
	for _, tc := range cases {
		s, err := ParseSchedule(tc.expr)
		if err != nil {
			t.Fatalf("%s: %v", tc.expr, err)
		}
		for _, m := range tc.match {
			if !s.Matches(at(m)) {
				t.Errorf("%s should fire at %s", tc.expr, m)
			}
		}
		for _, m := range tc.miss {
			if s.Matches(at(m)) {
				t.Errorf("%s should not fire at %s", tc.expr, m)
			}
		}
	}
}

func TestSchedulesRejectInvalidExpressions(t *testing.T) {
	cases := map[string]string{
		"":                               "5 fields",
		"* * * *":                        "5 fields",
		"* * * * * *":                    "5 fields",
		"60 * * * *":                     "not a valid minute",
		"* 24 * * *":                     "not a valid hour",
		"* * 0 * *":                      "not a valid day of month",
		"* * * 13 *":                     "not a valid month",
		"* * * * 8":                      "not a valid day of week",
		"* * * foo *":                    "not a valid month",
		"*/0 * * * *":                    "invalid step",
		"*/x * * * *":                    "invalid step",
		"59/9223372036854775807 * * * *": "invalid step",
		"10-5 * * * *":                   "runs backwards",
		"1,,2 * * * *":                   "not a valid minute",
		"@fortnightly":                   "unknown schedule",
		"-1 * * * *":                     "not a valid minute",
	}
	for expr, want := range cases {
		_, err := ParseSchedule(expr)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: want an error containing %q, got %v", expr, want, err)
		}
	}
}

func TestSchedulesFindTheirNextRun(t *testing.T) {
	cases := []struct{ expr, after, want string }{
		{"*/5 * * * *", "2026-12-21 10:02", "2026-12-21 10:05"},
		{"*/5 * * * *", "2026-12-21 10:05", "2026-12-21 10:10"},
		{"0 9 * * mon-fri", "2026-12-25 09:00", "2026-12-28 09:00"},
		{"30 23 31 12 *", "2026-12-21 10:00", "2026-12-31 23:30"},
		{"0 0 29 2 *", "2026-12-21 10:00", "2028-02-29 00:00"},
		{"@hourly", "2026-12-31 23:59", "2027-01-01 00:00"},
	}
	for _, tc := range cases {
		s, err := ParseSchedule(tc.expr)
		if err != nil {
			t.Fatal(err)
		}
		next, ok := s.Next(at(tc.after).Add(30 * time.Second))
		if !ok || !next.Equal(at(tc.want)) {
			t.Errorf("%s after %s: want %s, got %v (%v)", tc.expr, tc.after, tc.want, next, ok)
		}
	}

	never, _ := ParseSchedule("0 0 30 2 *")
	if _, ok := never.Next(at("2026-12-21 10:00")); ok {
		t.Error("February 30th never comes")
	}
}

func TestSchedulesAreNormalized(t *testing.T) {
	s, err := ParseSchedule("  */5   *  * * * ")
	if err != nil || s.Expr != "*/5 * * * *" {
		t.Fatalf("got %q, %v", s.Expr, err)
	}
}
