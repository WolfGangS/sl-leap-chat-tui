// Package bridge is the part of sl-leap-chat-tui that the viewer launches as a LEAP
// plugin. It talks LEAP to the viewer over stdin/stdout, runs the providers
// that turn viewer state into conversations, and serves those to TUI
// clients over a local Unix socket.
//
// stdout belongs to the LEAP protocol: nothing else may write to it. Logs go
// to stderr, which the viewer copies into its log file.
package bridge

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"sl-leap-chat-tui/internal/chat"
	"sl-leap-chat-tui/internal/ipc"
	"sl-leap-chat-tui/internal/leap"
	"sl-leap-chat-tui/internal/llsd"
	"sl-leap-chat-tui/internal/provider"
)

// Config configures a bridge.
type Config struct {
	// SocketPath is where to listen. If empty, the socket goes in
	// ipc.SocketDir(), named after the logged-in account. Either way it is
	// only created once someone is logged in.
	SocketPath   string
	HistoryLimit int         // messages kept per session for reconnecting TUIs (0: no limit)
	Log          *log.Logger // defaults to stderr

	// Slots lists the providers to run. Each slot is a list of
	// alternatives in order of preference; the first whose Probe succeeds
	// is run. For example {{localchat}, {imapi, uiscrape}}.
	Slots [][]provider.Provider
}

type client struct {
	conn net.Conn
	out  chan ipc.Frame
}

type outgoing struct {
	sessionID string
	text      string
	from      *client
}

// running is a provider that passed its probe.
type running struct {
	p      provider.Provider
	outbox chan outgoing
}

// Bridge holds the state shared between the viewer, providers and TUIs.
type Bridge struct {
	cfg      Config
	log      *log.Logger
	viewer   *viewer
	identity provider.Identity

	mu       sync.Mutex
	sessions []chat.Session
	owner    map[string]*running // session ID → provider
	history  map[string][]chat.Message
	clients  map[*client]struct{}
	account  string     // the logged-in account, e.g. "Alice Resident"
	display  string     // its display name
	active   []string   // names of the running providers, in slot order
	runs     []*running // the running providers, in slot order
}

