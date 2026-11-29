package ipc

import (
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSocketName(t *testing.T) {
	cases := map[string]string{
		"Alice Resident":   "alice.sock",
		"Bob Linden":       "bob.linden.sock",
		"carol  starbrook": "carol.starbrook.sock",
		"Weird/Name ü":     "weird_name._.sock",
	}
	for in, want := range cases {
		if got := SocketName(in, 42); got != want {
			t.Errorf("SocketName(%q) = %q, want %q", in, got, want)
		}
	}
	if got := SocketName("", 42); got != "viewer-42.sock" {
		t.Errorf("unknown account: %q", got)
	}
	if len(SocketName("a very long name that goes on and on and on forever Resident", 1)) > 45 {
		t.Error("socket names must stay short")
	}
}

// Discover skips socket files nobody is listening on.
func TestDiscoverSkipsStale(t *testing.T) {
	dir := shortTempDir(t)
	stale := filepath.Join(dir, "stale.sock")
	ln, err := net.Listen("unix", stale)
	if err != nil {
		t.Fatal(err)
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	ln.Close() // leaves the file behind, like a crashed bridge
	if got := Discover(dir); len(got) != 0 {
		t.Fatalf("Discover = %+v", got)
	}
}

func TestLabel(t *testing.T) {
	key := "0f3c1a2b-0000-4000-8000-0123456789ab"
	for b, want := range map[Bridge]string{
		{Path: "/x/alice.sock", Account: "Alice"}:                      "Alice",
		{Path: "/x/alice.sock", Account: "Alice", DisplayName: "Ally"}: "Ally (Alice)",
		{Path: "/x/" + key + ".sock"}:                                  "agent " + key,
		{Path: "/x/viewer-42.sock"}:                                    "viewer-42",
	} {
		if got := b.Label(); got != want {
			t.Errorf("Label(%+v) = %q, want %q", b, got, want)
		}
	}
}

// shortTempDir makes a temporary folder with a short path, removed after the
// test: socket paths are limited to about 104 bytes, and macOS's temp folder
// alone is around 50.
func shortTempDir(t *testing.T) string {
	t.Helper()
	base := ""
	if runtime.GOOS != "windows" {
		base = "/tmp"
	}
	dir, err := os.MkdirTemp(base, "lg")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}
