package api

// v0.10.2549 — paylaşılan trace okuması: tek-uçuş + kısa ömürlü bellek.

import (
	"context"
	"errors"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// memoSpans — iki span'lik sahte trace (öznitelikli; kimlik seçimi için).
func memoSpans() []chstore.SpanRow {
	return []chstore.SpanRow{
		{TraceID: "abc", SpanID: "r", StartTime: 100, DurationMs: 1, StatusCode: "ok",
			Attributes: map[string]string{"function_id": "F-ROOT"}, Name: "root-op", ServiceName: "svc-a"},
		{TraceID: "abc", SpanID: "b", ParentSpanID: "r", StartTime: 200, DurationMs: 1, StatusCode: "error",
			Attributes: map[string]string{"channel_code": "CH1"}, Name: "child-op", ServiceName: "svc-b",
			DBSystem: "", DBStatement: ""},
	}
}

// withCountingReader — test dikişi: her okuma sayılır; release kapanana dek
// okuma bekler (eşzamanlılık penceresi). Dönüş: sayaç.
func withCountingReader(t *testing.T, release <-chan struct{}) *atomic.Int64 {
	t.Helper()
	var n atomic.Int64
	prev := traceReadNearSeam
	traceReadNearSeam = func(ctx context.Context, id string, _ time.Time) (chstore.TraceRead, string, error) {
		n.Add(1)
		if release != nil {
			select {
			case <-release:
			case <-ctx.Done():
				return chstore.TraceRead{}, "", ctx.Err()
			}
		}
		return chstore.TraceRead{Spans: memoSpans()}, traceSourceCH, nil
	}
	t.Cleanup(func() { traceReadNearSeam = prev })
	return &n
}

// Trace sayfası (resolveTraceDetail → Primary) + link-identity eşzamanlı
// → TEK okuma; ardından farklı span seçimleri → ek okuma yok.
func TestTraceReadMemo_PageAndLinkIdentityShareOneRead(t *testing.T) {
	release := make(chan struct{})
	reads := withCountingReader(t, release)
	s := &Server{store: &chstore.Store{}}
	ctx := context.Background()

	var wg sync.WaitGroup
	var pageN, linkN int
	var pageErr, linkErr error
	wg.Add(2)
	go func() {
		defer wg.Done()
		res, err := s.resolveTraceDetail(ctx, "abc", time.Time{})
		pageN, pageErr = len(res.Spans), err
	}()
	go func() {
		defer wg.Done()
		spans, err := s.traceLinkSpans(ctx, "abc")
		linkN, linkErr = len(spans), err
	}()
	time.Sleep(30 * time.Millisecond) // ikisi de uçuşa girsin (girmeyen bellekten okur: yine 1)
	close(release)
	wg.Wait()
	if pageErr != nil || linkErr != nil || pageN != 2 || linkN != 2 {
		t.Fatalf("page=%d/%v link=%d/%v", pageN, pageErr, linkN, linkErr)
	}
	if got := reads.Load(); got != 1 {
		t.Fatalf("okuma sayısı = %d, beklenen 1", got)
	}
	// Farklı span seçimleri: yalnız sıralama değişir, okuma yok.
	for _, sel := range []string{"r", "b", ""} {
		spans, err := s.traceLinkSpans(ctx, "abc")
		if err != nil {
			t.Fatal(err)
		}
		got := s.resolveTraceLinkIdentity(ctx, "abc", sel, spans, "", []string{"function_id"})
		if len(got.Identities) == 0 {
			t.Fatalf("seçim %q: aday yok", sel)
		}
	}
	if got := reads.Load(); got != 1 {
		t.Fatalf("span seçimi sonrası okuma = %d, beklenen 1", got)
	}
}

// Her çağıran KENDİ dilimini alır: yerinde sıralama ve alan yazımı
// (StampDBSpanIdentity) diğerine ve belleğe sızmaz. -race altında anlamlı.
func TestTraceReadMemo_CallersGetPrivateSlices(t *testing.T) {
	reads := withCountingReader(t, nil)
	s := &Server{store: &chstore.Store{}}
	ctx := context.Background()
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			spans, _, err := s.resolveTraceSpans(ctx, "abc")
			if err != nil || len(spans) != 2 {
				t.Errorf("çağıran %d: %d span, %v", i, len(spans), err)
				return
			}
			sort.Slice(spans, func(a, b int) bool { return spans[a].StartTime > spans[b].StartTime })
			spans[0].DBInstance = "yazildi"
			chstore.StampDBSpanIdentity(spans)
			_ = orderTraceSpans(spans, "b")
			_ = mergeSpanAttrs(spans)
		}(i)
	}
	wg.Wait()
	spans, _, _ := s.resolveTraceSpans(ctx, "abc")
	if spans[0].SpanID != "r" || spans[0].DBInstance != "" || spans[1].DBInstance != "" {
		t.Fatalf("paylaşılan dilim değişmiş: %+v", spans)
	}
	if got := reads.Load(); got != 1 {
		t.Fatalf("okuma = %d, beklenen 1", got)
	}
}

