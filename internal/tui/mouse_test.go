package tui

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	tea "github.com/charmbracelet/bubbletea"

	"sl-leap-chat-tui/internal/chat"
	"sl-leap-chat-tui/internal/settings"
)

func update(t *testing.T, m Model, msgs ...tea.Msg) Model {
	t.Helper()
	for _, msg := range msgs {
		nm, _ := m.Update(msg)
		m = nm.(Model)
	}
	return m
}

func sizedModel(t *testing.T, send SendFunc) Model {
	t.Helper()
	m := update(t, New(Backend{Send: send}), tea.WindowSizeMsg{Width: 80, Height: 24}, chat.Reset{})
	for _, s := range testSessions {
		m = update(t, m, chat.SessionOpened{Session: s})
	}
	return m
}

func click(t *testing.T, m Model, x, y int) Model {
	t.Helper()
	return update(t, m, tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
}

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

func TestUnreadCountsOnlyLiveMessagesFromOthers(t *testing.T) {
	m := sizedModel(t, nil)
	m = update(t, m,
		chat.MessageReceived{SessionID: "b1", Message: chat.Message{Text: "old"}, Backlog: true},
		chat.MessageReceived{SessionID: "b1", Message: chat.Message{Text: "mine", Self: true}},
		chat.MessageReceived{SessionID: "b1", Message: chat.Message{Text: "new"}},
		chat.MessageReceived{SessionID: "nope", Message: chat.Message{Text: "dropped"}},
	)
	b1 := m.sidebar.tabByID("b1")
	if b1.Unread != 1 || len(b1.Messages) != 3 {
		t.Fatalf("unread = %d, messages = %d; want 1, 3", b1.Unread, len(b1.Messages))
	}
}

func TestSendLeavesEchoToBackendAndKeepsTextOnError(t *testing.T) {
	var sent []string
	fail := false
	m := sizedModel(t, func(id, text string) error {
		if fail {
			return errors.New("offline")
		}
		sent = append(sent, id+":"+text)
		return nil
	})
	m.input.SetValue("hi")
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if len(sent) != 1 || sent[0] != "top:hi" {
		t.Fatalf("sent = %v", sent)
	}
	if len(m.sidebar.active.Messages) != 0 {
		t.Fatal("the UI must not add sent messages itself; the backend echoes them")
	}
	if m.input.Value() != "" {
		t.Fatal("input should clear after a successful send")
	}

	fail = true
	m.input.SetValue("again")
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.input.Value() != "again" {
		t.Fatal("input should be kept when sending fails")
	}
	if msgs := m.sidebar.active.Messages; len(msgs) != 1 || !msgs[0].System {
		t.Fatalf("expected one system error message, got %+v", msgs)
	}
}

func TestSessionClosedRemovesTab(t *testing.T) {
	m := sizedModel(t, nil)
	m = update(t, m, chat.SessionClosed{ID: "top"})
	if m.sidebar.tabByID("top") != nil {
		t.Fatal("tab should be gone")
	}
	if m.sidebar.active == nil || m.sidebar.active.ID != "a1" {
		t.Fatalf("active = %v, want a1", m.sidebar.active)
	}
}

func TestHeaderShowsInterface(t *testing.T) {
	m := sizedModel(t, nil)
	header := func(m Model) string { return strings.Split(ansi.Strip(m.View()), "\n")[m.top()+1] }

	m = update(t, m, chat.Status{Connected: true}, chat.Providers{Names: []string{"localchat", "imapi"}})
	if h := header(m); !strings.Contains(h, "● viewer · imapi") {
		t.Fatalf("header = %q", h)
	}
	m = update(t, m, chat.Providers{Names: []string{"localchat", "uiscrape"}})
	if h := header(m); !strings.Contains(h, "● viewer · scrape") {
		t.Fatalf("header = %q", h)
	}
	m = update(t, m, chat.Providers{Names: []string{"localchat"}})
	if h := header(m); !strings.Contains(h, "● viewer") || strings.Contains(h, "·") {
		t.Fatalf("local-only header = %q", h)
	}
	m = update(t, m, chat.Providers{Names: []string{"localchat", "imapi"}}, chat.Status{Connected: false})
	if h := header(m); !strings.Contains(h, "○ offline") || strings.Contains(h, "imapi") {
		t.Fatalf("offline header = %q", h)
	}
}

func histMsgs(n int) []chat.Message {
	var out []chat.Message
	for i := range n {
		out = append(out, chat.Message{Author: "A", Text: fmt.Sprintf("h%02d", i)})
	}
	return out
}

// visible is what the chat viewport currently shows.
func visible(m Model) string { return ansi.Strip(m.viewport.View()) }

func TestHistoryShowsLastTenThenRevealsOnScrollUp(t *testing.T) {
	m := sizedModel(t, nil) // "top" is active
	m = update(t, m, chat.HistoryLoaded{SessionID: "top", Messages: histMsgs(50)})

	v := visible(m)
	if !strings.Contains(v, "↑ 40 older messages") || !strings.Contains(v, "h40") || strings.Contains(v, "h39") {
		t.Fatalf("initial view should show the last 10 messages and a marker:\n%s", v)
	}

	// Scrolling up at the top reveals 20 more and keeps h40 in view.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyPgUp})
	v = visible(m)
	if !strings.Contains(m.viewport.View(), "h40") || m.sidebar.active.Hidden != 20 {
		t.Fatalf("after one scroll: hidden = %d, view:\n%s", m.sidebar.active.Hidden, v)
	}
	if m.viewport.AtTop() {
		t.Fatal("revealed messages should be above the view, not jump to them")
	}

	// Keep scrolling up (the wheel moves 3 lines): it reaches the start,
	// and the marker goes away.
	for range 40 {
		m = update(t, m, tea.MouseMsg{X: sidebarWidth + 5, Y: 5, Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress})
	}
	if m.sidebar.active.Hidden != 0 || !strings.Contains(visible(m), "h00") || strings.Contains(visible(m), "older messages") {
		t.Fatalf("hidden = %d, view:\n%s", m.sidebar.active.Hidden, visible(m))
	}
}

func TestHistoryDoesNotCountAsUnreadOrRevealByItself(t *testing.T) {
	m := sizedModel(t, nil)
	m = update(t, m, chat.HistoryLoaded{SessionID: "b1", Messages: histMsgs(30)})
	b1 := m.sidebar.tabByID("b1")
	if b1.Unread != 0 || b1.Hidden != 20 {
		t.Fatalf("unread = %d, hidden = %d", b1.Unread, b1.Hidden)
	}
	// Switching to the tab shows the newest 10, at the bottom.
	m.setFocus(focusSidebar)
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("G")})
	if m.sidebar.active != b1 || b1.Hidden != 20 || !strings.Contains(visible(m), "h29") {
		t.Fatalf("hidden = %d, view:\n%s", b1.Hidden, visible(m))
	}
}

