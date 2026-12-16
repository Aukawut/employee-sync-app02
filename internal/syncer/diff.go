package syncer

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// keyOf normalizes a key value for matching (SQL Server collations are
// usually case-insensitive and CHAR columns are space padded).
func keyOf(v any) string {
	if v == nil {
		return ""
	}
	return strings.ToUpper(strings.TrimSpace(toString(v)))
}

// diffRow returns the names of columns whose values differ.
// Index 0 (the key) is skipped.
func diffRow(cols []string, src, dst []any) []string {
	var changed []string
	for i := 1; i < len(cols); i++ {
		if !equalValues(src[i], dst[i]) {
			changed = append(changed, cols[i])
		}
	}
	return changed
}

// equalValues compares a source value with a target value across SQL
// Server versions: datetime2 vs datetime precision, CHAR padding,
// decimal scale and integer widths are not treated as differences.
// NULL only equals NULL.
func equalValues(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if ta, ok := a.(time.Time); ok {
		tb, ok := b.(time.Time)
		if !ok {
			return false
		}
		d := ta.Sub(tb)
		return d > -time.Second && d < time.Second
	}
	if fa, okA := toFloat(a); okA {
		if fb, okB := toFloat(b); okB {
			return math.Abs(fa-fb) <= 1e-9*math.Max(1, math.Abs(fa))
		}
	}
	return strings.TrimRight(toString(a), " ") == strings.TrimRight(toString(b), " ")
}

func toString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return fmt.Sprintf("%X", x)
	case time.Time:
		return x.Format("2006-01-02 15:04:05")
	default:
		return fmt.Sprint(x)
	}
}

// toFloat converts numeric values. Strings are numeric only when they
// parse cleanly (decimal/money columns arrive as strings).
func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case int64:
		return float64(x), true
	case int32:
		return float64(x), true
	case int16:
		return float64(x), true
	case int8:
		return float64(x), true
	case int:
		return float64(x), true
	case uint8:
		return float64(x), true
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	case string:
		s := strings.TrimSpace(x)
		if s == "" || strings.HasPrefix(s, "0") && len(s) > 1 && !strings.HasPrefix(s, "0.") {
			// keep codes like "0012" as text
			return 0, false
		}
		f, err := strconv.ParseFloat(s, 64)
		return f, err == nil
	}
	return 0, false
}
