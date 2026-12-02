package ipc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"sl-leap-chat-tui/internal/chat"
)

// ErrNotConnected is returned by Send while no bridge is connected.
var ErrNotConnected = errors.New("not connected to the viewer")

// retryInterval is how often the client retries connecting to the bridge.
const retryInterval = 2 * time.Second

// Client connects the TUI to a bridge, reconnecting as needed. Everything
// it receives is translated into chat events and passed to emit.
type Client struct {
	path string
	emit func(any)

	mu   sync.Mutex
	conn net.Conn
	enc  *json.Encoder
}

// NewClient creates a client for the bridge socket at path. emit is called
// from the client's goroutine with chat.* events.
func NewClient(path string, emit func(any)) *Client {
	return &Client{path: path, emit: emit}
}

// Run connects and reconnects until ctx is cancelled.
func (c *Client) Run(ctx context.Context) {
	wasConnected := false
	for ctx.Err() == nil {
		conn, err := (&net.Dialer{}).DialContext(ctx, "unix", c.path)
		if err != nil {
			detail := fmt.Sprintf("waiting for the viewer (bridge socket %s)", c.path)
			if wasConnected {
				detail = "viewer disconnected; " + detail
			}
			c.emit(chat.Status{Connected: false, Detail: detail})
			select {
			case <-ctx.Done():
			case <-time.After(retryInterval):
			}
			continue
		}
		wasConnected = true
		c.serve(ctx, conn)
	}
}

func (c *Client) serve(ctx context.Context, conn net.Conn) {
	c.mu.Lock()
	c.conn, c.enc = conn, json.NewEncoder(conn)
	conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	err := c.enc.Encode(Frame{Type: TypeAttach, Version: Version})
	c.mu.Unlock()
	if err != nil {
		conn.Close()
		return
	}

	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer func() {
		stop()
		conn.Close()
		c.mu.Lock()
		c.conn, c.enc = nil, nil
		c.mu.Unlock()
	}()

	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 64<<10), MaxFrame)
	for sc.Scan() {
		var f Frame
		if err := json.Unmarshal(sc.Bytes(), &f); err != nil {
			continue // ignore garbage rather than dropping the connection
		}
		c.handle(f)
	}
}

func (c *Client) handle(f Frame) {
	switch f.Type {
	case TypeHello:
		if f.Version != Version {
			c.emit(chat.Status{Connected: false, Detail: fmt.Sprintf(
				"bridge speaks protocol v%d, this TUI speaks v%d; rebuild both", f.Version, Version)})
			return
		}
		detail := "connected to the viewer"
		if f.Account != "" {
			detail = "connected to the viewer, logged in as " + f.Account
		}
		c.emit(chat.AccountInfo{Account: f.Account, DisplayName: f.DisplayName, AgentID: f.AgentID})
		c.emit(chat.Status{Connected: true, Detail: detail})
	case TypeReset:
		c.emit(chat.Reset{})
	case TypeSessionOpened:
		if f.Session != nil {
			c.emit(chat.SessionOpened{Session: *f.Session})
		}
	case TypeSessionClosed:
		c.emit(chat.SessionClosed{ID: f.SessionID})
	case TypeMessage:
		if f.Message != nil {
			c.emit(chat.MessageReceived{SessionID: f.SessionID, Message: *f.Message})
		}
	case TypeHistory:
		c.emit(chat.HistoryLoaded{SessionID: f.SessionID, Messages: f.Messages})
	case TypeContacts:
		c.emit(chat.Contacts{List: f.Contacts, Err: f.Error})
	case TypeChatStarted:
		c.emit(chat.ChatStarted{SessionID: f.SessionID, Err: f.Error})
	case TypeProviders:
		c.emit(chat.Providers{Names: f.Providers})
	case TypeError:
		c.emit(chat.MessageReceived{SessionID: f.SessionID, Message: chat.Message{
			Author: "sl-leap-chat-tui", Text: "⚠ " + f.Error, Time: time.Now(), System: true,
		}, Notice: true})
	}
}

// Send asks the bridge to send text to a session.
func (c *Client) Send(sessionID, text string) error {
	return c.write(Frame{Type: TypeSend, SessionID: sessionID, Text: text})
}

// RequestContacts asks the bridge for the contact list; it arrives as
// chat.Contacts.
func (c *Client) RequestContacts() error { return c.write(Frame{Type: TypeContacts}) }

// StartChat asks the bridge to open a conversation; the answer arrives as
// chat.ChatStarted.
func (c *Client) StartChat(ct chat.Contact) error {
	return c.write(Frame{Type: TypeStartChat, Contact: &ct})
}

func (c *Client) write(f Frame) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.enc == nil {
		return ErrNotConnected
	}
	c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return c.enc.Encode(f)
}
