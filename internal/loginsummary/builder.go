package loginsummary

// builder.go — tur döngüsü + devre kesici (audit §5.1–§5.6).
//
// Yalnız LİDER çalıştırır (main.go: cache.NewLeaderHolder + isLeader). Her
// Step: CH sayıları (her tur, ~60 sn); VM halkası + endpoint sayısı + topoloji + CH boyutu
// (yavaş tur, ~5 dk). Arka uçlara yalnız arayüzle bağlıdır — testte sahteler.
// İstek yolu bu paketin hiçbir arka uç çağrısına gitmez.
//
// Başarısızlık kuralı: sayılar (hızlı) başarısızsa o alan nil olur ve cevaptan
// düşer; birikimli yapılar (halka, topoloji, boyut) son iyi hâlini korur.
// `state` yalnız "CH sayıları başarılı ve (VM kapalı ya da Q1 başarılı)" ise ok.

import (
	"context"
	"fmt"
	"log"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	// HTTPFamily — varsayılan histogram ailesi (chstore.ThroughputMetricDefault'ın kökü).
	HTTPFamily = "http_server_request_duration_seconds"

	DefaultFastEvery = 60 * time.Second
	DefaultSlowEvery = 5 * time.Minute

	vmQueryTimeout   = 5 * time.Second
	vmRecentWindow   = 15 * time.Minute
	vmChunksPerRound = 4
	breakerFailures  = 3
	breakerSkip      = 30 * time.Minute
	activityWindow   = 24 * time.Hour
	topoEdgeLimit    = 5000
)

// VMQueries — VM'e giden sabit ifadeler (kullanıcı girdisi yok). v0.10.1922 —
// p95 (süzgeçsiz histogram_quantile) KALDIRILDI: prod'da her denemede 5 sn
// zaman aşımı (vm_q3=15002ms). v0.10.1923 (operatör: "tek grafikte Kafka, gRPC,
// HTTP throughput") — gRPC ve Kafka hızı eklendi.
//
//   - gRPC: yeni semconv (rpc.server.call.duration) VARSA o, yoksa eski
//     (rpc.server.duration). `or` ile: ikisini birden yayan (semconv dup kipi)
//     servis çift sayılmaz. Eksi: ikisini ayrı ayrı yayan iki servis grubu
//     varsa yalnız yeni olanlar sayılır.
//   - Kafka: TÜKETİLEN mesaj/sn. v0.10.1925 (operatör-raporlu: login'de Kafka 0,
//     servis sayfalarında var) — servis sayfalarının prod'da çalışan metriği
//     OTel Java agent'ın `kafka_consumer_records_consumed_rate` GÖSTERGESİ
//     (Kafka'nın kendi ~30 sn ortalaması, rate() uygulanmaz; vmetrics/kafka.go
//     kuralı). 1923'ün `_total` sayacı + rate() 0 döndürüyordu. Önce istemci
//     düzeyi seri (`topic=""`; konu başına seriler aynı sayıyı tekrar eder),
//     yoksa tüm seriler, yoksa OTel mesajlaşma semconv.
type VMQueries struct {
	HTTPRate, HTTPSum, GRPCRate, KafkaRate string
}

// Queries — HTTP ailesi verilir (varsayılan HTTPFamily); gRPC ve Kafka ifadeleri sabit.
func Queries(family string) VMQueries {
	return VMQueries{
		HTTPRate: "sum(rate(" + family + "_count[5m]))",
		HTTPSum:  "sum(rate(" + family + "_sum[5m]))",
		GRPCRate: "sum(rate(rpc_server_call_duration_seconds_count[5m])) or sum(rate(rpc_server_duration_milliseconds_count[5m]))",
		KafkaRate: "sum(kafka_consumer_records_consumed_rate{topic=\"\"})" +
			" or sum(kafka_consumer_records_consumed_rate)" +
			" or sum(rate(messaging_client_consumed_messages_total[5m]))" +
			" or sum(rate(messaging_process_duration_seconds_count[5m]))",
	}
}

// Store — Builder'ın CH okuma yüzeyi (*chstore.Store bunu sağlar).
type Store interface {
	LoginSummaryCounts(ctx context.Context) (chstore.LoginCounts, error)
	CountCosreQuestions(ctx context.Context, since time.Time) (uint64, error)
	ReadSelfActivityTotals(ctx context.Context, from, to time.Time) (chstore.SelfActivityTotals, error)
	TotalUncompressedBytes(ctx context.Context) (uint64, error)
	TotalSpanRows(ctx context.Context) (uint64, error)
	CountLoginEndpoints(ctx context.Context) (uint64, error)
	CountLoginHosts(ctx context.Context) (uint64, error)
	ReadServiceTopologyAgg(ctx context.Context, from, to time.Time, limit int) ([]chstore.ServiceTopologyEdge, error)
	LoginDBNames(ctx context.Context, since time.Time, keys []string) (map[string]string, error)
	LoginServiceVolumes(ctx context.Context, since time.Time) (map[string]uint64, error)
}