func TestTimestampShowsDateWhenOlderThanADay(t *testing.T) {
	now := time.Date(2026, 11, 29, 18, 0, 0, 0, time.Local)
	cases := map[time.Time]string{
		now.Add(-time.Hour):                                "17:00",
		now.Add(-23 * time.Hour):                           "19:00", // yesterday, but within a day
		now.Add(-25 * time.Hour):                           "26/11/28 17:00",
		time.Date(2025, 1, 2, 3, 4, 0, 0, time.Local):      "25/01/02 03:04",
		time.Date(2026, 11, 29, 17, 59, 30, 0, time.Local): "17:59",
		{}: "--:--",
	}
	for in, want := range cases {
		if got := timestamp(in, now); got != want {
			t.Errorf("timestamp(%v) = %q, want %q", in, got, want)
		}
	}

	// And in the rendered chat.
	m := sizedModel(t, nil)
	m.now = func() time.Time { return now }
	m = update(t, m, chat.HistoryLoaded{SessionID: "top", Messages: []chat.Message{
		{Author: "A", Text: "old", Time: time.Date(2025, 6, 7, 8, 9, 0, 0, time.Local)},
		{Author: "A", Text: "new", Time: now.Add(-time.Minute)},
	}})
	v := visible(m)
	if !strings.Contains(v, "25/06/07 08:09 A old") || !strings.Contains(v, "17:59 A new") {
		t.Fatalf("view:\n%s", v)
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

func TestJumpToLatest(t *testing.T) {
	m := sizedModel(t, nil)
	m = update(t, m, chat.HistoryLoaded{SessionID: "top", Messages: histMsgs(60)})
	drawnAt := func(m Model) string {
		r := m.jumpButtonRect()
		row := []rune(strings.Split(ansi.Strip(m.View()), "\n")[r.y])
		return string(row[r.x : r.x+r.w])
	}
	if m.showJump() || strings.Contains(ansi.Strip(m.View()), "Latest") {
		t.Fatal("no button while the newest message is in view")
	}

	// Scroll up until the newest message is out of view.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyPgUp}, tea.KeyMsg{Type: tea.KeyPgUp})
	if !m.showJump() || drawnAt(m) != " ↓ Latest " {
		t.Fatalf("button = %q (shown %v)", drawnAt(m), m.showJump())
	}

	// New messages below are counted, and the view stays put.
	m = update(t, m,
		chat.MessageReceived{SessionID: "top", Message: chat.Message{Text: "n1"}},
		chat.MessageReceived{SessionID: "top", Message: chat.Message{Text: "n2"}})
	if got := drawnAt(m); got != " ↓ 2 new " || m.viewport.AtBottom() {
		t.Fatalf("button = %q, at bottom %v", got, m.viewport.AtBottom())
	}

	// Clicking it goes to the bottom, and it disappears.
	r := m.jumpButtonRect()
	m = click(t, m, r.x+1, r.y)
	if !m.viewport.AtBottom() || m.showJump() || m.newBelow != 0 {
		t.Fatal("clicking the button should go to the newest message")
	}

	// ctrl+pgdown does the same.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyPgUp}, tea.KeyMsg{Type: tea.KeyPgUp})
	if !m.showJump() {
		t.Fatal("should be scrolled up")
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlPgDown})
	if !m.viewport.AtBottom() || m.showJump() {
		t.Fatal("ctrl+pgdown should go to the newest message")
	}

	// Scrolling back down by hand also clears the count.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyPgUp},
		chat.MessageReceived{SessionID: "top", Message: chat.Message{Text: "n3"}})
	for range 10 {
		m = update(t, m, tea.KeyMsg{Type: tea.KeyPgDown})
	}
	if m.newBelow != 0 || m.showJump() {
		t.Fatalf("newBelow = %d after scrolling to the bottom", m.newBelow)
	}
}

