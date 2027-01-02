package api

// qwen_round3_test.go — gerçek modelin (qwen3.8-flash) 2027-01-01 turunda
// yanlış yaptıkları: kıyas tabanı, "neden yavaş", araçsız ikinci cevap,
// servis dışı özne ve kısa cevap. Hepsi SAF işlevler; cümleye değil kurala pin.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

func r3Offered(string) bool { return true }

func TestCompareAskBaseline(t *testing.T) {
	now := time.Date(2027, 1, 6, 15, 0, 0, 0, time.UTC) // çarşamba
	for q, want := range map[string]string{
		"düne göre nasıl":                  "yesterday",
		"dune gore nasil":                  "yesterday",
		"checkout düne kıyasla yavaş mı":   "yesterday",
		"geçen haftaya göre hata arttı mı": "last_week",
		"önceki 6 saate göre arttı mı":     "previous",
		"deploydan öncesine göre nasıl":    "deploy",
		"evvelsi güne göre nasıl":          "shift_2880m",
		"3 saat öncesine göre nasıl":       "shift_180m",
		"checkout nasıl":                   "",
		"dün ne oldu":                      "",
		"neden yavaş":                      "",
	} {
		low := normalizeGuidedMsg(q)
		if got := compareAskBaseline(low, guidedTokens(low), now, time.UTC); got != want {
			t.Errorf("%q → %q, beklenen %q", q, got, want)
		}
	}
}

func TestCompareWindowS(t *testing.T) {
	for _, c := range []struct {
		base string
		in   int64
		want int64
	}{{"yesterday", 3600, 3600}, {"yesterday", 60, 300}, {"yesterday", 7 * 86400, 86400}, {"shift_180m", 86400, 10800}} {
		if got := compareWindowS(c.base, c.in); got != c.want {
			t.Errorf("%s/%d → %d, beklenen %d", c.base, c.in, got, c.want)
		}
	}
}

// Kıyas soruda: çağrıyı sunucu kurar; modelin yanlış tabanı ve penceresi ezilir.
func TestCompareIsReadByServer(t *testing.T) {
	tool, args, ok := subjectPrefetchPlan(subjectPrefetchIn{Question: "düne göre nasıl", PageService: "checkout", RangeS: 3600, Baseline: "yesterday", Offered: r3Offered})
	if !ok || tool != mcptools.LFCompareWindowsName || !strings.Contains(string(args), `"baseline":"yesterday"`) || !strings.Contains(string(args), `"range_s":3600`) {
		t.Fatalf("%s %s %v", tool, args, ok)
	}
	schema := map[string]any{"properties": map[string]any{"service": map[string]any{}, "baseline": map[string]any{}, "range_s": map[string]any{}}}
	got, _ := applyScreenContext(mcptools.LFCompareWindowsName, json.RawMessage(`{"service":"checkout","baseline":"last_week","range_s":86400}`), schema,
		toolScreenScope{CompareBaseline: "yesterday", RangeS: 3600}, time.Now())
	if !strings.Contains(string(got), `"baseline":"yesterday"`) || !strings.Contains(string(got), `"range_s":3600`) {
		t.Fatalf("modelin argümanı ezilmeli: %s", got)
	}
}

func TestCompareSummaryDirection(t *testing.T) {
	to := time.Date(2027, 1, 6, 15, 0, 0, 0, time.UTC)
	wins := []absWindow{{From: to.Add(-25 * time.Hour), To: to.Add(-24 * time.Hour)}, {From: to.Add(-time.Hour), To: to}}
	got := compareSummaryTR("checkout", wins, []aiRED{{Spans: 10, ErrorRate: 9.19, P99Ms: 1530, Rate: 2}, {Spans: 10, ErrorRate: 6.76, P99Ms: 1990, Rate: 2}}, time.UTC)
	for _, w := range []string{"%9,19 → %6,76 (azaldı)", "1,53 sn → 1,99 sn (arttı)", "hemen hemen aynı"} {
		if !strings.Contains(got, w) {
			t.Errorf("%q yok: %s", w, got)
		}
	}
	if compareSummaryTR("checkout", wins, []aiRED{{}, {Spans: 1}}, time.UTC) != "" {
		t.Error("boş pencerede yön yazılmaz")
	}
}

