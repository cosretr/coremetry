package chstore

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestTraceLimitsFrom(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if l := traceLimitsFrom(env(nil)); l.FullMax != TraceFullReadMax || l.N != TracePartialFirstN {
		t.Fatalf("ayarsız: %+v", l)
	}
	if l := traceLimitsFrom(env(map[string]string{"COREMETRY_TRACE_FULL_MAX": "10", "COREMETRY_TRACE_PARTIAL_N": "5"})); l.FullMax != 10 || l.N != 5 {
		t.Fatalf("yerel: %+v", l)
	}
	for _, bad := range []string{"0", "-1", "abc", "50001", "1e3"} {
		if l := traceLimitsFrom(env(map[string]string{"COREMETRY_TRACE_FULL_MAX": bad, "COREMETRY_TRACE_PARTIAL_N": bad})); l.FullMax != TraceFullReadMax || l.N != TracePartialFirstN {
			t.Errorf("%q geçersiz sayılmalı: %+v", bad, l)
		}
	}
	if l := traceLimitsFrom(env(map[string]string{"COREMETRY_TRACE_PARTIAL_N": "5001"})); l.N != TracePartialFirstN {
		t.Error("N yalnız aşağı çekilebilir")
	}
	// Ayarsız süreçte (testler) sabitler yürürlükte: sorgu metni bayt aynı.
	if traceLim.FullMax != TraceFullReadMax || traceLim.N != TracePartialFirstN {
		t.Fatal("test süreci sabitlerle koşmalı")
	}
}

func TestTraceCursorParse(t *testing.T) {
	for _, s := range []string{"f:1764835200000000000", "a:1764835200000000000:07c23c", "b:5:abcdef0123456789"} {
		c, err := ParseTraceCursor(s)
		if err != nil || c.String() != s {
			t.Errorf("%q → %+v %v", s, c, err)
		}
	}
	if c, _ := ParseTraceCursor("A:5:ABCD"); c.Mode != 0 {
		t.Error("kip küçük harf")
	}
	for _, bad := range []string{"", "x:1", "a:1", "b:1:zz", "f:0", "f:-1", "a:1:" + strings.Repeat("a", 65), "f:1:ab' OR 1=1"} {
		if _, err := ParseTraceCursor(bad); err == nil {
			t.Errorf("%q reddedilmeli", bad)
		}
	}
	if c, _ := ParseTraceCursor("f:7:abc"); c.SpanID != "" || c.String() != "f:7" {
		t.Errorf("f kipi span taşımaz: %+v", c)
	}
}

func TestFinishTracePage(t *testing.T) {
	pg := &TracePage{From: 5001, To: 10000, StartNs: 100, EndNs: 200, firstID: "aa", lastID: "bb"}
	out := finishTracePage(pg, 842617, 5000)
	if out.Prev != "b:100:aa" || out.Next != "a:200:bb" {
		t.Fatalf("imleçler %+v", out)
	}
	if out := finishTracePage(&TracePage{From: 1, To: 5000, firstID: "a", lastID: "b", EndNs: 9}, 5000, 5000); out.Prev != "" || out.Next != "" {
		t.Errorf("ilk ve son dilim: %+v", out)
	}
	// Toplam bilinmiyor: dilim doluysa sonraki var.
	if out := finishTracePage(&TracePage{From: 1, To: 5000, firstID: "a", lastID: "b", EndNs: 9}, 0, 5000); out.Next == "" {
		t.Error("toplam yokken dolu dilim → sonraki")
	}
	if finishTracePage(nil, 1, 1) != nil {
		t.Error("nil")
	}
}

func TestOrderPageAndArgs(t *testing.T) {
	desc := []partialCand{cand("c", "", 3, false), cand("b", "", 2, false), cand("a", "", 1, false)}
	got := orderPage(TraceCursorBefore, desc)
	if got[0].SpanID != "a" || got[2].SpanID != "c" {
		t.Fatalf("önce kipi artan sıraya: %+v", got)
	}
	if orderPage(TraceCursorAfter, desc)[0].SpanID != "c" {
		t.Error("diğer kipler dokunulmaz")
	}
	lo, hi := time.Unix(100, 0), time.Unix(200, 0)
	at := chDateTime64Arg(time.Unix(150, 0))
	a := pageArgs("t", lo, hi, TraceCursor{Mode: TraceCursorAfter, TimeNs: time.Unix(150, 0).UnixNano(), SpanID: "x"})
	if len(a) != 5 || a[1] != at || a[3] != at || a[4] != "x" || a[2] != chDateTime64Arg(hi) {
		t.Errorf("after argümanları %v", a)
	}
	b := pageArgs("t", lo, hi, TraceCursor{Mode: TraceCursorBefore, TimeNs: time.Unix(150, 0).UnixNano(), SpanID: "x"})
	if len(b) != 5 || b[1] != chDateTime64Arg(lo) || b[2] != at || b[3] != at {
		t.Errorf("before argümanları %v", b)
	}
	f := pageArgs("t", lo, hi, TraceCursor{Mode: TraceCursorFrom, TimeNs: 1})
	if len(f) != 3 || f[1] != chDateTime64Arg(lo) {
		t.Errorf("pencere öncesi f imleci alt sınıra çekilir: %v", f)
	}
}

