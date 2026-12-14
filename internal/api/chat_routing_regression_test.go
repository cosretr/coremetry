package api

// chat_routing_regression_test.go — v0.10.1464: CoSRE YÖNLENDİRME REGRESYON
// KÜMESİ (operatör, 2026-10-23: "her yanlış yönlendirme bir ekran görüntüsüyle
// bulunuyor ve tek tek yamanıyor").
//
// Her satır operatörün bildirdiği (ya da bir düzeltmenin bozmaması gereken
// komşu) bir soruyu GERÇEK copilotChat handler'ından geçirir: sohbet geçmişi
// süzgeci, kapsam/çekmece kapısı (chatScopeDrawerGate + withWikiMention),
// hafıza, wiki, operasyon ön-getirmesi (endpoint anması → yol-yalnız →
// dış-yol sondası), guided router (routeGuidedIntentExt), çekmece, RAG, niyet
// sınıflandırıcısı (sahte model) ve serbest döngü — kademe sırası neyse o.
// Turun cosre_interactions satırı (cosreInteractionSeam) KADEMEYİ + rotayı
// söyler; guided rota kararı guidedDispatchSeam'de yakalanır.
//
// Sahteler: model = httptest OpenAI-uyumlu uç (loopLLM / offTopicLLM), katalog
// = önbellek (svcnames/envnames/exthosts), giden çağrı okuyucusu =
// fakeOutboundReader, operasyon kataloğu = opCatalogSeam, wiki = fakeWikiAPI.
// Store YOK: prefetch demetleri (servis sağlığı, db, pod…) koşmaz — dikiş rota
// kararından sonra turu bitirir. outbound_call demeti LLM'siz ve store'suz
// koştuğu için uçtan uca çalışır (passThrough).
//
// Bilinçli sınırlar (her biri kendi testinde):
//   - RAG kademesi etkin değil (s.rag nil): telemetri sorusunun guided'da
//     kalması RAG'ın ÖNÜNDE karar verildiğini kanıtlar (TestChatTierOrderIsPinned).
//   - Katalogda BULUNAN endpoint (operation kademesi) store ister; burada katalog
//     boş, yol-yalnız dal koşar. Katalog dalı: chat_operation_prefetch testleri.
//   - Servis sağlığı grafiği demetin içinde çizilir; "span grafiği yok" bayrağı
//     demetin kaynağını okur (TestServiceHealthBundleChartWiring ile aynı kural).
//   - Sınıflandırıcının KENDİSİ (model off_topic diyecek mi) LLM'e bağlı:
//     o yarı evalset'te (internal/copilot/evalset/intent.json, intent-offtopic-*);
//     burada sahte model off_topic der, test sunucunun ne yaptığını pinler.
//
// ── YENİ YANLIŞ YÖNLENDİRME BİLDİRİLDİĞİNDE (operatörün akışı) ──────────────
//  1. Sorunun METNİNİ (adları sentetikle: orders-api, billing-api,
//     *.example.test; kurum adı YOK) ve bağlamını (servis sayfası? trace
//     çekmecesi?) routingRegressionRows'a bir satır olarak ekle; release
//     alanına düzeltmeyi taşıyacak sürümü yaz, wantTier/wantRoute BEKLENEN
//     (doğru) yönlendirme.
//  2. `go test ./internal/api/ -run TestRoutingRegression -v` — satır kırmızı
//     olmalı (bugünkü yanlış kademe/rota mesajda görünür). Yeşilse bildirilen
//     hata yönlendirme değil (cevap/demet kusuru): satırı yine de bırak.
//  3. Düzelt; satır yeşile döner. Düzeltmenin komşusu olan soruları da ekle
//     (aynı sözcüğü taşıyıp BAŞKA yere gitmesi gerekenler) — kırılmasınlar.
//  4. Sınıflandırıcı (LLM) yarısı ise vakayı evalset intent.json'a da ekle.
//  Haftalık aday listesi: /ai › "Şüpheli yönlendirmeler" (GET /api/ai/routing-report).

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/ai/aisurface"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/wiki"
)

const (
	rrSvc      = "orders-api"
	rrMainHost = "mainframe-gw.example.test"
	rrESBHost  = "esbprod.example.test"
	rrConv     = "conv-routing"
)

// routingRow — tek regresyon satırı.
type routingRow struct {
	release string         // satırı pinleyen sürüm ("komşu" = düzeltmenin bozmaması gereken)
	name    string         // kısa açıklama
	q       string         // kullanıcının sorusu (sentetik adlar)
	ctx     map[string]any // istek bağlamı (servis sayfası, çekmece…); nil = global CoSRE
	setup   func(t *testing.T, s *routingRig)

	wantTier  string // aisurface.Tier*
	wantRoute string // guided rota (guidedIntent); "" = rota YOK (guided'a hiç girmemeli)

	noLLM        bool     // model hiç çağrılmamalı (deterministik cevap)
	noSpanChart  bool     // servis sağlığı: span grafiği çiti yok (v0.10.1453)
	ansPrefix    string   // cevap bu önekle başlamalı
	ansNot       []string // cevapta OLMAMALI (ör. "veri bulunamadı")
	ansHas       []string // v0.10.1468 — cevapta OLMALI (ör. ortam beyanı)
	ansSuffix    string   // v0.10.1485 — cevap bu sonekle bitmeli (genel cevap: kapsam notu en altta)
	generalShape bool     // v0.10.1485 — genel cevap sözleşmesi (assertOffTopicGeneralShape)
	v2           bool     // v0.10.2135 — istek v2 sohbetinden (cosreV2Marked); false = v1 yolu
	// v0.10.2138 — devam sorusu: önceki kullanıcı turları (eskiden yeniye) ve
	// konuşmanın Redis sohbet bağlamı (copilot:ctx:u-route:conv-routing).
	prior   []string
	chatCtx *ChatContext
	// v0.10.2449 — guided'a girmeyip niyet kademesine ya da serbest döngüye
	// düşmesi yeterli (araç seçimi döngüde; ipucu chat_lookup_route_test.go).
	loopOK bool
}

// routingRig — satırın sahte dünyası.
type routingRig struct {
	offLLM  *offTopicLLM // set edilirse model bu (niyet = off_topic); yoksa noLLM
	cache   map[string][]byte
	outRead *fakeOutboundReader
	excRead *fakeSvcExcReader // v0.10.1486 — service_exceptions demeti store'suz koşar
}

func rrSvcPage() map[string]any {
	return map[string]any{"service": rrSvc, "page": map[string]any{"page": "service", "path": "/services/" + rrSvc, "service": rrSvc}}
}

// rrTraceDrawer — trace çekmecesi bağlamı (AIDrawerBody şekli).
func rrTraceDrawer() map[string]any {
	return map[string]any{
		"explain": "KONU: CoSRE'ye sor · trace 4bf92f35\n**Bulgu** — orders-api p95 1830 ms.",
		"subject": "trace:" + tfTrace, "trace": tfTrace, "service": rrSvc,
		"page": map[string]any{"page": "trace", "path": "/trace", "traceId": tfTrace, "service": rrSvc},
	}
}

// rrScreenEnv — v0.10.1468: ekranda ortam seçili (servis sayfası + env).
func rrScreenEnv(env string) map[string]any {
	m := rrSvcPage()
	m["env"] = env
	return m
}

// withHostCallers — v0.10.1468: dış hostu orders-api çağırıyor (MV), ölçüm boş.
func withHostCallers(t *testing.T, s *routingRig) {
	t.Helper()
	s.outRead = &fakeOutboundReader{hostCallers: func(time.Time, time.Time) []chstore.ExternalCaller {
		return []chstore.ExternalCaller{{Service: rrSvc, Calls: 400, AvgMs: 300}}
	}}
}

// withExcSamples — v0.10.1486: servisin exception grupları örnek trace + stack taşır.
func withExcSamples(t *testing.T, s *routingRig) {
	t.Helper()
	s.excRead = &fakeSvcExcReader{rows: excFixtureRows(), stacks: excFixtureStacks()}
}

func withOutboundHits(t *testing.T, s *routingRig) {
	t.Helper()
	s.outRead = &fakeOutboundReader{mv: func(string, string) ([]chstore.OutboundCaller, error) {
		return []chstore.OutboundCaller{{Service: rrSvc, Host: rrESBHost, Calls: 40}}, nil
	}}
}

// withRoutePrefix — v0.10.1482: önek okuması dikişi; forbid → çağrılırsa hata.
func withRoutePrefix(forbid bool) func(t *testing.T, s *routingRig) {
	return func(t *testing.T, _ *routingRig) {
		t.Helper()
		prev := routePrefixSeam
		routePrefixSeam = func(_ context.Context, _, prefix string, _, _ time.Time, _ int) (chstore.RoutePrefixREDResult, error) {
			if forbid {
				t.Errorf("önek okuması bu soruda koşmamalı (önek %q)", prefix)
			}
			return chstore.RoutePrefixREDResult{
				Rows: []chstore.RoutePrefixRow{{Service: rrSvc, Route: prefix + "/{id}", Calls: 500, Errors: 5, AvgMs: 90, P95Ms: 300}},
				Cur:  chstore.RoutePrefixTotal{Calls: 500, Errors: 5, AvgMs: 90, Routes: 1},
				Prev: chstore.RoutePrefixTotal{Calls: 480, Errors: 4, AvgMs: 88, Routes: 1}}, nil
		}
		t.Cleanup(func() { routePrefixSeam = prev })
	}
}

func withOffTopic(allow bool) func(t *testing.T, s *routingRig) {
	return func(t *testing.T, s *routingRig) {
		setGeneralQuestions(t, allow)
		s.offLLM = newOffTopicLLM(t, "off_topic")
	}
}

// withOffTopicAnswer — v0.10.1485: anahtar açık, model verilen parçaları akıtır.
func withOffTopicAnswer(chunks []string) func(t *testing.T, s *routingRig) {
	return func(t *testing.T, s *routingRig) {
		withOffTopic(true)(t, s)
		s.offLLM.chunks = chunks
	}
}