func TestTraceReadMemo_ErrorAndEmptyNotKept(t *testing.T) {
	m := newTraceReadMemo()
	var n int
	failing := func(context.Context) (chstore.TraceRead, string, error) {
		n++
		return chstore.TraceRead{}, "", errors.New("ch down")
	}
	empty := func(context.Context) (chstore.TraceRead, string, error) {
		n++
		return chstore.TraceRead{}, traceSourceCH, nil
	}
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if _, _, err := m.get(ctx, "x", failing); err == nil {
			t.Fatal("hata yutulmamalı")
		}
	}
	for i := 0; i < 2; i++ {
		_, _, _ = m.get(ctx, "y", empty)
	}
	if n != 4 {
		t.Fatalf("hata/boş sonuç bellekte tutulmuş: %d okuma, beklenen 4", n)
	}
}

func memoReader(n *int, spans int, attrBytes int) func(context.Context) (chstore.TraceRead, string, error) {
	return func(context.Context) (chstore.TraceRead, string, error) {
		*n++
		out := make([]chstore.SpanRow, spans)
		for i := range out {
			out[i] = chstore.SpanRow{SpanID: "s", Attributes: map[string]string{"k": strings.Repeat("v", attrBytes)}}
		}
		return chstore.TraceRead{Spans: out}, traceSourceTempo, nil
	}
}

// Süre dolunca düşer.
func TestTraceReadMemo_TTL(t *testing.T) {
	m := newTraceReadMemo()
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return now }
	var n int
	ctx := context.Background()
	_, src, _ := m.get(ctx, "a", memoReader(&n, 3, 1))
	_, _, _ = m.get(ctx, "a", memoReader(&n, 3, 1))
	if n != 1 || src != traceSourceTempo {
		t.Fatalf("taze girdi okunmamalı: n=%d src=%q", n, src)
	}
	now = now.Add(traceReadMemoTTL)
	_, _, _ = m.get(ctx, "a", memoReader(&n, 3, 1))
	if n != 2 {
		t.Fatalf("süresi dolan girdi yeniden okunmalı: n=%d", n)
	}
	if m.spans != 3 || len(m.entries) != 1 || len(m.order) != 1 {
		t.Fatalf("muhasebe bozuk: spans=%d entries=%d order=%d", m.spans, len(m.entries), len(m.order))
	}
}