func r3Spans() []chstore.SpanRow {
	return []chstore.SpanRow{
		{TraceID: "t", SpanID: "a", ServiceName: "gateway", Name: "GET /pay", Kind: "server", StartTime: 0, EndTime: 1_000_000_000},
		{TraceID: "t", SpanID: "b", ParentSpanID: "a", ServiceName: "checkout", Name: "POST /charge", Kind: "server", StartTime: 50_000_000, EndTime: 950_000_000},
		{TraceID: "t", SpanID: "c", ParentSpanID: "b", ServiceName: "checkout", Name: "SELECT orders", Kind: "client", StartTime: 100_000_000, EndTime: 900_000_000},
	}
}

func TestServiceSubtreeStaysInService(t *testing.T) {
	entry, sub := serviceSubtree(r3Spans(), "checkout")
	if entry.SpanID != "b" || len(sub) != 2 {
		t.Fatalf("giriş %q, %d span", entry.SpanID, len(sub))
	}
	if _, sub := serviceSubtree(r3Spans(), "orders"); len(sub) != 0 {
		t.Fatal("serviste span yoksa boş")
	}
}

// Maliyet sınırı: bir liste + en çok iki trace + bir veritabanı özeti; okunamayan
// kaynak açıkça söylenir, hata yoğunlaşması neden diye sunulmaz.
func TestSlowEvidenceReadsAreBounded(t *testing.T) {
	var reads atomic.Int32
	list := []chstore.TraceRow{{TraceID: "t1", DurationMs: 1000}, {TraceID: "t2", DurationMs: 900}, {TraceID: "t3", DurationMs: 800}}
	prev := slowReadsSeam
	t.Cleanup(func() { slowReadsSeam = prev })
	slowReadsSeam = &slowReads{
		own:  func(context.Context, string, time.Time, time.Time) (string, error) { reads.Add(1); return "t9", nil },
		list: func(context.Context, chstore.TraceFilter) ([]chstore.TraceRow, error) { reads.Add(1); return list, nil },
		spans: func(_ context.Context, id string) ([]chstore.SpanRow, error) {
			reads.Add(1)
			if id == "t1" {
				return nil, errors.New("boom")
			}
			return r3Spans(), nil
		},
		db: func(context.Context, time.Time, time.Time, string) ([]chstore.SlowQueryRow, error) {
			reads.Add(1)
			return []chstore.SlowQueryRow{{DBQueryStat: chstore.DBQueryStat{Statement: "SELECT 1", Count: 1, P95Ms: 9000}}, {DBQueryStat: chstore.DBQueryStat{Statement: "SELECT * FROM orders", Count: 50, P95Ms: 700, AvgMs: 200}}}, nil
		},
	}
	to := time.Now()
	got := (&Server{}).slowServiceEvidence(context.Background(), func(string, any) {}, "checkout", "", to.Add(-time.Hour), to)
	if n := reads.Load(); n != slowReadsMax {
		t.Fatalf("%d okuma, tavan %d", n, slowReadsMax)
	}
	for _, w := range []string{"SELECT orders", "adımları okunamadı", "SELECT * FROM orders", "700 ms"} {
		if !strings.Contains(got, w) {
			t.Errorf("%q yok:\n%s", w, got)
		}
	}
}

func TestUnreadFallbackCall(t *testing.T) {
	for _, c := range []struct {
		q, svc, tool, arg string
	}{
		{"nasıl gidiyor", "checkout", mcptools.LFServiceHealthName, `"service":"checkout"`},
		{"hangi hatalar var", "checkout", mcptools.LFTopErrorsName, `"service":"checkout"`},
		{"deploy oldu mu", "checkout", mcptools.LFCompareWindowsName, `"baseline":"deploy"`},
		{"açık problem var mı", "checkout", mcptools.LFProblemsName, `"view":"open"`},
		{"neden yavaş peki", "checkout", mcptools.LFProblemsName, `"view":"root_cause"`},
		{"loglarda ne var", "checkout", "", ""},
		{"nasıl gidiyor", "", "", ""},
	} {
		tool, args, ok := unreadFallbackCall(subjectPrefetchIn{Question: c.q, PageService: c.svc, Offered: r3Offered}, ChatContext{})
		if ok != (c.tool != "") || tool != c.tool || !strings.Contains(string(args), c.arg) {
			t.Errorf("%q: %s %s", c.q, tool, args)
		}
	}
}

