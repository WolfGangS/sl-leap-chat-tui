package uiscrape

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"sl-leap-chat-tui/internal/chat"
	"sl-leap-chat-tui/internal/llsd"
	"sl-leap-chat-tui/internal/provider"
)

// ---- history parsing ----

func TestParseHistory(t *testing.T) {
	now := time.Date(2026, 11, 29, 15, 0, 0, 0, time.Local)
	text := "[14:01] Alice Resident: hi there" +
		"\n[14:02] Alice Resident: second line\ncontinues here" +
		"\n[14:03] Alice Resident is offline." + // system notice: no "Name: "
		"\n[2:04 PM] Bob: time with PM" +
		"\n[2026/11/28 23:59] Carol: from the log" +
		"\n[14:05] Dax: has: colons: inside"
	got := parseHistory(text, now)
	want := []parsedMsg{
		{"Alice Resident", "hi there", at(now, 14, 1)},
		{"Alice Resident", "second line\ncontinues here", at(now, 14, 2)},
		{"", "Alice Resident is offline.", at(now, 14, 3)},
		{"Bob", "time with PM", at(now, 14, 4)},
		{"Carol", "from the log", time.Date(2026, 11, 28, 23, 59, 0, 0, time.Local)},
		{"Dax", "has: colons: inside", at(now, 14, 5)},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d messages: %+v", len(got), got)
	}
	for i := range want {
		if got[i].Author != want[i].Author || got[i].Text != want[i].Text || !got[i].Time.Equal(want[i].Time) {
			t.Errorf("message %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestParseHistoryEdgeCases(t *testing.T) {
	now := time.Date(2026, 11, 29, 0, 30, 0, 0, time.Local)
	// A time later than now is from yesterday.
	if m := parseHistory("[23:50] A: late", now); !m[0].Time.Equal(time.Date(2026, 11, 28, 23, 50, 0, 0, time.Local)) {
		t.Errorf("time = %v", m[0].Time)
	}
	// Text without any header (timestamps turned off) is kept, unattributed.
	if m := parseHistory("no timestamps here", now); len(m) != 1 || m[0].Author != "" {
		t.Errorf("got %+v", m)
	}
	// A bracketed word that isn't a time isn't a header.
	if m := parseHistory("[14:00] A: see [note] here\n[link] text", now); len(m) != 1 {
		t.Errorf("got %+v", m)
	}
	if added, ok := historyDelta("abc", "abcdef"); !ok || added != "def" {
		t.Errorf("delta = %q, %v", added, ok)
	}
	if _, ok := historyDelta("abc", "xyz"); ok {
		t.Error("replaced history should not be a delta")
	}
}

func at(now time.Time, h, m int) time.Time {
	return time.Date(now.Year(), now.Month(), now.Day(), h, m, 0, 0, now.Location())
}

// ---- a fake viewer UI ----

type fakeConv struct {
	title     string
	shown     string // window title override (e.g. "X is typing...")
	listLabel string // Conversations list label override
	kind      chat.Kind
	history   string
	editor    string
	torn      bool
	selected  bool
}

type fakeUI struct {
	mu               sync.Mutex
	convs            []*fakeConv
	groups           map[string]llsd.UUID
	containerVisible bool
	scale            float64
	pasteMisses      bool // paste lands somewhere else

	wideScans  []string // getSubtree requests outside the Conversations window
	focused    *fakeConv
	clicks     int
	enters     int // Enter presses that sent something
	keyEnters  int // all Enter presses
	groupSends []llsd.Map
}

func newFakeUI() *fakeUI {
	return &fakeUI{
		groups: map[string]llsd.UUID{"Builders Guild": {0x9a, 1}},
		convs: []*fakeConv{
			{title: "Alice Resident", kind: chat.KindIM, history: "[14:01] Alice Resident: hello", selected: true},
			{title: "Builders Guild", kind: chat.KindGroup, history: "[14:02] Finn: bricks?"},
			{title: "Alice, Bob", kind: chat.KindConference},
		},
		containerVisible: true,
		scale:            1.5,
	}
}

func uiRectMap(r rect) llsd.Map {
	return llsd.Map{"left": r.Left, "top": r.Top, "right": r.Right, "bottom": r.Bottom}
}

func view(path, class string, visible, chain bool, r rect, value any, children ...llsd.Map) llsd.Map {
	m := llsd.Map{"path": path, "class": class, "visible": visible, "visible_chain": chain, "rect": uiRectMap(r)}
	if value != nil {
		m["value"] = value
	}
	var cs []any
	for _, c := range children {
		cs = append(cs, c)
	}
	m["children"] = cs
	return m
}

func editorRect(i int) rect      { return rect{100, 70 + i*100, 300, 50 + i*100} }
func listItemRect(i int) rect    { return rect{10, 515 + i*20, 90, 500 + i*20} }
func floaterRect(i int) rect     { return rect{95, 95 + i*100, 305, 45 + i*100} }
func (r rect) has(x, y int) bool { return x >= r.Left && x < r.Right && y >= r.Bottom && y < r.Top }

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

const floaterView = "/main_view/menu_stack/world_panel/Floater View"

// tree builds what LLWindow.getSubtree returns for the floater view.
func (u *fakeUI) tree() llsd.Map {
	box := floaterView + "/" + containerName
	var list, hosted, torn []llsd.Map
	for i, c := range u.convs {
		list = append(list, view(box+"/conversations/conversation_list_item", "LLConversationViewSession", true, u.containerVisible, listItemRect(i), nil,
			view(box+"/conversations/conversation_list_item/conversation_title", "9LLTextBox", true, u.containerVisible, listItemRect(i), or(c.listLabel, c.title))))
		base := box + "/im_box_tab_container/panel_im"
		if c.torn {
			base = floaterView + "/panel_im"
		}
		shown := c.torn || (u.containerVisible && c.selected)
		f := view(base, "18LLFloaterIMSession", shown, shown, floaterRect(i), nil,
			view(base+"/Drag Handle", "13LLDragHandleTop", c.torn, shown && c.torn, rect{}, nil,
				view(base+"/Drag Handle/Drag Handle Title", "9LLTextBox", true, shown && c.torn, rect{}, or(c.shown, c.title))),
			// As in the real window, the history comes first and its message
			// headers carry visible avatar icons of their own.
			view(base+"/chat_history", "13LLChatHistory", true, shown, rect{}, c.history,
				view(base+"/chat_history/chat_header", "19LLChatHistoryHeader", true, shown, rect{}, nil,
					view(base+"/chat_history/chat_header/avatar_icon", "16LLAvatarIconCtrl", true, shown, rect{}, "Generic_Person"))),
			view(base+"/input_editor_layout_panel", "13LLLayoutPanel", true, shown, rect{}, nil,
				view(base+"/input_editor_layout_panel/avatar_icon", "16LLAvatarIconCtrl", c.kind == chat.KindIM, shown, rect{}, "Generic_Person"),
				view(base+"/input_editor_layout_panel/group_chat_icon", "15LLGroupIconCtrl", c.kind != chat.KindIM, shown, rect{}, "Generic_Group"),
				view(base+"/input_editor_layout_panel/chat_editor", "11LLChatEntry", true, shown, editorRect(i), c.editor)),
		)
		if c.torn {
			torn = append(torn, f)
		} else {
			hosted = append(hosted, f)
		}
	}
	nearby := view(box+"/im_box_tab_container/nearby_chat", "21LLFloaterIMNearbyChat", false, false, rect{}, nil)
	container := view(box, "20LLFloaterIMContainer", u.containerVisible, u.containerVisible, rect{0, 600, 400, 0}, nil,
		append(append([]llsd.Map{nearby}, list...), hosted...)...)
	return view(floaterView, "12LLFloaterView", true, true, rect{0, 800, 1200, 0}, nil, append([]llsd.Map{container}, torn...)...)
}

func (u *fakeUI) Request(ctx context.Context, pump string, data llsd.Map) (llsd.Map, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	op := llsd.String(data, "op")
	switch pump + "." + op {
	case "LLWindow.getSubtree":
		if under := llsd.String(data, "under"); under != "//"+containerName {
			// The whole floater tree can be hundreds of megabytes.
			u.wideScans = append(u.wideScans, under)
			return nil, fmt.Errorf("refusing getSubtree under %q", under)
		}
		return u.tree()["children"].([]any)[0].(llsd.Map), nil
	case "LLAgent.getGroups":
		var gs []any
		for name, id := range u.groups {
			gs = append(gs, llsd.Map{"name": name, "id": id})
		}
		return llsd.Map{"groups": gs}, nil
	case "GroupChat.sendGroupIM":
		u.groupSends = append(u.groupSends, data)
		return llsd.Map{}, nil
	case "LLViewerControl.get":
		return llsd.Map{"value": u.scale}, nil
	case "LLFloaterReg.showInstance":
		// Like the real viewer: a void operation that never replies.
		u.mu.Unlock()
		<-ctx.Done()
		u.mu.Lock()
		return nil, ctx.Err()
	case "LLWindow.mouseDown":
		u.clicks++
		x := int(float64(llsd.Int(data, "x")) / u.scale)
		y := int(float64(llsd.Int(data, "y")) / u.scale)
		for i, c := range u.convs {
			if u.containerVisible && listItemRect(i).has(x, y) {
				for _, o := range u.convs {
					o.selected = o == c
				}
			}
			if (c.torn || (u.containerVisible && c.selected)) && editorRect(i).has(x, y) {
				u.focused = c
			}
		}
		return llsd.Map{"handled": true}, nil
	case "LLWindow.mouseUp", "LLWindow.keyUp":
		return llsd.Map{}, nil
	case "LLWindow.pasteText":
		if u.focused != nil && !u.pasteMisses {
			u.focused.editor += llsd.String(data, "text")
		}
		return llsd.Map{}, nil
	case "LLWindow.keyDown":
		if llsd.String(data, "keysym") == "Enter" {
			u.keyEnters++
		}
		if llsd.String(data, "keysym") == "Enter" && u.focused != nil && u.focused.editor != "" {
			u.enters++
			u.focused.history += "\n[15:00] Me Resident: " + u.focused.editor
			u.focused.editor = ""
		}
		return llsd.Map{}, nil
	}
	return nil, fmt.Errorf("fake viewer: unexpected %s.%s", pump, op)
}

func (u *fakeUI) Post(pump string, data llsd.Map) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if pump == "LLFloaterReg" && llsd.String(data, "op") == "showInstance" && llsd.String(data, "name") == "im_container" {
		u.containerVisible = true
	}
	return nil
}
func (u *fakeUI) Subscribe(context.Context, string) (<-chan llsd.Map, error) {
	return nil, provider.ErrUnsupported
}
func (u *fakeUI) HasOp(_ context.Context, api, op string) (bool, error) {
	return api == "LLWindow" && op == "getSubtree", nil
}

// fakeHost records what the provider reports.
type fakeHost struct {
	v        provider.Viewer
	id       provider.Identity
	mu       sync.Mutex
	open     map[string]chat.Session
	messages map[string][]chat.Message
	backlog  map[string]int
}

func newFakeHost(v provider.Viewer) *fakeHost {
	return &fakeHost{v: v, open: map[string]chat.Session{}, messages: map[string][]chat.Message{}, backlog: map[string]int{}}
}

func (h *fakeHost) Viewer() provider.Viewer      { return h.v }
func (h *fakeHost) Identity() *provider.Identity { return &h.id }
func (h *fakeHost) Logf(string, ...any)          {}
func (h *fakeHost) OpenSession(s chat.Session) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.open[s.ID] = s
}
func (h *fakeHost) CloseSession(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.open, id)
}
func (h *fakeHost) AddMessage(id string, m chat.Message) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.messages[id] = append(h.messages[id], m)
}
func (h *fakeHost) AddHistory(id string, msgs []chat.Message) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.messages[id] = append(append([]chat.Message{}, msgs...), h.messages[id]...)
	h.backlog[id] += len(msgs)
}

