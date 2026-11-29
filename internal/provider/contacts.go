package provider

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"sl-leap-chat-tui/internal/chat"
	"sl-leap-chat-tui/internal/llsd"
)

// Contacts is implemented by providers that can list people and groups and
// start new conversations with them. The bridge uses the first running
// provider that implements it.
type Contacts interface {
	// Contacts lists who a new conversation can be started with.
	Contacts(ctx context.Context) ([]chat.Contact, error)

	// StartChat opens a conversation in the viewer. It returns the session
	// ID the conversation will have, or "" if that isn't known in advance;
	// the session itself is reported through Host.OpenSession as usual.
	StartChat(ctx context.Context, c chat.Contact) (sessionID string, err error)
}

const contactsTimeout = 5 * time.Second

// Groups lists the agent's groups with LLAgent.getGroups.
func Groups(ctx context.Context, v Viewer) ([]chat.Contact, error) {
	rctx, cancel := context.WithTimeout(ctx, contactsTimeout)
	defer cancel()
	reply, err := v.Request(rctx, "LLAgent", llsd.Map{"op": "getGroups"})
	if err != nil {
		return nil, err
	}
	list, _ := reply["groups"].([]any)
	var out []chat.Contact
	for _, g := range list {
		if m, ok := g.(llsd.Map); ok && llsd.String(m, "id") != "" {
			out = append(out, chat.Contact{Kind: chat.ContactGroup, ID: llsd.String(m, "id"), Name: llsd.String(m, "name")})
		}
	}
	return out, nil
}

// Nearby lists avatars near the agent with LLAgent.getNearbyAvatarsList.
// The viewer reports their login names ("alice.resident").
func Nearby(ctx context.Context, v Viewer) ([]chat.Contact, error) {
	rctx, cancel := context.WithTimeout(ctx, contactsTimeout)
	defer cancel()
	reply, err := v.Request(rctx, "LLAgent", llsd.Map{"op": "getNearbyAvatarsList"})
	if err != nil {
		return nil, err
	}
	list, _ := reply["result"].([]any)
	var out []chat.Contact
	for _, a := range list {
		if m, ok := a.(llsd.Map); ok && llsd.String(m, "id") != "" {
			out = append(out, chat.Contact{Kind: chat.ContactNearby, ID: llsd.String(m, "id"), Name: llsd.String(m, "name")})
		}
	}
	return out, nil
}

// StartGroupChat opens a group's chat with GroupChat.startGroupChat.
func StartGroupChat(ctx context.Context, v Viewer, groupID string) error {
	id, err := llsd.ParseUUID(groupID)
	if err != nil {
		return err
	}
	rctx, cancel := context.WithTimeout(ctx, contactsTimeout)
	defer cancel()
	_, err = v.Request(rctx, "GroupChat", llsd.Map{"op": "startGroupChat", "group_id": id})
	return err
}

// StartIMByLink opens a one-to-one IM the way clicking a
// secondlife:///app/agent/<id>/im link does, through LLCommandDispatcher.
// That operation never replies, so success can't be confirmed here.
func StartIMByLink(v Viewer, avatarID string) error {
	if _, err := llsd.ParseUUID(avatarID); err != nil {
		return err
	}
	return v.Post("LLCommandDispatcher", llsd.Map{
		"op": "dispatch", "cmd": "agent", "params": []any{avatarID, "im"},
	})
}

// MergeContacts combines contact lists, dropping nearby people who are
// also friends, and sorts them: friends (online first), groups, nearby.
func MergeContacts(lists ...[]chat.Contact) []chat.Contact {
	friends := map[string]bool{}
	var all []chat.Contact
	for _, l := range lists {
		for _, c := range l {
			if c.Kind == chat.ContactFriend {
				friends[c.ID] = true
			}
			all = append(all, c)
		}
	}
	out := all[:0]
	for _, c := range all {
		if c.Kind == chat.ContactNearby && friends[c.ID] {
			continue
		}
		out = append(out, c)
	}
	rank := map[chat.ContactKind]int{chat.ContactFriend: 0, chat.ContactGroup: 1, chat.ContactNearby: 2}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if rank[a.Kind] != rank[b.Kind] {
			return rank[a.Kind] < rank[b.Kind]
		}
		if a.Online != b.Online {
			return a.Online
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	return out
}

// ErrNoContact is returned by StartChat for kinds a provider can't start.
func ErrNoContact(c chat.Contact) error {
	return fmt.Errorf("can't start a conversation with %s %q here", c.Kind, c.Name)
}