// Giriş, span ve bayt tavanları: en eski düşer; tek başına tavanı aşan
// okuma bellekte tutulmaz.
func TestTraceReadMemo_Caps(t *testing.T) {
	ctx := context.Background()
	t.Run("giriş", func(t *testing.T) {
		m := newTraceReadMemo()
		m.maxEnt = 2
		var n int
		for _, id := range []string{"a", "b", "c"} {
			_, _, _ = m.get(ctx, id, memoReader(&n, 1, 1))
		}
		if _, ok := m.entries["a"]; ok || len(m.entries) != 2 {
			t.Fatalf("en eski düşmeli: %v", m.order)
		}
	})
	t.Run("span", func(t *testing.T) {
		m := newTraceReadMemo()
		m.maxSpans = 10
		var n int
		_, _, _ = m.get(ctx, "a", memoReader(&n, 6, 1))
		_, _, _ = m.get(ctx, "b", memoReader(&n, 6, 1))
		if _, ok := m.entries["a"]; ok || m.spans != 6 {
			t.Fatalf("span tavanı: order=%v spans=%d", m.order, m.spans)
		}
		_, _, _ = m.get(ctx, "big", memoReader(&n, 11, 1))
		_, _, _ = m.get(ctx, "big", memoReader(&n, 11, 1))
		if _, ok := m.entries["big"]; ok || n != 4 {
			t.Fatalf("tavanı aşan okuma tutulmamalı: n=%d", n)
		}
	})
	t.Run("bayt", func(t *testing.T) {
		m := newTraceReadMemo()
		one := estimateTraceReadBytes(func() []chstore.SpanRow {
			r, _, _ := memoReader(new(int), 4, 1000)(ctx)
			return r.Spans
		}())
		m.maxBytes = one*2 - 1
		var n int
		_, _, _ = m.get(ctx, "a", memoReader(&n, 4, 1000))
		_, _, _ = m.get(ctx, "b", memoReader(&n, 4, 1000))
		if _, ok := m.entries["a"]; ok || m.bytes != one {
			t.Fatalf("bayt tavanı: order=%v bytes=%d one=%d", m.order, m.bytes, one)
		}
	})
}

// Bellek tahmini öznitelik / olay boyutunu izler (tavan buna dayanıyor).
func TestEstimateSpanRowBytes(t *testing.T) {
	small := chstore.SpanRow{SpanID: "a"}
	big := chstore.SpanRow{SpanID: "a",
		Attributes:         map[string]string{"k": strings.Repeat("x", 10000)},
		ResourceAttributes: map[string]string{"host": strings.Repeat("y", 5000)},
		Events:             []any{map[string]any{"name": "exception", "attributes": map[string]any{"stack": strings.Repeat("z", 3000)}}},
	}
	if s, b := estimateSpanRowBytes(&small), estimateSpanRowBytes(&big); b < s+18000 {
		t.Fatalf("tahmin içeriği izlemiyor: small=%d big=%d", s, b)
	}
}

// İstemcisi giden çağıran ayrılır; okuma bekleyen için sürer.
func TestTraceReadMemo_WaiterCancelDoesNotKillFlight(t *testing.T) {
	release := make(chan struct{})
	reads := withCountingReader(t, release)
	s := &Server{store: &chstore.Store{}}
	cctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() {
		_, _, err := s.resolveTraceSpans(cctx, "abc")
		errc <- err
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	if err := <-errc; !errors.Is(err, context.Canceled) {
		t.Fatalf("iptal edilen çağıran: %v", err)
	}
	close(release)
	spans, _, err := s.resolveTraceSpans(context.Background(), "abc")
	if err != nil || len(spans) != 2 || reads.Load() != 1 {
		t.Fatalf("uçuş sürmeli ve sonucu paylaşmalı: n=%d err=%v reads=%d", len(spans), err, reads.Load())
	}
}

// Değişmezlik taraması pini: paylaşılan []SpanRow'u alan yüzeyler span
// öznitelik haritalarına / Events'e YAZMAZ (dilim sığ kopya; haritalar ortak).
func TestTraceReadMemoCallersDoNotWriteSharedMaps(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	write := regexp.MustCompile(`\.(Attributes|ResourceAttributes)\[[^\]]+\]\s*=[^=]|delete\([^,]*\.(Attributes|ResourceAttributes),|\.(SpanRow|sp|span|spans\[[^\]]+\])\.Events\s*=[^=]`)
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(stripGoComments(string(raw)), "\n") {
			if write.MatchString(line) {
				t.Errorf("%s:%d span öznitelik haritasına yazıyor — paylaşılan trace okumasını bozar (trace_read_memo.go):\n  %s",
					name, i+1, strings.TrimSpace(line))
			}
		}
	}
}
