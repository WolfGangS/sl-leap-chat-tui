// Package imapi provides IMs, group chats and conferences on viewers with
// the "IMSessions" LEAP API (Alchemy's alimlistener.cpp). It is the proper
// replacement for the uiscrape provider: real session IDs, every open
// session (not just docked windows), events instead of polling, and sending
// without touching the viewer UI.
//
// The viewer API:
//
//	IMSessions.getSessions  → {sessions: [{session_id, name, type, other_participant_id}]}
//	IMSessions.getHistory   {session_id, count} → {messages: [{from, from_id, message, time}]}
//	IMSessions.getTranscript {session_id, count} → {messages: [{from, from_id, message, time, datetime}], total}
//	IMSessions.sendMessage  {session_id, message}
//
// and events on the "IMSessionEvents" pump: session_added, session_updated,
// session_removed, session_id_updated, message.
package imapi

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"sl-leap-chat-tui/internal/chat"
	"sl-leap-chat-tui/internal/llsd"
	"sl-leap-chat-tui/internal/provider"
)

const (
	api        = "IMSessions"
	eventsPump = "IMSessionEvents"

	historyCount   = 200
	requestTimeout = 5 * time.Second

	// The whole transcript is loaded at once; even years of chat are a few
	// megabytes, and the viewer reads it on a worker thread.
	transcriptCount   = 1_000_000
	transcriptTimeout = 60 * time.Second

	// A message that arrives while a session's history loads can be in the
	// history too. Its event copy is skipped if it comes within this window.
	dedupeWindow = 30 * time.Second
	dedupeTail   = 50
)

// Provider is the IMSessions provider.
type Provider struct {
	host provider.Host
	v    provider.Viewer
	open map[string]bool // viewer session IDs we've reported

	// Our name as it appears in transcripts, which have no sender IDs.
	// Learned from messages that do carry our ID.
	selfNames map[string]bool
}

func New() *Provider { return &Provider{open: map[string]bool{}, selfNames: map[string]bool{}} }

func (p *Provider) Name() string { return "imapi" }

func (p *Provider) Probe(ctx context.Context, v provider.Viewer) error {
	p.v = v
	ok, err := v.HasOp(ctx, api, "getSessions")
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: no %s API", provider.ErrUnsupported, api)
	}
	return nil
}

func (p *Provider) Run(ctx context.Context, h provider.Host) error {
	p.host = h
	if p.v == nil {
		p.v = h.Viewer()
	}

	// Listen first: the viewer creates the API on our first request and only
	// then starts posting events, so nothing is missed in between.
	events, err := p.v.Subscribe(ctx, eventsPump)
	if err != nil {
		return err
	}
	h.Identity().LookupID(ctx, p.v, h.Logf)

	reply, err := p.request(ctx, "getSessions", llsd.Map{})
	if err != nil {
		return err
	}
	seen := map[string]time.Time{}
	list, _ := reply["sessions"].([]any)
	for _, s := range list {
		if m, ok := s.(llsd.Map); ok {
			p.open1(ctx, m, seen)
		}
	}

	for ev := range events {
		p.handle(ctx, ev, seen)
	}
	return ctx.Err()
}

func (p *Provider) request(ctx context.Context, op string, data llsd.Map) (llsd.Map, error) {
	return p.requestWithin(ctx, requestTimeout, op, data)
}

func (p *Provider) requestWithin(ctx context.Context, d time.Duration, op string, data llsd.Map) (llsd.Map, error) {
	rctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	data["op"] = op
	return p.v.Request(rctx, api, data)
}

func (p *Provider) handle(ctx context.Context, ev llsd.Map, seen map[string]time.Time) {
	switch llsd.String(ev, "type") {
	case "session_added", "session_updated":
		if s, ok := ev["session"].(llsd.Map); ok {
			p.open1(ctx, s, seen)
		}
	case "session_removed":
		p.close1(llsd.String(ev, "session_id"))
	case "session_id_updated":
		// Outgoing conferences get their real ID from the server.
		p.close1(llsd.String(ev, "old_session_id"))
		if s, ok := ev["session"].(llsd.Map); ok {
			p.open1(ctx, s, seen)
		}
	case "message":
		id := llsd.String(ev, "session_id")
		if !p.open[id] {
			return
		}
		k := dedupeKey(id, ev)
		if until, ok := seen[k]; ok {
			delete(seen, k)
			if time.Now().Before(until) {
				return
			}
		}
		p.host.AddMessage(sessionID(id), p.message(ev, time.Now()))
	}
}

