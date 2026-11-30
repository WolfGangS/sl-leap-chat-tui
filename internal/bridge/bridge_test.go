package bridge

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"sl-leap-chat-tui/internal/chat"
	"sl-leap-chat-tui/internal/ipc"
	"sl-leap-chat-tui/internal/llsd"
	"sl-leap-chat-tui/internal/provider"
	"sl-leap-chat-tui/internal/provider/localchat"
)

// LLChat "chat_type" values (indra/llui/llchat.h).
const (
	chatTypeStart  = 4
	chatTypeDirect = 9
)

// apis is what the fake viewer reports from getAPI.
var apis = map[string][]string{
	"LLChatBar": {"sendChat"},
	"LLAgent":   {"getID", "getGroups"},
	"GroupChat": {"sendGroupIM"},
	"LLWindow":  {"getInfo", "getPaths"}, // no getSubtree: like a pre-2026 viewer
}

func testConfig(sock string) Config {
	return Config{
		SocketPath: sock,
		Log:        log.New(io.Discard, "", 0),
		Slots:      [][]provider.Provider{{localchat.New()}},
	}
}

var (
	agentID = llsd.UUID{0xaa, 1}
	otherID = llsd.UUID{0xbb, 2}
)

// fakeViewer plays the viewer's side of LEAP: it writes binary LLSD frames
// to the plugin's stdin and reads notation frames from its stdout.
type fakeViewer struct {
	t       *testing.T
	toBr    *io.PipeWriter // plugin stdin
	fromBr  *bufio.Reader  // plugin stdout
	wmu     sync.Mutex
	sent    chan llsd.Map // sendChat requests received
	listens chan string   // sources the plugin listened to
	noGetID bool          // behave like a viewer from before LLAgent.getID

	// account, if set, makes the viewer offer IMSessions.getAgent and be
	// logged out for the first loginAfter calls.
	account    string
	loginAfter int
	agentCalls int

	// loginScreen, if set, makes it an official-viewer-like viewer: no
	// getAgent, logged out for the first loginAfter getID calls, with this
	// name in the login screen's username field meanwhile ("-" for none).
	loginScreen string
	idCalls     int
}

const (
	replyPump   = "reply-123"
	commandPump = "command-456"
)

func newFakeViewer(t *testing.T) (*fakeViewer, io.Reader, io.Writer) {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	v := &fakeViewer{
		t: t, toBr: inW, fromBr: bufio.NewReader(outR),
		sent: make(chan llsd.Map, 10), listens: make(chan string, 10),
	}
	return v, inR, outW
}

func (v *fakeViewer) post(pump string, data any) {
	b, err := llsd.MarshalBinary(llsd.Map{"pump": pump, "data": data})
	if err != nil {
		v.t.Error(err)
		return
	}
	v.wmu.Lock()
	defer v.wmu.Unlock()
	fmt.Fprintf(v.toBr, "%d:", len(b))
	v.toBr.Write(b)
}

// start sends the initial message and serves requests. The pipes are
// unbuffered, so this must run concurrently with the bridge.
func (v *fakeViewer) start() {
	go func() {
		v.post(replyPump, llsd.Map{"command": commandPump, "features": llsd.Map{}})
		v.serve()
	}()
}

// recv waits for a value on ch, failing the test after a timeout.
func recv[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		var zero T
		t.Fatalf("timed out waiting for %T", zero)
		return zero
	}
}

