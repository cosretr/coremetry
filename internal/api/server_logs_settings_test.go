package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/consumer"
	"github.com/cilcenk/coremetry/internal/otlp"
)

type fakeServerLogsStore struct {
	status    chstore.ServerLogsTableStatus
	statusErr error
	retention chstore.RetentionSpec
	stored    chstore.ServerLogsSettings
	saved     []chstore.ServerLogsSettings
	applied   chan struct{}
}

func (f *fakeServerLogsStore) SaveServerLogs(_ context.Context, c chstore.ServerLogsSettings) (prev, saved chstore.ServerLogsSettings, err error) {
	prev, f.stored = f.stored, c
	f.saved = append(f.saved, c)
	chstore.SetServerLogs(chstore.ServerLogsState{Settings: c, TableReady: c.Enabled})
	return prev, c, nil
}
func (f *fakeServerLogsStore) ServerLogsTableStatus(context.Context) (chstore.ServerLogsTableStatus, error) {
	return f.status, f.statusErr
}
func (f *fakeServerLogsStore) GetRetention(context.Context) (chstore.RetentionSpec, error) {
	return f.retention, nil
}
func (f *fakeServerLogsStore) ApplyServerLogsRetention(context.Context) error {
	f.applied <- struct{}{}
	return nil
}

func resetServerLogs(t *testing.T, st chstore.ServerLogsState) {
	t.Helper()
	prev := chstore.CurrentServerLogs()
	chstore.SetServerLogs(st)
	t.Cleanup(func() { chstore.SetServerLogs(prev) })
}

func serverLogsEnv(t *testing.T) (*fakeServerLogsStore, *Server, *http.ServeMux) {
	t.Helper()
	resetServerLogs(t, chstore.ServerLogsState{})
	f := &fakeServerLogsStore{status: chstore.ServerLogsTableStatus{Ready: true, Replicas: 4, WithTable: 4}, applied: make(chan struct{}, 4)}
	prev := serverLogsStoreOf
	serverLogsStoreOf = func(*Server) serverLogsStore { return f }
	t.Cleanup(func() { serverLogsStoreOf = prev })
	s := &Server{auditQ: make(chan chstore.AuditEntry, 4), logs: &esBackendLogStore{}, ing: testIngester(0, 10)}
	mux := http.NewServeMux()
	s.registerServerLogsSettingsRoutes(mux)
	return f, s, mux
}

// testIngester — server_logs tamponunda queued kayıt.
func testIngester(queued, capacity int) *otlp.Ingester {
	opts := consumer.Options{BufferSize: 100}
	ing := otlp.NewIngester(
		consumer.New[*chstore.Span]("spans", opts, nil),
		consumer.New[*chstore.Log]("logs", opts, nil),
		consumer.New[*chstore.MetricPoint]("metrics", opts, nil),
	)
	ing.SetExemplars(consumer.New[*chstore.ExemplarRow]("exemplars", opts, nil))
	ing.SetSpanLinks(consumer.New[*chstore.SpanLinkRow]("span_links", opts, nil))
	sl := consumer.New[*chstore.Log](chstore.ServerLogsTable, consumer.Options{BufferSize: capacity}, nil)
	for range queued {
		sl.Add(&chstore.Log{})
	}
	ing.SetServerLogs(sl)
	return ing
}

func TestServerLogsSettingsRolesAndAudit(t *testing.T) {
	const path = "/api/settings/server-logs"
	f, s, mux := serverLogsEnv(t)
	for _, role := range []string{auth.RoleViewer, auth.RoleEditor} {
		if w := rulesDo(mux, "PUT", path, `{"enabled":true}`, role, ""); w.Code != http.StatusForbidden {
			t.Errorf("%s PUT → %d", role, w.Code)
		}
		w := rulesDo(mux, "GET", path, "", role, "")
		var out serverLogsSettingsResponse
		if err := json.Unmarshal(w.Body.Bytes(), &out); w.Code != http.StatusOK || err != nil {
			t.Fatalf("%s GET → %d %v", role, w.Code, err)
		}
		if out.Settings.Enabled || out.Retention != (serverLogsRetentionInfo{"3d", true, 3, false}) ||
			!out.Table.Ready || !out.Table.Checked || out.LogsBackend != "elasticsearch" || !out.Pod.IngestRole || out.Pod.Routing {
			t.Errorf("%s GET gövdesi: %s", role, w.Body)
		}
	}
	if len(f.saved) != 0 || len(s.auditQ) != 0 {
		t.Fatal("reddedilen istek yazmamalı")
	}

	for _, c := range []struct {
		name, body, details string
		wantApply           bool
	}{
		{"aç", `{"enabled":true}`, `{"after":{"enabled":true},"before":{"enabled":false}}`, true},
		{"kapat", `{"enabled":false}`, `{"after":{"enabled":false},"before":{"enabled":true}}`, false},
	} {
		w := rulesDo(mux, "PUT", path, c.body, auth.RoleAdmin, "")
		if w.Code != http.StatusOK {
			t.Fatalf("%s → %d %s", c.name, w.Code, w.Body)
		}
		a := nextAudit(t, s)
		if a.Action != "settings.server_logs.update" || a.TargetKind != "settings" || a.TargetID != chstore.ServerLogsKey || a.Details != c.details {
			t.Errorf("%s audit %+v", c.name, a)
		}
		if got := f.saved[len(f.saved)-1]; got.UpdatedBy != "admin@example.test" || got.UpdatedAt.IsZero() {
			t.Errorf("%s: %+v", c.name, got)
		}
		if c.wantApply {
			select {
			case <-f.applied:
			case <-time.After(5 * time.Second):
				t.Error("açılışta saklama süresi hizalanmadı")
			}
		}
	}
}

