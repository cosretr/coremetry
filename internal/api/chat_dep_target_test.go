package api

import (
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/mcptools"
)

// Canlı soru turu: messaging_health / db_health'te servis slotuna konan
// destination / DB adı "X adında bir servis bulamadım" sorusuna düşüyordu.
func TestParseIntentDepTarget(t *testing.T) {
	services := []string{"orders-api", "orders-worker", "billing-api", "ledger-service"}
	deps := func(in guidedIntent) []string {
		switch in {
		case guidedMessagingHealth:
			return []string{"orders.created", "billing.events"}
		case guidedDBHealth:
			return []string{"ORDERSDB", "postgres", "ledger"}
		}
		return nil
	}
	cases := []struct {
		name, raw            string
		wantIntent           guidedIntent
		wantService, wantDep string
		wantAskQuery         string
	}{
		{"destination in service slot", `{"intent":"messaging_health","service":"orders.created"}`, guidedMessagingHealth, "", "orders.created", ""},
		{"destination case-insensitive", `{"intent":"messaging_health","service":"Orders.Created"}`, guidedMessagingHealth, "", "orders.created", ""},
		{"db name in service slot", `{"intent":"db_health","service":"ordersdb"}`, guidedDBHealth, "", "ORDERSDB", ""},
		{"db exact beats service prefix", `{"intent":"db_health","service":"ledger"}`, guidedDBHealth, "", "ledger", ""},
		{"live service still wins", `{"intent":"messaging_health","service":"orders-api"}`, guidedMessagingHealth, "orders-api", "", ""},
		{"unknown name still asks service", `{"intent":"messaging_health","service":"orders-svc"}`, guidedAskService, "", "", "orders-svc"},
		{"other intent ignores dep catalogue", `{"intent":"service_health","service":"orders.created"}`, guidedAskService, "", "", "orders.created"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, _, ok := parseIntentJSONWith(c.raw, services, nil, nil, "", deps)
			if !ok {
				t.Fatalf("not matched")
			}
			if r.Intent != c.wantIntent || r.Service != c.wantService || r.DepTarget != c.wantDep || r.AskQuery != c.wantAskQuery {
				t.Fatalf("got intent=%s service=%q dep=%q ask=%q", r.Intent, r.Service, r.DepTarget, r.AskQuery)
			}
		})
	}
}

func TestDepTargetCatalogues(t *testing.T) {
	msg := []mcptools.MessagingHealthRow{{Destination: "orders.created"}, {Destination: "orders.created", Cluster: "b"}, {Destination: "billing.events"}}
	if got := strings.Join(messagingTargetNames(msg), ","); got != "orders.created,billing.events" {
		t.Fatalf("messaging names %q", got)
	}
	db := []mcptools.DBHealthRow{{Instance: "pg", DBName: "ORDERSDB"}, {Instance: "cache", DBName: "default"}}
	if got := strings.Join(dbTargetNames(db), ","); got != "ORDERSDB,pg,cache" {
		t.Fatalf("db names %q", got)
	}
	if got := len(messagingTargetRows(msg, "ORDERS.CREATED")); got != 2 {
		t.Fatalf("target rows %d", got)
	}
}

func TestRenderMessagingTargetEvidence(t *testing.T) {
	rows := []mcptools.MessagingHealthRow{{System: "kafka", Cluster: "c1", Destination: "orders.created", Calls: 30,
		ProduceCalls: 10, ConsumeCalls: 20, ConsumeP95Ms: 450.5, ProduceP95Ms: 40, P95Ms: 400, Callers: []string{"orders-api"}}}
	ev, _, _ := renderMessagingTargetEvidenceTR(rows, &mcptools.MessagingLag{Status: "ölçülmüyor: metrik yok"}, "orders.created", 3600)
	for _, want := range []string{"destination orders.created", "üretim 10, tüketim 20", "tüketim p95 450.5ms", "span'lerden consumer lag", "Consumer lag: ölçülmüyor"} {
		if !strings.Contains(ev, want) {
			t.Fatalf("missing %q in\n%s", want, ev)
		}
	}
	empty, _, _ := renderMessagingTargetEvidenceTR(nil, nil, "orders.created", 3600)
	if !strings.Contains(empty, "görülmedi") {
		t.Fatalf("empty: %s", empty)
	}
}

