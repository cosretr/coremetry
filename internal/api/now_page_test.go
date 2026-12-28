package api

// "Şu an" sayfası: pencere, önbellek anahtarı, sınıflandırma, başlangıç, yayın
// bağı, ısıtma. Adlar ve sayılar uydurma.

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

var nowT0 = time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)

func nowAt(min int) int64 { return nowT0.Add(time.Duration(min) * time.Minute).UnixNano() }

// nowSeries — 5 dakikalık dilimler: badFrom..badTo (dahil değil) arası kötü.
func nowSeries(n, badFrom, badTo int, good, bad sparkPoint) []sparkPoint {
	out := make([]sparkPoint, n)
	for i := range out {
		p := good
		if i >= badFrom && i < badTo {
			p = bad
		}
		p.T = nowAt(i * 5)
		out[i] = p
	}
	return out
}

func nowTestInputs() nowInputs {
	return nowInputs{window: "1h", from: nowT0, to: nowT0.Add(time.Hour), releasesOn: true}
}

func nowNames(rows []NowRow) []string {
	out := []string{}
	for _, r := range rows {
		out = append(out, r.Service)
	}
	return out
}

func TestNowWindowAndKey(t *testing.T) {
	for in, want := range map[string]string{"": "1h", "1h": "1h", "8h": "8h", "12h": "12h", "24h": "24h", "7d": "1h", "90m": "1h"} {
		got, d := nowWindow(in)
		if got != want || d != nowWindows[want] {
			t.Errorf("%q → %s %v", in, got, d)
		}
	}
	base := nowKey("1h", true, "v2")
	for _, other := range []string{nowKey("8h", true, "v2"), nowKey("1h", false, "v2"), nowKey("1h", true, "v1")} {
		if other == base {
			t.Errorf("girdi anahtarda yok: %s", other)
		}
	}
}

func TestNowClassifies(t *testing.T) {
	in := nowTestInputs()
	in.teams = map[string]string{"checkout": "ekip-a"}
	in.problems = []InboxItem{
		{ID: "problem:p-1", Kind: "problem", Service: "checkout", Title: "Hata oranı", StartedAt: nowAt(38)},
		{ID: "problem:p-2", Kind: "problem", Service: "checkout", Title: "Yanıt süresi", StartedAt: nowAt(30)},
		{ID: "problem:p-3", Kind: "problem", Service: "db:oracle@ORDERS", SubjectKind: "db", Title: "Bağlantı", StartedAt: nowAt(50)},
	}
	in.changes = []chstore.ChangedService{
		{Service: "checkout", Direction: chstore.ChangeWorse, BaselineErr: .001, CurrentErr: .05, BaselineRate: 60, CurrentRate: 61, Score: 90},
		{Service: "search", Direction: chstore.ChangeWorse, BaselineP99Ms: 300, CurrentP99Ms: 900, P99DeltaPct: 200, BaselineRate: 10, CurrentRate: 10, Score: 100},
		{Service: "stock", Direction: chstore.ChangeLost, BaselineRate: 48, CurrentRate: 2, RateDeltaPct: -96, Score: 50},
		{Service: "cart", Direction: chstore.ChangeWorse, BaselineRate: 100, CurrentRate: 160, RateDeltaPct: 60, Score: 30},
		{Service: "coupon", Direction: chstore.ChangeWorse, BaselineErr: 0, CurrentErr: .04, BaselineRate: 9, CurrentRate: 9, Score: 20},
		{Service: "calm", Direction: chstore.ChangeBetter, Score: 80},
	}
	good := sparkPoint{Spans: 3000, Errs: 3, P99Ms: 300}
	points := map[string][]sparkPoint{
		"search": nowSeries(12, 6, 12, good, sparkPoint{Spans: 3000, P99Ms: 1500}),
		"stock":  nowSeries(1, 0, 0, sparkPoint{Spans: 14400}, sparkPoint{}),
		"coupon": nowSeries(12, 2, 5, good, sparkPoint{Spans: 3000, Errs: 600, P99Ms: 300}),
	}
	p := buildNowPage(in, points)

	if got := nowNames(p.Rows); !slices.Equal(got, []string{"db:oracle@ORDERS", "checkout", "stock", "search"}) {
		t.Fatalf("sıra: %v", got)
	}
	co := p.Rows[1]
	if len(co.Problems) != 2 || co.Problems[0].ID != "p-2" || co.SinceNs != nowAt(30) || co.Team != "ekip-a" || co.Signal != nowSignalErr {
		t.Errorf("iki Problem tek satırda, başlangıç en eskisi: %+v", co)
	}
	if p.Rows[0].Err != nil || p.Rows[0].Points != nil {
		t.Errorf("DB öznesinin span değeri olmaz: %+v", p.Rows[0])
	}
	if st := p.Rows[2]; st.State != nowStateLost || st.SinceNs != nowAt(5) || st.SinceEdge {
		t.Errorf("trafik 10:05'te kesildi: %+v", st)
	}
	if se := p.Rows[3]; se.Signal != nowSignalP99 || se.SinceNs != nowAt(30) {
		t.Errorf("yavaşlama 10:30'da başladı: %+v", se)
	}
	// Pencere içinde düzelen satır bozuk listesinde kalmaz.
	if len(p.Recovered) != 1 || p.Recovered[0].Service != "coupon" || p.Recovered[0].SinceNs != nowAt(10) || p.Recovered[0].EndedNs != nowAt(25) {
		t.Errorf("düzelen: %+v", p.Recovered)
	}
	if len(p.TrafficUp) != 1 || p.TrafficUp[0].Service != "cart" {
		t.Errorf("yalnız trafiği artan servis bozuk sayılmaz: %+v", p.TrafficUp)
	}
	if p.Total != 4 {
		t.Errorf("total %d", p.Total)
	}
}

