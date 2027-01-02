package api

import (
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/tracechain"
)

// explain_trace_round2_test.go — v0.10.2523 (operatör-bildirimli, prod):
// satır kimliği metne sızdı, isteğin giriş span'i "en yavaş adım" diye son
// satırda çıktı, zincir satırında ad kesildi, belirleyici log satırı satır
// sonunda ve 120 karakterde kesildi. Yalnız uydurma adlar.

// 1 — kanıttaki LOGLAR satırlarından kimlik → "<saat> <servis>"; tidy.
func TestTraceChainLogRowNamesAndTidy(t *testing.T) {
	ev := "LOGLAR (…):\n- [L1] 09:41:07.512 ERROR ledger-api pod=ledger-api-4c1d | account is closed\n" +
		"- [L2] 09:41:07.519 WARN accounts-bff | x\nbaşka satır [L9] yok\n"
	names := traceChainLogRowNames(ev)
	if len(names) != 2 || names["L1"] != "09:41:07.512 ledger-api" || names["L2"] != "09:41:07.519 accounts-bff" {
		t.Fatalf("%v", names)
	}
	ans := "Bağımlılık hatası\nKARAR: Ret ledger-api'den geliyor (L1).\nLOGLAR: L1 ve [L2] satırları reddi gösteriyor; L7 ise olağan.\nBelirleyici satır: L1, L2\nSonraki adım:\n- L2'deki uyarıya bakın."
	got := copilot.TidyTraceChainLogIDs(ans, names)
	want := "Bağımlılık hatası\nKARAR: Ret ledger-api'den geliyor (09:41:07.512 ledger-api).\n" +
		"LOGLAR: 09:41:07.512 ledger-api ve 09:41:07.519 accounts-bff satırları reddi gösteriyor; ise olağan.\n" +
		"Belirleyici satır: L1, L2\nSonraki adım:\n- 09:41:07.519 accounts-bff'deki uyarıya bakın."
	if got != want {
		t.Fatalf("tidy\n%s\n---\n%s", got, want)
	}
}

// 2 — en yavaş adım: giriş span'i ve kök asla; zincirdeki satır etiketlenir.
func TestTraceSlowestStepSelection(t *testing.T) {
	// kök SERVER kendi süresinin çoğunu harcıyor; tek dış çağrı kısa → en yavaş adım o çağrı (kök değil).
	root := czSpan("g1", "", "gateway", "GET /retail/widget", "server", 0, 86, nil)
	cli := czSpan("g2", "g1", "gateway", "GET", "client", 2, 3, map[string]string{"url.full": "http://cfg.example.test/v1/flags"})
	spans := []chstore.SpanRow{root, cli}
	crit := traceCriticalPathOf(spans)
	if si := traceSlowestIdx(crit, "g1"); si < 0 || crit.Steps[si].SpanID != "g2" {
		t.Fatalf("kök seçilmemeli: %d %+v", si, crit.Steps)
	}
	rows, slow, _ := buildTraceFlow(spans, tracechain.Of(spans), crit)
	if rows[0].SpanID != "g1" || slow == nil || slow.SpanID != "g2" || !rowHas(rows, "g2") {
		t.Fatalf("giriş satırı 1., en yavaş adım zincir satırı: %+v / %+v", rows, slow)
	}
	// çağrılanın giriş span'i (SERVER) en yavaş adım olmaz; birleşik satır (CLIENT kimliği) etiketlenir.
	r2 := czSpan("h1", "", "service-a", "POST /x", "server", 0, 1000, nil)
	c2 := czSpan("h2", "h1", "service-a", "POST", "client", 5, 980, map[string]string{"url.full": "http://b.example.test/y"})
	s2 := czSpan("h3", "h2", "service-b", "POST /y", "server", 8, 970, nil)
	sp2 := []chstore.SpanRow{r2, c2, s2}
	crit2 := traceCriticalPathOf(sp2)
	si := traceSlowestIdx(crit2, "h1")
	if si < 0 || crit2.Steps[si].SpanID != "h2" {
		t.Fatalf("SERVER seçilmemeli: %d", si)
	}
	rows, slow, _ = buildTraceFlow(sp2, tracechain.Of(sp2), crit2)
	if len(rows) != 2 || rows[1].SpanID != "h2" || rows[1].To != "service-b" || slow == nil || slow.SpanID != "h2" {
		t.Fatalf("birleşik satır etiketi: %+v / %+v", rows, slow)
	}
	// yalnız giriş span'leri: aday yok → en yavaş adım yok.
	only := []chstore.SpanRow{czSpan("k1", "", "a", "GET /", "server", 0, 50, nil), czSpan("k2", "k1", "b", "GET /b", "server", 1, 45, nil)}
	if _, s, _ := buildTraceFlow(only, tracechain.Of(only), traceCriticalPathOf(only)); s != nil {
		t.Fatalf("aday yok: %+v", s)
	}
	// iç adım: çocuklu olan aday değil, yaprak olan aday.
	in := []chstore.SpanRow{
		czSpan("m1", "", "svc", "GET /m", "server", 0, 100, nil),
		czSpan("m2", "m1", "svc", "handler", "internal", 1, 98, nil),
		czSpan("m3", "m2", "svc", "compute", "internal", 2, 95, nil),
	}
	c3 := traceCriticalPathOf(in)
	if si := traceSlowestIdx(c3, "m1"); si < 0 || c3.Steps[si].SpanID != "m3" {
		t.Fatalf("yaprak iç adım: %d", si)
	}
}

