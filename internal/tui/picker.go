package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/lipgloss"

	"sl-leap-chat-tui/internal/chat"
)

// picker is the "new conversation" list, shown in place of the chat. It
// lists friends, groups and nearby people (whatever the backend offers),
// filtered by what's typed.
type picker struct {
	open     bool
	loading  bool
	starting bool
	err      string

	all    []chat.Contact
	filter textinput.Model
	cursor int // index into the filtered contacts
	offset int // first list line shown
	height int // list lines available
	width  int
}

func newPicker() picker {
	f := textinput.New()
	f.Prompt = "Find: "
	f.Placeholder = "type a name"
	return picker{filter: f}
}

func (p *picker) show() {
	*p = picker{open: true, loading: true, filter: p.filter, height: p.height, width: p.width}
	p.filter.Reset()
	p.filter.Focus()
}

func (p *picker) hide() {
	p.open = false
	p.filter.Blur()
}

func (p *picker) setContacts(ev chat.Contacts) {
	p.loading = false
	p.all = ev.List
	p.err = ev.Err
	p.cursor, p.offset = 0, 0
}

// visible returns the contacts matching the filter, in list order.
func (p *picker) visible() []chat.Contact {
	q := strings.ToLower(strings.TrimSpace(p.filter.Value()))
	var out []chat.Contact
	for _, c := range p.all {
		if q == "" || strings.Contains(strings.ToLower(c.Name), q) {
			out = append(out, c)
		}
	}
	return out
}

// selected returns the contact under the cursor.
func (p *picker) selected() (chat.Contact, bool) {
	v := p.visible()
	if p.cursor < 0 || p.cursor >= len(v) {
		return chat.Contact{}, false
	}
	return v[p.cursor], true
}

func (p *picker) move(delta int) {
	p.cursor = clamp(p.cursor+delta, 0, max(len(p.visible())-1, 0))
	p.ensureVisible()
}

// pickerLine is one list line: a section header or a contact.
type pickerLine struct {
	header  chat.ContactKind
	count   int
	contact int // index into visible(), or -1 for a header
}

var sectionTitles = map[chat.ContactKind]string{
	chat.ContactFriend: "Friends",
	chat.ContactGroup:  "Groups",
	chat.ContactNearby: "Nearby",
}

func (p *picker) lines() []pickerLine {
	v := p.visible()
	counts := map[chat.ContactKind]int{}
	for _, c := range v {
		counts[c.Kind]++
	}
	var out []pickerLine
	var last chat.ContactKind
	for i, c := range v {
		if c.Kind != last {
			out = append(out, pickerLine{header: c.Kind, count: counts[c.Kind], contact: -1})
			last = c.Kind
		}
		out = append(out, pickerLine{contact: i})
	}
	return out
}

func (p *picker) cursorLine() int {
	for i, l := range p.lines() {
		if l.contact == p.cursor {
			return i
		}
	}
	return 0
}

func (p *picker) ensureVisible() {
	if p.height <= 0 {
		return
	}
	cl := p.cursorLine()
	if cl-1 < p.offset { // keep the section header above the first entry in view
		p.offset = max(cl-1, 0)
	}
	if cl >= p.offset+p.height {
		p.offset = cl - p.height + 1
	}
	p.offset = clamp(p.offset, 0, max(len(p.lines())-p.height, 0))
}

func (p *picker) scroll(delta int) {
	p.offset = clamp(p.offset+delta, 0, max(len(p.lines())-p.height, 0))
}

// contactAt returns the contact shown on list line y (0 = first list line).
func (p *picker) contactAt(y int) (int, bool) {
	ls := p.lines()
	i := p.offset + y
	if y < 0 || i >= len(ls) || ls[i].contact < 0 {
		return 0, false
	}
	return ls[i].contact, true
}

// View renders the picker body: the filter line, then the list.
func (p picker) View() string {
	out := []string{p.filter.View()}
	switch {
	case p.loading:
		out = append(out, subtleStyle.Render("Loading contacts…"))
	case p.starting:
		out = append(out, subtleStyle.Render("Starting the conversation…"))
	case p.err != "" && len(p.all) == 0:
		out = append(out, offlineStyle.Render(p.err))
	case len(p.visible()) == 0:
		out = append(out, subtleStyle.Render("No matches."))
	default:
		v := p.visible()
		ls := p.lines()
		end := min(p.offset+p.height, len(ls))
		for _, l := range ls[p.offset:end] {
			if l.contact < 0 {
				out = append(out, groupStyle.Render(fmt.Sprintf("%s (%d)", strings.ToUpper(sectionTitles[l.header]), l.count)))
				continue
			}
			out = append(out, p.renderContact(v[l.contact], l.contact == p.cursor))
		}
	}
	if p.err != "" && len(p.all) > 0 && !p.loading {
		out = append(out, offlineStyle.Render(p.err))
	}
	return strings.Join(out, "\n")
}

func (p picker) renderContact(c chat.Contact, atCursor bool) string {
	var mark string
	switch c.Kind {
	case chat.ContactFriend:
		mark = subtleStyle.Render("○")
		if c.Online {
			mark = onlineStyle.Render("●")
		}
	case chat.ContactGroup:
		mark = subtleStyle.Render("#")
	default:
		mark = subtleStyle.Render("◦")
	}
	line := "  " + mark + " " + tabStyle.Render(c.Name)
	line = lipgloss.NewStyle().MaxWidth(p.width).Render(line)
	if atCursor {
		return cursorRowStyle.Width(p.width).Render(line)
	}
	return line
}