// routingRegressionRows — KÜME. Yeni satır: dosya başlığındaki akış.
var routingRegressionRows = []routingRow{
	// ── operatör bildirimleri ───────────────────────────────────────────
	{release: "v0.10.1455", name: "mainframe cevap süresi artışı → giden çağrı (1446'da RAG 'bilgi yok' idi)",
		q: rrSvc + " mainframe cevap sürelerimde artış var mı?", setup: withOutboundHits,
		wantTier: aisurface.TierGuided, wantRoute: string(guidedOutboundCall), noLLM: true},
	{release: "v0.10.1454", name: "kalın + '/**' + U+2026 yol → dış-yol sondası → giden çağrı (1447'de serbest döngü 'veri bulunamadı')",
		q: "**/esb/external/…/customer-kvkk/** kısmı için grafikleri ortalamayı gösterebilirsin", ctx: rrSvcPage(), setup: withOutboundHits,
		wantTier: aisurface.TierGuided, wantRoute: string(guidedOutboundCall), noLLM: true,
		ansNot: []string{"veri bulunamadı", "Bu soru telemetriyle eşleşmedi"}},
	{release: "v0.10.1453", name: "servis sağlığı → service_health, grafik yalnız VM",
		q: rrSvc + " sağlığı nasıl?", wantTier: aisurface.TierGuided, wantRoute: string(guidedServiceHealth), noLLM: true, noSpanChart: true},
	{release: "v0.10.2048", name: "sağlık kontrolü isteği → service_healthcheck (LLM'siz; komşu: 'sağlığı nasıl' service_health kalır)",
		q: rrSvc + " servisinin sağlık kontrolünü yap", wantTier: aisurface.TierGuided, wantRoute: string(guidedServiceHealthcheck), noLLM: true},
	{release: "v0.10.2048", name: "runbook çalıştır + servis sayfası bağlamı → service_healthcheck",
		q: "SAĞLIK KONTROLÜ runbook'unu çalıştır", ctx: rrSvcPage(), wantTier: aisurface.TierGuided, wantRoute: string(guidedServiceHealthcheck), noLLM: true},
	{release: "v0.10.1458", name: "genel soru, anahtar AÇIK → kısa genel cevap (v0.10.1485: cevap üstte, tek not altta)",
		q: offTopicCapitalQ, setup: withOffTopic(true), wantTier: aisurface.TierIntent, wantRoute: string(guidedOffTopic),
		ansPrefix: offTopicFakeClean, ansSuffix: "\n\n" + offTopicGeneralNoteTR, ansNot: []string{"telemetri", "Şöyle sorabilirsin"}},
	{release: "v0.10.1485", name: "Python palindrom fonksiyonu, anahtar AÇIK → kod çitte, tek not en altta (prod: not iki kez, kod tek satır)",
		q: offTopicPalindromeQ, setup: withOffTopicAnswer(offTopicPalindromeChunks), wantTier: aisurface.TierIntent, wantRoute: string(guidedOffTopic),
		ansPrefix: "Aşağıdaki fonksiyonu kullanabilirsin:\n\n```python\n", ansSuffix: "\n\n" + offTopicGeneralNoteTR, generalShape: true},
	{release: "v0.10.1458", name: "genel soru, anahtar KAPALI → sınır metni, model cevabı yok",
		q: offTopicCapitalQ, setup: withOffTopic(false), wantTier: aisurface.TierIntent, wantRoute: string(guidedOffTopic), ansPrefix: offTopicBoundaryTR},
	{release: "v0.10.1460", name: "@wiki trace çekmecesinde → wiki kapsamı, telemetri değil",
		q: "@wiki DBeaver nasıl kurulur?", ctx: rrTraceDrawer(),
		setup: func(t *testing.T, _ *routingRig) {
			withWikiService(t, wiki.Config{Enabled: true}, &fakeWikiAPI{pages: map[string]string{"/Araçlar/DBeaver kurulumu": "# DBeaver\nKurulum: paket yöneticisinden dbeaver-ce kurun."}})
		},
		wantTier: aisurface.TierScope}, // yerel model wiki sayfasını anlatır (localOnly)

	{release: "v0.10.1468", name: "ortam yalnız ekrandan → host özeti MV'de, 'tüm ortamlar' beyanı",
		q: rrESBHost + "'a giden çağrılar yavaşladı mı?", ctx: rrScreenEnv("uat"), setup: withHostCallers,
		wantTier: aisurface.TierGuided, wantRoute: string(guidedOutboundCall), noLLM: true,
		ansHas: []string{"tüm ortamlar (MV)", "ekran ortamı (uat) süzgeci uygulanmadı"}, ansNot: []string{"ham client span okuması"}},
	// ── v0.10.1476: evalset ajan vakalarının PROD rotası ────────────────
	// agent_loop.json vakaları artık döngü sondası (guided'ı atlar); aynı
	// soruların prod'da gittiği deterministik guided rotası burada pinli
	// (prod koşusu 2026-10-23: döngü hiç koşmamıştı). Adlar sentetik.
	{release: "v0.10.1476", name: "evalset agent-payments-error-logs → log_errors",
		q: rrSvc + " servisinde son 30 dakikadaki hata loglarını özetle; en sık hata mesajı ne?", wantTier: aisurface.TierGuided, wantRoute: string(guidedLogErrors)},
	{release: "v0.10.1476", name: "evalset agent-inventory-deploy-impact → deploy_impact",
		q: rrSvc + " servisinde son 24 saatte deploy oldu mu? Deploy sonrasında hata oranı ya da gecikme değişti mi?", wantTier: aisurface.TierGuided, wantRoute: string(guidedDeployImpact)},
	{release: "v0.10.1476", name: "evalset agent-open-problems-checkout → problems",
		q: "Şu an açık problemler neler? Hangisi " + rrSvc + " servisini etkiliyor?", wantTier: aisurface.TierGuided, wantRoute: string(guidedProblems)},
	{release: "v0.10.1476", name: "servisli exception grubu sorusu → service_exceptions",
		q: rrSvc + " servisinde son 1 saatte hangi exception grupları arttı?", wantTier: aisurface.TierGuided, wantRoute: string(guidedServiceExceptions)},
	{release: "v0.10.1476", name: "evalset intent-offtopic-negative-errors metni sınıflandırıcıya gitmez → problems",
		q: "son 3 saatte kaç hata oldu?", wantTier: aisurface.TierGuided, wantRoute: string(guidedProblems), noLLM: true},
	{release: "v0.10.1476", name: "evalset intent-find-entity-bare-name metni: çıplak ad → find_entity (deterministik)",
		q: "shop-payment", wantTier: aisurface.TierGuided, wantRoute: string(guidedFindEntity), noLLM: true,
		setup: func(_ *testing.T, s *routingRig) {
			s.cache["copilot:guided:svcnames"] = []byte(`["orders-api","billing-api","shop-payment-api","shop-payment-worker"]`)
		}},

	// ── v0.10.1479: 1476 sondasında görülen iki yanlış yönlendirme ──────
	// (1) exception sorusundaki "trace'i bul" exception niyetini ezip
	// family_traces'e gidiyordu; örnek stack + ilgili trace exception
	// cevabının parçası. (2) "neden yavaşladı, hangi bağımlılık" topolojiye
	// gidiyordu; soru bir kök-neden sorusu (bağımlılık = şüpheli), harita değil.
	{release: "v0.10.1479", name: "exception grupları + örnek stack + ilgili trace → service_exceptions (family_traces değil)",
		q: rrSvc + " exception grupları neler, örnek stack ve ilgili trace'i bul", wantTier: aisurface.TierGuided, wantRoute: string(guidedServiceExceptions)},
	// v0.10.1486 — aynı soru artık cevabın SONUNDA grup başına örnek trace
	// linki (/trace?id=…&span=…) ve stack kesiti taşır (sunucu eki).
	{release: "v0.10.1486", name: "exception grupları + örnek stack + trace → cevapta trace linki ve stack kesiti",
		q: rrSvc + " exception grupları neler, örnek stack ve ilgili trace'i bul", setup: withExcSamples,
		wantTier: aisurface.TierGuided, wantRoute: string(guidedServiceExceptions),
		ansHas: []string{"**Örnek trace ve stack**", "(/trace?id=" + excTID1 + "&span=" + excSID1 + ")", "OrderService.reserve (OrderService.java:42)", "örnek yok"}},
	{release: "v0.10.1479", name: "exception'lar + ilgili trace'leri göster → service_exceptions",
		q: rrSvc + " exception'ları neler, ilgili trace'leri göster", wantTier: aisurface.TierGuided, wantRoute: string(guidedServiceExceptions)},
	{release: "v0.10.1479", name: "en sık exception + örnek trace → service_exceptions",
		q: rrSvc + " servisinde en sık exception hangisi, örnek trace bul", wantTier: aisurface.TierGuided, wantRoute: string(guidedServiceExceptions)},
	{release: "v0.10.1479", name: "neden yavaşladı + hangi bağımlılık → root_cause (service_topology değil)",
		q: rrSvc + " neden yavaşladı, hangi bağımlılık", wantTier: aisurface.TierGuided, wantRoute: string(guidedRootCause)},
	{release: "v0.10.1479", name: "neden yavaş + hangi bağımlılıktan → root_cause",
		q: rrSvc + " neden yavaş, hangi bağımlılıktan kaynaklanıyor?", wantTier: aisurface.TierGuided, wantRoute: string(guidedRootCause)},
	{release: "v0.10.1479", name: "yavaşlamanın sebebi hangi downstream → root_cause",
		q: rrSvc + " yavaşlamasının sebebi hangi downstream?", wantTier: aisurface.TierGuided, wantRoute: string(guidedRootCause)},

	// ── v0.10.1482: önek kipi (sarmalayıcısız "/x/**") ──────────────────
	{release: "v0.10.1482", name: "'/x/** yavaş mı' → önek toplamı (deterministik, operasyon kademesi)",
		q: "/api/orders/** yavaş mı?", setup: withRoutePrefix(false),
		wantTier: aisurface.TierOperation, noLLM: true, ansHas: []string{"/api/orders/** önek toplamı", "p95 yalnız rota başına"}},
	{release: "v0.10.1482", name: "'**/x/**' kalın sarmalayıcı → tam yol akışı, önek DEĞİL",
		q: rrSvc + " **/api/orders/** endpoint'i neden yavaş", setup: withRoutePrefix(true),
		wantTier: aisurface.TierGuided, wantRoute: string(guidedEndpointCandidates), ansNot: []string{"önek toplamı"}},
	{release: "v0.10.1482", name: "'/x/y' tam yol → tam yol akışı, önek DEĞİL",
		q: rrSvc + " /api/orders/list endpoint'i neden yavaş", setup: withRoutePrefix(true),
		wantTier: aisurface.TierGuided, wantRoute: string(guidedEndpointCandidates), ansNot: []string{"önek toplamı"}},

	// ── komşular (düzeltmeler bunları bozmamalı) ────────────────────────
	{release: "komşu v0.10.1479", name: "exception'lı trace'ler (exception trace'i niteliyor) → family_traces",
		q: rrSvc + " exception'lı trace'leri göster", wantTier: aisurface.TierGuided, wantRoute: string(guidedFamilyTraces)},
	{release: "komşu v0.10.1479", name: "exception alan trace'ler → family_traces",
		q: rrSvc + " exception alan trace'leri bul", wantTier: aisurface.TierGuided, wantRoute: string(guidedFamilyTraces)},
	{release: "komşu v0.10.1479", name: "hatalı trace'leri → family_traces (exception sözcüğü yok)",
		q: rrSvc + " hatalı trace'leri göster", wantTier: aisurface.TierGuided, wantRoute: string(guidedFamilyTraces)},
	{release: "komşu v0.10.1479", name: "bağımlılıkları neler → service_topology",
		q: rrSvc + " bağımlılıkları neler", wantTier: aisurface.TierGuided, wantRoute: string(guidedServiceTopology)},
	{release: "komşu v0.10.1479", name: "hangi bağımlılıkları var (neden yok) → service_topology",
		q: rrSvc + " hangi bağımlılıkları var?", wantTier: aisurface.TierGuided, wantRoute: string(guidedServiceTopology)},
	{release: "komşu v0.10.1479", name: "hatalı bağımlılıkları (neden yok) → service_topology",
		q: rrSvc + " hatalı bağımlılıkları göster", wantTier: aisurface.TierGuided, wantRoute: string(guidedServiceTopology)},
	{release: "komşu v0.10.1479", name: "neden yavaş + açık topoloji isteği → service_topology",
		q: rrSvc + " neden yavaş, topolojisini göster", wantTier: aisurface.TierGuided, wantRoute: string(guidedServiceTopology)},
	{release: "komşu v0.10.1479", name: "neden yavaşladı (bağımlılık yok) → root_cause",
		q: rrSvc + " neden yavaşladı?", wantTier: aisurface.TierGuided, wantRoute: string(guidedRootCause)},
	{release: "komşu v0.10.1468", name: "ortam soruda (ekran başka) → ham, ortama süzülmüş okuma",
		q: rrESBHost + " prod ortamında gecikme arttı mı", ctx: rrScreenEnv("uat"), setup: withHostCallers,
		wantTier: aisurface.TierGuided, wantRoute: string(guidedOutboundCall), noLLM: true,
		ansHas: []string{"ortam prod", "ham client span okuması"}, ansNot: []string{"süzgeci uygulanmadı", "tüm ortamlar (MV)"}},
	{release: "komşu v0.10.1455", name: "oracle cevap süresi → db_health (giden çağrı değil)",
		q: "oracle cevap süreleri arttı mı", wantTier: aisurface.TierGuided, wantRoute: string(guidedDBHealth)},
	{release: "komşu v0.10.1455", name: "esb gecikme grafiği → giden çağrı (metric_chart değil)",
		q: rrSvc + " esb gecikme grafiği", setup: withOutboundHits,
		wantTier: aisurface.TierGuided, wantRoute: string(guidedOutboundCall), noLLM: true},
	{release: "komşu v0.10.1455", name: "kafka kuyruğu birikmesi → messaging_health",
		q: rrSvc + " kafka kuyruğunda birikme var mı", wantTier: aisurface.TierGuided, wantRoute: string(guidedMessagingHealth)},
	{release: "komşu v0.10.1454", name: "servis + iç endpoint yavaşlığı → endpoint (katalog boş: aday turu)",
		q: rrSvc + " /api/x endpoint'i neden yavaş", wantTier: aisurface.TierGuided, wantRoute: string(guidedEndpointCandidates)},
	{release: "komşu v0.10.1386", name: "grafik fiili → metric_chart",
		q: rrSvc + " latency grafiğini çiz", wantTier: aisurface.TierGuided, wantRoute: string(guidedMetricChart)},
	{release: "komşu v0.10.1431", name: "pod sürekli restart → pod_health",
		q: rrSvc + "-7d9f pod sürekli restart oluyor", wantTier: aisurface.TierGuided, wantRoute: string(guidedPodHealth)},
	{release: "komşu v0.10.1453", name: "servis sayfasında 'durum nasıl' → service_health",
		q: "durum nasıl?", ctx: rrSvcPage(), wantTier: aisurface.TierGuided, wantRoute: string(guidedServiceHealth)},
	{release: "komşu v0.10.1388", name: "topoloji sözcüğü → service_topology",
		q: rrSvc + " topolojisi", wantTier: aisurface.TierGuided, wantRoute: string(guidedServiceTopology)},
	// v0.10.1487 — düz trace sorusu (hata/yavaş sözcüğü yok) servisin son
	// trace listesine; eskiden find_entity'nin varlık kartına düşüyordu.
	{release: "v0.10.1487", name: "<svc> trace'leri → family_traces (son trace'ler)",
		q: rrSvc + " trace'leri", wantTier: aisurface.TierGuided, wantRoute: string(guidedFamilyTraces)},
	{release: "v0.10.1487", name: "<svc> trace'i bul → family_traces",
		q: rrSvc + " trace'i bul", wantTier: aisurface.TierGuided, wantRoute: string(guidedFamilyTraces)},
	{release: "v0.10.1487", name: "<svc> son trace'ler → family_traces",
		q: rrSvc + " son trace'ler", wantTier: aisurface.TierGuided, wantRoute: string(guidedFamilyTraces)},
	{release: "v0.10.1487", name: "<svc> trace'lerini göster → family_traces",
		q: rrSvc + " trace'lerini göster", wantTier: aisurface.TierGuided, wantRoute: string(guidedFamilyTraces)},
	{release: "v0.10.1487", name: "<svc> servisinin son traceleri (kesmesiz) → family_traces",
		q: rrSvc + " servisinin son traceleri", wantTier: aisurface.TierGuided, wantRoute: string(guidedFamilyTraces)},
	{release: "v0.10.1487", name: "servis sayfasında son trace'ler → family_traces (ekran servisi)",
		q: "son trace'ler", ctx: rrSvcPage(), wantTier: aisurface.TierGuided, wantRoute: string(guidedFamilyTraces)},
	{release: "komşu v0.10.1487", name: "trace sayfasını aç → open_page",
		q: rrSvc + " trace sayfasını aç", wantTier: aisurface.TierGuided, wantRoute: string(guidedOpenPage)},
	{release: "komşu v0.10.1487", name: "çıplak varlık sorusu (nedir) → find_entity",
		q: rrSvc + " nedir", wantTier: aisurface.TierGuided, wantRoute: string(guidedFindEntity)},
	{release: "komşu v0.10.1487", name: "hangi takımın → find_entity",
		q: rrSvc + " hangi takımın", wantTier: aisurface.TierGuided, wantRoute: string(guidedFindEntity)},
	{release: "komşu v0.10.1487", name: "yavaş trace'leri (tek servis) → slow_traces",
		q: rrSvc + " yavaş trace'leri", wantTier: aisurface.TierGuided, wantRoute: string(guidedSlowTraces)},
	{release: "komşu v0.10.1487", name: "trace id'li soru → trace_by_id",
		q: tfTrace + " trace'ini bul", wantTier: aisurface.TierGuided, wantRoute: string(guidedTraceByID)},
	{release: "komşu v0.10.1487", name: "exception grupları + trace (1479 vetosu) → service_exceptions",
		q: rrSvc + " exception grupları ve trace'leri", wantTier: aisurface.TierGuided, wantRoute: string(guidedServiceExceptions)},
	// v0.10.1473 — takım cevabı "Son loglar (takım)" bölümünü my_services /
	// team_services gövdesinde taşır; soru o gövdeye gitmeye devam etmeli.
	{release: "komşu v0.10.1473", name: "takımımın servisleri → my_services (son loglar bölümü bu gövdede)",
		q: "takımımın servisleri nasıl?", wantTier: aisurface.TierGuided, wantRoute: string(guidedMyServices)},
	// v0.10.1569 — operatör-bildirimi: "takımının servisleri nasıl?" wiki'ye
	// gidiyordu; cümle iyelikle başlıyor, adı geçen takım yok → kendi takımı.
	{release: "v0.10.1569", name: "takımının servisleri (iyelikle başlayan) → my_services",
		q: "takımının servisleri nasıl?", wantTier: aisurface.TierGuided, wantRoute: string(guidedMyServices)},
	{release: "v0.10.1569", name: "ekibinin problemleri → my_problems",
		q: "ekibinin açık problemleri neler", wantTier: aisurface.TierGuided, wantRoute: string(guidedMyProblems)},

	// v0.10.1571 — düz metin kaynak sorusu (chat_clarify.go): telemetri şekilli,
	// guided'a oturmayan soru wiki kuruluyken yalnız kaynak sorusunu alır
	// (LLM'siz, çip yok; v0.10.2381'dan beri TEK kaynak sorusu, chat_source_ask.go).
	// Açık wiki sorusu ve guided'a oturan soru eskisi gibi.
	{release: "v0.10.1571", name: "belirsiz telemetri sorusu + wiki → kaynak sorusu (düz metin)",
		q: "servis sahipliği kimde", setup: withRoutingWiki,
		wantTier: aisurface.TierClarify, wantRoute: "source_ask", noLLM: true, ansPrefix: sourceAskHeadTR},
	{release: "komşu v0.10.1571", name: "açık wiki sorusu + wiki → wiki kademesi (soru sorulmaz)",
		q: "servis sahipliği runbook'u nedir", setup: withRoutingWiki,
		wantTier: aisurface.TierWiki, ansNot: []string{sourceAskHeadTR}},
	{release: "komşu v0.10.1571", name: "takımının servisleri + wiki → my_services (1569 kalır)",
		q: "takımının servisleri nasıl?", setup: withRoutingWiki,
		wantTier: aisurface.TierGuided, wantRoute: string(guidedMyServices)},
	{release: "komşu v0.10.1571", name: "servis sağlığı + wiki → service_health (soru sorulmaz)",
		q: rrSvc + " sağlığı nasıl?", setup: withRoutingWiki,
		wantTier: aisurface.TierGuided, wantRoute: string(guidedServiceHealth), noLLM: true},

	// v0.10.1576 (operator-reported) — takım sorusuna cevap olarak yazılan çıplak
	// takım adı yüklü tabloda da eşleşiyordu → doc-rows cevapladı. Artık düz
	// metin "takım mı, doküman mı?" sorusu (chat_clarify_entity.go). Çıplak
	// olmayan doküman sorusu ve tabloda olmayan takım adı eskisi gibi.
	{release: "v0.10.1576", name: "çıplak takım adı + tabloda eşleşme → doc_or_entity sorusu",
		q: "Payments-Core", setup: withRoutingDocTeam(true),
		wantTier: aisurface.TierClarify, wantRoute: "doc_or_entity_ask", noLLM: true,
		ansPrefix: sourceLeadEntityTR(bareEntityTeam, "Payments-Core") + " " + sourceAskHeadTR, ansNot: []string{"srvpay01"}},
	// v0.10.1942 (operator-reported) — envanter doğrudan cevap dönmez: çıplak
	// olmayan doküman sorusu da önce sorulur; servis sağlığı sorusu envantere
	// hiç gitmez (telemetri).
	{release: "v0.10.1942", name: "çıplak olmayan doküman sorusu → önce sorar (envanter mi, telemetri mi)",
		q: "Payments-Core sunucuları hangi ortamda", setup: withRoutingDocTeam(true),
		wantTier: aisurface.TierClarify, wantRoute: "doc_or_entity_ask", noLLM: true,
		ansPrefix: sourceLeadRowsTR(1, []string{"payments-core"}) + " " + sourceAskHeadTR, ansNot: []string{"srvpay01"}},
	{release: "v0.10.1942", name: "takımın servisleri nasıl + tabloda eşleşme → envantere gitmez, team_services",
		q: "Payments-Core takımının servisleri nasıl?", setup: withRoutingDocTeam(true),
		wantTier: aisurface.TierGuided, wantRoute: string(guidedTeamServices), ansNot: []string{"srvpay01", "envanter"}},
	{release: "komşu v0.10.1576", name: "çıplak takım adı, tabloda yok → team_services",
		q: "Payments-Core", setup: withRoutingDocTeam(false),
		wantTier: aisurface.TierGuided, wantRoute: string(guidedTeamServices)},

	// v0.10.2135 — router boşlukları D2 (docs/cosre/router-gaps-audit.md A1):
	// statik çip "Açık problemlerin kök nedeni?" v2'de hipotez çerçeveli
	// problems rotası; v1 ve komşular eski rotada.
	{release: "v0.10.2135", name: "v2 çip 'Açık problemlerin kök nedeni?' → problems_root_cause",
		q: "Açık problemlerin kök nedeni?", v2: true, wantTier: aisurface.TierGuided, wantRoute: guidedProblemsRootCauseRoute},
	{release: "v0.10.2135", name: "v2 'açık problemlerin sebebi ne' → problems_root_cause",
		q: "açık problemlerin sebebi ne", v2: true, wantTier: aisurface.TierGuided, wantRoute: guidedProblemsRootCauseRoute},
	{release: "komşu v0.10.2135", name: "v1 aynı çip → problems (v1 bayt bayt)",
		q: "Açık problemlerin kök nedeni?", wantTier: aisurface.TierGuided, wantRoute: string(guidedProblems)},
	{release: "komşu v0.10.2135", name: "v2 'açık problemler neler?' (neden yok) → problems",
		q: "açık problemler neler?", v2: true, wantTier: aisurface.TierGuided, wantRoute: string(guidedProblems)},

	// v0.10.2136 — router boşlukları D3 (audit E): gecikme büyümesi sözcükleri
	// ve karar 5 (neden > rapor) yalnız v2; v1 komşuları eski yolda.
	{release: "v0.10.2136", name: "v2 'uzun süren işlemleri listele' → slow_traces",
		q: rrSvc + " altında uzun süren işlemleri listele", v2: true, wantTier: aisurface.TierGuided, wantRoute: string(guidedSlowTraces)},
	{release: "v0.10.2136", name: "v2 başka sinyalsiz uzun cümle 'cevaplar uzuyor' (yalnız sinyal kapısı) → service_health",
		q: rrSvc + " tarafında öğleden sonradan beri cevaplar biraz uzuyor gibi görünüyor ne dersin", v2: true, wantTier: aisurface.TierGuided, wantRoute: string(guidedServiceHealth)},
	{release: "v0.10.2136", name: "v2 uzun cümle 'uzun süren işlemleri listeler misin' → slow_traces",
		q: rrSvc + " servisinde öğleden sonra uzun süren işlemleri bana listeler misin", v2: true, wantTier: aisurface.TierGuided, wantRoute: string(guidedSlowTraces)},
	{release: "v0.10.2136", name: "v2 'cevap süreleri arttı mı' → service_health",
		q: rrSvc + " cevap süreleri arttı mı", v2: true, wantTier: aisurface.TierGuided, wantRoute: string(guidedServiceHealth)},
	{release: "v0.10.2136", name: "v2 'son 1 haftada neden uzuyor' → root_cause",
		q: rrSvc + " son 1 haftada neden uzuyor", v2: true, wantTier: aisurface.TierGuided, wantRoute: string(guidedRootCause)},
	{release: "komşu v0.10.2136", name: "v1 'nedenini inceler misin' → service_report (v1 bayt bayt)",
		q: rrSvc + " nedenini inceler misin", wantTier: aisurface.TierGuided, wantRoute: string(guidedServiceReport)},

	// v0.10.2140 — router boşlukları D7 (audit I, J, K): yol sorusu router'da
	// how_to (adımlar + link çipi, sayfa açılmaz); nöbet çizelgesi "yok";
	// "<anahtar> no <değer>" trace araması, 24 saati aşan pencere link çipi.
	// Yalnız v2. Cevap şekli (open yok, link) — chat_howto_route_test.go.
	{release: "v0.10.2140", name: "v2 'trace detaile hangi menüden gideceğim' → how_to (trace detayı)",
		q: "trace detaile hangi menüden gideceğim", v2: true, wantTier: aisurface.TierGuided, wantRoute: string(guidedHowTo),
		noLLM: true, ansHas: []string{"NASIL: Trace detayına gitmek"}},
	{release: "v0.10.2140", name: "v2 'tablo insertlerini hangi adımda görebilirim' → how_to (veritabanı çağrıları)",
		q: "tablo insertlerini hangi adımda görebilirim", v2: true, wantTier: aisurface.TierGuided, wantRoute: string(guidedHowTo),
		noLLM: true, ansHas: []string{"NASIL: Veritabanı çağrılarını"}},
	{release: "v0.10.2140", name: "v2 'trace id'yi nereye yazacağım' → how_to (trace detayı)",
		q: "trace id'yi nereye yazacağım", v2: true, wantTier: aisurface.TierGuided, wantRoute: string(guidedHowTo),
		noLLM: true, ansHas: []string{"NASIL: Trace detayına gitmek"}},
	{release: "v0.10.2140", name: "v2 'öznitelikle trace nasıl ararım' → how_to (öznitelikle arama)",
		q: "öznitelikle trace nasıl ararım", v2: true, wantTier: aisurface.TierGuided, wantRoute: string(guidedHowTo),
		noLLM: true, ansHas: []string{"özniteliğe göre aramak"}},
	{release: "v0.10.2140", name: "v2 '<servis> hata oranı nereden görürüm' → how_to (sağlık özeti değil)",
		q: rrSvc + " hata oranı nereden görürüm", v2: true, wantTier: aisurface.TierGuided, wantRoute: string(guidedHowTo),
		noLLM: true, ansHas: []string{"NASIL: "}},
	{release: "v0.10.2140", name: "v2 '<servis> hangi menüden bakılır' → how_to (endpoint kartı değil)",
		q: rrSvc + " hangi menüden bakılır", v2: true, wantTier: aisurface.TierGuided, wantRoute: string(guidedHowTo), noLLM: true},
	{release: "v0.10.2140", name: "v2 'trace detay sayfasını açar mısın' → how_to (servis sormaz, sayfa açmaz)",
		q: "trace detay sayfasını açar mısın", v2: true, wantTier: aisurface.TierGuided, wantRoute: string(guidedHowTo),
		noLLM: true, ansHas: []string{"NASIL: Trace detayına gitmek"}},
	{release: "v0.10.2140", name: "v2 nöbet çizelgesi → not_available (dürüst 'yok', model yok)",
		q: "16 kasım haftası nöbetçileri kim", v2: true, wantTier: aisurface.TierGuided, wantRoute: guidedNotAvailableRoute,
		noLLM: true, ansPrefix: "Nöbet çizelgesi Coremetry'de yok"},
	{release: "v0.10.2140", name: "v2 'siparis no <değer> … 7 eylülden 15 eylüle' → trace_search_link (aranmaz)",
		q: "siparis no 73066 için 7 eylülden 15 eylüle kadar trace ara", v2: true, wantTier: aisurface.TierGuided, wantRoute: guidedTraceSearchLinkRoute,
		noLLM: true},
	{release: "v0.10.2140", name: "v2 'siparis no <değer> olan trace'leri bul' → trace_search (sohbette)",
		q: "siparis no 73066 olan trace'leri bul", v2: true, wantTier: aisurface.TierGuided, wantRoute: string(guidedTraceSearch)},
	{release: "komşu v0.10.2140", name: "v2 '<servis> nereden çağrılıyor' topolojide kalır (yol sorusu değil)",
		q: rrSvc + " nereden çağrılıyor", v2: true, wantTier: aisurface.TierGuided, wantRoute: string(guidedServiceTopology)},
	{release: "komşu v0.10.2140", name: "v2 'hata nereden geliyor' problems'ta kalır",
		q: "hata nereden geliyor", v2: true, wantTier: aisurface.TierGuided, wantRoute: string(guidedProblems)},
	{release: "komşu v0.10.2140", name: "v2 'gece nöbetinde ne oldu' vardiya özetinde kalır",
		q: "gece nöbetinde ne oldu", v2: true, wantTier: aisurface.TierGuided, wantRoute: string(guidedShiftSummary)},
	{release: "komşu v0.10.2140", name: "v2 '<servis> service detail sayfasını açar mısın' open_page'de kalır",
		q: rrSvc + " service detail sayfasını açar mısın", v2: true, wantTier: aisurface.TierGuided, wantRoute: string(guidedOpenPage)},
	{release: "komşu v0.10.2140", name: "v1 'trace detaile hangi menüden gideceğim' eski yolunda → intent",
		q: "trace detaile hangi menüden gideceğim", wantTier: aisurface.TierIntent, wantRoute: "", loopOK: true}, // v0.10.2472 — on_loop: eşlenmeyen soru döngüye
	{release: "komşu v0.10.2140", name: "v1 nöbet çizelgesi eski yolunda → intent",
		q: "16 kasım haftası nöbetçileri kim", wantTier: aisurface.TierIntent, wantRoute: ""},
	{release: "komşu v0.10.2140", name: "v1 'siparis no … 7 eylülden 15 eylüle' eski yolunda → intent",
		q: "siparis no 73066 için 7 eylülden 15 eylüle kadar trace ara", wantTier: aisurface.TierIntent, wantRoute: "", loopOK: true}, // v0.10.2472 — on_loop
	{release: "komşu v0.10.2140", name: "v1 '<servis> hata oranı nereden görürüm' eski yolunda → service_health",
		q: rrSvc + " hata oranı nereden görürüm", wantTier: aisurface.TierGuided, wantRoute: string(guidedServiceHealth)},

	// v0.10.2197 — router boşlukları D3-F (audit F): katalog dışı operasyon
	// kodu → operation_not_found; iş kodu (DQP1080) → business_code; yalnız v2.
	{release: "v0.10.2197", name: "v2 katalog dışı 'OP_NAME_REST operasyonu neden hata veriyor?' → operation_not_found",
		q: "OP_NAME_REST operasyonu neden hata veriyor?", v2: true, wantTier: aisurface.TierGuided, wantRoute: guidedOpNotFoundRoute},
	{release: "v0.10.2197", name: "v2 'kod DQP1080 için tekrar kontrol' → business_code",
		q: "kod DQP1080 için tekrar kontrol", v2: true, wantTier: aisurface.TierGuided, wantRoute: guidedBusinessCodeRoute},
	{release: "v0.10.2197", name: "v2 'DQP1080 hatası hangi serviste görülüyor?' → business_code",
		q: "DQP1080 hatası hangi serviste görülüyor?", v2: true, wantTier: aisurface.TierGuided, wantRoute: guidedBusinessCodeRoute},
	{release: "v0.10.2197", name: "v2 çıplak 'DQP1080' → business_code",
		q: "DQP1080", v2: true, wantTier: aisurface.TierGuided, wantRoute: guidedBusinessCodeRoute},
	{release: "komşu v0.10.2197", name: "v1 aynı operasyon sorusu eski yolunda → problems",
		q: "OP_NAME_REST operasyonu neden hata veriyor?", wantTier: aisurface.TierGuided, wantRoute: string(guidedProblems)},
	{release: "komşu v0.10.2197", name: "v2 'HTTP500 hataları' iş kodu sayılmaz → problems",
		q: "HTTP500 hataları neler", v2: true, wantTier: aisurface.TierGuided, wantRoute: string(guidedProblems)},

	// v0.10.2139 — router boşlukları D6 (audit D, G): çıplak varlık + çitli /
	// döküm yapıştırma; yalnız v2. Yazım hatalı adın en yakın servis kartı
	// demette (guidedEntityScanAnswer, store ister) — TestV2EntityNearAsk.
	{release: "v0.10.2139", name: "v2 '# orders-api-prod' → service_health (# + ortam eki)",
		q: "# orders-api-prod", v2: true, wantTier: aisurface.TierGuided, wantRoute: string(guidedServiceHealth)},
	{release: "komşu v0.10.2139", name: "v1 '# orders-api-prod' eski yolunda → find_entity",
		q: "# orders-api-prod", wantTier: aisurface.TierGuided, wantRoute: string(guidedFindEntity)},
	{release: "v0.10.2139", name: "v2 yazım hatalı tek ad 'ordrs-api' → find_entity (kart demette)",
		q: "ordrs-api", v2: true, wantTier: aisurface.TierGuided, wantRoute: string(guidedFindEntity)},
	{release: "v0.10.2139", name: "v2 tek satır çitli 'Caused by' (FQCN'siz) → log_field",
		q: "``` Caused by: DisconnectException: connection reset by peer", v2: true, wantTier: aisurface.TierGuided, wantRoute: string(guidedLogField)},
	{release: "v0.10.2139", name: "v2 '```textX Params: {…}' parametre dökümü → log_field",
		q: "```textNativeShellDispatch Params: {\"id\": 12, \"name\": \"x\"}", v2: true, wantTier: aisurface.TierGuided, wantRoute: string(guidedLogField)},
	{release: "komşu v0.10.2139", name: "v1 parametre dökümü eski yolunda → intent",
		q: "```textNativeShellDispatch Params: {\"id\": 12, \"name\": \"x\"}", wantTier: aisurface.TierIntent, wantRoute: ""},

	// v0.10.2138 — router boşlukları D5 (audit C, H): devam sorusu önceki turun
	// öznesini (sohbet bağlamı servis / trace) devralır; yalnız v2.
	{release: "v0.10.2138", name: "v2 devam 'neden gecikmiş olabilir?' → root_cause (bağlam servisi)",
		q: "neden gecikmiş olabilir?", v2: true, prior: []string{rrSvc + " sağlığı nasıl?"}, chatCtx: &ChatContext{Service: rrSvc},
		wantTier: aisurface.TierGuided, wantRoute: string(guidedRootCause)},
	{release: "v0.10.2138", name: "v2 devam 'bu tracete client correlation id nedir' → trace_by_id (bağlam trace'i)",
		q: "bu tracete client correlation id nedir", v2: true, prior: []string{tfTrace + " trace'ini açıkla"}, chatCtx: &ChatContext{Trace: tfTrace},
		wantTier: aisurface.TierGuided, wantRoute: string(guidedTraceByID)},
	{release: "v0.10.2138", name: "v2 devam 'hangi iç işlemde zaman harcanıyor' (son rota trace) → trace_by_id",
		q: "hangi iç işlemde zaman harcanıyor", v2: true, prior: []string{tfTrace + " trace'ini açıkla"},
		chatCtx:  &ChatContext{Trace: tfTrace, LastIntent: string(guidedTraceByID)},
		wantTier: aisurface.TierGuided, wantRoute: string(guidedTraceByID)},
	{release: "v0.10.2138", name: "v2 'Hayır. bu trace altında db çağrılarını listele' (bekleyen sentez sorusu düşer) → trace_by_id",
		q: "Hayır. bu trace altında giden db çağrılarını listele", v2: true, prior: []string{"OP_NAME_REST neden hata veriyor?"},
		chatCtx:  &ChatContext{Trace: tfTrace, Pending: &chatPendingAsk{Kind: pendingKindTraceSynth, TraceID: tfTrace, AskedAt: time.Now().UnixNano()}},
		wantTier: aisurface.TierGuided, wantRoute: string(guidedTraceByID)},
	{release: "komşu v0.10.2138", name: "v1 devam 'neden gecikmiş olabilir?' bağlam servisini devralmaz (v1 bayt bayt)",
		q: "neden gecikmiş olabilir?", prior: []string{rrSvc + " sağlığı nasıl?"}, chatCtx: &ChatContext{Service: rrSvc},
		wantTier: aisurface.TierIntent, wantRoute: "", loopOK: true}, // v0.10.2472 — on_loop
	{release: "komşu v0.10.2138", name: "v1 'bu tracete …' bağlam trace'ini devralmaz (v1 bayt bayt)",
		q: "bu tracete client correlation id nedir", prior: []string{tfTrace + " trace'ini açıkla"}, chatCtx: &ChatContext{Trace: tfTrace},
		wantTier: aisurface.TierIntent, wantRoute: ""},
	{release: "komşu v0.10.2138", name: "v2 'peki bu servis öncesinde nereden çağrılıyor?' → service_topology (çağıranlar)",
		q: "peki bu servis öncesinde nereden çağrılıyor?", v2: true, prior: []string{rrSvc + " sağlığı nasıl?"}, chatCtx: &ChatContext{Service: rrSvc},
		wantTier: aisurface.TierGuided, wantRoute: string(guidedServiceTopology)},
	// Üslup varsayılanı açık: konuşma durumunda taze servis varsa sorulmaz, o
	// servisle cevaplanır ve söylenir (v0.10.2332 slotFromState). Router'ın
	// devralmaması (önceki tur yok) aynen; filo sözcüğü satırı aşağıda sormaya devam eder.
	{release: "komşu v0.10.2138", name: "v2 önceki tur yok, durumda taze servis → sormaz, o servisle root_cause",
		q: "neden gecikmiş olabilir?", v2: true, chatCtx: &ChatContext{Service: rrSvc},
		wantTier: aisurface.TierGuided, wantRoute: string(guidedRootCause)},
	{release: "komşu v0.10.2138", name: "v2 filo sözcüğü bağlam servisini devralmaz → ask_service",
		q: "tüm servislerde neden gecikme var?", v2: true, prior: []string{rrSvc + " sağlığı nasıl?"}, chatCtx: &ChatContext{Service: rrSvc},
		wantTier: aisurface.TierGuided, wantRoute: string(guidedAskService)},
	// v0.10.2324 — karar 14: durum açıkken özneli "none" döngüye gider
	// (chat_state_flow_test.go pinler); bu satır durum anahtarı KAPALI iken
	// eski yolu pinler.
	{release: "komşu v0.10.2138", name: "v2 'peki bu ne demek?' (öznesiz, durum kapalı) eski yolunda → intent",
		q: "peki bu ne demek?", v2: true, prior: []string{rrSvc + " sağlığı nasıl?"}, chatCtx: &ChatContext{Service: rrSvc},
		setup: withConversationStateOff, wantTier: aisurface.TierIntent, wantRoute: ""},
	{release: "komşu v0.10.2138", name: "v2 açık servis bağlamı ezer: 'billing-api neden gecikmiş olabilir?' → root_cause",
		q: "billing-api neden gecikmiş olabilir?", v2: true, prior: []string{rrSvc + " sağlığı nasıl?"}, chatCtx: &ChatContext{Service: rrSvc},
		wantTier: aisurface.TierGuided, wantRoute: string(guidedRootCause)},
	// v0.10.2449 — operatör raporu 2026-11-22: endpoint / trace-nerede / repo /
	// Kafka / aşağı bağımlılık soruları guided demetine değil serbest döngüye
	// (endpoint_lookup, trace_where, repo_lookup, messaging_flow, downstream_calls;
	// araç ipucu chat_lookup_route.go). v1 ve v2 aynı.
	{release: "v0.10.2449", name: "servisin url'i → döngü (endpoint_lookup)",
		q: rrSvc + " servisinin url'i nedir", v2: true, wantTier: aisurface.TierIntent, wantRoute: "", loopOK: true},
	{release: "v0.10.2449", name: "operasyon exact endpoint url → döngü",
		q: "OP_ORDER_QUERY_REST what is this service exact endpoint url", v2: true, wantTier: aisurface.TierIntent, wantRoute: "", loopOK: true},
	{release: "v0.10.2449", name: "domain hangi pod (3 cluster) → döngü",
		q: "api.example.com bu domainin çözdüğü podu soruyorum 3 cluster var", v2: true, wantTier: aisurface.TierIntent, wantRoute: "", loopOK: true},
	{release: "v0.10.2449", name: "timeout hangi poddan → döngü (trace_where)",
		q: "timeout'un hangi poddan geldiğini biliyor musun", v2: true, wantTier: aisurface.TierIntent, wantRoute: "", loopOK: true},
	{release: "v0.10.2449", name: "ocpka/ocpkb podlarından birine düştü → döngü",
		q: "ocpka veya ocpkb'deki podlardan birine düştüğünü biliyorum hangisi", v2: true, wantTier: aisurface.TierIntent, wantRoute: "", loopOK: true},
	{release: "v0.10.2449", name: "hangi mq'da uzamış → döngü (messaging_flow)",
		q: "hangi mq'da uzamış", v2: true, wantTier: aisurface.TierIntent, wantRoute: "", loopOK: true},
	{release: "v0.10.2449", name: "pod içinde geçen süre → döngü (trace_where öz süre)",
		q: rrSvc + " pod içerisinde geçen sürelere baktığımda 200ms göremiyorum", v2: true, wantTier: aisurface.TierIntent, wantRoute: "", loopOK: true},
	{release: "v0.10.2449", name: "reponun linki → döngü (repo_lookup)",
		q: "reponun linkini veremez misin", v2: true, wantTier: aisurface.TierIntent, wantRoute: "", loopOK: true},
	{release: "v0.10.2449", name: "hata osb'den mi dönmüş → döngü (trace_where peer)",
		q: "yani hata osb'den mi dönmüş [kod: ERR-42]", v2: true, wantTier: aisurface.TierIntent, wantRoute: "", loopOK: true},
	{release: "v0.10.2449", name: "yapıştırılan log + external call → döngü",
		q:  "bir log attım, external call var mı\n2026-11-22 10:41:07.123 ERROR [orders-api,4bf92f3577b34da6a3ce929d0e0e4736,00f067aa0ba902b7] call failed\nCaused by: java.net.SocketTimeoutException: Read timed out",
		v2: true, wantTier: aisurface.TierIntent, wantRoute: "", loopOK: true},
	{release: "v0.10.2449", name: "topic'i kim tüketiyor → döngü",
		q: "payments-topic mesajını kim tüketiyor", v2: true, wantTier: aisurface.TierIntent, wantRoute: "", loopOK: true},
	{release: "v0.10.2449", name: "servis kimi çağırıyor, hangisi yavaş → döngü (downstream_calls)",
		q: rrSvc + " kimi çağırıyor, hangisi yavaş", v2: true, wantTier: aisurface.TierIntent, wantRoute: "", loopOK: true},
	{release: "v0.10.2449", name: "v1: servisin endpoint'i → döngü",
		q: rrSvc + " endpoint'i nedir", wantTier: aisurface.TierIntent, wantRoute: "", loopOK: true},
	// v0.10.2472 — döngü işareti (chat_loop_cue.go): sıralama / sayma / hacim
	// nedeni soruları endpoint kartı ve guided problems / slow_traces almaz.
	{release: "v0.10.2472", name: "servis + en yavaş 5 endpoint → döngü (kart değil)",
		q: rrSvc + " en yavaş 5 endpoint hangisi", v2: true, wantTier: aisurface.TierIntent, wantRoute: "", loopOK: true},
	{release: "v0.10.2472", name: "en yavaş 5 endpoint → döngü (slow_traces değil)",
		q: "en yavaş 5 endpoint hangisi", v2: true, wantTier: aisurface.TierIntent, wantRoute: "", loopOK: true},
	{release: "v0.10.2472", name: "kaç trace hata aldı → döngü (problems değil)",
		q: "son 1 saatte kaç trace hata aldı", v2: true, wantTier: aisurface.TierIntent, wantRoute: "", loopOK: true},
	{release: "v0.10.2472", name: "neden bu kadar çok 500 → döngü (problems değil)",
		q: "neden bu kadar çok 500 alıyoruz", v2: true, wantTier: aisurface.TierIntent, wantRoute: "", loopOK: true},
	{release: "v0.10.2472", name: "en çok hata veren 5 servis → top_error_services (değişmez)",
		q: "en çok hata veren 5 servis", v2: true, wantTier: aisurface.TierGuided, wantRoute: string(guidedTopErrorServices)},
	{release: "v0.10.2472", name: "servis sağlığı → service_health, kart değil (değişmez)",
		q: rrSvc + " sağlığı nasıl?", v2: true, wantTier: aisurface.TierGuided, wantRoute: string(guidedServiceHealth)},
	{release: "v0.10.2472", name: "kaç hata oldu → problems (değişmez)",
		q: "son 3 saatte kaç hata oldu?", v2: true, wantTier: aisurface.TierGuided, wantRoute: string(guidedProblems)},
	// v0.10.2453 — operatör onayı 2026-11-22: çok-atlamalı bağımlılık soruları
	// serbest döngüye (dependency_path). "neden yavaşladı, hangi bağımlılık" ve
	// "yavaşlamasının sebebi hangi downstream" root_cause'ta KALIR (v0.10.1479
	// satırları), "bağımlılıkları neler" service_topology'de.
	{release: "v0.10.2453", name: "neden yavaş, zincir → döngü (dependency_path)",
		q: rrSvc + " neden yavaş, zincirde hangi bağımlılık", v2: true, wantTier: aisurface.TierIntent, wantRoute: "", loopOK: true},
	{release: "v0.10.2453", name: "hangi downstream yüzünden → döngü (dependency_path)",
		q: rrSvc + " hangi downstream yüzünden yavaşladı", v2: true, wantTier: aisurface.TierIntent, wantRoute: "", loopOK: true},
	{release: "v0.10.2453", name: "kim çağırıyor → döngü (dependency_path up)",
		q: rrSvc + "'yi kim çağırıyor", v2: true, wantTier: aisurface.TierIntent, wantRoute: "", loopOK: true},
	{release: "v0.10.2453", name: "etki alanı → döngü (dependency_path up)",
		q: rrSvc + " etki alanı ne", v2: true, wantTier: aisurface.TierIntent, wantRoute: "", loopOK: true},
	{release: "v0.10.2453", name: "v1: bağımlılık zinciri → döngü",
		q: rrSvc + " bağımlılık zinciri", wantTier: aisurface.TierIntent, wantRoute: "", loopOK: true},
	// v0.10.2465 (operator-reported, prod 2026-11-22) — telemetriyi açıkça
	// soran soru yüklü envanterde eşleşse de kaynak sorusu ALMAZ: doküman
	// kademeleri atlanır, soru lookup router'a (traces_search value=c1ocp).
	// Çıplak envanter terimi ve telemetri sözcüğü taşımayan soru eskisi gibi sorar.
	{release: "v0.10.2465", name: "son 1 saat url'inde X içeren çağrı/trace + envanter eşleşmesi → döngü (kaynak sorusu yok)",
		q: "Son 1 saat içerisinde url'inde c1ocp içeren bir servis çağrımı veya trace'i var mı?", v2: true, setup: withRoutingDocCluster,
		wantTier: aisurface.TierIntent, wantRoute: "", loopOK: true, ansNot: []string{sourceAskHeadTR, "srvc1ocp01"}},
	{release: "v0.10.2465", name: "v1: X'te trace var mı + envanter → döngü",
		q: "c1ocp'te trace var mı", setup: withRoutingDocCluster,
		wantTier: aisurface.TierIntent, wantRoute: "", loopOK: true, ansNot: []string{sourceAskHeadTR}},
	{release: "komşu v0.10.2465", name: "çıplak envanter terimi → kaynak sorusu kalır",
		q: "c1ocp", setup: withRoutingDocCluster,
		wantTier: aisurface.TierClarify, wantRoute: "doc_or_entity_ask", noLLM: true, ansNot: []string{"srvc1ocp01"}},
	{release: "komşu v0.10.2465", name: "telemetri sözcüksüz envanter sorusu → kaynak sorusu kalır",
		q: "c1ocp sunucuları hangi ekipte", setup: withRoutingDocCluster,
		wantTier: aisurface.TierClarify, wantRoute: "doc_or_entity_ask", noLLM: true, ansNot: []string{"srvc1ocp01"}},
	// v0.10.2471 (operator-reported, 2026-11-26) — servis adı kalıbı bir servis
	// KÜMESİ adlandırır (chat_service_pattern.go): kaynak sorusuna
	// (doc_or_entity_ask) ve endpoint kartına düşmez; 2..N eşleşme → guided
	// service_set genel bakışı, 1 eşleşme → o tek servis, 0 → LLM'siz "yok".
	{release: "v0.10.2471", name: "X-* ile başlayan servisleri incele → küme bakışı",
		q: "harvester-* ile başlayan servisleri incele", v2: true, setup: withHarvesterCatalog,
		wantTier: aisurface.TierGuided, wantRoute: "service_set"},
	{release: "v0.10.2471", name: "X ile başlayan servisler nasıl → küme bakışı",
		q: "harvester ile başlayan servisler nasıl", v2: true, setup: withHarvesterCatalog,
		wantTier: aisurface.TierGuided, wantRoute: "service_set"},
	{release: "v0.10.2471", name: "X-* servislerinde sorun var mı → küme bakışı",
		q: "harvester-* servislerinde sorun var mı", v2: true, setup: withHarvesterCatalog,
		wantTier: aisurface.TierGuided, wantRoute: "service_set"},
	{release: "v0.10.2471", name: "adı X içeren servisler → küme bakışı",
		q: "adı harvester içeren servisler", v2: true, setup: withHarvesterCatalog,
		wantTier: aisurface.TierGuided, wantRoute: "service_set"},
	{release: "v0.10.2471", name: "-X ile biten servisler → küme bakışı",
		q: "-batch ile biten servisler", v2: true, setup: withHarvesterCatalog,
		wantTier: aisurface.TierGuided, wantRoute: "service_set"},
	{release: "v0.10.2471", name: "v1: X-* servisleri nasıl → küme bakışı",
		q: "harvester-* servisleri nasıl", setup: withHarvesterCatalog,
		wantTier: aisurface.TierGuided, wantRoute: "service_set"},
	{release: "v0.10.2471", name: "v1: küme + log sorusu → yine küme bakışı (v1'de kapsam enjeksiyonu yok)",
		q: "harvester-* servislerinin loglarında hata var mı", setup: withHarvesterCatalog,
		wantTier: aisurface.TierGuided, wantRoute: "service_set"},
	{release: "v0.10.2471", name: "servis sayfasında X-* servisleri nasıl → küme bakışı (endpoint kartı yok)",
		q: "harvester-* servisleri nasıl", v2: true, ctx: rrSvcPage(), setup: withHarvesterCatalog,
		wantTier: aisurface.TierGuided, wantRoute: "service_set"},
	{release: "v0.10.2471", name: "kalıp + envanter eşleşmesi → küme bakışı (kaynak sorusu yok)",
		q: "harvester ile başlayan servisler nasıl", v2: true, setup: withHarvesterDocRows,
		wantTier: aisurface.TierGuided, wantRoute: "service_set", ansNot: []string{sourceAskHeadTR, "srvharv01"}},
	{release: "v0.10.2471", name: "küme + log sorusu (v2) → küme kapsamıyla döngü",
		q: "harvester-* servislerinin loglarında hata var mı", v2: true, setup: withHarvesterCatalog,
		wantTier: aisurface.TierIntent, wantRoute: "", loopOK: true, ansNot: []string{sourceAskHeadTR}},
	{release: "v0.10.2471", name: "tek eşleşme → o servisin sağlık raporu",
		q: "orders ile başlayan servisler nasıl", v2: true, setup: withHarvesterCatalog,
		wantTier: aisurface.TierGuided, wantRoute: "service_health"},
	{release: "v0.10.2471", name: "eşleşme yok → LLM'siz yok cevabı (ad uydurulmaz)",
		q: "zzqx-* servisleri nasıl", v2: true, setup: withHarvesterCatalog,
		wantTier: aisurface.TierClarify, wantRoute: servicePatternNoneRoute, noLLM: true,
		ansHas: []string{"«zzqx-*»", "uyan servis bulamadım"}, ansNot: []string{"harvester", sourceAskHeadTR}},
	{release: "v0.10.2471", name: "eşleşme yok + yakın ad → en yakın adlar önerilir",
		q: "harvestr-* servisleri nasıl", v2: true, setup: withHarvesterCatalog,
		wantTier: aisurface.TierClarify, wantRoute: servicePatternNoneRoute, noLLM: true,
		ansHas: []string{"uyan servis bulamadım", "harvester-a", "harvester-b"}},
	{release: "v0.10.2471", name: "devam: hangisi en yavaş → aynı küme",
		q: "hangisi en yavaş", v2: true, setup: withHarvesterCatalog, prior: []string{"harvester-* servisleri nasıl"}, chatCtx: rrHarvesterSet(),
		wantTier: aisurface.TierGuided, wantRoute: "service_set"},
	{release: "v0.10.2471", name: "devam: hata verenleri göster → aynı küme",
		q: "hata verenleri göster", v2: true, setup: withHarvesterCatalog, prior: []string{"harvester-* servisleri nasıl"}, chatCtx: rrHarvesterSet(),
		wantTier: aisurface.TierGuided, wantRoute: "service_set"},
	{release: "komşu v0.10.2471", name: "yumuşak kalıp katalogda yok → kademe sahiplenmez (eski yol: hangi servis?)",
		q: "zzqx-* incele", v2: true, setup: withHarvesterCatalog,
		wantTier: aisurface.TierGuided, wantRoute: "ask_service", ansNot: []string{"uyan servis bulamadım"}},
	{release: "komşu v0.10.2471", name: "tek servis sağlık sorusu aynen (küme yok)",
		q: "harvester-a sağlığı nasıl?", v2: true, setup: withHarvesterCatalog,
		wantTier: aisurface.TierGuided, wantRoute: "service_health"},
}