// Run connects to the viewer over in/out (the plugin's stdin/stdout), then
// runs providers and serves TUI clients until the viewer goes away or ctx
// is cancelled.
func Run(ctx context.Context, in io.Reader, out io.Writer, cfg Config) error {
	if cfg.Log == nil {
		cfg.Log = log.New(os.Stderr, "sl-leap-chat-tui: ", 0)
	}
	lc, err := leap.Connect(in, out)
	if err != nil {
		return err
	}
	lc.OnDrop = func(n int, reason error) {
		cfg.Log.Printf("skipped a message from the viewer: %v", reason)
	}
	b := &Bridge{
		cfg:     cfg,
		log:     cfg.Log,
		viewer:  newViewer(lc),
		owner:   map[string]*running{},
		history: map[string][]chat.Message{},
		clients: map[*client]struct{}{},
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	runErr := make(chan error, 1)
	go func() { runErr <- lc.Run() }()

	// The TUI socket appears once someone is logged in: a viewer at the
	// login screen has nothing to offer it.
	listening := make(chan net.Listener, 1)
	go b.listenWhenLoggedIn(ctx, listening)
	defer func() {
		select {
		case ln := <-listening:
			ln.Close()
			os.Remove(ln.Addr().String())
		default:
		}
	}()
	for _, slot := range cfg.Slots {
		go b.runSlot(ctx, slot)
	}

	for {
		select {
		case ev, ok := <-lc.Events():
			if !ok {
				err := <-runErr
				if errors.Is(err, leap.ErrViewerShutdown) {
					b.log.Printf("viewer closed the connection; exiting")
					return nil
				}
				return err
			}
			b.viewer.dispatch(ev, b.log)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// loginPoll is how often the bridge checks whether someone has logged in.
var loginPoll = 2 * time.Second

// listenWhenLoggedIn waits for a login, then opens the TUI socket (named
// after the account unless Config.SocketPath is set), passes the listener
// to Run for cleanup, and serves TUIs.
func (b *Bridge) listenWhenLoggedIn(ctx context.Context, listening chan<- net.Listener) {
	account, display, agentID, ok := b.waitForLogin(ctx)
	if !ok {
		return
	}
	b.mu.Lock()
	b.account, b.display = account, display
	b.mu.Unlock()

	path := b.cfg.SocketPath
	if path == "" {
		dir := ipc.SocketDir()
		name := ipc.SocketName(account, os.Getpid())
		if account == "" && agentID != "" {
			name = agentID + ".sock" // the agent key, when the name isn't known
		}
		path = filepath.Join(dir, name)
		if busy, _ := listenProbe(path); busy {
			// Another viewer is logged in to the same account.
			path = filepath.Join(dir, fmt.Sprintf("%s-%d.sock", strings.TrimSuffix(name, ".sock"), os.Getpid()))
		}
	}
	ln, err := listenUnix(path)
	if err != nil {
		b.log.Printf("can't open the TUI socket: %v", err)
		return
	}
	listening <- ln
	who := account
	switch {
	case who == "" && agentID != "":
		who = "agent " + agentID + " (the viewer can't say its name)"
	case who == "":
		who = "an account the viewer can't name"
	}
	b.log.Printf("logged in as %s; TUI socket %s", who, path)
	b.acceptLoop(ctx, ln)
}

// waitForLogin polls the viewer until someone is logged in. It returns the
// account name from the best source the viewer has:
//
//  1. IMSessions.getAgent (viewers with sl-leap-chat-tui's viewer patch);
//  2. the login screen's username field, read with LLWindow.getInfo while
//     nobody is logged in (it is gone afterwards), with LLAgent.getID
//     telling when the login happened;
//  3. nothing, but LLAgent.getID's agent key.
//
// Viewers with neither getAgent nor getID can't report logins, so the
// socket opens straight away.
func (b *Bridge) waitForLogin(ctx context.Context) (account, display, agentID string, ok bool) {
	hasAgent, _ := b.viewer.HasOp(ctx, "IMSessions", "getAgent")
	hasID, _ := b.viewer.HasOp(ctx, "LLAgent", "getID")
	canRead, _ := b.viewer.HasOp(ctx, "LLWindow", "getInfo")
	if !hasAgent && !hasID {
		b.log.Printf("this viewer can't report logins; opening the TUI socket now")
		return "", "", "", true
	}
	poll := loginPoll
	if !hasAgent && canRead {
		poll = loginScreenPoll // catch the name before the login screen goes
	}
	var seen string // the last name seen on the login screen
	for {
		rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		var reply llsd.Map
		var err error
		if hasAgent {
			reply, err = b.viewer.Request(rctx, "IMSessions", llsd.Map{"op": "getAgent"})
		} else {
			reply, err = b.viewer.Request(rctx, "LLAgent", llsd.Map{"op": "getID"})
		}
		cancel()
		if err == nil {
			if id, _ := reply["id"].(llsd.UUID); !id.IsZero() {
				b.identity.SetID(id.String())
				if hasAgent {
					return llsd.String(reply, "username"), llsd.String(reply, "display_name"), id.String(), true
				}
				return seen, "", id.String(), true
			}
		}
		if !hasAgent && canRead {
			if name := b.loginScreenName(ctx); name != "" {
				seen = name
			}
		}
		select {
		case <-ctx.Done():
			return "", "", "", false
		case <-time.After(poll):
		}
	}
}

// loginScreenPoll is how often the login screen is read while nobody is
// logged in.
var loginScreenPoll = 500 * time.Millisecond

// loginScreenName reads the username on the viewer's login screen: the
// saved account picked in its list (current_selection, the name as the
// viewer shows it, e.g. "Alice" or "Bob Linden"), else what's typed. It
// returns "" once the login screen is gone.
func (b *Bridge) loginScreenName(ctx context.Context) string {
	rctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	info, err := b.viewer.Request(rctx, "LLWindow", llsd.Map{"op": "getInfo", "path": "//username_combo"})
	if err != nil {
		return ""
	}
	if visible, _ := info["visible_chain"].(bool); !visible {
		return ""
	}
	if name := strings.TrimSpace(llsd.String(info, "current_selection")); name != "" {
		return name
	}
	return strings.TrimSpace(llsd.String(info, "value"))
}

// runSlot runs the first provider in slot that the viewer supports.
func (b *Bridge) runSlot(ctx context.Context, slot []provider.Provider) {
	var reasons []string
	for _, p := range slot {
		pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		err := p.Probe(pctx, b.viewer)
		cancel()
		if err != nil {
			reasons = append(reasons, fmt.Sprintf("%s: %v", p.Name(), err))
			continue
		}
		b.log.Printf("using %s", p.Name())
		r := &running{p: p, outbox: make(chan outgoing, 32)}
		go b.sendLoop(ctx, r)
		h := &host{b: b, r: r}
		b.setRunning(r, true)
		if err := p.Run(ctx, h); err != nil && ctx.Err() == nil {
			b.log.Printf("%s stopped: %v", p.Name(), err)
		}
		b.setRunning(r, false)
		return
	}
	if len(reasons) > 0 && ctx.Err() == nil {
		b.log.Printf("no provider available (%s)", strings.Join(reasons, "; "))
	}
}

// setRunning records a provider starting or stopping and tells the TUIs.
func (b *Bridge) setRunning(r *running, on bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var runs []*running
	for _, x := range b.runs {
		if x != r {
			runs = append(runs, x)
		}
	}
	if on {
		runs = append(runs, r)
	}
	b.runs = runs
	b.active = b.active[:0]
	for _, x := range runs {
		b.active = append(b.active, x.p.Name())
	}
	b.broadcastLocked(ipc.Frame{Type: ipc.TypeProviders, Providers: b.providersLocked()})
}

// contactsProvider returns the first running provider that can list
// contacts and start conversations.
func (b *Bridge) contactsProvider() provider.Contacts {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, r := range b.runs {
		if c, ok := r.p.(provider.Contacts); ok {
			return c
		}
	}
	return nil
}

// handleContacts answers a TUI's contacts or start_chat request. It runs
// on its own goroutine, as both talk to the viewer.
func (b *Bridge) handleContacts(ctx context.Context, c *client, f ipc.Frame) {
	answer := ipc.Frame{Type: ipc.TypeContacts}
	if f.Type == ipc.TypeStartChat {
		answer.Type = ipc.TypeChatStarted
	}
	cp := b.contactsProvider()
	switch {
	case cp == nil:
		answer.Error = "starting conversations isn't available with this viewer"
	case f.Type == ipc.TypeContacts:
		list, err := cp.Contacts(ctx)
		answer.Contacts = list
		if err != nil {
			answer.Error = err.Error()
		}
	case f.Contact == nil:
		answer.Error = "no contact given"
	default:
		sid, err := cp.StartChat(ctx, *f.Contact)
		answer.SessionID = sid
		if err != nil {
			answer.Error = err.Error()
			b.log.Printf("starting a conversation with %q failed: %v", f.Contact.Name, err)
		}
	}
	b.replyFrame(c, answer)
}

// providersLocked returns a copy of the active provider names.
func (b *Bridge) providersLocked() []string { return append([]string{}, b.active...) }

// sendLoop forwards outgoing messages to one provider, one at a time.
func (b *Bridge) sendLoop(ctx context.Context, r *running) {
	for {
		select {
		case o := <-r.outbox:
			if err := r.p.Send(ctx, o.sessionID, o.text); err != nil && ctx.Err() == nil {
				b.log.Printf("%s: sending to %q failed: %v", r.p.Name(), o.sessionID, err)
				b.replyError(o.from, o.sessionID, err.Error())
			}
		case <-ctx.Done():
			return
		}
	}
}

// ---- provider → TUI ----

// host is the provider.Host given to one running provider.
type host struct {
	b *Bridge
	r *running
}

func (h *host) Viewer() provider.Viewer      { return h.b.viewer }
func (h *host) Identity() *provider.Identity { return &h.b.identity }
func (h *host) Logf(f string, a ...any)      { h.b.log.Printf(h.r.p.Name()+": "+f, a...) }

func (h *host) OpenSession(s chat.Session) {
	b := h.b
	b.mu.Lock()
	defer b.mu.Unlock()
	if o := b.owner[s.ID]; o != nil && o != h.r {
		return // another provider's session
	}
	b.owner[s.ID] = h.r
	for i, existing := range b.sessions {
		if existing.ID == s.ID {
			if existing == s {
				return
			}
			b.sessions[i] = s
			b.broadcastLocked(ipc.Frame{Type: ipc.TypeSessionOpened, Session: &s})
			return
		}
	}
	b.sessions = append(b.sessions, s)
	b.broadcastLocked(ipc.Frame{Type: ipc.TypeSessionOpened, Session: &s})
}

func (h *host) CloseSession(id string) {
	b := h.b
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.owner[id] != h.r {
		return
	}
	delete(b.owner, id)
	delete(b.history, id)
	for i, s := range b.sessions {
		if s.ID == id {
			b.sessions = append(b.sessions[:i], b.sessions[i+1:]...)
			break
		}
	}
	b.broadcastLocked(ipc.Frame{Type: ipc.TypeSessionClosed, SessionID: id})
}

func (h *host) AddMessage(sessionID string, msg chat.Message) {
	b := h.b
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.owner[sessionID] != h.r {
		return // not open, or not ours
	}
	b.history[sessionID] = b.trimLocked(append(b.history[sessionID], msg))
	b.broadcastLocked(ipc.Frame{Type: ipc.TypeMessage, SessionID: sessionID, Message: &msg})
}

func (h *host) AddHistory(sessionID string, msgs []chat.Message) {
	b := h.b
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.owner[sessionID] != h.r || len(msgs) == 0 {
		return
	}
	b.history[sessionID] = b.trimLocked(append(append([]chat.Message{}, msgs...), b.history[sessionID]...))
	b.broadcastLocked(ipc.Frame{Type: ipc.TypeHistory, SessionID: sessionID, Messages: msgs})
}

// trimLocked applies Config.HistoryLimit, dropping the oldest messages.
func (b *Bridge) trimLocked(h []chat.Message) []chat.Message {
	if over := len(h) - b.cfg.HistoryLimit; b.cfg.HistoryLimit > 0 && over > 0 {
		return append(h[:0:0], h[over:]...)
	}
	return h
}

// broadcastLocked queues f for every client. Clients that can't keep up are
// disconnected; they get a full snapshot when they reconnect.
func (b *Bridge) broadcastLocked(f ipc.Frame) {
	for c := range b.clients {
		select {
		case c.out <- f:
		default:
			b.log.Printf("TUI client too slow; disconnecting it")
			c.conn.Close()
		}
	}
}

// ---- TUI clients ----

func (b *Bridge) acceptLoop(ctx context.Context, ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() == nil && !errors.Is(err, net.ErrClosed) {
				b.log.Printf("accept: %v", err)
			}
			return
		}
		go b.serveClient(ctx, conn)
	}
}

func (b *Bridge) serveClient(ctx context.Context, conn net.Conn) {
	c := &client{conn: conn, out: make(chan ipc.Frame, 4096)}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()

	// Take the snapshot and register the client atomically, so no live
	// frame is missed or duplicated. The snapshot (which holds whole
	// histories) is written first, then live frames queued meanwhile.
	// The client says first whether it attaches or only asks who this is.
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 64<<10), ipc.MaxFrame)
	var first ipc.Frame
	if !sc.Scan() || json.Unmarshal(sc.Bytes(), &first) != nil {
		conn.Close()
		return
	}
	conn.SetReadDeadline(time.Time{})
	if first.Type == ipc.TypeProbe {
		json.NewEncoder(conn).Encode(b.hello())
		conn.Close()
		return
	}
	if first.Type != ipc.TypeAttach {
		conn.Close()
		return
	}

	b.mu.Lock()
	snapshot := []ipc.Frame{
		b.helloLocked(),
		{Type: ipc.TypeReset},
		{Type: ipc.TypeProviders, Providers: b.providersLocked()},
	}
	for _, s := range b.sessions {
		snapshot = append(snapshot, ipc.Frame{Type: ipc.TypeSessionOpened, Session: &s})
		if h := b.history[s.ID]; len(h) > 0 {
			snapshot = append(snapshot, ipc.Frame{Type: ipc.TypeHistory, SessionID: s.ID, Messages: append([]chat.Message{}, h...)})
		}
	}
	b.clients[c] = struct{}{}
	n := len(b.sessions)
	b.mu.Unlock()
	b.log.Printf("TUI connected (%d open conversations)", n)

	go b.writeClient(c, snapshot)
	b.readClient(ctx, c, sc)
	b.log.Printf("TUI disconnected")

	b.mu.Lock()
	delete(b.clients, c)
	close(c.out)
	b.mu.Unlock()
	conn.Close()
}

