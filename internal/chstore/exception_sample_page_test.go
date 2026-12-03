package chstore

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"
)

// v0.10.2529 — hata grubunun tam oluşum listesi: sıra, imleç, limit, traced
// süzgeci, aday tavanı ve iki kaynağın SQL sınırları.

// fakeSpanStore — time DESC, span_id DESC sıralı aday kümesi; fetch kart
// sorgusunun semantiği ([from, to], LIMIT size).
type fakeSpanStore struct {
	rows  []ExceptionSample
	calls int
}

func (f *fakeSpanStore) fetch(from, to time.Time, size int) ([]ExceptionSample, error) {
	f.calls++
	out := []ExceptionSample{}
	for _, r := range f.rows {
		if r.Time >= from.UnixNano() && r.Time <= to.UnixNano() {
			out = append(out, r)
			if len(out) == size {
				break
			}
		}
	}
	return out, nil
}

func newFakeSpans(rows []ExceptionSample) *fakeSpanStore {
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Time != rows[j].Time {
			return rows[i].Time > rows[j].Time
		}
		return rows[i].SpanID > rows[j].SpanID
	})
	return &fakeSpanStore{rows: rows}
}

var pageBase = time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)

func spanRow(sec int, id, msg, trace string) ExceptionSample {
	return ExceptionSample{Time: pageBase.Add(time.Duration(sec) * time.Second).UnixNano(), SpanID: id, Message: msg, TraceID: trace}
}

func matchMsg(sm ExceptionSample) bool { return sm.Message == "grp" }

func TestScanExceptionSamplePage_OrderCursorLimit(t *testing.T) {
	var rows []ExceptionSample
	for i := 0; i < 30; i++ {
		msg := "grp"
		if i%3 == 0 {
			msg = "sibling" // aynı (servis, tip) kardeş parmak izi
		}
		rows = append(rows, spanRow(i, fmt.Sprintf("s%02d", i), msg, fmt.Sprintf("t%02d", i)))
	}
	f := newFakeSpans(rows)
	from, to := pageBase.Add(-time.Hour), pageBase.Add(time.Hour)

	var got []string
	cur := ExceptionSampleCursor{}
	for pages := 0; pages < 10; pages++ {
		p, err := scanExceptionSamplePage(from, to, cur, 7, exSampleMaxScan, true, f.fetch, matchMsg)
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Samples) > 7 {
			t.Fatalf("limit aşıldı: %d", len(p.Samples))
		}
		for _, s := range p.Samples {
			got = append(got, s.SpanID)
		}
		if !p.HasMore {
			break
		}
		if p.NextBefore == 0 {
			t.Fatal("HasMore iken imleç boş")
		}
		cur = ExceptionSampleCursor{Time: p.NextBefore, ID: p.NextID}
	}
	if len(got) != 20 {
		t.Fatalf("20 grup üyesi beklendi, %d geldi: %v", len(got), got)
	}
	for i := 1; i < len(got); i++ {
		if got[i] >= got[i-1] {
			t.Fatalf("en yeni önce değil / tekrar var: %v", got)
		}
	}
}

func TestScanExceptionSamplePage_TieBreakerSameNanosecond(t *testing.T) {
	// Aynı ns'de 5 satır; limit 2 → imleç span_id ile devam etmeli, satır
	// kaybı ya da tekrarı olmadan.
	var rows []ExceptionSample
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		rows = append(rows, spanRow(5, id, "grp", "t-"+id))
	}
	rows = append(rows, spanRow(1, "z", "grp", "t-z"))
	f := newFakeSpans(rows)
	from, to := pageBase.Add(-time.Hour), pageBase.Add(time.Hour)
	var got []string
	cur := ExceptionSampleCursor{}
	for i := 0; i < 10; i++ {
		p, err := scanExceptionSamplePage(from, to, cur, 2, exSampleMaxScan, false, f.fetch, matchMsg)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range p.Samples {
			got = append(got, s.SpanID)
		}
		if !p.HasMore {
			break
		}
		cur = ExceptionSampleCursor{Time: p.NextBefore, ID: p.NextID}
	}
	if strings.Join(got, ",") != "e,d,c,b,a,z" {
		t.Fatalf("eşitlik bozucu yanlış: %v", got)
	}
}

