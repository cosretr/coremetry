package api

// chat_detail_route_test.go — ayrıntı devri (chat_detail_route.go): ChatDetail
// değerlendirme kümesinin (evalset/detail/slots.json) soru sınıfları gerçek
// copilotChat handler'ından geçer (yönlendirme regresyon düzeneği); guided /
// niyet rotası sorunun ayrıntısını karşılamıyorsa demet koşmaz, tur
// detail_handover_<yuva> rotasıyla araç döngüsüne iner. Sade sorular guided'da
// kalır; detailRoute=off bugünkü yönlendirmeyle birebir aynı.

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/ai/aisurface"
	"github.com/cilcenk/coremetry/internal/chstore"
)

func setDetailRoute(t *testing.T, v string) {
	t.Helper()
	prev := chstore.CurrentCosreConversation()
	c := prev
	c.DetailRoute = v
	chstore.SetCosreConversation(c)
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
}

const drSvc = "orders-api" // sentetik (rig kataloğu)

var drPodPage = map[string]any{"page": map[string]any{"page": "pod", "pod": "orders-api-7d9f8b6c5-x2k4p", "service": drSvc}}

// drRun — soruyu v2 sohbetinden geçirir: (kademe, rota, guided kararları).
func drRun(t *testing.T, q string, extra map[string]any) (tier, route string, guided []string) {
	t.Helper()
	return drRunLLM(t, q, extra, noLLM(t))
}

func drRunLLM(t *testing.T, q string, extra map[string]any, llm *loopLLM) (tier, route string, guided []string) {
	t.Helper()
	var mu sync.Mutex
	prevSeam := guidedDispatchSeam
	guidedDispatchSeam = func(r guidedRoute) bool {
		mu.Lock()
		guided = append(guided, string(r.Intent))
		mu.Unlock()
		return true
	}
	t.Cleanup(func() { guidedDispatchSeam = prevSeam })
	prevCat := opCatalogSeam
	opCatalogSeam = func(context.Context, []string, int) ([]chstore.CatalogOperation, error) { return nil, nil }
	t.Cleanup(func() { opCatalogSeam = prevCat })
	rows := captureCosreRows(t)
	s, mc := newLoopTestServer(t, llm, "u-detail")
	mc.m["copilot:guided:svcnames"] = []byte(`["orders-api","billing-api"]`)
	mc.m["copilot:guided:envnames"] = []byte(`["prod","uat"]`)
	mc.m["copilot:guided:teamcat:v2"] = []byte(`[]`)
	ctxm := map[string]any{"conversation": "conv-detail"}
	for k, v := range extra {
		ctxm[k] = v
	}
	body := map[string]any{"messages": []map[string]any{{"role": "user", "text": q}}, "context": ctxm}
	postLoopChat(t, s, withCosreV2Loop(context.Background()), "u-detail", body)
	got := rows()
	if len(got) != 1 {
		t.Fatalf("%q: tek etkileşim satırı bekleniyordu, %d", q, len(got))
	}
	tier = got[0].Tier
	_, route, _, _ = aisurface.ParseTurnLabel(got[0].Surface)
	return tier, route, guided
}