func (b *Bridge) writeClient(c *client, snapshot []ipc.Frame) {
	enc := json.NewEncoder(c.conn)
	for _, f := range snapshot {
		c.conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
		if err := enc.Encode(f); err != nil {
			c.conn.Close()
			for range c.out {
			}
			return
		}
	}
	for f := range c.out {
		c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if err := enc.Encode(f); err != nil {
			c.conn.Close()
			for range c.out { // drain until serveClient closes the channel
			}
			return
		}
	}
}

func (b *Bridge) hello() ipc.Frame {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.helloLocked()
}

func (b *Bridge) helloLocked() ipc.Frame {
	return ipc.Frame{Type: ipc.TypeHello, Version: ipc.Version, Account: b.account, DisplayName: b.display}
}

func (b *Bridge) readClient(ctx context.Context, c *client, sc *bufio.Scanner) {
	for sc.Scan() {
		var f ipc.Frame
		if err := json.Unmarshal(sc.Bytes(), &f); err != nil {
			continue
		}
		if f.Type == ipc.TypeContacts || f.Type == ipc.TypeStartChat {
			go b.handleContacts(ctx, c, f)
			continue
		}
		if f.Type != ipc.TypeSend {
			continue
		}
		text := strings.TrimSpace(f.Text)
		if text == "" {
			continue
		}
		b.mu.Lock()
		r := b.owner[f.SessionID]
		b.mu.Unlock()
		if r == nil {
			b.replyError(c, f.SessionID, "this conversation is no longer open in the viewer")
			continue
		}
		select {
		case r.outbox <- outgoing{sessionID: f.SessionID, text: text, from: c}:
		default:
			b.replyError(c, f.SessionID, "too many messages queued; slow down")
		}
	}
}

