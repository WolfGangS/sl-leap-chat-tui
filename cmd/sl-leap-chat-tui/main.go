// Command sl-leap-chat-tui is a terminal chat client for the Second Life viewer.
//
//	sl-leap-chat-tui [--socket PATH]          run the TUI (connects to a bridge)
//	sl-leap-chat-tui bridge [--socket PATH]   run as the viewer's LEAP plugin
//	sl-leap-chat-tui demo                     run the TUI with fake data
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/term"

	"sl-leap-chat-tui/internal/bridge"
	"sl-leap-chat-tui/internal/ipc"
	"sl-leap-chat-tui/internal/provider"
	"sl-leap-chat-tui/internal/provider/imapi"
	"sl-leap-chat-tui/internal/provider/localchat"
	"sl-leap-chat-tui/internal/provider/uiscrape"
	"sl-leap-chat-tui/internal/settings"
	"sl-leap-chat-tui/internal/tui"
)

// version is set by release builds (-ldflags "-X main.version=v1.2.3").
var version = "dev"

const usage = `sl-leap-chat-tui %s: terminal chat for the Second Life viewer

Usage:
  sl-leap-chat-tui [--socket PATH]
      Run the chat TUI. Without --socket it connects to every logged-in
      viewer and shows each account as a tab.
  sl-leap-chat-tui bridge [--socket PATH] [bridge options]
      The LEAP plugin, launched by the viewer:
      --leap "sl-leap-chat-tui bridge". Its socket opens once you're
      logged in, named after the account.
  sl-leap-chat-tui demo
      Run the TUI with fake data, no viewer.
  sl-leap-chat-tui version
      Print the version.

Bridge options (IMs use the viewer's IMSessions API where it has one,
otherwise they are read from the viewer UI, which is experimental):
  --no-scrape            don't fall back to reading IMs from the viewer UI
                         when the viewer has no IMSessions API
  --no-ui-send           never drive the viewer UI to send IMs/conferences
                         (group chats are still sent through the API)
  --ui-scale N           UI scale for clicks, if the viewer's UIScaleFactor
                         setting doesn't match (e.g. HiDPI screens)
  --scrape-interval D    how often to poll the viewer UI (default 1.5s)

Sockets: %s
`

func main() {
	flag.Usage = func() { fmt.Fprintf(os.Stderr, usage, version, ipc.SocketDir()) }
	if len(os.Args) > 1 && (os.Args[1] == "version" || os.Args[1] == "--version" || os.Args[1] == "-version") {
		fmt.Println("sl-leap-chat-tui", version)
		return
	}

	cmd, args := "tui", os.Args[1:]
	if len(args) > 0 && (args[0] == "bridge" || args[0] == "demo" || args[0] == "tui") {
		cmd, args = args[0], args[1:]
	}
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	fs.Usage = flag.Usage
	socket := fs.String("socket", "", "bridge socket path")
	var scrape uiscrape.Config
	noScrape := false
	if cmd == "bridge" {
		fs.BoolVar(&noScrape, "no-scrape", false, "")
		noUISend := fs.Bool("no-ui-send", false, "")
		fs.Float64Var(&scrape.UIScale, "ui-scale", 0, "")
		fs.DurationVar(&scrape.Interval, "scrape-interval", 0, "")
		fs.Parse(args)
		scrape.UISend = !*noUISend
	} else {
		fs.Parse(args)
	}
	if fs.NArg() > 0 {
		flag.Usage()
		os.Exit(2)
	}

	var err error
	switch cmd {
	case "bridge":
		err = runBridge(*socket, bridgeSlots(noScrape, scrape))
	case "demo":
		err = runTUI("", func(ctx context.Context, p *tea.Program) { runDemo(ctx, p) })
	default:
		dir := ipc.SocketDir()
		waiting := fmt.Sprintf("Waiting for a logged-in viewer running the sl-leap-chat-tui bridge (looking in %s).", dir)
		if *socket != "" {
			waiting = "Connecting to " + *socket + "…"
		}
		err = runTUI(waiting, func(ctx context.Context, p *tea.Program) {
			runAccounts(ctx, p, dir, *socket)
		})
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "sl-leap-chat-tui:", err)
		os.Exit(1)
	}
}

// bridgeSlots lists the providers the bridge runs. In each slot the first
// provider the viewer supports wins, so a provider for a viewer with a real
// IM API belongs ahead of uiscrape in the second slot.
func bridgeSlots(noScrape bool, scrape uiscrape.Config) [][]provider.Provider {
	slots := [][]provider.Provider{{localchat.New()}}
	if !noScrape {
		slots = append(slots, []provider.Provider{imapi.New(), uiscrape.New(scrape)})
	} else {
		slots = append(slots, []provider.Provider{imapi.New()})
	}
	return slots
}

// runBridge runs the LEAP plugin. Its stdin/stdout are the viewer's pipes.
func runBridge(socket string, slots [][]provider.Provider) error {
	if term.IsTerminal(os.Stdin.Fd()) {
		return errors.New(`"bridge" is started by the viewer, not by hand: launch the viewer with --leap "sl-leap-chat-tui bridge", then run plain "sl-leap-chat-tui" in a terminal`)
	}
	detachConsole()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := bridge.Run(ctx, os.Stdin, os.Stdout, bridge.Config{SocketPath: socket, Slots: slots})
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

// runTUI runs the UI. feed connects it to its backends (it gets the
// program to send events to) and runs until ctx is cancelled.
func runTUI(waiting string, feed func(context.Context, *tea.Program)) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := tui.NewMulti(waiting)
	if path, err := settings.Path(); err == nil {
		cfg, err := settings.Load(path)
		if err != nil {
			// A broken file shouldn't stop the app; it's replaced on save.
			fmt.Fprintf(os.Stderr, "sl-leap-chat-tui: ignoring settings: %v\n", err)
		}
		warnings := tui.UseSettings(cfg)
		m = m.WithSettings(path, func(name string, colours settings.Palette) error {
			cfg.Theme, cfg.Colors = name, &colours
			return settings.Save(path, cfg)
		}, warnings...)
	}
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
	go feed(ctx, p)
	_, err := p.Run()
	return err
}
