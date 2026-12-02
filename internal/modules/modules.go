// Package modules lists the modules the TUI can run (see events.Module)
// and starts and stops them as they are enabled and disabled in the
// settings.
package modules

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"sl-leap-chat-tui/internal/events"
	"sl-leap-chat-tui/internal/modules/chatlog"
	"sl-leap-chat-tui/internal/modules/eventlog"
)

// Def describes a module.
type Def struct {
	Name        string // its key in the settings file
	Title       string // shown in the settings window
	Description string // likewise
	New         func() events.Module
}

// Available lists every module, in the order the settings window shows
// them. New modules are added here.
func Available() []Def {
	logs, eventLog := "the user's data folder", eventlog.FileName
	if dir, err := chatlog.DefaultDir(); err == nil {
		logs = shortPath(dir)
	}
	if path, err := eventlog.DefaultPath(); err == nil {
		eventLog = shortPath(path)
	}
	return []Def{
		{
			Name:        chatlog.Name,
			Title:       "Chat log",
			Description: "Log chat, a file per account, in " + logs,
			New:         func() events.Module { return chatlog.New() },
		},
		{
			Name:        eventlog.Name,
			Title:       "Event log",
			Description: "Log every event as JSON lines to " + eventLog,
			New:         func() events.Module { return eventlog.New() },
		},
	}
}

// shortPath writes a path in the home folder as ~/... (not on Windows,
// where ~ means nothing).
func shortPath(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || runtime.GOOS == "windows" {
		return p
	}
	if rel, err := filepath.Rel(home, p); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return filepath.Join("~", rel)
	}
	return p
}

// Manager runs the enabled modules.
type Manager struct {
	ctx   context.Context
	bus   *events.Bus
	defs  map[string]Def
	onErr func(name string, err error)

	mu      sync.Mutex
	running map[string]*run
	wg      sync.WaitGroup
}

type run struct{ cancel context.CancelFunc }

// NewManager creates a manager for defs, whose modules subscribe to bus and
// stop when ctx is cancelled. onErr is called (from the module's goroutine)
// when a module stops with an error.
func NewManager(ctx context.Context, bus *events.Bus, defs []Def, onErr func(name string, err error)) *Manager {
	m := &Manager{ctx: ctx, bus: bus, defs: map[string]Def{}, onErr: onErr, running: map[string]*run{}}
	for _, d := range defs {
		m.defs[d.Name] = d
	}
	return m
}

// SetEnabled starts or stops the named module. Starting a running module or
// stopping a stopped one does nothing.
func (m *Manager) SetEnabled(name string, on bool) error {
	d, ok := m.defs[name]
	if !ok {
		return fmt.Errorf("no module %q", name)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.running[name]
	switch {
	case !on && r != nil:
		r.cancel()
		delete(m.running, name)
	case on && r == nil:
		ctx, cancel := context.WithCancel(m.ctx)
		r = &run{cancel: cancel}
		m.running[name] = r
		mod := d.New()
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			err := mod.Run(ctx, m.bus)
			cancel()
			m.mu.Lock()
			if m.running[name] == r {
				delete(m.running, name)
			}
			m.mu.Unlock()
			if err != nil && !errors.Is(err, context.Canceled) && m.onErr != nil {
				m.onErr(name, err)
			}
		}()
	}
	return nil
}

// Running reports whether the named module is running.
func (m *Manager) Running(name string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.running[name] != nil
}

// Wait waits for every module to stop (after the manager's context is
// cancelled).
func (m *Manager) Wait() { m.wg.Wait() }
