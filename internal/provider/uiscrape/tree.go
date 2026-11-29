package uiscrape

import (
	"regexp"
	"strings"

	"sl-leap-chat-tui/internal/chat"
	"sl-leap-chat-tui/internal/llsd"
)

// node is one view from LLWindow.getSubtree. Each node carries the fields
// of LLView::getInfo: path, class, visibility, screen rect, and (for
// controls) value.
type node struct {
	Path         string
	Name         string
	Class        string
	Visible      bool
	VisibleChain bool
	Value        any
	Rect         rect
	Children     []*node
}

// rect is a view's screen rectangle in UI units (origin bottom-left).
type rect struct{ Left, Top, Right, Bottom int }

func (r rect) center() (int, int) { return (r.Left + r.Right) / 2, (r.Top + r.Bottom) / 2 }
func (r rect) empty() bool        { return r.Right <= r.Left || r.Top <= r.Bottom }

func parseTree(v any) *node {
	m, ok := v.(llsd.Map)
	if !ok {
		return nil
	}
	n := &node{
		Path:  llsd.String(m, "path"),
		Class: llsd.String(m, "class"),
		Value: m["value"],
	}
	n.Visible, _ = m["visible"].(bool)
	n.VisibleChain, _ = m["visible_chain"].(bool)
	if r, ok := m["rect"].(llsd.Map); ok {
		n.Rect = rect{llsd.Int(r, "left"), llsd.Int(r, "top"), llsd.Int(r, "right"), llsd.Int(r, "bottom")}
	}
	// The viewer writes '/' inside a name as "%2F"; everything else is raw.
	seg := n.Path[strings.LastIndexByte(n.Path, '/')+1:]
	n.Name = strings.NewReplacer("%2F", "/", "%2f", "/").Replace(seg)
	children, _ := m["children"].([]any)
	for _, c := range children {
		if cn := parseTree(c); cn != nil {
			n.Children = append(n.Children, cn)
		}
	}
	return n
}

// text returns the node's value as a string ("" for non-text values).
func (n *node) text() string {
	if n == nil {
		return ""
	}
	s, _ := n.Value.(string)
	return s
}

// find returns the first descendant (depth-first) named name, or nil.
func (n *node) find(name string) *node {
	if n == nil {
		return nil
	}
	for _, c := range n.Children {
		if c.Name == name {
			return c
		}
		if f := c.find(name); f != nil {
			return f
		}
	}
	return nil
}

// count returns the number of nodes in the tree.
func (n *node) count() int {
	if n == nil {
		return 0
	}
	c := 1
	for _, ch := range n.Children {
		c += ch.count()
	}
	return c
}

// collect returns every descendant matching pred, without descending into
// matches.
func (n *node) collect(pred func(*node) bool) []*node {
	var out []*node
	var walk func(*node)
	walk = func(x *node) {
		for _, c := range x.Children {
			if pred(c) {
				out = append(out, c)
				continue
			}
			walk(c)
		}
	}
	if n != nil {
		walk(n)
	}
	return out
}

// isIMFloater matches the class of an IM/group/conference window. Classes
// come from typeid().name(): "18LLFloaterIMSession" with GCC/Clang,
// "class LLFloaterIMSession" with MSVC. Nearby chat (LLFloaterIMNearbyChat)
// is handled by the localchat provider.
func isIMFloater(n *node) bool {
	c := n.Class
	return strings.HasSuffix(c, "LLFloaterIMSession")
}

// imWindow is an IM window found in the UI tree.
type imWindow struct {
	node    *node
	title   string
	kind    chat.Kind
	history string
	editor  *node // the chat_editor input box
}

// While the other person types, LLFloaterIMSession::updateSessionName sets
// the title to IM_typing_start_string, "[NAME] is typing..." in English.
// Other languages are handled by sameConversation.
var typingTitle = regexp.MustCompile(`^(.+?) is typing\.\.\.$`)

func cleanTitle(t string) string {
	t = strings.TrimSpace(t)
	if m := typingTitle.FindStringSubmatch(t); m != nil {
		return m[1]
	}
	return t
}

// sameConversation reports whether window w is the known session s even
// though its title differs (e.g. a translated "is typing" title): same
// kind, the title still contains the name, and the history carries on
// from what was last seen.
func sameConversation(s *session, w imWindow) bool {
	if w.id() == s.ID {
		return true
	}
	return w.kind == s.Kind && s.history != "" &&
		strings.Contains(w.title, s.Name) && strings.HasPrefix(w.history, s.history)
}

func visible(n *node) bool { return n != nil && n.Visible }

func (w imWindow) id() string { return sessionID(w.kind, w.title) }

func sessionID(k chat.Kind, title string) string { return "ui:" + string(k) + ":" + title }

const containerName = "floater_im_box" // the Conversations window

// findIMWindows lists the IM windows in a tree. isGroup tells group chats
// from conferences, which share the group icon.
func findIMWindows(root *node, isGroup func(title string) bool) []imWindow {
	var out []imWindow
	for _, f := range root.collect(isIMFloater) {
		title := cleanTitle(f.find("Drag Handle Title").text())
		if title == "" {
			continue
		}
		// updateChatIcon() shows the avatar icon for one-to-one IMs and the
		// group icon for group chats and conferences. Both sit next to the
		// input box; look only there, because every message header inside
		// the chat history has an "avatar_icon" of its own.
		input := f.find("input_editor_layout_panel")
		var kind chat.Kind
		switch {
		case visible(input.find("avatar_icon")):
			kind = chat.KindIM
		case visible(input.find("group_chat_icon")):
			kind = chat.KindConference
			if isGroup(title) {
				kind = chat.KindGroup
			}
		default:
			continue // not set up yet; try again next poll
		}
		out = append(out, imWindow{
			node:    f,
			title:   title,
			kind:    kind,
			history: f.find("chat_history").text(),
			editor:  f.find("chat_editor"),
		})
	}
	return out
}
