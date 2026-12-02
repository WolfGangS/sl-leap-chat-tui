package events

import (
	"context"
	"testing"
	"time"

	"sl-leap-chat-tui/internal/chat"
)

const (
	me    = "11111111-1111-1111-1111-111111111111"
	carol = "22222222-2222-2222-2222-222222222222"
	group = "33333333-3333-3333-3333-333333333333"
)

// setup returns a tracker for a logged-in account with a local chat, an IM
// and a group open, and a subscription to its events.
func setup(t *testing.T) (*Tracker, *Subscription) {
	t.Helper()
	bus := NewBus()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	sub := bus.Subscribe(ctx, 0)
	tr := NewTracker(bus, "/run/alice.sock")
	tr.Observe(chat.AccountInfo{Account: "Alice Resident", AgentID: me})
	tr.Observe(chat.Reset{})
	tr.Observe(chat.SessionOpened{Session: chat.Session{ID: chat.LocalSessionID, Name: "Local Chat", Kind: chat.KindLocal}})
	tr.Observe(chat.SessionOpened{Session: chat.Session{ID: "im:x", Name: "Carol Starbrook", Kind: chat.KindIM, TargetID: carol}})
	tr.Observe(chat.SessionOpened{Session: chat.Session{ID: "im:" + group, Name: "Builders", Kind: chat.KindGroup, TargetID: group}})
	return tr, sub
}

func next(t *testing.T, sub *Subscription) Message {
	t.Helper()
	select {
	case e := <-sub.C:
		return e.(Message)
	case <-time.After(time.Second):
		t.Fatal("no event")
	}
	return Message{}
}

func none(t *testing.T, sub *Subscription) {
	t.Helper()
	select {
	case e := <-sub.C:
		t.Fatalf("unexpected event %+v", e)
	default:
	}
}

func TestMessageParties(t *testing.T) {
	self := Party{UUID: me, Name: "Alice Resident"}
	tests := []struct {
		name     string
		session  string
		msg      chat.Message
		typ      ChatType
		from, to Party
	}{
		{"local", chat.LocalSessionID,
			chat.Message{Author: "Bob Linden", AuthorID: "b", Text: "hi"},
			ChatLocal, Party{"b", "Bob Linden"}, Party{UUID: NullKey}},
		{"local own", chat.LocalSessionID,
			chat.Message{Author: "Alice Resident", AuthorID: me, Text: "hi", Self: true},
			ChatLocal, self, Party{UUID: NullKey}},
		{"im incoming", "im:x",
			chat.Message{Author: "Carol Starbrook", AuthorID: carol, Text: "hi"},
			ChatIM, Party{carol, "Carol Starbrook"}, self},
		{"im outgoing, sender ID unknown", "im:x",
			chat.Message{Author: "Alice Resident", Text: "hi", Self: true},
			ChatIM, self, Party{carol, "Carol Starbrook"}},
		{"group", "im:" + group,
			chat.Message{Author: "Carol Starbrook", AuthorID: carol, Text: "hi"},
			ChatGroup, Party{carol, "Carol Starbrook"}, Party{group, "Builders"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tr, sub := setup(t)
			tr.Observe(chat.MessageReceived{SessionID: tt.session, Message: tt.msg})
			got := next(t, sub)
			if got.Type != tt.typ || got.From != tt.from || got.To != tt.to {
				t.Errorf("got type %q from %+v to %+v; want %q from %+v to %+v",
					got.Type, got.From, got.To, tt.typ, tt.from, tt.to)
			}
			if got.Message != "hi" || got.Self != tt.msg.Self || got.SessionID != tt.session {
				t.Errorf("got %+v", got)
			}
			if got.Account != (Account{ID: "/run/alice.sock", UUID: me, Name: "Alice Resident"}) {
				t.Errorf("account %+v", got.Account)
			}
		})
	}
}

func TestNoEventsForHistoryNoticesOrClosedSessions(t *testing.T) {
	tr, sub := setup(t)
	tr.Observe(chat.HistoryLoaded{SessionID: "im:x", Messages: []chat.Message{{Author: "Carol", Text: "old"}}})
	tr.Observe(chat.MessageReceived{SessionID: "im:x", Notice: true, Message: chat.Message{Text: "⚠ error"}})
	tr.Observe(chat.MessageReceived{SessionID: "im:unknown", Message: chat.Message{Text: "hi"}})
	tr.Observe(chat.SessionClosed{ID: "im:x"})
	tr.Observe(chat.MessageReceived{SessionID: "im:x", Message: chat.Message{Text: "hi"}})
	tr.Observe(chat.Reset{})
	tr.Observe(chat.MessageReceived{SessionID: chat.LocalSessionID, Message: chat.Message{Text: "hi"}})
	none(t, sub)
}

func TestBusDropsWhenFullAndClosesOnCancel(t *testing.T) {
	bus := NewBus()
	ctx, cancel := context.WithCancel(context.Background())
	sub := bus.Subscribe(ctx, 2)
	for range 5 {
		bus.Publish(Message{Message: "x"})
	}
	if d := sub.Dropped(); d != 3 {
		t.Errorf("dropped %d, want 3", d)
	}
	cancel()
	n := 0
	for range sub.C { // ends once the channel is closed
		n++
	}
	if n != 2 {
		t.Errorf("received %d, want 2", n)
	}
	bus.Publish(Message{}) // no subscribers left: must not panic
	var nilBus *Bus
	nilBus.Publish(Message{})
}
