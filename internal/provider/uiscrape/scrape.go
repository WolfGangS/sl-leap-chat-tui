// Package uiscrape provides IMs, group chats and conferences on viewers
// whose LEAP APIs don't expose them, by reading the viewer's UI.
//
// It is experimental. It polls LLWindow.getSubtree (added to the viewer in
// 2026) on the Conversations window and reads each IM window's title, kind
// and chat history text. Only conversations docked in the Conversations
// window are followed: finding torn-off windows means fetching the tree of
// every open floater, which can be hundreds of megabytes (the inventory
// alone can be huge) and stalls the viewer. New messages are found by comparing the history text
// between polls and parsing what was appended.
//
// Sending:
//   - group chats use GroupChat.sendGroupIM, a proper API;
//   - one-to-one IMs and conferences have no sending API, so the provider
//     drives the viewer's UI: it brings the conversation to the front,
//     clicks its input box, pastes the text, checks the text landed in that
//     box, and only then presses Enter. This moves keyboard focus in the
//     viewer, and can be turned off (Config.UISend).
//
// Viewers with the IMSessions API use the imapi provider instead; the bridge
// lists it first, so this is only the fallback.
package uiscrape

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"sl-leap-chat-tui/internal/chat"
	"sl-leap-chat-tui/internal/llsd"
	"sl-leap-chat-tui/internal/provider"
)

// Config tunes the scraper.
type Config struct {
	// Interval between polls of the Conversations window (default 1.5s).
	Interval time.Duration
	// UISend allows sending to IMs and conferences by driving the viewer
	// UI. Group chats are sent through the GroupChat API regardless.
	UISend bool
	// UIScale overrides the UI-to-window-pixel scale used for clicks
	// (default: the viewer's UIScaleFactor setting).
	UIScale float64
}

// Provider is the UI-scraping IM provider.
type Provider struct {
	cfg  Config
	host provider.Host
	v    provider.Viewer
	sent provider.SentLog

	mu       sync.Mutex
	sessions map[string]*session
	groups   map[string]llsd.UUID // group name → ID
	groupsAt time.Time

	sendMu sync.Mutex // one UI interaction at a time
	scale  float64

	warnedSize bool
}

type session struct {
	chat.Session
	history string // chat history text at the last poll
}

func New(cfg Config) *Provider {
	if cfg.Interval <= 0 {
		cfg.Interval = 1500 * time.Millisecond
	}
	return &Provider{cfg: cfg, sessions: map[string]*session{}, groups: map[string]llsd.UUID{}}
}

func (p *Provider) Name() string { return "uiscrape" }

func (p *Provider) Probe(ctx context.Context, v provider.Viewer) error {
	p.v = v
	ok, err := v.HasOp(ctx, "LLWindow", "getSubtree")
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: needs LLWindow.getSubtree (viewers from 2026 on)", provider.ErrUnsupported)
	}
	return nil
}

