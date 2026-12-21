package tursodb

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Rules are the validation rules a column may carry, written like Laravel's:
// "required", "max:255", "in:draft,published", "regex:/^[a-z]+$/i". Every
// data-plane write (Insert and Update, whoever makes it) checks them after
// the before hooks, so hooks can fill in values first. Raw SQL skips them.
var Rules = []string{
	"required", "nullable", "string", "integer", "numeric", "boolean", "array", "json", "date",
	"email", "url", "uuid", "alpha", "alpha_num", "alpha_dash", "lowercase", "uppercase",
	"min:N", "max:N", "between:A,B", "size:N", "gt:N", "gte:N", "lt:N", "lte:N",
	"regex:/pattern/flags", "in:a,b", "not_in:a,b", "starts_with:a,b", "ends_with:a,b",
	"exists:table,column", "unique",
}

// ValidationError lists the failed rules of a write, field by field. Row is
// the index of the failing record in a bulk insert, or -1.
type ValidationError struct {
	Row    int
	Fields map[string][]string

	order []string // the failed columns in table order
}

func (e *ValidationError) Error() string {
	var first string
	n := 0
	for _, name := range e.order {
		for _, msg := range e.Fields[name] {
			if first == "" {
				first = msg
			}
			n++
		}
	}
	switch n {
	case 1:
		return first
	case 2:
		return first + " (and 1 more error)"
	}
	return fmt.Sprintf("%s (and %d more errors)", first, n-1)
}

type rule struct {
	name string
	args []string
	re   *regexp.Regexp
}

var (
	uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	ruleArgs    = map[string]int{"min": 1, "max": 1, "size": 1, "gt": 1, "gte": 1, "lt": 1, "lte": 1, "between": 2}
	bareRules   = []string{"required", "nullable", "string", "integer", "numeric", "boolean", "array", "json", "date", "email", "url", "uuid", "alpha", "alpha_num", "alpha_dash", "lowercase", "uppercase", "unique"}
	listRules   = []string{"in", "not_in", "starts_with", "ends_with"}
	typeRules   = []string{"string", "integer", "numeric", "boolean", "array", "json", "date", "email", "url", "uuid", "alpha", "alpha_num", "alpha_dash"}
	dateLayouts = []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02"}
)

// CheckRules reports the first rule that is unknown or malformed.
func CheckRules(rules []string) error {
	_, err := parseRules(rules)
	return err
}

func parseRules(rules []string) ([]rule, error) {
	out := make([]rule, 0, len(rules))
	for _, raw := range rules {
		r, err := parseRule(strings.TrimSpace(raw))
		if err != nil {
			return nil, fmt.Errorf("%w: rule %q: %v (valid rules: %s)", ErrInvalid, raw, err, strings.Join(Rules, ", "))
		}
		out = append(out, r)
	}
	return out, nil
}

func parseRule(raw string) (rule, error) {
	name, arg, hasArg := strings.Cut(raw, ":")
	r := rule{name: name}
	switch {
	case slices.Contains(bareRules, name):
		if hasArg {
			return r, fmt.Errorf("%s takes no argument", name)
		}
	case ruleArgs[name] > 0:
		r.args = strings.Split(arg, ",")
		if !hasArg || len(r.args) != ruleArgs[name] {
			return r, fmt.Errorf("%s needs %d number(s)", name, ruleArgs[name])
		}
		for _, a := range r.args {
			if _, err := strconv.ParseFloat(strings.TrimSpace(a), 64); err != nil {
				return r, fmt.Errorf("%s needs numbers", name)
			}
		}
	case slices.Contains(listRules, name):
		if !hasArg || arg == "" {
			return r, fmt.Errorf("%s needs a comma-separated list", name)
		}
		r.args = strings.Split(arg, ",")
	case name == "regex":
		re, err := compileRegex(arg)
		if err != nil {
			return r, err
		}
		r.re = re
	case name == "exists":
		r.args = strings.Split(arg, ",")
		if !hasArg || len(r.args) > 2 || !ValidIdent(r.args[0]) || (len(r.args) == 2 && !ValidIdent(r.args[1])) {
			return r, fmt.Errorf("exists needs a table and optionally a column, e.g. exists:users,id")
		}
	default:
		return r, fmt.Errorf("unknown rule %q", name)
	}
	return r, nil
}

// compileRegex reads a Laravel-style /pattern/flags.
func compileRegex(s string) (*regexp.Regexp, error) {
	end := strings.LastIndex(s, "/")
	if len(s) < 2 || s[0] != '/' || end < 1 {
		return nil, fmt.Errorf("regex looks like regex:/pattern/ with optional flags i, m, s")
	}
	pattern, flags := s[1:end], strings.ReplaceAll(s[end+1:], "u", "")
	if strings.Trim(flags, "ims") != "" {
		return nil, fmt.Errorf("regex flags may be i, m and s")
	}
	if flags != "" {
		pattern = "(?" + flags + ")" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, fmt.Errorf("bad regex: %v", err)
	}
	return re, nil
}

