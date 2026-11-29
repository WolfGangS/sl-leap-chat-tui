//go:build windows

package ipc

import (
	"os"
	"path/filepath"
)

// SocketDir is the folder bridges put their sockets in, one per logged-in
// account: %LocalAppData%\sl-leap-chat-tui, which is per-user and the same for the
// viewer and a terminal. Windows 10 (1803) and later support Unix domain
// sockets.
func SocketDir() string {
	if dir, err := os.UserCacheDir(); err == nil {
		return filepath.Join(dir, "sl-leap-chat-tui")
	}
	return filepath.Join(os.TempDir(), "sl-leap-chat-tui")
}
