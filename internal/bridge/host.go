package bridge

// What running providers report through, and passing it on to TUIs.

import (
	"sl-leap-chat-tui/internal/chat"
	"sl-leap-chat-tui/internal/ipc"
	"sl-leap-chat-tui/internal/provider"
)

// host is the provider.Host given to one running provider.
type host struct {
	b *Bridge
	r *running
}

func (h *host) Viewer() provider.Viewer { return h.b.viewer }

func (h *host) Identity() *provider.Identity { return &h.b.identity }

func (h *host) Logf(f string, a ...any) { h.b.log.Printf(h.r.p.Name()+": "+f, a...) }

func (h *host) OpenSession(s chat.Session) {
	b := h.b
	b.mu.Lock()
	defer b.mu.Unlock()
	if o := b.owner[s.ID]; o != nil && o != h.r {
		return // another provider's session
	}
	b.owner[s.ID] = h.r
	for i, existing := range b.sessions {
		if existing.ID == s.ID {
			if existing == s {
				return
			}
			b.sessions[i] = s
			b.broadcastLocked(ipc.Frame{Type: ipc.TypeSessionOpened, Session: &s})
			return
		}
	}
	b.sessions = append(b.sessions, s)
	b.broadcastLocked(ipc.Frame{Type: ipc.TypeSessionOpened, Session: &s})
}

func (h *host) CloseSession(id string) {
	b := h.b
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.owner[id] != h.r {
		return
	}
	delete(b.owner, id)
	delete(b.history, id)
	for i, s := range b.sessions {
		if s.ID == id {
			b.sessions = append(b.sessions[:i], b.sessions[i+1:]...)
			break
		}
	}
	b.broadcastLocked(ipc.Frame{Type: ipc.TypeSessionClosed, SessionID: id})
}

func (h *host) AddMessage(sessionID string, msg chat.Message) {
	b := h.b
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.owner[sessionID] != h.r {
		return // not open, or not ours
	}
	b.history[sessionID] = b.trimLocked(append(b.history[sessionID], msg))
	b.broadcastLocked(ipc.Frame{Type: ipc.TypeMessage, SessionID: sessionID, Message: &msg})
}

func (h *host) AddHistory(sessionID string, msgs []chat.Message) {
	b := h.b
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.owner[sessionID] != h.r || len(msgs) == 0 {
		return
	}
	b.history[sessionID] = b.trimLocked(append(append([]chat.Message{}, msgs...), b.history[sessionID]...))
	b.broadcastLocked(ipc.Frame{Type: ipc.TypeHistory, SessionID: sessionID, Messages: msgs})
}

// trimLocked applies Config.HistoryLimit, dropping the oldest messages.
func (b *Bridge) trimLocked(h []chat.Message) []chat.Message {
	if over := len(h) - b.cfg.HistoryLimit; b.cfg.HistoryLimit > 0 && over > 0 {
		return append(h[:0:0], h[over:]...)
	}
	return h
}

// broadcastLocked queues f for every client. Clients that can't keep up are
// disconnected; they get a full snapshot when they reconnect.
func (b *Bridge) broadcastLocked(f ipc.Frame) {
	for c := range b.clients {
		select {
		case c.out <- f:
		default:
			b.log.Printf("TUI client too slow; disconnecting it")
			c.conn.Close()
		}
	}
}