// Klasik yol (döngü-önce kapalı): ChatDetail sınıfları ön kademede biter mi?
func TestDetailRouteHandsOverDetailQuestions(t *testing.T) {
	loopFirstOff(t)
	setDetailRoute(t, chstore.CosreArgFillOn)
	for _, tc := range []struct {
		q     string
		ctx   map[string]any
		route string // beklenen detail_handover_<yuva>
	}{
		{drSvc + " 5xx dönen istekleri göster", nil, "detail_handover_http_status"},
		{drSvc + " 500 hatası veren trace'ler", nil, "detail_handover_http_status"},
		{"status 429 olan çağrılar", nil, "detail_handover_http_status"},
		{drSvc + "'de ilk hata ne zaman görüldü", nil, "detail_handover_order_oldest"},
		{drSvc + " loglarında ilk hata", nil, "detail_handover_order_oldest"},
		{"when was the first error in " + drSvc + " logs", nil, "detail_handover_order_oldest"},
		{drSvc + " http 500 dönen çağrılar ve ilk hata logu", nil, "detail_handover_http_status"},
		{drSvc + " hata logları, healthcheck geçen satırlar hariç", nil, "detail_handover_exclude"},
		{"bu pod'un logları", drPodPage, "detail_handover_pod"},
		{"hata var mı", drPodPage, "detail_handover_pod"},
		{"son 5xx'ler", drPodPage, "detail_handover_http_status"},
		{"orders-api-7d9f8b6c5-x2k4p pod'unda 500 dönen istekler", nil, "detail_handover_http_status"},
		{"orders-api-7d9f8b6c5-x2k4p pod'unda ne oluyor", nil, "detail_handover_pod"},
		{"which pod has the most pool waits", nil, "detail_handover_family_db_pool"},
	} {
		tier, route, guided := drRun(t, tc.q, tc.ctx)
		if route != tc.route {
			t.Errorf("%q: kademe=%q rota=%q (guided kararları %v), want rota %q", tc.q, tier, route, guided, tc.route)
		}
		if len(guided) != 0 {
			t.Errorf("%q: demet koşmamalıydı: %v", tc.q, guided)
		}
		if tier == aisurface.TierGuided {
			t.Errorf("%q: guided kademesinde bitti", tc.q)
		}
	}
}

// Sade sorular (rota ayrıntıyı karşılıyor ya da ayrıntı yok) guided'da kalır.
func TestDetailRouteKeepsHonouredQuestions(t *testing.T) {
	loopFirstOff(t)
	setDetailRoute(t, chstore.CosreArgFillOn)
	for _, tc := range []struct{ q, route string }{
		{drSvc + " error logları", string(guidedLogErrors)},
		{drSvc + " hata logları", string(guidedLogErrors)},
		{drSvc + "'nin en son hata logu ne", string(guidedLogErrors)},
		{drSvc + " thread sayısı arttı mı", string(guidedResourceInvestigation)},
		{drSvc + " sağlığı nasıl?", string(guidedServiceHealth)},
		{"açık problemler neler?", string(guidedProblems)},
		{drSvc + " en son hatalı trace'ler", string(guidedFamilyTraces)},
		{"orders-api-7d9f8b6c5-x2k4p pod'unun thread sayısı", string(guidedResourceInvestigation)}, // pod + JVM thread: demet ikisini de okur
	} {
		tier, route, _ := drRun(t, tc.q, nil)
		if tier != aisurface.TierGuided || route != tc.route {
			t.Errorf("%q: kademe=%q rota=%q, want guided/%s", tc.q, tier, route, tc.route)
		}
	}
}

// detailRoute=off: yönlendirme bugünküyle aynı (ayrıntılı soru yine guided).
func TestDetailRouteOffKeepsTodaysRoute(t *testing.T) {
	loopFirstOff(t)
	for _, tc := range []struct {
		q     string
		ctx   map[string]any
		route string
	}{
		{drSvc + " 5xx dönen istekleri göster", nil, string(guidedServiceHealth)},
		{drSvc + " loglarında ilk hata", nil, string(guidedLogErrors)},
		{"bu pod'un logları", drPodPage, string(guidedPodHealth)},
		{drSvc + " hata logları, healthcheck geçen satırlar hariç", nil, string(guidedServiceHealthcheck)},
	} {
		setDetailRoute(t, chstore.CosreArgFillOff)
		tierOff, routeOff, _ := drRun(t, tc.q, tc.ctx)
		if tierOff != aisurface.TierGuided || routeOff != tc.route {
			t.Errorf("off %q: kademe=%q rota=%q, want guided/%s", tc.q, tierOff, routeOff, tc.route)
		}
		setDetailRoute(t, chstore.CosreArgFillOn)
		if _, routeOn, _ := drRun(t, tc.q, tc.ctx); !strings.HasPrefix(routeOn, detailHandoverRoutePrefix) {
			t.Errorf("on %q: rota %q devretmeliydi (testin ısırdığının kanıtı)", tc.q, routeOn)
		}
	}
}

