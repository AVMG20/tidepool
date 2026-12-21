package tursodb

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Kind is Tidepool's column type. Each maps to a declared SQLite/Turso type.
type Kind string

const (
	KindText     Kind = "text"
	KindInteger  Kind = "integer"
	KindReal     Kind = "real"
	KindNumeric  Kind = "numeric"
	KindBoolean  Kind = "boolean"
	KindJSON     Kind = "json"
	KindDatetime Kind = "datetime"
	KindDate     Kind = "date"
	KindUUID     Kind = "uuid"
	KindBlob     Kind = "blob"
	KindVector   Kind = "vector"
)

var Kinds = []Kind{KindText, KindInteger, KindReal, KindNumeric, KindBoolean, KindJSON, KindDatetime, KindDate, KindUUID, KindBlob, KindVector}

var (
	identPattern  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,62}$`)
	vectorPattern = regexp.MustCompile(`(?i)^F32_BLOB\s*\(\s*(\d+)\s*\)$`)
)

// KindOf maps a declared column type to a Kind and, for vectors, its dimensions.
func KindOf(declared string) (Kind, int) {
	t := strings.ToUpper(strings.TrimSpace(declared))
	if m := vectorPattern.FindStringSubmatch(t); m != nil {
		n, _ := strconv.Atoi(m[1])
		return KindVector, n
	}

	switch {
	case t == "BOOLEAN" || t == "BOOL":
		return KindBoolean, 0
	case t == "JSON" || t == "JSONB":
		return KindJSON, 0
	case t == "UUID":
		return KindUUID, 0
	case t == "DATE":
		return KindDate, 0
	case strings.Contains(t, "DATETIME") || strings.Contains(t, "TIMESTAMP"):
		return KindDatetime, 0
	case strings.Contains(t, "INT"):
		return KindInteger, 0
	case strings.Contains(t, "CHAR") || strings.Contains(t, "CLOB") || strings.Contains(t, "TEXT"):
		return KindText, 0
	case strings.Contains(t, "BLOB"):
		return KindBlob, 0
	case strings.Contains(t, "REAL") || strings.Contains(t, "FLOA") || strings.Contains(t, "DOUB"):
		return KindReal, 0
	case t == "":
		return KindBlob, 0
	}
	return KindNumeric, 0
}

// DeclaredType is the SQL type written to the schema for a Kind.
func DeclaredType(kind Kind, dims int) (string, error) {
	switch kind {
	case KindVector:
		if dims < 1 || dims > 65536 {
			return "", fmt.Errorf("%w: vector columns need 1-65536 dimensions", ErrInvalid)
		}
		return fmt.Sprintf("F32_BLOB(%d)", dims), nil
	case KindText, KindInteger, KindReal, KindNumeric, KindBoolean, KindJSON, KindDatetime, KindDate, KindUUID, KindBlob:
		return strings.ToUpper(string(kind)), nil
	}
	return "", fmt.Errorf("%w: unknown column type %q (use one of %v)", ErrInvalid, kind, Kinds)
}

// ValidIdent reports whether name may be used as a table or column name.
func ValidIdent(name string) bool {
	return identPattern.MatchString(name) && !IsInternal(name)
}

// IsInternal reports whether a table belongs to Turso or Tidepool itself.
func IsInternal(name string) bool {
	l := strings.ToLower(name)
	return strings.HasPrefix(l, "sqlite_") || strings.HasPrefix(l, "__turso") || strings.HasPrefix(l, "turso_") || strings.HasPrefix(l, "_tp_")
}

func quote(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func checkIdent(kind, name string) error {
	if !ValidIdent(name) {
		return fmt.Errorf("%w: %s name %q must start with a letter or underscore, contain only letters, digits and underscores, and not use a reserved prefix", ErrInvalid, kind, name)
	}
	return nil
}

// encode turns a JSON-ish API value into a SQL placeholder and argument for a column.
func encode(col Column, v any) (string, any, error) {
	if v == nil {
		return "?", nil, nil
	}

	switch col.Kind {
	case KindVector:
		vec, err := toVector(v)
		if err != nil {
			return "", nil, fmt.Errorf("%w: column %s: %v", ErrInvalid, col.Name, err)
		}
		if col.Dimensions > 0 && len(vec) != col.Dimensions {
			return "", nil, fmt.Errorf("%w: column %s expects %d dimensions, got %d", ErrInvalid, col.Name, col.Dimensions, len(vec))
		}
		b, _ := json.Marshal(vec)
		return "vector32(?)", string(b), nil
	case KindJSON:
		if s, ok := v.(string); ok && json.Valid([]byte(s)) {
			return "?", s, nil
		}
		b, err := json.Marshal(v)
		if err != nil {
			return "", nil, err
		}
		return "?", string(b), nil
	case KindBoolean:
		switch b := v.(type) {
		case bool:
			if b {
				return "?", int64(1), nil
			}
			return "?", int64(0), nil
		case string:
			switch strings.ToLower(b) {
			case "true", "t", "1", "yes":
				return "?", int64(1), nil
			case "false", "f", "0", "no":
				return "?", int64(0), nil
			}
		case float64:
			if b == 0 || b == 1 {
				return "?", int64(b), nil
			}
		case int64:
			if b == 0 || b == 1 {
				return "?", b, nil
			}
		case int:
			if b == 0 || b == 1 {
				return "?", int64(b), nil
			}
		}
		return "", nil, fmt.Errorf("%w: column %s is a boolean: send true or false", ErrInvalid, col.Name)
	case KindInteger:
		if f, ok := v.(float64); ok && f == math.Trunc(f) {
			return "?", int64(f), nil
		}
	}

	switch x := v.(type) {
	case map[string]any, []any:
		b, err := json.Marshal(x)
		if err != nil {
			return "", nil, err
		}
		return "?", string(b), nil
	case time.Time:
		return "?", formatTime(x), nil
	}

	return "?", v, nil
}

// decode turns a scanned SQL value into its API representation for a column.
func decode(col *Column, v any) any {
	if v == nil {
		return nil
	}
	if col == nil {
		return plain(v)
	}

	switch col.Kind {
	case KindVector:
		if b, ok := v.([]byte); ok {
			return BlobToVector(b)
		}
	case KindBoolean:
		switch x := v.(type) {
		case int64:
			return x != 0
		case float64:
			return x != 0
		}
	case KindJSON:
		if s, ok := v.(string); ok && json.Valid([]byte(s)) {
			return json.RawMessage(s)
		}
	case KindDatetime, KindDate:
		if t, ok := v.(time.Time); ok {
			if col.Kind == KindDate {
				return t.Format("2006-01-02")
			}
			return formatTime(t)
		}
	}

	return plain(v)
}

func plain(v any) any {
	switch x := v.(type) {
	case time.Time:
		return formatTime(x)
	case []byte:
		return append([]byte(nil), x...)
	}
	return v
}

// BlobToVector decodes a Turso vector32 blob (little-endian float32s).
func BlobToVector(b []byte) []float32 {
	out := make([]float32, len(b)/4)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return out
}

func toVector(v any) ([]float32, error) {
	switch x := v.(type) {
	case []float32:
		return x, nil
	case []float64:
		out := make([]float32, len(x))
		for i, f := range x {
			out[i] = float32(f)
		}
		return out, nil
	case string:
		var fs []float32
		if err := json.Unmarshal([]byte(x), &fs); err != nil {
			return nil, fmt.Errorf("vector must be a JSON array of numbers")
		}
		return fs, nil
	case []any:
		out := make([]float32, len(x))
		for i, e := range x {
			f, ok := e.(float64)
			if !ok {
				return nil, fmt.Errorf("vector must be an array of numbers")
			}
			out[i] = float32(f)
		}
		return out, nil
	}
	return nil, fmt.Errorf("vector must be an array of numbers")
}

// formatTime writes a datetime the way Tidepool stores them: UTC with
// milliseconds (2026-01-02T15:04:05.870Z), keeping finer precision when the
// value has it. RFC3339Nano alone would drop trailing zeros (".87Z"), and
// such values no longer compare correctly as text.
func formatTime(t time.Time) string {
	t = t.UTC()
	if t.Nanosecond()%int(time.Millisecond) == 0 {
		return t.Format("2006-01-02T15:04:05.000Z07:00")
	}
	return t.Format(time.RFC3339Nano)
}
