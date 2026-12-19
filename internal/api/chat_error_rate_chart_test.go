package api

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func errBuckets(start time.Time, n int, spans, errs uint64) []chstore.ErrorBucket {
	out := make([]chstore.ErrorBucket, n)
	for i := range out {
		out[i] = chstore.ErrorBucket{T: start.Add(time.Duration(i) * 5 * time.Minute).Unix(), Spans: spans, Errors: errs}
	}
	return out
}

func TestBuildErrRateChart_TriggerTable(t *testing.T) {
	to := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	w := *priorErrRateWindows(to.Add(-time.Hour), to)
	cases := []struct {
		name      string
		cur, base []chstore.ErrorBucket
		want      bool
	}{
		{"rising ≥ +1 puan", errBuckets(w.CurFrom, 12, 1000, 30), errBuckets(w.BaseFrom, 12, 1000, 10), true},
		{"rising tam eşik", errBuckets(w.CurFrom, 12, 1000, 20), errBuckets(w.BaseFrom, 12, 1000, 10), true},
		{"eşik altı", errBuckets(w.CurFrom, 12, 1000, 19), errBuckets(w.BaseFrom, 12, 1000, 10), false},
		{"düz", errBuckets(w.CurFrom, 12, 1000, 10), errBuckets(w.BaseFrom, 12, 1000, 10), false},
		{"düşen", errBuckets(w.CurFrom, 12, 1000, 10), errBuckets(w.BaseFrom, 12, 1000, 80), false},
		{"cari veri yok", nil, errBuckets(w.BaseFrom, 12, 1000, 10), false},
		{"baseline yok", errBuckets(w.CurFrom, 12, 1000, 300), nil, false},
		{"hiç veri yok", nil, nil, false},
		{"hacim tabanı altı", errBuckets(w.CurFrom, 2, 50, 40), errBuckets(w.BaseFrom, 2, 50, 0), false},
	}
	for _, c := range cases {
		_, ok := buildErrRateChart("svc-a", w, "", errRateBuckets{Cur: c.cur, Base: c.base})
		if ok != c.want {
			t.Errorf("%s: got %v want %v", c.name, ok, c.want)
		}
	}
	if _, ok := buildErrRateChart("", w, "", errRateBuckets{Cur: errBuckets(w.CurFrom, 3, 100, 50), Base: errBuckets(w.BaseFrom, 3, 100, 0)}); ok {
		t.Error("servissiz grafik kuruldu")
	}
}

func TestBuildErrRateChart_PayloadShape(t *testing.T) {
	to := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	w := *priorErrRateWindows(to.Add(-30*time.Minute), to)
	cur := errBuckets(w.CurFrom, 6, 200, 10)
	cur[2].Spans = 0 // span'siz kova çizgiye girmez
	p, ok := buildErrRateChart("svc-a", w, "", errRateBuckets{Env: "uat", Cur: cur, Base: errBuckets(w.BaseFrom, 6, 200, 2)})
	if !ok {
		t.Fatal("artış bekleniyordu")
	}
	if p.Source != "error_rate" || p.Agg != "error_rate" || p.Service != "svc-a" || p.Env != "uat" || p.StepS != 300 {
		t.Fatalf("künye: %+v", p)
	}
	if len(p.Points) != 5 || len(p.Baseline) != 6 {
		t.Fatalf("nokta sayısı: cur %d base %d", len(p.Points), len(p.Baseline))
	}
	// Kesikli seri cari pencereye kaydırılır: ilk baseline noktası = cari pencere başı.
	if p.Baseline[0].Time != w.CurFrom.UnixNano() || p.Points[0].Time != w.CurFrom.UnixNano() {
		t.Fatalf("hiza: base %d cur %d want %d", p.Baseline[0].Time, p.Points[0].Time, w.CurFrom.UnixNano())
	}
	if p.Points[0].Value != 5 || p.BaselineValue != 1 || p.DeltaPt <= 3.9 {
		t.Fatalf("değerler: %+v", p)
	}
	if !strings.HasPrefix(p.Href, "/service?name=svc-a&env=uat") || !strings.Contains(p.Href, "range=custom:") || p.AllEnvs || p.Unequal || p.SpanHalfS != 0 {
		t.Fatalf("href: %s", p.Href)
	}
	raw, _ := json.Marshal(p)
	for _, k := range []string{`"source":"error_rate"`, `"points":`, `"baseline":`, `"baselineValue":`, `"deltaPt":`, `"fromNs":`, `"toNs":`, `"href":`} {
		if !strings.Contains(string(raw), k) {
			t.Errorf("JSON'da %s yok: %s", k, raw)
		}
	}
}