// Deterministik router yolu (sınıflandırıcısız): soru metnindeki katalog adı.
func TestDepTargetInText(t *testing.T) {
	names := []string{"orders.created", "ORDERSDB", "billing.events"}
	for _, c := range []struct{ q, want string }{
		{"orders.created topic'inde consumer gecikmesi var mı?", "orders.created"},
		{"ORDERSDB veritabanı nasıl?", "ORDERSDB"},
		{"ordersdb'de en yavaş sorgular", "ORDERSDB"},
		{"orders.created ve billing.events nasıl?", ""}, // iki farklı ad: belirsiz
		{"kafka en yoğun topic hangisi?", ""},
		{"orders kuyruğu nasıl?", ""}, // önek değil tam ad
	} {
		if got := depTargetInText(c.q, names); got != c.want {
			t.Errorf("%q → %q, want %q", c.q, got, c.want)
		}
	}
	rows := []mcptools.DBHealthRow{{Instance: "oracle", DBName: "ORDERSDB"}, {Instance: "cache", DBName: "default"}}
	if got := strings.Join(dbNameTargets(rows), ","); got != "ORDERSDB" {
		t.Fatalf("text targets are db names only: %q", got)
	}
	d := truncMessagingHealth(mcptools.MessagingHealthData{Rows: make([]mcptools.MessagingHealthRow, 12), Total: 12}, 10)
	if len(d.Rows) != 10 || !d.Truncated || d.Total != 12 {
		t.Fatalf("trunc %+v", d)
	}
}

// Genel adlı katalog girdileri ve Türkçe ekler: metin taraması eşleşir ama
// router yolunda filo görünümü düşmez (depTargetFirstTR).
func TestDepTargetInTextGenericAndSuffixes(t *testing.T) {
	names := []string{"events", "orders", "orders.created", "ORDERSDB"}
	for _, c := range []struct{ q, want string }{
		{"events kuyruğu nasıl?", "events"},
		{"tüm topic'lerde events dahil gecikme var mı?", "events"},
		{"orders.created'da lag var mı?", "orders.created"},
		{"orders.created’ta lag var mı?", "orders.created"}, // tipografik kesme
		{"ORDERSDB'deki hatalar", "ORDERSDB"},
		{"ordersdb'nin p95'i", "ORDERSDB"},
		{"orders.created'ın tüketicisi yavaş mı?", "orders.created"},
		{"orders ve events nasıl?", ""}, // iki ad: belirsiz
		{"ordersdbx nasıl?", ""},
	} {
		if got := depTargetInText(c.q, names); got != c.want {
			t.Errorf("%q → %q, want %q", c.q, got, c.want)
		}
	}
	fleet := "Mesajlaşma kırılımı — son 1sa, filo geneli.\n- kafka/c1 · events · 10 mesaj-span\n- kafka/c1 · orders · 5 mesaj-span\n"
	got := depTargetFirstTR("Mesajlaşma — destination events, son 1sa.\n", fleet)
	if !strings.HasPrefix(got, "SORUDA ANILAN HEDEF") || !strings.Contains(got, fleet) || strings.Index(got, "destination events") > strings.Index(got, "filo geneli") {
		t.Fatalf("hedef önce, filo aynen arkada olmalı:\n%s", got)
	}
}

func TestDepTargetCacheKeyHashesInputs(t *testing.T) {
	to := time.Unix(1_800_000_000, 0)
	a := depTargetCacheKey(guidedMessagingHealth, to.Add(-time.Hour), to)
	for _, b := range []string{
		depTargetCacheKey(guidedDBHealth, to.Add(-time.Hour), to),
		depTargetCacheKey(guidedMessagingHealth, to.Add(-2*time.Hour), to),
		depTargetCacheKey(guidedMessagingHealth, to.Add(-time.Hour+time.Minute), to.Add(time.Minute)),
	} {
		if a == b {
			t.Fatalf("anahtar girdiyi hash'lemiyor: %s", a)
		}
	}
}
