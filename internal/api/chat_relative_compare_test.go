package api

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

var rcSvcs = []string{"orders-api", "content-api", "payments-api"}

// rcRoute — sorunun bugünkü router çıktısı + iki yeni ezme (copilotChatGuided sırası).
func rcRoute(q string, now time.Time) (guidedRoute, int64, string) {
	return rcRouteOn(q, "", now)
}

// rcRouteOn — ekranda ctxService açıkken aynı sıra: router ekran servisini
// alır (routeGuidedIntent ctxService), açık özne extractServiceEntity'den.
func rcRouteOn(q, ctxService string, now time.Time) (guidedRoute, int64, string) {
	r := loopCueGuidedRoute(q, routeGuidedIntent(q, rcSvcs, nil, nil, ctxService))
	norm := normalizeGuidedMsg(q)
	rs, ex := guidedRangeSExplicit(norm)
	if rr, _, rrs, label, ok := relativeCompareRoute(r, norm, ctxService, rcSvcs, now, rs, ex, time.UTC); ok {
		return rr, rrs, label
	}
	if dr, ok := errorAttributionRoute(r, norm, extractServiceEntity(norm, rcSvcs, nil), ctxService); ok {
		return dr, rs, ""
	}
	return r, rs, ""
}

func TestRelativeCompareRoute(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		q        string
		rangeS   int64
		baseFrom time.Time
	}{
		{"orders-api'in son 1 saatteki hata oranını önceki saatle karşılaştır", 3600, now.Add(-2 * time.Hour)},
		{"compare orders-api error rate with the previous hour", 3600, now.Add(-2 * time.Hour)},
		{"orders-api p95 gecikmesini dünkü aynı saatle karşılaştır", 3600, now.Add(-25 * time.Hour)},
		{"orders-api son 1 saat hata oranı geçen haftaya göre nasıl", 3600, now.Add(-7*24*time.Hour - time.Hour)},
	}
	for _, c := range cases {
		r, rs, label := rcRoute(c.q, now)
		if r.Intent != guidedWindowCompare || r.Service != "orders-api" || rs != c.rangeS || len(r.Windows) != 2 {
			t.Fatalf("%q: %+v rangeS=%d", c.q, r.Intent, rs)
		}
		if !r.Windows[1].To.Equal(now) || !r.Windows[0].From.Equal(c.baseFrom) || r.Windows[0].To.Sub(r.Windows[0].From) != time.Duration(c.rangeS)*time.Second {
			t.Errorf("%q: pencereler %v", c.q, r.Windows)
		}
		if !strings.HasPrefix(label, "kıyas: ") {
			t.Errorf("%q: etiket %q", c.q, label)
		}
		// Kıyas demeti döngüye tırmanmaz (süpürme / log / grafik dolgusu yok).
		if guidedEscalatesToLoop(r.Intent, chatLoopCue(c.q)) {
			t.Errorf("%q: window_compare tırmanmamalı", c.q)
		}
	}
	// Eski rotasında kalanlar.
	for q, want := range map[string]guidedIntent{
		"orders-api durumu nasıl":                                           guidedServiceHealth,
		"orders-api neden yavaş":                                            guidedRootCause,
		"orders-api hataları neler":                                         guidedServiceHealth,
		"orders-api son 1 saatteki hata oranı":                              guidedServiceHealth,
		"orders-api dün gece neler oldu":                                    guidedShiftSummary,
		"orders-api deploy öncesi ile karşılaştır":                          guidedDeployImpact,
		"orders-api ile content-api hata oranını önceki saatle karşılaştır": guidedFamilyHealth,
	} {
		if r, _, _ := rcRoute(q, now); r.Intent != want {
			t.Errorf("%q: %s, want %s", q, r.Intent, want)
		}
	}
	// Önek tuzakları ve evet/hayır geçmiş pencere sorusu: kıyas değil.
	for _, q := range []string{
		"orders-api redis bağlantısı önceki saatte koptu mu",
		"orders-api önceki saatte hata var mıydı",
		"orders-api geçen saat farklı bir şey oldu mu",
		"orders-api süreç önceki pencerede bitti mi",
		"orders-api istekleri reddedildi mi dünden beri",
		"thanks orders-api",
	} {
		if r, _, _ := rcRoute(q, now); r.Intent == guidedWindowCompare {
			t.Errorf("%q: window_compare olmamalı", q)
		}
		if b, _ := relCompareBaseline(guidedTokens(normalizeGuidedMsg(q))); b != "" {
			t.Errorf("%q: taban %q olmamalı", q, b)
		}
	}
	// Ölçü adı ya da ile eki taşıyan yalın biçim kıyastır.
	for _, q := range []string{"orders-api önceki saatte hata oranı neydi", "orders-api p95 önceki saatle nasıl"} {
		if r, _, _ := rcRoute(q, now); r.Intent != guidedWindowCompare {
			t.Errorf("%q: window_compare bekleniyordu (%s)", q, r.Intent)
		}
	}
	// "neden" sorusu göreli kıyas taşısa da kök nedende kalır; servis yoksa ezme yok.
	if _, _, _, _, ok := relativeCompareRoute(guidedRoute{Intent: guidedServiceHealth, Service: "orders-api"}, normalizeGuidedMsg("orders-api hata oranı neden önceki saate göre arttı"), "", rcSvcs, now, 1800, false, time.UTC); ok {
		t.Error("neden sorusu ezilmemeli")
	}
	if _, _, _, _, ok := relativeCompareRoute(guidedRoute{}, normalizeGuidedMsg("hata oranını önceki saatle karşılaştır"), "", rcSvcs, now, 1800, false, time.UTC); ok {
		t.Error("servissiz soru ezilmemeli")
	}
	// Ekran servisi özne olur.
	if r, _, _, _, ok := relativeCompareRoute(guidedRoute{}, normalizeGuidedMsg("hata oranını önceki saatle karşılaştır"), "orders-api", rcSvcs, now, 1800, false, time.UTC); !ok || r.Service != "orders-api" {
		t.Errorf("ekran servisi: %v %+v", ok, r)
	}
}

