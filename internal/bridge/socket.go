package bridge

// Listening on the TUI socket. (Platform specifics are in socket_*.go.)

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"
)

// listenProbe reports whether something is listening on path.
func listenProbe(path string) (bool, error) {
	conn, err := net.DialTimeout("unix", path, time.Second)
	if err != nil {
		return false, err
	}
	conn.Close()
	return true, nil
}

// listenUnix listens on path, replacing a stale socket file but refusing to
// run if another bridge is already listening there.
func listenUnix(path string) (net.Listener, error) {
	if busy, _ := listenProbe(path); busy {
		return nil, fmt.Errorf("another sl-leap-chat-tui bridge is already listening on %s", path)
	}
	if fi, err := os.Lstat(path); err == nil {
		if !isSocketFile(fi) {
			return nil, fmt.Errorf("%s exists and is not a socket", path)
		}
		os.Remove(path) // left behind by a bridge that didn't exit cleanly
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := restrictSocket(path); err != nil {
		ln.Close()
		return nil, err
	}
	return ln, nil
}
