package api

// 2026-12-17 (prod dışa aktarımı): model cevap yazmayınca kullanıcı sekiz araç
// adı ve ham JSON gördü. Satır artık "neye bakıldı — ne çıktı" der; hiçbir
// sonuç biçiminde ham JSON metne girmez.

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSummarizeStep(t *testing.T) {
	for _, c := range []struct {
		name, tool, args, content string
		isErr                     bool
		want                      string
		kind                      stepOutcomeKind
	}{
		{"trace araması boş", "find_traces", `{"pod":"orders-batch-x1","range_s":10800}`, `{"applied":{"pod":"orders-batch-x1"},"count":0,"has_more":false,"page_url":"/traces?x"}`, false,
			"Trace araması (`orders-batch-x1`, son 3 saat) — kayıt yok", stepOutcomeEmpty},
		{"log araması devamı var", "search_logs", `{"service":"orders-api","words":"timeout"}`, `{"count":50,"has_more":true,"logs":[]}`, false,
			"Log araması (`orders-api`, `timeout`) — en az 50 kayıt", stepOutcomeData},
		{"ad çözümü", "resolve_entity", `{"query":"orders"}`, `{"candidates":[{"kind":"service","name":"orders-api"},{"kind":"service","name":"orders-api"},{"kind":"service","name":"orders-batch"}]}`, false,
			"Ad çözümü (`orders`) — en yakın ad: `orders-api`, `orders-batch`", stepOutcomeData},
		{"iş kodu yok", "resolve_business_code", `{"code":"WITHDRAW_X"}`, `{"ambiguous":false,"candidates":[],"hint":"bunu söyle, aynı adı başka araçta deneme"}`, false,
			"İş kodu çözümü (`WITHDRAW_X`) — eşleşen ad yok", stepOutcomeEmpty},
		{"bulunamadı", "get_service_health", `{"service":"orders"}`, `{"found":false,"service":"orders","candidates":["orders-api"]}`, false,
			"Servis sağlığı (`orders`) — bulunamadı", stepOutcomeEmpty},
		{"ölçümler", "endpoint_metrics", `{"service":"orders-api"}`, `{"p50_ms":18,"p95_ms":140.4,"p99_ms":1830.2,"error_rate_pct":0.25}`, false,
			"Endpoint metrikleri (`orders-api`) — p50 18 ms, p95 140 ms, p99 1830 ms, hata oranı %0,25", stepOutcomeData},
		{"iki dönem", "compare_periods", `{}`, `{"problem":{"requests":183,"p99_ms":431},"reference":{"requests":576,"p99_ms":340},"operations":[{}]}`, false,
			"Dönem kıyası — 183 çağrı (kıyas 576), p99 431 ms (kıyas 340)", stepOutcomeData},
		{"dönemi belirsiz sayı yazılmaz", "compare_periods", `{}`, `{"a":{"p99_ms":431},"b":{"p99_ms":340}}`, false, "Dönem kıyası — veri okundu", stepOutcomeData},
		{"sağlık raporu", "get_service_health", `{}`, `{"found":true,"summary":{"errorRate":0.2},"open_problems":2}`, false, "Servis sağlığı — 2 açık problem", stepOutcomeData},
		{"tek satırlı tablo", "endpoint_metrics", `{}`, `{"rows":[{"route":"/x","p95_ms":12.5,"err5xx_pct":1.5}]}`, false, "Endpoint metrikleri — p95 12,50 ms, 5xx %1,50", stepOutcomeData},
		{"servis sessiz", "service_health", `{}`, `{"telemetry":"none","returned":0,"evidence":""}`, false, "Servis sağlığı — bu pencerede telemetri yok", stepOutcomeEmpty},
		{"tek dizi", "list_pods", `{}`, `{"pods":[{},{}],"warnings":["x"]}`, false, "Pod listesi — 2 kayıt", stepOutcomeData},
		{"zaman aşımı", "query_logs", `{}`, `{"error":"timeout","retryable":true,"hint":"…"}`, true, "Log araması — zaman aşımına uğradı", stepOutcomeError},
		{"kaynak düştü", "search_logs", `{}`, `{"source":{"source":"logs","state":"timeout"},"count":0}`, false, "Log araması — kaynak okunamadı", stepOutcomeError},
		{"kaynaklardan biri düştü", "search_logs", `{}`, `{"sources":[{"source":"a","state":"ok"},{"source":"b","state":"timeout"}],"count":0}`, false,
			"Log araması — kayıt yok; bir kaynak okunamadı", stepOutcomeError},
		{"kırpılmış önizleme", "query_traces", ``, `{"rows":[{"id":"a1`, false, "Trace araması — veri okundu", stepOutcomeData},
		{"bilinmeyen araç, düz metin", "ext__foo", `{}`, "satır 1\nsatır `2`", false, "`ext__foo` — veri okundu", stepOutcomeData},
		{"null", "list_deploys", `{}`, `null`, false, "Deploy listesi — kayıt yok", stepOutcomeEmpty},
	} {
		s := summarizeStep(c.tool, json.RawMessage(c.args), c.content, c.isErr)
		got := s.Title
		if s.Scope != "" {
			got += " (" + s.Scope + ")"
		}
		if got += " — " + s.Outcome; got != c.want || s.Kind != c.kind {
			t.Errorf("%s:\n got %q (%d)\nwant %q (%d)", c.name, got, s.Kind, c.want, c.kind)
		}
	}
}

