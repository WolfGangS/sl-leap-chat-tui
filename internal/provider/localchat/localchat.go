// Package localchat provides nearby (local) chat, using LEAP APIs every
// viewer since 2011 has: the "LLChat" event pump for incoming chat and
// LLChatBar.sendChat for outgoing.
package localchat

import (
	"context"
	"fmt"
	"strings"
	"time"

	"sl-leap-chat-tui/internal/chat"
	"sl-leap-chat-tui/internal/llsd"
	"sl-leap-chat-tui/internal/provider"
)

const (
	pumpChat   = "LLChat"
	apiChatBar = "LLChatBar"
)

// The viewer silently drops sendChat requests made less than 1s apart.
const SendInterval = 1100 * time.Millisecond

// Values of LLChat "chat_type" and "source" (indra/llui/llchat.h).
const (
	chatTypeStart  = 4
	chatTypeStop   = 5
	chatTypeDirect = 9
	sourceAgent    = 1
)

// Provider is the local chat provider.
type Provider struct {
	host     provider.Host
	sent     provider.SentLog
	lastSend time.Time
}

func New() *Provider { return &Provider{} }

func (p *Provider) Name() string { return "localchat" }

func (p *Provider) Probe(ctx context.Context, v provider.Viewer) error {
	ok, err := v.HasOp(ctx, apiChatBar, "sendChat")
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: no LLChatBar.sendChat", provider.ErrUnsupported)
	}
	return nil
}

func (p *Provider) Run(ctx context.Context, h provider.Host) error {
	p.host = h
	// Nearby chat is always open in the viewer.
	h.OpenSession(chat.Session{ID: chat.LocalSessionID, Name: "Local Chat", Kind: chat.KindLocal})

	events, err := h.Viewer().Subscribe(ctx, pumpChat)
	if err != nil {
		return fmt.Errorf("cannot receive nearby chat: %w", err)
	}
	h.Identity().LookupID(ctx, h.Viewer(), h.Logf)

	for data := range events {
		if msg, ok := p.convert(data); ok {
			h.AddMessage(chat.LocalSessionID, msg)
		}
	}
	return ctx.Err()
}

func (p *Provider) convert(data llsd.Map) (chat.Message, bool) {
	text := llsd.String(data, "message")
	chatType := llsd.Int(data, "chat_type")
	switch {
	case text == "":
		return chat.Message{}, false
	case chatType == chatTypeStart || chatType == chatTypeStop:
		return chat.Message{}, false // typing indicators
	case chatType == chatTypeDirect && strings.HasPrefix(text, "@"):
		return chat.Message{}, false // RLV commands from llRegionSayTo
	}

	id := p.host.Identity()
	fromID := llsd.String(data, "from_id")
	from := llsd.String(data, "from")
	isAgent := llsd.Int(data, "source") == sourceAgent
	if isAgent && id.ID() == "" {
		// Without LLAgent.getID, our ID is learned from the echo of
		// something we sent.
		if p.sent.Match(text) {
			id.SetID(fromID)
		} else {
			id.LookupIDAsync(p.host.Viewer(), p.host.Logf)
		}
	}
	self := isAgent && fromID != "" && fromID == id.ID()
	if self {
		id.SetName(from) // lets other providers recognise our messages
	}

	msg := chat.Message{
		Author:   from,
		AuthorID: fromID,
		Text:     text,
		Time:     time.Now(), // the viewer's "time" is seconds since viewer start
		Self:     self,
		System:   !isAgent,
	}
	if rest, ok := strings.CutPrefix(text, "/me"); ok && (rest == "" || rest[0] == ' ' || rest[0] == '\'') {
		msg.Text = strings.TrimPrefix(rest, " ")
		msg.Emote = true
	}
	if msg.Author == "" {
		msg.Author = "Second Life"
	}
	return msg, true
}

// Send sends nearby chat, spaced out so the viewer's throttle doesn't drop
// it. "/42 text" goes to channel 42, as in the viewer's chat bar.
func (p *Provider) Send(ctx context.Context, sessionID, text string) error {
	if sessionID != chat.LocalSessionID {
		return fmt.Errorf("unknown session %q", sessionID)
	}
	if wait := time.Until(p.lastSend.Add(SendInterval)); wait > 0 {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	id := p.host.Identity()
	if id.ID() == "" {
		// Requests are handled in order, so the ID arrives before the echo.
		id.LookupID(ctx, p.host.Viewer(), p.host.Logf)
		p.sent.Add(text)
	}
	err := p.host.Viewer().Post(apiChatBar, llsd.Map{"op": "sendChat", "message": text})
	p.lastSend = time.Now()
	return err
}
