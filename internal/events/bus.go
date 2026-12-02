package events

import (
	"context"
	"sync"
	"sync/atomic"
)

// DefaultBuffer is how many events a subscriber can fall behind by before
// further events are dropped for it.
const DefaultBuffer = 256

// Bus delivers published events to every subscriber. Publish never blocks
// (it is called from the UI), so a subscriber that falls more than its
// buffer behind misses events; Dropped counts them.
type Bus struct {
	mu   sync.Mutex
	subs map[*Subscription]struct{}
}

// NewBus creates an empty bus.
func NewBus() *Bus { return &Bus{subs: map[*Subscription]struct{}{}} }

// Subscription is one subscriber's feed.
type Subscription struct {
	// C carries the events, in the order they were published. It is closed
	// when the subscription ends (its context is cancelled).
	C <-chan Event

	c       chan Event
	dropped atomic.Uint64
}

// Dropped is how many events this subscriber missed because its buffer was
// full.
func (s *Subscription) Dropped() uint64 { return s.dropped.Load() }

// Subscribe starts a feed of every event published from now on, until ctx
// is cancelled. buffer <= 0 means DefaultBuffer.
func (b *Bus) Subscribe(ctx context.Context, buffer int) *Subscription {
	if buffer <= 0 {
		buffer = DefaultBuffer
	}
	c := make(chan Event, buffer)
	s := &Subscription{C: c, c: c}
	b.mu.Lock()
	b.subs[s] = struct{}{}
	b.mu.Unlock()
	context.AfterFunc(ctx, func() {
		b.mu.Lock()
		delete(b.subs, s)
		close(s.c)
		b.mu.Unlock()
	})
	return s
}

// Publish sends e to every subscriber without waiting. A nil Bus ignores it.
func (b *Bus) Publish(e Event) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for s := range b.subs {
		select {
		case s.c <- e:
		default:
			s.dropped.Add(1)
		}
	}
}

// Module is something that runs alongside the TUI and reacts to events,
// such as a bridge to a Discord or Telegram bot.
type Module interface {
	// Name identifies the module in error messages.
	Name() string
	// Run subscribes to bus and handles events until ctx is cancelled.
	Run(ctx context.Context, bus *Bus) error
}
