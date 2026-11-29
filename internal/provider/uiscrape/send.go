package uiscrape

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"sl-leap-chat-tui/internal/chat"
	"sl-leap-chat-tui/internal/llsd"
)

// uiSettle is how long to let the viewer process a UI action before looking
// at the result. The viewer handles LEAP requests between frames.
const uiSettle = 150 * time.Millisecond

func (p *Provider) Send(ctx context.Context, sessionID, text string) error {
	s := p.session(sessionID)
	if s == nil {
		return errors.New("this conversation is no longer open in the viewer")
	}
	if s.Kind == chat.KindGroup {
		return p.sendGroup(ctx, s, text)
	}
	if !p.cfg.UISend {
		return errors.New("sending to IMs is turned off (bridge started with --no-ui-send); the viewer's LEAP API can only send to groups")
	}
	p.sendMu.Lock()
	defer p.sendMu.Unlock()
	return p.sendViaUI(ctx, s, text)
}

// sendGroup uses GroupChat.sendGroupIM, which needs the group's ID.
func (p *Provider) sendGroup(ctx context.Context, s *session, text string) error {
	p.mu.Lock()
	gid, ok := p.groups[s.Name]
	p.mu.Unlock()
	if !ok {
		return fmt.Errorf("don't know the ID of group %q", s.Name)
	}
	p.sent.Add(text)
	rctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	_, err := p.v.Request(rctx, "GroupChat", llsd.Map{"op": "sendGroupIM", "group_id": gid, "message": text})
	return err
}

// sendViaUI types text into the conversation's input box in the viewer and
// presses Enter. Enter is only pressed after confirming the text is in that
// conversation's box, so a misplaced click can't send it anywhere else.
func (p *Provider) sendViaUI(ctx context.Context, s *session, text string) error {
	if strings.Contains(text, "\n") {
		return errors.New("multi-line messages can't be sent to IMs through the viewer UI")
	}
	w, err := p.findWindow(ctx, s)
	if err != nil {
		return err
	}
	if draft := w.editor.text(); draft != "" {
		return errors.New("this conversation has an unsent draft in the viewer; send or clear it there first")
	}
	if !w.editor.VisibleChain {
		if w, err = p.bringToFront(ctx, s); err != nil {
			return err
		}
	}

	if err := p.click(ctx, w.editor.Rect); err != nil {
		return err
	}
	if err := p.windowOp(ctx, llsd.Map{"op": "pasteText", "text": text}); err != nil {
		return err
	}
	sleep(ctx, uiSettle)

	w, err = p.findWindow(ctx, s)
	if err != nil {
		return err
	}
	if got := strings.TrimSpace(w.editor.text()); got != strings.TrimSpace(text) {
		return fmt.Errorf("couldn't put the text into the conversation's input box, so nothing was sent"+
			" (UI scale %.2f; if that's wrong, set it with --ui-scale). Check the viewer for stray text", p.scale)
	}

	p.sent.Add(text)
	if err := p.windowOp(ctx, llsd.Map{"op": "keyDown", "keysym": "Enter"}); err != nil {
		return err
	}
	return p.windowOp(ctx, llsd.Map{"op": "keyUp", "keysym": "Enter"})
}

// findWindow takes a snapshot and returns the session's window.
func (p *Provider) findWindow(ctx context.Context, s *session) (imWindow, error) {
	tree, err := p.snapshot(ctx)
	if err != nil {
		return imWindow{}, err
	}
	p.mu.Lock()
	known := *s
	p.mu.Unlock()
	for _, w := range findIMWindows(tree, p.isGroup) {
		if sameConversation(&known, w) && w.editor != nil {
			return w, nil
		}
	}
	return imWindow{}, errors.New("this conversation's window isn't open in the viewer")
}

