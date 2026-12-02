// Package eventlog is a module that writes every event on the bus to
// event.log.jsonl, one JSON object per line (see DefaultPath).
package eventlog

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"

	"sl-leap-chat-tui/internal/events"
	"sl-leap-chat-tui/internal/modules/chatlog"
	"sl-leap-chat-tui/internal/settings"
)

// Name is the module's key in the settings file.
const Name = "eventlog"

// FileName is the log's file name.
const FileName = "event.log.jsonl"

// Module appends events to a JSON lines file.
type Module struct {
	// Path is the file written; empty means DefaultPath().
	Path string
}

// New creates the module, logging to DefaultPath().
func New() *Module { return &Module{} }

func (m *Module) Name() string { return Name }

// DefaultPath is where the event log goes: next to the chat logs on Linux
// (~/.local/share/sl-leap-chat-tui), and next to the settings file on macOS
// and Windows.
func DefaultPath() (string, error) {
	dir, err := settings.Dir()
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" {
		dir, err = chatlog.DefaultDir()
	}
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, FileName), nil
}

// Run logs events until ctx is cancelled. It fails if the log can't be
// written.
func (m *Module) Run(ctx context.Context, bus *events.Bus) error {
	path := m.Path
	if path == "" {
		var err error
		if path, err = DefaultPath(); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()

	sub := bus.Subscribe(ctx, 1024)
	for e := range sub.C {
		line, err := json.Marshal(e)
		if err != nil {
			return err
		}
		// One write per line, so a line is never split by another writer.
		if _, err := f.Write(append(line, '\n')); err != nil {
			return err
		}
	}
	return ctx.Err()
}
