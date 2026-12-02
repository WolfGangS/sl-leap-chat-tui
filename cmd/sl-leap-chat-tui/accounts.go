package main

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"sl-leap-chat-tui/internal/chat"
	"sl-leap-chat-tui/internal/dummy"
	"sl-leap-chat-tui/internal/events"
	"sl-leap-chat-tui/internal/ipc"
	"sl-leap-chat-tui/internal/tui"
)

// rescanEvery is how often the socket folder is checked for viewers that
// started or quit.
const rescanEvery = 2 * time.Second

// goneAfter is how many scans in a row a bridge must be missing before its
// tab is removed, so a slow answer doesn't drop it.
const goneAfter = 2

// runAccounts keeps the UI's account tabs in step with the running
// bridges: one connection per bridge found in dir, or just fixed if set.
func runAccounts(ctx context.Context, p *tea.Program, bus *events.Bus, dir, fixed string) {
	type entry struct {
		cancel  context.CancelFunc
		label   string
		missing int
	}
	known := map[string]*entry{}

	for ctx.Err() == nil {
		var found []ipc.Bridge
		if fixed != "" {
			b, err := ipc.Probe(fixed)
			if err != nil {
				b = ipc.Bridge{Path: fixed}
			}
			found = []ipc.Bridge{b}
		} else {
			found = ipc.Discover(dir)
		}

		seen := map[string]bool{}
		for _, b := range found {
			seen[b.Path] = true
			label := b.Label()
			if label == "" || label == "." {
				label = strings.TrimSuffix(filepath.Base(b.Path), ".sock")
			}
			if e := known[b.Path]; e != nil {
				e.missing = 0
				if e.label != label {
					e.label = label
					p.Send(tui.BridgeAdded{ID: b.Path, Label: label})
				}
				continue
			}
			cctx, cancel := context.WithCancel(ctx)
			id := b.Path
			c := ipc.NewClient(id, feedAccount(p, bus, id))
			known[id] = &entry{cancel: cancel, label: label}
			p.Send(tui.BridgeAdded{ID: id, Label: label, Backend: tui.Backend{
				Send: c.Send, RequestContacts: c.RequestContacts, StartChat: c.StartChat,
			}})
			go c.Run(cctx)
		}
		for path, e := range known {
			if seen[path] {
				continue
			}
			if e.missing++; e.missing >= goneAfter {
				e.cancel()
				delete(known, path)
				p.Send(tui.BridgeRemoved{ID: path})
			}
		}

		select {
		case <-ctx.Done():
		case <-time.After(rescanEvery):
		}
	}
}

// runDemo feeds the UI two fake accounts, to try it without a viewer.
func runDemo(ctx context.Context, p *tea.Program, bus *events.Bus) {
	demo := []chat.AccountInfo{
		{Account: "Alice Resident", DisplayName: "Ally", AgentID: "a11ce000-0000-4000-8000-00000000000a", Demo: true},
		{Account: "Bob Linden", AgentID: "b0b00000-0000-4000-8000-00000000000b", Demo: true},
	}
	for _, acct := range demo {
		name := ipc.Bridge{Account: acct.Account, DisplayName: acct.DisplayName}.Label()
		id := "demo:" + name
		emit := feedAccount(p, bus, id)
		emit(acct)
		b := dummy.New(emit)
		p.Send(tui.BridgeAdded{ID: id, Label: name, Backend: tui.Backend{
			Send: b.Send, RequestContacts: b.RequestContacts, StartChat: b.StartChat,
		}})
		go b.Run(ctx)
	}
}

// feedAccount returns the function an account's backend passes its chat.*
// events to: they go to the UI, and to a tracker that publishes module
// events on bus.
func feedAccount(p *tea.Program, bus *events.Bus, id string) func(any) {
	tr := events.NewTracker(bus, id)
	return func(v any) {
		tr.Observe(v)
		p.Send(tui.FromBridge{ID: id, Msg: v})
	}
}
