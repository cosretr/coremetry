package api

// v0.10.2666 — log kaynaklı exception grupları: uç + CoSRE bölümü.
// Servis / takım adları SENTETİK (orders-api, billing-api, team-alpha).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/logstore"
)

// fakeLogExcStore — LogExceptionGrouper uygulayan sahte backend.
type fakeLogExcStore struct {
	stubLogStore
	mu    sync.Mutex
	calls int
	last  logstore.LogExceptionQuery
	res   *logstore.LogExceptionResult
	err   error
	block bool
}

func (f *fakeLogExcStore) LogExceptionGroups(ctx context.Context, q logstore.LogExceptionQuery) (*logstore.LogExceptionResult, error) {
	f.mu.Lock()
	f.calls++
	f.last = q
	f.mu.Unlock()
	if f.block {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return f.res, f.err
}

func (f *fakeLogExcStore) n() int { f.mu.Lock(); defer f.mu.Unlock(); return f.calls }

func logExcFixture(from, to time.Time) *logstore.LogExceptionResult {
	at := func(m int) int64 { return from.Add(time.Duration(m) * time.Minute).UnixNano() }
	return &logstore.LogExceptionResult{
		Backend: "elasticsearch", Masked: true, Total: 47731, FromNs: from.UnixNano(), ToNs: to.UnixNano(),
		Groups: []logstore.LogExceptionGroup{
			{Class: "com.example.OrderException", Message: "KART BULUNMAMAKTADIR", Count: 30000, Coded: 30000, Kind: logstore.LogExceptionKindCoded, ServiceCount: 1, Services: []string{"orders-api"}, FirstSeenNs: at(0), LastSeenNs: at(14)},
			{Class: "java.lang.NullPointerException", Count: 12500, Kind: logstore.LogExceptionKindTechnical, ServiceCount: 2, Services: []string{"billing-api", "orders-api"}, FirstSeenNs: at(1), LastSeenNs: at(14)},
			{Class: "feign.FeignException$NotFound", Message: "[<n>] during [GET] to [http://svc.example.test/v<n>/items/<n>]", Count: 4400, Kind: logstore.LogExceptionKindTechnical, FirstSeenNs: at(2), LastSeenNs: at(13)},
			{Class: "java.net.SocketTimeoutException", Message: "Read timed out", Count: 731, Coded: 10, Kind: logstore.LogExceptionKindTechnical, FirstSeenNs: at(3), LastSeenNs: at(12)},
			{Class: "javax.naming.NameNotFoundException", Message: "jms/queueA", Count: 80, Kind: logstore.LogExceptionKindTechnical, FirstSeenNs: at(4), LastSeenNs: at(5)},
			{Class: "java.sql.SQLException", Message: "Error : <n>", Count: 20, Kind: logstore.LogExceptionKindTechnical, FirstSeenNs: at(6), LastSeenNs: at(7)},
		},
	}
}

func TestLogExcKeyHashesAllInputs(t *testing.T) {
	to := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	base := logExcScope{Service: "orders-api", Env: "prod", From: to.Add(-15 * time.Minute), To: to}
	k := logExcKey("p:", "cfg", base)
	if k != logExcKey("p:", "cfg", base) {
		t.Fatal("kararlı değil")
	}
	vary := []logExcScope{
		{Service: "billing-api", Env: "prod", From: base.From, To: to},
		{Service: "orders-api", Env: "uat", From: base.From, To: to},
		{Service: "orders-api", Env: "prod", From: to.Add(-time.Hour), To: to},
		{Service: "orders-api", Env: "prod", From: base.From.Add(time.Minute), To: to.Add(time.Minute)},
		{Service: "orders-api", Env: "prod", Team: "team-alpha", From: base.From, To: to},
	}
	for i, v := range vary {
		if logExcKey("p:", "cfg", v) == k {
			t.Errorf("girdi %d anahtara girmiyor", i)
		}
	}
	if logExcKey("p:", "cfg2", base) == k {
		t.Error("backend yapılandırması anahtara girmeli")
	}
	a := logExcScope{Team: "team-alpha", TeamValues: []string{"team-alpha", "TeamAlpha"}, From: base.From, To: to}
	b := logExcScope{Team: "team-alpha", TeamValues: []string{"TeamAlpha", "team-alpha"}, From: base.From, To: to}
	c := logExcScope{Team: "team-alpha", TeamValues: []string{"team-alpha", "team-beta"}, From: base.From, To: to}
	if logExcKey("p:", "", a) != logExcKey("p:", "", b) || logExcKey("p:", "", a) == logExcKey("p:", "", c) {
		t.Error("takım değerleri: sıra bağımsız, küme duyarlı olmalı (v0.5.187)")
	}
	sa := logExcScope{Services: []string{"a-api", "b-api"}, From: base.From, To: to}
	sb := logExcScope{Services: []string{"a-api", "c-api"}, From: base.From, To: to}
	if logExcKey("p:", "", sa) == logExcKey("p:", "", sb) {
		t.Error("servis kümesi anahtara girmeli")
	}
}

func TestLogExcWindowParam(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 30, 0, time.UTC)
	for _, c := range []struct {
		q    string
		want time.Duration
	}{{"", 15 * time.Minute}, {"range=5m", 5 * time.Minute}, {"range=6h", time.Hour}, {"range=bogus", 15 * time.Minute}} {
		r := httptest.NewRequest("GET", "/api/logs/exception-groups?service=x&"+c.q, nil)
		f, to := logExcWindow(r, now)
		if to != now.Truncate(time.Minute) || to.Sub(f) != c.want {
			t.Errorf("%q: %v–%v", c.q, f, to)
		}
	}
}