func TestErrRateChartKey_HashesAllInputs(t *testing.T) {
	to := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	w := *priorErrRateWindows(to.Add(-time.Hour), to)
	base := errRateChartKey("svc-a", "prod", w, 300)
	if base != errRateChartKey("svc-a", "prod", w, 300) {
		t.Fatal("anahtar kararsız")
	}
	w2 := w
	w2.CurTo = w.CurTo.Add(time.Minute)
	w3 := w
	w3.BaseFrom = w.BaseFrom.Add(-time.Hour)
	w4 := w
	w4.CurTo = w.CurTo.Add(10 * time.Second) // dakika içi: aynı anahtar
	for name, k := range map[string]string{
		"servis": errRateChartKey("svc-b", "prod", w, 300),
		"ortam":  errRateChartKey("svc-a", "uat", w, 300),
		"to":     errRateChartKey("svc-a", "prod", w2, 300),
		"base":   errRateChartKey("svc-a", "prod", w3, 300),
		"adım":   errRateChartKey("svc-a", "prod", w, 60),
		"ayraç":  errRateChartKey("svc-ap", "rod", w, 300),
	} {
		if k == base {
			t.Errorf("%s anahtara girmiyor", name)
		}
	}
	if errRateChartKey("svc-a", "prod", w4, 300) != base {
		t.Error("dakikaya yuvarlama yok")
	}
}

func TestErrRateWindows(t *testing.T) {
	to := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	if (errRateWindows{}).valid() {
		t.Error("boş pencere geçerli")
	}
	if priorErrRateWindows(to.Add(-25*time.Hour), to).valid() {
		t.Error("24 saatten uzun pencere geçerli")
	}
	a := absWindow{From: to.Add(-2 * time.Hour), To: to.Add(-time.Hour)}
	b := absWindow{From: to.Add(-time.Hour), To: to}
	w := compareErrRateWindows([]absWindow{b, a})
	if w == nil || !w.CurFrom.Equal(b.From) || !w.BaseFrom.Equal(a.From) {
		t.Fatalf("kıyas sırası: %+v", w)
	}
	if compareErrRateWindows([]absWindow{a}) != nil {
		t.Error("tek pencere kıyası")
	}
	svc, pw, ok := errRateWindowsFromREDTool(`{"service":"svc-a","from_ns":` + itoa64(to.Add(-time.Hour).UnixNano()) + `,"to_ns":` + itoa64(to.UnixNano()) + `,"metrics":[]}`)
	if !ok || svc != "svc-a" || !pw.CurTo.Equal(to) {
		t.Fatalf("araç ayrıştırma: %v %v %+v", ok, svc, pw)
	}
	if _, _, ok := errRateWindowsFromREDTool(`not json`); ok {
		t.Error("biçimsiz içerik kabul edildi")
	}
}

type fakeErrBucketReader struct {
	covers bool
	envs   []string
}

func (f *fakeErrBucketReader) ServiceErrorBuckets5m(_ context.Context, _, env string, from, _ time.Time) ([]chstore.ErrorBucket, error) {
	f.envs = append(f.envs, env)
	return errBuckets(from, 2, 10, 1), nil
}
func (f *fakeErrBucketReader) EnvSummaryCovers(context.Context, time.Time) bool { return f.covers }

func TestReadErrRateBuckets_EnvOnlyWhenCovered(t *testing.T) {
	to := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	w := *priorErrRateWindows(to.Add(-time.Hour), to)
	f := &fakeErrBucketReader{covers: false}
	d, err := readErrRateBuckets(context.Background(), f, "svc-a", "prod", w)
	if err != nil || d.Env != "" || f.envs[0] != "" || f.envs[1] != "" {
		t.Fatalf("kapsamsız ortam uygulandı: %+v %v", d, f.envs)
	}
	f = &fakeErrBucketReader{covers: true}
	d, _ = readErrRateBuckets(context.Background(), f, "svc-a", "prod", w)
	if d.Env != "prod" || f.envs[0] != "prod" || f.envs[1] != "prod" || len(d.Cur) != 2 || len(d.Base) != 2 {
		t.Fatalf("ortamlı okuma: %+v %v", d, f.envs)
	}
}

