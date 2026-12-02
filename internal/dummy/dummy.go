// Package dummy is an offline backend for trying out the UI without a
// viewer. It emits the same chat.* events the bridge client does.
package dummy

import (
	"context"
	"fmt"
	"math/rand/v2"
	"sync"
	"time"

	"sl-leap-chat-tui/internal/chat"
)

var names = []string{
	"Alice Resident", "Bob Linden", "Carol Starbrook", "Dax Moonwhisper",
	"Eve Quartz", "Finn Holloway", "Gwen Saltmarsh", "Hiro Nakamura",
}

var lines = []string{
	"hey, anyone around?",
	"just finished the new build on the sim, come take a look",
	"lag is brutal tonight",
	"does anyone know a good sculpting tutorial?",
	"brb, rezzing my stuff",
	"that script finally compiles lol",
	"meeting starts in 10 minutes at the sandbox",
	"lol",
	"who left a 2000-prim teapot at the landing point",
	"I think the region is about to restart, save your work",
	"thanks for the help earlier!",
	"this is a deliberately long message so that you can see how word wrapping behaves in the chat window when a line is much wider than the available space on screen",
}

var sessions = []chat.Session{
	{ID: chat.LocalSessionID, Name: "Local Chat", Kind: chat.KindLocal},
	{ID: "im-alice", Name: "Alice Resident", Kind: chat.KindIM, TargetID: "a11ce000-0000-4000-8000-000000000001"},
	{ID: "im-carol", Name: "Carol Starbrook", Kind: chat.KindIM, TargetID: "ca201000-0000-4000-8000-000000000002"},
	{ID: "im-hiro", Name: "Hiro Nakamura", Kind: chat.KindIM, TargetID: "41200000-0000-4000-8000-000000000003"},
	{ID: "grp-builders", Name: "Builders Guild", Kind: chat.KindGroup, TargetID: "b0000000-0000-4000-8000-000000000001"},
	{ID: "grp-scripters", Name: "Scripters Anonymous", Kind: chat.KindGroup, TargetID: "b0000000-0000-4000-8000-000000000002"},
	{ID: "grp-sandbox", Name: "Sandbox Regulars", Kind: chat.KindGroup, TargetID: "b0000000-0000-4000-8000-000000000003"},
	{ID: "conf-1", Name: "Alice, Bob, Eve", Kind: chat.KindConference, TargetID: "c0000000-0000-4000-8000-000000000001"},
}

// Backend simulates a viewer with a few open conversations.
type Backend struct {
	emit func(any)

	mu     sync.Mutex
	closed map[string]bool // sessions temporarily closed by the simulation
}

func New(emit func(any)) *Backend {
	return &Backend{emit: emit, closed: map[string]bool{}}
}

// Run emits the initial state, then random traffic, until ctx is cancelled.
func (b *Backend) Run(ctx context.Context) {
	b.emit(chat.Status{Connected: true, Detail: "demo mode (no viewer)"})
	b.emit(chat.Providers{Names: []string{"demo"}})
	b.emit(chat.Reset{})

	now := time.Now()
	ago := func(m int) time.Time { return now.Add(-time.Duration(m) * time.Minute) }
	backlog := map[string][]chat.Message{
		chat.LocalSessionID: {
			{Author: "Bob Linden", Text: "welcome to the sandbox!", Time: ago(12)},
			{Author: "Eve Quartz", Text: "waves", Emote: true, Time: ago(9)},
			{Author: "Region", Text: "Scheduled maintenance tonight at 02:00.", Time: ago(5), System: true},
			{Author: "Dax Moonwhisper", Text: "who left a 2000-prim teapot at the landing point", Time: ago(3)},
		},
		"im-alice": {
			{Author: "Alice Resident", Text: "are you coming to the event?", Time: ago(20)},
			{Author: "me", Text: "yep, on my way", Time: ago(19), Self: true},
		},
		"grp-builders": {
			{Author: "Finn Holloway", Text: "anyone have spare textures for brick?", Time: ago(40)},
		},
	}
	for i, s := range sessions {
		b.emit(chat.SessionOpened{Session: s})
		// Some older history to scroll back through, then the recent backlog.
		var hist []chat.Message
		for j := range 40 * (i%3 + 1) {
			hist = append(hist, chat.Message{
				Author: authorFor(s),
				Text:   fmt.Sprintf("older message #%d: %s", j+1, lines[j%len(lines)]),
				Time:   now.Add(-time.Duration(48*60-j*7) * time.Minute),
			})
		}
		hist = append(hist, backlog[s.ID]...)
		b.emit(chat.HistoryLoaded{SessionID: s.ID, Messages: hist})
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Duration(3+rand.IntN(5)) * time.Second):
		}
		b.tick()
	}
}