func rowHas(rows []traceEvFlow, id string) bool {
	for _, r := range rows {
		if r.SpanID == id {
			return true
		}
	}
	return false
}

// 3 — zincir satırında ad 160 rune'a dek kesilmez; ötesi ortadan.
func TestTraceFlowNamesNotCut(t *testing.T) {
	long := "genaistudio-platform-prod-backend-genai-genaistudio-processing-service-eu"
	root := czSpan("n1", "", "service-a", "POST /run", "server", 0, 100, nil)
	cli := czSpan("n2", "n1", "service-a", "POST", "client", 1, 90, map[string]string{"peer.service": long, "url.full": "http://h.example.test/run"})
	spans := []chstore.SpanRow{root, cli}
	rows, _, _ := buildTraceFlow(spans, tracechain.Of(spans), traceCriticalPathOf(spans))
	if r := rows[len(rows)-1]; r.To != long {
		t.Fatalf("ad kesildi: %q", r.To)
	}
	huge := strings.Repeat("svc-", 50) + "tail-end"
	if got := traceFlowMid(huge, traceFlowSvcRunes); len([]rune(got)) != traceFlowSvcRunes || !strings.HasSuffix(got, "tail-end") || !strings.Contains(got, "…") {
		t.Fatalf("ortadan kesim %q", got)
	}
}

// 4 — kartın log satırı metni: boşluklar tek, ≤300 rune, kelime sınırında "…".
func TestTraceLogCardText(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"BKM request failed with BSARuntimeException :\n   session not found\tfor id 42", "BKM request failed with BSARuntimeException : session not found for id 42"},
		{"short", "short"},
	} {
		if got := traceLogCardText(c.in); got != c.want {
			t.Errorf("%q → %q", c.in, got)
		}
	}
	long := strings.Repeat("word ", 100) // 500 rune
	got := traceLogCardText(long)
	if r := []rune(got); len(r) > traceEvLogKeyRunes+1 || !strings.HasSuffix(got, "word…") {
		t.Fatalf("kelime sınırı: %d %q", len(r), got[len(got)-20:])
	}
	body := `ActualErrorResponseBody: { "errors" :[{ "field" : "session_id" , "code" :" NOT_FOUND_CODE", "message": "session expired"}]}`
	if traceLogCardText(body) != body {
		t.Fatal("300 altı gövde kesilmemeli")
	}
}
