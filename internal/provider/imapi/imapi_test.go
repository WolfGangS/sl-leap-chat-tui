package imapi

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"sl-leap-chat-tui/internal/chat"
	"sl-leap-chat-tui/internal/llsd"
	"sl-leap-chat-tui/internal/provider"
)

var (
	me       = llsd.UUID{0xaa, 1}
	alice    = llsd.UUID{0xbb, 2}
	sessIM   = llsd.UUID{0x11, 1}
	sessGrp  = llsd.UUID{0x22, 2}
	sessConf = llsd.UUID{0x33, 3}
)

// fakeViewer implements the IMSessions API as alimlistener.cpp does.
type fakeViewer struct {
	mu       sync.Mutex
	sessions []llsd.Map
	history  map[llsd.UUID][]any // in memory: with sender IDs
	logs     map[llsd.UUID][]any // transcripts: names only
	events   chan llsd.Map
	sent     []llsd.Map
	// onHistory runs when a history is fetched (to inject racing events).
	onHistory func()
	// old makes it a viewer built before getFriends and startIM.
	old    bool
	posted []llsd.Map
}

func newFakeViewer() *fakeViewer {
	return &fakeViewer{
		sessions: []llsd.Map{
			{"session_id": sessIM, "name": "Alice Resident", "type": "im", "other_participant_id": alice},
			{"session_id": sessGrp, "name": "Builders Guild", "type": "group"},
		},
		history: map[llsd.UUID][]any{
			sessIM: {
				llsd.Map{"from": "Alice Resident", "from_id": alice, "message": "hi", "time": "2026/11/29 17:00:00"},
				llsd.Map{"from": "Me Resident", "from_id": me, "message": "/me waves", "time": "2026/11/29 17:00:05"},
			},
		},
		// As LLChatLogParser produces them: no from_id except the null ID on
		// system lines, and the full date-time.
		logs: map[llsd.UUID][]any{
			sessIM: {
				llsd.Map{"from": "Alice Resident", "message": "from last year", "time": "2025/11/01 10:00", "datetime": "2025/11/01 10:00"},
				llsd.Map{"from": "Second Life", "from_id": llsd.UUID{}, "message": "Alice Resident is offline.", "time": "2025/11/01 10:05", "datetime": "2025/11/01 10:05"},
				llsd.Map{"from": "Alice Resident", "message": "hi", "time": "2026/11/29 17:00:00", "datetime": "2026/11/29 17:00:00"},
				llsd.Map{"from": "Me Resident", "message": "/me waves", "time": "2026/11/29 17:00:05", "datetime": "2026/11/29 17:00:05"},
			},
		},
		events: make(chan llsd.Map, 10),
	}
}

func (v *fakeViewer) Request(ctx context.Context, pump string, data llsd.Map) (llsd.Map, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	switch pump + "." + llsd.String(data, "op") {
	case "LLAgent.getID":
		return llsd.Map{"id": me}, nil
	case "IMSessions.getSessions":
		var out []any
		for _, s := range v.sessions {
			out = append(out, s)
		}
		return llsd.Map{"sessions": out}, nil
	case "IMSessions.getHistory":
		if v.onHistory != nil {
			v.onHistory()
		}
		return llsd.Map{"messages": v.history[data["session_id"].(llsd.UUID)]}, nil
	case "IMSessions.getTranscript":
		msgs := v.logs[data["session_id"].(llsd.UUID)]
		return llsd.Map{"messages": msgs, "total": len(msgs), "more": false}, nil
	case "IMSessions.getFriends", "IMSessions.startIM":
		if v.old {
			return nil, fmt.Errorf(`IMSessions: %q not found`, llsd.String(data, "op"))
		}
	}
	switch pump + "." + llsd.String(data, "op") {
	case "IMSessions.getFriends":
		return llsd.Map{"friends": []any{llsd.Map{"id": alice, "name": "Alice Resident", "online": true}}}, nil
	case "IMSessions.startIM":
		return llsd.Map{"session_id": llsd.UUID{0x55}}, nil
	case "LLAgent.getGroups":
		return llsd.Map{"groups": []any{llsd.Map{"id": sessGrp, "name": "Builders Guild"}}}, nil
	case "LLAgent.getNearbyAvatarsList":
		return llsd.Map{"result": []any{llsd.Map{"id": alice, "name": "alice.resident"}, llsd.Map{"id": llsd.UUID{0x77}, "name": "stranger"}}}, nil
	case "GroupChat.startGroupChat":
		return llsd.Map{}, nil
	case "IMSessions.sendMessage":
		v.sent = append(v.sent, data)
		return llsd.Map{}, nil
	}
	return nil, fmt.Errorf("unexpected %s.%s", pump, llsd.String(data, "op"))
}