// testCtx fails a test that waits on the viewer for too long, instead of
// letting it hang (the real viewer never replies to some operations).
func testCtx(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func setup(t *testing.T, cfg Config) (*Provider, *fakeUI, *fakeHost) {
	t.Helper()
	ui := newFakeUI()
	h := newFakeHost(ui)
	p := New(cfg)
	p.host, p.v = h, ui
	t.Cleanup(func() {
		if len(ui.wideScans) > 0 {
			t.Errorf("scanned outside the Conversations window: %v", ui.wideScans)
		}
	})
	p.refreshGroups(context.Background(), true)
	return p, ui, h
}

var (
	idAlice    = sessionID(chat.KindIM, "Alice Resident")
	idBuilders = sessionID(chat.KindGroup, "Builders Guild")
	idConf     = sessionID(chat.KindConference, "Alice, Bob")
)

// ---- polling ----

func TestPollFindsConversationsWithKindsAndBacklog(t *testing.T) {
	p, _, h := setup(t, Config{})
	p.poll(testCtx(t))

	if len(h.open) != 3 {
		t.Fatalf("open sessions = %v (nearby chat must not be picked up)", h.open)
	}
	for id, kind := range map[string]chat.Kind{idAlice: chat.KindIM, idBuilders: chat.KindGroup, idConf: chat.KindConference} {
		if h.open[id].Kind != kind {
			t.Errorf("%s kind = %q, want %q", id, h.open[id].Kind, kind)
		}
	}
	if m := h.messages[idAlice]; len(m) != 1 || m[0].Author != "Alice Resident" || m[0].Text != "hello" || h.backlog[idAlice] != 1 {
		t.Fatalf("Alice backlog = %+v", m)
	}
}

func TestPollReportsNewMessagesAndClosesOnFullScan(t *testing.T) {
	p, ui, h := setup(t, Config{})
	ctx := testCtx(t)
	p.poll(ctx)

	ui.convs[0].history += "\n[14:05] Alice Resident: are you there?"
	p.poll(ctx)
	m := h.messages[idAlice]
	if len(m) != 2 || m[1].Text != "are you there?" || h.backlog[idAlice] != 1 {
		t.Fatalf("messages = %+v, backlog %d", m, h.backlog[idAlice])
	}

	// Torn-off conversations live outside the Conversations window and
	// aren't followed (finding them would mean scanning every floater).
	ui.convs = append(ui.convs, &fakeConv{title: "Hiro", kind: chat.KindIM, torn: true})
	p.poll(ctx)
	if _, ok := h.open[sessionID(chat.KindIM, "Hiro")]; ok {
		t.Fatal("torn-off windows aren't visible in the Conversations window")
	}

	ui.convs = ui.convs[1:] // Alice closed in the viewer
	p.poll(ctx)
	if _, ok := h.open[idAlice]; ok {
		t.Fatal("closed conversation should be removed")
	}

	// If the viewer stops answering, keep what we have.
	ui.mu.Lock()
	ui.convs = nil
	ui.mu.Unlock()
	failing := &failingViewer{ui}
	p.v = failing
	p.poll(ctx)
	if len(h.open) == 0 {
		t.Fatal("a failed poll must not close every session")
	}
}

// ---- sending ----

func TestSendGroupUsesAPI(t *testing.T) {
	p, ui, _ := setup(t, Config{})
	ctx := testCtx(t)
	p.poll(ctx)
	if err := p.Send(ctx, idBuilders, "hello group"); err != nil {
		t.Fatal(err)
	}
	if len(ui.groupSends) != 1 || ui.groupSends[0]["group_id"] != ui.groups["Builders Guild"] ||
		ui.groupSends[0]["message"] != "hello group" || ui.clicks != 0 {
		t.Fatalf("group sends = %v, clicks = %d", ui.groupSends, ui.clicks)
	}
}

func TestSendIMDrivesUIAndRecognisesEcho(t *testing.T) {
	p, ui, h := setup(t, Config{UISend: true})
	ctx := testCtx(t)
	ui.containerVisible = false // Conversations window closed
	ui.convs[0].selected = false
	p.poll(ctx)

	// The conference isn't selected and the window is closed: the provider
	// must open the window, select the conversation, and type into it.
	if err := p.Send(ctx, idConf, "hi both"); err != nil {
		t.Fatal(err)
	}
	if ui.enters != 1 || !strings.HasSuffix(ui.convs[2].history, "Me Resident: hi both") {
		t.Fatalf("enters = %d, history = %q", ui.enters, ui.convs[2].history)
	}

	p.poll(ctx)
	m := h.messages[idConf]
	if len(m) != 1 || !m[0].Self || h.id.Name() != "Me Resident" {
		t.Fatalf("echo = %+v, learned name %q", m, h.id.Name())
	}
	// Once the name is known, our messages are recognised everywhere.
	ui.convs[0].history += "\n[15:01] Me Resident: typed in the viewer"
	p.poll(ctx)
	if m := h.messages[idAlice]; !m[len(m)-1].Self {
		t.Fatal("own message in another conversation should be marked Self")
	}
}

func TestSendIMNeverPressesEnterIfPasteMissed(t *testing.T) {
	p, ui, _ := setup(t, Config{UISend: true})
	ctx := testCtx(t)
	p.poll(ctx)
	ui.pasteMisses = true
	err := p.Send(ctx, idAlice, "private words")
	if err == nil || ui.keyEnters != 0 {
		t.Fatalf("err = %v, Enter pressed %d times; must not press Enter when the text isn't in the box", err, ui.keyEnters)
	}
}

func TestSendIMRefusesWithDraftOrWhenDisabled(t *testing.T) {
	p, ui, _ := setup(t, Config{UISend: true})
	ctx := testCtx(t)
	p.poll(ctx)
	ui.convs[0].editor = "half-typed"
	if err := p.Send(ctx, idAlice, "x"); err == nil || ui.clicks != 0 {
		t.Fatalf("draft: err = %v, clicks = %d", err, ui.clicks)
	}

	p2, ui2, _ := setup(t, Config{UISend: false})
	p2.poll(ctx)
	if err := p2.Send(ctx, idAlice, "x"); err == nil || ui2.clicks != 0 {
		t.Fatalf("disabled: err = %v, clicks = %d", err, ui2.clicks)
	}
}

// While the other person types, the window title changes. That must not
// look like the conversation closing and a new one opening.
func TestTypingTitleKeepsSession(t *testing.T) {
	p, ui, h := setup(t, Config{})
	ctx := testCtx(t)
	p.poll(ctx)

	for _, shown := range []string{"Alice Resident is typing...", "Alice Resident schreibt..."} {
		ui.convs[0].shown = shown
		ui.convs[0].history += "\n[14:10] Alice Resident: " + shown
		p.poll(ctx)
		if len(h.open) != 3 {
			t.Fatalf("%q: open sessions = %v", shown, h.open)
		}
		if m := h.messages[idAlice]; m[len(m)-1].Text != shown {
			t.Fatalf("%q: message went missing: %+v", shown, m)
		}
	}
}

// The Conversations list may label a conversation differently from its
// window title; a unique partial match is good enough to select it.
func TestSendSelectsConversationByPartialListLabel(t *testing.T) {
	p, ui, _ := setup(t, Config{UISend: true})
	ctx := testCtx(t)
	ui.convs[0].selected = false
	ui.convs[2].listLabel = "Alice, Bob, Me" // conference list label differs
	p.poll(ctx)
	if err := p.Send(ctx, idConf, "partial"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(ui.convs[2].history, "Me Resident: partial") {
		t.Fatalf("history = %q", ui.convs[2].history)
	}
}

type failingViewer struct{ *fakeUI }

func (failingViewer) Request(context.Context, string, llsd.Map) (llsd.Map, error) {
	return nil, fmt.Errorf("timeout")
}
