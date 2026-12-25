package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/logstore"
)

type hostLogsFakeLogs struct {
	logstore.Store
	calls []logstore.Filter
	err   error
}

func (f *hostLogsFakeLogs) Search(_ context.Context, q logstore.Filter) (*logstore.Page, error) {
	f.calls = append(f.calls, q)
	if f.err != nil {
		return nil, f.err
	}
	return &logstore.Page{Logs: []*logstore.LogRecord{{Body: "ana depo"}}}, nil
}
func (f *hostLogsFakeLogs) Backend() string { return "elasticsearch" }

type hostLogsFakeTable struct {
	rows  []chstore.LogRow
	seen  bool
	err   error
	reads []chstore.ServerLogQuery
}

func (f *hostLogsFakeTable) ServerLogs(_ context.Context, q chstore.ServerLogQuery) ([]chstore.LogRow, error) {
	f.reads = append(f.reads, q)
	return f.rows, f.err
}
func (f *hostLogsFakeTable) ServerLogsHostSeen(context.Context, string, time.Time, time.Time) (bool, error) {
	return f.seen, nil
}

type hostLogsBody struct {
	Total        int                  `json:"total"`
	Logs         []logstore.LogRecord `json:"logs"`
	Source       string               `json:"source"`
	LogsBackend  string               `json:"logsBackend"`
	EnabledSince time.Time            `json:"enabledSince"`
	Degraded     bool                 `json:"degraded"`
}

func hostLogsDo(t *testing.T, tbl *hostLogsFakeTable, logs *hostLogsFakeLogs, query string) (int, hostLogsBody) {
	t.Helper()
	prev := hostLogsReaderOf
	hostLogsReaderOf = func(*Server) hostLogsReader { return tbl }
	defer func() { hostLogsReaderOf = prev }()
	s := &Server{logs: logs, cache: &fakeCache{}, l1: newL1Cache(8), stats: newCacheStats()}
	w := httptest.NewRecorder()
	s.getHostLogs(w, httptest.NewRequest("GET", "/api/hosts/logs?"+query, nil))
	var body hostLogsBody
	if w.Code == 200 {
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
	}
	return w.Code, body
}

func hostLogsWindowQuery(from, to time.Time) string {
	return "&from=" + strconv.FormatInt(from.UnixNano(), 10) + "&to=" + strconv.FormatInt(to.UnixNano(), 10)
}

func TestHostLogsSourceSelection(t *testing.T) {
	since := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	on := chstore.ServerLogsState{Settings: chstore.ServerLogsSettings{Enabled: true, EnabledSince: since}, TableReady: true}
	row := []chstore.LogRow{{Body: "tablo", SeverityNumber: 17}}
	now := time.Now()
	recent := hostLogsWindowQuery(now.Add(-time.Hour), now)
	for _, c := range []struct {
		name       string
		state      chstore.ServerLogsState
		tbl        hostLogsFakeTable
		window     string
		source     string
		body       string // "" = boş liste
		degraded   bool
		tableReads int
		storeCalls int
	}{
		{"kapalı → ana depo, tablo okunmaz", chstore.ServerLogsState{}, hostLogsFakeTable{rows: row}, recent, "logs", "ana depo", false, 0, 1},
		{"açık + satır → ana depo çağrılmaz", on, hostLogsFakeTable{rows: row}, recent, "server_logs", "tablo", false, 1, 0},
		{"açık + boş ama host görülmüş → olay yok", on, hostLogsFakeTable{seen: true}, recent, "server_logs", "", false, 1, 0},
		{"açık + host hiç yok → ana depo", on, hostLogsFakeTable{}, recent, "logs", "ana depo", false, 1, 1},
		{"açık + CH hatası → degraded, ES'e düşmez", on, hostLogsFakeTable{err: errors.New("timeout")}, recent, "server_logs", "", true, 1, 0},
		{"açık + tablo yok → ana depo", on, hostLogsFakeTable{err: &clickhouse.Exception{Code: 60}}, recent, "logs", "ana depo", false, 1, 1},
		{"açık + pencere saklama dışında → ana depo", on, hostLogsFakeTable{rows: row}, hostLogsWindowQuery(now.Add(-30*24*time.Hour), now.Add(-20*24*time.Hour)), "logs", "ana depo", false, 0, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			resetServerLogs(t, c.state)
			logs := &hostLogsFakeLogs{}
			tbl := c.tbl
			code, b := hostLogsDo(t, &tbl, logs, "host=SRV-01&severity=17"+c.window)
			if code != 200 || b.Source != c.source || b.Degraded != c.degraded || b.LogsBackend != "elasticsearch" {
				t.Fatalf("%d %+v", code, b)
			}
			if got := len(b.Logs); (c.body == "") != (got == 0) || (got > 0 && b.Logs[0].Body != c.body) {
				t.Errorf("satırlar %+v", b.Logs)
			}
			if b.Logs == nil {
				t.Error("logs null olmamalı")
			}
			if len(tbl.reads) != c.tableReads || len(logs.calls) != c.storeCalls {
				t.Errorf("tablo %d, ana depo %d okuma", len(tbl.reads), len(logs.calls))
			}
			if wantSince := c.source == "server_logs" && !c.degraded; b.EnabledSince.Equal(since) != wantSince {
				t.Errorf("enabledSince %v", b.EnabledSince)
			}
		})
	}
}