func (v *fakeViewer) Post(pump string, data llsd.Map) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.posted = append(v.posted, llsd.Map{"pump": pump, "data": data})
	return nil
}
func (v *fakeViewer) Subscribe(_ context.Context, pump string) (<-chan llsd.Map, error) {
	if pump != eventsPump {
		return nil, fmt.Errorf("unexpected pump %s", pump)
	}
	return v.events, nil
}
func (v *fakeViewer) HasOp(_ context.Context, a, op string) (bool, error) {
	if a != api {
		return false, nil
	}
	switch op {
	case "getSessions", "getHistory", "getTranscript", "sendMessage":
		return true, nil
	case "getFriends", "startIM":
		return !v.old, nil
	}
	return false, nil
}

type message struct {
	chat.Message
	backlog bool
}

type fakeHost struct {
	v    provider.Viewer
	id   provider.Identity
	mu   sync.Mutex
	open map[string]chat.Session
	msgs map[string][]message
	ch   chan struct{}
}

func (h *fakeHost) Viewer() provider.Viewer      { return h.v }
func (h *fakeHost) Identity() *provider.Identity { return &h.id }
func (h *fakeHost) Logf(string, ...any)          {}
func (h *fakeHost) OpenSession(s chat.Session) {
	h.mu.Lock()
	h.open[s.ID] = s
	h.mu.Unlock()
	h.ch <- struct{}{}
}
func (h *fakeHost) CloseSession(id string) {
	h.mu.Lock()
	delete(h.open, id)
	h.mu.Unlock()
	h.ch <- struct{}{}
}
func (h *fakeHost) AddMessage(id string, m chat.Message) {
	h.mu.Lock()
	h.msgs[id] = append(h.msgs[id], message{m, false})
	h.mu.Unlock()
	h.ch <- struct{}{}
}
func (h *fakeHost) AddHistory(id string, msgs []chat.Message) {
	h.mu.Lock()
	var hist []message
	for _, m := range msgs {
		hist = append(hist, message{m, true})
	}
	h.msgs[id] = append(hist, h.msgs[id]...)
	h.mu.Unlock()
	h.ch <- struct{}{}
}

// waitFor polls cond until it holds.
func (h *fakeHost) waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		h.mu.Lock()
		ok := cond()
		h.mu.Unlock()
		if ok {
			return
		}
		select {
		case <-h.ch:
		case <-time.After(10 * time.Millisecond):
		case <-deadline:
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func start(t *testing.T, v *fakeViewer) (*Provider, *fakeHost) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	h := &fakeHost{v: v, open: map[string]chat.Session{}, msgs: map[string][]message{}, ch: make(chan struct{}, 100)}
	p := New()
	if err := p.Probe(ctx, v); err != nil {
		t.Fatal(err)
	}
	go p.Run(ctx, h)
	return p, h
}

// The complete transcript is loaded. Transcript lines have no sender IDs,
// so our own lines are recognised by the name learned from the in-memory
// history, and system lines by their null ID.
func TestSessionsAndTranscript(t *testing.T) {
	v := newFakeViewer()
	_, h := start(t, v)
	h.waitFor(t, "sessions and history", func() bool { return len(h.open) == 2 && len(h.msgs[sessionID(sessIM.String())]) == 4 })
	h.mu.Lock()
	defer h.mu.Unlock()

	if s := h.open[sessionID(sessGrp.String())]; s.Kind != chat.KindGroup || s.Name != "Builders Guild" {
		t.Fatalf("group session = %+v", s)
	}
	if s := h.open[sessionID(sessGrp.String())]; s.TargetID != sessGrp.String() {
		t.Errorf("group target = %q, want the group's ID %s", s.TargetID, sessGrp)
	}
	if s := h.open[sessionID(sessIM.String())]; s.TargetID != alice.String() {
		t.Errorf("IM target = %q, want the other participant %s", s.TargetID, alice)
	}
	m := h.msgs[sessionID(sessIM.String())]
	if !m[0].backlog || m[0].Text != "from last year" || m[0].System || m[0].Self || m[0].Time.Year() != 2025 {
		t.Fatalf("oldest message = %+v", m[0])
	}
	if !m[1].System || m[1].Author != "Second Life" {
		t.Fatalf("system line = %+v", m[1])
	}
	if !m[3].Self || !m[3].Emote || m[3].Text != "waves" || m[3].Time.Second() != 5 {
		t.Fatalf("own emote from the log = %+v", m[3])
	}
}

// Without logs, the in-memory history is used instead.
func TestHistoryFallsBackToMemory(t *testing.T) {
	v := newFakeViewer()
	v.logs = map[llsd.UUID][]any{}
	_, h := start(t, v)
	h.waitFor(t, "history", func() bool { return len(h.msgs[sessionID(sessIM.String())]) == 2 })
	h.mu.Lock()
	defer h.mu.Unlock()
	m := h.msgs[sessionID(sessIM.String())]
	if m[0].Text != "hi" || !m[1].Self {
		t.Fatalf("history = %+v", m)
	}
}