func pickerModel(t *testing.T) (Model, *[]chat.Contact, *int) {
	t.Helper()
	var started []chat.Contact
	requests := 0
	m := update(t, New(Backend{
		Send:            func(string, string) error { return nil },
		RequestContacts: func() error { requests++; return nil },
		StartChat:       func(c chat.Contact) error { started = append(started, c); return nil },
	}), tea.WindowSizeMsg{Width: 80, Height: 24}, chat.Reset{})
	for _, s := range testSessions {
		m = update(t, m, chat.SessionOpened{Session: s})
	}
	return m, &started, &requests
}

var testContacts = []chat.Contact{
	{Kind: chat.ContactFriend, ID: "f1", Name: "Alice Resident", Online: true},
	{Kind: chat.ContactFriend, ID: "f2", Name: "Gwen Saltmarsh"},
	{Kind: chat.ContactGroup, ID: "g1", Name: "Builders Guild"},
	{Kind: chat.ContactNearby, ID: "n1", Name: "finn.holloway"},
}

func TestPickerStartsChatAndSelectsIt(t *testing.T) {
	m, started, requests := pickerModel(t)
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlN})
	if !m.picker.open || *requests != 1 || !strings.Contains(ansi.Strip(m.View()), "Loading contacts") {
		t.Fatalf("open = %v, requests = %d", m.picker.open, *requests)
	}
	m = update(t, m, chat.Contacts{List: testContacts})
	v := ansi.Strip(m.View())
	for _, want := range []string{"FRIENDS (2)", "Alice Resident", "GROUPS (1)", "NEARBY (1)", "finn.holloway"} {
		if !strings.Contains(v, want) {
			t.Fatalf("picker lacks %q:\n%s", want, v)
		}
	}

	// Typing filters; enter starts the selection.
	for _, r := range "build" {
		m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	if v := m.picker.visible(); len(v) != 1 || v[0].ID != "g1" {
		t.Fatalf("filtered = %+v", v)
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if len(*started) != 1 || (*started)[0].ID != "g1" {
		t.Fatalf("started = %+v", *started)
	}

	// The answer names a session that opens a moment later: it's selected
	// when it appears.
	m = update(t, m, chat.ChatStarted{SessionID: "grp:new"})
	if m.picker.open || m.focus != focusInput {
		t.Fatal("picker should close and the chat bar get focus")
	}
	m = update(t, m, chat.SessionOpened{Session: chat.Session{ID: "grp:new", Name: "Builders Guild", Kind: chat.KindGroup}})
	if m.sidebar.active == nil || m.sidebar.active.ID != "grp:new" {
		t.Fatalf("active = %v", m.sidebar.active)
	}

	// Starting a chat that's already open selects it straight away.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlN}, chat.Contacts{List: testContacts}, tea.KeyMsg{Type: tea.KeyEnter})
	m = update(t, m, chat.ChatStarted{SessionID: "a2"})
	if m.sidebar.active.ID != "a2" {
		t.Fatalf("active = %v", m.sidebar.active.ID)
	}
}

func TestPickerMouseErrorsAndEscape(t *testing.T) {
	m, started, _ := pickerModel(t)

	// The sidebar's "New chat" line opens it.
	r := m.newChatRect()
	if row := []rune(strings.Split(ansi.Strip(m.View()), "\n")[r.y]); !strings.Contains(string(row[r.x:r.x+r.w]), "New chat") {
		t.Fatalf("New chat not drawn at its rect: %q", string(row))
	}
	m = click(t, m, r.x+2, r.y)
	if !m.picker.open {
		t.Fatal("clicking New chat should open the picker")
	}
	m = update(t, m, chat.Contacts{List: testContacts})

	// Clicking a contact starts it: list line 0 is the FRIENDS header, 4 rows
	// below the chat pane's top, so Gwen is 2 rows further down.
	m = click(t, m, sidebarWidth+6, m.chatRect().y+6)
	if len(*started) != 1 || (*started)[0].ID != "f2" {
		t.Fatalf("started = %+v", *started)
	}

	// A failure is shown and the picker stays open.
	m = update(t, m, chat.ChatStarted{Err: "the viewer said no"})
	if !m.picker.open || !strings.Contains(ansi.Strip(m.View()), "the viewer said no") {
		t.Fatal("error should be shown in the picker")
	}

	m = update(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.picker.open {
		t.Fatal("esc should close the picker")
	}
}

func TestAccountTabs(t *testing.T) {
	var sentA, sentB []string
	m := update(t, NewMulti("Waiting for a logged-in viewer"), tea.WindowSizeMsg{Width: 90, Height: 24})
	if !strings.Contains(ansi.Strip(m.View()), "Waiting for a logged-in viewer") {
		t.Fatalf("no accounts: should be waiting:\n%s", ansi.Strip(m.View()))
	}

	m = update(t, m,
		BridgeAdded{ID: "a", Label: "Alice", Backend: Backend{Send: func(id, s string) error { sentA = append(sentA, s); return nil }}},
		BridgeAdded{ID: "b", Label: "Bob", Backend: Backend{Send: func(id, s string) error { sentB = append(sentB, s); return nil }}},
		FromBridge{"a", chat.SessionOpened{Session: chat.Session{ID: "local", Name: "Local Chat A", Kind: chat.KindLocal}}},
		FromBridge{"b", chat.SessionOpened{Session: chat.Session{ID: "local", Name: "Local Chat B", Kind: chat.KindLocal}}},
		FromBridge{"b", chat.SessionOpened{Session: chat.Session{ID: "im:x", Name: "Xavier", Kind: chat.KindIM}}},
	)
	top := func(m Model) string { return strings.Split(ansi.Strip(m.View()), "\n")[0] }
	if v := ansi.Strip(m.View()); !strings.Contains(top(m), "Alice") || !strings.Contains(top(m), "Bob") || !strings.Contains(v, "Local Chat A") || strings.Contains(v, "Xavier") {
		t.Fatalf("Alice should be on screen with both tabs:\n%s", v)
	}

	// Messages for the account that isn't on screen count as unread there
	// and don't touch the screen.
	before := m.viewport.View()
	m = update(t, m, FromBridge{"b", chat.MessageReceived{SessionID: "im:x", Message: chat.Message{Author: "X", Text: "hi bob"}}})
	if m.viewport.View() != before || !strings.Contains(top(m), "Bob ●1") {
		t.Fatalf("background message: tabs = %q", top(m))
	}

	// ctrl+right switches to Bob, with his own conversations and sends.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlRight})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Xavier") || strings.Contains(v, "Local Chat A") {
		t.Fatalf("Bob should be on screen:\n%s", v)
	}
	m.input.SetValue("from bob")
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if len(sentB) != 1 || len(sentA) != 0 {
		t.Fatalf("sentA = %v, sentB = %v", sentA, sentB)
	}

	// ctrl+right at the last tab stays; ctrl+left goes back; clicking a tab
	// switches too.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlRight})
	if m.active != 1 {
		t.Fatal("ctrl+right past the last tab should stay")
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlLeft})
	if m.active != 0 || !strings.Contains(ansi.Strip(m.View()), "Local Chat A") {
		t.Fatal("ctrl+left should go back to Alice")
	}
	_, rects := m.accountTabs()
	m = click(t, m, rects[1].x+1, 0)
	if m.active != 1 {
		t.Fatal("clicking Bob's tab should switch to him")
	}

	// The account on screen going away puts the other one on screen;
	// the last one going away leaves the waiting screen.
	m = update(t, m, BridgeRemoved{ID: "b"})
	if m.active != 0 || len(m.accounts) != 1 || !strings.Contains(ansi.Strip(m.View()), "Local Chat A") {
		t.Fatalf("after removing Bob: active = %d", m.active)
	}
	m = update(t, m, BridgeRemoved{ID: "a"})
	if m.active != -1 || !strings.Contains(ansi.Strip(m.View()), "Waiting for a logged-in viewer") {
		t.Fatal("no accounts left: should be waiting again")
	}
}

