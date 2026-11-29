package leap

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"

	"sl-leap-chat-tui/internal/llsd"
)

func frame(t *testing.T, v any) string {
	t.Helper()
	b, err := llsd.MarshalBinary(v)
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%d:%s", len(b), b)
}

// Oversized or undecodable messages are skipped without losing sync, and
// the connection keeps working.
func TestRunSkipsBadMessages(t *testing.T) {
	old := MaxMessage
	MaxMessage = 100
	defer func() { MaxMessage = old }()

	in := frame(t, llsd.Map{"pump": "reply", "data": llsd.Map{"command": "cmd", "features": llsd.Map{}}}) +
		frame(t, llsd.Map{"pump": "big", "data": strings.Repeat("x", 500)}) + // too large
		"5:hello" + // not LLSD
		frame(t, llsd.Map{"pump": "after", "data": llsd.Map{"ok": true}})

	c, err := Connect(strings.NewReader(in), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	var dropped []int
	c.OnDrop = func(n int, _ error) { dropped = append(dropped, n) }

	done := make(chan error, 1)
	go func() { done <- c.Run() }()
	ev := <-c.Events()
	if ev.Pump != "after" {
		t.Fatalf("got event on %q, want the one after the bad messages", ev.Pump)
	}
	if err := <-done; err != ErrViewerShutdown {
		t.Fatalf("Run = %v, want ErrViewerShutdown at EOF", err)
	}
	if len(dropped) != 2 {
		t.Fatalf("dropped = %v, want 2 messages", dropped)
	}
}

func TestSendWritesFramedNotation(t *testing.T) {
	in := frame(t, llsd.Map{"pump": "reply", "data": llsd.Map{"command": "cmd"}})
	var out bytes.Buffer
	c, err := Connect(strings.NewReader(in), &out)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Send("LLChatBar", llsd.Map{"op": "sendChat", "message": "hi"}); err != nil {
		t.Fatal(err)
	}
	want := `{'data':{'message':'hi','op':'sendChat'},'pump':'LLChatBar'}`
	if got := out.String(); got != fmt.Sprintf("%d:%s", len(want), want) {
		t.Fatalf("wrote %q", got)
	}
}
