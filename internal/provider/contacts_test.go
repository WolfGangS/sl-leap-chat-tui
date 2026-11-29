package provider

import (
	"testing"

	"sl-leap-chat-tui/internal/chat"
)

func TestMergeContacts(t *testing.T) {
	got := MergeContacts(
		[]chat.Contact{{Kind: chat.ContactFriend, ID: "1", Name: "zed"}, {Kind: chat.ContactFriend, ID: "2", Name: "Amy", Online: false}, {Kind: chat.ContactFriend, ID: "3", Name: "bob", Online: true}},
		[]chat.Contact{{Kind: chat.ContactGroup, ID: "g", Name: "Group"}},
		[]chat.Contact{{Kind: chat.ContactNearby, ID: "3", Name: "bob.resident"}, {Kind: chat.ContactNearby, ID: "9", Name: "stranger"}},
	)
	var ids []string
	for _, c := range got {
		ids = append(ids, c.ID)
	}
	// Friends (online first, then by name), groups, nearby; bob isn't
	// listed twice.
	want := []string{"3", "2", "1", "g", "9"}
	if len(ids) != len(want) {
		t.Fatalf("got %v, want %v", ids, want)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("got %v, want %v", ids, want)
		}
	}
}