func logExcServer(logs logstore.Store) *Server {
	s := &Server{logs: logs, cache: &ctxMemCache{m: map[string][]byte{}}}
	s.l1, s.stats = newL1Cache(64), newCacheStats()
	return s
}

func TestGetLogExceptionGroupsHandler(t *testing.T) {
	now := time.Now().Truncate(time.Minute)
	f := &fakeLogExcStore{res: logExcFixture(now.Add(-15*time.Minute), now)}
	s := logExcServer(f)
	// kapsam yok → 400, okuma yok
	w := httptest.NewRecorder()
	s.getLogExceptionGroups(w, httptest.NewRequest("GET", "/api/logs/exception-groups", nil))
	if w.Code != http.StatusBadRequest || f.n() != 0 {
		t.Fatalf("kapsamsız: %d calls=%d", w.Code, f.n())
	}
	w = httptest.NewRecorder()
	s.getLogExceptionGroups(w, httptest.NewRequest("GET", "/api/logs/exception-groups?service=orders-api&env=prod&range=30m", nil))
	if w.Code != 200 {
		t.Fatalf("kod %d: %s", w.Code, w.Body.String())
	}
	var got logExcResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Groups) != 6 || got.Total != 47731 || got.Backend != "elasticsearch" || got.Window.Seconds != 1800 || got.Timeout || got.Unsupported {
		t.Fatalf("cevap: %+v", got)
	}
	g := got.Groups[1]
	if g.Class != "java.lang.NullPointerException" || g.Kind != "technical" || len(g.Services) != 2 || g.FirstSeen == 0 || g.FirstSeen > g.LastSeen {
		t.Errorf("grup: %+v", g)
	}
	if f.last.Service != "orders-api" || f.last.Env != "prod" {
		t.Errorf("sorgu: %+v", f.last)
	}
	// aynı istek önbellekten
	w = httptest.NewRecorder()
	s.getLogExceptionGroups(w, httptest.NewRequest("GET", "/api/logs/exception-groups?service=orders-api&env=prod&range=30m", nil))
	if f.n() != 1 {
		t.Errorf("önbellek kullanılmadı: %d okuma", f.n())
	}
	// desteklenmeyen backend → 200 + unsupported
	s2 := logExcServer(stubLogStore{})
	w = httptest.NewRecorder()
	s2.getLogExceptionGroups(w, httptest.NewRequest("GET", "/api/logs/exception-groups?service=orders-api", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"unsupported":true`) || !strings.Contains(w.Body.String(), `"groups":[]`) {
		t.Errorf("desteklenmiyor: %d %s", w.Code, w.Body.String())
	}
	// beklenmeyen hata → 500, önbelleğe yazılmaz
	f3 := &fakeLogExcStore{err: errors.New("boom")}
	s3 := logExcServer(f3)
	for i := 0; i < 2; i++ {
		w = httptest.NewRecorder()
		s3.getLogExceptionGroups(w, httptest.NewRequest("GET", "/api/logs/exception-groups?service=orders-api", nil))
		if w.Code < 500 {
			t.Errorf("hata kodu: %d", w.Code)
		}
	}
	if f3.n() != 2 {
		t.Errorf("hata önbelleğe girmemeli: %d", f3.n())
	}
}

func TestClassifyLogExcErr(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{logstore.ErrLogExceptionsUnsupported, logExcUnsupported},
		{fmt.Errorf("x: %w", logstore.ErrLogExceptionsTeamDisabled), logExcUnsupported},
		{fmt.Errorf("ES: %w", context.DeadlineExceeded), logExcTimedOut},
		{errors.New("boom"), logExcFailed},
	} {
		if got, _ := classifyLogExcErr(context.Background(), c.err); got != c.want {
			t.Errorf("%v: %s want %s", c.err, got, c.want)
		}
	}
}

func TestRenderLogExcSectionTR(t *testing.T) {
	to := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	from := to.Add(-15 * time.Minute)
	o := logExcOutcome{State: logExcOK, Res: logExcFixture(from, to), FromMs: from.UnixMilli(), ToMs: to.UnixMilli()}
	got := renderLogExcSectionTR(o, time.UTC)
	t.Logf("\n%s", got)
	lines := strings.Split(strings.TrimSpace(got), "\n")
	if !strings.HasPrefix(lines[0], "Loglardaki exception grupları (log kaynaklı, son 15dk): 6 grup, toplam 47731 satır; teknik önce:") {
		t.Errorf("başlık: %q", lines[0])
	}
	if len(lines) != 7 || !strings.HasPrefix(lines[1], "- java.lang.NullPointerException · 12500 (teknik) · ilk 20.12 11:46 / son 20.12 11:59") ||
		!strings.Contains(lines[5], "java.sql.SQLException") || lines[6] != "… ve 1 grup daha." {
		t.Errorf("satırlar (teknik önce, ≤5):\n%s", got)
	}
	if strings.Contains(got, "OrderException") {
		t.Error("kodlu grup teknik beşliği geçmemeli")
	}
	if len(got) > 1500 {
		t.Errorf("bölüm %d B — tavan 1500", len(got))
	}
	// uzun alanlar kırpılır
	long := logExcOutcome{State: logExcOK, FromMs: o.FromMs, ToMs: o.ToMs, Res: &logstore.LogExceptionResult{Total: 1, Groups: []logstore.LogExceptionGroup{
		{Class: strings.Repeat("c", 400), Message: strings.Repeat("m", 400), Count: 1, Kind: "technical"}}}}
	if g := renderLogExcSectionTR(long, nil); len(g) > 400 {
		t.Errorf("kırpılmadı: %d B", len(g))
	}
	for _, c := range []struct {
		o    logExcOutcome
		want string
	}{
		{logExcOutcome{State: logExcUnsupported, Reason: "backend desteklemiyor"}, "okunamıyor (backend desteklemiyor) — log exception'ı 'yok' DEME"},
		{logExcOutcome{State: logExcTimedOut, FromMs: o.FromMs, ToMs: o.ToMs}, "zaman aşımına düştü — okunamadı, 'yok' DEME"},
		{logExcOutcome{State: logExcFailed, Reason: "boom", FromMs: o.FromMs, ToMs: o.ToMs}, "okunamadı (boom)"},
		{logExcOutcome{State: logExcOK, Res: &logstore.LogExceptionResult{}, FromMs: o.FromMs, ToMs: o.ToMs}, "bu pencerede log exception'ı yok"},
		{logExcOutcome{}, ""},
	} {
		g := renderLogExcSectionTR(c.o, time.UTC)
		if c.want == "" {
			if g != "" {
				t.Errorf("okunmadı → boş olmalı: %q", g)
			}
			continue
		}
		if !strings.Contains(g, c.want) || strings.Count(g, "\n") != 1 {
			t.Errorf("%s: %q", c.o.State, g)
		}
	}
}

func TestRenderLogExcBriefTR(t *testing.T) {
	to := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	from := to.Add(-15 * time.Minute)
	o := logExcOutcome{State: logExcOK, Res: logExcFixture(from, to), FromMs: from.UnixMilli(), ToMs: to.UnixMilli()}
	got := renderLogExcBriefTR(o)
	want := "Log kaynaklı teknik exception'lar (son 15dk, ilk 3): java.lang.NullPointerException ×12500; feign.FeignException$NotFound: [<n>] during [GET] to [http://svc.example.test/v<n>/items/<n… ×4400; java.net.SocketTimeoutException: Read timed out ×731.\n"
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	coded := logExcOutcome{State: logExcOK, Res: &logstore.LogExceptionResult{Groups: []logstore.LogExceptionGroup{{Class: "x.Y", Count: 3, Coded: 3, Kind: "coded"}}}}
	for _, c := range []logExcOutcome{coded, {State: logExcTimedOut}, {State: logExcUnsupported}, {}} {
		if g := renderLogExcBriefTR(c); g != "" {
			t.Errorf("teknik yok / okunamadı → sessiz: %q", g)
		}
	}
}

func TestTeamLogExcScope(t *testing.T) {
	to := time.Now()
	sc := teamLogExcScope([]string{"labels.team"}, []string{"team-alpha"}, "Team Alpha", []string{"a-api"}, "prod", to.Add(-time.Hour), to)
	if len(sc.TeamValues) != 1 || len(sc.Services) != 0 || sc.Env != "prod" {
		t.Errorf("takım alanı ayarlı: %+v", sc)
	}
	sc = teamLogExcScope(nil, []string{"team-alpha"}, "Team Alpha", []string{"a-api", "b-api"}, "", to.Add(-time.Hour), to)
	if len(sc.TeamValues) != 0 || strings.Join(sc.Services, ",") != "a-api,b-api" || sc.Team != "" {
		t.Errorf("takım alanı yok → servis kümesi: %+v", sc)
	}
}

// Servis exception demeti: span grupları ÖNCE, log bölümü sonra, örnek
// stack'ler en sonda; ikinci tur log okumasını önbellekten alır.
func TestServiceExceptionsBundleLogSection(t *testing.T) {
	f := &fakeSvcExcReader{rows: excFixtureRows(), stacks: excFixtureStacks()}
	installExcReader(t, f)
	to := time.Date(2026, 10, 23, 12, 30, 0, 0, time.UTC)
	lf := &fakeLogExcStore{res: logExcFixture(to.Add(-time.Hour), to)}
	s := &Server{logs: lf, cache: &ctxMemCache{m: map[string][]byte{}}}
	route := guidedRoute{Intent: guidedServiceExceptions, Service: "orders-api", Env: "prod"}
	evs, emit := captureEmit()
	ev, _, err := s.guidedServiceExceptionsBundle(context.Background(), emit, &route, to.Add(-3*time.Hour), to)
	if err != nil {
		t.Fatal(err)
	}
	iSpan, iLog := strings.Index(ev, "teknik hataları (exception grupları"), strings.Index(ev, "Loglardaki exception grupları (log kaynaklı")
	iStack := strings.Index(ev, "OrderService.reserve")
	if iSpan < 0 || iLog < iSpan || (iStack >= 0 && iStack < iLog) {
		t.Fatalf("sıra: span=%d log=%d stack=%d\n%s", iSpan, iLog, iStack, ev)
	}
	if lf.last.Service != "orders-api" || lf.last.Env != "prod" || lf.last.To.Sub(lf.last.From) != time.Hour {
		t.Errorf("okuma kapsamı / pencere tavanı: %+v", lf.last)
	}
	chip := false
	for _, e := range *evs {
		if m, ok := e.payload.(map[string]any); ok && m["tool"] == logExcTool {
			chip = true
		}
	}
	if !chip {
		t.Error("log_exception_groups adım çipi yok")
	}
	route2 := guidedRoute{Intent: guidedServiceExceptions, Service: "orders-api", Env: "prod"}
	if _, _, err := s.guidedServiceExceptionsBundle(context.Background(), emit, &route2, to.Add(-3*time.Hour), to); err != nil {
		t.Fatal(err)
	}
	if lf.n() != 1 {
		t.Errorf("ikinci tur önbellekten okumalı: %d", lf.n())
	}
	// zaman aşımı: tek satır, demet düşmez
	installExcReader(t, &fakeSvcExcReader{rows: excFixtureRows(), stacks: excFixtureStacks()})
	slow := &Server{logs: &fakeLogExcStore{err: fmt.Errorf("ES: %w", context.DeadlineExceeded)}, cache: &ctxMemCache{m: map[string][]byte{}}}
	route3 := guidedRoute{Intent: guidedServiceExceptions, Service: "orders-api"}
	ev3, _, err := slow.guidedServiceExceptionsBundle(context.Background(), emit, &route3, to.Add(-time.Hour), to)
	if err != nil || !strings.Contains(ev3, "zaman aşımına düştü — okunamadı, 'yok' DEME") {
		t.Errorf("zaman aşımı satırı: %v\n%s", err, ev3)
	}
	// yeteneksiz backend: bölüm yok, okuma yok
	installExcReader(t, &fakeSvcExcReader{rows: excFixtureRows(), stacks: excFixtureStacks()})
	plain := &Server{logs: stubLogStore{}, cache: &ctxMemCache{m: map[string][]byte{}}}
	route4 := guidedRoute{Intent: guidedServiceExceptions, Service: "orders-api"}
	ev4, _, _ := plain.guidedServiceExceptionsBundle(context.Background(), emit, &route4, to.Add(-time.Hour), to)
	if strings.Contains(ev4, "Loglardaki") {
		t.Errorf("yeteneksiz backend bölüm yazmamalı:\n%s", ev4)
	}
}