// validate checks a record about to be written against the table's rules.
// For updates, old is the current row and only the columns in rec are
// checked, except required, which applies to the row as it will be.
func validate(ctx context.Context, tx *sql.Tx, t *Table, rec, old map[string]any, rowid int64) (*ValidationError, error) {
	invalid := &ValidationError{Row: -1, Fields: map[string][]string{}}
	for _, c := range t.Columns {
		if len(c.Rules) == 0 {
			continue
		}
		rules, err := parseRules(c.Rules)
		if err != nil {
			return nil, err
		}
		v, present := rec[c.Name]
		if old != nil && !present {
			if hasRule(rules, "required") && empty(old[c.Name]) {
				invalid.add(c.Name, message(c.Name, rule{name: "required"}, nil, false))
			}
			continue
		}
		msgs, err := check(ctx, tx, t, c, rules, v, present, rowid)
		if err != nil {
			return nil, err
		}
		invalid.add(c.Name, msgs...)
	}
	if len(invalid.order) == 0 {
		return nil, nil
	}
	return invalid, nil
}

func (e *ValidationError) add(column string, msgs ...string) {
	if len(msgs) == 0 {
		return
	}
	e.Fields[column] = append(e.Fields[column], msgs...)
	e.order = append(e.order, column)
}

func check(ctx context.Context, tx *sql.Tx, t *Table, c Column, rules []rule, v any, present bool, rowid int64) ([]string, error) {
	var msgs []string
	if hasRule(rules, "required") && (!present || empty(v)) {
		return []string{message(c.Name, rule{name: "required"}, nil, false)}, nil
	}
	if !present || (v == nil && hasRule(rules, "nullable")) {
		return nil, nil
	}
	numeric := hasRule(rules, "numeric") || hasRule(rules, "integer") || c.Kind == KindInteger || c.Kind == KindReal || c.Kind == KindNumeric
	for _, r := range rules {
		if v == nil && !slices.Contains(typeRules, r.name) {
			continue
		}
		ok, err := passes(ctx, tx, t, c, r, v, numeric, rowid)
		if err != nil {
			return nil, err
		}
		if !ok {
			msgs = append(msgs, message(c.Name, r, v, numeric))
		}
	}
	return msgs, nil
}

func passes(ctx context.Context, tx *sql.Tx, t *Table, c Column, r rule, v any, numeric bool, rowid int64) (bool, error) {
	s, isString := v.(string)
	switch r.name {
	case "required", "nullable":
		return true, nil
	case "string":
		return isString, nil
	case "integer":
		f, ok := number(v)
		return ok && f == math.Trunc(f), nil
	case "numeric":
		_, ok := number(v)
		return ok, nil
	case "boolean":
		switch x := v.(type) {
		case bool:
			return true, nil
		case string:
			return slices.Contains([]string{"0", "1", "true", "false"}, x), nil
		}
		f, ok := number(v)
		return ok && (f == 0 || f == 1), nil
	case "array":
		switch v.(type) {
		case []any, map[string]any:
			return true, nil
		}
		return isString && jsonOf(s, '[', '{'), nil
	case "json":
		if isString {
			return json.Valid([]byte(s)), nil
		}
		_, err := json.Marshal(v)
		return err == nil, nil
	case "date":
		if _, ok := v.(time.Time); ok {
			return true, nil
		}
		return isString && parsesAsDate(s), nil
	case "email":
		addr, err := mail.ParseAddress(s)
		return isString && err == nil && addr.Address == s, nil
	case "url":
		u, err := url.Parse(s)
		return isString && err == nil && u.Scheme != "" && u.Host != "", nil
	case "uuid":
		return isString && uuidPattern.MatchString(s), nil
	case "alpha", "alpha_num", "alpha_dash":
		return isString && s != "" && strings.IndexFunc(s, func(ch rune) bool {
			return !(unicode.IsLetter(ch) || (r.name != "alpha" && unicode.IsDigit(ch)) || (r.name == "alpha_dash" && (ch == '-' || ch == '_')))
		}) < 0, nil
	case "lowercase":
		return isString && s == strings.ToLower(s), nil
	case "uppercase":
		return isString && s == strings.ToUpper(s), nil
	case "regex":
		return isString && r.re.MatchString(s), nil
	case "in", "not_in":
		found := slices.Contains(r.args, text(v))
		return found == (r.name == "in"), nil
	case "starts_with", "ends_with":
		return isString && slices.ContainsFunc(r.args, func(a string) bool {
			if r.name == "starts_with" {
				return strings.HasPrefix(s, a)
			}
			return strings.HasSuffix(s, a)
		}), nil
	case "min", "max", "size", "between", "gt", "gte", "lt", "lte":
		n, ok := size(v, numeric)
		if !ok {
			return false, nil
		}
		a, _ := strconv.ParseFloat(strings.TrimSpace(r.args[0]), 64)
		switch r.name {
		case "min", "gte":
			return n >= a, nil
		case "max", "lte":
			return n <= a, nil
		case "size":
			return n == a, nil
		case "gt":
			return n > a, nil
		case "lt":
			return n < a, nil
		}
		b, _ := strconv.ParseFloat(strings.TrimSpace(r.args[1]), 64)
		return n >= a && n <= b, nil
	case "exists":
		table, column := r.args[0], c.Name
		if len(r.args) == 2 {
			column = r.args[1]
		}
		var one int
		err := tx.QueryRowContext(ctx, "SELECT 1 FROM "+quote(table)+" WHERE "+quote(column)+" = ? LIMIT 1", v).Scan(&one)
		if err == sql.ErrNoRows {
			return false, nil
		}
		return err == nil, err
	case "unique":
		var one int
		err := tx.QueryRowContext(ctx, "SELECT 1 FROM "+quote(t.Name)+" WHERE "+quote(c.Name)+" = ? AND rowid != ? LIMIT 1", v, rowid).Scan(&one)
		if err == sql.ErrNoRows {
			return true, nil
		}
		return false, err
	}
	return false, fmt.Errorf("%w: unknown rule %q", ErrInvalid, r.name)
}

