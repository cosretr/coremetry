//go:build chsmoke

package chstore

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// TestCHSmokeTraceCountSpans — 2026-12-18. Trace sayısı + span toplamı GERÇEK
// ClickHouse'ta: iki 5-dk kovasına düşen trace tek sayılır ve iki kovanın
// span'ı da toplama girer; tavan durumunda AtLeast ve span alt sınırı; servis
// ve hata yolunda span toplamı yok (nil).
//
// Pencere 10–22 gün geride rastgele bir saat: paylaşılan CH'de başka testlerin
// "şimdi" civarı tohumlarıyla karışmaz (filtresiz sayım pencerenin TAMAMINI sayar).
func TestCHSmokeTraceCountSpans(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	// MV kapsam haritası: tohum günü boşluk sayılmasın (ham yola düşmesin).
	st.mvCoverage.mu.Lock()
	st.mvCoverage.gaps, st.mvCoverage.fetched = map[string]bool{}, time.Now()
	st.mvCoverage.mu.Unlock()

	nano := time.Now().UnixNano()
	tag := fmt.Sprintf("smoke-tcs-%d", nano)
	base := time.Now().UTC().Truncate(time.Hour).Add(-time.Duration(240+nano%288) * time.Hour)
	ins := func(trace, span, svc, status string, at time.Time) string {
		return fmt.Sprintf("('%s','%s','op','%s','server',fromUnixTimestamp64Nano(toInt64(%d), 'UTC'),1000000,'%s')",
			trace, span, svc, at.UnixNano(), status)
	}
	// Kesin pencere [base, base+15dk): t1 3 span (kova 0), t2 1+2 span (kova 0/1
	// sınırını aşıyor), t3 4 span (kova 2) → 3 trace, 10 span.
	var rows []string
	for i := 0; i < 3; i++ {
		rows = append(rows, ins(tag+"-t1", fmt.Sprint("a", i), tag, "ok", base.Add(time.Minute)))
	}
	rows = append(rows, ins(tag+"-t2", "b0", tag, "ok", base.Add(5*time.Minute-time.Second)))
	for i := 1; i < 3; i++ {
		rows = append(rows, ins(tag+"-t2", fmt.Sprint("b", i), tag, "error", base.Add(5*time.Minute+time.Second)))
	}
	for i := 0; i < 4; i++ {
		rows = append(rows, ins(tag+"-t3", fmt.Sprint("c", i), tag, "ok", base.Add(11*time.Minute)))
	}
	q := "INSERT INTO spans (trace_id, span_id, name, service_name, kind, time, duration, status_code) VALUES "
	for i, r := range rows {
		if i > 0 {
			q += ","
		}
		q += r
	}
	if err := st.conn.Exec(ctx, q); err != nil {
		t.Fatalf("tohum: %v", err)
	}
	// Tavan penceresi [base+30dk, base+35dk): cap+50 trace × 2 span.
	capFrom := base.Add(30 * time.Minute)
	if err := st.conn.Exec(ctx, fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, kind, time, duration, status_code)
		SELECT concat('%[1]s-c', toString(intDiv(number, 2))), concat('s', toString(number)), 'op', '%[1]s', 'server',
		       toDateTime64(%[2]d, 9, 'UTC'), 1000000, 'ok'
		FROM numbers(%[3]d)`, tag, capFrom.Add(time.Minute).Unix(), 2*(traceCountCap+50))); err != nil {
		t.Fatalf("tavan tohumu: %v", err)
	}

	exact, err := st.CountTracesCapped(ctx, TraceFilter{From: base, To: base.Add(15 * time.Minute)})
	if err != nil || exact.Reason != "" || exact.Value != 3 || exact.AtLeast || exact.Spans == nil || *exact.Spans != 10 {
		t.Fatalf("kesin: %+v spans=%v err=%v", exact, tcsDeref(exact.Spans), err)
	}
	capped, err := st.CountTracesCapped(ctx, TraceFilter{From: capFrom, To: capFrom.Add(5 * time.Minute)})
	if err != nil || capped.Value != traceCountCap || !capped.AtLeast || capped.Spans == nil {
		t.Fatalf("tavan: %+v err=%v", capped, err)
	}
	if sp := *capped.Spans; sp < 2*(traceCountCap+1) || sp > 2*(traceCountCap+50) {
		t.Fatalf("tavan span alt sınırı aralık dışı: %d", sp)
	}
	svc, err := st.CountTracesCapped(ctx, TraceFilter{From: base, To: base.Add(15 * time.Minute), Service: tag})
	if err != nil || svc.Value != 3 || svc.Spans != nil {
		t.Fatalf("servis yolu: %+v err=%v", svc, err)
	}
	errOnly, err := st.CountTracesCapped(ctx, TraceFilter{From: base, To: base.Add(15 * time.Minute), HasError: true})
	if err != nil || errOnly.Value != 1 || errOnly.Spans != nil {
		t.Fatalf("hata yolu: %+v err=%v", errOnly, err)
	}
}

func tcsDeref(p *uint64) any {
	if p == nil {
		return nil
	}
	return *p
}