func TestClaimErrRateChart_OncePerTurn(t *testing.T) {
	bare := context.Background()
	for i := 0; i < 2; i++ {
		if !claimErrRateChart(bare) {
			t.Error("bekçisiz bağlam engellendi")
		}
	}
	ctx := withErrRateChartTurn(context.Background())
	if !claimErrRateChart(ctx) || claimErrRateChart(ctx) {
		t.Error("tur başına tek grafik değil")
	}
}

func TestBuildErrRateChart_ScopeAndUnequal(t *testing.T) {
	to := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	w := *priorErrRateWindows(to.Add(-time.Hour), to)
	d := errRateBuckets{Cur: errBuckets(w.CurFrom, 12, 1000, 50), Base: errBuckets(w.BaseFrom, 12, 1000, 10)}
	// Ortam soruldu, uygulanmadı (hükmün kapsamı): tüm ortamlar işareti, href'te env yok.
	p, ok := buildErrRateChart("svc-a", w, "prod", d)
	if !ok || !p.AllEnvs || p.Env != "" || strings.Contains(p.Href, "env=") {
		t.Fatalf("ortam-kör kapsam: %+v", p)
	}
	// Eşit olmayan kıyas: kıyas 2 saat, cari 1 saat → kesikli çizgi cari pencerenin sonunda kırpılır.
	cw := *compareErrRateWindows([]absWindow{{From: to.Add(-4 * time.Hour), To: to.Add(-2 * time.Hour)}, {From: to.Add(-time.Hour), To: to}})
	d = errRateBuckets{Cur: errBuckets(cw.CurFrom, 12, 1000, 50), Base: errBuckets(cw.BaseFrom, 24, 1000, 10)}
	p, ok = buildErrRateChart("svc-a", cw, "", d)
	if !ok || !p.Unequal || len(p.Baseline) != 12 {
		t.Fatalf("eşit olmayan pencere: ok=%v unequal=%v base=%d", ok, p.Unequal, len(p.Baseline))
	}
	for _, pt := range p.Baseline {
		if pt.Time >= p.ToNs {
			t.Fatalf("kırpılmamış nokta: %d ≥ %d", pt.Time, p.ToNs)
		}
	}
}

func TestLoopErrRateChartStep(t *testing.T) {
	to := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	content := `{"service":"svc-a","from_ns":` + itoa64(to.Add(-15*time.Minute).UnixNano()) + `,"to_ns":` + itoa64(to.Add(15*time.Minute).UnixNano()) + `,"window_s":900,"metrics":[]}`
	calls := 0
	var gotHalf int64
	produce := func(svc string, w *errRateWindows) string { calls++; gotHalf = w.SpanHalfS; return "NOT" }
	seen := map[string]bool{}
	if n := loopErrRateChartStep("get_metrics_for_span", content, false, seen, produce); n != "NOT" || gotHalf != 900 || !seen[errRateChartSeenKey("svc-a")] {
		t.Fatalf("ilk çağrı: note=%q half=%d seen=%v", n, gotHalf, seen)
	}
	// Aynı seri ikinci kez çizilmez (render_chart ya da önceki çağrı).
	if n := loopErrRateChartStep("get_metrics_for_span", content, false, seen, produce); n != "" || calls != 1 {
		t.Fatalf("tekrar çizildi: %q calls=%d", n, calls)
	}
	// render_chart aynı servis error_rate'i çizdiyse grafik yok; anahtar render_chart'ınkiyle aynı biçim.
	_, rkey := chatChartBlock(`{"ok":true,"spec":{"service":"svc-b","agg":"error_rate","rangeS":1800}}`)
	if rkey != errRateChartSeenKey("svc-b") {
		t.Fatalf("anahtar biçimi render_chart ile ayrışmış: %q", rkey)
	}
	if n := loopErrRateChartStep("get_metrics_for_span", strings.Replace(content, "svc-a", "svc-b", 1), false, map[string]bool{rkey: true}, produce); n != "" {
		t.Fatalf("render_chart serisi ikinci kez: %q", n)
	}
	for _, c := range []struct {
		tool  string
		isErr bool
	}{{"render_chart", false}, {"get_metrics_for_span", true}} {
		if n := loopErrRateChartStep(c.tool, content, c.isErr, map[string]bool{}, produce); n != "" {
			t.Errorf("%s err=%v: grafik denendi", c.tool, c.isErr)
		}
	}
	// Grafik yoksa (artış yok) anahtar işaretlenmez: render_chart sonra çizebilir.
	seen = map[string]bool{}
	loopErrRateChartStep("get_metrics_for_span", content, false, seen, func(string, *errRateWindows) string { return "" })
	if len(seen) != 0 {
		t.Fatalf("grafiksiz çağrı anahtar işaretledi: %v", seen)
	}
}

