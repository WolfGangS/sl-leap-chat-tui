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
	"sync"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/term"

	"sl-leap-chat-tui/internal/bridge"
	"sl-leap-chat-tui/internal/events"
	"sl-leap-chat-tui/internal/ipc"
	"sl-leap-chat-tui/internal/modules"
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
		err = runTUI("", func(ctx context.Context, p *tea.Program, bus *events.Bus) { runDemo(ctx, p, bus) })
	default:
		dir := ipc.SocketDir()
		waiting := fmt.Sprintf("Waiting for a logged-in viewer running the sl-leap-chat-tui bridge (looking in %s).", dir)
		if *socket != "" {
			waiting = "Connecting to " + *socket + "…"
		}
		err = runTUI(waiting, func(ctx context.Context, p *tea.Program, bus *events.Bus) {
			runAccounts(ctx, p, bus, dir, *socket)
		})
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "sl-leap-chat-tui:", err)
		os.Exit(1)
	}
}

// bridgeSlots lists the providers the bridge runs. In each slot the first
// provider the viewer supports wins: imapi where the viewer has the
// IMSessions API, else uiscrape (unless --no-scrape).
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
// program to send UI events to, and the bus for module events) and runs
// until ctx is cancelled. The modules enabled in the settings run alongside.
func runTUI(waiting string, feed func(context.Context, *tea.Program, *events.Bus)) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	bus := events.NewBus()
	m := tui.NewMulti(waiting)

	var cfg settings.Settings
	path, err := settings.Path()
	if err == nil {
		if cfg, err = settings.Load(path); err != nil {
			// A broken file shouldn't stop the app; it's replaced on save.
			fmt.Fprintf(os.Stderr, "sl-leap-chat-tui: ignoring settings: %v\n", err)
		}
		warnings := tui.UseSettings(cfg)
		m = m.WithSettings(path, func(name string, colours settings.Palette) error {
			cfg.Theme, cfg.Colors = name, &colours
			return settings.Save(path, cfg)
		}, warnings...)
	} else {
		path = ""
	}

	// Module errors are shown in the settings window, and printed once the
	// screen is back to normal.
	var p *tea.Program
	var errs []error
	var errMu sync.Mutex
	defs := modules.Available()
	mgr := modules.NewManager(ctx, bus, defs, func(name string, err error) {
		errMu.Lock()
		errs = append(errs, fmt.Errorf("module %s: %w", name, err))
		errMu.Unlock()
		p.Send(tui.ModuleFailed{Name: name, Err: err})
	})
	var opts []tui.ModuleOption
	for _, d := range defs {
		on := cfg.Modules[d.Name]
		opts = append(opts, tui.ModuleOption{Name: d.Name, Title: d.Title, Description: d.Description, Enabled: on})
	}
	m = m.WithModules(opts, func(name string, on bool) error {
		if path != "" {
			was, had := cfg.Modules[name]
			if cfg.Modules == nil {
				cfg.Modules = map[string]bool{}
			}
			cfg.Modules[name] = on
			if err := settings.Save(path, cfg); err != nil {
				if had {
					cfg.Modules[name] = was
				} else {
					delete(cfg.Modules, name)
				}
				return err
			}
		}
		return mgr.SetEnabled(name, on)
	})

	p = tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
	for _, d := range defs {
		if cfg.Modules[d.Name] {
			mgr.SetEnabled(d.Name, true)
		}
	}
	go feed(ctx, p, bus)
	_, err = p.Run()
	cancel()
	mgr.Wait()
	for _, e := range errs {
		fmt.Fprintln(os.Stderr, "sl-leap-chat-tui:", e)
	}
	return err
}