func TestMessagingFleetAsk(t *testing.T) {
	for q, want := range map[string]bool{"kuyruklarda sorun var mı": true, "kafka topic'lerinde hata var mı": true, "kuyruklar nasıl": true,
		"kuyruk alarmı nasıl kurarım": false, "stock.daily kuyruğunda hata var mı": false, "hata var mı": false} {
		if got := messagingFleetAsk(q); got != want {
			t.Errorf("%q → %v", q, got)
		}
		tool, _, _ := subjectPrefetchPlan(subjectPrefetchIn{Question: q, Offered: r3Offered})
		if (tool == messagingHealthTool) != want {
			t.Errorf("%q ön okuma %q", q, tool)
		}
		if want && !containsStr(rankChatSkills(skillSelectIn{Question: q}), mcptools.SkillTopology) {
			t.Errorf("%q: kuyruk araçları sunulmuyor", q)
		}
	}
}

func TestPlainHeadings(t *testing.T) {
	in := "## Özet\n**Hatalar:**\ncheckout **%9** hata verdi.\n```\n# yorum\n```"
	want := "Özet:\nHatalar:\ncheckout **%9** hata verdi.\n```\n# yorum\n```"
	if got := plainHeadings(in); got != want {
		t.Fatalf("%q", got)
	}
}

func TestSubjectKnownToUser(t *testing.T) {
	a := &answerSubject{svcs: []string{"checkout"}}
	say := func(s string) []copilot.ChatMessage { return []copilot.ChatMessage{{Role: "user", Text: s}} }
	if !a.known("checkout", say("nasıl")) || !a.known("", say("checkout nasıl")) {
		t.Error("sayfadaki ya da yazılan servis biliniyor sayılmalı")
	}
	if a.known("orders", say("bu nasıl")) || a.known("", say("checkout-web nasıl")) {
		t.Error("başka servis biliniyor sayılmaz")
	}
}

func TestReadValuesOf(t *testing.T) {
	got := readValuesOf(nil, `{"p95_ms":123.4,"err":6.76,"trace_id":"0123456789abcdef0123456789abcdef","zero":0,"text":"p99 1,44 sn"}`)
	j := strings.Join(got, "|")
	for _, w := range []string{"123.4", "6.76", "1,44 sn"} {
		if !strings.Contains(j, w) {
			t.Errorf("%q yok: %v", w, got)
		}
	}
	if strings.Contains(j, "0123456789") {
		t.Errorf("kimlik taşınmaz: %v", got)
	}
	var b strings.Builder
	for i := 1; i < 500; i++ {
		b.WriteString(" " + strings.Repeat("1", i%9+1) + "." + strings.Repeat("3", i%7+1))
	}
	if n := len(readValuesOf(got, b.String())); n > readValuesMax {
		t.Errorf("tavan aşıldı: %d", n)
	}
}

func TestNearService(t *testing.T) {
	cat := []string{"checkout-api", "orders-api", "orders-worker"}
	for in, want := range map[string]string{"checkout-api": "checkout-api", "Checkout_API": "checkout-api", "checkout api": "checkout-api", "chekout-api": "checkout-api", "orders": "orders", "xyz": "xyz"} {
		got, note := nearService(in, cat)
		if got != want || (got != in && !strings.EqualFold(got, in) && note == "") {
			t.Errorf("%q → %q (%q)", in, got, note)
		}
	}
	if _, note := nearService("orders", cat); !strings.Contains(note, "orders-worker") {
		t.Errorf("belirsiz adda adaylar söylenmeli: %q", note)
	}
}

