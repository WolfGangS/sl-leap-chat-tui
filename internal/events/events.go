// Package events is the TUI's event system: what happens in the accounts the
// TUI is connected to, published on a Bus for modules to subscribe to (for
// example a module that forwards chat to a Discord or Telegram bot).
//
// Events are only published by the TUI (not by the bridge), and only for
// live activity: history loaded when a conversation opens or the TUI
// (re)connects does not produce events.
package events

import (
	"encoding/json"
	"time"

	"sl-leap-chat-tui/internal/chat"
)

// NullKey is Second Life's null UUID.
const NullKey = "00000000-0000-0000-0000-000000000000"

// Event is anything published on the Bus. Subscribers switch on the
// concrete type (currently only Message).
type Event interface{ event() }

// ChatType is the kind of conversation a message belongs to.
type ChatType string

const (
	ChatLocal      ChatType = "local"
	ChatIM         ChatType = "im"
	ChatGroup      ChatType = "group"
	ChatConference ChatType = "conference" // ad-hoc multi-person IM
)

// Party is a sender or recipient. Either field can be empty when the viewer
// doesn't say (the uiscrape interface, or a viewer that can't report the
// logged-in avatar's ID).
type Party struct {
	UUID string `json:"uuid"`
	Name string `json:"name"`
}

// Account identifies which logged-in account (of the ones the TUI is
// connected to) an event belongs to.
type Account struct {
	ID   string `json:"id"`             // the TUI's ID for the bridge (its socket path)
	UUID string `json:"uuid"`           // the avatar's UUID, if known
	Name string `json:"name"`           // e.g. "Alice Resident", if known
	Demo bool   `json:"demo,omitempty"` // a made-up account (sl-leap-chat-tui demo)
}

// Message is a new chat message, received or sent by the account.
//
// From is the sender. To is who it was addressed to:
//   - local: nobody in particular, {UUID: NullKey, Name: ""}
//   - im: the other person, or the account itself for incoming messages
//   - group: the group
//   - conference: the conference session
type Message struct {
	Account   Account   `json:"account"`
	Type      ChatType  `json:"type"`
	SessionID string    `json:"session_id"` // the TUI's session ID
	From      Party     `json:"from"`
	To        Party     `json:"to"`
	Message   string    `json:"message"`
	Time      time.Time `json:"time"`
	Self      bool      `json:"self,omitempty"`   // sent by the account
	Emote     bool      `json:"emote,omitempty"`  // "/me"; Message excludes the "/me"
	System    bool      `json:"system,omitempty"` // from the viewer, region or an object
}

func (Message) event() {}

// MarshalJSON encodes the message with "event": "message", so a stream of
// different events can be told apart.
func (m Message) MarshalJSON() ([]byte, error) {
	type plain Message // without this method
	return json.Marshal(struct {
		Event string `json:"event"`
		plain
	}{"message", plain(m)})
}

// chatType maps a session kind to its event type.
func chatType(k chat.Kind) ChatType {
	switch k {
	case chat.KindIM:
		return ChatIM
	case chat.KindGroup:
		return ChatGroup
	case chat.KindConference:
		return ChatConference
	}
	return ChatLocal
}
