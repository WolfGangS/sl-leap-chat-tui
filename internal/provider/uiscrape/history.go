package uiscrape

import (
	"regexp"
	"strings"
	"time"
)

// The text of an IM window's chat history (LLChatHistory::getValue) is a
// run of messages, each starting on a new line with "[time] " followed by
// "Name: text". In the default ("expanded") style that prefix is the text
// behind each header widget; in plain-text style it is literal. Messages
// without a sender (system notices) have no "Name: ". Timestamps follow the
// viewer's settings: "12:34", "12:34:56", "12:34 PM", and for history
// loaded from logs a date may come first.
var headerRe = regexp.MustCompile(`(?m)^\[([0-9][0-9:/.\- ]{2,24}(?:[ ]?[APap][Mm])?)\] `)

type parsedMsg struct {
	Author string // "" for system notices and anything unparseable
	Text   string
	Time   time.Time
}

// maxNameLen bounds what is taken as a sender name before ": ".
const maxNameLen = 64

// parseHistory splits chat history text into messages. Times without a date
// are placed on today's date (or yesterday's, if that would be in the future).
func parseHistory(text string, now time.Time) []parsedMsg {
	var out []parsedMsg
	locs := headerRe.FindAllStringSubmatchIndex(text, -1)

	// Text before the first header (a continuation, or a history without
	// timestamps) becomes one unattributed message.
	start := len(text)
	if len(locs) > 0 {
		start = locs[0][0]
	}
	if lead := strings.TrimSpace(text[:start]); lead != "" {
		out = append(out, parsedMsg{Text: lead, Time: now})
	}

	for i, loc := range locs {
		end := len(text)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		ts := text[loc[2]:loc[3]]
		body := strings.TrimRight(text[loc[1]:end], "\n")
		m := parsedMsg{Text: body, Time: parseTime(ts, now)}
		if name, rest, ok := strings.Cut(body, ": "); ok && len(name) <= maxNameLen && !strings.Contains(name, "\n") {
			m.Author, m.Text = strings.TrimSpace(name), rest
		}
		if strings.TrimSpace(m.Text) == "" && m.Author == "" {
			continue
		}
		out = append(out, m)
	}
	return out
}

var timeLayouts = []string{
	"15:04", "15:04:05", "3:04 PM", "3:04:05 PM", "3:04PM", "3:04:05PM",
	"2006/01/02 15:04", "2006/01/02 15:04:05", "2006-01-02 15:04", "2006-01-02 15:04:05",
	"01/02/2006 15:04", "02.01.2006 15:04",
}

func parseTime(s string, now time.Time) time.Time {
	s = strings.ToUpper(strings.TrimSpace(s))
	for _, layout := range timeLayouts {
		t, err := time.ParseInLocation(layout, s, now.Location())
		if err != nil {
			continue
		}
		if t.Year() == 0 { // time of day only
			t = time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), t.Second(), 0, now.Location())
			if t.After(now.Add(time.Minute)) {
				t = t.AddDate(0, 0, -1)
			}
		}
		return t
	}
	return now
}

// historyDelta returns the text added to a chat history since old. ok is
// false when the history was replaced rather than appended to (cleared,
// reloaded from the log), in which case the caller should re-baseline.
func historyDelta(old, cur string) (added string, ok bool) {
	if strings.HasPrefix(cur, old) {
		return cur[len(old):], true
	}
	return "", false
}
