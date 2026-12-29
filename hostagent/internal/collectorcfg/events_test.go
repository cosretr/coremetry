package collectorcfg

import (
	"encoding/xml"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
)

// The query is what Windows is asked: well-formed, one Select per provider,
// no channel that is read as a whole anyway, nothing the Collector's own
// expansion ("$") would touch.
func TestEventsQuery(t *testing.T) {
	type query struct {
		Selects []struct {
			Path string `xml:"Path,attr"`
			Text string `xml:",chardata"`
		} `xml:"Query>Select"`
	}
	for _, c := range []struct {
		full  []string
		paths string
	}{
		{nil, "Application Application System System System System"},
		{[]string{"Setup"}, "Application Application System System System System"},
		{[]string{"application"}, "System System System System"},
		{[]string{"System"}, "Application Application"},
		{EventLogChannels, ""},
	} {
		q := eventsQuery(c.full)
		if c.paths == "" {
			if q != "" {
				t.Errorf("%v: %s", c.full, q)
			}
			continue
		}
		var got query
		if err := xml.Unmarshal([]byte(q), &got); err != nil {
			t.Fatalf("%v: %v\n%s", c.full, err, q)
		}
		var paths []string
		for _, s := range got.Selects {
			paths = append(paths, s.Path)
			if strings.Count(s.Text, "(") != strings.Count(s.Text, ")") || strings.Count(s.Text, "[") != strings.Count(s.Text, "]") {
				t.Errorf("unbalanced: %s", s.Text)
			}
		}
		if p := strings.Join(paths, " "); p != c.paths {
			t.Errorf("%v: %s, want %s", c.full, p, c.paths)
		}
		if strings.ContainsAny(q, "$\n") {
			t.Errorf("%s", q)
		}
	}
	// The server reads the same list (internal/winevents, TestAgentSendsTheSame).
	var all []string
	for _, e := range importantEvents {
		for _, r := range e.ids {
			for id := r[0]; id <= r[1]; id++ {
				all = append(all, fmt.Sprintf("%s %d", e.provider, id))
			}
		}
	}
	slices.Sort(all)
	if len(slices.Compact(slices.Clone(all))) != len(all) || len(all) != 21 {
		t.Errorf("%d events: %v", len(all), all)
	}
}

func TestRenderEvents(t *testing.T) {
	embedded := strings.Replace(sample, "collector:\n  path: C:\\Program Files\\OpenTelemetry Collector\\otelcol-contrib.exe\n", "", 1)
	for name, c := range map[string]struct {
		yaml           string
		in             Input
		events, option bool // the receiver, delivery's logs_optional
	}{
		"default":              {embedded, Input{}, true, true},
		"off":                  {embedded + "receivers:\n  events: \"off\"\n", Input{}, false, false},
		"logs on":              {embedded + "receivers:\n  logs: on\n", Input{}, false, false},
		"a channel, asked for": {embedded, Input{Channels: []string{"System"}}, true, false},
		"no event log":         {embedded, Input{Channels: []string{}}, false, false},
		"otelcol-contrib":      {sample, Input{}, false, false},
		"events on, contrib":   {sample + "receivers:\n  events: on\n", Input{}, false, false},
	} {
		cfg, err := config.Parse([]byte(c.yaml), "/base")
		if err != nil {
			t.Fatal(name, err)
		}
		c.in.Cfg = cfg
		doc := render(t, c.in)
		if _, ok := dig(doc, "receivers", EventsReceiver, "query"); ok != c.events {
			t.Errorf("%s: events receiver %v", name, ok)
		}
		if c.events {
			for k, want := range map[string]any{"storage": "file_storage", "start_at": "end"} {
				if v, _ := dig(doc, "receivers", EventsReceiver, k); v != want {
					t.Errorf("%s: %s %v", name, k, v)
				}
			}
			if v, _ := dig(doc, "extensions", "file_storage", "directory"); v == nil {
				t.Errorf("%s: no place for the position", name)
			}
		}
		if v, _ := dig(doc, "extensions", DeliveryExtension, "logs_optional"); (v == true) != c.option {
			t.Errorf("%s: logs_optional %v", name, v)
		}
	}
	if _, err := config.Parse([]byte(embedded+"receivers:\n  events: some\n"), "/base"); err == nil {
		t.Error("events: some was accepted")
	}
}