// open1 reports a session, loading its history the first time.
func (p *Provider) open1(ctx context.Context, s llsd.Map, seen map[string]time.Time) {
	id := llsd.String(s, "session_id")
	kind, ok := kinds[llsd.String(s, "type")]
	if id == "" || !ok {
		return
	}
	p.host.OpenSession(chat.Session{ID: sessionID(id), Name: llsd.String(s, "name"), Kind: kind, TargetID: targetID(id, kind, s)})
	if p.open[id] {
		return
	}
	p.open[id] = true

	name := llsd.String(s, "name")

	// The session's in-memory history carries sender IDs, which tell us how
	// our own name appears; transcripts have only names.
	mem := p.messages(ctx, requestTimeout, "getHistory", llsd.Map{"session_id": s["session_id"], "count": historyCount}, name)
	myID := p.host.Identity().ID()
	for _, m := range mem {
		if myID != "" && llsd.String(m, "from_id") == myID {
			p.selfNames[llsd.String(m, "from")] = true
		}
	}

	// The complete history comes from the chat logs. Without logs (logging
	// turned off, or an older viewer without getTranscript), fall back to
	// what the session holds in memory.
	hist := p.messages(ctx, transcriptTimeout, "getTranscript", llsd.Map{"session_id": s["session_id"], "count": transcriptCount}, name)
	if len(hist) == 0 {
		hist = mem
	}

	now := time.Now()
	out := make([]chat.Message, 0, len(hist))
	for i, m := range hist {
		if i >= len(hist)-dedupeTail {
			seen[dedupeKey(id, m)] = now.Add(dedupeWindow)
		}
		out = append(out, p.message(m, now))
	}
	p.host.AddHistory(sessionID(id), out)
}

// messages runs a request whose reply has a "messages" array.
func (p *Provider) messages(ctx context.Context, d time.Duration, op string, data llsd.Map, name string) []llsd.Map {
	reply, err := p.requestWithin(ctx, d, op, data)
	if err != nil {
		p.host.Logf("%s of %q: %v", op, name, err)
		return nil
	}
	list, _ := reply["messages"].([]any)
	out := make([]llsd.Map, 0, len(list))
	for _, m := range list {
		if mm, ok := m.(llsd.Map); ok {
			out = append(out, mm)
		}
	}
	return out
}

func (p *Provider) close1(id string) {
	if id == "" || !p.open[id] {
		return
	}
	delete(p.open, id)
	p.host.CloseSession(sessionID(id))
}

// targetID is who a session's messages go to: the other person for an IM
// (other_participant_id), otherwise the session itself (a group chat's
// session ID is the group's ID).
func targetID(id string, kind chat.Kind, s llsd.Map) string {
	if kind == chat.KindIM {
		if other := llsd.String(s, "other_participant_id"); other != (llsd.UUID{}).String() {
			return other
		}
		return ""
	}
	return id
}

var kinds = map[string]chat.Kind{"im": chat.KindIM, "group": chat.KindGroup, "conference": chat.KindConference}

// sessionID namespaces the viewer's session UUID for the bridge.
func sessionID(viewerID string) string { return "im:" + viewerID }

// dedupeKey identifies a message across history and events. Transcripts
// have neither sender IDs nor the same time format as events, so only the
// sender's name and the text are compared.
func dedupeKey(session string, m llsd.Map) string {
	return session + "\x00" + llsd.String(m, "from") + "\x00" + llsd.String(m, "message")
}

// message converts a viewer message. fallback is used when its time can't
// be parsed.
func (p *Provider) message(m llsd.Map, fallback time.Time) chat.Message {
	fromID := llsd.String(m, "from_id")
	when := llsd.String(m, "datetime") // transcripts: the full date and time
	if when == "" {
		when = llsd.String(m, "time")
	}
	msg := chat.Message{
		Author:   llsd.String(m, "from"),
		AuthorID: fromID,
		Text:     llsd.String(m, "message"),
		Time:     parseTime(when, fallback),
	}
	// Live messages and in-memory history carry sender IDs; transcript lines
	// carry only names, except system lines, which get the null ID.
	myID := p.host.Identity().ID()
	switch {
	case msg.Author == "" || msg.Author == systemFrom || fromID == (llsd.UUID{}).String():
		msg.System = true
		msg.Author = systemFrom
	case myID != "" && fromID == myID:
		msg.Self = true
		p.selfNames[msg.Author] = true
		p.host.Identity().SetName(msg.Author)
	case fromID == "" && (p.selfNames[msg.Author] || msg.Author == p.host.Identity().Name()):
		msg.Self = true
	}
	if rest, ok := strings.CutPrefix(msg.Text, "/me"); ok && (rest == "" || rest[0] == ' ' || rest[0] == '\'') {
		msg.Text = strings.TrimPrefix(rest, " ")
		msg.Emote = true
	}
	return msg
}