func TestTraceTimelineBucketNs(t *testing.T) {
	cases := map[time.Duration]time.Duration{
		7078 * time.Second:      30 * time.Second, // 236 kova
		2 * time.Second:         10 * time.Millisecond,
		0:                       time.Millisecond,
		30 * 24 * time.Hour * 3: 2 * time.Hour * 6, // en büyük adımın ötesi: katına yuvarlanır
	}
	for d, want := range cases {
		got := time.Duration(TraceTimelineBucketNs(int64(d)))
		if d < 2*time.Hour*240 && got != want {
			t.Errorf("%s → %s, beklenen %s", d, got, want)
		}
		if int64(d)/int64(got) >= traceTimelineMaxBuckets {
			t.Errorf("%s: kova sayısı tavanı aştı", d)
		}
	}
	for d := 300 * time.Millisecond; d < 48*time.Hour; d = d * 13 / 10 {
		n := int64(d) / TraceTimelineBucketNs(int64(d))
		if n >= traceTimelineMaxBuckets || n < 90 {
			t.Errorf("%s: %d kova (hedef ~96–240)", d, n)
		}
	}
	dense := denseTimeline(1000, 1250, 100, map[int64][2]uint64{0: {3, 1}, 2: {5, 0}})
	if len(dense) != 3 || dense[0].Spans != 3 || dense[1].Spans != 0 || dense[2].StartNs != 1200 {
		t.Errorf("seyrek → yoğun %+v", dense)
	}
}

func TestSortTraceSteps(t *testing.T) {
	in := []TraceStep{{Service: "b", Name: "x", TotalNs: 5}, {Service: "a", Name: "y", TotalNs: 5}, {Service: "a", Name: "z", TotalNs: 9}, {Service: "c", TotalNs: 1}}
	out := sortTraceSteps(in, 3)
	if len(out) != 3 || out[0].Name != "z" || out[1].Service != "a" || out[2].Service != "b" {
		t.Errorf("%+v", out)
	}
}

// Sorgu pinleri: her nav sorgusu LIMIT + max_execution_time + açık UTC zaman
// sınırı + bellek ayarı; dar okumalarda geniş kolon yok; alt sorgu yok.
func TestTraceNavSQLPins(t *testing.T) {
	s := &Store{}
	src := s.spansSource()
	all := map[string]string{
		"page_f": tracePageNarrowSQL(src, 'f'), "page_a": tracePageNarrowSQL(src, 'a'), "page_b": tracePageNarrowSQL(src, 'b'),
		"extra": tracePageExtraSQL(src), "wide": tracePageWideSQL(src), "rank": tracePageRankSQL(src),
		"timeline": s.traceTimelineSQL(), "steps": s.traceStepsSQL(),
		"samples_slow": s.traceStepSamplesSQL(false), "samples_err": s.traceStepSamplesSQL(true),
	}
	for name, q := range all {
		for _, want := range []string{"trace_id = ?", "time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')", "LIMIT ", "max_execution_time = ", "max_memory_usage = "} {
			if !strings.Contains(q, want) {
				t.Errorf("%s %q taşımalı:\n%s", name, want, q)
			}
		}
		if strings.Contains(q, "IN (SELECT") || strings.Contains(q, "JOIN (SELECT") || strings.Contains(q, "toStartOfInterval") {
			t.Errorf("%s alt sorgu / toStartOfInterval taşımamalı", name)
		}
		if name != "wide" {
			for _, wide := range []string{"attr_keys", "attr_values", "res_keys", "res_values", "events", "db_statement", "status_msg"} {
				if strings.Contains(q, wide) {
					t.Errorf("%s geniş kolon %q okumamalı", name, wide)
				}
			}
		}
	}
	if !strings.Contains(all["page_a"], "(time > toDateTime64(?, 9, 'UTC') OR span_id > ?)") || !strings.Contains(all["page_b"], "ORDER BY time DESC, span_id DESC") {
		t.Error("imleç sırası (zaman, span_id)")
	}
	if !strings.Contains(all["steps"], "group_by_overflow_mode = 'any'") || !strings.Contains(all["steps"], "LIMIT 100\n") {
		t.Error("grup tavanı")
	}
}

// v0.10.2551 — başlığın servis sayısı: kova kümelerinin birleşimi + tavan.
func TestMergeTimelineServices(t *testing.T) {
	if n, c := mergeTimelineServices([][]string{{"a", "b"}, {"b", "c"}, nil}); n != 3 || c {
		t.Errorf("birleşim %d %v", n, c)
	}
	full := make([]string, traceTimelineSvcPerBucket)
	for i := range full {
		full[i] = fmt.Sprint("s", i)
	}
	if n, c := mergeTimelineServices([][]string{full}); n != traceTimelineSvcPerBucket || !c {
		t.Errorf("kova tavanı → alt sınır: %d %v", n, c)
	}
	many := make([][]string, 20)
	for i := range many {
		many[i] = make([]string, 40)
		for j := range many[i] {
			many[i][j] = fmt.Sprint(i, "-", j)
		}
	}
	if n, c := mergeTimelineServices(many); n != traceTimelineSvcMax || !c {
		t.Errorf("birleşim tavanı: %d %v", n, c)
	}
	if !strings.Contains((&Store{}).traceTimelineSQL(), "groupUniqArray(64)(service_name)") {
		t.Error("şerit sorgusu kova başına sınırlı servis kümesi")
	}
}
