package bridge

import (
	"context"
	"log"
	"sync"

	"sl-leap-chat-tui/internal/leap"
	"sl-leap-chat-tui/internal/llsd"
)

// viewer adapts the LEAP client to provider.Viewer, routing events from
// listened-to pumps to their subscribers.
type viewer struct {
	lc *leap.Client

	mu   sync.Mutex
	subs map[string][]chan llsd.Map
	apis map[string]map[string]bool // api → ops, from getAPI
	n    int
}

func newViewer(lc *leap.Client) *viewer {
	return &viewer{lc: lc, subs: map[string][]chan llsd.Map{}, apis: map[string]map[string]bool{}}
}

func (v *viewer) Request(ctx context.Context, pump string, data llsd.Map) (llsd.Map, error) {
	return v.lc.Request(ctx, pump, data)
}

func (v *viewer) Post(pump string, data llsd.Map) error {
	return v.lc.Send(pump, data)
}

func (v *viewer) Subscribe(ctx context.Context, pump string) (<-chan llsd.Map, error) {
	v.mu.Lock()
	v.n++
	listener := "sl-leap-chat-tui." + v.lc.ReplyPump()
	first := len(v.subs[pump]) == 0
	ch := make(chan llsd.Map, 256)
	v.subs[pump] = append(v.subs[pump], ch)
	v.mu.Unlock()

	// One viewer-side listener per pump, shared by all subscribers.
	// Listener names are global per pump, so include our unique reply pump.
	if first {
		if err := v.lc.Listen(ctx, pump, listener); err != nil {
			v.unsubscribe(pump, ch)
			return nil, err
		}
	}
	context.AfterFunc(ctx, func() { v.unsubscribe(pump, ch) })
	return ch, nil
}

func (v *viewer) unsubscribe(pump string, ch chan llsd.Map) {
	v.mu.Lock()
	defer v.mu.Unlock()
	subs := v.subs[pump]
	for i, c := range subs {
		if c == ch {
			v.subs[pump] = append(subs[:i], subs[i+1:]...)
			close(ch)
			return
		}
	}
}

// dispatch delivers an event to the subscribers of its pump. Subscribers
// that fall behind lose events rather than stalling the whole bridge.
func (v *viewer) dispatch(ev leap.Event, logger *log.Logger) {
	data, ok := ev.Data.(llsd.Map)
	if !ok {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	subs := v.subs[ev.Pump]
	if len(subs) == 0 {
		if msg := llsd.String(data, "error"); msg != "" {
			logger.Printf("viewer reported an error: %s", msg)
		}
		return
	}
	for _, ch := range subs {
		select {
		case ch <- data:
		default:
			logger.Printf("dropping an event from %s: subscriber too slow", ev.Pump)
		}
	}
}

// HasOp reports whether the viewer's API has an operation, using the
// command pump's getAPI (cached per API).
func (v *viewer) HasOp(ctx context.Context, api, op string) (bool, error) {
	v.mu.Lock()
	ops, ok := v.apis[api]
	v.mu.Unlock()
	if !ok {
		reply, err := v.lc.Request(ctx, v.lc.CommandPump(), llsd.Map{"op": "getAPI", "api": api})
		if err != nil {
			return false, err
		}
		ops = map[string]bool{}
		list, _ := reply["ops"].([]any)
		for _, o := range list {
			if m, ok := o.(llsd.Map); ok {
				ops[llsd.String(m, "name")] = true
			}
		}
		v.mu.Lock()
		v.apis[api] = ops
		v.mu.Unlock()
	}
	return ops[op], nil
}
