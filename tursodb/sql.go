package tursodb

import (
	"context"
	"database/sql"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Result is the outcome of one SQL statement.
type Result struct {
	Statement    string   `json:"statement"`
	Columns      []string `json:"columns"`
	Rows         [][]any  `json:"rows"`
	RowsAffected int64    `json:"rows_affected"`
	LastInsertID int64    `json:"last_insert_id"`
	DurationMS   float64  `json:"duration_ms"`
}

// StatementError is the error of the statement at Index (0-based).
type StatementError struct {
	Index     int
	Statement string
	Err       error
}

func (e *StatementError) Error() string {
	return fmt.Sprintf("statement %d: %v", e.Index+1, e.Err)
}

func (e *StatementError) Unwrap() error { return e.Err }

var (
	writePattern  = regexp.MustCompile(`(?is)^\s*(?:WITH\b.*?\)\s*)?(INSERT|REPLACE|UPDATE|DELETE)\b(?:\s+OR\s+\w+)?\s+(?:INTO\s+|FROM\s+)?["'\x60\[]?([A-Za-z_][A-Za-z0-9_]*)`)
	ddlPattern    = regexp.MustCompile(`(?is)^\s*(CREATE|ALTER|DROP)\b`)
	rowsPattern   = regexp.MustCompile(`(?is)^\s*(SELECT|PRAGMA|WITH|EXPLAIN|VALUES)\b|\bRETURNING\b`)
	maxResultRows = 5000
)

// Run executes one or more SQL statements on a single connection, so
// BEGIN/COMMIT work across statements. It stops at the first failing
// statement and returns the results so far with a *StatementError.
func (d *DB) Run(ctx context.Context, text string, args []any, source string) ([]Result, error) {
	stmts := Split(text)
	if len(stmts) == 0 {
		return nil, fmt.Errorf("%w: no SQL to run", ErrInvalid)
	}
	if err := CheckSQL(text); err != nil {
		return nil, err
	}
	if len(args) > 0 && len(stmts) > 1 {
		return nil, fmt.Errorf("%w: parameters can only be used with a single statement", ErrInvalid)
	}

	conn, err := d.SQL.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	// The SQL may turn foreign keys off for its own statements; the pooled
	// connection goes back with them on.
	defer conn.ExecContext(context.WithoutCancel(ctx), "PRAGMA foreign_keys = ON")

	var ddl bool
	var renames []rename
	defer func() {
		if ddl {
			d.afterDDL(context.WithoutCancel(ctx), conn, renames)
		}
	}()

	// A BEGIN the SQL never ended must not follow the connection into the
	// pool. Without one this fails, harmlessly.
	defer conn.ExecContext(context.WithoutCancel(ctx), "ROLLBACK")

	var results []Result
	for i, stmt := range stmts {
		start := time.Now()
		res := Result{Statement: stmt, Columns: []string{}, Rows: [][]any{}}

		if rowsPattern.MatchString(stmt) {
			rows, err := conn.QueryContext(ctx, stmt, args...)
			if err != nil {
				return results, &StatementError{Index: i, Statement: stmt, Err: err}
			}
			res.Columns, _ = rows.Columns()
			for rows.Next() {
				vals := make([]any, len(res.Columns))
				ptrs := make([]any, len(vals))
				for j := range vals {
					ptrs[j] = &vals[j]
				}
				if err := rows.Scan(ptrs...); err != nil {
					rows.Close()
					return results, &StatementError{Index: i, Statement: stmt, Err: err}
				}
				if len(res.Rows) < maxResultRows {
					for j, v := range vals {
						vals[j] = display(v)
					}
					res.Rows = append(res.Rows, vals)
				}
				res.RowsAffected++
			}
			err = rows.Err()
			rows.Close()
			if err != nil {
				return results, &StatementError{Index: i, Statement: stmt, Err: err}
			}
		} else {
			r, err := conn.ExecContext(ctx, stmt, args...)
			if err != nil {
				return results, &StatementError{Index: i, Statement: stmt, Err: err}
			}
			res.RowsAffected, _ = r.RowsAffected()
			res.LastInsertID, _ = r.LastInsertId()
		}

		res.DurationMS = float64(time.Since(start).Microseconds()) / 1000
		if ddlPattern.MatchString(stmt) {
			ddl = true
			if r, ok := parseRename(stmt); ok {
				renames = append(renames, r)
				if err := syncRename(context.WithoutCancel(ctx), conn, r); err != nil {
					return results, &StatementError{Index: i, Statement: stmt, Err: fmt.Errorf("the statement ran, but its column settings could not follow the rename: %w", err)}
				}
			}
		}
		results = append(results, res)
		d.publishStatement(stmt, res.RowsAffected, source)
	}

	return results, nil
}

// afterDDL drops the column meta of tables and columns the SQL dropped and
// tells the rename hooks about renamed tables.
func (d *DB) afterDDL(ctx context.Context, conn *sql.Conn, renames []rename) {
	pruneMeta(ctx, conn)
	for _, r := range renames {
		if r.column == "" {
			d.manager.tableRenamed(ctx, d.Ref, r.table, r.to)
		}
	}
}

func (d *DB) publishStatement(stmt string, affected int64, source string) {
	if ddlPattern.MatchString(stmt) {
		d.manager.Bus.Publish(Change{Project: d.Ref, Type: "SCHEMA", Source: source})
		return
	}
	m := writePattern.FindStringSubmatch(stmt)
	if m == nil || IsInternal(m[2]) {
		return
	}
	typ := strings.ToUpper(m[1])
	if typ == "REPLACE" {
		typ = "INSERT"
	}
	d.manager.Bus.Publish(Change{Project: d.Ref, Table: m[2], Type: typ, Count: affected, Source: source})
}

// CheckSQL refuses statements that reach files outside the project's
// database: ATTACH, DETACH and VACUUM INTO.
func CheckSQL(text string) error {
	for _, stmt := range Split(text) {
		words := keywords(stmt)
		for len(words) > 0 && (words[0] == "EXPLAIN" || words[0] == "QUERY" || words[0] == "PLAN") {
			words = words[1:]
		}
		if len(words) == 0 {
			continue
		}
		switch {
		case words[0] == "ATTACH" || words[0] == "DETACH":
			return fmt.Errorf("%w: %s is not allowed: a project can only use its own database", ErrInvalid, words[0])
		case words[0] == "VACUUM" && slices.Contains(words, "INTO"):
			return fmt.Errorf("%w: VACUUM INTO is not allowed: it writes a file outside the project's database", ErrInvalid)
		}
	}
	return nil
}

// AddsData reports whether the SQL may store more data (INSERT, REPLACE,
// UPDATE, CREATE or ALTER), so a storage quota applies to it.
func AddsData(text string) bool {
	for _, stmt := range Split(text) {
		for _, w := range keywords(stmt) {
			switch w {
			case "INSERT", "REPLACE", "UPDATE", "CREATE", "ALTER":
				return true
			}
		}
	}
	return false
}

// keywords returns the bare words of a statement in upper case, skipping
// strings, quoted identifiers and comments.
func keywords(stmt string) []string {
	var words []string
	for i := 0; i < len(stmt); {
		c := stmt[i]
		switch {
		case c == '\'' || c == '"' || c == '`' || c == '[':
			end := c
			if c == '[' {
				end = ']'
			}
			j := strings.IndexByte(stmt[i+1:], end)
			if j < 0 {
				return words
			}
			i += j + 2
		case strings.HasPrefix(stmt[i:], "--"):
			j := strings.IndexByte(stmt[i:], '\n')
			if j < 0 {
				return words
			}
			i += j
		case strings.HasPrefix(stmt[i:], "/*"):
			j := strings.Index(stmt[i+2:], "*/")
			if j < 0 {
				return words
			}
			i += j + 4
		case isWordChar(c):
			j := i
			for j < len(stmt) && isWordChar(stmt[j]) {
				j++
			}
			words = append(words, strings.ToUpper(stmt[i:j]))
			i = j
		default:
			i++
		}
	}
	return words
}

func display(v any) any {
	switch x := v.(type) {
	case []byte:
		if len(x) > 512 {
			return fmt.Sprintf("x'%s…' (%d bytes)", strings.ToUpper(hex.EncodeToString(x[:512])), len(x))
		}
		return "x'" + strings.ToUpper(hex.EncodeToString(x)) + "'"
	case time.Time:
		return formatTime(x)
	}
	return v
}

// Split breaks SQL text into statements on semicolons outside of strings,
// identifiers, comments and trigger bodies.
func Split(text string) []string {
	var out []string
	var b strings.Builder
	depth := 0

	flush := func() {
		s := strings.TrimSpace(b.String())
		if s != "" && !onlyComments(s) {
			out = append(out, s)
		}
		b.Reset()
	}

	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case c == '\'' || c == '"' || c == '`':
			j := i + 1
			for j < len(text) {
				if text[j] == c {
					if j+1 < len(text) && text[j+1] == c {
						j += 2
						continue
					}
					break
				}
				j++
			}
			b.WriteString(text[i:min(j+1, len(text))])
			i = j
		case c == '-' && i+1 < len(text) && text[i+1] == '-':
			j := strings.IndexByte(text[i:], '\n')
			if j < 0 {
				j = len(text) - i
			}
			b.WriteString(text[i : i+j])
			i += j - 1
		case c == '/' && i+1 < len(text) && text[i+1] == '*':
			j := strings.Index(text[i+2:], "*/")
			end := len(text)
			if j >= 0 {
				end = i + 2 + j + 2
			}
			b.WriteString(text[i:end])
			i = end - 1
		case c == ';' && depth == 0:
			flush()
		default:
			if isWordStart(text, i) {
				switch {
				case hasWord(text, i, "BEGIN") && inTrigger(b.String()):
					depth++
				case hasWord(text, i, "CASE") && depth > 0:
					depth++
				case hasWord(text, i, "END") && depth > 0:
					depth--
				}
			}
			b.WriteByte(c)
		}
	}
	flush()
	return out
}

func inTrigger(s string) bool {
	return regexp.MustCompile(`(?is)^\s*CREATE\s+(TEMP\s+|TEMPORARY\s+)?TRIGGER\b`).MatchString(s)
}

func isWordStart(s string, i int) bool {
	return i == 0 || !isWordChar(s[i-1])
}

func hasWord(s string, i int, word string) bool {
	if len(s)-i < len(word) || !strings.EqualFold(s[i:i+len(word)], word) {
		return false
	}
	return i+len(word) == len(s) || !isWordChar(s[i+len(word)])
}

func isWordChar(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

func onlyComments(s string) bool {
	for _, line := range strings.Split(s, "\n") {
		l := strings.TrimSpace(line)
		if l != "" && !strings.HasPrefix(l, "--") {
			if strings.HasPrefix(l, "/*") && strings.HasSuffix(l, "*/") {
				continue
			}
			return false
		}
	}
	return true
}
