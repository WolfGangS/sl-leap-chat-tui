package llsd

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"
)

const (
	binaryHeader   = "<? LLSD/Binary ?>"
	notationHeader = "<? llsd/notation ?>"
)

// Unmarshal decodes one serialized LLSD value. Binary LLSD must carry the
// "<? LLSD/Binary ?>" header (as the viewer always writes it); anything else
// is parsed as notation, with or without a notation header.
func Unmarshal(data []byte) (any, error) {
	switch {
	case bytes.HasPrefix(data, []byte(binaryHeader)):
		data = bytes.TrimPrefix(data[len(binaryHeader):], []byte("\n"))
		d := binDecoder{buf: data}
		v, err := d.value(0)
		if err != nil {
			return nil, fmt.Errorf("llsd: binary at byte %d: %w", d.pos, err)
		}
		return v, nil

	case bytes.HasPrefix(bytes.ToLower(data), []byte(notationHeader)):
		data = data[len(notationHeader):]

	case bytes.HasPrefix(data, []byte("<?")) || bytes.HasPrefix(data, []byte("<llsd")):
		return nil, errors.New("llsd: unsupported serialization (only binary and notation are supported)")
	}

	d := notDecoder{buf: data}
	v, err := d.value(0)
	if err != nil {
		return nil, fmt.Errorf("llsd: notation at byte %d: %w", d.pos, err)
	}
	return v, nil
}

const maxDepth = 256

var errShort = errors.New("unexpected end of data")

// ---- binary ----

type binDecoder struct {
	buf []byte
	pos int
}

func (d *binDecoder) take(n int) ([]byte, error) {
	if n < 0 || d.pos+n > len(d.buf) {
		return nil, errShort
	}
	b := d.buf[d.pos : d.pos+n]
	d.pos += n
	return b, nil
}

func (d *binDecoder) u32() (uint32, error) {
	b, err := d.take(4)
	if err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint32(b), nil
}

func (d *binDecoder) sized() ([]byte, error) {
	n, err := d.u32()
	if err != nil {
		return nil, err
	}
	return d.take(int(n))
}

func (d *binDecoder) value(depth int) (any, error) {
	if depth > maxDepth {
		return nil, errors.New("nesting too deep")
	}
	t, err := d.take(1)
	if err != nil {
		return nil, err
	}
	switch t[0] {
	case '!':
		return nil, nil
	case '1':
		return true, nil
	case '0':
		return false, nil
	case 'i':
		v, err := d.u32()
		return int(int32(v)), err
	case 'r':
		b, err := d.take(8)
		if err != nil {
			return nil, err
		}
		return math.Float64frombits(binary.BigEndian.Uint64(b)), nil
	case 'd':
		// The viewer writes dates in host byte order (little-endian in
		// practice), unlike reals.
		b, err := d.take(8)
		if err != nil {
			return nil, err
		}
		return secondsToTime(math.Float64frombits(binary.LittleEndian.Uint64(b))), nil
	case 'u':
		b, err := d.take(16)
		if err != nil {
			return nil, err
		}
		var u UUID
		copy(u[:], b)
		return u, nil
	case 's':
		b, err := d.sized()
		return string(b), err
	case 'l':
		b, err := d.sized()
		return URI(b), err
	case 'b':
		b, err := d.sized()
		if err != nil {
			return nil, err
		}
		return bytes.Clone(b), nil
	case '[':
		n, err := d.u32()
		if err != nil {
			return nil, err
		}
		arr := make([]any, 0, min(int(n), 1024))
		for range n {
			v, err := d.value(depth + 1)
			if err != nil {
				return nil, err
			}
			arr = append(arr, v)
		}
		if b, err := d.take(1); err != nil || b[0] != ']' {
			return nil, errors.New("array not terminated by ']'")
		}
		return arr, nil
	case '{':
		n, err := d.u32()
		if err != nil {
			return nil, err
		}
		m := make(map[string]any, min(int(n), 1024))
		for range n {
			if b, err := d.take(1); err != nil || b[0] != 'k' {
				return nil, errors.New("expected map key 'k'")
			}
			k, err := d.sized()
			if err != nil {
				return nil, err
			}
			v, err := d.value(depth + 1)
			if err != nil {
				return nil, err
			}
			m[string(k)] = v
		}
		if b, err := d.take(1); err != nil || b[0] != '}' {
			return nil, errors.New("map not terminated by '}'")
		}
		return m, nil
	}
	return nil, fmt.Errorf("unknown type marker %q", t[0])
}

