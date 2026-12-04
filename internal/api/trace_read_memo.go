package api

// trace_read_memo.go — v0.10.2549 (operator-reported, prod 2026-12-04):
// trace sayfası ile link-identity ucu AYNI trace'i iki kez okuyordu.
//
// Belirti: ~843 bin span'lik trace'te GET /api/traces/{id} 8,2 sn,
// GET /api/traces/{id}/link-identity 5,34 sn. İkinci uç trace'i sayfadan
// BAĞIMSIZ yeniden çözüyordu (resolveTraceSpans → Tempo-önce bütçesi,
// pencere probu, MV toplamı, kısmi dar + geniş okuma) ve önbellek anahtarı
// seçili span'i taşıdığı için her span tıklaması okumayı tekrarlıyordu.
//
// Çözüm: paylaşılan çözümleyicinin (resolveTraceReadNear) önünde süreç içi
// tek-uçuş + kısa ömürlü bellek. Sıra (Tempo → CH) ve davranış AYNI; yalnız
// aynı trace için aynı pod'a düşen eşzamanlı / art arda çağrılar tek okumayı
// paylaşır. Redis'e SpanRow YAZILMAZ (gövde ~67 MB'a çıkabiliyor); prod çok
// kopyalı olduğundan kazanç yalnız aynı pod'a düşen isteklerde.
//
// DEĞİŞMEZLİK: bellekteki []SpanRow birden çok isteğe gider. Her çağıran
// dilimin KENDİ sığ kopyasını alır — yerinde sıralama ve alan yazımı
// (chstore.StampDBSpanIdentity) kopyada kalır. Öznitelik haritaları ve
// Events paylaşılır; çağıranlarda yazım yok (tarama v0.10.2549 raporunda,
// pin: TestTraceReadMemoCallersDoNotWriteSharedMaps).
//
// Bellek tavanı hesabı: prod kısmi trace 5.000 span ≈ 67 MB JSON
// (≈13 KB/span, kaynak tekilleştirmesi öncesi). Bellekte dizgi baytları
// ≈ JSON kadar, üstüne harita girdisi başına ~48 B ve ~0,5 KB yapı: ≈17 KB/
// span → en büyük kısmi okuma (5.000 + 500 hata + 20 kök = 5.520 span)
// ≈ 95 MB. Tavan 192 MiB: aynı anda en çok iki dev trace; tek başına
// tavanı aşan okuma bellekte TUTULMAZ (yalnız tek-uçuş paylaşılır). API
// pod'u varsayılan limiti 16 GiB (charts/coremetry/values.yaml) — %1,2.

import (
	"context"
	"log"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	// traceReadMemoTTL — bellekte kalma süresi. Trace sayfasının yanıt
	// önbelleği 30 sn; operatörün span seçimleri sayfa açıkken art arda
	// gelir. 60 sn: seçim turunu kapsar, devam eden bir trace'in bayatlığı
	// sayfa önbelleğinin iki katını aşmaz.
	traceReadMemoTTL = 60 * time.Second
	// traceReadMemoMaxEntries — giriş tavanı.
	traceReadMemoMaxEntries = 8
	// traceReadMemoMaxSpans — toplam span tavanı (iki tam okuma tavanı +
	// pay; 50.000'lik iki trace ya da çok sayıda kısmi trace).
	traceReadMemoMaxSpans = 2*chstore.TraceFullReadMax + 20000
	// traceReadMemoMaxBytes — tahmini toplam bayt tavanı (hesap başlıkta).
	traceReadMemoMaxBytes = 192 << 20
	// traceReadFlightMax — paylaşılan okumanın üst süresi. Okuma tek
	// isteğin bağlamına bağlı değildir (o istemci gitse de bekleyenler
	// sonucu alır); CH sorgularının kendi max_execution_time'ı ayrıca var.
	traceReadFlightMax = 90 * time.Second
)

type traceReadMemoEntry struct {
	read  chstore.TraceRead
	src   string
	at    time.Time
	spans int
	bytes int64
}