func (b *Backend) tick() {
	// Occasionally close or reopen the conference, to exercise tabs coming
	// and going the way they do when chats are opened/closed in the viewer.
	if rand.IntN(6) == 0 {
		conf := sessions[len(sessions)-1]
		b.mu.Lock()
		wasClosed := b.closed[conf.ID]
		b.closed[conf.ID] = !wasClosed
		b.mu.Unlock()
		if wasClosed {
			b.emit(chat.SessionOpened{Session: conf})
		} else {
			b.emit(chat.SessionClosed{ID: conf.ID})
		}
		return
	}

	s := sessions[rand.IntN(len(sessions))]
	if b.isClosed(s.ID) {
		return
	}
	b.emit(chat.MessageReceived{SessionID: s.ID, Message: chat.Message{
		Author: authorFor(s),
		Text:   lines[rand.IntN(len(lines))],
		Time:   time.Now(),
	}})
}

func (b *Backend) isClosed(id string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.closed[id]
}

// Send echoes the message back (as the viewer would) and schedules a reply.
// It is called on the UI goroutine, so it must emit asynchronously.
func (b *Backend) Send(sessionID, text string) error {
	if b.isClosed(sessionID) {
		return nil
	}
	echo := chat.MessageReceived{SessionID: sessionID, Message: chat.Message{
		Author: "me", Text: text, Time: time.Now(), Self: true,
	}}
	go b.emit(echo)
	var sess chat.Session
	for _, s := range sessions {
		if s.ID == sessionID {
			sess = s
		}
	}
	time.AfterFunc(time.Duration(500+rand.IntN(1500))*time.Millisecond, func() {
		b.emit(chat.MessageReceived{SessionID: sessionID, Message: chat.Message{
			Author: authorFor(sess), Text: "you said: " + text, Time: time.Now(),
		}})
	})
	return nil
}

func authorFor(s chat.Session) string {
	if s.Kind == chat.KindIM {
		return s.Name
	}
	return names[rand.IntN(len(names))]
}

var contacts = []chat.Contact{
	{Kind: chat.ContactFriend, ID: "f-alice", Name: "Alice Resident", Online: true},
	{Kind: chat.ContactFriend, ID: "f-dax", Name: "Dax Moonwhisper", Online: true},
	{Kind: chat.ContactFriend, ID: "f-gwen", Name: "Gwen Saltmarsh"},
	{Kind: chat.ContactGroup, ID: "g-builders", Name: "Builders Guild"},
	{Kind: chat.ContactGroup, ID: "g-photo", Name: "Photographers"},
	{Kind: chat.ContactNearby, ID: "n-finn", Name: "finn.holloway"},
}

// RequestContacts answers with a fixed list (asynchronously, like the bridge).
func (b *Backend) RequestContacts() error {
	go b.emit(chat.Contacts{List: contacts})
	return nil
}

// StartChat opens (or reuses) a session for the contact.
func (b *Backend) StartChat(c chat.Contact) error {
	kind := chat.KindIM
	if c.Kind == chat.ContactGroup {
		kind = chat.KindGroup
	}
	s := chat.Session{ID: "new-" + c.ID, Name: c.Name, Kind: kind}
	go func() {
		b.emit(chat.SessionOpened{Session: s})
		b.emit(chat.ChatStarted{SessionID: s.ID})
	}()
	return nil
}