func TestScanExceptionSamplePage_TracedToggle(t *testing.T) {
	rows := []ExceptionSample{
		spanRow(3, "s3", "grp", ""),
		spanRow(2, "s2", "grp", "t2"),
		spanRow(1, "s1", "grp", ""),
	}
	from, to := pageBase.Add(-time.Hour), pageBase.Add(time.Hour)
	on, _ := scanExceptionSamplePage(from, to, ExceptionSampleCursor{}, 50, exSampleMaxScan, true, newFakeSpans(rows).fetch, matchMsg)
	if len(on.Samples) != 1 || on.Samples[0].SpanID != "s2" {
		t.Fatalf("traced=true yalnız trace'li satır: %+v", on.Samples)
	}
	off, _ := scanExceptionSamplePage(from, to, ExceptionSampleCursor{}, 50, exSampleMaxScan, false, newFakeSpans(rows).fetch, matchMsg)
	if len(off.Samples) != 3 || off.HasMore {
		t.Fatalf("traced=false tüm satırlar, pencere bitti: %+v", off)
	}
}

func TestScanExceptionSamplePage_ScanCapResumes(t *testing.T) {
	// Kardeşlerle dolu 1200 aday + 3 üye en altta; tavan 1000 → ilk istek
	// kısa döner, imleç taranan son satırdan; ikinci istek üyeleri bulur.
	var rows []ExceptionSample
	for i := 0; i < 1200; i++ {
		rows = append(rows, spanRow(10+i, fmt.Sprintf("x%05d", i), "sibling", "t"))
	}
	for i := 0; i < 3; i++ {
		rows = append(rows, spanRow(i, fmt.Sprintf("g%d", i), "grp", "t"))
	}
	f := newFakeSpans(rows)
	from, to := pageBase.Add(-time.Hour), pageBase.Add(2*time.Hour)
	p, err := scanExceptionSamplePage(from, to, ExceptionSampleCursor{}, 50, 1000, true, f.fetch, matchMsg)
	if err != nil {
		t.Fatal(err)
	}
	if !p.ScanCapped || !p.HasMore || len(p.Samples) != 0 || p.Scanned != 1000 {
		t.Fatalf("tavan zarfı yanlış: %+v", p)
	}
	p2, _ := scanExceptionSamplePage(from, to, ExceptionSampleCursor{Time: p.NextBefore, ID: p.NextID}, 50, 1000, true, f.fetch, matchMsg)
	if len(p2.Samples) != 3 || p2.HasMore {
		t.Fatalf("devam sayfası üyeleri bulmalı: %+v", p2)
	}
}

func TestScanExceptionSamplePage_CursorAboveWindowIsFirstPage(t *testing.T) {
	rows := []ExceptionSample{spanRow(1, "s1", "grp", "t1")}
	from, to := pageBase.Add(-time.Hour), pageBase.Add(time.Hour)
	p, _ := scanExceptionSamplePage(from, to, ExceptionSampleCursor{Time: to.Add(time.Hour).UnixNano(), ID: "zz"}, 10, exSampleMaxScan, true, newFakeSpans(rows).fetch, matchMsg)
	if len(p.Samples) != 1 {
		t.Fatalf("pencere üstü imleç ilk sayfa olmalı: %+v", p)
	}
}

// ── Oracle ──────────────────────────────────────────────────────────

type fakeOracle struct {
	rows  []OracleErrorRow // time DESC, row_id DESC
	calls []string
}

func (f *fakeOracle) fetch(from, upper, ct time.Time, cid uint64, size int) ([]OracleErrorRow, error) {
	f.calls = append(f.calls, fmt.Sprintf("%s..%s", from.Format("02T15"), upper.Format("02T15")))
	out := []OracleErrorRow{}
	for _, r := range f.rows {
		if r.Time.Before(from) || r.Time.After(upper) {
			continue
		}
		if !(r.Time.Before(ct) || (r.Time.Equal(ct) && r.RowID < cid)) {
			continue
		}
		out = append(out, r)
		if len(out) == size {
			break
		}
	}
	return out, nil
}

func oraRow(at time.Time, id uint64) OracleErrorRow {
	return OracleErrorRow{Time: at, RowID: id, TraceID: fmt.Sprintf("tr%d", id), OperationCode: "OP-1", ErrorCode: "E-1"}
}