func TestSettingsWindow(t *testing.T) {
	defer UseTheme("")
	UseTheme("pink")
	var saved []string
	fail := false
	var palettes []settings.Palette
	m := sizedModel(t, nil).WithSettings("/x/config.json", func(name string, p settings.Palette) error {
		if fail {
			return errors.New("disk full")
		}
		saved = append(saved, name)
		palettes = append(palettes, p)
		return nil
	})

	// ctrl+o opens it; moving previews; esc puts the old theme back.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlO})
	if !m.settings.open || !strings.Contains(ansi.Strip(m.View()), "COLOUR SCHEME") {
		t.Fatal("ctrl+o should open the settings")
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyDown})
	if theme.Name != "ocean" {
		t.Fatalf("moving down should preview ocean, got %s", theme.Name)
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.settings.open || theme.Name != "pink" || len(saved) != 0 {
		t.Fatalf("esc: open %v, theme %s, saved %v", m.settings.open, theme.Name, saved)
	}

	// enter keeps and saves the selection.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlO}, tea.KeyMsg{Type: tea.KeyDown}, tea.KeyMsg{Type: tea.KeyDown}, tea.KeyMsg{Type: tea.KeyEnter})
	if m.settings.open || theme.Name != "forest" || len(saved) != 1 || saved[0] != "forest" {
		t.Fatalf("enter: theme %s, saved %v", theme.Name, saved)
	}
	// Every colour is saved, so the file can be edited into a custom palette.
	if want := PaletteOf(ThemeByName("forest")); !reflect.DeepEqual(palettes[0], want) || palettes[0].Accent == "" || len(palettes[0].Authors) == 0 {
		t.Fatalf("saved palette = %+v", palettes[0])
	}

	// The sidebar's Settings button opens it; clicking a theme saves it.
	r := m.settingsRect()
	if row := []rune(strings.Split(ansi.Strip(m.View()), "\n")[r.y]); string(row[r.x:r.x+r.w]) != settingsLabel {
		t.Fatalf("Settings not drawn at its rect: %q", string(row))
	}
	m = click(t, m, r.x+1, r.y)
	if !m.settings.open || m.settings.original.Name != "forest" {
		t.Fatal("clicking Settings should open it, with forest ticked")
	}
	last := len(Themes) - 1
	m = click(t, m, sidebarWidth+5, m.chatRect().y+3+settingsThemeTop+last)
	if theme.Name != Themes[last].Name || saved[len(saved)-1] != Themes[last].Name || m.settings.open {
		t.Fatalf("click: theme %s, saved %v", theme.Name, saved)
	}

	// A failed save is shown and the window stays open.
	fail = true
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlO}, tea.KeyMsg{Type: tea.KeyUp}, tea.KeyMsg{Type: tea.KeyEnter})
	if !m.settings.open || !strings.Contains(ansi.Strip(m.View()), "disk full") {
		t.Fatal("a failed save should be shown")
	}
}