// serve answers the plugin's requests the way the viewer's APIs do.
func (v *fakeViewer) serve() {
	for {
		lenStr, err := v.fromBr.ReadString(':')
		if err != nil {
			return
		}
		n, _ := strconv.Atoi(lenStr[:len(lenStr)-1])
		buf := make([]byte, n)
		if _, err := io.ReadFull(v.fromBr, buf); err != nil {
			return
		}
		val, err := llsd.Unmarshal(buf)
		if err != nil {
			v.t.Errorf("plugin sent unparseable notation %q: %v", buf, err)
			return
		}
		msg := val.(llsd.Map)
		pump := llsd.String(msg, "pump")
		data := msg["data"].(llsd.Map)
		reply := func(extra llsd.Map) {
			extra["reqid"] = data["reqid"]
			v.post(llsd.String(data, "reply"), extra)
		}
		switch op := llsd.String(data, "op"); {
		case pump == commandPump && op == "getAPI":
			var ops []any
			names := apis[llsd.String(data, "api")]
			if v.account != "" && llsd.String(data, "api") == "IMSessions" {
				names = []string{"getAgent"}
			}
			for _, o := range names {
				if v.noGetID && o == "getID" {
					continue // a viewer without getID doesn't advertise it
				}
				ops = append(ops, llsd.Map{"name": o})
			}
			reply(llsd.Map{"name": llsd.String(data, "api"), "ops": ops})
		case pump == commandPump && op == "listen":
			v.listens <- llsd.String(data, "source")
			reply(llsd.Map{"status": true})
		case pump == "LLAgent" && op == "getID" && v.noGetID:
			// What LLDispatchListener answers for an unknown operation.
			reply(llsd.Map{"error": `LLAgent: "getID" not found`})
		case pump == "LLAgent" && op == "getID":
			v.idCalls++
			if v.loginScreen != "" && v.idCalls <= v.loginAfter {
				reply(llsd.Map{"id": llsd.UUID{}})
			} else {
				reply(llsd.Map{"id": agentID})
			}
		case pump == "LLWindow" && op == "getInfo":
			if v.loginScreen != "" && v.loginScreen != "-" && v.idCalls <= v.loginAfter && llsd.String(data, "path") == "//username_combo" {
				reply(llsd.Map{"visible_chain": true, "current_selection": v.loginScreen, "value": "cred-key"})
			} else {
				reply(llsd.Map{"error": "invalid path"})
			}
		case pump == "IMSessions" && op == "getAgent":
			v.agentCalls++
			if v.agentCalls <= v.loginAfter {
				reply(llsd.Map{"id": llsd.UUID{}, "username": "", "display_name": ""})
			} else {
				reply(llsd.Map{"id": agentID, "username": v.account, "display_name": "Ally"})
			}
		case pump == "LLChatBar" && op == "sendChat":
			v.sent <- data
		default:
			v.t.Errorf("unexpected request to %s: %v", pump, data)
		}
	}
}

func (v *fakeViewer) chat(text string, from llsd.UUID, chatType int) {
	v.post("LLChat", llsd.Map{
		"message": text, "from": "Someone", "from_id": from,
		"source": 1, "chat_type": chatType, "time": 12.5,
	})
}

// events collects what an ipc.Client emits.
type events struct{ ch chan any }

func (e events) emit(v any) { e.ch <- v }

// next returns the next event of type T, skipping others.
func next[T any](t *testing.T, e events) T {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case v := <-e.ch:
			if x, ok := v.(T); ok {
				return x
			}
		case <-timeout:
			var zero T
			t.Fatalf("timed out waiting for %T", zero)
			return zero
		}
	}
}

func socketPath(t *testing.T) string {
	// Unix socket paths are short-limited, so avoid t.TempDir's long names.
	dir := shortTempDir(t)
	return filepath.Join(dir, "s")
}

