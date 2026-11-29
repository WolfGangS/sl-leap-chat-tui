// Package leap implements the plugin side of LEAP (LLSD Event API Plug-in),
// the protocol the Second Life viewer uses to talk to child processes it
// launches with --leap.
//
// Every message in either direction is framed as
//
//	<decimal byte length>:<serialized LLSD>
//
// and the LLSD is a map {"pump": <name>, "data": <event>}. The viewer sends
// binary LLSD (older viewers send notation); plugins must send notation.
//
// The first message from the viewer names this plugin's reply pump ("pump")
// and the command pump ("data.command") that offers LEAP operations such as
// "listen". Events posted to the reply pump, and to any pump we "listen" to,
// arrive on stdin.
package leap

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"sync"

	"sl-leap-chat-tui/internal/llsd"
)

// ErrViewerShutdown is returned when the viewer closes the connection.
var ErrViewerShutdown = errors.New("leap: viewer closed the connection")

// MaxMessage caps the size of one incoming message (64 MiB). Bigger
// messages are skipped (see Client.OnDrop) rather than decoded, keeping the
// stream in sync; a request whose reply is dropped times out.
var MaxMessage = 64 << 20

// errDropped marks a message that was read past without decoding.
var errDropped = errors.New("leap: message dropped")

// Event is one message received from the viewer.
type Event struct {
	Pump string // the pump the event was posted on
	Data any    // the event itself
}

// Client is a connection to the viewer.
type Client struct {
	r  *bufio.Reader
	w  io.Writer
	wm sync.Mutex

	replyPump   string
	commandPump string
	features    llsd.Map

	mu      sync.Mutex
	nextID  int
	pending map[int]chan llsd.Map

	events chan Event

	// OnDrop, if set, is called when an incoming message is skipped
	// because it is larger than MaxMessage or can't be decoded.
	OnDrop func(size int, reason error)
}

// Connect reads the viewer's initial message from r and returns a client
// that writes to w. In a real plugin r is os.Stdin and w is os.Stdout.
// Call Run to start receiving.
func Connect(r io.Reader, w io.Writer) (*Client, error) {
	c := &Client{
		r:       bufio.NewReaderSize(r, 64<<10),
		w:       w,
		pending: map[int]chan llsd.Map{},
		events:  make(chan Event, 256),
	}
	ev, err := c.read()
	if err != nil {
		return nil, fmt.Errorf("leap: reading initial message: %w", err)
	}
	data, _ := ev.Data.(llsd.Map)
	c.replyPump = ev.Pump
	c.commandPump = llsd.String(data, "command")
	c.features, _ = data["features"].(llsd.Map)
	if c.replyPump == "" || c.commandPump == "" {
		return nil, fmt.Errorf("leap: malformed initial message on pump %q (is this really the viewer?)", ev.Pump)
	}
	return c, nil
}

// ReplyPump is the name of this plugin's own pump.
func (c *Client) ReplyPump() string { return c.replyPump }

// CommandPump is the name of the pump offering LEAP operations (listen,
// getAPI, ...).
func (c *Client) CommandPump() string { return c.commandPump }

// Features returns the LEAP protocol features the viewer advertised.
func (c *Client) Features() llsd.Map { return c.features }

// Events delivers everything from the viewer that is not a reply to a
// Request. It is closed when Run returns.
func (c *Client) Events() <-chan Event { return c.events }

// Run reads from the viewer until the connection closes. Replies to Request
// calls are routed to their callers; everything else goes to Events.
func (c *Client) Run() error {
	defer close(c.events)
	defer c.failPending()
	for {
		ev, err := c.read()
		if errors.Is(err, errDropped) {
			continue
		}
		if err != nil {
			return err
		}
		if ev.Pump == c.replyPump {
			if data, ok := ev.Data.(llsd.Map); ok {
				if id, ok := data["reqid"].(int); ok && c.deliverReply(id, data) {
					continue
				}
			}
		}
		c.events <- ev
	}
}

func (c *Client) deliverReply(id int, data llsd.Map) bool {
	c.mu.Lock()
	ch, ok := c.pending[id]
	delete(c.pending, id)
	c.mu.Unlock()
	if ok {
		ch <- data
	}
	return ok
}

