package tui

import (
	"hash/fnv"

	"github.com/charmbracelet/lipgloss"
)

// Theme is a colour scheme. Colours are terminal 256-colour codes.
type Theme struct {
	Name  string // stored in the settings file
	Title string // shown in the settings window

	Accent     lipgloss.Color // titles, the active tab, badges, focused borders
	OnAccent   lipgloss.Color // text drawn on the accent colour
	Dim        lipgloss.Color // unfocused borders, hints
	Text       lipgloss.Color // conversation names
	Time       lipgloss.Color
	Self       lipgloss.Color // your own name
	System     lipgloss.Color // "Second Life" and object names
	SystemText lipgloss.Color
	Online     lipgloss.Color
	Offline    lipgloss.Color
	Group      lipgloss.Color // group headers in the tab list
	CursorBg   lipgloss.Color // the highlighted row
	ButtonDim  lipgloss.Color // a disabled button's text…
	ButtonBg   lipgloss.Color // …and background
	Jump       lipgloss.Color // the "↓ Latest" button
	Authors    []lipgloss.Color
}

// Themes are the colour schemes on offer, the default first.
var Themes = []Theme{
	{
		Name: "pink", Title: "Pink (default)",
		Accent: "212", OnAccent: "0", Dim: "240", Text: "252", Time: "242", Self: "86",
		System: "245", SystemText: "250", Online: "78", Offline: "203", Group: "244",
		CursorBg: "237", ButtonDim: "245", ButtonBg: "237", Jump: "86",
		Authors: []lipgloss.Color{"39", "141", "214", "203", "78", "177", "45", "221"},
	},
	{
		Name: "ocean", Title: "Ocean",
		Accent: "39", OnAccent: "0", Dim: "24", Text: "153", Time: "67", Self: "51",
		System: "103", SystemText: "146", Online: "50", Offline: "167", Group: "74",
		CursorBg: "236", ButtonDim: "67", ButtonBg: "236", Jump: "45",
		Authors: []lipgloss.Color{"117", "81", "153", "111", "159", "75", "123", "189"},
	},
	{
		Name: "forest", Title: "Forest",
		Accent: "114", OnAccent: "0", Dim: "22", Text: "194", Time: "65", Self: "156",
		System: "108", SystemText: "151", Online: "120", Offline: "173", Group: "71",
		CursorBg: "235", ButtonDim: "65", ButtonBg: "235", Jump: "150",
		Authors: []lipgloss.Color{"113", "150", "186", "108", "149", "107", "192", "143"},
	},
	{
		Name: "sunset", Title: "Sunset",
		Accent: "208", OnAccent: "0", Dim: "94", Text: "223", Time: "137", Self: "222",
		System: "180", SystemText: "187", Online: "149", Offline: "160", Group: "172",
		CursorBg: "236", ButtonDim: "137", ButtonBg: "236", Jump: "221",
		Authors: []lipgloss.Color{"214", "209", "203", "179", "216", "173", "229", "167"},
	},
	{
		Name: "mono", Title: "Monochrome",
		Accent: "255", OnAccent: "0", Dim: "240", Text: "250", Time: "243", Self: "255",
		System: "245", SystemText: "248", Online: "252", Offline: "242", Group: "246",
		CursorBg: "237", ButtonDim: "244", ButtonBg: "236", Jump: "252",
		Authors: []lipgloss.Color{"254", "250", "252", "248", "253", "249", "251", "247"},
	},
	{
		Name: "light", Title: "Light background",
		Accent: "125", OnAccent: "231", Dim: "248", Text: "235", Time: "243", Self: "30",
		System: "241", SystemText: "238", Online: "28", Offline: "160", Group: "240",
		CursorBg: "254", ButtonDim: "242", ButtonBg: "253", Jump: "30",
		Authors: []lipgloss.Color{"25", "91", "130", "124", "28", "90", "31", "136"},
	},
}

// ThemeByName finds a theme; unknown names give the default.
func ThemeByName(name string) Theme {
	for _, t := range Themes {
		if t.Name == name {
			return t
		}
	}
	return Themes[0]
}

// The styles in use, rebuilt by applyTheme.
var (
	theme Theme

	accent, dim lipgloss.Color

	paneStyle, titleStyle, subtleStyle, timeStyle, selfStyle lipgloss.Style
	systemStyle, systemTextStyle, emoteStyle                 lipgloss.Style
	onlineStyle, offlineStyle                                lipgloss.Style
	sendButtonStyle, sendButtonDimStyle, newChatStyle        lipgloss.Style
	accountTabStyle, activeAccountTabStyle, jumpButtonStyle  lipgloss.Style
	groupStyle, tabStyle, activeTabStyle, cursorRowStyle     lipgloss.Style
	unreadBadge, unreadDimBadge, scrollHintStyle             lipgloss.Style

	authorColors []lipgloss.Color
)

func init() { applyTheme(Themes[0]) }

// applyTheme rebuilds every style from t.
func applyTheme(t Theme) {
	theme = t
	accent, dim = t.Accent, t.Dim
	s := lipgloss.NewStyle

	paneStyle = s().Border(lipgloss.RoundedBorder()).BorderForeground(t.Dim).Padding(0, 1)
	titleStyle = s().Bold(true).Foreground(t.Accent)
	subtleStyle = s().Foreground(t.Dim)
	timeStyle = s().Foreground(t.Time)
	selfStyle = s().Bold(true).Foreground(t.Self)

	systemStyle = s().Bold(true).Foreground(t.System)
	systemTextStyle = s().Foreground(t.SystemText)
	emoteStyle = s().Italic(true)
	onlineStyle = s().Foreground(t.Online)
	offlineStyle = s().Foreground(t.Offline)

	sendButtonStyle = s().Bold(true).Foreground(t.OnAccent).Background(t.Accent)
	sendButtonDimStyle = s().Foreground(t.ButtonDim).Background(t.ButtonBg)
	newChatStyle = s().Foreground(t.Accent)

	accountTabStyle = s().Foreground(t.SystemText)
	activeAccountTabStyle = s().Bold(true).Foreground(t.OnAccent).Background(t.Accent)
	jumpButtonStyle = s().Bold(true).Foreground(t.OnAccent).Background(t.Jump)

	groupStyle = s().Bold(true).Foreground(t.Group)
	tabStyle = s().Foreground(t.Text)
	activeTabStyle = s().Bold(true).Foreground(t.Accent)
	cursorRowStyle = s().Background(t.CursorBg)
	unreadBadge = s().Foreground(t.OnAccent).Background(t.Accent).Padding(0, 1)
	unreadDimBadge = s().Foreground(t.Accent)
	scrollHintStyle = s().Foreground(t.Dim)

	authorColors = t.Authors
}

// colorFor returns a stable color for an author name.
func colorFor(name string) lipgloss.Color {
	h := fnv.New32a()
	h.Write([]byte(name))
	return authorColors[h.Sum32()%uint32(len(authorColors))]
}