func TestBridgeEndToEnd(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	viewer, stdin, stdout := newFakeViewer(t)
	viewer.start()
	sock := socketPath(t)

	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, stdin, stdout, testConfig(sock))
	}()

	if src := recv(t, viewer.listens); src != "LLChat" {
		t.Fatalf("bridge listened to %q, want LLChat", src)
	}

	// The first TUI connects and gets the local chat session.
	ev1 := events{make(chan any, 100)}
	c1 := ipc.NewClient(sock, ev1.emit)
	c1ctx, c1cancel := context.WithCancel(ctx)
	go c1.Run(c1ctx)
	if st := next[chat.Status](t, ev1); !st.Connected {
		// first attempt may race the listener; wait for the connected one
		for !next[chat.Status](t, ev1).Connected {
		}
	}
	if s := next[chat.SessionOpened](t, ev1).Session; s.ID != chat.LocalSessionID || s.Kind != chat.KindLocal {
		t.Fatalf("session = %+v", s)
	}

	// Incoming nearby chat; typing indicators and RLV commands are dropped.
	viewer.chat("typing…", otherID, chatTypeStart)
	viewer.chat("@detach=n", otherID, chatTypeDirect)
	viewer.chat("hello there", otherID, 1)
	m := next[chat.MessageReceived](t, ev1)
	if m.Message.Text != "hello there" || m.Message.Self || m.Message.AuthorID != otherID.String() {
		t.Fatalf("message = %+v", m)
	}

	// Sending goes to LLChatBar.sendChat, spaced out by the throttle.
	start := time.Now()
	if err := c1.Send(chat.LocalSessionID, "one"); err != nil {
		t.Fatal(err)
	}
	if err := c1.Send(chat.LocalSessionID, "/me waves"); err != nil {
		t.Fatal(err)
	}
	if got := llsd.String(recv(t, viewer.sent), "message"); got != "one" {
		t.Fatalf("sent %q", got)
	}
	if got := llsd.String(recv(t, viewer.sent), "message"); got != "/me waves" {
		t.Fatalf("sent %q", got)
	}
	if el := time.Since(start); el < localchat.SendInterval {
		t.Fatalf("two sends took %v; the viewer drops sends closer than 1s", el)
	}

	// The viewer echoes our own chat back; it is marked as ours, and
	// emotes are recognised.
	viewer.chat("/me waves", agentID, 1)
	m = next[chat.MessageReceived](t, ev1)
	if !m.Message.Self || !m.Message.Emote || m.Message.Text != "waves" {
		t.Fatalf("echo = %+v", m.Message)
	}

	// Sessions the viewer API can't send to report an error.
	c1.Send("im-nope", "hi")
	if m := next[chat.MessageReceived](t, ev1); m.SessionID != "im-nope" || !m.Message.System {
		t.Fatalf("expected an error notice, got %+v", m)
	}

	// A reconnecting TUI gets a reset, the session, and everything the
	// bridge holds for it as one history batch.
	c1cancel()
	ev2 := events{make(chan any, 100)}
	go ipc.NewClient(sock, ev2.emit).Run(ctx)
	next[chat.Reset](t, ev2)
	next[chat.SessionOpened](t, ev2)
	h := next[chat.HistoryLoaded](t, ev2)
	if h.SessionID != chat.LocalSessionID || len(h.Messages) != 2 ||
		h.Messages[0].Text != "hello there" || h.Messages[1].Text != "waves" {
		t.Fatalf("history = %+v", h)
	}

	// The viewer quitting closes stdin; the bridge exits cleanly and
	// removes its socket.
	viewer.toBr.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("bridge did not exit when the viewer closed the pipe")
	}
	if _, err := os.Stat(sock); !os.IsNotExist(err) {
		t.Fatal("socket should be removed on exit")
	}
}

