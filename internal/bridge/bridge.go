// Package bridge is the part of sl-leap-chat-tui that the viewer launches as a LEAP
// plugin. It talks LEAP to the viewer over stdin/stdout, runs the providers
// that turn viewer state into conversations, and serves those to TUI
// clients over a local Unix socket.
//
// stdout belongs to the LEAP protocol: nothing else may write to it. Logs go
// to stderr, which the viewer copies into its log file.
package bridge

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"sl-leap-chat-tui/internal/chat"
	"sl-leap-chat-tui/internal/ipc"
	"sl-leap-chat-tui/internal/leap"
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
