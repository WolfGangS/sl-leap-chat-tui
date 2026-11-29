// Package provider defines the interface between the bridge and the modules
// that supply conversations from the viewer.
//
// The bridge owns the LEAP connection, the TUI clients and the session
// history. A Provider owns one kind of conversation: it watches the viewer
// for sessions and messages (reporting them through Host) and sends what the
// user types (Send).
//
// Providers are arranged in slots (see bridge.Config): each slot lists
// alternatives in order of preference, and the bridge runs the first one
// whose Probe succeeds. That is how a module for a viewer with a proper IM
// API can take precedence over UI scraping on viewers that have it.
package provider

import (
	"context"
	"errors"

	"sl-leap-chat-tui/internal/chat"
	"sl-leap-chat-tui/internal/llsd"
)

// ErrUnsupported is returned (wrapped) by Probe when the viewer lacks an API
// the provider needs.
var ErrUnsupported = errors.New("not supported by this viewer")

// Provider is one source of conversations.
type Provider interface {
	// Name identifies the provider in logs.
	Name() string

	// Probe reports whether the viewer supports this provider. It returns
	// nil if so, or an error wrapping ErrUnsupported explaining what is
	// missing.
	Probe(ctx context.Context, v Viewer) error

	// Run watches the viewer and reports sessions and messages through h
	// until ctx is cancelled. It is only called after a successful Probe.
	Run(ctx context.Context, h Host) error

	// Send delivers text to one of this provider's sessions. The bridge
	// calls it from one goroutine per provider, one message at a time, so it
	// may block (for pacing, or to drive the viewer UI). The returned error
	// is shown to the user.
	Send(ctx context.Context, sessionID, text string) error
}

// Viewer is the LEAP connection as seen by providers.
type Viewer interface {
	// Request posts data to an API pump (filling in "reply" and "reqid")
	// and waits for the reply. A reply carrying "error" is returned as an
	// error.
	Request(ctx context.Context, pump string, data llsd.Map) (llsd.Map, error)

	// Post sends data to a pump without waiting for a reply.
	Post(pump string, data llsd.Map) error

	// Subscribe asks the viewer to forward every event posted on pump, and
	// returns a channel carrying them until ctx is cancelled.
	Subscribe(ctx context.Context, pump string) (<-chan llsd.Map, error)

	// HasOp reports whether the viewer's API named api has operation op.
	HasOp(ctx context.Context, api, op string) (bool, error)
}

// Host is what the bridge offers a running provider.
type Host interface {
	Viewer() Viewer
	Identity() *Identity

	// OpenSession reports a conversation that is open in the viewer.
	// Session IDs must be unique across providers, so providers prefix
	// them. Re-opening an open session updates its name/kind.
	OpenSession(s chat.Session)

	// CloseSession reports that a conversation was closed in the viewer.
	CloseSession(id string)

	// AddMessage delivers a new message for an open session.
	AddMessage(sessionID string, m chat.Message)

	// AddHistory delivers a session's earlier messages, oldest first, in one
	// batch. They go before everything the session already has and don't
	// count as unread.
	AddHistory(sessionID string, msgs []chat.Message)

	// Logf writes to the bridge log (the viewer's log file).
	Logf(format string, args ...any)
}