var _ Store = (*chstore.Store)(nil)

// VM — VictoriaMetrics okuma yüzeyi.
type VM interface {
	Configured() bool
	QueryPromQLRange(ctx context.Context, query string, from, to time.Time, stepSeconds, maxDataPoints int) ([]chstore.SpanMetricSeries, error)
}

// Deps — Builder bağımlılıkları. Zorunlu: Store, Publish. Diğerleri isteğe bağlı.
type Deps struct {
	Store   Store
	VM      VM
	Now     func() time.Time
	Load    func() *Snapshot // mevcut anlık görüntü (Redis/bellek): tuz ve halka buradan devralınır
	Publish func(*Snapshot)
	NewSalt func() string
	Logf    func(format string, args ...any)
	// Enabled — özet paneli ayarı (branding.loginSummary). false → sayılar,
	// VM halkası, endpoint ve CH boyutu OKUNMAZ. nil = açık.
	Enabled func() bool
	// TopologyOn — branding.loginTopology != off. false → topoloji okunmaz ve
	// anlık görüntüden düşer. nil = açık. v0.10.1917: panelden BAĞIMSIZ —
	// panel kapalı, topoloji açıkken tur yalnız topolojiyi okur. İkisi de
	// kapalıysa tur HİÇ koşmaz (arka uç çağrısı yok, yayın yok).
	TopologyOn func() bool

	Family string // boşsa HTTPFamily
	// ServiceLabel — v0.10.1948: VM'de service.name etiketi (boşsa "service_name").
	ServiceLabel string
	FastEvery    time.Duration // boşsa 60 sn
	SlowEvery    time.Duration // boşsa 5 dk
}

// breaker — art arda 3 hatada 30 dk atlar.
type breaker struct {
	fails int
	until time.Time
}

func (b *breaker) allow(now time.Time) bool { return !now.Before(b.until) }

func (b *breaker) record(now time.Time, err error) {
	if err == nil {
		b.fails = 0
		return
	}
	b.fails++
	if b.fails >= breakerFailures {
		b.until = now.Add(breakerSkip)
		b.fails = 0
	}
}

// Builder — tek goroutine'den çağrılır (Run ya da test).
type Builder struct {
	d        Deps
	snap     *Snapshot
	lastSlow time.Time
	vmOK     bool // son yavaş turda VM Q1 başarılı mı (VM açıksa)
	br       map[string]*breaker
	timings  map[string]time.Duration
	// logState — son günlüğe yazılan durum (günlük: yavaş tur ya da durum değişimi).
	logState string
}

// New — Builder kurar.
func New(d Deps) *Builder {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.NewSalt == nil {
		d.NewSalt = NewSalt
	}
	if d.Logf == nil {
		d.Logf = log.Printf
	}
	if d.Family == "" {
		d.Family = HTTPFamily
	}
	if d.ServiceLabel == "" {
		d.ServiceLabel = "service_name"
	}
	if d.FastEvery <= 0 {
		d.FastEvery = DefaultFastEvery
	}
	if d.SlowEvery <= 0 {
		d.SlowEvery = DefaultSlowEvery
	}
	return &Builder{d: d, br: map[string]*breaker{"q1": {}, "q2": {}, "grpc": {}, "kafka": {}, "stars": {}}}
}

// Reset — liderlik kaybında çağrılır; sonraki Step anlık görüntüyü yeniden
// yükler (tuz ve halka başka pod'un yayınından devralınır).
func (b *Builder) Reset() {
	b.snap = nil
	b.lastSlow = time.Time{}
}

