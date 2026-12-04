package api

// v0.10.2549 — link-identity log adımı: span sorguları paralel, sonuçlar
// ÖNCELİK SIRASIYLA birleşir; bütün adım süre üst sınırlı; Server-Timing.

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/logstore"
	"github.com/cilcenk/coremetry/internal/servertiming"
)

// delayLogStore — eşzamanlılık güvenli sahte: span başına gecikme + kayıt.
// Trace-geneli geçiş (SpanID "") tavanı DOLDURUR → span sorgularına düşülür.
type delayLogStore struct {
	logstore.Store
	delay map[string]time.Duration
	recs  map[string][]*logstore.LogRecord
	mu    sync.Mutex
	calls []string
}

func (f *delayLogStore) Search(ctx context.Context, flt logstore.Filter) (*logstore.Page, error) {
	f.mu.Lock()
	f.calls = append(f.calls, flt.SpanID)
	f.mu.Unlock()
	if flt.SpanID == "" {
		noise := make([]*logstore.LogRecord, linkIdentityLogsPerTrace)
		for i := range noise {
			noise[i] = lidRec("", "gürültü satırı")
		}
		return &logstore.Page{Logs: noise}, nil
	}
	select {
	case <-time.After(f.delay[flt.SpanID]):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return &logstore.Page{Logs: f.recs[flt.SpanID]}, nil
}
func (f *delayLogStore) Backend() string { return "test" }

func (f *delayLogStore) callSet() map[string]bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]bool{}
	for _, c := range f.calls {
		out[c] = true
	}
	return out
}

// beş span: öncelik e(hatalı) → r(kök) → a → c → d.
func parallelSpans() []chstore.SpanRow {
	return []chstore.SpanRow{
		lidSpan("r", "", 100, "ok", nil),
		lidSpan("a", "r", 200, "ok", nil),
		lidSpan("c", "r", 300, "ok", nil),
		lidSpan("d", "r", 400, "ok", nil),
		lidSpan("e", "r", 500, "error", nil),
	}
}

func setLinkIdentityTiming(t *testing.T, budget, hedge time.Duration) {
	t.Helper()
	pb, ph := linkIdentityLogBudget, linkIdentitySpanHedge
	linkIdentityLogBudget, linkIdentitySpanHedge = budget, hedge
	t.Cleanup(func() { linkIdentityLogBudget, linkIdentitySpanHedge = pb, ph })
}