// Birden çok API podu: anahtar başka podda açıldı, bu podun kopyası daha
// "kapalı". Audit'in "önce" değeri kayıtlı ayardır.
func TestServerLogsAuditBeforeIsStoredValue(t *testing.T) {
	f, s, mux := serverLogsEnv(t)
	f.stored = chstore.ServerLogsSettings{Enabled: true}
	if chstore.CurrentServerLogs().Settings.Enabled {
		t.Fatal("ön koşul: podun kopyası kapalı")
	}
	if w := rulesDo(mux, "PUT", "/api/settings/server-logs", `{"enabled":false}`, auth.RoleAdmin, ""); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if a := nextAudit(t, s); a.Details != `{"after":{"enabled":false},"before":{"enabled":true}}` {
		t.Errorf("audit %s", a.Details)
	}
}

func TestServerLogsEnableRefused(t *testing.T) {
	missing := chstore.ServerLogsTableStatus{Replicas: 4, WithTable: 3}
	for _, c := range []struct {
		name, body string
		status     chstore.ServerLogsTableStatus
		err        error
		want       int
	}{
		{"tablo bir replikada yok", `{"enabled":true}`, missing, nil, http.StatusConflict},
		{"yoklama düştü", `{"enabled":true}`, missing, errors.New("dial tcp 10.0.0.1:9000"), http.StatusServiceUnavailable},
		{"alan eksik", `{}`, missing, nil, http.StatusBadRequest},
		{"bozuk JSON", `{`, missing, nil, http.StatusBadRequest},
		{"kapatma tabloya bakmaz", `{"enabled":false}`, missing, errors.New("x"), http.StatusOK},
	} {
		f, s, mux := serverLogsEnv(t)
		f.status, f.statusErr = c.status, c.err
		w := rulesDo(mux, "PUT", "/api/settings/server-logs", c.body, auth.RoleAdmin, "")
		if w.Code != c.want || strings.Contains(w.Body.String(), "10.0.0.1") {
			t.Errorf("%s → %d %s", c.name, w.Code, w.Body)
		}
		if ok := c.want == http.StatusOK; (len(f.saved) == 1) != ok || (len(s.auditQ) == 1) != ok {
			t.Errorf("%s: kayıt %d, audit %d", c.name, len(f.saved), len(s.auditQ))
		}
	}
}

// Dolu server_logs kuyruğu hazırlığı etkilemez; anahtar kapalı ve yol
// kullanılmamışken gövdede alan bile yoktur. Karşı kanıt: aynı doluluk `logs`
// kuyruğunda 503'tür.
func TestHealthIgnoresServerLogsQueue(t *testing.T) {
	health := func(ing *otlp.Ingester) (int, map[string]any) {
		s := &Server{ing: ing, chPingAt: time.Now().Add(time.Hour), chPingOK: true, distQueueAt: time.Now().Add(time.Hour)}
		w := httptest.NewRecorder()
		s.getHealth(w, httptest.NewRequest("GET", "/api/health", nil))
		var body map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return w.Code, body
	}

	resetServerLogs(t, chstore.ServerLogsState{})
	code, body := health(testIngester(0, 10))
	if code != http.StatusOK {
		t.Fatalf("boş → %d", code)
	}
	for k := range body {
		if strings.HasPrefix(k, "server_logs") {
			t.Errorf("kapalıyken gövdede %s", k)
		}
	}

	chstore.SetServerLogs(chstore.ServerLogsState{Settings: chstore.ServerLogsSettings{Enabled: true}, TableReady: true})
	code, body = health(testIngester(12, 10))
	if code != http.StatusOK || body["status"] != "ok" {
		t.Errorf("dolu server_logs kuyruğu hazırlığı düşürdü: %d %v", code, body["status"])
	}
	if body["server_logs_queued"] != 10.0 || body["server_logs_dropped"] != 2.0 {
		t.Errorf("sayaçlar: %v / %v", body["server_logs_queued"], body["server_logs_dropped"])
	}

	full := testIngester(0, 10)
	for range 100 {
		full.Logs.Add(&chstore.Log{})
	}
	if code, _ := health(full); code != http.StatusServiceUnavailable {
		t.Errorf("karşı kanıt: dolu logs kuyruğu %d", code)
	}
}

func TestFillIngestCountersServerLogs(t *testing.T) {
	st := &chstore.SystemStats{}
	fillIngestCounters(st, nil)
	fillIngestCounters(st, testIngester(0, 1))
	raw, _ := json.Marshal(st.Drops)
	if strings.Contains(string(raw), "serverLogs") {
		t.Errorf("kullanılmayan yol yanıtta: %s", raw)
	}
	fillIngestCounters(st, testIngester(3, 1))
	if st.Drops.ServerLogsQueueFull != 2 || st.Drops.LogsQueueFull != 0 {
		t.Errorf("%+v", st.Drops)
	}
}
