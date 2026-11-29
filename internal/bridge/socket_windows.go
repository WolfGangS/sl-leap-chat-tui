//go:build windows

package bridge

import "os"

// isSocketFile recognises a Unix domain socket file. Windows stores them as
// reparse points, which Go reports as a socket or, on older versions, as an
// irregular file.
func isSocketFile(fi os.FileInfo) bool {
	return fi.Mode()&(os.ModeSocket|os.ModeIrregular) != 0
}

// restrictSocket does nothing on Windows: the socket lives in the user's
// own %LocalAppData%, whose permissions already keep other users out, and
// Windows has no Unix file modes to set.
func restrictSocket(string) error { return nil }
