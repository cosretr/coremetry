package mcptools

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// Payı neredeyse değişmeyen değer artışı açıklamaz; yeni ve belirgin değer kalır.
func TestMeaningfulSpikeContributors(t *testing.T) {
	in := []SpikeContributor{
		{Rank: 1, Dim: "severity", Value: "INFO", SpikePct: 55.6, BasePct: 55.3, LiftPts: 0.2},
		{Rank: 2, Dim: "pod", Value: "pod-a", SpikePct: 40.6, BasePct: 39.3, LiftPts: 1.3},
		{Rank: 3, Dim: "pattern", Value: "x", SpikePct: 3, BasePct: 1, LiftPts: 2},
		{Rank: 4, Dim: "pattern", Value: "yeni", SpikePct: 1.2, LiftPts: 1.2, New: true},
		{Rank: 5, Dim: "service", Value: "orders-api", SpikePct: 62, BasePct: 20, LiftPts: 42},
		{Rank: 6, Dim: "service", Value: "stock-api", SpikePct: 20, BasePct: 19.2, LiftPts: 0.8},
	}
	out := meaningfulSpikeContributors(in)
	var got []string
	for i, c := range out {
		got = append(got, c.Value)
		if c.Rank != i+1 {
			t.Errorf("sıra %d: %+v", i+1, c)
		}
	}
	if s := strings.Join(got, ","); s != "yeni,orders-api" {
		t.Fatalf("kalanlar %q", s)
	}
	if out := meaningfulSpikeContributors(nil); out == nil || len(out) != 0 {
		t.Fatalf("boş liste nil olmamalı: %#v", out)
	}
}

func TestLogSpikeChatFields(t *testing.T) {
	st, req := spikeFixture()
	loc := time.FixedZone("Europe/Istanbul", 3*3600)
	req.ChatLoc = loc
	res, err := RunLogSpike(context.Background(), Deps{LogStore: st}, req)
	if err != nil || res.Spike == nil {
		t.Fatalf("err %v, %+v", err, res)
	}
	if want := st.spikeFrom.In(loc).Format("15:04"); !strings.Contains(res.Spike.LocalTime, want) || !strings.Contains(res.Spike.LocalTime, "Europe/Istanbul") {
		t.Fatalf("yerel saat %q, beklenen %s", res.Spike.LocalTime, want)
	}
	req.ChatLoc = nil // dış istemcinin gövdesi değişmez
	if res, _ = RunLogSpike(context.Background(), Deps{LogStore: st}, req); res.Spike.LocalTime != "" {
		t.Fatalf("işaretsiz çağrıda yerel saat: %q", res.Spike.LocalTime)
	}
}

// "bugün" soruldu: 24 saat değil, gece yarısından beri. Pencere asla büyümez.
func TestSpikeAskedWindow(t *testing.T) {
	ask := func(d time.Duration) context.Context {
		return WithChatQuestion(WithChatReads(context.Background()), ChatQuestion{Window: d})
	}
	for name, c := range map[string]struct {
		ctx    context.Context
		window string
		want   time.Duration
	}{
		"bugün, 24h yerine":   {ask(9*time.Hour + 30*time.Minute), "24h", 9*time.Hour + 30*time.Minute},
		"dar seçim büyümez":   {ask(9 * time.Hour), "1h", 0},
		"pencere söylenmedi":  {ask(0), "24h", 0},
		"dış istemci, aynen":  {context.Background(), "24h", 0},
		"pencere verilmemişs": {ask(9 * time.Hour), "", 0},
	} {
		if got := spikeAskedWindow(c.ctx, c.window); got != c.want {
			t.Errorf("%s: %v, beklenen %v", name, got, c.want)
		}
	}
}

func TestPatternsWindowGapNote(t *testing.T) {
	ctx := WithChatQuestion(WithChatReads(context.Background()), ChatQuestion{Window: 9 * time.Hour})
	if n := patternsWindowGapTR(ctx, 30*time.Minute); !strings.Contains(n, "30 dakika") || !strings.Contains(n, "9 saat") {
		t.Fatalf("not %q", n)
	}
	for _, c := range []context.Context{context.Background(), WithChatQuestion(WithChatReads(context.Background()), ChatQuestion{Window: 30 * time.Minute})} {
		if n := patternsWindowGapTR(c, 30*time.Minute); n != "" {
			t.Fatalf("gereksiz not %q", n)
		}
	}
}