func TestErrorAttributionRoute(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	for _, q := range []string{
		"orders-api hataları hangi alt servisten kaynaklanıyor?",
		"orders-api hangi servise giderken hata alıyor",
		"which downstream are orders-api errors coming from",
	} {
		r, _, _ := rcRoute(q, now)
		if r.Intent != guidedTraceDrill || r.Service != "orders-api" {
			t.Errorf("%q: %s %q", q, r.Intent, r.Service)
		}
		if !errorAttributionAsk(normalizeGuidedMsg(q)) {
			t.Errorf("%q: demet hata kaynağı biçiminde okunmalı", q)
		}
	}
	for q, want := range map[string]guidedIntent{
		"orders-api durumu nasıl":                   guidedServiceHealth,
		"orders-api neden yavaş":                    guidedRootCause,
		"orders-api hataları neler":                 guidedServiceHealth,
		"orders-api hangi endpoint hata veriyor":    guidedServiceHealth,
		"orders-api topolojisi":                     guidedServiceTopology,
		"orders-api en çok hata veren operasyonlar": guidedTopErrorOps,
	} {
		if r, _, _ := rcRoute(q, now); r.Intent != want {
			t.Errorf("%q: %s, want %s", q, r.Intent, want)
		}
	}
	// Ekranda servis açıkken: filo / sahiplik / altyapı / log soruları hata
	// kaynağı kırılımına gitmez; güçlü işaret ve "bu servis" ekran servisini özne yapar.
	for _, q := range []string{
		"hangi servis hata veriyor?",
		"hangi servisler hata alıyor",
		"bu hata kime ait",
		"bu hata kime atanmış",
		"hangi altyapıda hata var",
		"payments-api loglarında hata hangi servisten geliyor",
		"loglarda hatalar hangi servisten kaynaklanıyor",
	} {
		if r, _, _ := rcRouteOn(q, "orders-api", now); r.Intent == guidedTraceDrill {
			t.Errorf("ekran orders-api, %q: trace_drill olmamalı", q)
		}
	}
	for _, q := range []string{
		"hatalar hangi alt servisten kaynaklanıyor",
		"nereye giderken hata alıyor",
		"bu servisin hataları hangi servisten geliyor",
	} {
		if r, _, _ := rcRouteOn(q, "orders-api", now); r.Intent != guidedTraceDrill || r.Service != "orders-api" {
			t.Errorf("ekran orders-api, %q: trace_drill bekleniyordu (%s %q)", q, r.Intent, r.Service)
		}
	}
	// Açık özne ekranı ezer.
	if r, _, _ := rcRouteOn("payments-api hataları hangi servisten geliyor", "orders-api", now); r.Intent != guidedTraceDrill || r.Service != "payments-api" {
		t.Errorf("açık özne: %s %q", r.Intent, r.Service)
	}
	// Geçmişli gecikme hedef sorusu bugünkü en yavaş trace demetinde kalır.
	if errorAttributionAsk(normalizeGuidedMsg("nereye giderken timeout almış")) {
		t.Error("timeout hedef sorusu hata kaynağı demetine gitmemeli")
	}
}

