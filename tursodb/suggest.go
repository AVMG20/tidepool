package tursodb

import (
	"fmt"
	"strings"
)

// suggest is a hint for a name that doesn't exist: the closest of names
// ("did you mean"), or the names themselves when there are few.
func suggest(name string, names []string, what string) string {
	if len(names) == 0 {
		return fmt.Sprintf(" (there are no %s yet)", what)
	}
	best, bestDist := "", 3
	for _, n := range names {
		if d := distance(strings.ToLower(name), strings.ToLower(n)); d < bestDist {
			best, bestDist = n, d
		}
	}
	if best != "" {
		return fmt.Sprintf(" (did you mean %q?)", best)
	}
	if len(names) > 30 {
		return ""
	}
	return fmt.Sprintf(" (%s: %s)", what, strings.Join(names, ", "))
}

// distance is the Levenshtein distance between a and b.
func distance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}

// columnNames lists the columns an actor may see.
func (t *Table) columnNames(actor Actor) []string {
	names := make([]string, 0, len(t.Columns))
	for _, c := range t.Columns {
		if !c.Hidden || !actor.IsClient() {
			names = append(names, c.Name)
		}
	}
	return names
}