func (p *Provider) Run(ctx context.Context, h provider.Host) error {
	p.host = h
	if p.v == nil {
		p.v = h.Viewer()
	}
	p.refreshGroups(ctx, true)

	t := time.NewTicker(p.cfg.Interval)
	defer t.Stop()
	for {
		p.poll(ctx)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
}

// The Conversations window; a leading "//" searches the UI by name.
const (
	pathContainer  = "//" + containerName
	requestTimeout = 5 * time.Second
)

// bigTree is the node count above which polling is worth a warning: every
// poll makes the viewer build and serialize the whole tree.
const bigTree = 20000

// snapshot fetches the Conversations window's UI tree. It fails if the
// window doesn't exist yet (before login, or before it is first opened).
func (p *Provider) snapshot(ctx context.Context) (*node, error) {
	rctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	reply, err := p.v.Request(rctx, "LLWindow", llsd.Map{"op": "getSubtree", "under": pathContainer})
	if err != nil {
		return nil, err
	}
	tree := parseTree(reply)
	if n := tree.count(); n > bigTree && !p.warnedSize {
		p.warnedSize = true
		p.host.Logf("the Conversations window has %d UI elements; polling it every %v may slow the viewer"+
			" (long histories add up; consider --scrape-interval)", n, p.cfg.Interval)
	}
	return tree, nil
}

func (p *Provider) isGroup(title string) bool {
	p.mu.Lock()
	_, ok := p.groups[title]
	stale := time.Since(p.groupsAt) > 30*time.Second
	p.mu.Unlock()
	if !ok && stale {
		// Probably joined a group since we last looked.
		go p.refreshGroups(context.Background(), false)
	}
	return ok
}

// refreshGroups loads the agent's groups (name → ID) with LLAgent.getGroups.
func (p *Provider) refreshGroups(ctx context.Context, logErr bool) {
	p.mu.Lock()
	p.groupsAt = time.Now()
	p.mu.Unlock()
	rctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	reply, err := p.v.Request(rctx, "LLAgent", llsd.Map{"op": "getGroups"})
	if err != nil {
		if logErr {
			p.host.Logf("LLAgent.getGroups: %v (group chats will show as conferences)", err)
		}
		return
	}
	list, _ := reply["groups"].([]any)
	groups := map[string]llsd.UUID{}
	for _, g := range list {
		if m, ok := g.(llsd.Map); ok {
			if id, ok := m["id"].(llsd.UUID); ok {
				groups[llsd.String(m, "name")] = id
			}
		}
	}
	p.mu.Lock()
	p.groups = groups
	p.mu.Unlock()
}

// poll reads the IM windows and reports changes.
func (p *Provider) poll(ctx context.Context) {
	tree, err := p.snapshot(ctx)
	if err != nil {
		// Before login the Conversations window may not exist yet; if the
		// viewer is just slow, keep what we have rather than closing it all.
		return
	}
	windows := findIMWindows(tree, p.isGroup)
	now := time.Now()

	seen := map[string]bool{}
	for _, w := range windows {
		p.mu.Lock()
		s := p.matchLocked(w, seen)
		id := w.id()
		if s != nil {
			id = s.ID
		}
		if seen[id] {
			p.mu.Unlock()
			continue // same title twice: only follow the first
		}
		seen[id] = true
		if s == nil {
			s = &session{Session: chat.Session{ID: id, Name: w.title, Kind: w.kind}, history: w.history}
			p.sessions[id] = s
			p.mu.Unlock()
			p.host.OpenSession(s.Session)
			var hist []chat.Message
			for _, m := range parseHistory(w.history, now) {
				hist = append(hist, p.message(m, false))
			}
			p.host.AddHistory(id, hist)
			continue
		}
		added, ok := historyDelta(s.history, w.history)
		s.history = w.history
		p.mu.Unlock()
		if !ok {
			continue // history was replaced (cleared or reloaded): re-baseline
		}
		for _, m := range parseHistory(added, now) {
			p.host.AddMessage(id, p.message(m, true))
		}
	}

	{
		p.mu.Lock()
		var closed []string
		for id := range p.sessions {
			if !seen[id] {
				closed = append(closed, id)
				delete(p.sessions, id)
			}
		}
		p.mu.Unlock()
		for _, id := range closed {
			p.host.CloseSession(id)
		}
	}
}

// message converts a parsed history entry. live is false for history that
// was already in the window when the session was first seen.
func (p *Provider) message(m parsedMsg, live bool) chat.Message {
	id := p.host.Identity()
	msg := chat.Message{Author: m.Author, Text: m.Text, Time: m.Time}
	if live {
		msg.Time = time.Now() // more precise than the history's minutes
	}
	switch {
	case m.Author == "":
		msg.Author = "Second Life"
		msg.System = true
	case live && p.sent.Match(m.Text):
		// The echo of something we sent: this is our name.
		id.SetName(m.Author)
		msg.Self = true
	case id.Name() != "" && strings.EqualFold(m.Author, id.Name()):
		msg.Self = true
	}
	return msg
}

// matchLocked finds the known session for a window, skipping sessions
// already matched in this poll.
func (p *Provider) matchLocked(w imWindow, taken map[string]bool) *session {
	if s := p.sessions[w.id()]; s != nil {
		return s
	}
	for id, s := range p.sessions {
		if !taken[id] && sameConversation(s, w) {
			return s
		}
	}
	return nil
}

func (p *Provider) session(id string) *session {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.sessions[id]
}

// Contacts lists groups and nearby people. Friends aren't available: the
// People window shows their names but not their IDs, and starting an IM from
// it takes a double-click, which LEAP can't send.
func (p *Provider) Contacts(ctx context.Context) ([]chat.Contact, error) {
	groups, gerr := provider.Groups(ctx, p.v)
	nearby, nerr := provider.Nearby(ctx, p.v)
	if gerr != nil && nerr != nil {
		return nil, gerr
	}
	return provider.MergeContacts(groups, nearby), nil
}

// StartChat opens a group chat with GroupChat.startGroupChat, or an IM via
// the viewer's agent link handler. The IM's session ID isn't known until
// its window appears, so "" is returned for it.
func (p *Provider) StartChat(ctx context.Context, c chat.Contact) (string, error) {
	switch c.Kind {
	case chat.ContactGroup:
		if err := provider.StartGroupChat(ctx, p.v, c.ID); err != nil {
			return "", err
		}
		return sessionID(chat.KindGroup, c.Name), nil
	case chat.ContactNearby, chat.ContactFriend:
		return "", provider.StartIMByLink(p.v, c.ID)
	}
	return "", provider.ErrNoContact(c)
}
