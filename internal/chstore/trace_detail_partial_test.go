package chstore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/servertiming"
)

func cand(id, parent string, t int64, isErr bool) partialCand {
	return partialCand{SpanID: id, ParentID: parent, TimeNs: t, Error: isErr}
}

// Saf seçim: kök + zamana göre ilk N + ilk N dışında hata tavanı; yineleme
// yok, sonuç zamana göre sıralı.
func TestSelectPartial(t *testing.T) {
	first := []partialCand{cand("c", "r", 30, false), cand("r", "", 10, false), cand("b", "r", 20, true), cand("b", "r", 20, true)}
	extra := []partialCand{
		cand("r", "", 10, false),   // ilk N'de: tekrar sayılmaz
		cand("e3", "r", 300, true), // sırasız gelir
		cand("e1", "r", 100, true),
		cand("e2", "r", 200, true),
		cand("r2", "", 150, false), // ikinci kök (kırık bağlam)
		cand("b", "r", 20, true),   // ilk N'deki hata
	}
	sel := selectPartial(first, extra, 3, 2, 1)
	ids := func(cs []partialCand) string {
		var b []string
		for _, c := range cs {
			b = append(b, c.SpanID)
		}
		return strings.Join(b, ",")
	}
	if got := ids(sel.First); got != "r,b,c" {
		t.Errorf("first = %s (zamana göre, tekil)", got)
	}
	if sel.CutoffNs != 30 {
		t.Errorf("cutoff = %d", sel.CutoffNs)
	}
	// hata tavanı 2: e1, e2 (e3 dışarıda); kök tavanı 1: r2.
	if got := ids(sel.Extra); got != "e1,r2,e2" {
		t.Errorf("extra = %s", got)
	}
	// N kesimi: ilk N'den fazlası düşer.
	if s2 := selectPartial(first, nil, 2, 5, 5); ids(s2.First) != "r,b" || s2.CutoffNs != 20 || len(s2.Extra) != 0 {
		t.Errorf("N=2: %+v", s2)
	}
	if s3 := selectPartial(nil, nil, 5, 5, 5); s3.CutoffNs != 0 || len(s3.First) != 0 {
		t.Errorf("boş: %+v", s3)
	}
}

func TestTraceNeedsPartialThreshold(t *testing.T) {
	if TraceNeedsPartial(TraceFullReadMax) {
		t.Error("tam tavan (50.000) kısmi DEĞİL — bugünkü davranış")
	}
	if !TraceNeedsPartial(TraceFullReadMax + 1) {
		t.Error("tavan üstü kısmi")
	}
	if !TraceNeedsPartial(813929) {
		t.Error("belirtideki trace kısmi")
	}
	if TracePartialFirstN != 5000 || TracePartialMaxErrors != 500 || TraceFullReadMax != 50000 {
		t.Error("sabitler değişti — gerekçeyi trace_detail_partial.go'da güncelle")
	}
}

func TestTracePartialReasonFor(t *testing.T) {
	cases := map[string]string{
		"code: 241, message: Memory limit (for query) exceeded":  TracePartialMemory,
		"code: 159, message: Timeout exceeded: elapsed 20001 ms": TracePartialTimeout,
		"read tcp: i/o timeout":                                  TracePartialTimeout,
		"code: 62, syntax error":                                 TracePartialReadFailed,
	}
	for msg, want := range cases {
		if got := tracePartialReasonFor(errors.New(msg)); got != want {
			t.Errorf("%q → %q, beklenen %q", msg, got, want)
		}
	}
	if tracePartialReasonLabel(TracePartialMemory) != "bellek" || tracePartialReasonLabel(TracePartialTimeout) != "zaman aşımı" || tracePartialReasonLabel(TracePartialReadFailed) != "diğer" {
		t.Error("log sınıfı")
	}
}

// fakeTraceReader — sahte okuyucu: çağrı sayıları + son pencere.
type fakeTraceReader struct {
	tot         TraceTotals
	totOK       bool
	full        []SpanRow
	fullErr     error
	part        []SpanRow
	partErr     error
	fullCalls   int
	partCalls   int
	partLo      time.Time
	totalsCalls int
}

func (f *fakeTraceReader) deps() traceReadDeps {
	return traceReadDeps{
		Totals: func(context.Context, string, time.Time, time.Time) (TraceTotals, bool) {
			f.totalsCalls++
			return f.tot, f.totOK
		},
		Full: func(context.Context, string, time.Time, time.Time, bool) ([]SpanRow, error) {
			f.fullCalls++
			return f.full, f.fullErr
		},
		Partial: func(_ context.Context, _ string, lo, _ time.Time) ([]SpanRow, *TracePage, error) {
			f.partCalls++
			f.partLo = lo
			return f.part, nil, f.partErr
		},
	}
}