// Kaynak kod okuması özete yalnız referansla girer (kod metni yazılmaz).
func TestSummarizeLoopStepKeepsCodeOut(t *testing.T) {
	s := summarizeLoopStep("read_source_code", json.RawMessage(`{"service":"orders-api"}`), "secretLine()", "Orders.java:42", false)
	if strings.Contains(s.Outcome, "secretLine") || !strings.Contains(s.Outcome, "Orders.java:42") {
		t.Fatalf("%q", s.Outcome)
	}
}

// Bütçe bitince kullanıcı düz bir kısmi cevap görür: iç metin, ham araç
// çıktısı, iç araç adı, madde işareti ve kalın yazı yok.
func TestStepSummaryTextIsPlain(t *testing.T) {
	steps := []toolStepLine{
		summarizeStep("get_service_health", json.RawMessage(`{"service":"orders-api"}`), `{"p95_ms":140}`, false),
		summarizeStep("query_metrics", nil, "Sorgu ÇALIŞTIRILMADI (kural vm): window=1h", false),
		summarizeStep("ext__foo", nil, `{"count":3}`, false),
		summarizeStep("list_pods", nil, `{"a":{"x":1}}`, false),
		{Title: "Log araması", Scope: "`x`", Outcome: "kayıt yok", Kind: stepOutcomeEmpty, Href: "/logs?a"},
		{Title: "Log araması", Scope: "`x`", Outcome: "kayıt yok", Kind: stepOutcomeEmpty, Href: "/logs?b"},
		{Title: "Trace araması", Outcome: "zaman aşımına uğradı", Kind: stepOutcomeError},
	}
	got := stepSummaryTextTR(steps, 8)
	want := " Okuyabildiklerim: Servis sağlığı (orders-api): p95 140 ms. Kayıt çıkmayanlar: [Log araması](/logs?b) (x). Okuyamadıklarım: Trace araması: zaman aşımına uğradı."
	if got != want {
		t.Fatalf("\n got %q\nwant %q", got, want)
	}
}

// Bütün aramalar boşsa baş cümle bunu söyler; ad çözümü sonucu değiştirmez.
func TestForEmptySaysWhenNothingFound(t *testing.T) {
	empty := toolStepLine{Tool: "find_traces", Title: "Trace araması", Outcome: "kayıt yok", Kind: stepOutcomeEmpty}
	name := toolStepLine{Tool: "resolve_entity", Title: "Ad çözümü", Outcome: "en yakın ad: `a`"}
	fail := toolStepLine{Tool: "search_logs", Title: "Log araması", Outcome: "zaman aşımına uğradı", Kind: stepOutcomeError}
	for _, c := range []struct {
		steps []toolStepLine
		head  string
	}{
		{[]toolStepLine{name, empty, empty}, chatEmptySummaryNoDataTR},
		{[]toolStepLine{name, empty, fail}, chatEmptySummaryHeadTR},
		{[]toolStepLine{name}, chatEmptySummaryHeadTR},
	} {
		d := &chatDeadlineDigest{steps: c.steps}
		if got := d.forEmpty(chatEmptyAnswerTR, chatEmptyAnswerTR); !strings.HasPrefix(got, c.head) || !strings.HasSuffix(got, chatEmptySummaryTailTR) {
			t.Errorf("%q", got)
		}
	}
}

// noteCall: satır tam sonuçtan; başka aracın bekleyen satırı kullanılmaz.
func TestDeadlineDigestUsesFullResult(t *testing.T) {
	d := &chatDeadlineDigest{}
	d.noteCall(summarizeStep("search_logs", json.RawMessage(`{"words":"x"}`), `{"total":3}`, false))
	d.note(map[string]any{"tool": "search_logs", "ok": true, "preview": `{"tot`, "href": "/logs"})
	d.noteCall(summarizeStep("search_logs", nil, `{"total":9}`, false))
	d.note(map[string]any{"tool": "find_traces", "ok": true, "preview": `{"count":0}`})
	d.note(map[string]any{"tool": "find_traces", "ok": true, "preview": `{"count":4}`})
	if len(d.steps) != 3 || d.steps[0].Outcome != "3 kayıt" || d.steps[0].Href != "/logs" || d.steps[1].Outcome != "kayıt yok" || d.steps[2].Outcome != "4 kayıt" {
		t.Fatalf("%+v", d.steps)
	}
}
