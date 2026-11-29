//go:build !windows

package bridge

import "os"

func isSocketFile(fi os.FileInfo) bool { return fi.Mode()&os.ModeSocket != 0 }

// restrictSocket makes the socket usable by its owner only.
func restrictSocket(path string) error { return os.Chmod(path, 0o600) }
