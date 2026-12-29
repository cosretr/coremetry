package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"

	"github.com/cilcenk/coremetry/internal/chstore"
)

type windowsEventsFake struct {
	rows  []chstore.ServerEventRow
	seen  []string // tabloda satırı olan sunucular
	err   error
	reads []chstore.ServerEventQuery
}

func (f *windowsEventsFake) ServerEvents(_ context.Context, q chstore.ServerEventQuery) ([]chstore.ServerEventRow, error) {
	f.reads = append(f.reads, q)
	return f.rows, f.err
}
func (f *windowsEventsFake) ServerLogsHostFirst(_ context.Context, host string, _, _ time.Time) (time.Time, bool, error) {
	return time.Time{}, slices.Contains(f.seen, host), nil
}

func windowsEventsDo(t *testing.T, f *windowsEventsFake, query string) (int, WindowsEvents) {
	t.Helper()
	prev := windowsEventsReaderOf
	windowsEventsReaderOf = func(*Server) windowsEventsReader { return f }
	defer func() { windowsEventsReaderOf = prev }()
	s := &Server{cache: &fakeCache{}, l1: newL1Cache(8), stats: newCacheStats()}
	w := httptest.NewRecorder()
	s.getWindowsEvents(w, httptest.NewRequest("GET", "/api/hosts/events?"+query, nil))
	var out WindowsEvents
	if w.Code == 200 {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(w.Body.String(), `"events":[`) {
			t.Error("events null")
		}
	}
	return w.Code, out
}

// evRow — olay satırı; params sırayla param1..n.
func evRow(ago time.Duration, host, provider string, id int, msg string, params ...string) chstore.ServerEventRow {
	data := map[string]string{}
	for i, p := range params {
		data[fmt.Sprintf("param%d", i+1)] = p
	}
	b, _ := json.Marshal(map[string]any{"provider": map[string]any{"name": provider}, "event_id": map[string]any{"id": id}, "message": msg, "event_data": data})
	return chstore.ServerEventRow{Time: time.Now().Add(-ago), Host: host, Service: "srv-" + host, Body: string(b)}
}

const wasP = "Microsoft-Windows-WAS"

func windowsEventsOn() chstore.ServerLogsState {
	return chstore.ServerLogsState{TableReady: true, Retention: 72 * time.Hour,
		Settings: chstore.ServerLogsSettings{Enabled: true, EnabledSince: time.Now().Add(-100 * time.Hour)}}
}

func TestWindowsEventsStatus(t *testing.T) {
	on := windowsEventsOn()
	unready, young := on, on
	unready.TableReady = false
	young.Settings.EnabledSince = time.Now().Add(-10 * time.Minute)
	stop := []chstore.ServerEventRow{evRow(time.Minute, "web-01", wasP, 5002, "durdu", "Demo Web")}
	for _, c := range []struct {
		name      string
		st        chstore.ServerLogsState
		f         windowsEventsFake
		status    string
		reads     int
		neverSeen []string
		partial   bool
	}{
		{"anahtar kapalı", chstore.ServerLogsState{}, windowsEventsFake{rows: stop}, "off", 0, nil, false},
		{"tablo hazır değil", unready, windowsEventsFake{rows: stop}, "no_table", 0, nil, false},
		{"tablo okurken yok", on, windowsEventsFake{err: &clickhouse.Exception{Code: 60}}, "no_table", 1, nil, false},
		{"olay yok", on, windowsEventsFake{seen: []string{"web-01"}}, "none", 1, []string{"web-02"}, false},
		{"olay var", on, windowsEventsFake{rows: stop}, "ok", 1, nil, false},
		{"okunamadı", on, windowsEventsFake{err: errors.New("timeout")}, "degraded", 1, nil, false},
		{"anahtar pencere içinde açılmış", young, windowsEventsFake{rows: stop}, "ok", 1, nil, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			resetServerLogs(t, c.st)
			code, got := windowsEventsDo(t, &c.f, "host=web-01&host=web-02")
			if code != 200 || got.Status != c.status || len(c.f.reads) != c.reads || !slices.Equal(got.NeverSeen, c.neverSeen) || (got.CompleteFrom != nil) != c.partial {
				t.Errorf("%d %+v, %d okuma", code, got, len(c.f.reads))
			}
		})
	}
}

func TestWindowsEventsBadInput(t *testing.T) {
	resetServerLogs(t, windowsEventsOn())
	pools := "host=a"
	for i := range windowsEventsPools + 1 {
		pools += fmt.Sprintf("&pool=p%d", i)
	}
	for _, q := range []string{"", "host=+", "host=a&host=b&host=c&host=d&host=e&host=f", "host=a&from=2000000000000000000&to=1000000000000000000", pools} {
		f := &windowsEventsFake{}
		if code, _ := windowsEventsDo(t, f, q); code != 400 || len(f.reads) != 0 {
			t.Errorf("%.40q: %d, %d okuma", q, code, len(f.reads))
		}
	}
	f := &windowsEventsFake{}
	windowsEventsDo(t, f, "host=b&host=a&host=b")
	if len(f.reads) != 1 || !slices.Equal(f.reads[0].Hosts, []string{"a", "b"}) || len(f.reads[0].IDs) != 21 || !f.reads[0].To.After(f.reads[0].From) {
		t.Errorf("%+v", f.reads)
	}
}

