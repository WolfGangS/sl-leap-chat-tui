package tui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"sl-leap-chat-tui/internal/chat"
)

// convTab is one conversation in the tab list.
type convTab struct {
	chat.Session
	Messages []chat.Message
	Unread   int
	Hidden   int // the oldest Messages not shown yet (revealed by scrolling up)
}

// tabGroup is a collapsible set of tabs. A group with an empty Name is
// "ungrouped": its tabs are shown at the top level with no header.
type tabGroup struct {
	Name      string
	Collapsed bool
	Tabs      []*convTab
}

// Unread returns the total unread count across the group's tabs.
func (g *tabGroup) Unread() int {
	n := 0
	for _, t := range g.Tabs {
		n += t.Unread
	}
	return n
}

// groupOrder fixes which sidebar group each session kind goes in, and the
// order groups appear in. The empty name means "top level, no header".
var groupOrder = []struct {
	kind chat.Kind
	name string
}{
	{chat.KindLocal, ""},
	{chat.KindIM, "Direct"},
	{chat.KindGroup, "Groups"},
	{chat.KindConference, "Conferences"},
}

// row is one sidebar entry: either a group header (tab == -1) or a tab.
type row struct {
	group int
	tab   int
}

func (r row) isHeader() bool { return r.tab < 0 }

// sidebar is the vertical, grouped tab list. Groups with no tabs are hidden.
type sidebar struct {
	groups []*tabGroup

	active  *convTab
	wantID  string // after a reset, re-select this tab when it reappears
	cursor  int
	offset  int
	width   int
	height  int
	focused bool
}

func newSidebar() sidebar {
	s := sidebar{}
	for _, g := range groupOrder {
		s.groups = append(s.groups, &tabGroup{Name: g.name})
	}
	return s
}

func groupIndex(k chat.Kind) int {
	for i, g := range groupOrder {
		if g.kind == k {
			return i
		}
	}
	return len(groupOrder) - 1 // unknown kinds go in the last group
}

func (s *sidebar) setSize(w, h int) {
	s.width, s.height = w, h
	s.ensureVisible()
}

// activeGroup returns the group containing the active tab.
func (s *sidebar) activeGroup() *tabGroup {
	for _, g := range s.groups {
		if slices.Contains(g.Tabs, s.active) {
			return g
		}
	}
	return nil
}

func (s *sidebar) tabByID(id string) *convTab {
	for _, g := range s.groups {
		for _, t := range g.Tabs {
			if t.ID == id {
				return t
			}
		}
	}
	return nil
}

// selectID makes the tab with the given ID active. It reports whether the
// tab exists.
func (s *sidebar) selectID(id string) bool {
	t := s.tabByID(id)
	if t == nil {
		return false
	}
	s.active = t
	if g := s.groups[groupIndex(t.Kind)]; g.Collapsed {
		g.Collapsed = false
	}
	s.restoreCursor(cursorKey{group: -1, tab: t})
	return true
}

func (s *sidebar) allTabs() []*convTab {
	var ts []*convTab
	for _, g := range s.groups {
		ts = append(ts, g.Tabs...)
	}
	return ts
}

// ---- structural changes ----

// reset removes every tab, remembering the active one so it is re-selected
// if a tab with the same ID is added again.
func (s *sidebar) reset() {
	if s.active != nil {
		s.wantID = s.active.ID
	}
	for _, g := range s.groups {
		g.Tabs = nil
	}
	s.active = nil
	s.cursor, s.offset = 0, 0
}

// addTab adds a tab for a session, or returns the existing one.
func (s *sidebar) addTab(sess chat.Session) *convTab {
	if t := s.tabByID(sess.ID); t != nil {
		t.Session = sess // the name may have changed
		return t
	}
	key := s.cursorKey()
	t := &convTab{Session: sess}
	g := s.groups[groupIndex(sess.Kind)]
	g.Tabs = append(g.Tabs, t)
	if s.active == nil || sess.ID == s.wantID {
		s.active = t
		key = cursorKey{tab: t}
	}
	if sess.ID == s.wantID {
		s.wantID = ""
	}
	s.restoreCursor(key)
	return t
}

