// Package ipc is the local protocol between the bridge (running inside the
// viewer as a LEAP plugin) and the TUI (running in a terminal).
//
// It is newline-delimited JSON over a Unix socket: one Frame per line.
//
// Bridge → TUI, on connect: hello, reset, providers, then session_opened and
// history (everything the bridge holds for it) for each open session. After
// that: live session_opened, session_closed, message, history, error and
// providers frames. Clients ignore frame types they don't know.
//
// A client's first frame is attach (become a TUI client) or probe (just
// ask which account this is: answered by hello, then the bridge closes the
// connection).
//
// TUI → bridge: send, contacts (list who a conversation can be started
// with; answered by a contacts frame) and start_chat (answered by
// chat_started).
package ipc

import (
	"sl-leap-chat-tui/internal/chat"
)

// Version is bumped on incompatible protocol changes.
const Version = 2

// Frame types.
const (
	TypeHello         = "hello"
	TypeReset         = "reset"
	TypeSessionOpened = "session_opened"
	TypeSessionClosed = "session_closed"
	TypeMessage       = "message"
	TypeError         = "error"
	TypeProviders     = "providers"
	TypeHistory       = "history"
	TypeContacts      = "contacts"
	TypeStartChat     = "start_chat"
	TypeChatStarted   = "chat_started"
	TypeSend          = "send"
	TypeAttach        = "attach"
	TypeProbe         = "probe"
)

// Frame is one protocol message. Which fields are set depends on Type.
type Frame struct {
	Type      string         `json:"type"`
	Version   int            `json:"version,omitempty"`
	Session   *chat.Session  `json:"session,omitempty"`
	SessionID string         `json:"session_id,omitempty"`
	Message   *chat.Message  `json:"message,omitempty"`
	Backlog   bool           `json:"backlog,omitempty"`
	Text      string         `json:"text,omitempty"`
	Error     string         `json:"error,omitempty"`
	Providers []string       `json:"providers,omitempty"`
	Messages  []chat.Message `json:"messages,omitempty"`
	Contacts  []chat.Contact `json:"contacts,omitempty"`
	Contact   *chat.Contact  `json:"contact,omitempty"`

	// hello: the logged-in account, e.g. "Alice Resident", if known.
	Account     string `json:"account,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
}

// MaxFrame is the longest line either side will accept. A history frame
// carries a conversation's whole transcript.
const MaxFrame = 64 << 20
