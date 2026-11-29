// Package chat holds the core chat data types and the events a backend
// (the viewer bridge, or the offline demo) sends to the UI.
package chat

import "time"

// Kind is the type of a chat session.
type Kind string

const (
	KindLocal      Kind = "local"      // nearby chat
	KindIM         Kind = "im"         // one-to-one instant message
	KindGroup      Kind = "group"      // group chat
	KindConference Kind = "conference" // ad-hoc multi-person IM
)

// LocalSessionID is the session ID used for nearby (local) chat.
const LocalSessionID = "local"

// Session identifies one open conversation.
type Session struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind Kind   `json:"kind"`
}

// Message is a single chat line.
type Message struct {
	Author   string    `json:"author"`
	AuthorID string    `json:"author_id,omitempty"`
	Text     string    `json:"text"`
	Time     time.Time `json:"time"`
	Self     bool      `json:"self,omitempty"`   // sent by the logged-in user
	Emote    bool      `json:"emote,omitempty"`  // "/me" action; Text excludes the "/me"
	System   bool      `json:"system,omitempty"` // from the viewer/region/an object, not a person
}

// Tab is one conversation as shown in the UI.
type Tab struct {
	Session
	Messages []Message
	Unread   int
	Hidden   int // the oldest Messages not shown yet (revealed by scrolling up)
}

// Group is a collapsible set of tabs. A group with an empty Name is
// "ungrouped": its tabs are shown at the top level with no header.
type Group struct {
	Name      string
	Collapsed bool
	Tabs      []*Tab
}

// Unread returns the total unread count across the group's tabs.
func (g *Group) Unread() int {
	n := 0
	for _, t := range g.Tabs {
		n += t.Unread
	}
	return n
}

// ---- events from a backend to the UI ----

// Reset tells the UI to drop all sessions; it is followed by SessionOpened
// (and backlog MessageReceived) events describing the current state.
type Reset struct{}

// SessionOpened reports a conversation that is open in the viewer.
type SessionOpened struct{ Session Session }

// SessionClosed reports a conversation that was closed in the viewer.
type SessionClosed struct{ ID string }

// MessageReceived delivers a message for a session. Backlog messages are
// history replayed on (re)connect and do not count as unread.
type MessageReceived struct {
	SessionID string
	Message   Message
	Backlog   bool
}

// Providers reports which modules the bridge is using to talk to the
// viewer (e.g. "localchat", "imapi", "uiscrape"), for display.
type Providers struct{ Names []string }

// HistoryLoaded delivers a session's earlier messages, oldest first. They
// go before the messages the session already has.
type HistoryLoaded struct {
	SessionID string
	Messages  []Message
}

// ContactKind is who a new conversation can be started with.
type ContactKind string

const (
	ContactFriend ContactKind = "friend"
	ContactGroup  ContactKind = "group"
	ContactNearby ContactKind = "nearby"
)

// Contact is someone (or a group) a conversation can be started with.
type Contact struct {
	Kind   ContactKind `json:"kind"`
	ID     string      `json:"id"`
	Name   string      `json:"name"`
	Online bool        `json:"online,omitempty"`
}

// Contacts answers a request for the contact list.
type Contacts struct {
	List []Contact
	Err  string
}

// ChatStarted answers a request to start a conversation. SessionID is the
// new conversation's session, if known.
type ChatStarted struct {
	SessionID string
	Err       string
}

// Status reports the backend's connection state for display.
type Status struct {
	Connected bool
	Detail    string
}
