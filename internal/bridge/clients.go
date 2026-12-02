package bridge

// TUI clients: the snapshot on attach, their requests, and replies.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"time"

	"sl-leap-chat-tui/internal/chat"
	"sl-leap-chat-tui/internal/ipc"
	"sl-leap-chat-tui/internal/provider"
)

type client struct {
	conn net.Conn
	out  chan ipc.Frame
}

// contactsProvider returns the first running provider that can list
// contacts and start conversations.
func (b *Bridge) contactsProvider() provider.Contacts {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, r := range b.runs {
		if c, ok := r.p.(provider.Contacts); ok {
			return c
		}
	}
	return nil
}

// handleContacts answers a TUI's contacts or start_chat request. It runs
// on its own goroutine, as both talk to the viewer.
func (b *Bridge) handleContacts(ctx context.Context, c *client, f ipc.Frame) {
	answer := ipc.Frame{Type: ipc.TypeContacts}
	if f.Type == ipc.TypeStartChat {
		answer.Type = ipc.TypeChatStarted
	}
	cp := b.contactsProvider()
	switch {
	case cp == nil:
		answer.Error = "starting conversations isn't available with this viewer"
	case f.Type == ipc.TypeContacts:
		list, err := cp.Contacts(ctx)
		answer.Contacts = list
		if err != nil {
			answer.Error = err.Error()
		}
	case f.Contact == nil:
		answer.Error = "no contact given"
	default:
		sid, err := cp.StartChat(ctx, *f.Contact)
		answer.SessionID = sid
		if err != nil {
			answer.Error = err.Error()
			b.log.Printf("starting a conversation with %q failed: %v", f.Contact.Name, err)
		}
	}
	b.replyFrame(c, answer)
}

func (b *Bridge) acceptLoop(ctx context.Context, ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() == nil && !errors.Is(err, net.ErrClosed) {
				b.log.Printf("accept: %v", err)
			}
			return
		}
		go b.serveClient(ctx, conn)
	}
}

func (b *Bridge) serveClient(ctx context.Context, conn net.Conn) {
	c := &client{conn: conn, out: make(chan ipc.Frame, 4096)}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()

	// Take the snapshot and register the client atomically, so no live
	// frame is missed or duplicated. The snapshot (which holds whole
	// histories) is written first, then live frames queued meanwhile.
	// The client says first whether it attaches or only asks who this is.
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 64<<10), ipc.MaxFrame)
	var first ipc.Frame
	if !sc.Scan() || json.Unmarshal(sc.Bytes(), &first) != nil {
		conn.Close()
		return
	}
	conn.SetReadDeadline(time.Time{})
	if first.Type == ipc.TypeProbe {
		json.NewEncoder(conn).Encode(b.hello())
		conn.Close()
		return
	}
	if first.Type != ipc.TypeAttach {
		conn.Close()
		return
	}

	b.mu.Lock()
	snapshot := []ipc.Frame{
		b.helloLocked(),
		{Type: ipc.TypeReset},
		{Type: ipc.TypeProviders, Providers: b.providersLocked()},
	}
	for _, s := range b.sessions {
		snapshot = append(snapshot, ipc.Frame{Type: ipc.TypeSessionOpened, Session: &s})
		if h := b.history[s.ID]; len(h) > 0 {
			snapshot = append(snapshot, ipc.Frame{Type: ipc.TypeHistory, SessionID: s.ID, Messages: append([]chat.Message{}, h...)})
		}
	}
	b.clients[c] = struct{}{}
	n := len(b.sessions)
	b.mu.Unlock()
	b.log.Printf("TUI connected (%d open conversations)", n)

	go b.writeClient(c, snapshot)
	b.readClient(ctx, c, sc)
	b.log.Printf("TUI disconnected")

	b.mu.Lock()
	delete(b.clients, c)
	close(c.out)
	b.mu.Unlock()
	conn.Close()
}

func (b *Bridge) writeClient(c *client, snapshot []ipc.Frame) {
	enc := json.NewEncoder(c.conn)
	for _, f := range snapshot {
		c.conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
		if err := enc.Encode(f); err != nil {
			c.conn.Close()
			for range c.out {
			}
			return
		}
	}
	for f := range c.out {
		c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if err := enc.Encode(f); err != nil {
			c.conn.Close()
			for range c.out { // drain until serveClient closes the channel
			}
			return
		}
	}
}

func (b *Bridge) hello() ipc.Frame {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.helloLocked()
}

func (b *Bridge) helloLocked() ipc.Frame {
	return ipc.Frame{Type: ipc.TypeHello, Version: ipc.Version, Account: b.account, DisplayName: b.display,
		AgentID: b.identity.ID()}
}

func (b *Bridge) readClient(ctx context.Context, c *client, sc *bufio.Scanner) {
	for sc.Scan() {
		var f ipc.Frame
		if err := json.Unmarshal(sc.Bytes(), &f); err != nil {
			continue
		}
		if f.Type == ipc.TypeContacts || f.Type == ipc.TypeStartChat {
			go b.handleContacts(ctx, c, f)
			continue
		}
		if f.Type != ipc.TypeSend {
			continue
		}
		text := strings.TrimSpace(f.Text)
		if text == "" {
			continue
		}
		b.mu.Lock()
		r := b.owner[f.SessionID]
		b.mu.Unlock()
		if r == nil {
			b.replyError(c, f.SessionID, "this conversation is no longer open in the viewer")
			continue
		}
		select {
		case r.outbox <- outgoing{sessionID: f.SessionID, text: text, from: c}:
		default:
			b.replyError(c, f.SessionID, "too many messages queued; slow down")
		}
	}
}

func (b *Bridge) replyError(c *client, sessionID, msg string) {
	b.replyFrame(c, ipc.Frame{Type: ipc.TypeError, SessionID: sessionID, Error: msg})
}

// replyFrame sends f to one client, if it's still connected.
func (b *Bridge) replyFrame(c *client, f ipc.Frame) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.clients[c]; !ok {
		return
	}
	select {
	case c.out <- f:
	default:
	}
}