func TestReadTraceWithDecision(t *testing.T) {
	ctx := context.Background()
	lo, hi := time.Unix(1000, 0), time.Unix(9000, 0)
	small := []SpanRow{{SpanID: "a"}}
	part := []SpanRow{{SpanID: "r"}, {SpanID: "e", StatusCode: "error"}}
	big := TraceTotals{Spans: 813929, Errors: 7, StartNs: 1, EndNs: 7_078_000_000_001, DurationMs: 7_078_000}

	t.Run("küçük trace: tam okuma, künye yok", func(t *testing.T) {
		f := &fakeTraceReader{tot: TraceTotals{Spans: 1}, totOK: true, full: small}
		r, err := readTraceWith(ctx, f.deps(), "t", lo, hi, true)
		if err != nil || r.Partial != nil || len(r.Spans) != 1 || f.partCalls != 0 {
			t.Fatalf("r=%+v err=%v part=%d", r, err, f.partCalls)
		}
	})
	t.Run("toplam > eşik: tam okuma HİÇ denenmez", func(t *testing.T) {
		f := &fakeTraceReader{tot: big, totOK: true, part: part}
		r, err := readTraceWith(ctx, f.deps(), "t", lo, hi, true)
		if err != nil || f.fullCalls != 0 || f.partCalls != 1 {
			t.Fatalf("err=%v full=%d part=%d", err, f.fullCalls, f.partCalls)
		}
		p := r.Partial
		if p == nil || p.Reason != TracePartialTooLarge || p.Total != 813929 || p.Shown != 2 || p.ErrorsShown != 1 || p.FirstN != TracePartialFirstN {
			t.Fatalf("künye %+v", p)
		}
		// Toplamlar MV'den; kırpılmış kümeden HESAPLANMAZ.
		if p.Totals == nil || p.Totals.Errors != 7 || p.Totals.DurationMs != 7_078_000 {
			t.Errorf("totals %+v", p.Totals)
		}
	})
	for _, c := range []struct{ msg, reason string }{
		{"code: 241, Memory limit exceeded", TracePartialMemory},
		{"code: 159, Timeout exceeded", TracePartialTimeout},
		{"code: 999, something else", TracePartialReadFailed},
	} {
		t.Run("tam okuma hatası → kısmi: "+c.reason, func(t *testing.T) {
			f := &fakeTraceReader{fullErr: errors.New(c.msg), part: part}
			r, err := readTraceWith(ctx, f.deps(), "t", lo, hi, true)
			if err != nil || r.Partial == nil || r.Partial.Reason != c.reason || r.Partial.Total != 0 || f.partCalls != 1 {
				t.Fatalf("r=%+v err=%v", r.Partial, err)
			}
		})
	}
	t.Run("kısmi de düşerse ÖZGÜN hata", func(t *testing.T) {
		orig := errors.New("code: 241, Memory limit exceeded")
		f := &fakeTraceReader{fullErr: orig, partErr: errors.New("x")}
		if _, err := readTraceWith(ctx, f.deps(), "t", lo, hi, true); err != orig {
			t.Fatalf("err=%v", err)
		}
	})
	t.Run("iptal edilmiş ctx: kısmi denenmez", func(t *testing.T) {
		cctx, cancel := context.WithCancel(ctx)
		cancel()
		f := &fakeTraceReader{fullErr: context.Canceled, part: part}
		if _, err := readTraceWith(cctx, f.deps(), "t", lo, hi, true); err == nil || f.partCalls != 0 {
			t.Fatalf("err=%v part=%d", err, f.partCalls)
		}
	})
	t.Run("pencere yok: toplam probu yok, kısmi retention tabanıyla sınırlı", func(t *testing.T) {
		f := &fakeTraceReader{fullErr: errors.New("code: 159, Timeout"), part: part}
		r, err := readTraceWith(ctx, f.deps(), "t", time.Time{}, time.Time{}, false)
		if err != nil || r.Partial == nil || f.totalsCalls != 0 {
			t.Fatalf("err=%v totals=%d", err, f.totalsCalls)
		}
		if f.partLo.IsZero() || time.Since(f.partLo) < traceScanFloor-time.Minute {
			t.Errorf("kısmi alt sınır = %v", f.partLo)
		}
	})
}