// Kapalıyken (ya da v1 turunda) ctx'e ayrıntı konmaz → kapı hiç devretmez.
func TestDetailRouteOffByteIdentical(t *testing.T) {
	v2 := withCosreV2Loop(context.Background())
	setDetailRoute(t, chstore.CosreArgFillOff)
	if chatDetailRouteOn(v2) {
		t.Fatal("detailRoute=off açık sayıldı")
	}
	setDetailRoute(t, chstore.CosreArgFillOn)
	if !chatDetailRouteOn(v2) || chatDetailRouteOn(context.Background()) {
		t.Fatal("kapı: yalnız v2 + on")
	}
	if detailHandover(context.Background(), guidedRoute{Intent: guidedLogErrors}) {
		t.Fatal("ayrıntısız ctx devretmez")
	}
	if withDetailTurn(context.Background(), nil) != context.Background() {
		t.Fatal("nil ayrıntı ctx'i değiştirmez")
	}
}

// Honour tablosu: değer düzeyinde karar ve tablo dışı rota.
func TestDetailUnhonoured(t *testing.T) {
	sl := func(q string) detailTurn { return detailTurn{Slots: extractChatSlots(q)} }
	for _, tc := range []struct {
		intent guidedIntent
		d      detailTurn
		want   string
	}{
		{guidedLogErrors, sl(drSvc + " error logları"), ""},
		{guidedLogErrors, sl(drSvc + " uyarı logları"), detailSeverityWarn},
		{guidedLogErrors, sl(drSvc + " warn logs since morning"), detailSeverityWarn},
		{guidedLogErrors, sl(drSvc + " loglarında ilk hata"), detailOrderOldest},
		{guidedLogErrors, sl(drSvc + ` loglarında "connection reset" geçen satırlar`), detailText},
		{guidedLogErrors, sl(drSvc + " loglarında hem timeout hem retry kelimesi geçen satırlar"), detailMatch},
		{guidedLogErrors, sl(drSvc + " loglarında refused ya da unreachable kelimelerinden biri geçen satırlar"), detailMatch},
		{guidedTraceSearch, sl(drSvc + "'de tenant.id değeri t-042 olan trace'ler"), ""},
		{guidedServiceHealth, sl(drSvc + "'de payment.method değeri kart olan istekler"), detailAttr},
		{guidedDBHealth, sl(drSvc + " bağlantı havuzu doldu mu"), detailFamilyPool},
		{guidedResourceInvestigation, sl(drSvc + " hikari active connections"), detailFamilyPool},
		{guidedResourceInvestigation, detailTurn{Pod: "p-1", Slots: extractChatSlots("thread sayısı")}, ""},
		{guidedPodHealth, detailTurn{Pod: "p-1"}, detailPod},
		{guidedServiceHealth, detailTurn{PastDay: "geçen salı (01.12)"}, detailPastDay},
		{guidedHowTo, sl(drSvc + " 5xx nereden görürüm"), ""}, // tablo dışı: devir yok
		{guidedServiceHealth, sl(drSvc + " sağlığı nasıl"), ""},
	} {
		if got := detailUnhonoured(tc.intent, tc.d); got != tc.want {
			t.Errorf("%s %+v → %q, want %q", tc.intent, tc.d, got, tc.want)
		}
	}
}

// Yeni yuvalar: deterministik ayrıştırma ve yanlış pozitif sınırları.
func TestDetailSlotsMatchExcludeAttr(t *testing.T) {
	for _, tc := range []struct {
		q                         string
		match, text, excl, k, val string
	}{
		{"orders-api loglarında hem timeout hem retry kelimesi geçen satırlar", "all_words", "timeout retry", "", "", ""},
		{"orders-api loglarında refused ya da unreachable kelimelerinden biri geçen satırlar", "any_word", "refused unreachable", "", "", ""},
		{"orders-api hem loglarına hem trace'lerine bak", "", "", "", "", ""},
		{"loglar ya da trace'ler", "", "", "", "", ""},
		{"orders-api hata logları, healthcheck geçen satırlar hariç", "", "", "healthcheck", "", ""},
		{"logs excluding healthcheck", "", "", "healthcheck", "", ""},
		{"orders-api'de tenant.id değeri t-042 olan trace'ler", "", "", "", "tenant.id", "t-042"},
		{"orders-api'de payment.method değeri Kart olan istekler", "", "", "", "payment.method", "Kart"},
		{"tenant.id=T-9 olan trace'ler", "", "", "", "tenant.id", "T-9"},
		{"mainframe-gw.example.test yavaş mı", "", "", "", "", ""},
	} {
		s := extractChatSlots(tc.q)
		if s.Match != tc.match || (tc.text != "" && s.Text != tc.text) || s.Exclude != tc.excl || s.AttrKey != tc.k || s.AttrValue != tc.val {
			t.Errorf("%q → %+v", tc.q, s)
		}
	}
	has := func(tool, prop, val string) bool { return true }
	line := chatSlotLineTR(extractChatSlots("orders-api hata logları, healthcheck geçen satırlar hariç"), has)
	if !strings.Contains(line, `query_logs severity=error exclude="healthcheck"`) {
		t.Errorf("öneri satırı: %q", line)
	}
}

