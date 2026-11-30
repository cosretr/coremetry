package api

import (
	"fmt"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/logstore"
)

// explain_trace_longlog_test.go — v0.10.2524 (operatör: "Bazı loglar daha
// uzun, çok satırlı olabiliyor"): kartın uzun log biçimi, künyenin toplam
// bütçesi ve modele giden baş + son kesimi. Yalnız uydurma adlar.

func TestTraceLogCardLong(t *testing.T) {
	many := make([]string, traceLogLongLines+50)
	for i := range many {
		many[i] = fmt.Sprintf("line %02d", i)
	}
	for _, c := range []struct{ name, in, want string }{
		{"CRLF ve CR", "a\r\nb\rc", "a\nb\nc"},
		{"sekme iki boşluk, satır sonu kırpılır, girinti kalır", "{\n\t\"code\": \"E1\"   \n}", "{\n  \"code\": \"E1\"\n}"},
		{"boş satır dizileri düşer", "Caused by: X\n\n\n   \nat y", "Caused by: X\nat y"},
		{"satır içi boşluk aynen", "a    b", "a    b"},
		{"satır tavanı", strings.Join(many, "\n"), strings.Join(many[:traceLogLongLines], "\n") + "…"},
	} {
		if got := traceLogCardLong(c.in); got != c.want {
			t.Errorf("%s: %q\nbeklenen %q", c.name, got, c.want)
		}
	}
	// rune tavanı: satır sınırında kesim
	var b strings.Builder
	for i := 0; i < 120; i++ { // 12 000 rune > tavan, satır sayısı tavanın altında
		b.WriteString(strings.Repeat("ş", 99) + "\n")
	}
	got := traceLogCardLong(b.String())
	if r := []rune(got); len(r) > traceLogLongRunes+1 || !strings.HasSuffix(got, strings.Repeat("ş", 99)+"…") {
		t.Fatalf("satır sınırı: %d rune, son %q", len(r), string(r[len(r)-5:]))
	}
	// tek uzun satır: kelime sınırında kesim
	got = traceLogCardLong(strings.Repeat("word ", 2000))
	if r := []rune(got); len(r) > traceLogLongRunes+1 || !strings.HasSuffix(got, "word…") {
		t.Fatalf("kelime sınırı: %d rune", len(r))
	}
}

func TestTraceEvLogIndexLongBudget(t *testing.T) {
	body := strings.TrimSuffix(strings.Repeat(strings.Repeat("x", 99)+"\n", 70), "\n") // 6999 bayt, 70 satır
	var refs []traceLogRef
	for i := 0; i < traceEvLogIndexMax; i++ {
		refs = append(refs, traceLogRef{ID: fmt.Sprintf("L%d", i+1), FirstTs: 1, Service: "svc", Level: "ERROR", Key: body})
	}
	idx := traceEvLogIndex(refs)
	long := 0
	for i, l := range idx {
		isLong := strings.Contains(l.Key, "\n")
		if isLong {
			long++
			if long != i+1 {
				t.Fatalf("uzun biçim sırayla verilmeli (satır %d)", i)
			}
		} else if n := len([]rune(l.Key)); n > traceEvLogKeyRunes+1 {
			t.Fatalf("düz satır %d rune", n)
		}
	}
	if want := traceEvLogLongBudg / len(body); long != want {
		t.Fatalf("uzun satır %d, beklenen %d (bütçe %d bayt)", long, want, traceEvLogLongBudg)
	}
}