func TestTrimTraceSpans(t *testing.T) {
	if out, p := TrimTraceSpans([]SpanRow{{SpanID: "a"}}); p != nil || len(out) != 1 {
		t.Fatal("tavan altı aynen")
	}
	n := TraceFullReadMax + 10
	spans := make([]SpanRow, n)
	for i := range spans {
		// ters sırada: kırpma zamana göre seçmeli
		ts := int64(n-i) * 1000
		spans[i] = SpanRow{SpanID: fmt.Sprintf("s%d", i), ParentSpanID: "root", StartTime: ts, EndTime: ts + 10}
		if i%100 == 0 {
			spans[i].StatusCode = "error"
		}
	}
	spans[n-1].ParentSpanID = "" // en erken = kök
	out, p := TrimTraceSpans(spans)
	if p == nil || p.Reason != TracePartialTrimmedRead || p.Total != uint64(n) {
		t.Fatalf("künye %+v", p)
	}
	if len(out) > TracePartialFirstN+TracePartialMaxErrors+TracePartialMaxRoots || len(out) <= TracePartialFirstN {
		t.Fatalf("len=%d", len(out))
	}
	if out[0].ParentSpanID != "" {
		t.Error("kök ilk sırada (zamana göre)")
	}
	seen := map[string]bool{}
	for i, sp := range out {
		if seen[sp.SpanID] {
			t.Fatalf("yineleme %s", sp.SpanID)
		}
		seen[sp.SpanID] = true
		if i > 0 && out[i-1].StartTime > sp.StartTime {
			t.Fatal("zamana göre sıralı değil")
		}
	}
	if p.ErrorsShown <= 50 || p.Totals == nil || p.Totals.Errors != uint64((n+99)/100) {
		t.Errorf("hata: shown=%d totals=%+v", p.ErrorsShown, p.Totals)
	}
}

// Sorgu metni pinleri: her sorgu LIMIT + max_execution_time + iki uçlu
// zaman sınırı; dar okumada geniş kolon YOK; alt sorgu yok (audit CHECK 5).
func TestPartialSQLPins(t *testing.T) {
	src := (&Store{}).spansSource()
	if !strings.Contains(src.settings, "max_memory_usage = ") {
		t.Errorf("bellek ayarı açık taşınmalı: %q", src.settings)
	}
	all := map[string]string{
		"narrowFirst": traceNarrowFirstSQL(src),
		"narrowExtra": traceNarrowExtraSQL(src),
		"wideFirst":   traceWideFirstSQL(src),
		"wideExtra":   traceWideExtraSQL(src),
	}
	for name, q := range all {
		for _, want := range []string{"FROM spans", "trace_id = ?", "time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')", "LIMIT ", "SETTINGS max_execution_time = ", "max_memory_usage = "} {
			if !strings.Contains(q, want) {
				t.Errorf("%s %q taşımalı:\n%s", name, want, q)
			}
		}
		if strings.Contains(q, "IN (SELECT") || strings.Contains(q, "JOIN (SELECT") {
			t.Errorf("%s alt sorgu taşımamalı", name)
		}
	}
	for _, name := range []string{"narrowFirst", "narrowExtra"} {
		for _, wide := range []string{"attr_keys", "attr_values", "res_keys", "res_values", "events", "db_statement", "status_msg"} {
			if strings.Contains(all[name], wide) {
				t.Errorf("%s geniş kolon %q okumamalı", name, wide)
			}
		}
	}
	if !strings.Contains(all["narrowFirst"], fmt.Sprintf("LIMIT %d\n", TracePartialFirstN)) || !strings.Contains(all["wideFirst"], fmt.Sprintf("LIMIT %d\n", TracePartialFirstN)) {
		t.Error("ilk N LIMIT'i")
	}
	if !strings.Contains(all["wideExtra"], "span_id IN (?)") {
		t.Error("geniş ek okuma açık span_id listesiyle")
	}
	if !strings.Contains(traceTotalsSQL, "FROM trace_summary_5m") || !strings.Contains(traceTotalsSQL, "time_bucket >= toDateTime(?, 'UTC') AND time_bucket <= toDateTime(?, 'UTC')") || !strings.Contains(traceTotalsSQL, "max_execution_time = 3") {
		t.Error("toplam MV'den, pencereyle sınırlı")
	}
}

