package tui

import (
	"testing"

	"sl-leap-chat-tui/internal/chat"
)

// testSessions gives: Top, [DIRECT] a1 a2, [GROUPS] b1
var testSessions = []chat.Session{
	{ID: "top", Name: "Top", Kind: chat.KindLocal},
	{ID: "a1", Name: "a1", Kind: chat.KindIM},
	{ID: "a2", Name: "a2", Kind: chat.KindIM},
	{ID: "b1", Name: "b1", Kind: chat.KindGroup},
}

func testSidebar(h int) sidebar {
	s := newSidebar()
	s.setSize(20, h)
	for _, sess := range testSessions {
		s.addTab(sess)
	}
	return s
}

func TestSidebarGroupsByKindAndHidesEmpty(t *testing.T) {
	s := testSidebar(10)
	// Top, [Direct], a1, a2, [Groups], b1 — no Conferences header.
	if got := len(s.rows()); got != 6 {
		t.Fatalf("rows = %d, want 6", got)
	}
	if s.active.ID != "top" {
		t.Fatalf("first added tab should be active, got %q", s.active.ID)
	}
}

func TestSidebarMoveActivatesTabsNotHeaders(t *testing.T) {
	s := testSidebar(10)
	if s.move(1) { // onto header [Direct]
		t.Fatal("moving onto a header should not change the active tab")
	}
	if !s.move(1) || s.active.ID != "a1" {
		t.Fatalf("active = %q, want a1", s.active.ID)
	}
}

func TestSidebarCollapseParksOnHeader(t *testing.T) {
	s := testSidebar(10)
	s.move(3) // a2
	s.collapse()
	g := s.groups[groupIndex(chat.KindIM)]
	if !g.Collapsed {
		t.Fatal("Direct should be collapsed")
	}
	if r := s.rows()[s.cursor]; !r.isHeader() || s.groups[r.group] != g {
		t.Fatalf("cursor should be on the Direct header, got %+v", r)
	}
	s.toggle()
	if g.Collapsed {
		t.Fatal("toggle should re-expand Direct")
	}
}

func TestSidebarRemoveActiveSelectsNeighbour(t *testing.T) {
	s := testSidebar(10)
	s.move(2) // a1
	s.removeTab("a1")
	if s.active == nil || s.active.ID != "a2" {
		t.Fatalf("active = %v, want a2", s.active)
	}
	if s.tabAt(s.rows()[s.cursor]) != s.active {
		t.Fatal("cursor should follow the new active tab")
	}
	s.removeTab("a2")
	if got := len(s.rows()); got != 3 { // Top, [Groups], b1
		t.Fatalf("empty Direct group should be hidden; rows = %d", got)
	}
}

func TestSidebarCursorStaysOnTabWhenRowsInsertedAbove(t *testing.T) {
	s := testSidebar(10)
	s.move(5) // b1
	s.addTab(chat.Session{ID: "a3", Name: "a3", Kind: chat.KindIM})
	if s.tabAt(s.rows()[s.cursor]).ID != "b1" {
		t.Fatal("cursor should stay on b1 after a tab is added above it")
	}
}

func TestSidebarResetRestoresActive(t *testing.T) {
	s := testSidebar(10)
	s.move(3) // a2
	s.reset()
	for _, sess := range testSessions {
		s.addTab(sess)
	}
	if s.active.ID != "a2" {
		t.Fatalf("active after reset = %q, want a2", s.active.ID)
	}
}

func TestSidebarScrollsToCursor(t *testing.T) {
	s := testSidebar(2)
	s.end()
	if s.offset != len(s.rows())-2 {
		t.Fatalf("offset = %d, want %d", s.offset, len(s.rows())-2)
	}
}

func TestCursorNeverHiddenByHint(t *testing.T) {
	s := newSidebar()
	s.setSize(20, 5)
	for i := range 20 {
		s.addTab(chat.Session{ID: string(rune('a' + i)), Name: "t", Kind: chat.KindGroup})
	}
	for i := range 40 {
		delta := 1
		if i >= 20 {
			delta = -1
		}
		s.move(delta)
		visible := false
		for _, l := range s.lines(s.rows()) {
			if l.hint == 0 && l.row == s.cursor {
				visible = true
			}
		}
		if !visible {
			t.Fatalf("step %d: cursor %d not visible (offset %d)", i, s.cursor, s.offset)
		}
	}
}
