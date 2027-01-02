package api

// trace_explain_budget_test.go — v0.10.2505 (operatör-bildirimli, prod: tek
// trace açıklamasında istem 184.208 karakter): kanıt bayt bütçesi.
// Pinler: büyük sentetik trace bütçenin altında kalır ve hata zincirini,
// kritik yolu, exception mesajını, 24 sa p50 kıyasını, kökü ve en yavaş
// span'leri taşır, kesimi kanıtın içinde söyler; küçük trace'e dokunulmaz
// (kanıt bayt bayt eski montaj). Adlar nötr.

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/logstore"
)

const (
	bdTraceID = "4bf92f3577b34da6a3ce929d0e0e4736"
	bdExMsg   = "java.net.SocketTimeoutException: Read timed out after 500 ms calling payments-api"
	bdScale   = 8 // geniş pencereli model
)

func bdSpan(id, parent, svc, name, kind string, startUs, durUs int64) chstore.SpanRow {
	base := defTestT0.UnixNano()
	return chstore.SpanRow{SpanID: id, ParentSpanID: parent, ServiceName: svc, Name: name, Kind: kind,
		StartTime: base + startUs*1000, EndTime: base + (startUs+durUs)*1000}
}

// bdLargeTrace — kök (HTTP 504) → başarısız payments-api çağrısı (zaman
// aşımı, exception event'i) + 600 yinelenen kardeş sorgu + 180 ayrık span.
func bdLargeTrace() []chstore.SpanRow {
	root := bdSpan("b000000000000001", "", "checkout", "POST /api/checkout", "server", 0, 1_624_722)
	root.StatusCode, root.HTTPStatus = "error", 504
	cl := bdSpan("b000000000000002", root.SpanID, "checkout", "POST", "client", 20_000, 500_312)
	cl.StatusCode, cl.StatusMessage = "error", "Read timed out"
	cl.Attributes = map[string]string{"url.full": "https://payments-api.example.test/v1/charge", "server.address": "payments-api.example.test", "http.request.method": "POST"}
	cl.Events = []any{map[string]any{"name": "exception", "timeNano": float64(1), "attributes": map[string]any{
		"exception.type": "java.net.SocketTimeoutException", "exception.message": bdExMsg,
		"exception.stacktrace": "java.net.SocketTimeoutException: Read timed out\n\tat com.example.checkout.PaymentsClient.charge(PaymentsClient.java:88)\n\tat com.example.checkout.CheckoutService.pay(CheckoutService.java:142)"}}}
	slow := bdSpan("b000000000000003", root.SpanID, "checkout", "CheckoutService.reserve", "internal", 600_000, 640_000)
	out := []chstore.SpanRow{root, cl, slow}
	for i := 0; i < 600; i++ { // N+1: aynı ebeveyn, aynı ad
		sp := bdSpan(fmt.Sprintf("b1%014d", i), slow.SpanID, "offers-api", "SELECT offers_by_customer", "client", 600_000+int64(i)*1000, 700+int64(i%7)*10)
		sp.DBSystem = "postgresql"
		out = append(out, sp)
	}
	for i := 0; i < 180; i++ { // ayrık adlar: tek satıra inmez
		out = append(out, bdSpan(fmt.Sprintf("b2%014d", i), root.SpanID, "orders-api", fmt.Sprintf("OrdersRepository.load%03d", i), "internal", 1_300_000+int64(i)*500, 400+int64(i)))
	}
	return out
}

func bdLogs() []*logstore.LogRecord {
	var out []*logstore.LogRecord
	for i := 0; i < 240; i++ {
		sev, txt := uint8(9), "INFO"
		if i%6 == 0 {
			sev, txt = 17, "ERROR"
		}
		// ayrık desenler (imza sayıları maskeler: ad harfle ayrışır)
		step := string([]byte{byte('a' + i%26), byte('a' + (i/26)%26), 'k'})
		body := fmt.Sprintf("checkout step %s customer=4471 basket=%d ", step, i*3) + strings.Repeat("payload-fragment ", 60)
		out = append(out, tlRec(i, sev, txt, "checkout", "checkout-0", "b000000000000002", body, map[string]string{"requestId": "req-4471"}))
	}
	return out
}