// v0.10.2545 — operator-reported: v0.10.2544 prod'da kısmi trace'i "bulunamadı" gösterdi. Zaman
// sınırları UTC biçimli METİN olarak bağlanıyor; saat dilimsiz kolonla çıplak karşılaştırmada
// sunucunun saat dilimiyle yorumlanır ve pencere kayar. Her sınır açık UTC sarmalayıcısı taşımalı;
// çıplak `time >= ?` / `time_bucket >= ?` yeni sorgularda hiç kalmamalı.
func TestPartialSQLTimeBoundsAreExplicitUTC(t *testing.T) {
	src := traceSource{from: "spans"}
	for name, q := range map[string]string{
		"narrowFirst": traceNarrowFirstSQL(src), "narrowExtra": traceNarrowExtraSQL(src),
		"wideFirst": traceWideFirstSQL(src), "wideExtra": traceWideExtraSQL(src), "totals": traceTotalsSQL,
	} {
		for _, bare := range []string{"time >= ?", "time <= ?", "time_bucket >= ?", "time_bucket <= ?"} {
			if strings.Contains(q, bare) {
				t.Errorf("%s çıplak zaman sınırı taşıyor (%q): sunucu saat dilimine bağlı kalır\n%s", name, bare, q)
			}
		}
		if n := strings.Count(q, ", 'UTC')"); n != 2 {
			t.Errorf("%s iki uçlu açık UTC sınırı taşımalı, %d bulundu", name, n)
		}
	}
}

// 50.000 ve altı: spans sorgusu v0.10.2542 ile BAYT aynı.
func TestGetTraceInQueryByteIdentical(t *testing.T) {
	b, err := os.ReadFile("repo.go")
	if err != nil {
		t.Fatal(err)
	}
	const want = "\trows, err := s.telemetryReadConn().Query(ctx, `\n" +
		"\t\tSELECT `+traceSpanCols+`\n" +
		"\t\tFROM spans\n" +
		"\t\tWHERE `+where+`\n" +
		"\t\tORDER BY time ASC\n" +
		"\t\tLIMIT 50000\n" +
		"\t\tSETTINGS max_execution_time = 20`, args...)\n"
	s := string(b)
	i := strings.Index(s, "func (s *Store) getTraceIn(")
	if i < 0 || !strings.Contains(s[i:i+2000], want) {
		t.Fatal("getTraceIn sorgusu değişti — ≤50.000 span davranışı bayt aynı kalmalı")
	}
	const cols = "trace_id, span_id, parent_id, name, kind, service_name, host_name,\n" +
		"\t\t       time, duration, status_code, status_msg,\n" +
		"\t\t       attr_keys, attr_values, res_keys, res_values,\n" +
		"\t\t       events, scope_name,\n" +
		"\t\t       db_system, db_statement, http_method, http_route, http_status, peer_service"
	if traceSpanCols != cols {
		t.Fatal("traceSpanCols değişti")
	}
	// 2026-12-18 — pencere bulunamayınca readTraceUnknown (trace_absence.go);
	// o da kısmi kararlı okuyucudan (readTrace / readTraceWith) geçer.
	g := strings.Index(s, "func (s *Store) GetTraceRead(")
	if g < 0 || !strings.Contains(s[g:g+strings.Index(s[g:], "\n}\n")], "return s.readTrace(ctx, traceID, lo, hi, true)") {
		t.Error("GetTraceRead kısmi kararlı okuyucudan geçmeli")
	}
}

func TestTraceTotalsOfStub(t *testing.T) {
	if _, ok := traceTotalsOfStub(TraceAggregateStub{}); ok {
		t.Error("boş stub bilinmiyor")
	}
	tt, ok := traceTotalsOfStub(TraceAggregateStub{SpanCount: 60000, ErrorCount: 3, StartTimeNs: 5, EndTimeNs: 9, DurationMs: 4e-6})
	if !ok || tt.Spans != 60000 || tt.Errors != 3 || !TraceNeedsPartial(tt.Spans) {
		t.Errorf("%+v", tt)
	}
}

// v0.10.2546 — adım süreleri kaydediciye yazılır (Server-Timing + log).
func TestReadTraceWithRecordsTimings(t *testing.T) {
	ctx, rec := servertiming.With(context.Background())
	f := &fakeTraceReader{tot: TraceTotals{Spans: 1}, totOK: true, full: []SpanRow{{SpanID: "a"}}}
	if _, err := readTraceWith(ctx, f.deps(), "t", time.Unix(1, 0), time.Unix(2, 0), true); err != nil {
		t.Fatal(err)
	}
	d := rec.Durations()
	for _, k := range []string{TraceTimingTotals, TraceTimingFull} {
		if _, ok := d[k]; !ok {
			t.Errorf("%s kaydedilmeli: %v", k, d)
		}
	}
	if withTraceTimer(ctx) != ctx {
		t.Error("var olan kaydedici korunmalı")
	}
	if servertiming.From(withTraceTimer(context.Background())) == nil {
		t.Error("kaydedicisiz bağlama yerel kaydedici")
	}
}
