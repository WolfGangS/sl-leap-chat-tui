package bridge

// Waiting for a login, and naming the TUI socket after the account.

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"sl-leap-chat-tui/internal/ipc"
	"sl-leap-chat-tui/internal/llsd"
)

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
			name = ipc.AgentSocketName(agentID) // when the name isn't known
		}
		path = ipc.FitSocketPath(filepath.Join(dir, name))
		if busy, _ := listenProbe(path); busy {
			// Another viewer is logged in to the same account. Keep the pid
			// when shortening, so the two still differ.
			stem := strings.TrimSuffix(filepath.Base(path), ".sock")
			suffix := fmt.Sprintf("-%d.sock", os.Getpid())
			path = filepath.Join(dir, stem+suffix)
			if over := len(path) - ipc.MaxSocketPath; over > 0 && over < len(stem) {
				path = filepath.Join(dir, stem[:len(stem)-over]+suffix)
			}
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