// withHarvesterCatalog — v0.10.2471: katalogda iki "harvester-" servisi, iki
// "-batch" servisi ve tek "orders" servisi (adlar sentetik).
func withHarvesterCatalog(t *testing.T, s *routingRig) {
	t.Helper()
	s.cache["copilot:guided:svcnames"] = []byte(`["harvester-a","harvester-b","orders-api","billing-batch","ledger-batch"]`)
}

// withHarvesterDocRows — v0.10.2471: wiki kurulu + yüklü envanterde
// "harvester" geçen satırlar (kaynak sorusunu doğuran koşul).
func withHarvesterDocRows(t *testing.T, s *routingRig) {
	t.Helper()
	withHarvesterCatalog(t, s)
	withRoutingWiki(t, s)
	table := "altyapi_envanteri · satır 2 — Uygulama: harvester · Sunucu: srvharv01 · Ortam: PROD\n"
	prev := docRowChunksSeam
	docRowChunksSeam = func(_ context.Context, needle string) ([]chstore.LocalDocChunk, error) {
		if !strings.Contains(strings.ToLower(table), strings.ToLower(needle)) {
			return nil, nil
		}
		return []chstore.LocalDocChunk{{Title: "altyapi_envanteri", Text: table}}, nil
	}
	t.Cleanup(func() { docRowChunksSeam = prev })
}