// Dünle kıyas sorulduysa önceki pencere bir gün geridedir.
func TestFleetEndpointsYesterday(t *testing.T) {
	cur := []chstore.EndpointRow{epRow("b", "/worse", 8000, 640, 300)}
	prior := []chstore.EndpointRow{epRow("b", "/worse", 8000, 80, 300)}
	var qs []chstore.EndpointsQuery
	read := func(_ context.Context, q chstore.EndpointsQuery) ([]chstore.EndpointRow, error) {
		if qs = append(qs, q); len(qs) == 1 {
			return cur, nil
		}
		return prior, nil
	}
	ctx := WithChatQuestion(WithChatReads(context.Background()), ChatQuestion{EndpointShift: 24 * time.Hour})
	out, err := readFleetEndpoints(ctx, read, nil, getOperationHealthArgs{Sort: "worsened", RangeS: 3600})
	if err != nil || len(qs) != 2 {
		t.Fatalf("err %v, %d okuma", err, len(qs))
	}
	if d := qs[0].From.Sub(qs[1].From); d != 24*time.Hour || qs[0].To.Sub(qs[1].To) != 24*time.Hour {
		t.Fatalf("kayma %v", d)
	}
	if out["compared_to"] != "same_window_yesterday" || !strings.Contains(out["note"].(string), "dünün aynı saatleri") {
		t.Fatalf("taban adı: %v / %v", out["compared_to"], out["note"])
	}
	prior, qs = nil, nil
	out, _ = readFleetEndpoints(ctx, read, nil, getOperationHealthArgs{Sort: "worsened", RangeS: 3600})
	if n := out["note"].(string); !strings.Contains(n, "dünün aynı saatleri") || strings.Contains(n, "Önceki eşit") {
		t.Fatalf("boş taban notu %q", n)
	}
}

func TestLeastServices(t *testing.T) {
	rows := []chstore.ServiceSummary{
		{Name: "a", SpanCount: 100, ErrorRate: 3}, {Name: "b", SpanCount: 900, ErrorRate: 0},
		{Name: "c", SpanCount: 5000, ErrorRate: 0}, {Name: "d", SpanCount: 50, ErrorRate: 0.5},
	}
	got, zero := leastServices(rows, "error_rate", 3)
	if zero != 2 || len(got) != 3 || got[0].Name != "c" || got[1].Name != "b" || got[2].Name != "d" {
		t.Fatalf("sıra %+v, hatasız %d", got, zero)
	}
	if key, asc := sortHint("error_rate asc"); key != "error_rate" || !asc {
		t.Fatalf("%s %v", key, asc)
	}
	if key, asc := sortHint("p99_ms"); key != "p99_ms" || asc {
		t.Fatalf("%s %v", key, asc)
	}
}

func TestRunbookByName(t *testing.T) {
	books := []chstore.Runbook{
		{ID: "r1", Title: "Oracle havuzu doldu", Enabled: true, Description: "ledger-service bağlantı havuzu"},
		{ID: "r2", Title: "Ledger servisi yavaşladı", Enabled: true},
		{ID: "r3", Title: "Ledger servisi kapalı", Enabled: false},
	}
	for name, c := range map[string]struct{ service, question, want string }{
		"ad ve soru başlıkta":       {"ledger-service", "ledger-service yavaşladı, runbook var mı", "r2"},
		"konu başlıkta":             {"ledger-service", "oracle havuzu dolunca ne yapıyoruz", "r1"},
		"yalnız ortak sözcük":       {"stock-service", "stock-service runbook'u ne diyor", ""},
		"yalnız servis adı tutuyor": {"ledger-service", "runbook ne diyor", ""},
	} {
		got, ok := runbookByName(books, c.service, c.question)
		if ok != (c.want != "") || got.ID != c.want {
			t.Errorf("%s: %q, beklenen %q", name, got.ID, c.want)
		}
	}
}

func TestMergeScopedAttrs(t *testing.T) {
	got := mergeScopedAttrs([][]chstore.ServiceAttrRow{
		{{Key: "http.route", Scope: "span", Occurrences: 10}, {Key: "app.channel", Scope: "span", Occurrences: 4}},
		{{Key: "http.route", Scope: "span", Occurrences: 7}, {Key: "http.route", Scope: "resource", Occurrences: 1}},
	}, 2)
	if len(got) != 2 || got[0].Key != "http.route" || got[0].Occurrences != 17 || got[1].Key != "app.channel" {
		t.Fatalf("%+v", got)
	}
}