// Servis dışı özne: araçtan okunur, devam sorusuna ve çipe taşınır.
func TestFocusCarry(t *testing.T) {
	first, last := "2027-01-01T10:00:00Z", "2027-01-02T08:30:00Z"
	for _, c := range []struct {
		name, tool, content, q, next, chip string
		args                               map[string]any
	}{
		{"kuyruk", mcptools.MessagingFlowName, "{}", "bu kuyrukta hata var mı", mcptools.MessagingFlowName, nsQueueErrors, map[string]any{"topic": "stock.daily"}},
		{"veritabanı", dbHealthToolName, "{}", "bu veritabanı neden yavaş", dbHealthToolName, nsDBQueries, map[string]any{"database": "postgresql://db1/orders"}},
		{"dış sistem", mcptools.LFDependenciesName, "{}", "bu dış sistem düzeldi mi", mcptools.LFDependenciesName, nsExternalTraces,
			map[string]any{"view": "outbound", "target": "api.partner.example", "service": "checkout"}},
		{"istisna", "get_exception_samples", `{"fingerprint":"fp1","ex_type":"java.net.SocketTimeoutException","service":"checkout","first_seen_iso":"` + first + `","last_seen_iso":"` + last + `"}`,
			"bu hata ne zamandan beri var", "get_exception_samples", nsExceptionWhere, map[string]any{"fingerprint": "fp1"}},
	} {
		ctx := noteFocus(ChatContext{}, c.tool, c.args, c.content, []string{"checkout"})
		if ctx.Focus == nil {
			t.Errorf("%s: özne taşınmadı", c.name)
			continue
		}
		if tool, _, ok := subjectPrefetchPlan(subjectPrefetchIn{Question: c.q, PageService: "checkout", Focus: ctx.Focus, Offered: r3Offered}); !ok || tool != c.next {
			t.Errorf("%s: devam sorusu %q", c.name, tool)
		}
		chips := nextStepChips(nextStepIn{Called: []string{mcptools.LFServiceHealthName}, Service: "checkout", Focus: ctx.Focus})
		if len(chips) == 0 || chips[0].Kind != c.chip || chips[0].Subject != ctx.Focus.Name {
			t.Errorf("%s: çip %+v", c.name, chips)
		}
		if !strings.Contains(chatStateLineTR(ctx, time.UTC), ctx.Focus.Name) {
			t.Errorf("%s: durum satırında yok", c.name)
		}
		if c.name == "istisna" && !strings.Contains(chatStateLineTR(ctx, time.UTC), "ilk görülme 01.01.2027 10:00, son görülme 02.01.2027 08:30") {
			t.Errorf("ilk/son görülme: %s", chatStateLineTR(ctx, time.UTC))
		}
	}
	if f := focusOf(mcptools.LFDependenciesName, map[string]any{"view": "outbound", "target": "orders", "service": "checkout"}, "", []string{"orders"}); f != nil {
		t.Error("katalogdaki servis dış sistem değildir")
	}
	if _, _, ok := subjectPrefetchPlan(subjectPrefetchIn{Question: "orders bu kuyruk nasıl", Service: "orders", Focus: &chatFocus{Kind: focusQueue, Name: "stock.daily"}, Offered: r3Offered}); ok {
		t.Error("soruda servis adı varsa taşınan özne okunmaz")
	}
}

func TestTraceErrorCarry(t *testing.T) {
	body := `{"evidence":{"chain":[{"service":"ledger","call":"POST /post","error":"timeout","failed":true}],"prevalence":{"kind":"error","windowMin":60,"calls":200,"errors":12}}}`
	got := traceErrorLineTR(mcptools.ExplainTraceName, body)
	if !strings.Contains(got, "ledger POST /post") || !strings.Contains(got, "200 çağrıda 12 hata") {
		t.Fatalf("%q", got)
	}
	c := withContextTrace(ChatContext{Trace: nsTrace, TraceErr: got}, strings.Repeat("a", 32))
	if c.TraceErr != "" {
		t.Error("başka trace'e geçince hata satırı düşmeli")
	}
}

func TestProblemLineNotes(t *testing.T) {
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	m := monitorResultTR(chstore.MonitorResult{Time: now.Add(-2 * time.Minute).UnixNano(), Status: "down", HTTPCode: 503}, now, nil)
	if !strings.Contains(m, "erişilemiyor (HTTP 503)") {
		t.Errorf("%q", m)
	}
	if got := problemOwnerTR(chstore.Problem{OwnerTeam: "odeme", TeamsVia: "checkout"}); !strings.Contains(got, "odeme") || !strings.Contains(got, "checkout") {
		t.Errorf("%q", got)
	}
	p := chstore.Problem{ID: "p1", Service: "checkout", RuleName: "erişim"}
	if out := renderProblemsEvidenceTR([]chstore.Problem{p}, "", "", now, problemsTotal{n: 1, known: true}, map[string]string{"p1": m}); !strings.Contains(out, m) {
		t.Errorf("satır eki yok: %s", out)
	}
}