// Kapalıyken log deposuna giden sorgu, sunucu sayfasının bugün /api/logs ile
// yaptığının AYNISIDIR (hostStackView.ts eventScope süzgeciyle).
func TestHostLogsOffSameQueryAsLogs(t *testing.T) {
	resetServerLogs(t, chstore.ServerLogsState{})
	to := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	win := hostLogsWindowQuery(to.Add(-time.Hour), to)
	for _, c := range []struct{ name, host, logs string }{
		{"servis = host", "host=SRV-01", "service=SRV-01"},
		{"servis host'a eşit verilmiş", "host=SRV-01&service=SRV-01", "service=SRV-01"},
		{"paylaşılan servis adı", "host=SRV-01&service=app", "service=app&search=host%3A%22SRV-01%22"},
	} {
		viaHost, viaLogs := &hostLogsFakeLogs{}, &hostLogsFakeLogs{}
		if code, _ := hostLogsDo(t, &hostLogsFakeTable{}, viaHost, c.host+"&severity=17&limit=10"+win); code != 200 {
			t.Fatalf("%s: %d", c.name, code)
		}
		s := &Server{logs: viaLogs, cache: &fakeCache{}, l1: newL1Cache(8), stats: newCacheStats()}
		s.getLogs(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/logs?"+c.logs+"&severity=17&limit=10&skipTotal=1"+win, nil))
		if len(viaHost.calls) != 1 || len(viaLogs.calls) != 1 || !reflect.DeepEqual(viaHost.calls[0], viaLogs.calls[0]) {
			t.Errorf("%s:\n hosts/logs %+v\n       logs %+v", c.name, viaHost.calls, viaLogs.calls)
		}
	}
}

func TestHostLogsParamsAndDegrade(t *testing.T) {
	resetServerLogs(t, chstore.ServerLogsState{})
	if code, _ := hostLogsDo(t, &hostLogsFakeTable{}, &hostLogsFakeLogs{}, "service=x"); code != 400 {
		t.Errorf("host zorunlu: %d", code)
	}
	if code, _ := hostLogsDo(t, &hostLogsFakeTable{}, &hostLogsFakeLogs{}, "host=h&from=20&to=10"); code != 400 {
		t.Errorf("ters pencere: %d", code)
	}
	if code, b := hostLogsDo(t, &hostLogsFakeTable{}, &hostLogsFakeLogs{err: dialRefused()}, "host=h"); code != 200 || !b.Degraded || b.Source != "logs" {
		t.Errorf("yavaş ana depo: %d %+v", code, b)
	}
	for in, want := range map[string]int{"": 10, "x": 10, "-1": 10, "50": 50, "9999": 500} {
		if got := hostLogsLimit(in); got != want {
			t.Errorf("limit %q = %d", in, got)
		}
	}
	for in, want := range map[string]uint8{"": 0, "-3": 0, "17": 17, "300": 24} {
		if got := hostLogsSeverity(in); got != want {
			t.Errorf("severity %q = %d", in, got)
		}
	}
}

func TestHostLogsKeyDistinct(t *testing.T) {
	on := chstore.ServerLogsState{Settings: chstore.ServerLogsSettings{Enabled: true}}
	base := logstore.Filter{Service: "s", SeverityMin: 17, Limit: 10}
	mut := func(fn func(*logstore.Filter)) logstore.Filter { f := base; fn(&f); return f }
	keys := []string{
		hostLogsKey("h", base, "1", "2", "es", chstore.ServerLogsState{}),
		hostLogsKey("h2", base, "1", "2", "es", chstore.ServerLogsState{}),
		hostLogsKey("h", mut(func(f *logstore.Filter) { f.Service = "t" }), "1", "2", "es", chstore.ServerLogsState{}),
		hostLogsKey("h", mut(func(f *logstore.Filter) { f.SeverityMin = 0 }), "1", "2", "es", chstore.ServerLogsState{}),
		hostLogsKey("h", mut(func(f *logstore.Filter) { f.Limit = 50 }), "1", "2", "es", chstore.ServerLogsState{}),
		hostLogsKey("h", base, "0", "2", "es", chstore.ServerLogsState{}),
		hostLogsKey("h", base, "1", "3", "es", chstore.ServerLogsState{}),
		hostLogsKey("h", base, "1", "2", "ch", chstore.ServerLogsState{}),
		hostLogsKey("h", base, "1", "2", "es", on),
		hostLogsKey("h", base, "1", "2", "es", chstore.ServerLogsState{Settings: on.Settings, Retention: time.Hour}),
	}
	seen := map[string]int{}
	for i, k := range keys {
		if j, dup := seen[k]; dup {
			t.Errorf("anahtar %d ve %d aynı: %s", i, j, k)
		}
		seen[k] = i
	}
}