// rrHarvesterSet — v0.10.2471: önceki tur küme bakışıydı (konuşma bağlamı).
func rrHarvesterSet() *ChatContext {
	return &ChatContext{
		ServiceSet: &chatServiceSet{Kind: svcPatPrefix, Pattern: "harvester-", Label: "harvester-*",
			Services: []string{"harvester-a", "harvester-b"}, Total: 2, At: time.Now().UnixNano()},
		LastRoute: &guidedRoute{Intent: guidedServiceSet, Family: []string{"harvester-a", "harvester-b"}, SetLabel: "harvester-*", SetTotal: 2},
		UpdatedAt: time.Now().UnixNano(),
	}
}

// withRoutingDocCluster — v0.10.2465: wiki kurulu + yüklü envanterde c1ocp
// cluster'ının sunucu satırları (operatörün 200 satırlık tablosunun sentetiği).
func withRoutingDocCluster(t *testing.T, s *routingRig) {
	t.Helper()
	withRoutingWiki(t, s)
	table := "altyapi_envanteri · satır 2 — Cluster: c1ocp · Sunucu: srvc1ocp01 · Ortam: PROD\n"
	prev := docRowChunksSeam
	docRowChunksSeam = func(_ context.Context, needle string) ([]chstore.LocalDocChunk, error) {
		if !strings.Contains(strings.ToLower(table), strings.ToLower(needle)) {
			return nil, nil
		}
		return []chstore.LocalDocChunk{{Title: "altyapi_envanteri", Text: table}}, nil
	}
	t.Cleanup(func() { docRowChunksSeam = prev })
}

