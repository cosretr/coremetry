package otlp

// server_log_guard.go — sunucu ajanı loglarının yönlendirmesi
// (docs/plans/server-logs-table-spec.md §2, §6).
//
// Karar kayıt başına ve yalnız İŞARETLİ kayıtta verilir; işaretsiz kayıt ve
// kapalı anahtar bugünkü tek çağrıya (ing.Logs.Add) düşer.
//
//	işaret + anahtar açık + tablo her replikada var → server_logs tüketicisi
//	aksi her durum                                  → logs tüketicisi
//
// Zaman damgası sınırı: saklama ufkundan eski ya da 1 günden fazla ilerideki
// kayıt server_logs'a YAZILMAZ (tek blokta çok sayıda partition açılmasın;
// saati yanlış sunucunun satırı yıllarca silinmeden durmasın) ama ATILMAZ da:
// bugünkü yola (`logs`) gider ve sayılır. Kuyruk sınırı dışında kayıp yok
// (operatör kararı).

import (
	"context"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/consumer"
)

const (
	// AgentKindAttr / ServerAgentKind — işaret. Tam eşitlik: aynı anahtarın
	// `collector` ve `collector-gateway` değerleri sunucu logu değildir.
	AgentKindAttr   = "coremetry.agent.kind"
	ServerAgentKind = "windows-agent"

	serverLogFutureSlack = 24 * time.Hour
	// serverLogHostCap — sayaç haritasının host tavanı (bellek sınırı).
	serverLogHostCap = 2000
)

// isServerLogResource — SAF: resource sunucu ajanı işaretli mi.
func isServerLogResource(attrs []*commonpb.KeyValue) bool {
	return attrStr(attrs, AgentKindAttr, "") == ServerAgentKind
}

// NewServerLogConsumer — server_logs'un KENDİ tüketicisi: kendi tamponu, bayt
// bütçesi ve işçileri. Span / metrik / log tüketicileriyle paylaştığı bir şey
// yok; dolması yalnız kendi kayıtlarını etkiler.
func NewServerLogConsumer(flushInterval time.Duration, workers int, flush func(context.Context, []*chstore.Log) error) *consumer.Consumer[*chstore.Log] {
	return consumer.NewSized(chstore.ServerLogsTable, consumer.Options{
		BatchSize:     20_000,
		BufferSize:    100_000,
		FlushInterval: flushInterval,
		Workers:       workers,
		ByteBudget:    64 << 20,
	}, chstore.LogApproxBytes, flush)
}

// serverLogRouter — yönlendirme sayaçları (pod-yerel, yeniden başlatmada sıfır).
type serverLogRouter struct {
	tooOld, future atomic.Uint64

	mu       sync.Mutex
	hosts    map[string]uint64
	overflow uint64 // tavan dolduktan sonra gelen yeni host'ların kayıtları
}

func (r *serverLogRouter) tally(host string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.hosts[host]; !ok {
		if len(r.hosts) >= serverLogHostCap {
			r.overflow++
			return
		}
		if r.hosts == nil {
			r.hosts = map[string]uint64{}
		}
	}
	r.hosts[host]++
}

// serverLogTime — zaman damgası kararı.
type serverLogTime int

const (
	serverLogTimeOK serverLogTime = iota
	serverLogTimeTooOld
	serverLogTimeFuture
)

// checkServerLogTime — SAF: uçlar dahil [now-retention, now+1 gün] geçerli.
func checkServerLogTime(ts, now time.Time, retention time.Duration) serverLogTime {
	switch {
	case ts.Before(now.Add(-retention)):
		return serverLogTimeTooOld
	case ts.After(now.Add(serverLogFutureSlack)):
		return serverLogTimeFuture
	}
	return serverLogTimeOK
}

// SetServerLogs — main bağlar; nil ise bütün loglar bugünkü yolda kalır.
func (ing *Ingester) SetServerLogs(c *consumer.Consumer[*chstore.Log]) { ing.ServerLogs = c }

// routeLog — addLog'un son adımı (pipeline kuralından SONRA). false = hedef
// tüketicinin tamponu dolu; çağıranın geri basınç sözleşmesi ikisinde de aynı.
func (ing *Ingester) routeLog(l *chstore.Log) bool {
	if !l.ServerLog || ing.ServerLogs == nil {
		return ing.Logs.Add(l)
	}
	st := chstore.CurrentServerLogs()
	if !st.Routing() {
		return ing.Logs.Add(l)
	}
	switch checkServerLogTime(l.Time, convertNow(), st.Retention) {
	case serverLogTimeTooOld:
		ing.serverLogs.tooOld.Add(1)
		return ing.Logs.Add(l)
	case serverLogTimeFuture:
		ing.serverLogs.future.Add(1)
		return ing.Logs.Add(l)
	}
	if !ing.ServerLogs.Add(l) {
		return false
	}
	ing.serverLogs.tally(l.HostName)
	return true
}

// ServerLogHostCount — bir sunucunun kabul edilen kayıt sayısı.
type ServerLogHostCount struct {
	Host    string `json:"host"`
	Records uint64 `json:"records"`
}

// ServerLogStats — bu podun server_logs sayaçları (süreç başından).
type ServerLogStats struct {
	Queued      int   `json:"queued"`
	Capacity    int   `json:"capacity"`
	Accepted    int64 `json:"accepted"`
	QueueFull   int64 `json:"queueFull"`
	WriteFailed int64 `json:"writeFailed"`
	// TooOld / Future — zaman damgası sınırı dışında: `logs` tablosuna gitti.
	TooOld uint64 `json:"tooOld"`
	Future uint64 `json:"future"`
	// Fallback — kabulden sonra tablo bulunamadı: `logs` tablosuna yazıldı.
	Fallback uint64 `json:"fallback"`
	// TopHosts — en çok kayıt yollayan 10 sunucu; HostOverflow tavan
	// dolduktan sonra gelen sunucuların toplam kaydı.
	TopHosts     []ServerLogHostCount `json:"topHosts"`
	HostOverflow uint64               `json:"hostOverflow"`
}

// Used — bu podda server_logs yoluna hiç kayıt uğradı mı.
func (s ServerLogStats) Used() bool {
	return s.Accepted > 0 || s.QueueFull > 0 || s.TooOld > 0 || s.Future > 0
}

// ServerLogStats — tüketici bağlı değilse sıfır.
func (ing *Ingester) ServerLogStats() ServerLogStats {
	out := ServerLogStats{TopHosts: []ServerLogHostCount{}}
	if ing == nil || ing.ServerLogs == nil {
		return out
	}
	c := ing.ServerLogs
	out.Queued, out.Capacity = c.QueueLen(), c.Capacity()
	out.Accepted, out.QueueFull, out.WriteFailed = c.Accepted(), c.Dropped(), c.WriteFailed()
	out.TooOld, out.Future = ing.serverLogs.tooOld.Load(), ing.serverLogs.future.Load()
	out.Fallback = chstore.ServerLogsFallbackRows()

	r := &ing.serverLogs
	r.mu.Lock()
	out.HostOverflow = r.overflow
	for h, n := range r.hosts {
		out.TopHosts = append(out.TopHosts, ServerLogHostCount{Host: h, Records: n})
	}
	r.mu.Unlock()
	sort.Slice(out.TopHosts, func(i, j int) bool {
		a, b := out.TopHosts[i], out.TopHosts[j]
		if a.Records != b.Records {
			return a.Records > b.Records
		}
		return a.Host < b.Host
	})
	out.TopHosts = out.TopHosts[:min(len(out.TopHosts), 10)]
	return out
}
