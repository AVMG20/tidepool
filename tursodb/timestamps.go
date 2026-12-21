package tursodb

import (
	"encoding/json"
	"strings"
	"time"
)

// Auto is a datetime column that Tidepool sets by itself: AutoCreated when
// a row is inserted, AutoUpdated when it is inserted and on every data-plane
// update. Columns get it from the defaults created() and updated(); raw SQL
// updates don't refresh it.
type Auto string

const (
	AutoCreated Auto = "created"
	AutoUpdated Auto = "updated"
)

func (a Auto) MarshalJSON() ([]byte, error) {
	if a == "" {
		return []byte("null"), nil
	}
	return json.Marshal(string(a))
}

// auto is the automatic timestamp a definition's default asks for.
func (def ColumnDef) auto() Auto {
	if def.Default == nil {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(*def.Default)) {
	case "created()":
		return AutoCreated
	case "updated()":
		return AutoUpdated
	}
	return ""
}

// automatic makes a new automatic timestamp read-only for clients, so only
// Tidepool (and hooks or the service role) set it. was is the column's
// automatic timestamp before the change, so a column whose read_only was
// turned off keeps it off.
func automatic(def ColumnDef, was Auto) ColumnDef {
	if def.auto() != "" && was == "" {
		def.ReadOnly = true
	}
	return def
}

// stamp is one shared "now" for every automatic column of a new row, so
// created_at and updated_at start out equal...
func stamp(kind Kind, now time.Time) string {
	if kind == KindDate {
		return now.Format("2006-01-02")
	}
	return now.Format("2006-01-02T15:04:05.000Z")
}

// nowSQL is the SQL for the current time in a datetime or date column.
func nowSQL(kind Kind) string {
	if kind == KindDate {
		return "date('now')"
	}
	return "strftime('%Y-%m-%dT%H:%M:%fZ', 'now')"
}

// touched lists the SET clauses that refresh a row's updated() columns,
// unless the update sets them itself: values a client sent don't count.
func touched(t *Table, newValues, sent map[string]any, actor Actor) []string {
	var sets []string
	for _, c := range t.Columns {
		if c.Auto != AutoUpdated {
			continue
		}
		_, set := newValues[c.Name]
		_, fromClient := sent[c.Name]
		if set && !(fromClient && actor.IsClient()) {
			continue
		}
		delete(newValues, c.Name)
		sets = append(sets, quote(c.Name)+" = "+nowSQL(c.Kind))
	}
	return sets
}