// systemFrom is the viewer's name for messages from no one in particular.
const systemFrom = "Second Life"

// The viewer formats times with LLLogChat::timestamp2LogString, for example
// "2026/11/29 17:45:01", or just the time of day for today.
var timeLayouts = []string{
	"2006/01/02 15:04:05", "2006/01/02 15:04", "15:04:05", "15:04",
}

func parseTime(s string, fallback time.Time) time.Time {
	s = strings.TrimSpace(s)
	for _, layout := range timeLayouts {
		t, err := time.ParseInLocation(layout, s, time.Local)
		if err != nil {
			continue
		}
		if t.Year() == 0 {
			n := fallback
			t = time.Date(n.Year(), n.Month(), n.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.Local)
		}
		return t
	}
	return fallback
}

func (p *Provider) Send(ctx context.Context, id, text string) error {
	viewerID, ok := strings.CutPrefix(id, "im:")
	if !ok {
		return fmt.Errorf("unknown session %q", id)
	}
	uuid, err := llsd.ParseUUID(viewerID)
	if err != nil {
		return err
	}
	_, err = p.request(ctx, "sendMessage", llsd.Map{"session_id": uuid, "message": text})
	return err
}

// Contacts lists friends (IMSessions.getFriends), groups and nearby people.
// It is called from the bridge, concurrently with Run.
func (p *Provider) Contacts(ctx context.Context) ([]chat.Contact, error) {
	var friends []chat.Contact
	reply, ferr := p.request(ctx, "getFriends", llsd.Map{})
	if ferr == nil {
		list, _ := reply["friends"].([]any)
		for _, f := range list {
			m, ok := f.(llsd.Map)
			if !ok || llsd.String(m, "id") == "" {
				continue
			}
			c := chat.Contact{Kind: chat.ContactFriend, ID: llsd.String(m, "id"), Name: llsd.String(m, "name")}
			c.Online, _ = m["online"].(bool)
			if c.Name == "" {
				c.Name = c.ID // the viewer hasn't fetched the name yet
			}
			friends = append(friends, c)
		}
	}
	groups, gerr := provider.Groups(ctx, p.v)
	nearby, nerr := provider.Nearby(ctx, p.v)
	if ferr != nil && gerr != nil && nerr != nil {
		return nil, ferr
	}
	list := provider.MergeContacts(friends, groups, nearby)
	if ferr != nil {
		// Still offer groups and nearby people, but say why friends are
		// missing: usually a viewer built before getFriends was added.
		if ok, _ := p.v.HasOp(ctx, api, "getFriends"); !ok {
			return list, errors.New("friends aren't listed: this viewer's IMSessions API has no getFriends (rebuild it with the current viewer-patch)")
		}
		return list, fmt.Errorf("friends aren't listed: %w", ferr)
	}
	return list, nil
}

// StartChat opens a conversation: one-to-one with IMSessions.startIM, which
// returns the session's ID; group chats with GroupChat.startGroupChat, whose
// session ID is the group's ID.
func (p *Provider) StartChat(ctx context.Context, c chat.Contact) (string, error) {
	switch c.Kind {
	case chat.ContactFriend, chat.ContactNearby:
		id, err := llsd.ParseUUID(c.ID)
		if err != nil {
			return "", err
		}
		if ok, _ := p.v.HasOp(ctx, api, "startIM"); !ok {
			// A viewer built before startIM: open it like an agent link
			// does. The session ID isn't known then; the session shows up
			// when the viewer reports it.
			return "", provider.StartIMByLink(p.v, c.ID)
		}
		reply, err := p.request(ctx, "startIM", llsd.Map{"avatar_id": id})
		if err != nil {
			return "", err
		}
		return sessionID(llsd.String(reply, "session_id")), nil
	case chat.ContactGroup:
		if err := provider.StartGroupChat(ctx, p.v, c.ID); err != nil {
			return "", err
		}
		return sessionID(c.ID), nil
	}
	return "", provider.ErrNoContact(c)
}