// 1000 / 1026 yalnız "w3wp.exe" der: kanıtsız olay siteye yazılmaz.
func TestWindowsEventsBelongs(t *testing.T) {
	resetServerLogs(t, windowsEventsOn())
	crash := func(pid string) []string {
		return []string{"w3wp.exe", "10", "", "demo.dll", "1", "", "c0000005", "0", pid}
	}
	rows := []chstore.ServerEventRow{
		evRow(10*time.Second, "web-01", wasP, 5011, "", "Demo Web", "6700"),
		evRow(12*time.Second, "web-01", "Application Error", 1000, "", crash("1a2c")...),
		evRow(13*time.Second, "web-02", "Application Error", 1000, "", crash("1a2c")...),
		evRow(14*time.Second, "web-01", ".NET Runtime", 1026, "Application: w3wp.exe\nException Info: System.NullReferenceException"),
		evRow(15*time.Second, "web-01", wasP, 5079, "", "Other"),
		evRow(16*time.Second, "web-01", "Service Control Manager", 7034, "", "Demo Web", "1"),
	}
	want := []string{"5011 Demo Web true", "1000 Demo Web true", "1000  false", "1026  false", "5079 Other false", "7034  false"}
	for _, by := range []string{"service=demo-web", "pool=demo+web"} {
		_, got := windowsEventsDo(t, &windowsEventsFake{rows: rows}, "host=web-01&host=web-02&"+by)
		var have []string
		for _, e := range got.Events {
			have = append(have, fmt.Sprintf("%d %s %t", e.EventID, e.Pool, e.Belongs))
		}
		if !slices.Equal(have, want) {
			t.Errorf("%s: %q", by, have)
		}
	}
	// Metin havuzu adıyla anıyorsa WAS olayı gerekmez.
	_, named := windowsEventsDo(t, &windowsEventsFake{rows: []chstore.ServerEventRow{
		evRow(time.Second, "web-01", ".NET Runtime", 1026, "Application: w3wp.exe\nLogin failed for user 'IIS APPPOOL\\demo-web'.")}}, "host=web-01&service=demo-web")
	if len(named.Events) != 1 || !named.Events[0].Belongs || named.Events[0].Pool != "demo-web" {
		t.Errorf("metindeki ad: %+v", named)
	}
	// Sınırda sitenin kendi olayları kalır, sıra zamana göre.
	_, got := windowsEventsDo(t, &windowsEventsFake{rows: append(rows[2:], rows[:2]...)}, "host=web-01&service=demo-web&limit=3")
	if len(got.Events) != 3 || !got.Truncated || !got.Events[0].Belongs || !got.Events[1].Belongs || got.Events[2].Host != "web-02" {
		t.Errorf("%+v", got)
	}
}

func TestWindowsEventsKey(t *testing.T) {
	st := windowsEventsOn()
	base := windowsEventsQuery{hosts: []string{"a", "b"}, pools: []string{"p"}, service: "s", limit: 5}
	off, unready, since, ret, unconf := st, st, st, st, st
	off.Settings.Enabled, unready.TableReady = false, false
	since.Settings.EnabledSince, ret.Retention, unconf.UnconfirmedAt = time.Unix(9, 0), time.Hour, time.Unix(7, 0)
	with := func(f func(*windowsEventsQuery)) windowsEventsQuery { q := base; f(&q); return q }
	keys := []string{
		windowsEventsKey(base, "1", "2", st), windowsEventsKey(base, "0", "2", st), windowsEventsKey(base, "1", "3", st),
		windowsEventsKey(with(func(q *windowsEventsQuery) { q.hosts = []string{"a", "c"} }), "1", "2", st),
		windowsEventsKey(with(func(q *windowsEventsQuery) { q.hosts = []string{"a,1.b"} }), "1", "2", st),
		windowsEventsKey(with(func(q *windowsEventsQuery) { q.pools = []string{"r"} }), "1", "2", st),
		windowsEventsKey(with(func(q *windowsEventsQuery) { q.service = "t" }), "1", "2", st),
		windowsEventsKey(with(func(q *windowsEventsQuery) { q.limit = 6 }), "1", "2", st),
		windowsEventsKey(base, "1", "2", off), windowsEventsKey(base, "1", "2", unready), windowsEventsKey(base, "1", "2", since),
		windowsEventsKey(base, "1", "2", ret), windowsEventsKey(base, "1", "2", unconf),
	}
	slices.Sort(keys)
	if n := len(slices.Compact(slices.Clone(keys))); n != len(keys) {
		t.Errorf("%d anahtardan %d farklı", len(keys), n)
	}
}