func TestTraceLogWindowNote(t *testing.T) {
	out := map[string]any{"rows": []slRow{}, "reasons": []string{"widen"}, "query": "trace_id='x'"}
	lo := time.Date(2026, 11, 1, 9, 55, 0, 0, time.UTC)
	stampTraceLogWindow(out, lo, lo.Add(10*time.Minute), 0, searchLogsPlan{TraceID: "x", Severity: qlSeverityAny}, false)
	r := strings.Join(out["reasons"].([]string), " ")
	if !strings.Contains(r, "trace'in kendi saatleri") || strings.Contains(r, "widen") || out["from_iso"] != "2026-11-01T09:55:00Z" {
		t.Fatalf("%v", out)
	}
}

// Süzgeçli ya da kısmi okumada "trace'e bağlı log yok" hükmü verilmez.
func TestTraceLogWindowVerdict(t *testing.T) {
	lo := time.Date(2026, 11, 1, 9, 55, 0, 0, time.UTC)
	plan := func(a cosreSearchLogsArgs) searchLogsPlan {
		a.TraceID = strings.Repeat("ab", 16)
		p, err := planSearchLogs(a)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	const none = "ona bağlı log satırı yok"
	for _, c := range []struct {
		name    string
		a       cosreSearchLogsArgs
		partial bool
		rows    int
		want    string
		verdict bool
	}{
		{"süzgeçsiz", cosreSearchLogsArgs{}, false, 0, none, true},
		{"seviye ve kelime", cosreSearchLogsArgs{Severity: "error", Words: "timeout"}, false, 0, "severity=error, words=timeout", false},
		{"hariç", cosreSearchLogsArgs{Exclude: "health"}, false, 0, "exclude=health", false},
		{"pod", cosreSearchLogsArgs{Pod: "orders-api-1"}, false, 0, "pod=orders-api-1", false},
		{"ip", cosreSearchLogsArgs{ClientIP: "10.20.4.15"}, false, 0, "client_ip=10.20.4.15", false},
		{"kısmi", cosreSearchLogsArgs{}, true, 0, "bilinmiyor", false},
		{"kısmi ve süzgeçli", cosreSearchLogsArgs{Words: "timeout"}, true, 0, "bilinmiyor", false},
	} {
		out := map[string]any{"reasons": []string{"widen"}}
		stampTraceLogWindow(out, lo, lo.Add(time.Minute), c.rows, plan(c.a), c.partial)
		r := strings.Join(out["reasons"].([]string), " ")
		if !strings.Contains(r, c.want) || strings.Contains(r, none) != c.verdict {
			t.Errorf("%s: %s", c.name, r)
		}
	}
}

// Mesajların hepsi iş reddiyse arıza değildir; tek teknik hata kararı düşürür.
func TestBusinessRejectNote(t *testing.T) {
	e := func(m ...string) (out []etErr) {
		for _, s := range m {
			out = append(out, etErr{Status: s})
		}
		return out
	}
	for name, c := range map[string]struct {
		errs  []etErr
		total int
		want  bool
	}{
		"bakiye yetersiz":          {e("insufficient funds"), 1, true},
		"istenen tutar":            {e("available balance below requested amount", "insufficient funds"), 2, true},
		"türkçe":                   {e("Yetersiz bakiye"), 1, true},
		"limit aşıldı":             {e("daily transfer limit exceeded"), 1, true},
		"kaynak limiti":            {e("memory limit exceeded"), 1, false},
		"istek limiti":             {e("rate limit exceeded"), 1, false},
		"yanında zaman aşımı":      {e("insufficient funds", "context deadline exceeded"), 2, false},
		"mesajsız ikinci hata":     {e("insufficient funds", ""), 2, false},
		"kök mesajsız":             {append(e("insufficient funds"), etErr{Service: "atm-api", Name: "Withdraw"}), 2, true},
		"görülmeyen hata var":      {e("insufficient funds"), 4, false},
		"hata yok":                 {nil, 0, false},
		"bakiye servisi kapalı":    {e("balance service unavailable: insufficient funds unknown"), 1, false},
		"5xx exception ile sarılı": {[]etErr{{Status: "insufficient funds", ExType: "java.net.SocketTimeoutException"}}, 1, false},
	} {
		if got := businessRejectNoteTR(c.errs, c.total, "atm-api", "Withdraw") != ""; got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
