package collectorcfg

import (
	"fmt"
	"slices"
	"strings"
)

// The selected Windows events (receivers.events). Windows itself picks them
// out with the query below, so nothing else is read or sent. Coremetry gives
// them their meaning: internal/winevents in the server reads the same list.
// Sources: docs/agent/windows-agent-kurulum.md.
var importantEvents = []struct {
	channel, provider string
	ids               [][2]int // from, to
}{
	{"Application", "Application Error", [][2]int{{1000, 1000}}},
	{"Application", ".NET Runtime", [][2]int{{1026, 1026}}},
	// Pool stopped 5002 5057 5059 · worker process lost 5009-5012 · recycled 5074-5080 5117.
	{"System", "Microsoft-Windows-WAS", [][2]int{{5002, 5002}, {5009, 5012}, {5057, 5057}, {5059, 5059}, {5074, 5080}, {5117, 5117}}},
	{"System", "Service Control Manager", [][2]int{{7031, 7031}, {7034, 7034}}},
	{"System", "Microsoft-Windows-Kernel-Power", [][2]int{{41, 41}}},
	{"System", "EventLog", [][2]int{{6008, 6008}}},
}

// eventsQuery — the structured query for the event log; a channel in full is
// read as a whole already and left out, so that no event is sent twice.
// "" = nothing left to select. The position is saved under this text: a
// changed query starts at now.
func eventsQuery(full []string) string {
	var b strings.Builder
	for _, e := range importantEvents {
		if slices.ContainsFunc(full, func(ch string) bool { return strings.EqualFold(ch, e.channel) }) {
			continue
		}
		var ids []string
		for _, r := range e.ids {
			if r[0] == r[1] {
				ids = append(ids, fmt.Sprintf("EventID=%d", r[0]))
			} else {
				ids = append(ids, fmt.Sprintf("(EventID &gt;= %d and EventID &lt;= %d)", r[0], r[1]))
			}
		}
		// One Select per provider: Windows limits the length of a single one.
		fmt.Fprintf(&b, "<Select Path=\"%s\">*[System[Provider[@Name='%s'] and (%s)]]</Select>",
			e.channel, e.provider, strings.Join(ids, " or "))
	}
	if b.Len() == 0 {
		return ""
	}
	return `<QueryList><Query Id="0">` + b.String() + `</Query></QueryList>`
}
