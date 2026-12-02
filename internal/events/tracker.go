package events

import (
	"sync"

	"sl-leap-chat-tui/internal/chat"
)

// Tracker follows one account's chat.* events (the same ones the UI gets)
// and publishes the matching events on a Bus. It keeps what a message
// event needs but a chat.MessageReceived lacks: the account's own identity
// and the open sessions.
type Tracker struct {
	bus *Bus

	mu       sync.Mutex
	account  Account
	sessions map[string]chat.Session
}

// NewTracker creates a tracker for the account with the given ID (the
// TUI's ID for its bridge).
func NewTracker(bus *Bus, accountID string) *Tracker {
	return &Tracker{bus: bus, account: Account{ID: accountID}, sessions: map[string]chat.Session{}}
}

// Observe takes note of a chat.* event, publishing events for it. It is
// safe to call from any goroutine.
func (t *Tracker) Observe(v any) {
	t.mu.Lock()
	var out Event
	switch v := v.(type) {
	case chat.AccountInfo:
		if v.AgentID != "" {
			t.account.UUID = v.AgentID
		}
		if v.Account != "" {
			t.account.Name = v.Account
		}
		t.account.Demo = v.Demo
	case chat.Reset:
		clear(t.sessions)
	case chat.SessionOpened:
		t.sessions[v.Session.ID] = v.Session
	case chat.SessionClosed:
		delete(t.sessions, v.ID)
	case chat.MessageReceived:
		if s, ok := t.sessions[v.SessionID]; ok && !v.Notice {
			out = t.message(s, v.Message)
		}
	}
	t.mu.Unlock()
	if out != nil {
		t.bus.Publish(out)
	}
}

func (t *Tracker) message(s chat.Session, m chat.Message) Message {
	self := Party{UUID: t.account.UUID, Name: t.account.Name}
	from := Party{UUID: m.AuthorID, Name: m.Author}
	if m.Self {
		if from.UUID == "" {
			from.UUID = self.UUID
		}
		if from.Name == "" {
			from.Name = self.Name
		}
	}

	var to Party
	switch s.Kind {
	case chat.KindLocal:
		to = Party{UUID: NullKey}
	case chat.KindIM:
		to = self
		if m.Self {
			to = Party{UUID: s.TargetID, Name: s.Name}
		}
	default: // group, conference
		to = Party{UUID: s.TargetID, Name: s.Name}
	}

	return Message{
		Account:   t.account,
		Type:      chatType(s.Kind),
		SessionID: s.ID,
		From:      from,
		To:        to,
		Message:   m.Text,
		Time:      m.Time,
		Self:      m.Self,
		Emote:     m.Emote,
		System:    m.System,
	}
}