// withConversationStateOff — v0.10.2324: cosre_conversation.state kapalı
// (chat_state.go); satır bu dilimden önceki v2 davranışını pinler.
func withConversationStateOff(t *testing.T, _ *routingRig) {
	t.Helper()
	setConversationState(t, false)
}

// withRoutingDocTeam — v0.10.1576: wiki kurulu + takım kataloğunda
// Payments-Core; rows → yüklü tabloda o takımın satırları.
func withRoutingDocTeam(rows bool) func(t *testing.T, s *routingRig) {
	return func(t *testing.T, s *routingRig) {
		t.Helper()
		withRoutingWiki(t, s)
		s.cache["copilot:guided:teamcat:v2"] = []byte(`[{"team":"Payments-Core","services":3,"owner":3}]`)
		table := "ekip_envanteri · satır 2 — Takım: Payments-Core · Sunucu: srvpay01 · Ortam: PROD\n"
		prev := docRowChunksSeam
		docRowChunksSeam = func(_ context.Context, needle string) ([]chstore.LocalDocChunk, error) {
			if !rows || !strings.Contains(strings.ToLower(table), strings.ToLower(needle)) {
				return nil, nil
			}
			return []chstore.LocalDocChunk{{Title: "ekip_envanteri", Text: table}}, nil
		}
		t.Cleanup(func() { docRowChunksSeam = prev })
	}
}