func TestScanOracleSamplePage_PagesAcrossSlices(t *testing.T) {
	gFrom := pageBase.Add(-72 * time.Hour)
	gTo := pageBase
	f := &fakeOracle{}
	// 3 satır şimdi (aynı an, row_id eşitlik bozucu), 2 satır 50 sa önce.
	f.rows = []OracleErrorRow{
		oraRow(pageBase.Add(-time.Minute), 9), oraRow(pageBase.Add(-time.Minute), 8), oraRow(pageBase.Add(-time.Minute), 7),
		oraRow(pageBase.Add(-50*time.Hour), 4), oraRow(pageBase.Add(-50*time.Hour-time.Second), 3),
	}
	p, err := scanOracleSamplePage(gFrom, gTo, ExceptionSampleCursor{}, 2, 24*time.Hour, 4, f.fetch)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Samples) != 2 || !p.HasMore || p.NextID != "8" {
		t.Fatalf("ilk sayfa: %+v", p)
	}
	p2, _ := scanOracleSamplePage(gFrom, gTo, ExceptionSampleCursor{Time: p.NextBefore, ID: p.NextID}, 2, 24*time.Hour, 4, f.fetch)
	// 7 (aynı an) + 4 (iki dilim geride) → dolu, devam var.
	if len(p2.Samples) != 2 || p2.Samples[0].TraceID != "tr7" || p2.Samples[1].TraceID != "tr4" {
		t.Fatalf("ikinci sayfa: %+v", p2.Samples)
	}
	p3, _ := scanOracleSamplePage(gFrom, gTo, ExceptionSampleCursor{Time: p2.NextBefore, ID: p2.NextID}, 2, 24*time.Hour, 4, f.fetch)
	if len(p3.Samples) != 1 || p3.HasMore {
		t.Fatalf("son sayfa: %+v", p3)
	}
}

func TestScanOracleSamplePage_SliceBudget(t *testing.T) {
	// Pencere 10 gün, satır yok: istek en çok `slices` dilim yürür ve
	// kaldığı yerden devam imleci verir (ID boş = o andan kesin eski).
	gFrom := pageBase.Add(-240 * time.Hour)
	f := &fakeOracle{}
	p, err := scanOracleSamplePage(gFrom, pageBase, ExceptionSampleCursor{}, 50, 24*time.Hour, 4, f.fetch)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 4 || !p.HasMore || p.NextID != "" || p.NextBefore != pageBase.Add(-96*time.Hour).UnixNano() {
		t.Fatalf("dilim bütçesi: calls=%v page=%+v", f.calls, p)
	}
}

func TestScanOracleSamplePage_BadCursor(t *testing.T) {
	_, err := scanOracleSamplePage(pageBase.Add(-time.Hour), pageBase, ExceptionSampleCursor{Time: pageBase.Add(-time.Minute).UnixNano(), ID: "abc"}, 10, 24*time.Hour, 4, (&fakeOracle{}).fetch)
	if !errors.Is(err, ErrBadCursor) {
		t.Fatalf("ErrBadCursor beklendi: %v", err)
	}
}

// ── SQL sınırları ───────────────────────────────────────────────────

func TestSamplePageSQLBounds(t *testing.T) {
	for name, q := range map[string]string{
		"spans":         exSamplePageSQL(exFragments(true)),
		"oracle":        oracleSamplePageSQL(false),
		"oracle-traced": oracleSamplePageSQL(true),
	} {
		for _, want := range []string{"LIMIT ?", "max_execution_time", "time >= fromUnixTimestamp64Nano(?)", "time <= fromUnixTimestamp64Nano(?)", "ORDER BY time DESC, "} {
			if !strings.Contains(q, want) {
				t.Errorf("%s: %q yok", name, want)
			}
		}
	}
	if !strings.Contains(oracleSamplePageSQL(true), "trace_id != ''") || strings.Contains(oracleSamplePageSQL(false), "trace_id != ''") {
		t.Error("traced süzgeci yalnız traced=true'da")
	}
	if !strings.Contains(oracleSamplePageSQL(false), "row_id < ?") {
		t.Error("Oracle imleci row_id eşitlik bozucusu taşımalı")
	}
}

func TestClampExSamplePageLimit(t *testing.T) {
	for in, want := range map[int]int{0: 50, -1: 50, 1: 1, 100: 100, 101: 50, 5000: 50} {
		if got := ClampExSamplePageLimit(in); got != want {
			t.Errorf("clamp(%d)=%d, want %d", in, got, want)
		}
	}
}
