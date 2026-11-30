package provider

import (
	"strings"
	"sync"
	"time"
)

// SentLog remembers recently sent texts so their echoes can be recognised.
type SentLog struct {
	mu    sync.Mutex
	items []sent
}

type sent struct {
	text string
	at   time.Time
}

// EchoWindow is how long after sending an echo is expected.
const EchoWindow = 30 * time.Second

// Add records that text was just sent.
func (l *SentLog) Add(text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.expireLocked()
	l.items = append(l.items, sent{text: strings.TrimSpace(text), at: time.Now()})
}

// Match reports whether text matches something sent recently, consuming
// the match so a repeated line from someone else isn't mistaken for ours.
func (l *SentLog) Match(text string) bool {
	text = strings.TrimSpace(text)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.expireLocked()
	for i, s := range l.items {
		if s.text == text {
			l.items = append(l.items[:i], l.items[i+1:]...)
			return true
		}
	}
	return false
}

func (l *SentLog) expireLocked() {
	keep := l.items[:0]
	for _, s := range l.items {
		if time.Since(s.at) < EchoWindow {
			keep = append(keep, s)
		}
	}
	l.items = keep
}
