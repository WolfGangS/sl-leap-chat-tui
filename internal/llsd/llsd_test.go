package llsd

import (
	"bytes"
	"os"
	"os/exec"
	"reflect"
	"strconv"
	"testing"
	"time"
)

var testUUID = UUID{0x01, 0x23, 0x45, 0x67, 0x89, 0xab, 0xcd, 0xef, 0x01, 0x23, 0x45, 0x67, 0x89, 0xab, 0xcd, 0xef}

// sample covers every LLSD type, plus strings that need escaping.
func sample() Map {
	return Map{
		"message": "it's a \"test\" \\ with üñíçødé and a\nnewline",
		"from":    "Bob Linden",
		"from_id": testUUID,
		"time":    12345.5,
		"source":  1,
		"neg":     -7,
		"flag":    true,
		"off":     false,
		"nothing": nil,
		"when":    time.Unix(1700000000, 250_000_000).UTC(),
		"uri":     URI("secondlife:///app/agent/x/about"),
		"bin":     []byte{0, 1, 2, 255},
		"list":    []any{1, "two", Map{}},
		"empty":   []any{},
	}
}

func TestUUIDString(t *testing.T) {
	const s = "01234567-89ab-cdef-0123-456789abcdef"
	if testUUID.String() != s {
		t.Fatalf("got %s", testUUID.String())
	}
	u, err := ParseUUID(s)
	if err != nil || u != testUUID {
		t.Fatalf("ParseUUID = %v, %v", u, err)
	}
}

func TestBinaryRoundTrip(t *testing.T) {
	b, err := MarshalBinary(sample())
	if err != nil {
		t.Fatal(err)
	}
	got, err := Unmarshal(b)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, any(sample())) {
		t.Fatalf("round trip mismatch:\n got %#v\nwant %#v", got, sample())
	}
}

func TestNotationRoundTrip(t *testing.T) {
	b, err := MarshalNotation(sample())
	if err != nil {
		t.Fatal(err)
	}
	got, err := Unmarshal(b)
	if err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	if !reflect.DeepEqual(got, any(sample())) {
		t.Fatalf("round trip mismatch:\n got %#v\nwant %#v", got, sample())
	}
}

// The initial message older (notation-speaking) viewers send, from the LEAP
// README.
func TestDecodeLegacyInitialMessage(t *testing.T) {
	in := `{'data':{'command':'18ce5015-b651-1d2e-2470-0de841fd3635','features':{}},'pump':'54481a53-c41f-4fc2-606e-516daed03636'}`
	v, err := Unmarshal([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	m := v.(Map)
	if String(m, "pump") != "54481a53-c41f-4fc2-606e-516daed03636" ||
		String(m["data"].(Map), "command") != "18ce5015-b651-1d2e-2470-0de841fd3635" {
		t.Fatalf("got %#v", m)
	}
}

func TestDecodeNotationForms(t *testing.T) {
	cases := map[string]any{
		`i-42`:                    -42,
		`r1.5e3`:                  1500.0,
		`T`:                       true,
		`false`:                   false,
		`"dq \x41\t"`:             "dq A\t",
		`s(4)"a'"b"`:              `a'"b`,
		`b16"00ff"`:               []byte{0, 0xff},
		`b(2)"hi"`:                []byte("hi"),
		`[ i1 , i2 ]`:             []any{1, 2},
		`{ 'a' : !, "b": [ ] }`:   Map{"a": nil, "b": []any{}},
		"<? llsd/notation ?>\ni7": 7,
	}
	for in, want := range cases {
		got, err := Unmarshal([]byte(in))
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("Unmarshal(%q) = %#v, %v; want %#v", in, got, err, want)
		}
	}
}

func TestDecodeRejectsTruncated(t *testing.T) {
	b, _ := MarshalBinary(sample())
	for _, n := range []int{len(binaryHeader) + 1, len(b) / 2, len(b) - 1} {
		if _, err := Unmarshal(b[:n]); err == nil {
			t.Errorf("truncated to %d bytes: expected error", n)
		}
	}
}

// ---- cross-checks against the viewer's own LLSD implementation ----
//
// Build tools/llsdcheck (see tools/llsdcheck/build.sh) and set
// SL_LEAP_CHAT_TUI_LLSDCHECK to its path to run these.

func llsdcheck(t *testing.T) string {
	p := os.Getenv("SL_LEAP_CHAT_TUI_LLSDCHECK")
	if p == "" {
		t.Skip("set SL_LEAP_CHAT_TUI_LLSDCHECK to a built tools/llsdcheck to test against the viewer's LLSD code")
	}
	return p
}

// What the viewer writes to a plugin's stdin must decode to what it meant.
func TestViewerBinaryDecodes(t *testing.T) {
	out, err := exec.Command(llsdcheck(t), "emit").Output()
	if err != nil {
		t.Fatal(err)
	}
	colon := bytes.IndexByte(out, ':')
	n, err := strconv.Atoi(string(out[:colon]))
	if err != nil || n != len(out)-colon-1 {
		t.Fatalf("bad framing: length %q, body %d bytes", out[:colon], len(out)-colon-1)
	}
	got, err := Unmarshal(out[colon+1:])
	if err != nil {
		t.Fatal(err)
	}
	want := Map{"pump": "reply-pump", "data": sample()}
	want["data"].(Map)["chat_type"] = -7
	delete(want["data"].(Map), "neg")
	if !reflect.DeepEqual(got, any(want)) {
		t.Fatalf("mismatch:\n got %#v\nwant %#v", got, want)
	}

	// And our binary encoder (used to fake the viewer in tests) must
	// produce the same bytes.
	mine, err := MarshalBinary(want)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(mine, out[colon+1:]) {
		t.Fatalf("MarshalBinary differs from the viewer's output:\n mine %q\n viewer %q", mine, out[colon+1:])
	}
}

// What we write must parse, as notation, in the viewer, to the same value.
func TestViewerParsesOurNotation(t *testing.T) {
	note, err := MarshalNotation(Map{"pump": "LLChatBar", "data": sample()})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(llsdcheck(t), "parse")
	cmd.Stdin = bytes.NewReader(note)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("viewer could not parse %s: %v", note, err)
	}
	got, err := Unmarshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if want := (Map{"pump": "LLChatBar", "data": sample()}); !reflect.DeepEqual(got, any(want)) {
		t.Fatalf("viewer parsed it differently:\n got %#v\nwant %#v", got, want)
	}
}