func secondsToTime(s float64) time.Time {
	sec, frac := math.Modf(s)
	return time.Unix(int64(sec), int64(math.Round(frac*1e9))).UTC()
}

// ---- notation ----

type notDecoder struct {
	buf []byte
	pos int
}

func (d *notDecoder) skipSpace() {
	for d.pos < len(d.buf) {
		switch d.buf[d.pos] {
		case ' ', '\t', '\r', '\n':
			d.pos++
		default:
			return
		}
	}
}

func (d *notDecoder) peek() (byte, error) {
	d.skipSpace()
	if d.pos >= len(d.buf) {
		return 0, errShort
	}
	return d.buf[d.pos], nil
}

func (d *notDecoder) expect(c byte) error {
	got, err := d.peek()
	if err != nil {
		return err
	}
	if got != c {
		return fmt.Errorf("expected %q, got %q", c, got)
	}
	d.pos++
	return nil
}

// word consumes a run of bytes accepted by ok.
func (d *notDecoder) word(ok func(byte) bool) string {
	start := d.pos
	for d.pos < len(d.buf) && ok(d.buf[d.pos]) {
		d.pos++
	}
	return string(d.buf[start:d.pos])
}

func isAlpha(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
func isNum(c byte) bool   { return c >= '0' && c <= '9' }

func (d *notDecoder) value(depth int) (any, error) {
	if depth > maxDepth {
		return nil, errors.New("nesting too deep")
	}
	c, err := d.peek()
	if err != nil {
		return nil, err
	}
	switch c {
	case '!':
		d.pos++
		return nil, nil
	case '1':
		d.pos++
		return true, nil
	case '0':
		d.pos++
		return false, nil
	case 't', 'T', 'f', 'F':
		w := d.word(isAlpha)
		switch w {
		case "t", "T", "true", "TRUE":
			return true, nil
		case "f", "F", "false", "FALSE":
			return false, nil
		}
		return nil, fmt.Errorf("bad boolean %q", w)
	case 'i':
		d.pos++
		w := d.word(func(c byte) bool { return isNum(c) || c == '-' || c == '+' })
		n, err := strconv.ParseInt(w, 10, 32)
		return int(n), err
	case 'r':
		d.pos++
		w := d.word(func(c byte) bool { return isNum(c) || isAlpha(c) || c == '-' || c == '+' || c == '.' })
		return strconv.ParseFloat(w, 64)
	case 'u':
		d.pos++
		if d.pos+36 > len(d.buf) {
			return nil, errShort
		}
		u, err := ParseUUID(string(d.buf[d.pos : d.pos+36]))
		d.pos += 36
		return u, err
	case '"', '\'':
		return d.quoted()
	case 's':
		d.pos++
		b, err := d.lengthPrefixed()
		return string(b), err
	case 'l':
		d.pos++
		s, err := d.quoted()
		return URI(s), err
	case 'd':
		d.pos++
		s, err := d.quoted()
		if err != nil {
			return nil, err
		}
		return time.Parse(time.RFC3339Nano, s)
	case 'b':
		d.pos++
		return d.binary()
	case '[':
		d.pos++
		arr := []any{}
		for {
			c, err := d.peek()
			if err != nil {
				return nil, err
			}
			if c == ']' {
				d.pos++
				return arr, nil
			}
			if len(arr) > 0 {
				if err := d.expect(','); err != nil {
					return nil, err
				}
			}
			v, err := d.value(depth + 1)
			if err != nil {
				return nil, err
			}
			arr = append(arr, v)
		}
	case '{':
		d.pos++
		m := map[string]any{}
		for {
			c, err := d.peek()
			if err != nil {
				return nil, err
			}
			if c == '}' {
				d.pos++
				return m, nil
			}
			if len(m) > 0 {
				if err := d.expect(','); err != nil {
					return nil, err
				}
				if c, err = d.peek(); err != nil {
					return nil, err
				}
			}
			var key string
			switch c {
			case '"', '\'':
				key, err = d.quoted()
			case 's':
				d.pos++
				var b []byte
				b, err = d.lengthPrefixed()
				key = string(b)
			default:
				err = fmt.Errorf("expected map key, got %q", c)
			}
			if err != nil {
				return nil, err
			}
			if err := d.expect(':'); err != nil {
				return nil, err
			}
			v, err := d.value(depth + 1)
			if err != nil {
				return nil, err
			}
			m[key] = v
		}
	}
	return nil, fmt.Errorf("unexpected %q", c)
}

// quoted parses a '...' or "..." string with backslash escapes.
func (d *notDecoder) quoted() (string, error) {
	q, err := d.peek()
	if err != nil {
		return "", err
	}
	if q != '"' && q != '\'' {
		return "", fmt.Errorf("expected quote, got %q", q)
	}
	d.pos++
	var out []byte
	for d.pos < len(d.buf) {
		c := d.buf[d.pos]
		d.pos++
		switch {
		case c == q:
			return string(out), nil
		case c != '\\':
			out = append(out, c)
		default:
			if d.pos >= len(d.buf) {
				return "", errShort
			}
			e := d.buf[d.pos]
			d.pos++
			switch e {
			case 'a':
				out = append(out, '\a')
			case 'b':
				out = append(out, '\b')
			case 'f':
				out = append(out, '\f')
			case 'n':
				out = append(out, '\n')
			case 'r':
				out = append(out, '\r')
			case 't':
				out = append(out, '\t')
			case 'v':
				out = append(out, '\v')
			case 'x':
				if d.pos+2 > len(d.buf) {
					return "", errShort
				}
				var b [1]byte
				if _, err := hex.Decode(b[:], d.buf[d.pos:d.pos+2]); err != nil {
					return "", err
				}
				d.pos += 2
				out = append(out, b[0])
			default:
				out = append(out, e)
			}
		}
	}
	return "", errShort
}

// lengthPrefixed parses (N)"raw bytes" after a type marker.
func (d *notDecoder) lengthPrefixed() ([]byte, error) {
	if err := d.expect('('); err != nil {
		return nil, err
	}
	n, err := strconv.Atoi(d.word(isNum))
	if err != nil {
		return nil, err
	}
	if err := d.expect(')'); err != nil {
		return nil, err
	}
	if d.pos >= len(d.buf) {
		return nil, errShort
	}
	q := d.buf[d.pos]
	d.pos++
	if n < 0 || d.pos+n+1 > len(d.buf) {
		return nil, errShort
	}
	b := d.buf[d.pos : d.pos+n]
	d.pos += n
	if d.buf[d.pos] != q {
		return nil, errors.New("raw string not terminated")
	}
	d.pos++
	return bytes.Clone(b), nil
}

// binary parses b(N)"raw", b64"...", or b16"..." after the 'b' marker.
func (d *notDecoder) binary() ([]byte, error) {
	if d.pos < len(d.buf) && d.buf[d.pos] == '(' {
		return d.lengthPrefixed()
	}
	enc := d.word(isNum)
	s, err := d.quoted()
	if err != nil {
		return nil, err
	}
	switch enc {
	case "64":
		return base64.StdEncoding.DecodeString(s)
	case "16":
		return hex.DecodeString(s)
	}
	return nil, fmt.Errorf("unsupported binary encoding b%s", enc)
}