func TestTraceLogHeadTail(t *testing.T) {
	if got := traceLogHeadTail("kısa gövde", 100); got != "kısa gövde" {
		t.Fatal(got)
	}
	s := "START " + strings.Repeat("alpha beta gamma ", 100) + "Caused by: SessionNotFound session_id=42 END"
	got := traceLogHeadTail(s, 600)
	if len(got) > 600 || !strings.HasPrefix(got, "START ") || !strings.HasSuffix(got, "session_id=42 END") || !strings.Contains(got, " … ") {
		t.Fatalf("baş + son (%d bayt): …%q", len(got), got[len(got)-40:])
	}
	head, tail, _ := strings.Cut(got, " … ")
	if len(head) < 2*len(tail)-60 || strings.HasSuffix(head, "alph") || strings.HasPrefix(tail, "eta") {
		t.Fatalf("oran / kelime sınırı: baş %d, son %d: %q | %q", len(head), len(tail), head[len(head)-10:], tail[:10])
	}
	// modele giden satır: ERROR gövdesi 4000 bayta dek AYNEN, ötesi baş + son; diğer seviye 1200; tek satır.
	lim := tlLimits(traceExplainLogsBlockBytes)
	lim.ErrBodyBytes = traceExplainLogErrBodyBytes
	line := func(sev uint8, text, body string) string {
		sel := selectTraceLogs([]*logstore.LogRecord{{Timestamp: 1, Severity: sev, SeverityText: text, ServiceName: "svc", Body: body}}, nil, lim, "H")
		return sel.Block[strings.Index(sel.Block, "| ")+2:]
	}
	mid := strings.Repeat("prefix text ", 300) + "\nActualErrorResponseBody: NOT_FOUND_CODE" // ~3640 bayt
	if l := line(17, "ERROR", mid); strings.Contains(l, " … ") || !strings.Contains(l, "ActualErrorResponseBody: NOT_FOUND_CODE") || strings.Count(l, "\n") > 0 {
		t.Fatalf("ERROR 4000 altı aynen: %q", l[len(l)-60:])
	}
	big := strings.Repeat("prefix text ", 900) + "\nActualErrorResponseBody: NOT_FOUND_CODE"
	if l := line(17, "ERROR", big); !strings.Contains(l, " … ") || !strings.HasSuffix(strings.TrimSpace(l), "NOT_FOUND_CODE") || len(l) > traceExplainLogErrBodyBytes+16 {
		t.Fatalf("ERROR baş + son (%d bayt)", len(l))
	}
	if l := line(9, "INFO", mid); !strings.Contains(l, " … ") || len(l) > traceExplainLogBodyBytes+16 || !strings.HasSuffix(strings.TrimSpace(l), "NOT_FOUND_CODE") {
		t.Fatalf("INFO 1200 baş + son (%d bayt)", len(l))
	}
}

// Uzun satırlar ötekileri bugünden fazla aç bırakmaz: blok 24 000 → 48 000
// bayt, satır payı ERROR 600 → 4000, diğer 600 → 1200. Ölçüm: 5 uzun ERROR +
// 25 uzun WARN kaydında eski ve yeni tavanlarla gösterilen satır sayısı.
func TestTraceLogLongFirstRowStarvation(t *testing.T) {
	var logs []*logstore.LogRecord
	for i := 0; i < 30; i++ {
		sev, txt, n := uint8(13), "WARN", 2000
		if i < 5 {
			sev, txt, n = 17, "ERROR", 6000
		}
		logs = append(logs, &logstore.LogRecord{Timestamp: int64(10 + i), Severity: sev, SeverityText: txt, ServiceName: fmt.Sprintf("svc-%c", 'a'+i%5),
			Body: fmt.Sprintf("%s %s %s", txt, strings.Repeat(string(rune('a'+i%26)), 3+i), strings.Repeat("payload ", n/8))})
	}
	old := traceLogLimits{Entries: 30, BodyBytes: 600, StackFirst: 1500, StackRest: 900, Budget: 24000}
	cur := tlLimits(traceExplainLogsBlockBytes)
	cur.ErrBodyBytes = traceExplainLogErrBodyBytes
	o, n := selectTraceLogs(logs, nil, old, "H"), selectTraceLogs(logs, nil, cur, "H")
	t.Logf("gösterilen satır: eski %d (%d B), yeni %d (%d B)", o.Shown, len(o.Block), n.Shown, len(n.Block))
	if n.Shown < o.Shown || len(n.Block) > traceExplainLogsBlockBytes {
		t.Fatalf("aç kalma: eski %d, yeni %d satır; blok %d B", o.Shown, n.Shown, len(n.Block))
	}
}