type traceReadMemo struct {
	mu       sync.Mutex
	entries  map[string]*traceReadMemoEntry
	order    []string // eklenme sırası (en eski önde)
	spans    int
	bytes    int64
	flight   singleflight.Group
	now      func() time.Time
	ttl      time.Duration
	maxEnt   int
	maxSpans int
	maxBytes int64
}

func newTraceReadMemo() *traceReadMemo {
	return &traceReadMemo{
		entries:  map[string]*traceReadMemoEntry{},
		now:      time.Now,
		ttl:      traceReadMemoTTL,
		maxEnt:   traceReadMemoMaxEntries,
		maxSpans: traceReadMemoMaxSpans,
		maxBytes: traceReadMemoMaxBytes,
	}
}

var traceReadMemos sync.Map // *Server → *traceReadMemo (api.go büyümez)

func (s *Server) traceReadMemo() *traceReadMemo {
	if m, ok := traceReadMemos.Load(s); ok {
		return m.(*traceReadMemo)
	}
	m, _ := traceReadMemos.LoadOrStore(s, newTraceReadMemo())
	return m.(*traceReadMemo)
}

// traceReadResult — tek-uçuşun taşıdığı değer.
type traceReadResult struct {
	read chstore.TraceRead
	src  string
}

// get — bellekte tazeyse kopyasını döndürür; değilse aynı id için tek okuma
// yapar (eşzamanlı çağıranlar onu bekler). Hata ve boş sonuç bellekte
// TUTULMAZ (henüz yazılmakta olan trace birkaç saniye sonra görünür).
// Her çağıran kendi bağlamı bitince ayrılır; okuma bekleyenler için sürer.
func (m *traceReadMemo) get(ctx context.Context, id string, read func(context.Context) (chstore.TraceRead, string, error)) (chstore.TraceRead, string, error) {
	if e := m.lookup(id); e != nil {
		return copyTraceRead(e.read), e.src, nil
	}
	ch := m.flight.DoChan(id, func() (any, error) {
		if e := m.lookup(id); e != nil { // uçuş başlarken başka biri doldurmuş olabilir
			return traceReadResult{read: e.read, src: e.src}, nil
		}
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), traceReadFlightMax)
		defer cancel()
		r, src, err := read(rctx)
		if err != nil {
			return nil, err
		}
		m.store(id, r, src)
		return traceReadResult{read: r, src: src}, nil
	})
	select {
	case <-ctx.Done():
		return chstore.TraceRead{}, "", ctx.Err()
	case res := <-ch:
		if res.Err != nil {
			return chstore.TraceRead{}, "", res.Err
		}
		v := res.Val.(traceReadResult)
		return copyTraceRead(v.read), v.src, nil
	}
}

// copyTraceRead — SAF: çağıranın kendi dilimi (sığ kopya) + künye kopyası.
// Haritalar / Events paylaşılır (yazılmaz).
func copyTraceRead(r chstore.TraceRead) chstore.TraceRead {
	out := chstore.TraceRead{}
	if r.Spans != nil {
		out.Spans = append(make([]chstore.SpanRow, 0, len(r.Spans)), r.Spans...)
	}
	if r.Partial != nil {
		p := *r.Partial
		out.Partial = &p
	}
	return out
}

func (m *traceReadMemo) lookup(id string) *traceReadMemoEntry {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.evictExpiredLocked()
	return m.entries[id]
}

func (m *traceReadMemo) evictExpiredLocked() {
	now := m.now()
	for len(m.order) > 0 {
		e := m.entries[m.order[0]]
		if e != nil && now.Sub(e.at) < m.ttl {
			return // sıra eklenme sırası: ilk taze olan sonrakileri de taze kılar
		}
		m.dropOldestLocked()
	}
}

func (m *traceReadMemo) dropOldestLocked() {
	id := m.order[0]
	m.order = m.order[1:]
	if e := m.entries[id]; e != nil {
		m.spans -= e.spans
		m.bytes -= e.bytes
		delete(m.entries, id)
	}
}

