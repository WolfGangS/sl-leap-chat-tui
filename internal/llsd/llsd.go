// Package llsd implements the subset of LLSD (Linden Lab Structured Data)
// serialization needed to speak LEAP with the Second Life viewer:
//
//   - decoding binary LLSD (what current viewers send to plugins) and
//     notation LLSD (what older viewers send), and
//   - encoding notation LLSD (the only format the viewer accepts from plugins).
//
// LLSD values map to Go values as follows:
//
//	undef   nil
//	boolean bool
//	integer int (32-bit range)
//	real    float64
//	string  string
//	uuid    UUID
//	date    time.Time
//	uri     URI
//	binary  []byte
//	array   []any
//	map     map[string]any
package llsd

import (
	"encoding/hex"
	"fmt"
	"strings"
)

// UUID is an LLSD uuid, stored in the same byte order as the viewer's LLUUID.
type UUID [16]byte

// String formats the UUID in the canonical 8-4-4-4-12 hex form.
func (u UUID) String() string {
	var b [36]byte
	hex.Encode(b[0:8], u[0:4])
	b[8] = '-'
	hex.Encode(b[9:13], u[4:6])
	b[13] = '-'
	hex.Encode(b[14:18], u[6:8])
	b[18] = '-'
	hex.Encode(b[19:23], u[8:10])
	b[23] = '-'
	hex.Encode(b[24:], u[10:])
	return string(b[:])
}

// IsZero reports whether u is the null UUID.
func (u UUID) IsZero() bool { return u == UUID{} }

// ParseUUID parses the canonical 8-4-4-4-12 hex form.
func ParseUUID(s string) (UUID, error) {
	var u UUID
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return u, fmt.Errorf("llsd: invalid uuid %q", s)
	}
	h := strings.ReplaceAll(s, "-", "")
	if _, err := hex.Decode(u[:], []byte(h)); err != nil {
		return u, fmt.Errorf("llsd: invalid uuid %q: %w", s, err)
	}
	return u, nil
}

// URI is an LLSD uri. It is a distinct type so that it round-trips as a uri
// rather than a string.
type URI string

// Map is a convenience alias for an LLSD map.
type Map = map[string]any

// String returns m[key] as a string, or "" if absent or not a string.
// UUIDs and URIs are converted with their string form.
func String(m Map, key string) string {
	switch v := m[key].(type) {
	case string:
		return v
	case UUID:
		return v.String()
	case URI:
		return string(v)
	}
	return ""
}

// Int returns m[key] as an int, or 0 if absent or not numeric.
func Int(m Map, key string) int {
	switch v := m[key].(type) {
	case int:
		return v
	case float64:
		return int(v)
	case bool:
		if v {
			return 1
		}
	}
	return 0
}