// Zaman çizgisi okunamadıysa satır düşmez, yalnız başlangıcı boş kalır.
func TestNowKeepsRowsWithoutPoints(t *testing.T) {
	in := nowTestInputs()
	in.partial = []string{"points"}
	in.changes = []chstore.ChangedService{
		{Service: "search", Direction: chstore.ChangeWorse, CurrentErr: .2, BaselineRate: 1, CurrentRate: 1},
		{Service: "stock", Direction: chstore.ChangeLost, BaselineRate: 48, RateDeltaPct: -100},
	}
	p := buildNowPage(in, map[string][]sparkPoint{})
	if len(p.Rows) != 2 || p.Rows[0].SinceNs != 0 || p.Rows[1].SinceNs != 0 || !slices.Contains(p.Partial, "points") {
		t.Fatalf("%+v partial %v", p.Rows, p.Partial)
	}
}

func TestNowSpell(t *testing.T) {
	c := chstore.ChangedService{BaselineErr: .01, CurrentErr: .11}
	pts := func(errs ...float64) []NowPoint {
		out := []NowPoint{}
		for i, e := range errs {
			if e < 0 {
				out = append(out, NowPoint{T: nowAt(i * 5)}) // trafik yok
				continue
			}
			out = append(out, NowPoint{T: nowAt(i * 5), Rate: 10, Err: &e})
		}
		return out
	}
	cases := []struct {
		name            string
		errs            []float64
		ok, edge, going bool
		start, end      int
	}{
		{"ortada başladı", []float64{0, 0, .2, .2, .2}, true, false, true, 10, 25},
		{"pencere başından beri", []float64{.2, .2, .2, .2, .2}, true, true, true, 0, 25},
		{"tek dilimlik ara bölmez", []float64{0, .2, 0, .2, .2}, true, false, true, 5, 25},
		{"uzun ara böler", []float64{.2, .2, 0, 0, .2}, true, false, true, 20, 25},
		{"bitti", []float64{0, .2, .2, 0, 0, 0}, true, false, false, 5, 15},
		{"son dilim boş", []float64{0, 0, .2, .2, -1}, true, false, true, 10, 20},
		{"hiç geçmedi", []float64{0, 0, 0}, false, false, false, 0, 0},
	}
	for _, tc := range cases {
		sp, ok := nowSpellOf(c, nowSignalErr, pts(tc.errs...), 5*time.Minute)
		if ok != tc.ok || (ok && (sp.Start != nowAt(tc.start) || sp.End != nowAt(tc.end) || sp.Edge != tc.edge || sp.Ongoing != tc.going)) {
			t.Errorf("%s: %+v ok=%v", tc.name, sp, ok)
		}
	}
}