func (b *Bridge) replyError(c *client, sessionID, msg string) {
	b.replyFrame(c, ipc.Frame{Type: ipc.TypeError, SessionID: sessionID, Error: msg})
}

// replyFrame sends f to one client, if it's still connected.
func (b *Bridge) replyFrame(c *client, f ipc.Frame) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.clients[c]; !ok {
		return
	}
	select {
	case c.out <- f:
	default:
	}
}

// listenProbe reports whether something is listening on path.
func listenProbe(path string) (bool, error) {
	conn, err := net.DialTimeout("unix", path, time.Second)
	if err != nil {
		return false, err
	}
	conn.Close()
	return true, nil
}

// listenUnix listens on path, replacing a stale socket file but refusing to
// run if another bridge is already listening there.
func listenUnix(path string) (net.Listener, error) {
	if busy, _ := listenProbe(path); busy {
		return nil, fmt.Errorf("another sl-leap-chat-tui bridge is already listening on %s", path)
	}
	if fi, err := os.Lstat(path); err == nil {
		if !isSocketFile(fi) {
			return nil, fmt.Errorf("%s exists and is not a socket", path)
		}
		os.Remove(path) // left behind by a bridge that didn't exit cleanly
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := restrictSocket(path); err != nil {
		ln.Close()
		return nil, err
	}
	return ln, nil
}
