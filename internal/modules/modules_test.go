package modules

import (
	"context"
	"errors"
	"testing"
	"time"

	"sl-leap-chat-tui/internal/events"
)

type fake struct {
	started chan struct{}
	fail    chan error
}

func (f *fake) Name() string { return "fake" }

func (f *fake) Run(ctx context.Context, bus *events.Bus) error {
	f.started <- struct{}{}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-f.fail:
		return err
	}
}

func TestManager(t *testing.T) {
	f := &fake{started: make(chan struct{}, 4), fail: make(chan error)}
	ctx, cancel := context.WithCancel(context.Background())
	failed := make(chan error, 1)
	m := NewManager(ctx, events.NewBus(), []Def{{Name: "fake", New: func() events.Module { return f }}},
		func(name string, err error) { failed <- err })

	if err := m.SetEnabled("nope", true); err == nil {
		t.Fatal("unknown module should be an error")
	}
	m.SetEnabled("fake", true)
	m.SetEnabled("fake", true) // already running: no second copy
	<-f.started
	if !m.Running("fake") {
		t.Fatal("should be running")
	}
	m.SetEnabled("fake", false)
	waitFor(t, func() bool { return !m.Running("fake") })

	// A module that fails is reported and no longer running.
	m.SetEnabled("fake", true)
	<-f.started
	f.fail <- errors.New("disk full")
	if err := <-failed; err.Error() != "disk full" {
		t.Fatalf("reported %v", err)
	}
	waitFor(t, func() bool { return !m.Running("fake") })
	if len(f.started) != 0 {
		t.Fatal("started more than once per enable")
	}

	m.SetEnabled("fake", true)
	<-f.started
	cancel()
	m.Wait()
	select {
	case err := <-failed:
		t.Fatalf("stopping isn't a failure: %v", err)
	default:
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
	}
}

func TestAvailable(t *testing.T) {
	defs := Available()
	if len(defs) != 2 || defs[0].Name != "chatlog" || defs[1].Name != "eventlog" || defs[1].New() == nil {
		t.Fatalf("Available = %+v", defs)
	}
}
