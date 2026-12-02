package chatlog

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"sl-leap-chat-tui/internal/events"
)

var at = time.Date(2026, 12, 1, 18, 4, 5, 0, time.Local)

func TestLine(t *testing.T) {
	me := events.Party{UUID: "m", Name: "Alice Resident"}
	carol := events.Party{UUID: "c", Name: "Carol Starbrook"}
	tests := []struct {
		msg  events.Message
		want string
	}{
		{events.Message{Type: events.ChatLocal, From: carol, To: events.Party{UUID: events.NullKey}, Message: "hi"},
			"[2026-12-01 18:04:05] [Local] Carol Starbrook: hi\n"},
		{events.Message{Type: events.ChatIM, From: carol, To: me, Message: "hi"},
			"[2026-12-01 18:04:05] [IM Carol Starbrook] Carol Starbrook: hi\n"},
		{events.Message{Type: events.ChatIM, From: me, To: carol, Message: "hello", Self: true},
			"[2026-12-01 18:04:05] [IM Carol Starbrook] Alice Resident: hello\n"},
		{events.Message{Type: events.ChatGroup, From: carol, To: events.Party{Name: "Builders"}, Message: "waves", Emote: true},
			"[2026-12-01 18:04:05] [Group Builders] Carol Starbrook waves\n"},
		{events.Message{Type: events.ChatConference, From: carol, To: events.Party{Name: "Alice, Carol"}, Message: "one\ntwo\n"},
			"[2026-12-01 18:04:05] [Conference Alice, Carol] Carol Starbrook: one\n    two\n"},
	}
	for _, tt := range tests {
		tt.msg.Time = at
		if got := Line(tt.msg); got != tt.want {
			t.Errorf("Line = %q, want %q", got, tt.want)
		}
	}
}

func TestFileName(t *testing.T) {
	tests := []struct {
		a    events.Account
		want string
	}{
		{events.Account{Name: "Alice Resident", UUID: "u"}, "Alice Resident.log"},
		{events.Account{UUID: "0f3c1a2b-0000"}, "0f3c1a2b-0000.log"},
		{events.Account{}, "unknown account.log"},
		{events.Account{Name: `a/b\c:d`}, "a_b_c_d.log"},
		{events.Account{Name: "Bob Linden", Demo: true}, "Bob Linden (demo).log"},
	}
	for _, tt := range tests {
		if got := FileName(tt.a); got != tt.want {
			t.Errorf("FileName(%+v) = %q, want %q", tt.a, got, tt.want)
		}
	}
}

func TestRunWritesALogPerAccount(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs")
	bus := events.NewBus()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- (&Module{Dir: dir}).Run(ctx, bus) }()

	// Wait for the module to subscribe (it creates the folder first).
	alice := events.Account{Name: "Alice Resident"}
	bob := events.Account{Name: "Bob Linden"}
	deadline := time.Now().Add(2 * time.Second)
	for {
		bus.Publish(events.Message{Account: alice, Type: events.ChatLocal, From: events.Party{Name: "Carol"}, Message: "probe", Time: at})
		if b, _ := os.ReadFile(filepath.Join(dir, "Alice Resident.log")); len(b) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("nothing logged")
		}
		time.Sleep(10 * time.Millisecond)
	}
	bus.Publish(events.Message{Account: bob, Type: events.ChatLocal, From: events.Party{Name: "Carol"}, Message: "hi bob", Time: at})
	time.Sleep(50 * time.Millisecond)
	cancel()
	if err := <-done; err != context.Canceled {
		t.Fatalf("Run = %v", err)
	}

	b, _ := os.ReadFile(filepath.Join(dir, "Bob Linden.log"))
	if string(b) != "[2026-12-01 18:04:05] [Local] Carol: hi bob\n" {
		t.Fatalf("Bob's log = %q", b)
	}
	a, _ := os.ReadFile(filepath.Join(dir, "Alice Resident.log"))
	if strings.Contains(string(a), "hi bob") {
		t.Fatal("Bob's chat went into Alice's log")
	}
}

func TestDefaultDirOnLinux(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux paths")
	}
	t.Setenv("XDG_DATA_HOME", "/data")
	if dir, _ := DefaultDir(); dir != "/data/sl-leap-chat-tui" {
		t.Fatalf("with XDG_DATA_HOME: %q", dir)
	}
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("HOME", "/home/alice")
	if dir, _ := DefaultDir(); dir != "/home/alice/.local/share/sl-leap-chat-tui" {
		t.Fatalf("without XDG_DATA_HOME: %q", dir)
	}
}