// removeTab removes the tab with the given ID. If it was active, the next
// tab (or the previous one, at the end of the list) becomes active.
func (s *sidebar) removeTab(id string) {
	t := s.tabByID(id)
	if t == nil {
		return
	}
	key := s.cursorKey()
	if s.active == t {
		all := s.allTabs()
		i := slices.Index(all, t)
		s.active = nil
		if i+1 < len(all) {
			s.active = all[i+1]
		} else if i > 0 {
			s.active = all[i-1]
		}
		key = cursorKey{tab: s.active}
	}
	for _, g := range s.groups {
		g.Tabs = slices.DeleteFunc(g.Tabs, func(x *convTab) bool { return x == t })
	}
	if key.tab == t {
		key = cursorKey{tab: s.active}
	}
	s.restoreCursor(key)
}

// cursorKey identifies the row under the cursor independent of its index,
// so the cursor stays put when rows are added or removed above it.
type cursorKey struct {
	group int // header row, when tab is nil and group >= 0
	tab   *convTab
}

func (s *sidebar) cursorKey() cursorKey {
	rs := s.rows()
	if s.cursor >= len(rs) {
		return cursorKey{group: -1, tab: s.active}
	}
	r := rs[s.cursor]
	if r.isHeader() {
		return cursorKey{group: r.group}
	}
	return cursorKey{group: -1, tab: s.tabAt(r)}
}

func (s *sidebar) restoreCursor(k cursorKey) {
	for i, r := range s.rows() {
		if (k.tab != nil && s.tabAt(r) == k.tab) || (k.tab == nil && r.isHeader() && r.group == k.group) {
			s.cursor = i
			s.ensureVisible()
			return
		}
	}
	// The row is gone or hidden (e.g. in a collapsed group): fall back to
	// the active tab, then to wherever the cursor index lands.
	if k.tab != s.active && s.active != nil {
		s.restoreCursor(cursorKey{group: -1, tab: s.active})
		return
	}
	s.ensureVisible()
}

// ---- rows & navigation ----

func (s *sidebar) rows() []row {
	var rs []row
	for gi, g := range s.groups {
		if len(g.Tabs) == 0 {
			continue
		}
		if g.Name != "" {
			rs = append(rs, row{gi, -1})
		}
		if g.Name == "" || !g.Collapsed {
			for ti := range g.Tabs {
				rs = append(rs, row{gi, ti})
			}
		}
	}
	return rs
}

func (s *sidebar) tabAt(r row) *convTab {
	if r.isHeader() {
		return nil
	}
	return s.groups[r.group].Tabs[r.tab]
}

// move shifts the cursor by delta rows. If the cursor lands on a tab, that
// tab becomes active. Returns true if the active tab changed.
func (s *sidebar) move(delta int) bool {
	rs := s.rows()
	if len(rs) == 0 {
		return false
	}
	s.cursor = clamp(s.cursor+delta, 0, len(rs)-1)
	s.ensureVisible()
	if t := s.tabAt(rs[s.cursor]); t != nil && t != s.active {
		s.active = t
		return true
	}
	return false
}

func (s *sidebar) home() bool { return s.move(-len(s.rows())) }
func (s *sidebar) end() bool  { return s.move(len(s.rows())) }

// toggle collapses/expands the group under the cursor.
func (s *sidebar) toggle() {
	rs := s.rows()
	if len(rs) == 0 {
		return
	}
	if r := rs[s.cursor]; r.isHeader() {
		g := s.groups[r.group]
		g.Collapsed = !g.Collapsed
		s.ensureVisible()
	}
}

// collapse folds the group under the cursor (or the group of the tab under
// the cursor) and parks the cursor on its header.
func (s *sidebar) collapse() {
	rs := s.rows()
	if len(rs) == 0 {
		return
	}
	r := rs[s.cursor]
	g := s.groups[r.group]
	if g.Name == "" {
		return // ungrouped tabs have no header to collapse into
	}
	g.Collapsed = true
	s.restoreCursor(cursorKey{group: r.group})
}

// expand unfolds the group under the cursor.
func (s *sidebar) expand() {
	rs := s.rows()
	if len(rs) == 0 {
		return
	}
	if r := rs[s.cursor]; r.isHeader() {
		s.groups[r.group].Collapsed = false
	}
}

// ensureVisible scrolls so the cursor row is on screen and not hidden behind
// a "more" hint line.
func (s *sidebar) ensureVisible() {
	n := len(s.rows())
	s.cursor = clamp(s.cursor, 0, max(n-1, 0))
	if s.height <= 0 {
		return
	}
	// When scrolled down, the first line is an "↑ more" hint.
	if s.cursor < s.offset || (s.offset > 0 && s.cursor == s.offset) {
		s.offset = max(s.cursor-1, 0)
	}
	// When there are rows below, the last line is a "↓ more" hint.
	for s.offset+s.height < n && s.cursor >= s.offset+s.height-1 {
		s.offset++
	}
	s.offset = clamp(s.offset, 0, max(n-s.height, 0))
}