// Dolmamış son dilim geçen süresine bölünür; bir dakikadan kısaysa çizilmez.
func TestNowPointsPartialSlot(t *testing.T) {
	in := []sparkPoint{{T: nowAt(0), Spans: 600}, {T: nowAt(5), Spans: 240, Errs: 24, P99Ms: 80}}
	got := nowPoints(in, nowT0, nowT0.Add(7*time.Minute), 5*time.Minute)
	if len(got) != 2 || got[0].Rate != 2 || got[1].Rate != 2 || *got[1].Err != .1 {
		t.Fatalf("%+v", got)
	}
	if got := nowPoints(in, nowT0, nowT0.Add(5*time.Minute+30*time.Second), 5*time.Minute); len(got) != 1 {
		t.Fatalf("30 saniyelik dilim çizilmemeli: %+v", got)
	}
	if got := nowPoints(nil, nowT0, nowT0.Add(10*time.Minute), 5*time.Minute); len(got) != 2 || got[0].Err != nil || got[0].Rate != 0 {
		t.Fatalf("trafiksiz dilim: hız 0, hata boş: %+v", got)
	}
}

func TestNowReleases(t *testing.T) {
	in := nowTestInputs()
	in.problems = []InboxItem{
		{ID: "problem:p-1", Kind: "problem", Service: "checkout", StartedAt: nowAt(20)},
		{ID: "problem:p-2", Kind: "problem", Service: "search", StartedAt: nowAt(55)},
	}
	at := func(min int) time.Time { return time.Unix(0, nowAt(min)) }
	rel := func(svc, tag string, min int) chstore.RolloutRow {
		r := chstore.RolloutRow{Service: svc, Services: []string{svc}}
		r.Workload, r.ImageTag, r.StartedAt = svc, tag, at(min)
		return r
	}
	in.releases = []chstore.RolloutRow{rel("checkout", "v2", -4), rel("search", "v7", 10), rel("cart", "v3", 40)}
	p := buildNowPage(in, nil)
	se, co := p.Rows[0], p.Rows[1]
	if co.Release == nil || co.Release.Version != "v2" || len(co.Releases) != 0 {
		t.Errorf("başlangıçtan 24 dk önceki yayın satıra yazılır, pencere dışındaki işaret çizilmez: %+v", co)
	}
	if se.Release != nil || len(se.Releases) != 1 {
		t.Errorf("45 dk önceki yayın bağlanmaz ama çizgide durur: %+v", se)
	}
	if p.ReleasesTotal != 2 || p.Releases[0].Service != "cart" || p.Releases[0].BrokeAt != 0 {
		t.Errorf("liste yalnız pencereyi, en yeni önce sayar: %+v", p.Releases)
	}
}

func TestNowNewErrors(t *testing.T) {
	got := nowNewErrors([]chstore.ExceptionGroup{
		{Fingerprint: "old", FirstSeen: nowAt(-10), Occurrences: 900},
		{Fingerprint: "few", FirstSeen: nowAt(3), Occurrences: 4},
		{Fingerprint: "many", FirstSeen: nowAt(5), Occurrences: 40},
	}, nowAt(0))
	if len(got) != 2 || got[0].Fingerprint != "many" {
		t.Fatalf("%+v", got)
	}
}

// Isıtma yalnız varsayılan pencere için ve yalnız sayfa açıldıysa; anahtar
// sayfanın isteğiyle aynı.
func TestNowWarm(t *testing.T) {
	i := slices.IndexFunc(pageWarmRegistry, func(p pageWarmPage) bool { return p.Name == "now" })
	if i < 0 || !pageWarmRegistry[i].OnVisit {
		t.Fatal("now kayıtta ve koşullu olmalı")
	}
	reqs := pageWarmRegistry[i].Requests(nowT0, nowT0, "")
	if len(reqs) != 1 {
		t.Fatalf("%d istek", len(reqs))
	}
	s := pageWarmTestServer(t)
	warm := pageWarmProbeKey(t, s, reqs[0].Route, reqs[0].Handle, reqs[0].Query.Encode())
	if page := pageWarmProbeKey(t, s, reqs[0].Route, reqs[0].Handle, "w=1h"); warm != page {
		t.Errorf("anahtar ayrıştı: %s / %s", warm, page)
	}
	b, err := os.ReadFile("../../frontend/src/pages/now/nowWindow.ts")
	if err != nil || !strings.Contains(string(b), "NOW_DEFAULT: NowWindow = '1h'") {
		t.Errorf("sayfanın varsayılanı değişti (%v): nowDefaultWindow'u güncelle", err)
	}
}