func (c *Client) failPending() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, ch := range c.pending {
		close(ch)
		delete(c.pending, id)
	}
}

// Send posts data to the named viewer pump without waiting for a reply.
func (c *Client) Send(pump string, data any) error {
	payload, err := llsd.MarshalNotation(llsd.Map{"pump": pump, "data": data})
	if err != nil {
		return err
	}
	c.wm.Lock()
	defer c.wm.Unlock()
	if _, err := fmt.Fprintf(c.w, "%d:", len(payload)); err != nil {
		return err
	}
	_, err = c.w.Write(payload)
	return err
}

// Request posts data to pump with "reply" and "reqid" filled in, and waits
// for the viewer's reply. If the reply carries an "error" key, it is returned
// as an error along with the reply.
//
// Only use this for operations that always reply; most LLEventAPI operations
// do when given a "reply" key.
func (c *Client) Request(ctx context.Context, pump string, data llsd.Map) (llsd.Map, error) {
	c.mu.Lock()
	c.nextID++
	id := c.nextID
	ch := make(chan llsd.Map, 1)
	c.pending[id] = ch
	c.mu.Unlock()

	req := make(llsd.Map, len(data)+2)
	for k, v := range data {
		req[k] = v
	}
	req["reply"] = c.replyPump
	req["reqid"] = id

	if err := c.Send(pump, req); err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, err
	}

	select {
	case reply, ok := <-ch:
		if !ok {
			return nil, ErrViewerShutdown
		}
		if msg := llsd.String(reply, "error"); msg != "" {
			return reply, fmt.Errorf("leap: %s.%s: %s", pump, llsd.String(data, "op"), msg)
		}
		return reply, nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, ctx.Err()
	}
}

// Listen asks the viewer to forward every event posted on the source pump
// to this plugin. They arrive on Events with Pump set to source. listener
// must be unique per source pump.
func (c *Client) Listen(ctx context.Context, source, listener string) error {
	reply, err := c.Request(ctx, c.commandPump, llsd.Map{
		"op":       "listen",
		"source":   source,
		"listener": listener,
	})
	if err != nil {
		return err
	}
	if ok, _ := reply["status"].(bool); !ok {
		return fmt.Errorf("leap: could not listen to %q as %q (name already in use?)", source, listener)
	}
	return nil
}

// read reads and decodes one framed message.
func (c *Client) read() (Event, error) {
	n, err := c.readLength()
	if err != nil {
		return Event{}, err
	}
	if n > MaxMessage {
		if _, err := io.CopyN(io.Discard, c.r, int64(n)); err != nil {
			return Event{}, ErrViewerShutdown
		}
		c.dropped(n, fmt.Errorf("%d bytes is over the %d byte limit", n, MaxMessage))
		return Event{}, errDropped
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(c.r, buf); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return Event{}, ErrViewerShutdown
		}
		return Event{}, err
	}
	v, err := llsd.Unmarshal(buf)
	if err != nil {
		// The frame was read whole, so the stream is still in sync.
		c.dropped(n, err)
		return Event{}, errDropped
	}
	m, ok := v.(llsd.Map)
	if !ok {
		c.dropped(n, fmt.Errorf("expected a map, got %T", v))
		return Event{}, errDropped
	}
	pump, _ := m["pump"].(string)
	return Event{Pump: pump, Data: m["data"]}, nil
}

func (c *Client) dropped(n int, reason error) {
	if c.OnDrop != nil {
		c.OnDrop(n, reason)
	}
}

func (c *Client) readLength() (int, error) {
	var digits []byte
	for {
		b, err := c.r.ReadByte()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return 0, ErrViewerShutdown
			}
			return 0, err
		}
		if b == ':' {
			break
		}
		if b < '0' || b > '9' || len(digits) >= 10 {
			return 0, fmt.Errorf("leap: bad length prefix %q", append(digits, b))
		}
		digits = append(digits, b)
	}
	n, err := strconv.Atoi(string(digits))
	if err != nil {
		return 0, fmt.Errorf("leap: bad message length %q", digits)
	}
	return n, nil
}