// SAF birleştirme kuralı: tamamlanma sırası ters olsa da kazanan ÖNCELİK
// sırasındaki ilk bulandır; visit öncelik sırasıyla çağrılır.
func TestFetchSpanPagesOrdered_PriorityNotCompletion(t *testing.T) {
	ids := []string{"p0", "p1", "p2", "p3"}
	delay := map[string]time.Duration{"p0": 60 * time.Millisecond, "p1": 40 * time.Millisecond, "p2": 1 * time.Millisecond, "p3": 1 * time.Millisecond}
	found := map[string]bool{"p1": true, "p2": true, "p3": true}
	fetch := func(ctx context.Context, id string) (*logstore.Page, error) {
		select {
		case <-time.After(delay[id]):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return &logstore.Page{Total: 1}, nil
	}
	var order []string
	var winner string
	n, timedOut := fetchSpanPagesOrdered(context.Background(), ids, time.Millisecond, 4, fetch, func(i int, _ *logstore.Page, err error) bool {
		if err != nil {
			t.Fatalf("beklenmeyen hata: %v", err)
		}
		order = append(order, ids[i])
		if found[ids[i]] {
			winner = ids[i]
			return true
		}
		return false
	})
	if timedOut || n != 2 || winner != "p1" || strings.Join(order, ",") != "p0,p1" {
		t.Fatalf("n=%d timedOut=%v winner=%q order=%v", n, timedOut, winner, order)
	}
}

// Hata da öncelik sırasında değerlendirilir: önündeki span kazandıysa
// sonraki span'in hatası cevabı bozmaz; önündeki boşsa hata döner.
func TestFetchSpanPagesOrdered_ErrorInPriorityOrder(t *testing.T) {
	fetch := func(_ context.Context, id string) (*logstore.Page, error) {
		if id == "bad" {
			return nil, fmt.Errorf("es 500")
		}
		time.Sleep(5 * time.Millisecond)
		return &logstore.Page{}, nil
	}
	var gotErr error
	n, _ := fetchSpanPagesOrdered(context.Background(), []string{"ok", "bad", "late"}, 0, 3, fetch, func(i int, _ *logstore.Page, err error) bool {
		if err != nil {
			gotErr = err
			return true
		}
		return false
	})
	if gotErr == nil || n != 2 {
		t.Fatalf("hata ikinci sırada değerlendirilmeli: n=%d err=%v", n, gotErr)
	}
}

// İlk span hedge içinde kazanırsa ek ES sorgusu atılmaz (maliyet eskisi gibi).
func TestResolveTraceLinkIdentity_FirstWinsNoExtraQueries(t *testing.T) {
	setLinkIdentityTiming(t, 4*time.Second, 200*time.Millisecond)
	f := &delayLogStore{
		delay: map[string]time.Duration{},
		recs:  map[string][]*logstore.LogRecord{"e": {lidRec("e", "islem tamam id="+ridA)}},
	}
	got := (&Server{logs: f}).resolveTraceLinkIdentity(context.Background(), "abc", "", parallelSpans(), "", nil)
	if got.RequestID != ridA || got.SpanID != "e" {
		t.Fatalf("kimlik: %+v", got)
	}
	if calls := f.callSet(); len(calls) != 2 || !calls[""] || !calls["e"] {
		t.Fatalf("çağrılar = %v, beklenen trace-geneli + e", calls)
	}
}

// Paralel: düşük öncelikli span daha ÖNCE bitse de kazanan öncelik
// sırasındaki ilk bulandır; toplam süre en yavaş çağrı kadar (toplam değil).
func TestResolveTraceLinkIdentity_ParallelKeepsPriority(t *testing.T) {
	setLinkIdentityTiming(t, 4*time.Second, 5*time.Millisecond)
	d := 150 * time.Millisecond
	f := &delayLogStore{
		delay: map[string]time.Duration{"e": d, "r": d, "a": d, "c": d, "d": 1 * time.Millisecond},
		recs: map[string][]*logstore.LogRecord{
			"a": {lidRec("a", "islem tamam id="+ridA)},
			"d": {lidRec("d", "islem tamam id="+ridB)},
		},
	}
	start := time.Now()
	got := (&Server{logs: f}).resolveTraceLinkIdentity(context.Background(), "abc", "", parallelSpans(), "", nil)
	el := time.Since(start)
	if got.RequestID != ridA || got.SpanID != "a" || got.Partial {
		t.Fatalf("öncelikteki ilk bulan (a) kazanmalı: %+v", got)
	}
	// "d" (ridB) önceden bitti ama a kazandığı için değerlendirilmedi: eski
	// sıralı döngüde de d'ye hiç sorulmazdı → aday listesinde yok.
	for _, c := range got.Identities {
		if c.Value == ridB {
			t.Fatalf("a'dan sonraki span'in kimliği adaylara girmemeli: %+v", got.Identities)
		}
	}
	if el > 3*d {
		t.Fatalf("paralel değil: %v (tek çağrı %v)", el, d)
	}
}

// Süre üst sınırı: log adımı bütçeyi aşarsa eldeki sonuçla + notla döner.
func TestResolveTraceLinkIdentity_BudgetReturnsPartialWithNote(t *testing.T) {
	setLinkIdentityTiming(t, 80*time.Millisecond, 5*time.Millisecond)
	f := &delayLogStore{
		delay: map[string]time.Duration{"e": 5 * time.Second, "r": 1 * time.Millisecond, "a": 5 * time.Second, "c": 5 * time.Second, "d": 5 * time.Second},
		recs:  map[string][]*logstore.LogRecord{"r": {lidRec("r", "islem tamam id="+ridA)}},
	}
	start := time.Now()
	got := (&Server{logs: f}).resolveTraceLinkIdentity(context.Background(), "abc", "", parallelSpans(), "", []string{"function_id"})
	if el := time.Since(start); el > 2*time.Second {
		t.Fatalf("bütçe uygulanmadı: %v", el)
	}
	if !got.Partial || !strings.Contains(got.Note, "sınırına çarptı") || !strings.Contains(got.Note, "0/5") {
		t.Fatalf("kısmi + not bekleniyor: partial=%v note=%q", got.Partial, got.Note)
	}
	// "r" bitti ama önündeki "e" bilinmiyor: düşük öncelikli sonuç KULLANILMAZ.
	if got.RequestID == ridA {
		t.Fatalf("önü bilinmeyen sonuç kazanan olmamalı: %+v", got)
	}
}

// Server-Timing adımları: resolve (uç) + logs_trace / logs_span / duvar saati.
func TestResolveTraceLinkIdentity_ServerTimingSteps(t *testing.T) {
	setLinkIdentityTiming(t, 4*time.Second, 1*time.Millisecond)
	f := &delayLogStore{delay: map[string]time.Duration{}, recs: map[string][]*logstore.LogRecord{}}
	ctx, rec := servertiming.With(context.Background())
	_ = (&Server{logs: f}).resolveTraceLinkIdentity(ctx, "abc", "", parallelSpans(), "", nil)
	d := rec.Durations()
	for _, k := range []string{linkIdentityTimingLogsTrace, linkIdentityTimingLogsSpan, linkIdentityTimingSpanWall} {
		if _, ok := d[k]; !ok {
			t.Fatalf("Server-Timing adımı yok: %q (%v)", k, d)
		}
	}
	h := rec.Header(time.Millisecond, "")
	if !strings.Contains(h, `logs_span;dur=`) || !strings.Contains(h, `desc="5 req"`) {
		t.Fatalf("logs_span sayısı başlıkta yok: %s", h)
	}
}

// Uç başlığı basar (resolve adımı + cache katmanı).
func TestGetTraceLinkIdentity_ServerTimingHeader(t *testing.T) {
	s := &Server{cache: &fakeCache{}, l1: newL1Cache(8), stats: newCacheStats()}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/traces/abc/link-identity?keys=function_id", nil)
	r.SetPathValue("id", "abc")
	s.getTraceLinkIdentity(w, r)
	h := w.Header().Get("Server-Timing")
	if w.Code != 200 || !strings.Contains(h, "resolve;dur=") || !strings.Contains(h, "total;dur=") {
		t.Fatalf("code=%d Server-Timing=%q", w.Code, h)
	}
}
