package provider

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"sl-leap-chat-tui/internal/llsd"
)

// Identity is what the bridge knows about the logged-in avatar. Providers
// share it: whichever learns the ID or name first fills it in.
type Identity struct {
	mu   sync.Mutex
	id   string
	name string

	noGetID    atomic.Bool
	refreshing atomic.Bool
}

// ID returns the avatar's UUID as a string, or "" if not known yet.
func (i *Identity) ID() string {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.id
}

// Name returns the avatar's name as the viewer shows it in chat, or "".
func (i *Identity) Name() string {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.name
}

// SetID records the avatar's UUID if it isn't known yet.
func (i *Identity) SetID(id string) {
	if id == "" || id == (llsd.UUID{}).String() {
		return
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.id == "" {
		i.id = id
	}
}

// SetName records the avatar's chat name if it isn't known yet.
func (i *Identity) SetName(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.name == "" {
		i.name = name
	}
}

// LookupID asks the viewer for the avatar's ID with LLAgent.getID. That
// operation only exists in viewers from 2025 on; if it's missing (error
// reply) or unanswered it isn't asked again, and providers fall back to
// learning the ID from the echo of a message they sent. Before login the
// viewer answers with the null UUID, which is ignored.
func (i *Identity) LookupID(ctx context.Context, v Viewer, logf func(string, ...any)) {
	if i.noGetID.Load() || i.ID() != "" {
		return
	}
	rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	reply, err := v.Request(rctx, "LLAgent", llsd.Map{"op": "getID"})
	if err != nil {
		if ctx.Err() == nil {
			i.noGetID.Store(true)
			logf("LLAgent.getID unavailable (%v); recognising own messages by their echo instead", err)
		}
		return
	}
	if id, ok := reply["id"].(llsd.UUID); ok {
		i.SetID(id.String())
	}
}

// LookupIDAsync runs LookupID in the background unless one is in flight.
func (i *Identity) LookupIDAsync(v Viewer, logf func(string, ...any)) {
	if i.noGetID.Load() || !i.refreshing.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer i.refreshing.Store(false)
		i.LookupID(context.Background(), v, logf)
	}()
}
