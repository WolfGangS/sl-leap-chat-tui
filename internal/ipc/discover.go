package ipc

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// MaxSocketPath is the longest socket path used. The systems' limits are
// 103 bytes (macOS) and 107 (Linux, Windows); this leaves some room.
const MaxSocketPath = 100

// AgentSocketName names the socket after an agent key, when the account's
// name isn't known: "agent-" and the key's first 8 characters, which is
// plenty to tell one's own accounts apart and keeps the path short.
func AgentSocketName(agentID string) string {
	return "agent-" + agentID[:min(8, len(agentID))] + ".sock"
}

// FitSocketPath shortens the file name in path (keeping ".sock") so the
// whole path is at most MaxSocketPath bytes. A folder too long to fit any
// name is returned as is; listening there then fails with an error.
func FitSocketPath(path string) string {
	if len(path) <= MaxSocketPath {
		return path
	}
	dir, base := filepath.Split(path)
	stem := strings.TrimSuffix(base, ".sock")
	room := MaxSocketPath - len(dir) - len(".sock")
	if room < 1 {
		return path
	}
	return dir + stem[:min(room, len(stem))] + ".sock"
}

// SocketName is the socket file name for a logged-in account: the account's
// username the way the viewer writes it in log file names ("Alice Resident"
// → "alice.resident", "bob Resident" → "bob"). If the account isn't known,
// it is "viewer-<pid>".
func SocketName(account string, pid int) string {
	name := Username(account)
	if name == "" {
		return fmt.Sprintf("viewer-%d.sock", pid)
	}
	return name + ".sock"
}

// Username turns an account name into its username form, keeping only
// characters that are safe in a file name.
func Username(account string) string {
	u := strings.ToLower(strings.Join(strings.Fields(account), "."))
	u = strings.TrimSuffix(u, ".resident")
	var b strings.Builder
	for _, r := range u {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	s := b.String()
	if len(s) > 32 { // socket paths are limited to about 104 bytes
		s = s[:32]
	}
	return s
}

// Bridge is a running bridge found in the socket folder.
type Bridge struct {
	Path        string
	Account     string // e.g. "Alice Resident"; empty if the viewer can't say
	DisplayName string
}

// Label is how a bridge is shown in the TUI's account tabs.
func (b Bridge) Label() string {
	switch {
	case b.Account != "" && b.DisplayName != "" && b.DisplayName != b.Account:
		return b.DisplayName + " (" + b.Account + ")"
	case b.Account != "":
		return b.Account
	}
	name := strings.TrimSuffix(filepath.Base(b.Path), ".sock")
	if key, ok := strings.CutPrefix(name, "agent-"); ok {
		return "agent " + key // named after the agent key
	}
	return name
}

// Discover lists the bridges listening in dir, asking each which account
// it belongs to. Socket files nobody listens on are skipped.
func Discover(dir string) []Bridge {
	paths, _ := filepath.Glob(filepath.Join(dir, "*.sock"))
	var out []Bridge
	for _, p := range paths {
		if b, err := Probe(p); err == nil {
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Label()) < strings.ToLower(out[j].Label()) })
	return out
}

// Probe asks the bridge at path which account it belongs to, without
// attaching to it.
func Probe(path string) (Bridge, error) {
	conn, err := net.DialTimeout("unix", path, 500*time.Millisecond)
	if err != nil {
		return Bridge{}, err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(2 * time.Second))
	if err := json.NewEncoder(conn).Encode(Frame{Type: TypeProbe, Version: Version}); err != nil {
		return Bridge{}, err
	}
	sc := bufio.NewScanner(conn)
	if !sc.Scan() {
		return Bridge{}, fmt.Errorf("no answer from %s", path)
	}
	var f Frame
	if err := json.Unmarshal(sc.Bytes(), &f); err != nil || f.Type != TypeHello {
		return Bridge{}, fmt.Errorf("unexpected answer from %s", path)
	}
	return Bridge{Path: path, Account: f.Account, DisplayName: f.DisplayName}, nil
}
