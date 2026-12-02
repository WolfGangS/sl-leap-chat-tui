// Package chatlog is a module that writes every chat message to a log file
// per account, named after it ("Alice Resident.log"), in the user's data
// folder (see DefaultDir).
package chatlog

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"sl-leap-chat-tui/internal/events"
)

// Name is the module's key in the settings file.
const Name = "chatlog"

// Module writes chat logs into its Dir.
type Module struct {
	// Dir is the folder the logs go in; empty means DefaultDir().
	Dir string

	files map[string]*os.File // by file name
}

// New creates the module, logging to DefaultDir().
func New() *Module { return &Module{} }

func (m *Module) Name() string { return Name }

// DefaultDir is where chat logs go:
//
//   - Linux:   $XDG_DATA_HOME/sl-leap-chat-tui (~/.local/share/sl-leap-chat-tui)
//   - macOS:   ~/Library/Application Support/sl-leap-chat-tui/Chat Logs
//   - Windows: %AppData%\sl-leap-chat-tui\Chat Logs
//
// On macOS and Windows the app's folder also holds the settings file, so
// the logs get a folder of their own.
func DefaultDir() (string, error) {
	switch runtime.GOOS {
	case "windows", "darwin":
		dir, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(dir, "sl-leap-chat-tui", "Chat Logs"), nil
	}
	if dir := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(dir) {
		return filepath.Join(dir, "sl-leap-chat-tui"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "sl-leap-chat-tui"), nil
}

// Run logs messages until ctx is cancelled. It fails if a log can't be
// written.
func (m *Module) Run(ctx context.Context, bus *events.Bus) error {
	dir := m.Dir
	if dir == "" {
		var err error
		if dir, err = DefaultDir(); err != nil {
			return fmt.Errorf("no folder for chat logs: %w", err)
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	m.files = map[string]*os.File{}
	defer func() {
		for _, f := range m.files {
			f.Close()
		}
	}()

	sub := bus.Subscribe(ctx, 1024)
	for e := range sub.C {
		msg, ok := e.(events.Message)
		if !ok {
			continue
		}
		if err := m.write(dir, msg); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func (m *Module) write(dir string, msg events.Message) error {
	name := FileName(msg.Account)
	f := m.files[name]
	if f == nil {
		var err error
		f, err = os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
		if err != nil {
			return err
		}
		m.files[name] = f
	}
	_, err := f.WriteString(Line(msg))
	return err
}

// FileName is the log file for an account: its name ("Alice Resident.log"),
// or its UUID if the viewer couldn't say who's logged in. Demo accounts get
// " (demo)" added so they can't mix with real logs.
func FileName(a events.Account) string {
	name := a.Name
	if name == "" {
		name = a.UUID
	}
	if name == "" {
		name = "unknown account"
	}
	name = strings.Map(func(r rune) rune {
		if r < ' ' || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '_'
		}
		return r
	}, name)
	if a.Demo {
		name += " (demo)"
	}
	return name + ".log"
}

// Line formats a message as one log entry:
//
//	[2026-12-01 18:04:05] [IM Carol Starbrook] Carol Starbrook: hi
//
// An emote reads "Carol Starbrook waves". The lines of a multi-line message
// after the first are indented.
func Line(msg events.Message) string {
	when := msg.Time
	if when.IsZero() {
		when = time.Now()
	}
	sep := ": "
	if msg.Emote {
		sep = " "
	}
	text := strings.ReplaceAll(strings.TrimRight(msg.Message, "\n"), "\n", "\n    ")
	return fmt.Sprintf("[%s] [%s] %s%s%s\n", when.Local().Format("2006-01-02 15:04:05"), conversation(msg), msg.From.Name, sep, text)
}

// conversation names where a message was said.
func conversation(msg events.Message) string {
	switch msg.Type {
	case events.ChatLocal:
		return "Local"
	case events.ChatIM:
		other := msg.From
		if msg.Self {
			other = msg.To
		}
		return "IM " + other.Name
	case events.ChatGroup:
		return "Group " + msg.To.Name
	case events.ChatConference:
		return "Conference " + msg.To.Name
	}
	return string(msg.Type)
}