// scroll moves the view without moving the cursor (used for the mouse wheel).
func (s *sidebar) scroll(delta int) {
	s.offset = clamp(s.offset+delta, 0, max(len(s.rows())-s.height, 0))
}

// line is one rendered sidebar line: a row, or a scroll hint (hint is -1 for
// "more above", +1 for "more below", with count hidden rows).
type line struct {
	row   int
	hint  int
	count int
}

// lines returns what is drawn on each visible line, top to bottom.
func (s sidebar) lines(rs []row) []line {
	end := min(s.offset+s.height, len(rs))
	ls := make([]line, 0, s.height)
	for i := s.offset; i < end; i++ {
		ls = append(ls, line{row: i})
	}
	if len(ls) == 0 {
		return ls
	}
	if s.offset > 0 {
		ls[0] = line{row: -1, hint: -1, count: s.offset + 1}
	}
	if end < len(rs) {
		ls[len(ls)-1] = line{row: -1, hint: 1, count: len(rs) - end + 1}
	}
	return ls
}

// clickResult says what a click on the sidebar did.
type clickResult int

const (
	clickNone   clickResult = iota
	clickTab                // a tab was clicked (and is now active)
	clickHeader             // a group header was toggled
	clickScroll             // a scroll hint was clicked
)

// click handles a left click on visible line y (0 = first content line).
// changed reports whether the active tab changed.
func (s *sidebar) click(y int) (res clickResult, changed bool) {
	rs := s.rows()
	ls := s.lines(rs)
	if y < 0 || y >= len(ls) {
		return clickNone, false
	}
	l := ls[y]
	page := max(s.height/2, 1)
	switch {
	case l.hint < 0:
		s.scroll(-page)
		return clickScroll, false
	case l.hint > 0:
		s.scroll(page)
		return clickScroll, false
	case rs[l.row].isHeader():
		s.cursor = l.row
		s.toggle()
		return clickHeader, false
	default:
		s.cursor = l.row
		t := s.tabAt(rs[l.row])
		changed = t != s.active
		s.active = t
		return clickTab, changed
	}
}

// ---- rendering ----

func (s sidebar) View() string {
	rs := s.rows()
	if len(rs) == 0 {
		return subtleStyle.Render("no open chats")
	}
	ls := s.lines(rs)
	out := make([]string, len(ls))
	for i, l := range ls {
		switch {
		case l.hint < 0:
			out[i] = scrollHintStyle.Render(fmt.Sprintf("  ↑ %d more", l.count))
		case l.hint > 0:
			out[i] = scrollHintStyle.Render(fmt.Sprintf("  ↓ %d more", l.count))
		default:
			out[i] = s.renderRow(rs[l.row], l.row == s.cursor)
		}
	}
	return strings.Join(out, "\n")
}

func (s sidebar) renderRow(r row, atCursor bool) string {
	var left, right string
	g := s.groups[r.group]

	if r.isHeader() {
		arrow := "▾"
		if g.Collapsed {
			arrow = "▸"
		}
		left = groupStyle.Render(arrow + " " + strings.ToUpper(g.Name))
		if g.Collapsed {
			if n := g.Unread(); n > 0 {
				right = unreadDimBadge.Render(fmt.Sprintf("●%d", n))
			}
		}
	} else {
		t := g.Tabs[r.tab]
		indent := "  "
		if g.Name == "" {
			indent = ""
		}
		st := tabStyle
		marker := "  "
		if t == s.active {
			st = activeTabStyle
			marker = "▌ "
		}
		left = indent + st.Render(marker+t.Name)
		if t.Unread > 0 {
			right = unreadBadge.Render(fmt.Sprintf("%d", t.Unread))
		}
	}

	// Truncate the left side so the badge always fits.
	avail := s.width - lipgloss.Width(right) - 1
	if lipgloss.Width(left) > avail {
		left = lipgloss.NewStyle().MaxWidth(max(avail-1, 0)).Render(left) + "…"
	}
	gap := max(s.width-lipgloss.Width(left)-lipgloss.Width(right), 0)
	line := left + strings.Repeat(" ", gap) + right

	if atCursor && s.focused {
		return cursorRowStyle.Width(s.width).Render(line)
	}
	return line
}

func clamp(v, lo, hi int) int {
	return max(lo, min(v, hi))
}
