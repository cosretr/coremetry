package api

import (
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// QA 2026-12-19 yönlendirme bulguları: DB / kuyruk sorusu operasyon seçimine
// kapılmasın; kıyas sözlük sorusu ürün kılavuzuna düşmesin; katalogda olmayan
// servis adı alfabetik alakasız listeyle sorulmasın; topoloji notu iç tablo adı
// taşımasın.

func TestSubjectVetoesFuzzyOp(t *testing.T) {
	cands := []chstore.CatalogOperation{
		{Operation: "kafka.consume orders.created", Source: "span", CallCount: 10},
		{Operation: "kafka.publish orders.created", Source: "span", CallCount: 9},
		{Operation: "kafka.consume cdc.ordersdb.events", Source: "span", CallCount: 8},
		{Operation: "kafka.publish cdc.ordersdb.events", Source: "span", CallCount: 7},
	}
	cases := []struct {
		msg  string
		veto bool
	}{
		{"ORDERSDB veritabanında en yavaş sorgular hangileri?", true},
		{"orders.created topic'inde consumer gecikmesi var mı?", true},
		{"orders.created kuyruğunda birikme var mı?", true},
		{"orders.created operasyonu neden yavaş?", false}, // operasyon sözcüğü: seçim kalır
		{"orders.created neden yavaş?", false},            // DB / kuyruk sinyali yok
	}
	for _, c := range cases {
		m := matchOperationsIn(c.msg, opTokens(c.msg), cands)
		if len(m.Ops) < 2 || m.Kind != "fuzzy" {
			t.Fatalf("%q: fikstür bulanık çok eşleşme vermeli: %+v", c.msg, m)
		}
		if got := subjectVetoesFuzzyOp(c.msg, m); got != c.veto {
			t.Errorf("%q: veto=%v, beklenen %v", c.msg, got, c.veto)
		}
	}
	if subjectVetoesFuzzyOp("ORDERSDB veritabanı", opMatch{Kind: "exact", Ops: []string{"a", "b"}}) {
		t.Error("tam eşleşme vetolanmamalı")
	}
	// Kısmi operasyon adı ("kafka.consume") kuyruk sinyali sayılmaz: seçim kalır.
	msg := "kafka.consume neden yavaş?"
	if m := matchOperationsIn(msg, opTokens(msg), cands); len(m.Ops) < 2 || subjectVetoesFuzzyOp(msg, m) {
		t.Errorf("%q: tanımlayıcı belirteç sinyal sayıldı: %+v", msg, m)
	}
	// Tek bulanık eşleşme DB sinyaliyle de derin bakışa gider.
	single := []chstore.CatalogOperation{
		{Operation: "redis GET session:lookup", Source: "span", CallCount: 5},
		{Operation: "SELECT shop.orders_v2", Source: "span", CallCount: 4},
	}
	for _, msg := range []string{"redis session:lookup neden yavaş?", "postgres orders_v2 ne kadar sürüyor?"} {
		m := matchOperationsIn(msg, opTokens(msg), single)
		if len(m.Ops) != 1 || m.Kind != "fuzzy" {
			t.Fatalf("%q: fikstür tek bulanık eşleşme vermeli: %+v", msg, m)
		}
		if subjectVetoesFuzzyOp(msg, m) {
			t.Errorf("%q: tek eşleşme vetolandı", msg)
		}
	}
}

func TestOpMultiMatchTextListsCandidates(t *testing.T) {
	got := opMultiMatchTextTR(false, 7, []string{"GET /a", "GET /b"})
	if !strings.Contains(got, "7 operasyonla eşleşti: GET /a, GET /b (+5 daha). Hangisine bakayım?") {
		t.Errorf("adaylar metinde yok: %q", got)
	}
	if got := opMultiMatchTextTR(true, 2, nil); got != "Mesajınız 2 operasyonla eşleşti; hangisine bakayım?" {
		t.Errorf("adaysız metin: %q", got)
	}
}

func TestGlossaryCompare(t *testing.T) {
	for _, q := range []string{"p99 ile p95 arasındaki fark nedir?", "p95 ve p99 farkı nedir", "what is the difference between p99 and p95?"} {
		k, e, ok := glossaryLookup(normalizeGuidedMsg(q))
		if !ok || !strings.Contains(k, "p99") || !strings.Contains(k, "p95") ||
			!strings.Contains(e.Text, "p95:") || !strings.Contains(e.Text, "p99:") || len(e.Links) != 1 {
			t.Errorf("%q: kıyas tanımı yok: %q %+v %v", q, k, e, ok)
		}
	}
	if _, _, ok := glossaryLookup(normalizeGuidedMsg("orders-api ile content-api arasındaki fark nedir?")); ok {
		t.Error("sözlükte olmayan terimler kıyas cevabı üretmemeli")
	}
	if k, _, ok := glossaryLookup(normalizeGuidedMsg("p95 nedir?")); !ok || k != "p95" {
		t.Errorf("tek terim bozuldu: %q %v", k, ok)
	}
}

func TestAskServiceNotFoundText(t *testing.T) {
	got := askServiceAnswerForTR("order-api", []string{"orders-api"})
	if !strings.Contains(got, `"order-api" adında bir servis bulamadım`) || !strings.Contains(got, "orders-api") {
		t.Errorf("bulunamadı demeli: %q", got)
	}
	if askServiceAnswerForTR("", []string{"a", "b"}) != askServiceAnswerTR([]string{"a", "b"}) {
		t.Error("sorgusuz soru eski metin kalmalı")
	}
	live := []string{"orders-api", "content-api", "billing-service", "ledger-service", "audit-service", "auth-service"}
	r, _, ok := parseIntentJSON(`{"intent":"service_health","service":"order-api"}`, live, nil, nil, "")
	if !ok || r.Intent != guidedAskService || r.AskQuery != "order-api" || len(r.ServiceOptions) == 0 || r.ServiceOptions[0] != "orders-api" {
		t.Errorf("yakın ad sorusu: %+v %v", r, ok)
	}
	// Yalnız ortak "service" jetonu: aday yok (alfabetik alakasız liste sorulmaz).
	if r, _, ok := parseIntentJSON(`{"intent":"service_health","service":"invoice-service"}`, live, nil, nil, ""); ok && r.Intent == guidedAskService {
		t.Errorf("ortak jetonla aday üretildi: %+v", r.ServiceOptions)
	}
}

func TestTopoNoteNoInternalTable(t *testing.T) {
	g := ServiceGraphResponse{Nodes: []GraphNode{{ID: "orders-api", Kind: "service"}}}
	if n := topoNoteTR(g); strings.Contains(n, "topology_edges_5m") || strings.Contains(n, "(dış)") {
		t.Errorf("not: %q", n)
	}
	g.Nodes = append(g.Nodes, GraphNode{ID: "ext:east-1.example", Kind: "external"})
	if n := topoNoteTR(g); !strings.Contains(n, "(dış) hedefler enstrümante değil") {
		t.Errorf("dış hedef notu yok: %q", n)
	}
}

func TestSlowDependencyQuestionRoute(t *testing.T) {
	cases := []struct {
		msg  string
		want guidedIntent
	}{
		{"ORDERSDB veritabanında en yavaş sorgular hangileri?", guidedDBHealth},
		{"orders.created topic'inde en yavaş tüketici hangisi?", guidedMessagingHealth},
		{"en yavaş trace'ler hangileri?", guidedSlowTraces},
		{"veritabanında en yavaş trace'ler?", guidedSlowTraces},
		{"En yavaş endpoint'ler hangileri, db kullananlar?", guidedSlowTraces},
		{"redis kullanan en yavaş endpointler", guidedSlowTraces},
		{"kafka-gateway en yavaş operasyonlar", guidedSlowTraces},
		{"kafka-gateway en yavaş istekleri hangileri?", guidedSlowTraces}, // servis adı kuyruk sinyali değil
		{"redis-cache'te en uzun istekler?", guidedSlowTraces},
		{"en yavaş servisler, postgres kullananlar", guidedSlowTraces},
	}
	svcs := []string{"orders-api", "kafka-gateway", "redis-cache"}
	for _, c := range cases {
		if r := routeGuidedIntent(c.msg, svcs, nil, nil, ""); r.Intent != c.want {
			t.Errorf("%q: %v, beklenen %v", c.msg, r.Intent, c.want)
		}
	}
}