func TestRenderDownstreamErrorShareTR(t *testing.T) {
	edges := []chstore.DownstreamEdge{
		{Target: "content-api", Kind: "service", Calls: 1000, Errors: 30},
		{Target: "orders-db", Kind: "db", Calls: 500, Errors: 0},
		{Target: "payments-api", Kind: "service", Calls: 200, Errors: 90},
	}
	got := renderDownstreamErrorShareTR("orders-api", edges, nil)
	for _, w := range []string{"okunanlarda toplam 120 aşağı hata", "- payments-api (service): 90 hata / 200 çağrı (hata %45.0), aşağı hataların %75'i", "- content-api (service): 30 hata / 1000 çağrı (hata %3.0), aşağı hataların %25'i", "diğer 1 hedef"} {
		if !strings.Contains(got, w) {
			t.Errorf("%q yok:\n%s", w, got)
		}
	}
	if strings.Index(got, "payments-api") > strings.Index(got, "content-api") {
		t.Error("hata sayısına göre sıralı olmalı")
	}
	if got := renderDownstreamErrorShareTR("orders-api", edges[1:2], nil); !strings.Contains(got, "okunan 1 hedefte hata yok") || !strings.Contains(got, "ilk 30 hedef") {
		t.Errorf("hatasız kenarlar: %s", got)
	}
	if got := renderDownstreamErrorShareTR("orders-api", nil, errors.New("boom")); !strings.Contains(got, "OKUNAMADI") {
		t.Errorf("okuma hatası: %s", got)
	}
	cands := pickErrorDrillTraces([]chstore.TraceRow{{TraceID: "a", DurationMs: 900}, {TraceID: "b", DurationMs: 500, HasError: true}, {TraceID: "c", DurationMs: 700, HasError: true}, {TraceID: "d", DurationMs: 100, HasError: true}})
	if len(cands) != 2 || cands[0].Row.TraceID != "c" || cands[1].Row.TraceID != "b" {
		t.Errorf("hatalı trace seçimi: %+v", cands)
	}
}

// Bağlar: iki ezme ve demet seçimi copilot_guided.go'da kablolu.
func TestRelativeCompareErrorAttributionWiring(t *testing.T) {
	b, err := os.ReadFile("copilot_guided.go")
	if err != nil {
		t.Fatal(err)
	}
	src := stripGoCommentsAPI(string(b))
	for _, want := range []string{
		"relativeCompareRoute(route, norm, ctxService, svcNames, anchorTo, rangeS, explicitRange,",
		"errorAttributionRoute(route, norm, extractServiceEntity(norm, svcNames, envNames), ctxService)",
		"s.guidedTraceDrillBundleFor(ctx, emit, route.Service, route.Env, question, from, to, rangeS)",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("copilot_guided.go bağı eksik: %q", want)
		}
	}
	// Göreli kıyas mutlak pencerelerden SONRA (mutlak iki pencere kazanır).
	if a, r := strings.Index(src, "applyAbsoluteWindows(route, wins"), strings.Index(src, "relativeCompareRoute(route"); a < 0 || r < a {
		t.Error("göreli kıyas mutlak pencere işlenmesinden sonra olmalı")
	}
}