// bdParts — üretim montajının saf yarısı (buildTraceExplainInputNear'ın okuma
// SONRASI): ölçekli span seçimi, event bloğu, ölçekli log seçimi.
func bdParts(all []chstore.SpanRow, logs []*logstore.LogRecord, scale int) (traceEvidenceParts, []traceLite, string) {
	chain := traceErrorChainOf(all)
	chain.BaseP50Ms, chain.BaseOK = 120, true
	crit := traceCriticalPathOf(all)
	spans := pickExplainSpans(all, scaleCap(traceExplainSpanCap, scale))
	compact := make([]traceLite, 0, len(spans))
	for _, sp := range spans {
		compact = append(compact, traceLiteOfScaled(sp, scale))
	}
	evd := buildTraceEventDigestLim(spans, traceEventLimitsFor(scale))
	critHead, _ := traceCriticalHead(crit)
	p := traceEvidenceParts{ID: bdTraceID, TotalSpans: len(all), Scale: scale, ChainBlock: chain.Block(traceChainException{}) + "\n\n",
		CritHead: critHead, Spans: spans, Keep: traceBudgetKeep(all, chain, crit), Events: evd.Block(),
		EventsBase: func() string { return buildTraceEventDigestLim(spans, traceEventLimitsFor(1)).Block() }}
	if len(logs) > 0 {
		header := traceLogsHeader(len(logs), 0, 0, nil, nil)
		p.Reselect = func(lim traceLogLimits) traceLogSelection { return selectTraceLogs(logs, nil, lim, header) }
		p.Logs = p.Reselect(traceLogLimits{Entries: scaleCap(traceExplainLogLines, scale), BodyBytes: scaleCap(traceExplainLogBodyBytes, scale),
			StackFirst: scaleCap(traceExplainLogStackFirst, scale), StackRest: scaleCap(traceExplainLogStackRest, scale),
			Budget: scaleCap(traceExplainLogsBlockBytes, scale)}).Block
	}
	payload, _ := json.Marshal(compact)
	return p, compact, string(payload)
}

func TestTraceEvidenceBudgetLargeTrace(t *testing.T) {
	all := bdLargeTrace()
	p, compact, payload := bdParts(all, bdLogs(), bdScale)
	before := traceEvidenceUser(p, len(compact), payload, p.Events+p.Logs)
	if len(before) < 4*traceExplainEvidenceBudgetBytes {
		t.Fatalf("fikstür yeterince büyük değil: %d B", len(before))
	}
	fit, cut := fitTraceEvidence(p, before, traceExplainEvidenceBudgetBytes)
	if !cut {
		t.Fatal("bütçeyi aşan kanıt sığdırılmalı")
	}
	if len(fit.User) > traceExplainEvidenceBudgetBytes {
		t.Fatalf("sığdırılmış kanıt %d B > bütçe %d B", len(fit.User), traceExplainEvidenceBudgetBytes)
	}
	// Kararın dayandığı olgular AYNEN: zincir (24 sa p50 kıyası içinde), kritik yol.
	if !strings.HasPrefix(fit.User, p.ChainBlock+p.CritHead) {
		t.Fatal("HATA ZİNCİRİ + KRİTİK YOL kanıtın başında aynen kalmalı")
	}
	for _, must := range []string{
		"HATA ZİNCİRİ", "[hata kaynağı] checkout · CLIENT · POST payments-api.example.test", "(24 sa p50 120 ms, ×4.2)",
		"[kök] checkout · SERVER · POST /api/checkout · HTTP 504", "KRİTİK YOL", "En büyük pay:",
		bdExMsg,                         // exception mesajı kesilmedi
		`"id":"b000000000000001"`,       // kök
		`"id":"b000000000000002"`,       // zincirin kaynağı
		`"id":"b000000000000003"`,       // en yavaş iç adım (kritik yol)
		`"same":"×`, "aynı kardeş span", // yinelenen kardeşler tek satır
		"GÖSTERİLMEYEN (sayımı yalnız bu", // loglar: kesim kendi satırında
		"KANIT BÜTÇESİ: bu trace'in kanıtı 24 KB sınırına sığdırıldı",
		"gerekiyorsa kanıtın kısaltıldığını cevapta söyle",
		fmt.Sprintf("(trace'in tamamı %d span;", len(all)),
	} {
		if !strings.Contains(fit.User, must) {
			t.Errorf("sığdırılmış kanıt %q taşımıyor", must)
		}
	}
	// Dış bekleme / trace kimliği ayrıştırıcıları aynı çalışır.
	if m := traceIDInEvidenceRE.FindStringSubmatch(fit.User); m == nil || m[1] != bdTraceID {
		t.Errorf("trace kimliği satırı bozuldu: %v", m)
	}
	// Span listesi geçerli JSON, kronolojik, tek satıra inen kardeş grubu bir kez.
	var lite []traceLite
	if err := json.Unmarshal([]byte(fit.Payload), &lite); err != nil || len(lite) != len(fit.Compact) || len(lite) == 0 {
		t.Fatalf("span listesi: %v (%d / %d)", err, len(lite), len(fit.Compact))
	}
	same := 0
	for _, l := range lite {
		if l.Same != "" {
			same++
			if l.Name != "SELECT offers_by_customer" {
				t.Errorf("tek satıra inen yanlış span: %+v", l)
			}
		}
	}
	if same != 1 {
		t.Errorf("yinelenen kardeş grubu tek satır olmalı: %d", same)
	}
	if fit.Sel == nil || fit.Sel.Shown == 0 || fit.Sel.Omitted == 0 {
		t.Errorf("loglar yeniden seçilmeli (gösterilen ve gösterilmeyen sayımıyla): %+v", fit.Sel)
	}
	if !strings.HasSuffix(fit.User, fit.Tail) {
		t.Error("kuyruk (event + log + not) kanıtın sonunda bütün kalmalı (çekmece kırpması onu arar)")
	}
}

