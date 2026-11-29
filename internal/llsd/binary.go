package llsd

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"time"
)

// MarshalBinary encodes v as binary LLSD with the "<? LLSD/Binary ?>\n"
// header, byte-for-byte the way the viewer writes events to LEAP plugins.
// The bridge never needs this (plugins must send notation); it exists so
// tests can play the viewer's side of the protocol.
func MarshalBinary(v any) ([]byte, error) {
	out := []byte(binaryHeader + "\n")
	return appendBinary(out, v, 0)
}

func appendBinary(b []byte, v any, depth int) ([]byte, error) {
	if depth > maxDepth {
		return nil, fmt.Errorf("llsd: nesting too deep")
	}
	sized := func(b []byte, marker byte, s []byte) []byte {
		b = append(b, marker)
		b = binary.BigEndian.AppendUint32(b, uint32(len(s)))
		return append(b, s...)
	}
	switch v := v.(type) {
	case nil:
		return append(b, '!'), nil
	case bool:
		if v {
			return append(b, '1'), nil
		}
		return append(b, '0'), nil
	case int:
		if v < math.MinInt32 || v > math.MaxInt32 {
			return nil, fmt.Errorf("llsd: integer %d out of 32-bit range", v)
		}
		return binary.BigEndian.AppendUint32(append(b, 'i'), uint32(int32(v))), nil
	case float64:
		return binary.BigEndian.AppendUint64(append(b, 'r'), math.Float64bits(v)), nil
	case string:
		return sized(b, 's', []byte(v)), nil
	case URI:
		return sized(b, 'l', []byte(v)), nil
	case []byte:
		return sized(b, 'b', v), nil
	case UUID:
		return append(append(b, 'u'), v[:]...), nil
	case time.Time:
		secs := float64(v.Unix()) + float64(v.Nanosecond())/1e9
		return binary.LittleEndian.AppendUint64(append(b, 'd'), math.Float64bits(secs)), nil
	case []any:
		b = binary.BigEndian.AppendUint32(append(b, '['), uint32(len(v)))
		for _, e := range v {
			var err error
			if b, err = appendBinary(b, e, depth+1); err != nil {
				return nil, err
			}
		}
		return append(b, ']'), nil
	case map[string]any:
		b = binary.BigEndian.AppendUint32(append(b, '{'), uint32(len(v)))
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			b = sized(b, 'k', []byte(k))
			var err error
			if b, err = appendBinary(b, v[k], depth+1); err != nil {
				return nil, err
			}
		}
		return append(b, '}'), nil
	}
	return nil, fmt.Errorf("llsd: cannot encode %T", v)
}