// message is the Laravel wording of a failed rule.
func message(column string, r rule, v any, numeric bool) string {
	field := "The " + strings.ReplaceAll(column, "_", " ") + " field"
	arg := func(i int) string { return strings.TrimSpace(r.args[i]) }
	unit := ""
	switch v.(type) {
	case string:
		if _, isNumber := number(v); !numeric || !isNumber {
			unit = " characters"
		}
	case []any, map[string]any:
		unit = " items"
	}
	switch r.name {
	case "required":
		return field + " is required."
	case "string":
		return field + " must be a string."
	case "array":
		return field + " must be an array."
	case "integer":
		return field + " must be an integer."
	case "numeric":
		return field + " must be a number."
	case "boolean":
		return field + " must be true or false."
	case "json":
		return field + " must be a valid JSON string."
	case "date":
		return field + " must be a valid date."
	case "email":
		return field + " must be a valid email address."
	case "url":
		return field + " must be a valid URL."
	case "uuid":
		return field + " must be a valid UUID."
	case "alpha":
		return field + " must only contain letters."
	case "alpha_num":
		return field + " must only contain letters and numbers."
	case "alpha_dash":
		return field + " must only contain letters, numbers, dashes, and underscores."
	case "lowercase":
		return field + " must be lowercase."
	case "uppercase":
		return field + " must be uppercase."
	case "regex":
		return field + " format is invalid."
	case "in", "not_in", "exists":
		return "The selected " + strings.ReplaceAll(column, "_", " ") + " is invalid."
	case "starts_with":
		return field + " must start with one of the following: " + strings.Join(r.args, ", ") + "."
	case "ends_with":
		return field + " must end with one of the following: " + strings.Join(r.args, ", ") + "."
	case "unique":
		return "The " + strings.ReplaceAll(column, "_", " ") + " has already been taken."
	case "min", "gte":
		if unit == "" && r.name == "gte" {
			return field + " must be greater than or equal to " + arg(0) + "."
		}
		return field + " must be at least " + arg(0) + unit + "."
	case "max", "lte":
		if unit == "" && r.name == "lte" {
			return field + " must be less than or equal to " + arg(0) + "."
		}
		return field + " must not be greater than " + arg(0) + unit + "."
	case "size":
		return field + " must be " + arg(0) + unit + "."
	case "between":
		return field + " must be between " + arg(0) + " and " + arg(1) + unit + "."
	case "gt":
		return field + " must be greater than " + arg(0) + unit + "."
	case "lt":
		return field + " must be less than " + arg(0) + unit + "."
	}
	return field + " is invalid."
}

func hasRule(rules []rule, name string) bool {
	return slices.ContainsFunc(rules, func(r rule) bool { return r.name == name })
}

func empty(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(x) == ""
	case []any:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	}
	return false
}

func number(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int64:
		return float64(x), true
	case int:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	}
	return 0, false
}

// size is what min, max, size and between compare: a number's value (for
// numeric columns and rules), a string's length, or a list's item count.
func size(v any, numeric bool) (float64, bool) {
	switch x := v.(type) {
	case string:
		if numeric {
			return number(x)
		}
		return float64(utf8.RuneCountInString(x)), true
	case []any:
		return float64(len(x)), true
	case map[string]any:
		return float64(len(x)), true
	}
	return number(v)
}

func text(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

func jsonOf(s string, open ...byte) bool {
	s = strings.TrimSpace(s)
	return s != "" && slices.Contains(open, s[0]) && json.Valid([]byte(s))
}

func parsesAsDate(s string) bool {
	for _, layout := range dateLayouts {
		if _, err := time.Parse(layout, s); err == nil {
			return true
		}
	}
	return false
}