// Küçük trace: bütçe devreye girmez; kanıt v0.10.2505 öncesi montajla bayt bayt aynı.
func TestTraceEvidenceBudgetSmallTraceUntouched(t *testing.T) {
	for _, scale := range []int{1, bdScale} {
		all := tidyTimeoutTrace()
		p, compact, payload := bdParts(all, bdLogs()[:6], scale)
		tail := p.Events + p.Logs
		user := traceEvidenceUser(p, len(compact), payload, tail)
		if old := p.ChainBlock + p.CritHead + traceExplainUser(bdTraceID, len(compact), len(all), payload, tail); user != old {
			t.Fatalf("ölçek %d: montaj değişti", scale)
		}
		if fit, cut := fitTraceEvidence(p, user, traceExplainEvidenceBudgetBytes); cut || fit.User != "" {
			t.Fatalf("ölçek %d: %d B'lık küçük kanıta dokunuldu", scale, len(user))
		}
		if strings.Contains(user, "KANIT BÜTÇESİ") || strings.Contains(user, `"same"`) {
			t.Fatalf("ölçek %d: küçük kanıtta bütçe izi var", scale)
		}
	}
	// Bütçe sınırı: tam sınırdaki kanıt da aynen.
	if _, cut := fitTraceEvidence(traceEvidenceParts{}, strings.Repeat("a", traceExplainEvidenceBudgetBytes), traceExplainEvidenceBudgetBytes); cut {
		t.Fatal("bütçeye eşit kanıt kesilmemeli")
	}
}

// Korunan span'ler pay ne kadar dar olursa olsun yazılır; kalanlar en yavaştan.
func TestFitTraceSpansPriority(t *testing.T) {
	all := bdLargeTrace()
	chain, crit := traceErrorChainOf(all), traceCriticalPathOf(all)
	compact, collapsed := fitTraceSpans(all, nil, traceBudgetKeep(all, chain, crit), 1, 600)
	// 600 aynı kardeşten biri kritik yolun yaprağı (korunur, kendi satırı);
	// kalan 599'un 598'i en yavaşlarının satırına iner.
	if collapsed != 598 {
		t.Errorf("599 aynı kardeşten 598'i tek satıra inmeli: %d", collapsed)
	}
	ids := map[string]bool{}
	for _, l := range compact {
		ids[l.SpanID] = true
	}
	for _, id := range []string{"b000000000000001", "b000000000000002", "b000000000000003"} {
		if !ids[id] {
			t.Errorf("korunan span %s düştü", id)
		}
	}
	if len(compact) >= 20 {
		t.Errorf("dar payda liste kısa kalmalı: %d span", len(compact))
	}
	// Geniş payda her ayrık span yazılır, kardeş grubu yine tek satır.
	wide, _ := fitTraceSpans(all, nil, traceBudgetKeep(all, chain, crit), 1, 1<<20)
	if len(wide) != 3+2+180 {
		t.Errorf("geniş pay: %d span (beklenen 185)", len(wide))
	}
	for i := 1; i < len(wide); i++ { // girdinin (kronolojik) sırası korunur
		if wide[i].SpanID == "b000000000000001" {
			t.Errorf("kök %d. sırada; sıra bozuldu", i)
		}
	}
}