func TestAnnotateErrRateChart(t *testing.T) {
	if got := annotateErrRateChart(`{"service":"a"}`, "N"); got != `{"chart_note":"N","service":"a"}` {
		t.Fatalf("ek: %s", got)
	}
	if got := annotateErrRateChart(`{}`, "N"); got != `{"chart_note":"N"}` {
		t.Fatalf("boş nesne: %s", got)
	}
	if got := annotateErrRateChart(`{"a":1}`, ""); got != `{"a":1}` {
		t.Fatalf("notsuz değişti: %s", got)
	}
	if got := annotateErrRateChart(`düz metin`, "N"); got != `düz metin` {
		t.Fatalf("JSON olmayan değişti: %s", got)
	}
	var m map[string]any
	if json.Unmarshal([]byte(annotateErrRateChart(`{"service":"a","n":[1]}`, `tırnak "x"`)), &m) != nil || m["chart_note"] != `tırnak "x"` {
		t.Fatalf("geçersiz JSON: %v", m)
	}
}

// TestLoopErrRateChartWiring — döngü kablosu: not modele giden araç sonucuna
// girer ve render_chart ile aynı chartSeen kullanılır (kaynak pini).
func TestLoopErrRateChartWiring(t *testing.T) {
	src, err := os.ReadFile("copilot_chat.go")
	if err != nil {
		t.Fatal(err)
	}
	body := string(src)
	for _, want := range []string{
		"errChartNote := loopErrRateChartStep(tc.Name, oc.Content, oc.IsError, chartSeen,",
		"tr.Content = annotateErrRateChart(tr.Content, errChartNote)",
		"ctx = withErrRateChartTurn(ctx)",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("copilot_chat.go kablosu yok: %s", want)
		}
	}
	if i, j := strings.Index(body, "errChartNote := loopErrRateChartStep("), strings.Index(body, `if tc.Name == "render_chart" && !oc.IsError {`); i < 0 || j < 0 || j > i {
		t.Error("render_chart chartSeen işaretlemesi grafik adımından ÖNCE olmalı (aynı tur, aynı seri)")
	}
}

func TestAppendErrRateChart(t *testing.T) {
	w := priorErrRateWindows(time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC), time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC))
	called := 0
	produce := func() string { called++; return "GRAFİK\n" }
	if got := appendErrRateChart("kanıt\n", nil, w, guidedRoute{}, produce); got != "kanıt\nGRAFİK\n" || called != 1 {
		t.Fatalf("ekleme: %q", got)
	}
	for name, c := range map[string]struct {
		ev    string
		err   error
		w     *errRateWindows
		route guidedRoute
	}{
		"hata":        {"kanıt", errors.New("x"), w, guidedRoute{}},
		"aday yok":    {"kanıt", nil, nil, guidedRoute{}},
		"netleştirme": {"kanıt", nil, w, guidedRoute{DirectAnswer: "hangisi?"}},
		"boş kanıt":   {"", nil, w, guidedRoute{}},
	} {
		if got := appendErrRateChart(c.ev, c.err, c.w, c.route, produce); got != c.ev {
			t.Errorf("%s: değişti: %q", name, got)
		}
	}
	if called != 1 {
		t.Fatalf("üretici gereksiz çağrıldı: %d", called)
	}
}

// TestGuidedBundleErrRateWiring — guidedBundle kablosu: dört rota aday kurar,
// ortam yalnız pencere kıyasında uygulanır, ekleme appendErrRateChart'tan.
func TestGuidedBundleErrRateWiring(t *testing.T) {
	src, err := os.ReadFile("copilot_guided.go")
	if err != nil {
		t.Fatal(err)
	}
	i := strings.Index(string(src), "func (s *Server) guidedBundle(")
	j := strings.Index(string(src)[i+1:], "\nfunc ")
	body := string(src)[i : i+1+j]
	if n := strings.Count(body, "errChart = priorErrRateWindows(from, to)"); n != 3 {
		t.Errorf("servis sağlığı / kök neden / hata kaynağı adayı: %d (3 beklenir)", n)
	}
	for _, want := range []string{
		"errScope := errRateScope{Asked: route.Env}",
		"errChart = compareErrRateWindows(route.Windows)\n\t\terrScope.Env = route.Env",
		"evidence = appendErrRateChart(evidence, err, errChart, route,",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("guidedBundle kablosu yok: %q", want)
		}
	}
}