// In a short window the list scrolls to keep the selected theme in view.
func TestSettingsScrollsInShortWindow(t *testing.T) {
	defer UseTheme("")
	m := update(t, New(Backend{}), tea.WindowSizeMsg{Width: 80, Height: 14})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlO})
	for range len(Themes) {
		m = update(t, m, tea.KeyMsg{Type: tea.KeyDown})
	}
	if !strings.Contains(ansi.Strip(m.View()), Themes[len(Themes)-1].Title) {
		t.Fatalf("last theme should be in view:\n%s", ansi.Strip(m.View()))
	}
	if i, ok := m.themeAt(m.viewport.Height - 1); !ok || i != len(Themes)-1 {
		t.Fatalf("bottom row should be the last theme, got %d %v", i, ok)
	}
}

// The help line mentions the settings key, and fits a 90-column terminal.
func TestHelpLineShowsSettings(t *testing.T) {
	m := update(t, New(Backend{}), tea.WindowSizeMsg{Width: 90, Height: 24})
	for _, focus := range []focusArea{focusInput, focusSidebar} {
		m.setFocus(focus)
		h := ansi.Strip(m.helpLine())
		if !strings.Contains(h, "ctrl+o settings") || !strings.HasSuffix(h, "quit") || ansi.StringWidth(h) > 90 {
			t.Errorf("focus %v: help line %q (%d wide)", focus, h, ansi.StringWidth(h))
		}
	}
}