func TestEvents(t *testing.T) {
	v := newFakeViewer()
	_, h := start(t, v)
	h.waitFor(t, "start", func() bool { return len(h.open) == 2 })

	v.events <- llsd.Map{"type": "message", "session_id": sessGrp, "from": "Finn", "from_id": alice, "message": "bricks?", "time": "17:10"}
	h.waitFor(t, "live message", func() bool { return len(h.msgs[sessionID(sessGrp.String())]) == 1 })
	if m := h.msgs[sessionID(sessGrp.String())][0]; m.backlog || m.Text != "bricks?" {
		t.Fatalf("live message = %+v", m)
	}

	v.events <- llsd.Map{"type": "session_added", "session": llsd.Map{"session_id": sessConf, "name": "Alice, Bob", "type": "conference"}}
	h.waitFor(t, "conference", func() bool { return h.open[sessionID(sessConf.String())].Kind == chat.KindConference })

	newID := llsd.UUID{0x44, 4}
	v.events <- llsd.Map{"type": "session_id_updated", "old_session_id": sessConf, "new_session_id": newID,
		"session": llsd.Map{"session_id": newID, "name": "Alice, Bob", "type": "conference"}}
	h.waitFor(t, "id update", func() bool {
		_, old := h.open[sessionID(sessConf.String())]
		_, cur := h.open[sessionID(newID.String())]
		return !old && cur
	})

	v.events <- llsd.Map{"type": "session_removed", "session_id": sessIM}
	h.waitFor(t, "removal", func() bool { _, ok := h.open[sessionID(sessIM.String())]; return !ok })
}

// A message arriving while histories load shows up both as an event and in
// the history; it must only be shown once.
func TestNoDuplicateWhileLoadingHistory(t *testing.T) {
	v := newFakeViewer()
	racing := llsd.Map{"from": "Alice Resident", "from_id": alice, "message": "racing", "time": "2026/11/29 17:01:00"}
	v.onHistory = func() {
		if len(v.logs[sessIM]) == 4 {
			v.logs[sessIM] = append(v.logs[sessIM], racing)
			ev := llsd.Map{"type": "message", "session_id": sessIM}
			for k, val := range racing {
				ev[k] = val
			}
			v.events <- ev
		}
	}
	_, h := start(t, v)
	h.waitFor(t, "history", func() bool { return len(h.msgs[sessionID(sessIM.String())]) >= 5 })

	// A later, genuinely new message with the same text still comes through.
	v.events <- llsd.Map{"type": "message", "session_id": sessIM, "from": "Alice Resident", "from_id": alice, "message": "racing", "time": "2026/11/29 17:02:00"}
	h.waitFor(t, "later message", func() bool { return len(h.msgs[sessionID(sessIM.String())]) >= 6 })
	time.Sleep(50 * time.Millisecond)
	h.mu.Lock()
	defer h.mu.Unlock()
	if n := len(h.msgs[sessionID(sessIM.String())]); n != 6 {
		t.Fatalf("got %d messages, want 6 (no duplicate)", n)
	}
}

func TestSend(t *testing.T) {
	v := newFakeViewer()
	p, h := start(t, v)
	h.waitFor(t, "start", func() bool { return len(h.open) == 2 })
	if err := p.Send(context.Background(), sessionID(sessGrp.String()), "hello"); err != nil {
		t.Fatal(err)
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if len(v.sent) != 1 || v.sent[0]["session_id"] != sessGrp || v.sent[0]["message"] != "hello" {
		t.Fatalf("sent = %v", v.sent)
	}
}

func TestContactsAndStartChat(t *testing.T) {
	v := newFakeViewer()
	p, h := start(t, v)
	h.waitFor(t, "start", func() bool { return len(h.open) == 2 })

	list, err := p.Contacts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 || list[0].Kind != chat.ContactFriend || !list[0].Online || list[1].Kind != chat.ContactGroup || list[2].Name != "stranger" {
		t.Fatalf("contacts = %+v", list)
	}

	sid, err := p.StartChat(context.Background(), list[0])
	if err != nil || sid != sessionID((llsd.UUID{0x55}).String()) {
		t.Fatalf("StartChat = %q, %v", sid, err)
	}
	if sid, err := p.StartChat(context.Background(), list[1]); err != nil || sid != sessionID(sessGrp.String()) {
		t.Fatalf("group StartChat = %q, %v", sid, err)
	}
}

// On a viewer built before getFriends/startIM, groups and nearby people are
// still offered, the missing friends are explained, and IMs start through
// the agent link handler.
func TestContactsOnOlderViewer(t *testing.T) {
	v := newFakeViewer()
	v.old = true
	p, h := start(t, v)
	h.waitFor(t, "start", func() bool { return len(h.open) == 2 })

	list, err := p.Contacts(context.Background())
	if err == nil || !strings.Contains(err.Error(), "getFriends") {
		t.Fatalf("err = %v; want an explanation", err)
	}
	if len(list) != 3 || list[0].Kind != chat.ContactGroup {
		t.Fatalf("contacts = %+v", list)
	}

	sid, err := p.StartChat(context.Background(), list[1]) // nearby
	if err != nil || sid != "" {
		t.Fatalf("StartChat = %q, %v", sid, err)
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if len(v.posted) != 1 || v.posted[0]["pump"] != "LLCommandDispatcher" {
		t.Fatalf("posted = %v", v.posted)
	}
}
