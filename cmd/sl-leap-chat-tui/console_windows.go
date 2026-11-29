//go:build windows

package main

import "syscall"

// detachConsole closes the console window Windows opens when a GUI program
// (the viewer) starts a console program (the bridge). The bridge talks to
// the viewer over pipes, so it doesn't need a console; the TUI keeps its.
func detachConsole() {
	syscall.NewLazyDLL("kernel32.dll").NewProc("FreeConsole").Call()
}
