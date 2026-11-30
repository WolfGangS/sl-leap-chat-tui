package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"sl-leap-chat-tui/internal/chat"
)

// Sidebar content line n is drawn at screen row n+1 (below the top border).
func TestClickTabActivatesAndFocusesInput(t *testing.T) {
	m := sizedModel(t, nil)
	m.setFocus(focusSidebar)
	m = click(t, m, 5, m.top()+1+3) // Top, [Direct], a1, a2 -> a2
	if m.sidebar.active.ID != "a2" {
		t.Fatalf("active = %q, want a2", m.sidebar.active.ID)
	}
	if m.focus != focusInput {
		t.Fatal("clicking a tab should focus the input")
	}
}

func TestClickHeaderToggles(t *testing.T) {
	m := sizedModel(t, nil)
	g := m.sidebar.groups[groupIndex(chat.KindIM)]
	m = click(t, m, 5, m.top()+1+1) // [Direct]
	if !g.Collapsed {
		t.Fatal("clicking the header should collapse it")
	}
	m = click(t, m, 5, m.top()+1+1)
	if g.Collapsed {
		t.Fatal("clicking the header again should expand it")
	}
}

func TestClickChatAndEmptySidebarFocus(t *testing.T) {
	m := sizedModel(t, nil)
	m.setFocus(focusSidebar)
	m = click(t, m, sidebarWidth+5, 5)
	if m.focus != focusInput {
		t.Fatal("clicking the chat pane should focus the input")
	}
	m = click(t, m, 5, 15) // below the last row
	if m.focus != focusSidebar {
		t.Fatal("clicking empty sidebar space should focus the sidebar")
	}
}

func TestSendButton(t *testing.T) {
	var sent []string
	m := sizedModel(t, func(id, text string) error { sent = append(sent, id+":"+text); return nil })
	r := m.sendButtonRect()

	// The clickable area is exactly where the button is drawn.
	row := []rune(strings.Split(ansi.Strip(m.View()), "\n")[r.y])
	if got := string(row[r.x : r.x+r.w]); got != sendLabel {
		t.Fatalf("drawn at the button's rect: %q, want %q", got, sendLabel)
	}

	// With nothing typed, clicking it does nothing.
	m = click(t, m, r.x+1, r.y)
	if len(sent) != 0 {
		t.Fatalf("sent %v with an empty chat bar", sent)
	}

	m.input.SetValue("via button")
	m = click(t, m, r.x+r.w-1, r.y)
	if len(sent) != 1 || sent[0] != "top:via button" || m.input.Value() != "" {
		t.Fatalf("sent = %v, input = %q", sent, m.input.Value())
	}

	// Clicking elsewhere in the chat bar only focuses it.
	m.input.SetValue("not yet")
	m = click(t, m, r.x-3, r.y)
	if len(sent) != 1 || m.focus != focusInput {
		t.Fatalf("sent = %v, focus = %v", sent, m.focus)
	}
}
