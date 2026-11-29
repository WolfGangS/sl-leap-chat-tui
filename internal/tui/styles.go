package tui

import (
	"hash/fnv"

	"github.com/charmbracelet/lipgloss"
)

var (
	accent = lipgloss.Color("212")
	dim    = lipgloss.Color("240")

	paneStyle   = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(dim).Padding(0, 1)
	titleStyle  = lipgloss.NewStyle().Bold(true).Foreground(accent)
	subtleStyle = lipgloss.NewStyle().Foreground(dim)
	timeStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("242"))
	selfStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("86"))

	systemStyle     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("245"))
	systemTextStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("250"))
	emoteStyle      = lipgloss.NewStyle().Italic(true)
	onlineStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("78"))
	offlineStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))

	sendButtonStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("0")).Background(accent)
	sendButtonDimStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("245")).Background(lipgloss.Color("237"))
	newChatStyle       = lipgloss.NewStyle().Foreground(accent)

	accountTabStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("250"))
	activeAccountTabStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("0")).Background(accent)
	jumpButtonStyle       = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("0")).Background(lipgloss.Color("86"))

	groupStyle      = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("244"))
	tabStyle        = lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
	activeTabStyle  = lipgloss.NewStyle().Bold(true).Foreground(accent)
	cursorRowStyle  = lipgloss.NewStyle().Background(lipgloss.Color("237"))
	unreadBadge     = lipgloss.NewStyle().Foreground(lipgloss.Color("0")).Background(accent).Padding(0, 1)
	unreadDimBadge  = lipgloss.NewStyle().Foreground(accent)
	scrollHintStyle = lipgloss.NewStyle().Foreground(dim)

	authorColors = []lipgloss.Color{"39", "141", "214", "203", "78", "177", "45", "221"}
)

// colorFor returns a stable color for an author name.
func colorFor(name string) lipgloss.Color {
	h := fnv.New32a()
	h.Write([]byte(name))
	return authorColors[h.Sum32()%uint32(len(authorColors))]
}
