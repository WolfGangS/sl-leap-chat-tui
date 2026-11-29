package llsd

import (
	"encoding/base64"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// MarshalNotation encodes v as notation LLSD, without a header. This is the
// format the viewer requires for everything a LEAP plugin writes to stdout.
// Map keys are written in sorted order so output is deterministic.
func MarshalNotation(v any) ([]byte, error) {
	var b strings.Builder
	if err := writeNotation(&b, v, 0); err != nil {
		return nil, err
	}
	return []byte(b.String()), nil
}

func writeNotation(b *strings.Builder, v any, depth int) error {
	if depth > maxDepth {
		return fmt.Errorf("llsd: nesting too deep")
	}
	switch v := v.(type) {
	case nil:
		b.WriteByte('!')
	case bool:
		if v {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case int:
		return writeInt(b, int64(v))
	case int32:
		return writeInt(b, int64(v))
	case int64:
		return writeInt(b, v)
	case float64:
		b.WriteByte('r')
		switch {
		case math.IsNaN(v):
			b.WriteString("nan")
		default:
			b.WriteString(strconv.FormatFloat(v, 'g', -1, 64))
		}
	case string:
		writeQuoted(b, v)
	case UUID:
		b.WriteByte('u')
		b.WriteString(v.String())
	case URI:
		b.WriteByte('l')
		writeQuoted(b, string(v))
	case time.Time:
		b.WriteByte('d')
		writeQuoted(b, v.UTC().Format("2006-01-02T15:04:05.000Z"))
	case []byte:
		b.WriteString(`b64"`)
		b.WriteString(base64.StdEncoding.EncodeToString(v))
		b.WriteByte('"')
	case []any:
		b.WriteByte('[')
		for i, e := range v {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := writeNotation(b, e, depth+1); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	case []string:
		b.WriteByte('[')
		for i, e := range v {
			if i > 0 {
				b.WriteByte(',')
			}
			writeQuoted(b, e)
		}
		b.WriteByte(']')
	case map[string]any:
		b.WriteByte('{')
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			writeQuoted(b, k)
			b.WriteByte(':')
			if err := writeNotation(b, v[k], depth+1); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	default:
		return fmt.Errorf("llsd: cannot encode %T", v)
	}
	return nil
}

func writeInt(b *strings.Builder, n int64) error {
	if n < math.MinInt32 || n > math.MaxInt32 {
		return fmt.Errorf("llsd: integer %d out of 32-bit range", n)
	}
	b.WriteByte('i')
	b.WriteString(strconv.FormatInt(n, 10))
	return nil
}

// writeQuoted writes s as a single-quoted notation string. Quotes and
// backslashes are escaped, as are control characters; other bytes (including
// UTF-8) are written as-is, which the viewer's parser accepts.
func writeQuoted(b *strings.Builder, s string) {
	b.WriteByte('\'')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\'' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c < 0x20 || c == 0x7f:
			fmt.Fprintf(b, `\x%02x`, c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('\'')
}