// bringToFront makes the conversation's input box visible: it opens the
// Conversations window if needed and selects the conversation in its list.
func (p *Provider) bringToFront(ctx context.Context, s *session) (imWindow, error) {
	container, err := p.snapshot(ctx)
	if err != nil || !container.VisibleChain {
		// showInstance is a void operation: the viewer never replies to it,
		// so post it and look at the result instead of waiting.
		if err := p.v.Post("LLFloaterReg", llsd.Map{"op": "showInstance", "name": "im_container"}); err != nil {
			return imWindow{}, fmt.Errorf("couldn't open the Conversations window: %w", err)
		}
		sleep(ctx, uiSettle)
		if container, err = p.snapshot(ctx); err != nil || !container.VisibleChain {
			return imWindow{}, errors.New("couldn't open the viewer's Conversations window")
		}
	}

	item, err := listItem(container, s.Name)
	if err != nil {
		return imWindow{}, err
	}
	if err := p.click(ctx, item.Rect); err != nil {
		return imWindow{}, err
	}
	sleep(ctx, uiSettle)

	w, err := p.findWindow(ctx, s)
	if err != nil {
		return imWindow{}, err
	}
	if !w.editor.VisibleChain {
		return imWindow{}, errors.New("couldn't bring this conversation to the front in the viewer")
	}
	return w, nil
}

// listItem finds the conversation's entry in the Conversations list. Each
// entry has a "conversation_title" text box showing the conversation's
// display name, which can differ from the window title (e.g. "Alice" vs
// "Alice (alice.resident)"), so a unique partial match is accepted too.
func listItem(container *node, name string) (*node, error) {
	titles := container.collect(func(n *node) bool { return n.Name == "conversation_title" && n.VisibleChain })
	var partial []*node
	for _, t := range titles {
		label := strings.TrimSpace(t.text())
		switch {
		case label == "":
		case label == name:
			return t, nil
		case strings.Contains(name, label) || strings.Contains(label, name):
			partial = append(partial, t)
		}
	}
	switch len(partial) {
	case 1:
		return partial[0], nil
	case 0:
		return nil, errors.New("couldn't find this conversation in the viewer's Conversations list" +
			" (is the list collapsed?)")
	}
	return nil, errors.New("several conversations in the viewer's list match this name; select it in the viewer and try again")
}

// click left-clicks the center of r. LLWindow takes window pixel
// coordinates; view rects are in UI units, so scale them.
func (p *Provider) click(ctx context.Context, r rect) error {
	if r.empty() {
		return errors.New("target has no size on screen")
	}
	scale := p.uiScale(ctx)
	cx, cy := r.center()
	x, y := int(math.Round(float64(cx)*scale)), int(math.Round(float64(cy)*scale))
	for _, op := range []string{"mouseDown", "mouseUp"} {
		if err := p.windowOp(ctx, llsd.Map{"op": op, "button": "LEFT", "x": x, "y": y}); err != nil {
			return err
		}
	}
	sleep(ctx, uiSettle)
	return nil
}

// uiScale returns the UI-to-pixel scale: Config.UIScale, else the viewer's
// UIScaleFactor setting. (The viewer also multiplies in the system's DPI
// scale, which LEAP can't see; the paste check catches a wrong guess.)
func (p *Provider) uiScale(ctx context.Context) float64 {
	if p.cfg.UIScale > 0 {
		p.scale = p.cfg.UIScale
		return p.scale
	}
	if p.scale > 0 {
		return p.scale
	}
	p.scale = 1
	rctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	reply, err := p.v.Request(rctx, "LLViewerControl", llsd.Map{"op": "get", "group": "Global", "key": "UIScaleFactor"})
	if err == nil {
		if f, ok := reply["value"].(float64); ok && f > 0 {
			p.scale = f
		}
	}
	return p.scale
}

func (p *Provider) windowOp(ctx context.Context, data llsd.Map) error {
	rctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	if _, err := p.v.Request(rctx, "LLWindow", data); err != nil {
		return fmt.Errorf("LLWindow.%s: %w", llsd.String(data, "op"), err)
	}
	return nil
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-time.After(d):
	case <-ctx.Done():
	}
}