// Run — ctx bitene dek; lider olduğu sürece her FastEvery'de Step. Liderlik
// en çok 5 sn aralıkla yoklanır (edinimden sonra ilk tur FastEvery beklemez).
func (b *Builder) Run(ctx context.Context, isLeader func() bool) {
	check := b.d.FastEvery
	if check > 5*time.Second {
		check = 5 * time.Second
	}
	tick := time.NewTicker(check)
	defer tick.Stop()
	var last time.Time
	for {
		switch {
		case isLeader != nil && !isLeader():
			b.Reset()
			last = time.Time{}
		case last.IsZero() || time.Since(last) >= b.d.FastEvery:
			b.Step(ctx)
			last = time.Now()
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (b *Builder) timed(name string, start time.Time) {
	b.timings[name] += time.Since(start)
}

// Step — bir tur: anlık görüntüyü günceller ve yayınlar.
func (b *Builder) Step(ctx context.Context) {
	sumOn := b.d.Enabled == nil || b.d.Enabled()
	topoOn := b.d.TopologyOn == nil || b.d.TopologyOn()
	if !sumOn && !topoOn {
		return // panel ve topoloji kapalı: arka uç çağrısı yok, yayın yok
	}
	now := b.d.Now()
	b.timings = map[string]time.Duration{}
	if b.snap == nil {
		if b.d.Load != nil {
			b.snap = b.d.Load()
		}
		if b.snap == nil || b.snap.V != SnapshotVersion {
			b.snap = &Snapshot{V: SnapshotVersion}
		}
	}
	s := b.snap
	if s.Salt == "" {
		s.Salt = b.d.NewSalt()
	}

	// ── hızlı: CH sayıları (her tur; yalnız panel açıkken) ──
	countsOK := true
	if sumOn {
		t0 := time.Now()
		counts, err := b.d.Store.LoginSummaryCounts(ctx)
		b.timed("counts", t0)
		if err != nil {
			countsOK = false
		}
		s.SpansToday, s.TracesToday, s.Services = counts.Spans, counts.Traces, counts.Services

		s.Activity = nil
		t0 = time.Now()
		totals, aerr := b.d.Store.ReadSelfActivityTotals(ctx, now.Add(-activityWindow), now)
		b.timed("activity", t0)
		t0 = time.Now()
		cosre, cerr := b.d.Store.CountCosreQuestions(ctx, now.Add(-activityWindow))
		b.timed("cosre", t0)
		if aerr == nil && cerr == nil {
			s.Activity = &SnapActivity{Logins: totals.Logins, CosreQuestions: cosre}
		}
	} else {
		// Panel kapalı: panel alanları anlık görüntüde TUTULMAZ (bayat sayı yayılmasın).
		s.SpansToday, s.TracesToday, s.Services, s.Endpoints, s.Activity, s.CHBytes, s.Ring = nil, nil, nil, nil, nil, nil, nil
		s.SpansStored, s.Hosts = nil, nil
	}

	// ── yavaş: VM halkası + topoloji + CH boyutu (≈5 dk) ──
	slow := b.lastSlow.IsZero() || now.Sub(b.lastSlow) >= b.d.SlowEvery
	if slow {
		b.lastSlow = now
		b.slowRound(ctx, s, now, sumOn, topoOn)
	}

	state := StateOK
	vmOn := sumOn && b.d.VM != nil && b.d.VM.Configured()
	if !countsOK || (vmOn && !b.vmOK) {
		state = StateDegraded
	}
	s.State, s.CheckedAt, s.GeneratedAt = state, now.UnixMilli(), now.UnixMilli()

	pub := *s
	pub.Ring = s.Ring.Clone()
	if b.d.Publish != nil {
		b.d.Publish(&pub)
	}
	// Günlük: yalnız yavaş turda (≈5 dk) ya da durum değişince — dakikada bir
	// satır yazmaz.
	if slow || state != b.logState {
		b.logState = state
		b.logRound(state)
	}
}

func (b *Builder) slowRound(ctx context.Context, s *Snapshot, now time.Time, sumOn, topoOn bool) {
	if sumOn {
		b.panelSlow(ctx, s, now)
	}
	// topoloji (ayar off → okunmaz, anlık görüntüden düşer)
	if !topoOn {
		s.Topo = nil
		return
	}
	t0 := time.Now()
	edges, err := b.d.Store.ReadServiceTopologyAgg(ctx, now.Add(-topoWindowS*time.Second), now, topoEdgeLimit)
	b.timed("topology", t0)
	if err == nil {
		sil := PickSilhouette(edges, topoMaxNodes)
		// v0.10.1931 — veritabanı adı (db_summary_5m, son 1 sa). Hata: sistem
		// adında kalır (yumuşak; topoloji yine yayınlanır).
		// Yalnız siluette SEÇİLİ db'ler sorulur (≤ topoMaxNodes/6 = 60): test 4000,
		// prod 1300 servis — tüm instance'ları okumak ölçekle büyürdü.
		if keys := sil.DatabaseKeys(); len(keys) > 0 {
			t1 := time.Now()
			if names, nerr := b.d.Store.LoginDBNames(ctx, now.Add(-time.Hour), keys); nerr == nil {
				NameDatabases(&sil, names)
			}
			b.timed("db_names", t1)
		}
		s.Topo = BuildTopology(sil, s.Salt)
		// v0.10.1937 — tüm servisler: siluet dışındakiler adsız yıldız (MV, son
		// 15 dk). Hata: yıldızsız yayınlanır (yumuşak).
		if s.Topo != nil {
			t2 := time.Now()
			if vols, verr := b.d.Store.LoginServiceVolumes(ctx, now.Add(-topoWindowS*time.Second)); verr == nil {
				// v0.10.1948 (operatör: "service summary'den değil VictoriaMetrics'ten gelsin") —
				// servis LİSTESİ ClickHouse'tan (kim var), yoğunluk VM'deki istek hızından;
				// VM yok / hata → span sayısı (eski yol).
				if rates, ok := b.vmServiceRates(ctx, now); ok {
					vols = VolumesFromRates(vols, rates)
				}
				s.Topo.Stars = BuildStars(sil, edges, vols, topoMaxStars)
			}
			b.timed("stars", t2)
		}
	}
}

// panelSlow — yavaş turun panel kısmı: VM halkası, endpoint sayısı, CH boyutu.
func (b *Builder) panelSlow(ctx context.Context, s *Snapshot, now time.Time) {
	// VM halkası
	if b.d.VM != nil && b.d.VM.Configured() {
		if s.Ring == nil {
			s.Ring = NewRing()
		}
		nowSec := now.Unix()
		recentFrom := nowSec - nowSec%ringStepS - int64(vmRecentWindow/time.Second)
		q1ok := b.fetch(ctx, s.Ring, time.Unix(recentFrom, 0), now, now)
		b.vmOK = q1ok
		if q1ok {
			for _, c := range s.Ring.MissingChunks(nowSec, recentFrom, vmChunksPerRound) {
				if b.fetch(ctx, s.Ring, time.Unix(c, 0), time.Unix(c+ringChunkS, 0), now) {
					s.Ring.MarkFilled(c)
				}
			}
		}
		s.Ring.Trim(nowSec)
	} else {
		s.Ring = nil
		b.vmOK = false
	}

	// endpoint sayısı (son 1 saat, MV). Hata → alan düşer (eski değer taşınmaz).
	s.Endpoints = nil
	te := time.Now()
	if n, err := b.d.Store.CountLoginEndpoints(ctx); err == nil {
		s.Endpoints = &n
	}
	b.timed("endpoints", te)

	// CH boyutu
	t0 := time.Now()
	n, berr := b.d.Store.TotalUncompressedBytes(ctx)
	b.timed("bytes", t0)
	if berr == nil {
		s.CHBytes = &n
	}

	// v0.10.2165 — saklanan toplam span (operatör: sol alt satır "bugünkü" değil
	// "toplamı"). Sistem sayfasındaki SpansAllTime ile aynı sayı, tek küçük
	// metadata sorgusu. Hata → alan düşer (eski değer taşınmaz, uydurulmaz).
	s.SpansStored = nil
	ts := time.Now()
	if rows, err := b.d.Store.TotalSpanRows(ctx); err == nil {
		s.SpansStored = &rows
	}
	b.timed("spans_stored", ts)

	// host sayısı (varlık modeli). Hata ya da boş katman → alan düşer.
	s.Hosts = nil
	th := time.Now()
	if n, err := b.d.Store.CountLoginHosts(ctx); err == nil && n > 0 {
		s.Hosts = &n
	}
	b.timed("hosts", th)
}

// fetch — bir pencere için HTTP hızı (q1) + HTTP süre toplamı (q2) + gRPC +
// Kafka hızlarını çalıştırıp halkaya birleştirir. q1ok: HTTP hız sorgusu
// hatasız döndü (boş sonuç da başarıdır: aile yok). gRPC/Kafka hatası pencereyi
// düşürmez (kendi devre kesicileri var); metrik yoksa yalnız o çizgi çıkmaz.
func (b *Builder) fetch(ctx context.Context, ring *Ring, from, to, now time.Time) bool {
	q := Queries(b.d.Family)
	s1, ok := b.runQuery(ctx, "q1", q.HTTPRate, from, to, now)
	if !ok {
		return false
	}
	ring.MergeRate(s1, ProtoHTTP)
	if len(s1) > 0 {
		if s2, ok := b.runQuery(ctx, "q2", q.HTTPSum, from, to, now); ok {
			ring.MergeSum(s2)
		}
	}
	if sg, ok := b.runQuery(ctx, "grpc", q.GRPCRate, from, to, now); ok {
		ring.MergeRate(sg, ProtoGRPC)
	}
	if sk, ok := b.runQuery(ctx, "kafka", q.KafkaRate, from, to, now); ok {
		ring.MergeRate(sk, ProtoKafka)
	}
	return true
}

func (b *Builder) runQuery(ctx context.Context, name, query string, from, to, now time.Time) ([]chstore.SpanMetricSeries, bool) {
	br := b.br[name]
	if !br.allow(now) {
		return nil, false
	}
	qctx, cancel := context.WithTimeout(ctx, vmQueryTimeout)
	defer cancel()
	t0 := time.Now()
	res, err := b.d.VM.QueryPromQLRange(qctx, query, from, to, ringStepS, 0)
	b.timed("vm_"+name, t0)
	br.record(now, err)
	if err != nil {
		return nil, false
	}
	return res, true
}

func (b *Builder) logRound(state string) {
	keys := make([]string, 0, len(b.timings))
	for k := range b.timings {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sb strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&sb, " %s=%dms", k, b.timings[k].Milliseconds())
	}
	b.d.Logf("[login-summary] state=%s%s", state, sb.String())
}

// StarRateQueries — SAF (v0.10.1948): servis başına istek hızı. counters = HTTP
// (aile `_count`) + gRPC (yeni/eski semconv) + mesaj işleme sayaçlarının toplam
// hızı; kafka = istemci düzeyi Kafka tüketim hızı göstergesi (konu toplamı ile
// çift sayım olmasın diye topic="" — v0.10.1925 dersi).
func StarRateQueries(family, label string) (counters, kafka string) {
	names := family + "_count|rpc_server_call_duration_seconds_count|rpc_server_duration_milliseconds_count|messaging_process_duration_seconds_count"
	counters = "sum by (" + label + ") (rate({__name__=~\"" + names + "\"}[5m]))"
	kafka = "sum by (" + label + ") (kafka_consumer_records_consumed_rate{topic=\"\"})"
	return counters, kafka
}

// serviceOfGroupKey — SAF: VM grup anahtarından (`<etiket>="<değer>"`, bkz.
// vmetrics.labelSetGroupKey) servis adı; yoksa "".
func serviceOfGroupKey(key []string, label string) string {
	for _, kv := range key {
		if v, ok := strings.CutPrefix(kv, label+"="); ok {
			if u, err := strconv.Unquote(v); err == nil {
				return u
			}
			return strings.Trim(v, "\"")
		}
	}
	return ""
}

// VolumesFromRates — SAF (v0.10.1948): servis listesi CH'den (kim var), değer VM
// hızından: 1 + hız×1000 (VM'de serisi olmayan servis 1 = "sakin" ama GÖRÜNÜR).
func VolumesFromRates(list map[string]uint64, rates map[string]float64) map[string]uint64 {
	out := make(map[string]uint64, len(list))
	for name := range list {
		r := rates[name]
		if r < 0 || math.IsNaN(r) || math.IsInf(r, 0) {
			r = 0
		}
		out[name] = 1 + uint64(r*1000)
	}
	return out
}

// vmServiceRates — servis → istek hızı (req/s; Kafka mesaj/sn eklenir). VM
// yapılandırılmamış, kesici açık ya da sayaç sorgusu hata → ok=false (çağıran
// CH span sayısına düşer). Kafka sorgusu hatası yalnız o kolu düşürür.
func (b *Builder) vmServiceRates(ctx context.Context, now time.Time) (map[string]float64, bool) {
	if b.d.VM == nil || !b.d.VM.Configured() || !b.br["stars"].allow(now) {
		return nil, false
	}
	counters, kafka := StarRateQueries(b.d.Family, b.d.ServiceLabel)
	t0 := time.Now()
	defer b.timed("stars_vm", t0)
	read := func(q string) ([]chstore.SpanMetricSeries, error) {
		qctx, cancel := context.WithTimeout(ctx, vmQueryTimeout)
		defer cancel()
		return b.d.VM.QueryPromQLRange(qctx, q, now.Add(-5*time.Minute), now, 300, 2)
	}
	out := map[string]float64{}
	add := func(series []chstore.SpanMetricSeries) {
		for _, s := range series {
			name := serviceOfGroupKey(s.GroupKey, b.d.ServiceLabel)
			if name == "" || len(s.Points) == 0 {
				continue
			}
			if v := s.Points[len(s.Points)-1].Value; v > 0 && !math.IsNaN(v) && !math.IsInf(v, 0) {
				out[name] += v
			}
		}
	}
	series, err := read(counters)
	b.br["stars"].record(now, err)
	if err != nil {
		return nil, false
	}
	add(series)
	if ks, kerr := read(kafka); kerr == nil {
		add(ks)
	}
	return out, true
}