// withRoutingWiki — v0.10.1571: wiki kurulu (servis sahipliği sayfası).
func withRoutingWiki(t *testing.T, _ *routingRig) {
	t.Helper()
	withWikiService(t, wiki.Config{Enabled: true}, &fakeWikiAPI{pages: map[string]string{
		"/Platform/Servis sahipliği runbook": "# Servis sahipliği\nHer servisin sahibi takım kataloğunda tutulur.",
	}})
}

// routingPassThrough — dikişin demeti koşturduğu rotalar (store'suz çalışanlar).
// v0.10.1486 — service_exceptions da: okuyucu dikişi (serviceExcReadFn) sahte,
// anlatım sahte modelden; sunucu eki (örnek trace tablosu) cevapta görünür.
// v0.10.2140 — how_to da: cevap tablodan, LLM'siz ve store'suz (copilot_howto.go).
var routingPassThrough = map[guidedIntent]bool{guidedOutboundCall: true, guidedOffTopic: true, guidedServiceExceptions: true, guidedHowTo: true}

func TestRoutingRegression(t *testing.T) {
	loopFirstOff(t) // v0.10.2497 — döngü-önce varsayılan açık; bu test yönlendiriciyi / bugünkü kataloğu sınar
	for _, row := range routingRegressionRows {
		t.Run(row.release+" "+row.name, func(t *testing.T) {
			rig := &routingRig{cache: map[string][]byte{
				"copilot:guided:svcnames":   []byte(`["orders-api","billing-api"]`),
				"copilot:guided:envnames":   []byte(`["prod","uat"]`),
				"copilot:guided:teamcat:v2": []byte(`[]`),
				outboundHostsCacheKey:       []byte(`[{"h":"` + rrMainHost + `","c":["orders-api"],"n":120},{"h":"` + rrESBHost + `","c":["orders-api"],"n":400}]`),
			}}
			rig.outRead = &fakeOutboundReader{}
			rig.excRead = &fakeSvcExcReader{}
			if row.setup != nil {
				row.setup(t, rig)
			}
			installOutboundReader(t, rig.outRead)
			installExcReader(t, rig.excRead)
			prevCat := opCatalogSeam
			opCatalogSeam = func(context.Context, []string, int) ([]chstore.CatalogOperation, error) { return nil, nil }
			t.Cleanup(func() { opCatalogSeam = prevCat })
			var mu sync.Mutex
			var routes []string
			prevSeam := guidedDispatchSeam
			guidedDispatchSeam = func(r guidedRoute) bool {
				mu.Lock()
				routes = append(routes, string(r.Intent))
				mu.Unlock()
				return !routingPassThrough[r.Intent]
			}
			t.Cleanup(func() { guidedDispatchSeam = prevSeam })

			rows := captureCosreRows(t)
			llm := noLLM(t)
			if rig.offLLM != nil {
				llm = &loopLLM{srv: rig.offLLM.srv}
			}
			s, mc := newLoopTestServer(t, llm, "u-route")
			for k, v := range rig.cache {
				mc.m[k] = v
			}
			if row.chatCtx != nil {
				b, _ := json.Marshal(row.chatCtx)
				mc.m[chatContextKey("u-route", rrConv)] = b
			}
			var msgs []map[string]any
			for _, p := range row.prior {
				msgs = append(msgs, map[string]any{"role": "user", "text": p}, map[string]any{"role": "assistant", "text": "tamam"})
			}
			body := map[string]any{"messages": append(msgs, map[string]any{"role": "user", "text": row.q})}
			ctx := map[string]any{"conversation": rrConv}
			for k, v := range row.ctx {
				ctx[k] = v
			}
			body["context"] = ctx
			reqCtx := context.Background()
			if row.v2 {
				reqCtx = withCosreV2Loop(reqCtx)
			}
			fr := postLoopChat(t, s, reqCtx, "u-route", body)

			got := rows()
			if len(got) != 1 {
				t.Fatalf("tur başına tek etkileşim satırı bekleniyordu, %d", len(got))
			}
			r := got[0]
			tier, route, _, _ := aisurface.ParseTurnLabel(r.Surface)
			text := ""
			if a := framesOf(fr, "answer"); len(a) > 0 {
				text, _ = a[len(a)-1]["text"].(string)
			}
			mu.Lock()
			seen := append([]string(nil), routes...)
			mu.Unlock()
			tierOK := r.Tier == row.wantTier || (row.loopOK && r.Tier == aisurface.TierLoop)
			if !tierOK || route != row.wantRoute {
				t.Fatalf("YANLIŞ YÖNLENDİRME\n  soru:  %q\n  bugün: kademe=%q rota=%q (guided kararları %v)\n  beklenen: kademe=%q rota=%q\n  cevap: %.200s",
					row.q, r.Tier, route, seen, row.wantTier, row.wantRoute, text)
			}
			if tier != r.Tier {
				t.Errorf("etiket kademesi %q ≠ satır kademesi %q", tier, r.Tier)
			}
			if row.wantRoute == "" && len(seen) > 0 {
				t.Errorf("guided'a hiç girmemeliydi, kararlar: %v", seen)
			}
			// Serbest araç döngüsü koşmadı: araç seti yalnız döngüde yazılır.
			if !row.loopOK && (r.Toolset != "" || r.Tier == aisurface.TierLoop) {
				t.Errorf("serbest araç döngüsü koştu (toolset=%q)", r.Toolset)
			}
			if r.Status != "ok" {
				t.Errorf("tur sonucu %q (%s)", r.Status, r.ErrorMsg)
			}
			if row.noLLM && (r.ModelCalls > 0 || len(llm.calls()) > 0) {
				t.Errorf("deterministik olmalıydı: %d model çağrısı", r.ModelCalls)
			}
			if row.ansPrefix != "" && !strings.HasPrefix(text, row.ansPrefix) {
				t.Errorf("cevap öneki:\n got %.160q\nwant %.160q…", text, row.ansPrefix)
			}
			if row.ansSuffix != "" && !strings.HasSuffix(text, row.ansSuffix) {
				t.Errorf("cevap soneki:\n got %.400q\nwant …%q", text, row.ansSuffix)
			}
			if row.generalShape {
				assertOffTopicGeneralShape(t, text)
			}
			for _, want := range row.ansHas {
				if !strings.Contains(text, want) {
					t.Errorf("cevapta %q olmalı: %.400s", want, text)
				}
			}
			for _, bad := range row.ansNot {
				if strings.Contains(text, bad) {
					t.Errorf("cevapta %q olmamalı: %.200s", bad, text)
				}
			}
			if strings.Contains(text, "```chart") {
				t.Errorf("cevapta span grafiği çiti var: %.200s", text)
			}
			if row.noSpanChart {
				assertServiceHealthNoSpanChart(t)
			}
			if row.offTopicOff() && len(rig.offLLM.streams()) != 0 {
				t.Error("anahtar kapalıyken genel cevap akışı koşmamalı")
			}
		})
	}
}

