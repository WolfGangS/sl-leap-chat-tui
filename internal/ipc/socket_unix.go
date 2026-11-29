//go:build !windows

package ipc

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// SocketDir is the folder bridges put their sockets in, one per logged-in
// account. It must come out the same for the viewer (which may be started
// from the desktop) and for a terminal, so it avoids variables only shells
// have:
//
//   - Linux: $XDG_RUNTIME_DIR/sl-leap-chat-tui (set for desktop sessions too), else
//     /tmp/sl-leap-chat-tui-<uid>
//   - macOS: ~/Library/Caches/sl-leap-chat-tui
//
// Socket paths are limited to about 104 bytes, so these stay short.
func SocketDir() string {
	if runtime.GOOS == "darwin" {
		if dir, err := os.UserCacheDir(); err == nil {
			return filepath.Join(dir, "sl-leap-chat-tui")
		}
		return filepath.Join(os.TempDir(), fmt.Sprintf("sl-leap-chat-tui-%d", os.Getuid()))
	}
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		return filepath.Join(dir, "sl-leap-chat-tui")
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("sl-leap-chat-tui-%d", os.Getuid()))
}