func TestSecondBridgeRefusesSocket(t *testing.T) {
	sock := socketPath(t)
	ln, err := listenUnix(sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if _, err := listenUnix(sock); err == nil {
		t.Fatal("a second bridge on the same socket should be refused")
	}
}

// Viewers before 2025 have no LLAgent.getID: our own messages are then
// recognised from the echo of what we sent, and sending isn't slowed down.
func TestBridgeWithoutGetID(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	viewer, stdin, stdout := newFakeViewer(t)
	viewer.noGetID = true
	viewer.start()
	sock := socketPath(t)
	go Run(ctx, stdin, stdout, testConfig(sock))
	recv(t, viewer.listens)

	ev := events{make(chan any, 100)}
	c := ipc.NewClient(sock, ev.emit)
	go c.Run(ctx)
	next[chat.SessionOpened](t, ev)

	viewer.chat("not me", otherID, 1)
	if m := next[chat.MessageReceived](t, ev); m.Message.Self {
		t.Fatal("someone else's message marked as ours")
	}

	start := time.Now()
	c.Send(chat.LocalSessionID, "hello from me")
	recv(t, viewer.sent)
	if el := time.Since(start); el > 2*time.Second {
		t.Fatalf("send took %v; a missing getID must not delay sending", el)
	}

	viewer.chat("hello from me", agentID, 1) // the echo
	if m := next[chat.MessageReceived](t, ev); !m.Message.Self {
		t.Fatal("echo of our message should be marked as ours")
	}
	viewer.chat("something else", agentID, 1) // typed in the viewer itself
	if m := next[chat.MessageReceived](t, ev); !m.Message.Self {
		t.Fatal("once learned, our ID should mark all our messages")
	}
}

// stubProvider is a minimal provider for testing slot selection and routing.
type stubProvider struct {
	name      string
	supported bool
	sent      chan string
}

func (s *stubProvider) Name() string { return s.name }
func (s *stubProvider) Probe(context.Context, provider.Viewer) error {
	if !s.supported {
		return fmt.Errorf("%w: test", provider.ErrUnsupported)
	}
	return nil
}
func (s *stubProvider) Run(ctx context.Context, h provider.Host) error {
	h.OpenSession(chat.Session{ID: s.name + ":1", Name: s.name, Kind: chat.KindIM})
	<-ctx.Done()
	return nil
}
func (s *stubProvider) Send(_ context.Context, id, text string) error {
	s.sent <- id + "=" + text
	return nil
}

// The first supported provider in a slot runs (so a future IM-API provider
// listed ahead of uiscrape takes over when the viewer supports it), and
// sends are routed to the provider that owns the session.
func TestSlotsPickFirstSupportedAndRouteSends(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	viewer, stdin, stdout := newFakeViewer(t)
	viewer.start()
	sock := socketPath(t)

	future := &stubProvider{name: "imapi", supported: false, sent: make(chan string, 1)}
	fallback := &stubProvider{name: "uiscrape", supported: true, sent: make(chan string, 1)}
	cfg := testConfig(sock)
	cfg.Slots = append(cfg.Slots, []provider.Provider{future, fallback})
	go Run(ctx, stdin, stdout, cfg)

	ev := events{make(chan any, 100)}
	c := ipc.NewClient(sock, ev.emit)
	go c.Run(ctx)
	ids := map[string]bool{}
	for len(ids) < 2 {
		ids[next[chat.SessionOpened](t, ev).Session.ID] = true
	}
	if !ids["uiscrape:1"] || !ids[chat.LocalSessionID] || ids["imapi:1"] {
		t.Fatalf("sessions = %v; want local chat and the fallback provider's", ids)
	}

	// The TUI is told which providers are in use (a reconnecting one gets
	// it in the snapshot, so check with a fresh client).
	ev2 := events{make(chan any, 100)}
	go ipc.NewClient(sock, ev2.emit).Run(ctx)
	want := map[string]bool{"localchat": true, "uiscrape": true}
	for {
		p := next[chat.Providers](t, ev2)
		got := map[string]bool{}
		for _, n := range p.Names {
			got[n] = true
		}
		if len(got) == len(want) && got["localchat"] && got["uiscrape"] {
			break
		}
		if got["imapi"] {
			t.Fatalf("providers = %v; imapi was unsupported", p.Names)
		}
	}

	c.Send("uiscrape:1", "routed")
	if got := recv(t, fallback.sent); got != "uiscrape:1=routed" {
		t.Fatalf("fallback got %q", got)
	}
	c.Send("nope:1", "lost")
	if m := next[chat.MessageReceived](t, ev); m.SessionID != "nope:1" || !m.Message.System {
		t.Fatalf("expected an error for an unknown session, got %+v", m)
	}
}

// historyProvider adds history after a live message has arrived.
type historyProvider struct{ ready chan struct{} }

func (historyProvider) Name() string                                 { return "hist" }
func (historyProvider) Probe(context.Context, provider.Viewer) error { return nil }
func (historyProvider) Send(context.Context, string, string) error   { return nil }
func (p historyProvider) Run(ctx context.Context, h provider.Host) error {
	h.OpenSession(chat.Session{ID: "hist:1", Name: "hist", Kind: chat.KindIM})
	<-p.ready
	h.AddMessage("hist:1", chat.Message{Text: "live"})
	h.AddHistory("hist:1", []chat.Message{{Text: "old 1"}, {Text: "old 2"}})
	<-ctx.Done()
	return nil
}

// History goes in front of what a session already has, both for connected
// TUIs (one batch) and in the snapshot for new ones.
func TestHistoryGoesFirst(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	viewer, stdin, stdout := newFakeViewer(t)
	viewer.start()
	sock := socketPath(t)
	hp := historyProvider{ready: make(chan struct{})}
	cfg := testConfig(sock)
	cfg.Slots = [][]provider.Provider{{hp}}
	go Run(ctx, stdin, stdout, cfg)

	ev := events{make(chan any, 100)}
	go ipc.NewClient(sock, ev.emit).Run(ctx)
	next[chat.SessionOpened](t, ev)
	close(hp.ready)
	if m := next[chat.MessageReceived](t, ev); m.Message.Text != "live" {
		t.Fatalf("live = %+v", m)
	}
	if h := next[chat.HistoryLoaded](t, ev); len(h.Messages) != 2 || h.Messages[0].Text != "old 1" {
		t.Fatalf("history = %+v", h)
	}

	ev2 := events{make(chan any, 100)}
	go ipc.NewClient(sock, ev2.emit).Run(ctx)
	h := next[chat.HistoryLoaded](t, ev2)
	var texts []string
	for _, m := range h.Messages {
		texts = append(texts, m.Text)
	}
	if strings.Join(texts, ",") != "old 1,old 2,live" {
		t.Fatalf("snapshot = %v", texts)
	}
}

// contactsStub is a provider that can list contacts and start chats.
type contactsStub struct{ stubProvider }

func (*contactsStub) Contacts(context.Context) ([]chat.Contact, error) {
	return []chat.Contact{{Kind: chat.ContactFriend, ID: "f1", Name: "Alice"}}, nil
}
func (*contactsStub) StartChat(_ context.Context, c chat.Contact) (string, error) {
	if c.ID != "f1" {
		return "", fmt.Errorf("unknown contact")
	}
	return "stub:f1", nil
}

func TestContactsAreRoutedToProvider(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	run := func(slots [][]provider.Provider) (*ipc.Client, events) {
		viewer, stdin, stdout := newFakeViewer(t)
		viewer.start()
		sock := socketPath(t)
		cfg := testConfig(sock)
		cfg.Slots = slots
		go Run(ctx, stdin, stdout, cfg)
		ev := events{make(chan any, 100)}
		c := ipc.NewClient(sock, ev.emit)
		go c.Run(ctx)
		next[chat.SessionOpened](t, ev)
		return c, ev
	}

	c, ev := run([][]provider.Provider{{localchat.New()}, {&contactsStub{stubProvider{name: "stub", supported: true}}}})
	next[chat.SessionOpened](t, ev) // the stub's own session
	c.RequestContacts()
	if got := next[chat.Contacts](t, ev); got.Err != "" || len(got.List) != 1 || got.List[0].Name != "Alice" {
		t.Fatalf("contacts = %+v", got)
	}
	c.StartChat(chat.Contact{Kind: chat.ContactFriend, ID: "f1", Name: "Alice"})
	if got := next[chat.ChatStarted](t, ev); got.Err != "" || got.SessionID != "stub:f1" {
		t.Fatalf("started = %+v", got)
	}
	c.StartChat(chat.Contact{ID: "nope"})
	if got := next[chat.ChatStarted](t, ev); got.Err == "" {
		t.Fatal("a failed start should report an error")
	}

	// With no provider that supports it, the TUI is told so.
	c2, ev2 := run([][]provider.Provider{{localchat.New()}})
	c2.RequestContacts()
	if got := next[chat.Contacts](t, ev2); got.Err == "" {
		t.Fatal("expected an error without a contacts provider")
	}
}

// The socket only appears once someone is logged in, in the socket folder,
// named after the account; probes say who it is without attaching.
func TestSocketNamedAfterAccountAfterLogin(t *testing.T) {
	dir := shortTempDir(t)
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("HOME", dir)
	t.Setenv("LocalAppData", dir)
	old := loginPoll
	loginPoll = 50 * time.Millisecond
	defer func() { loginPoll = old }()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	start := func() {
		viewer, stdin, stdout := newFakeViewer(t)
		viewer.account, viewer.loginAfter = "Alice Resident", 3
		viewer.start()
		cfg := testConfig("")
		go Run(ctx, stdin, stdout, cfg)
	}
	start()

	want := filepath.Join(ipc.SocketDir(), "alice.sock")
	time.Sleep(100 * time.Millisecond)
	if _, err := os.Stat(want); err == nil {
		t.Fatal("the socket must not exist before login")
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(want); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no socket at %s after login", want)
		}
		time.Sleep(20 * time.Millisecond)
	}

	b, err := ipc.Probe(want)
	if err != nil || b.Account != "Alice Resident" || b.Label() != "Ally (Alice Resident)" {
		t.Fatalf("probe = %+v, %v", b, err)
	}

	// A second viewer on the same account gets its own socket.
	start()
	deadline = time.Now().Add(5 * time.Second)
	for len(ipc.Discover(ipc.SocketDir())) < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("found %v", ipc.Discover(ipc.SocketDir()))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// On viewers without getAgent (such as the official one), the name comes
// from the login screen, and failing that the socket is named after the
// agent key.
func TestSocketNameOnOfficialViewer(t *testing.T) {
	dir := shortTempDir(t)
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("HOME", dir)
	t.Setenv("LocalAppData", dir)
	oldPoll, oldScreen := loginPoll, loginScreenPoll
	loginPoll, loginScreenPoll = 20*time.Millisecond, 20*time.Millisecond
	defer func() { loginPoll, loginScreenPoll = oldPoll, oldScreen }()

	for _, tc := range []struct{ screen, file, account string }{
		{"Bob Linden", "bob.linden.sock", "Bob Linden"},
		{"-", "agent-" + agentID.String()[:8] + ".sock", ""},
	} {
		ctx, cancel := context.WithCancel(context.Background())
		viewer, stdin, stdout := newFakeViewer(t)
		viewer.loginScreen, viewer.loginAfter = tc.screen, 3
		viewer.start()
		go Run(ctx, stdin, stdout, testConfig(""))

		want := filepath.Join(ipc.SocketDir(), tc.file)
		deadline := time.Now().Add(5 * time.Second)
		for {
			if b, err := ipc.Probe(want); err == nil {
				if b.Account != tc.account {
					t.Fatalf("%s: account = %q, want %q", tc.file, b.Account, tc.account)
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("no bridge at %s; found %v", want, ipc.Discover(ipc.SocketDir()))
			}
			time.Sleep(20 * time.Millisecond)
		}
		cancel()
		viewer.toBr.Close()
		time.Sleep(50 * time.Millisecond)
	}
}

// shortTempDir makes a temporary folder with a short path, removed after the
// test: socket paths are limited to about 104 bytes, and macOS's temp folder
// alone is around 50.
func shortTempDir(t *testing.T) string {
	t.Helper()
	base := ""
	if runtime.GOOS != "windows" {
		base = "/tmp"
	}
	dir, err := os.MkdirTemp(base, "lg")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}