// offTopicOff — satır genel-soru anahtarı KAPALI satırı mı (sınır metni).
func (row routingRow) offTopicOff() bool { return row.ansPrefix == offTopicBoundaryTR }

// assertServiceHealthNoSpanChart — v0.10.1453: servis sağlığı demeti span
// grafiği çiti basmaz (yalnız VictoriaMetrics; çizemiyorsa not). Demet store
// ister; kural demetin kaynağında okunur.
func assertServiceHealthNoSpanChart(t *testing.T) {
	t.Helper()
	b, err := os.ReadFile("copilot_guided.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	i := strings.Index(src, "func (s *Server) guidedServiceHealthBundle(")
	if i < 0 {
		t.Fatal("guidedServiceHealthBundle bulunamadı")
	}
	j := strings.Index(src[i:], "\n}\n")
	if body := stripGoCommentsAPI(src[i : i+j]); strings.Contains(body, "chartFence(") || !strings.Contains(body, "DropOperationCharts()") {
		t.Error("servis sağlığı demeti span grafiği çizebilir (v0.10.1453: yalnız VictoriaMetrics)")
	}
}

// TestRoutingRegressionRowsWellFormed — kümenin kendi sözleşmesi: her satır
// sürüm atfı taşır, kademe bilinen bir kademe, guided rotası yalnız guided'da.
func TestRoutingRegressionRowsWellFormed(t *testing.T) {
	known := map[string]bool{aisurface.TierScope: true, aisurface.TierWiki: true, aisurface.TierGuided: true,
		aisurface.TierDrawer: true, aisurface.TierIntent: true, aisurface.TierOperation: true, aisurface.TierMemory: true,
		aisurface.TierExplain: true, aisurface.TierClarify: true, "rag": true, "doc-rows": true}
	seen := map[string]bool{}
	for _, r := range routingRegressionRows {
		key := r.release + " " + r.name
		if seen[key] {
			t.Errorf("yinelenen satır: %s", key)
		}
		seen[key] = true
		if !strings.Contains(r.release, "v0.10.") || r.name == "" || r.q == "" {
			t.Errorf("satır sürüm atfı / ad / soru taşımalı: %+v", r)
		}
		if !known[r.wantTier] {
			t.Errorf("%s: bilinmeyen kademe %q (serbest döngü beklenen bir yönlendirme değildir)", key, r.wantTier)
		}
		if r.wantRoute != "" && r.wantTier != aisurface.TierGuided && r.wantTier != aisurface.TierIntent && r.wantTier != aisurface.TierClarify {
			t.Errorf("%s: rota yalnız guided / niyet kademesinde anlamlı", key)
		}
	}
}