// store — tavanlar içinde ekler; en eskiden başlayarak yer açar. Tek başına
// tavanı aşan okuma eklenmez.
func (m *traceReadMemo) store(id string, r chstore.TraceRead, src string) {
	n := len(r.Spans)
	if n == 0 {
		return
	}
	b := estimateTraceReadBytes(r.Spans)
	if n > m.maxSpans || b > m.maxBytes {
		log.Printf("[trace] %s okuması belleğe alınmadı: %d span, ~%d MB (tavan %d span / %d MB)", id, n, b>>20, m.maxSpans, m.maxBytes>>20)
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if old := m.entries[id]; old != nil {
		for i, k := range m.order {
			if k == id {
				m.order = append(m.order[:i:i], m.order[i+1:]...)
				break
			}
		}
		m.spans -= old.spans
		m.bytes -= old.bytes
		delete(m.entries, id)
	}
	m.evictExpiredLocked()
	for len(m.order) > 0 && (len(m.order) >= m.maxEnt || m.spans+n > m.maxSpans || m.bytes+b > m.maxBytes) {
		m.dropOldestLocked()
	}
	m.entries[id] = &traceReadMemoEntry{read: r, src: src, at: m.now(), spans: n, bytes: b}
	m.order = append(m.order, id)
	m.spans += n
	m.bytes += b
}

// Bellek tahmini sabitleri — kaba ama üstten: Go dizgi başlığı 16 B,
// harita girdisi kova/başlık payı ~48 B, SpanRow yapısı ~0,5 KB.
const (
	estSpanRowBytes  = 512
	estMapEntryBytes = 48
	estMapBytes      = 48
	estUnknownBytes  = 256
	estAnyDepthMax   = 6
)

// estimateTraceReadBytes — SAF: span diliminin bellekteki yaklaşık boyutu.
func estimateTraceReadBytes(spans []chstore.SpanRow) int64 {
	var n int64
	for i := range spans {
		n += estimateSpanRowBytes(&spans[i])
	}
	return n
}

func estimateSpanRowBytes(sp *chstore.SpanRow) int64 {
	n := int64(estSpanRowBytes)
	for _, v := range []string{sp.TraceID, sp.SpanID, sp.ParentSpanID, sp.Name, sp.Kind, sp.ServiceName,
		sp.HostName, sp.StatusCode, sp.StatusMessage, sp.ScopeName, sp.DBSystem, sp.DBStatement,
		sp.HTTPMethod, sp.HTTPRoute, sp.PeerService, sp.DBInstance, sp.DBName, sp.DBStmtHash} {
		n += int64(len(v))
	}
	n += estimateStrMapBytes(sp.Attributes) + estimateStrMapBytes(sp.ResourceAttributes)
	n += estimateAnyBytes(sp.Events, 0)
	return n
}

func estimateStrMapBytes(m map[string]string) int64 {
	if m == nil {
		return 0
	}
	n := int64(estMapBytes)
	for k, v := range m {
		n += int64(estMapEntryBytes + len(k) + len(v))
	}
	return n
}

// estimateAnyBytes — JSON'dan çözülmüş olay değeri (CH yolu) için; tanınmayan
// tür (Tempo olay dilimi) sabit pay alır.
func estimateAnyBytes(v any, depth int) int64 {
	if depth > estAnyDepthMax {
		return estUnknownBytes
	}
	switch x := v.(type) {
	case nil:
		return 0
	case string:
		return int64(16 + len(x))
	case float64, bool, int, int64, uint64:
		return 16
	case []any:
		n := int64(24)
		for _, e := range x {
			n += 16 + estimateAnyBytes(e, depth+1)
		}
		return n
	case map[string]any:
		n := int64(estMapBytes)
		for k, e := range x {
			n += int64(estMapEntryBytes+len(k)) + estimateAnyBytes(e, depth+1)
		}
		return n
	case map[string]string:
		return estimateStrMapBytes(x)
	default:
		return estUnknownBytes
	}
}