// Geçmiş gün: çıpalanmamış pencere ayrıntıdır; durum çıpaladıysa değildir.
func TestBuildDetailTurnPastDayAndPod(t *testing.T) {
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	in := detailTurnInput{Question: "geçen salı orders-api'de sorun var mıydı", Now: now, Loc: time.UTC, Services: []string{"orders-api"}}
	if d := buildDetailTurn(in); d.PastDay == "" {
		t.Fatal("çıpasız geçmiş gün ayrıntı olmalı")
	}
	in.Anchored = true
	if d := buildDetailTurn(in); d.PastDay != "" {
		t.Fatal("çıpalanmış pencere ayrıntı değil (guided o pencereyi okur)")
	}
	if d := buildDetailTurn(detailTurnInput{Question: "dün orders-api nasıldı", Now: now}); d.PastDay != "" {
		t.Fatal("dün mevcut pencere ifadesi (guided karşılar)")
	}
	if d := buildDetailTurn(detailTurnInput{Question: "orders-api-7d9f8b6c5-x2k4p pod'unda ne oluyor", Services: []string{"orders-api"}, Now: now}); d.Pod != "orders-api-7d9f8b6c5-x2k4p" {
		t.Fatalf("soru pod'u: %q", d.Pod)
	}
	if d := buildDetailTurn(detailTurnInput{Question: "orders-api nasıl", Services: []string{"orders-api"}, Now: now}); d.Pod != "" {
		t.Fatal("servis adı pod değildir")
	}
}

// Niyet kademesi (sahte sınıflandırıcı): guided'a oturmayan "uyarı logları"
// sınıflandırıcıda log_errors'a eşlenir; açıkken demet koşmaz, döngüye iner.
func TestDetailRouteIntentTierHandsOver(t *testing.T) {
	loopFirstOff(t)
	const q = drSvc + " uyarı logları"
	classifier := func(t *testing.T) *loopLLM {
		return newLoopLLM(t, func(int, map[string]any) map[string]any {
			return map[string]any{"content": `{"intent":"log_errors","service":"` + drSvc + `"}`}
		})
	}
	setDetailRoute(t, chstore.CosreArgFillOff)
	if tier, route, guided := drRunLLM(t, q, nil, classifier(t)); tier != aisurface.TierIntent || route != string(guidedLogErrors) {
		t.Fatalf("off: kademe=%q rota=%q guided=%v, want intent/log_errors (bugünkü yol)", tier, route, guided)
	}
	setDetailRoute(t, chstore.CosreArgFillOn)
	tier, route, guided := drRunLLM(t, q, nil, classifier(t))
	if tier == aisurface.TierIntent || route != "detail_handover_severity_warn" || len(guided) != 0 {
		t.Fatalf("on: kademe=%q rota=%q guided=%v, want döngü + detail_handover_severity_warn", tier, route, guided)
	}
}

// Ayar: varsayılan on; PUT off kabul eder, bilinmeyen değeri reddeder.
func TestCosreDetailRouteSetting(t *testing.T) {
	cur := chstore.DefaultCosreConversation()
	if cur.DetailRoute != chstore.CosreArgFillOn {
		t.Fatal("varsayılan on olmalı")
	}
	off := chstore.CosreArgFillOff
	out, err := mergeCosreConversationPut(cur, cosreConversationPut{DetailRoute: &off})
	if err != nil || out.DetailRoute != off {
		t.Fatalf("%v %q", err, out.DetailRoute)
	}
	bad := "maybe"
	if _, err := mergeCosreConversationPut(cur, cosreConversationPut{DetailRoute: &bad}); err == nil {
		t.Fatal("bilinmeyen değer reddedilmeli")
	}
}
