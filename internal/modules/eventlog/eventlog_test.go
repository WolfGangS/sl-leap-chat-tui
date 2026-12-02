package eventlog

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"sl-leap-chat-tui/internal/events"
)

func TestRunWritesOneJSONObjectPerLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", FileName)
	bus := events.NewBus()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- (&Module{Path: path}).Run(ctx, bus) }()

	msg := events.Message{
		Account: events.Account{ID: "/s/alice.sock", UUID: "a", Name: "Alice Resident"},
		Type:    events.ChatIM,
		From:    events.Party{UUID: "c", Name: "Carol Starbrook"},
		To:      events.Party{UUID: "a", Name: "Alice Resident"},
		Message: "hi\nthere",
		Time:    time.Date(2026, 12, 1, 18, 4, 5, 0, time.UTC),
	}
	// Publish until the module has subscribed and written something.
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		bus.Publish(msg)
		if b, _ := os.ReadFile(path); len(b) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("nothing logged")
		}
	}
	cancel()
	if err := <-done; err != context.Canceled {
		t.Fatalf("Run = %v", err)
	}

	f, _ := os.Open(path)
	defer f.Close()
	sc := bufio.NewScanner(f)
	n := 0
	for sc.Scan() {
		n++
		var got map[string]any
		if err := json.Unmarshal(sc.Bytes(), &got); err != nil {
			t.Fatalf("line %d isn't JSON: %q", n, sc.Text())
		}
		if got["event"] != "message" || got["type"] != "im" || got["message"] != "hi\nthere" ||
			got["from"].(map[string]any)["name"] != "Carol Starbrook" || got["to"].(map[string]any)["uuid"] != "a" ||
			got["account"].(map[string]any)["name"] != "Alice Resident" || got["time"] != "2026-12-01T18:04:05Z" {
			t.Fatalf("line %d = %s", n, sc.Text())
		}
	}
	if n == 0 {
		t.Fatal("no lines")
	}
	if info, _ := os.Stat(path); runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want 0600", info.Mode().Perm())
	}
}

func TestDefaultPath(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux paths")
	}
	t.Setenv("XDG_DATA_HOME", "/data")
	if p, _ := DefaultPath(); p != "/data/sl-leap-chat-tui/event.log.jsonl" {
		t.Fatalf("DefaultPath = %q", p)
	}
}

// Message events decode back into the same message.
func TestMessageJSONRoundTrip(t *testing.T) {
	in := events.Message{Type: events.ChatLocal, To: events.Party{UUID: events.NullKey}, Message: "x", Self: true}
	b, _ := json.Marshal(in)
	var out events.Message
	if err := json.Unmarshal(b, &out); err != nil || out != in {
		t.Fatalf("%s → %+v, %v", b, out, err)
	}
}
