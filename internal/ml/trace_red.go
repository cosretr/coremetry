package ml

// trace_red.go — ML trace T1: servis × endpoint gecikme (op_latency, yukarı;
// yavaş istek oranı + v0.10.2059 p95, tek olay),
// hata oranı (op_error_rate, yukarı), trafik düşüşü (throughput_drop, aşağı;
// tatilde aday değil). KAYNAK: VictoriaMetrics RED serileri (Collector'da
// tail sampling var → örneklenmiş span sayımından oran/gecikme HESAPLANMAZ;
// rollup yedeği YOK, VM yoksa dedektör sessiz ve bunu self-obs'a yazar).
// Aile pinleri anomaly.REDFamilyPins (HTTP / gRPC); etiket adları metrikten
// keşfedilir (saatte bir). Tik başına aile başına 3 gruplu sorgu (count,
// err, p95), topk yok; v0.10.2373: servis hata oranı için aile başına 2
// aralık sorgusu daha (1 dk'lık servis count/err, svc_error_rate.go);
// v0.10.2385: servis yanıt süresi için aile başına 1 anlık bucket sorgusu (5 dk
// taban) + dakika başına 1 anlık bucket sorgusu (svc_response_time.go). Seri
// ml_series'e (signal=trace), taban CH'den takvim
// sınıfı günler × ±1 saat, medyan+MAD (log ile aynı judge). Trafik tabanı
// (minBaselineRate) altındaki endpoint değerlendirilmez.
//
// Ertelenen (T1 notu): op_error_rate kanıtına ±5 dk exception ID + Oracle
// bağlamı referansı; BubbleUp özeti (mevcut rootcause_bubbleup) — dilim T1b.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/anomaly"
	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	detOpLatency      = "op_latency"
	detOpErrorRate    = "op_error_rate"
	detThroughputDrop = "throughput_drop"
	traceRouteCap     = 5000 // seri tavanı (5.000 servis×endpoint tahmini, audit §5)
	// opP95FloorMs — v0.10.2059 (Davis S1): p95 ölçüsünün mutlak tabanı;
	// altındaki yavaşlama (ör. 20→80 ms) olay değil.
	opP95FloorMs = 100
	// opP95Share — p95'in üstünde kalan istek payı (etkilenen tahmini).
	opP95Share = 0.05
)

var (
	svcLabelCandidates   = []string{"service_name", "service", "job", "app"}
	routeLabelCandidates = []string{"http_route", "rpc_method", "route", "url_path"}
)

type traceFamilyLabels struct {
	svc, route, status string
	at                 time.Time
	ok                 bool
	// failed — v0.10.2588: keşif sorgusu hata verdi (etiket yok, ok=false).
	// Saatlik değil famDiscoveryRetry sonra yeniden denenir.
	failed bool
}

// famDiscoveryRetry — v0.10.2588: başarısız etiket keşfinin yeniden deneme
// aralığı. Eskiden boş sonuç 1 SAAT önbellekte kalıyordu: prod'da HTTP
// histogramının keşfi bir kez zaman aşımına düşünce (Settings › ML "HTTP
// sunucu: Ölçülemedi") yanıt süresi / uç nokta dedektörleri bir saat —
// tekrarlarsa sürekli — HİÇ İZ BIRAKMADAN kör kalıyordu (gRPC ailesi
// çözüldüğü için tik hata da vermiyordu; operatör: login yavaşlaması
// Problem açmadı, 2026-12-06).
const famDiscoveryRetry = time.Minute

// fresh — SAF: önbellekteki keşif hâlâ kullanılabilir mi.
func (fl traceFamilyLabels) fresh(now time.Time) bool {
	ttl := time.Hour
	if fl.failed {
		ttl = famDiscoveryRetry
	}
	return now.Sub(fl.at) < ttl
}

// discoverFamilyLabels — SAF olmayan ortak keşif (TraceRED ve Volume): önbellek
// tazeyse onu döner; değilse keşfeder. Hata: son İYİ keşif varsa o kullanılır
// (bayat, bir sonraki tikte yeniden denenir), yoksa başarısız kayıt
// famDiscoveryRetry süresince tutulur. err tanı içindir (Unmeasured notu).
func discoverFamilyLabels(ctx context.Context, vm anomaly.REDVM, pin anomaly.REDFamilyPin, from, to time.Time,
	cached traceFamilyLabels, haveCached bool) (fl traceFamilyLabels, store bool, err error) {
	if haveCached && cached.fresh(time.Now()) {
		return cached, false, nil
	}
	names, _, err := vm.MetricLabelNamesIn(ctx, REDDiscoveryMetric(pin), from, to) // v0.10.2390: sorguların adaylarıyla aynı aile
	if err != nil {
		if haveCached && cached.ok {
			return cached, false, err // bayat ama iyi; önbelleğe dokunma → sonraki tik yeniden dener
		}
		return traceFamilyLabels{at: time.Now(), failed: true}, true, err
	}
	return pickTraceLabels(names, vm.MetricLabelMap().Service, pin), true, nil
}

type TraceRED struct {
	mu     sync.Mutex
	labels map[string]traceFamilyLabels // family id → keşfedilen etiketler
	daily  map[string]int
	day    string
	// impactNote — v0.10.2373: son tikte servis hata oranının 1 dk'lık sorgusu
	// düştüyse gerekçe (tik durumunda "ölçülemedi"); başarıda boş.
	impactNote string
	// v0.10.2377 (I2) — dakikalık yoklamanın durumu (svc_error_rate.go):
	// impBase = son tikin servis başına taban özeti (impBaseAt = o tikin anı);
	// probeAgg = yoklamanın 1 dk'lık satırları, probeEnd pencere bitişi (unix sn).
	impBase   map[string]svcBase
	impBaseSM map[string]svcBase // spanmetrics kolu (svc_error_source.go)
	impBaseAt time.Time
	probeAgg  *svcAgg
	probeEnd  int64
	// v0.10.2385 (I4) — servis yanıt süresi (svc_response_time.go): rtMin =
	// alınmış 1 dk'lık dakikalar (dakika başı → aile sırası → servis → nokta);
	// rtBase = son tikin servis başına taban özeti (rtBaseAt = o tikin anı);
	// rtNote = son tikin "ölçülemedi" notu; rtBlindFrom = son tikte
	// ölçülemeyen ilk aile sırası (−1 = yok), rtRan = dedektör en az bir tik koştu.
	rtMin map[int64]map[int]map[string]rtPoint
	// Tam okuma (svc_whole.go): svcNames = aile sırası → 5 dk'lık cevaptaki
	// servisler; rtCuts = sorgu anahtarı → bölme; since = ayar anahtarı → MLFullSince.
	svcNames    map[int][]string
	rtCuts      map[string][]SvcCut
	since       map[string]time.Time
	rtBase      map[string]rtBase
	rtBaseAt    time.Time
	rtNote      string
	rtBlindFrom int
	rtRan       bool
	// v0.10.2390 — aile keşfedildi ama sorguları seri döndürmüyor (famEmpty):
	// empty = aile → ardışık boş kova sayacı; emptyNote = dedektör → not.
	empty     map[string]famEmpty
	emptyNote map[string]string
	// discErr — v0.10.2588: aile → son etiket keşfi hatası (yalnız hatalıyken).
	discErr map[string]string
	// famMiss — aile → son tikte ölçülemeyen ölçüler (trace_red_isolation.go).
	famMiss map[string]famMiss
	// impBlind — son tikte 1 dk'lık servis hata oranı sorgusu düştü ya da
	// atlandı: svc_error_rate'in açık koşusu kaçırma saymaz (opRunBlind).
	impBlind bool
	// epBlind — uç nokta penceresi son tikte ölçülemeyen aileler; dsBlind /
	// tailBlind — gölge downstream ve tail sorguları düştü ya da atlandı.
	epBlind            map[string]bool
	dsBlind, tailBlind bool
	// tailNote — v0.10.2590: endpoint_tail gölge geçişinin son sorgu notu.
	tailNote string
	// v0.10.2474 — uç nokta etki olayı (endpoint_impact.go): epMin = alınmış 1 dk
	// satırları (dakika başı → aile sırası → satırlar; yalnız adaylar);
	// epCands = son tikin adayları + taban özeti (epCandsAt = o tikin anı);
	// epNote = son tikin "ölçülemedi" notu.
	epMin     map[int64]map[int]epFamMin
	epCands   map[epKey]epBase
	epCandsAt time.Time
	epNote    string
	// v0.10.2577 — epPool = pencere bitişi (epPoolEnd) başına aile → uç nokta
	// → 5 dakikalık HAVUZ yüzdelikleri [p50, p90] (ms); yalnız son bitiş saklanır.
	epPool    map[int]map[epKey][2]float64
	epPoolEnd int64
	// impact_gap.go — cover: dedektör → yargılanan son an ve bekleyen aralıklar;
	// late: sonradan bulunan, bitmiş olaylar (recorder tik sonunda alır).
	cover map[string]*impactCover
	late  []chstore.MLEvent
}

// famEmptyBuckets — keşfedilmiş ailenin count sorgusu art arda bu kadar KOVA
// boş dönerse not düşülür (varsayılan kovayla 15 dk). Kova sayılır, tik değil:
// erken tik aynı kovayı yeniden sorar, sayacı ilerletmez.
const famEmptyBuckets = 3

// famEmpty — bir ailenin "keşfedildi ama boş" durumu.
type famEmpty struct {
	n      int   // art arda boş kova
	bucket int64 // sayılan son kova (unix sn)
}

// next — SAF: bu kovanın gözlemi (rows = count sorgusunun satır sayısı).
// Seri dönerse sayaç sıfırlanır; aynı kova iki kez sayılmaz.
func (e famEmpty) next(bucket int64, rows int) famEmpty {
	if rows > 0 {
		return famEmpty{bucket: bucket}
	}
	if bucket == e.bucket && e.n > 0 {
		return e
	}
	return famEmpty{n: e.n + 1, bucket: bucket}
}

// flagged — SAF: eşik aşıldı mı.
func (e famEmpty) flagged() bool { return e.n >= famEmptyBuckets }

// famEmptyLabel — SAF: notta ailenin adı.
func famEmptyLabel(id string) string {
	if id == "http" {
		return "HTTP"
	}
	return "gRPC (" + id + ")"
}

// famEmptyNote — SAF: boş dönen aileler → durum notu ("" = yok). measured: en
// az bir aile seri döndürdü (dedektörler kısmen ölçüyor).
func famEmptyNote(empty []string, measured bool) string {
	if len(empty) == 0 {
		return ""
	}
	labels := make([]string, len(empty))
	for i, id := range empty {
		labels[i] = famEmptyLabel(id)
	}
	why := strings.Join(labels, ", ") + " ailesi keşfedildi ama sorgular seri döndürmüyor"
	if measured {
		return "kısmen ölçülüyor: " + why
	}
	return "ölçülemedi: " + why
}

// observeFamily — tikin count sorgusu sonucu (backoff atlaması ve hata
// ÇAĞIRMAZ: sayaç ne ilerler ne sıfırlanır). Eşiğe varışta ve düzelmede BİR
// log satırı.
func (d *TraceRED) observeFamily(id string, bucket int64, rows int) {
	d.mu.Lock()
	if d.empty == nil {
		d.empty = map[string]famEmpty{}
	}
	prev := d.empty[id]
	cur := prev.next(bucket, rows)
	d.empty[id] = cur
	d.mu.Unlock()
	switch {
	case cur.flagged() && !prev.flagged():
		log.Printf("[ml] trace_red: %s ailesi keşfedildi ama sorgular seri döndürmüyor (%d kovadır; metrik yazımı / etiket keşfi kontrol edilmeli)", famEmptyLabel(id), cur.n)
	case prev.flagged() && !cur.flagged():
		log.Printf("[ml] trace_red: %s ailesi yeniden seri döndürüyor", famEmptyLabel(id))
	}
}

// setEmptyNote — tik sonu: boş aileler → açık trace dedektörlerinin notu.
// seen = bu tikte keşfedilmiş aileler (keşiften düşen ailenin sayacı silinir).
func (d *TraceRED) setEmptyNote(seen map[string]bool, cfg chstore.MLConfig) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var empty []string
	measured := false
	for _, pin := range anomaly.REDFamilyPins() {
		e, ok := d.empty[pin.ID]
		switch {
		case !seen[pin.ID]:
			delete(d.empty, pin.ID)
		case ok && e.flagged():
			empty = append(empty, pin.ID)
		case ok && e.n == 0:
			measured = true
		}
	}
	d.emptyNote = nil
	note := famEmptyNote(empty, measured)
	if note == "" {
		return
	}
	d.emptyNote = map[string]string{}
	for _, det := range []string{detOpLatency, detOpErrorRate, detThroughputDrop, detSvcErrorRate, detSvcResponseTime, detEndpointImpact} {
		if cfg.DetectorOn(det) {
			d.emptyNote[det] = note
		}
	}
}

// Unmeasured — v0.10.2373 (unmeasuredReporter, dependency.go emsali): 1 dk'lık
// servis sorgusu düştüğünde YALNIZ svc_error_rate "ölçülemedi" görünür.
func (d *TraceRED) Unmeasured() map[string]string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.impactNote == "" && d.rtNote == "" && d.epNote == "" && d.tailNote == "" && len(d.emptyNote) == 0 && len(d.discErr) == 0 && len(d.famMiss) == 0 {
		return nil
	}
	out := map[string]string{}
	for det, note := range d.emptyNote { // v0.10.2390; sorgu hatası notu (aşağıda) önceliklidir
		out[det] = note
	}
	missNotes := famMissNotes(d.famMiss)
	for det, note := range missNotes {
		out[det] = note
	}
	// v0.10.2588 — etiket keşfi hatası: aile sessizce atlanmasın (prod: HTTP
	// keşfi düştü, gRPC çözüldüğü için tik hata vermedi, dedektörler iz
	// bırakmadan kördü). Boş-seri notunun üstüne yazar; sorgu hataları aşağıda.
	stale := map[string]bool{}
	for id := range d.discErr {
		stale[id] = d.labels[id].ok
	}
	if note := discoveryNote(d.discErr, stale); note != "" {
		for _, det := range []string{detOpLatency, detOpErrorRate, detThroughputDrop, detSvcErrorRate, detSvcResponseTime, detEndpointImpact} {
			out[det] = note
			if m := missNotes[det]; m != "" { // başka ailenin düşen ölçüsü örtülmesin
				out[det] += "; " + m
			}
		}
	}
	if d.impactNote != "" {
		out[detSvcErrorRate] = d.impactNote
	}
	if d.rtNote != "" { // v0.10.2385 (I4)
		out[detSvcResponseTime] = d.rtNote
	}
	if d.epNote != "" { // v0.10.2474
		out[detEndpointImpact] = d.epNote
	}
	if d.tailNote != "" { // v0.10.2590
		out[detEndpointTail] = d.tailNote
	}
	return out
}

// setImpactNote — son tikin 1 dk'lık sorgu hatası (nil = temiz).
func (d *TraceRED) setImpactNote(err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err == nil {
		d.impactNote = ""
		return
	}
	d.impactNote = "ölçülemedi: " + truncRunes(err.Error(), 160)
}

func NewTraceRED() *TraceRED {
	return &TraceRED{labels: map[string]traceFamilyLabels{}, daily: map[string]int{}}
}

func (d *TraceRED) Name() string { return "trace_red" }

func (d *TraceRED) Enabled(cfg chstore.MLConfig) bool {
	return cfg.DetectorOn(detOpLatency) || cfg.DetectorOn(detOpErrorRate) || cfg.DetectorOn(detThroughputDrop) ||
		cfg.DetectorOn(detSvcErrorRate) || // v0.10.2077: servis hata oranı aynı count/err satırlarından
		cfg.DetectorOn(detSvcResponseTime) || // v0.10.2385: servis yanıt süresi aynı aile pinlerinden
		cfg.DetectorOn(detEndpointImpact) // v0.10.2474: uç nokta etki olayı aynı aile pinlerinden
}

// ── saf parçalar ─────────────────────────────────────────────

// pickLabel — SAF: aday sırasına göre ilk mevcut etiket.
func pickLabel(have []string, candidates []string) string {
	set := map[string]bool{}
	for _, h := range have {
		set[h] = true
	}
	for _, c := range candidates {
		if c != "" && set[c] {
			return c
		}
	}
	return ""
}

// traceQueries — SAF: aile için (count, err, p95) PromQL. win = kova.
func traceQueries(pin anomaly.REDFamilyPin, svc, route, status string, winSec int) (count, errq, p95 string) {
	by := fmt.Sprintf("%s, %s", svc, route)
	w := fmt.Sprintf("%ds", winSec)
	count = fmt.Sprintf("sum by (%s) (rate(%s[%s]))", by, redSel(pin, partCount), w)
	errq = fmt.Sprintf("sum by (%s) (rate(%s[%s]))", by, redSel(pin, partCount, mRe(status, pin.ServerErr)), w)
	p95 = fmt.Sprintf("histogram_quantile(0.95, sum by (%s, le) (rate(%s[%s])))", by, redSel(pin, partBucket), w)
	return
}

// slowShareQuery — SAF (B2): isteklerin ≤ slow eşiğinde kalan payı
// (MetricsQL histogram_share; VM kaynağı). slow_ratio = 1 − pay.
func slowShareQuery(pin anomaly.REDFamilyPin, svc, route string, winSec int, slowSec float64) string {
	return fmt.Sprintf("histogram_share(%g, sum by (%s, %s, le) (rate(%s[%ds])))", pinSlowLe(pin, slowSec), svc, route, redSel(pin, partBucket), winSec)
}

// slowAffected — SAF: kovada etkilenen istek ≈ oran × istek/sn × kova sn.
func slowAffected(ratio, ratePerSec float64, bucketSec int) float64 {
	return ratio * ratePerSec * float64(bucketSec)
}

// opLatencyMeasure — SAF (v0.10.2059, Davis S1): op_latency'nin bu kovadaki
// ölçüsü: "p95" | "slow" | "" (olay yok). Aynı endpoint için TEK olay; ikisi
// de ateşlerse p95 (50→400 ms gibi saniye altı sıçramayı da gören ölçü).
// p95 kapıları B2 gürültüsüne karşı (v0.10.1769: tek tük yavaş istek
// "normalin 164×" açıyordu): p95 ≥ opP95FloorMs ve p95'in temsil ettiği
// istek (%5 × istek/sn × kova) ≥ minAffectedRequests. Ek VM sorgusu yok:
// p95 zaten tik başına sorgulanıyor (aile başına 4 sorgu, değişmedi).
func opLatencyMeasure(slow Judgement, slowAff float64, p95 Judgement, ratePerSec float64, cfg chstore.MLConfig) string {
	minAff := float64(cfg.MinAffectedRequests)
	if p95.Fire && p95.Observed >= opP95FloorMs && slowAffected(opP95Share, ratePerSec, cfg.BucketSec) >= minAff {
		return "p95"
	}
	if slow.Fire && slowAff >= minAff {
		return "slow"
	}
	return ""
}

// isChronic — SAF: son 7 günde ≥ K epizot → kronik.
func isChronic(episodes, k int) bool { return k > 0 && episodes >= k }

// groupKeyLabels — SAF: vmetrics GroupKey ("k=\"v\"" sıralı) → map.
func groupKeyLabels(gk []string) map[string]string {
	out := make(map[string]string, len(gk))
	for _, kv := range gk {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if u, err := strconv.Unquote(v); err == nil {
			v = u
		}
		out[k] = v
	}
	return out
}

// tracePart — ml_series part: endpoint + ölçü.
func tracePart(route, measure string) string { return route + "|" + measure }

func splitTracePart(part string) (route, measure string) {
	i := strings.LastIndex(part, "|")
	if i < 0 {
		return part, ""
	}
	return part[:i], part[i+1:]
}

// ── tik ──────────────────────────────────────────────────────

func (d *TraceRED) dayCap(det string, cfg chstore.MLConfig, now time.Time) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	day := now.Format("2006-01-02")
	if d.day != day {
		d.day, d.daily = day, map[string]int{}
	}
	if d.daily[det] >= cfg.DailyEventCap {
		return false
	}
	d.daily[det]++
	return true
}

// pickTraceLabels — SAF: keşfedilen etiket adlarından servis/route/durum
// etiketi (canlı tik ve v0.10.1815 baseline geçmiş doldurma ortak).
func pickTraceLabels(names []string, svcLabel string, pin anomaly.REDFamilyPin) traceFamilyLabels {
	fl := traceFamilyLabels{at: time.Now()}
	fl.svc = pickLabel(names, append([]string{svcLabel}, svcLabelCandidates...))
	fl.route = pickLabel(names, routeLabelCandidates)
	fl.status = pickLabel(names, pin.StatusLabels)
	fl.ok = fl.svc != "" && fl.route != "" && fl.status != ""
	return fl
}

func (d *TraceRED) familyLabels(ctx context.Context, vm anomaly.REDVM, pin anomaly.REDFamilyPin, from, to time.Time) traceFamilyLabels {
	d.mu.Lock()
	cached, ok := d.labels[pin.ID]
	d.mu.Unlock()
	fl, store, err := discoverFamilyLabels(ctx, vm, pin, from, to, cached, ok)
	d.mu.Lock()
	if store {
		d.labels[pin.ID] = fl
	}
	if d.discErr == nil {
		d.discErr = map[string]string{}
	}
	switch {
	case err != nil:
		d.discErr[pin.ID] = truncRunes(err.Error(), 160)
	case store || fl.ok:
		delete(d.discErr, pin.ID)
	}
	d.mu.Unlock()
	return fl
}

// discoveryNote — SAF: başarısız keşif(ler) → dedektör notu ("" = yok). stale:
// son iyi keşifle sürüyor (kısmen ölçülüyor) mu.
func discoveryNote(errs map[string]string, stale map[string]bool) string {
	if len(errs) == 0 {
		return ""
	}
	ids := make([]string, 0, len(errs))
	for id := range errs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	parts := make([]string, 0, len(ids))
	allStale := true
	for _, id := range ids {
		parts = append(parts, famEmptyLabel(id)+": "+errs[id])
		allStale = allStale && stale[id]
	}
	head := "ölçülemedi: etiket keşfi başarısız — "
	if allStale {
		head = "kısmen ölçülüyor: etiket keşfi başarısız, son başarılı keşifle sürüyor — "
	}
	return head + strings.Join(parts, "; ")
}

// traceStore — tikin ClickHouse yüzü (*chstore.Store).
type traceStore interface {
	InsertMLSeries(ctx context.Context, rows []chstore.MLSeriesRow) error
	MLSeriesRecent(ctx context.Context, signal string, parts []string, partPrefix, partSuffix string, since time.Time, targetSec int) (map[string][]chstore.MLPoint, error)
	MLBaseline(ctx context.Context, req chstore.MLBaselineRequest) (chstore.MLBaselineSeries, error)
	MLEpisodeCounts(ctx context.Context, detector string, since time.Time) (map[string]int, error)
	MLFullSince(ctx context.Context, key string, first time.Time) (time.Time, error)
	AnomalySensitivityForDetectors() chstore.AnomalySensitivityConfig
}

func (d *TraceRED) Tick(ctx context.Context, deps Deps, cfg chstore.MLConfig, now time.Time) ([]chstore.MLEvent, error) {
	return d.tick(ctx, deps, deps.Store, cfg, now)
}

func (d *TraceRED) tick(ctx context.Context, deps Deps, store traceStore, cfg chstore.MLConfig, now time.Time) ([]chstore.MLEvent, error) {
	if deps.VM == nil || !deps.VM.Configured() {
		return nil, fmt.Errorf("VictoriaMetrics yapılandırılmamış: trace ML sessiz (tail sampling nedeniyle rollup kullanılmaz)")
	}
	bucket := time.Duration(cfg.BucketSec) * time.Second
	last := lastCompleteBucket(now, cfg.BucketSec, cfg.IngestLagSec)
	from := last.Add(-time.Duration(cfg.DwellBuckets+1) * bucket)
	to := last.Add(bucket)
	series := map[string]map[int64]float64{} // key(service, part) → bucket → değer
	put := func(svc, part string, t int64, v float64) {
		k := chstore.MLSeriesKey(svc, part)
		if series[k] == nil {
			if len(series) >= traceRouteCap*3 {
				return
			}
			series[k] = map[int64]float64{}
		}
		series[k][t] = v
	}
	families := 0
	// v0.10.2219 (H3): servis × route serisini hangi aile/etiketlerin
	// ürettiği — olay kaydının seri ifadesi için kanıta yazılır.
	srcOf := map[string]map[string]any{}
	// v0.10.2221 (H5): hata oranı serisinin aile/etiketleri (err satırı).
	errOf := map[string]map[string]any{}
	famOf := map[int]map[string]any{}
	cntOf := map[string]map[string]any{}
	agg := newSvcAgg() // v0.10.2077: servis düzeyi count/err (ek sorgu yok; 5 dk taban serisi)
	// v0.10.2373 (I3): servis hata oranının 1 dk'lık örnekleri (aile başına 2
	// aralık sorgusu). Hatası YALITILIR: tik düşmez, hata tik hatası olarak
	// DÖNMEZ (dönseydi aile "kör" sayılır, işlem düzeyi dedektörlerin kapanması
	// gereken açık koşuları da tutulurdu). Yalnız svc_error_rate o tik sessiz
	// kalır ve "ölçülemedi" görünür (Unmeasured); kendi backoff anahtarı
	// (impact:<aile>) işlem düzeyi sorguları da bekletmez.
	// v0.10.2377 (I2): sorgu aile döngüsünden sonra TEK yerde (impactMinutes);
	// yoklama aynı pencere bitişi için satırları aldıysa yeniden sorulmaz.
	impAgg, impEnd := newSvcAgg(), svcImpactEnd(now, cfg.IngestLagSec)
	var impErr error
	impMissed := false
	var impFams []impFam
	miss, measured := map[string]famMiss{}, false
	var famErr, svcBaseErr error
	errTrusted := true // svc_whole.go: eski hata tabanı güvenilir mi
	for fi, pin := range anomaly.REDFamilyPins() {
		fl := d.familyLabels(ctx, deps.VM, pin, from, to)
		if !fl.ok {
			if why := d.discoveryErr(pin.ID); why != "" {
				miss[pin.ID] = famMiss{missDiscovery: why} // etiketsiz aile ≠ okunamayan aile
				errTrusted = false
			}
			continue
		}
		families++
		famOf[fi] = map[string]any{"redFamily": pin.ID, "svcLabel": fl.svc, "statusLabel": fl.status}
		cq, eq, pq := traceQueries(pin, fl.svc, fl.route, fl.status, cfg.BucketSec)
		scale := pinMsScale(pin)
		sq := slowShareQuery(pin, fl.svc, fl.route, cfg.BucketSec, cfg.SlowRequestSec)
		svcRead := svcBaseReads{}
		// Aile yalıtımı (trace_red_isolation.go): bir ailenin düşen ölçüsü ne
		// öteki aileleri ne de aynı ailenin öteki ölçülerini susturur.
		fm, ferr := runFamilyQueries(ctx, deps, pin, []famMeasureQuery{{cq, "count"}, {eq, "err"}, {pq, "p95"}, {sq, "slow"}}, to, now, func(x famMeasureQuery, rows []chstore.SpanMetricSeries) {
			if x.measure == "count" { // v0.10.2390: keşfedildi ama boş mu
				measured = true
				d.observeFamily(pin.ID, last.Unix(), len(rows))
			}
			for _, r := range rows {
				lb := groupKeyLabels(r.GroupKey)
				svc, route := lb[fl.svc], lb[fl.route]
				v, ok := instantValue(r)
				if svc == "" || route == "" || !ok {
					continue
				}
				if x.measure == "p95" {
					v *= scale
				}
				if x.measure == "slow" {
					v = math.Max(0, 1-v) // pay → yavaş istek oranı
				}
				put(svc, tracePart(route, x.measure), last.Unix(), v)
				if x.measure == "p95" || x.measure == "slow" {
					srcOf[chstore.MLSeriesKey(svc, route)] = map[string]any{"redFamily": pin.ID, "svcLabel": fl.svc, "routeLabel": fl.route}
				}
				if x.measure == "count" { // v0.10.2222 (H6): throughput serisinin aile/etiketleri
					cntOf[chstore.MLSeriesKey(svc, route)] = map[string]any{"redFamily": pin.ID, "svcLabel": fl.svc, "routeLabel": fl.route}
				}
				if x.measure == "err" {
					errOf[chstore.MLSeriesKey(svc, route)] = map[string]any{"redFamily": pin.ID, "svcLabel": fl.svc, "routeLabel": fl.route, "statusLabel": fl.status}
				}
			}
		}, svcRead)
		if len(fm) > 0 {
			miss[pin.ID] = fm
		}
		if famErr == nil {
			famErr = ferr
		}
		fam := impFam{idx: fi, pin: pin, fl: fl}
		impFams = append(impFams, fam)
		if err := svcRead.addTo(ctx, deps, fam, agg, to, last.Unix(), cfg, now); err != nil && svcBaseErr == nil {
			svcBaseErr = err
		}
		d.setSvcNames(fi, agg.services(fi))
		errTrusted = errTrusted && svcRead.errBaseTrusted()
	}
	d.setFamMiss(miss)
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("vm trace_red: %w", err)
	}
	// Route cevabı sığmadı, düştü ya da beklemede: servis düzeyi alarmlar kendi
	// sorgularıyla sürer (svc_whole.go holdRoutes). Eskiden yalnız sığmayan cevapta
	// sürüyordu; süre aşımında route sorgusunun bekleyişi onları da susturuyordu.
	svcOnly := !measured && families > 0 && (cfg.DetectorOn(detSvcErrorRate) || cfg.DetectorOn(detSvcResponseTime))
	if !measured && families > 0 && famErr == nil {
		famErr = fmt.Errorf("VM RED aileleri: %w", errFamWaiting)
	}
	if !measured && families > 0 && !svcOnly { // hiçbir aile ölçülemedi: tik hatası (aile kör)
		return nil, famErr
	}
	seenFam := make(map[string]bool, len(impFams))
	for _, f := range impFams {
		seenFam[f.pin.ID] = true
	}
	d.setEmptyNote(seenFam, cfg) // v0.10.2390
	if families == 0 {
		return nil, fmt.Errorf("VM'de RED ailesi/etiketi bulunamadı (servis, route, durum)")
	}
	if cfg.DetectorOn(detSvcErrorRate) {
		idep := deps
		idep.meter = newTickMeter() // atlama yalnız svc_error_rate'i kör yapar
		impAgg, impErr = d.impactMinutes(ctx, idep, impFams, impEnd, now)
		impMissed = impErr != nil || idep.meter.wasSkipped()
		d.setImpBlind(impMissed)
	}
	quiet := deps
	quiet.meter = nil // gölge sorguların atlaması aileyi kör işaretlemez
	// v0.10.2385 (I4): servis yanıt süresinin 5 dk taban serisi (aile başına 1
	// anlık bucket sorgusu, kendi backoff ailesi). Hatası yalıtılır: tik düşmez,
	// yalnız o kovanın taban örneği eksik kalır (svc_response_time.go). AYRI
	// haritada: route serilerinin tavanını (put) ve sayımını etkilemez.
	rtOn := cfg.DetectorOn(detSvcResponseTime)
	rtSeries := map[string]map[int64]float64{}
	var rtBaseErr error
	if rtOn {
		rtBaseErr = d.rtBaseSeries(ctx, deps, impFams, to, last.Unix(), cfg.BucketSec, rtSeries, now)
	} else {
		d.clearRT()
	}
	// v0.10.2474: uç nokta yanıt süresinin 5 dk taban serisi (seçili uç
	// noktalar; aile başına 1 anlık yüzdelik sorgusu, kendi backoff ailesi).
	// Hatası yalıtılır; AYRI haritada (route tavanını etkilemez).
	if svcOnly {
		d.holdRoutes(cfg, impFams, famErr)
	}
	epOn := cfg.DetectorOn(detEndpointImpact) && !svcOnly
	var epBaseErr error
	if epOn {
		epBaseErr = epBaseSeries(ctx, deps, impFams, epRates(series, last.Unix()), to, last.Unix(), cfg.BucketSec, rtSeries, now)
	} else if !svcOnly {
		d.clearEP()
	}
	tailOn := cfg.DetectorOn(detEndpointTail) && !svcOnly
	if tailOn { // v0.10.2590 — ratio_4xx tabanı (`<route>|4xx_ratio`)
		if err := tail4xxSeries(ctx, quiet, impFams, series, to, last.Unix(), cfg.BucketSec, rtSeries, now); err != nil {
			log.Printf("[ml] endpoint_tail 4xx taban sorgusu düştü (bu kovanın 4xx taban örneği yok): %v", err)
		}
	}
	// Gölge downstream sinyali: spanmetrics CLIENT çağrıları, tik başına TEK
	// aralık sorgusu; 5 dk taban serisi rtSeries'e (ml_series), 1 dk örnekleri dsMin'e.
	dsOn := cfg.DetectorOn(detSvcDownstream) && !svcOnly
	var dsMin map[string]map[int64]float64
	if dsOn {
		dsMin = d.downstreamFetch(ctx, quiet, impFams, last.Unix(), impEnd, cfg.BucketSec, rtSeries, now)
	}
	minute := map[string]map[int64]float64{} // servis × dakika başı (I3)
	svcFam := map[string]int{}               // servis → en yeni dakikanın ailesi (olay kaydı)
	svcSeries := map[string]map[int64]float64{}
	if cfg.DetectorOn(detSvcErrorRate) {
		agg.emit(svcSeries) // 5 dk taban serisi (ml_series); AYRI harita: route tavanını (put) doldurmasın
		svcFam = impAgg.emit(minute)
	}
	// hata ORANI serisi: err/count (count>0)
	for k, byB := range series {
		svc, part, _ := strings.Cut(k, "\x00")
		route, m := splitTracePart(part)
		if m != "err" {
			continue
		}
		cnt := series[chstore.MLSeriesKey(svc, tracePart(route, "count"))]
		for b, e := range byB {
			if c := cnt[b]; c > 0 {
				put(svc, tracePart(route, "err_ratio"), b, e/c)
			}
		}
	}
	var srows []chstore.MLSeriesRow
	for k, byB := range series {
		svc, part, _ := strings.Cut(k, "\x00")
		if _, m := splitTracePart(part); m == "err" {
			continue
		}
		for b, v := range byB {
			srows = append(srows, chstore.MLSeriesRow{Signal: chstore.MLSignalTrace, Service: svc, Part: part, Bucket: time.Unix(b, 0), BucketSec: uint32(cfg.BucketSec), Count: v})
		}
	}
	srows = append(srows, rowsFromSeries(chstore.MLSignalTrace, svcSeries, cfg.BucketSec)...)
	srows = append(srows, rowsFromSeries(chstore.MLSignalTrace, rtSeries, cfg.BucketSec)...) // v0.10.2385 (I4): `*|svc_p50` / `*|svc_p90`
	if err := store.InsertMLSeries(ctx, srows); err != nil {
		return nil, err
	}
	deps.meter.observeRows(srows)
	judged := len(series) + len(svcSeries)
	if svcOnly {
		judged += len(rtSeries) // ölçülen yalnız bu olabilir; 0 = aile kör sayılırdı
	}
	deps.countSeries(judged)
	// dwell geçmişi CH'den (instant sorgu yalnız son kovayı verir)
	if dwellFrom := last.Add(-time.Duration(cfg.DwellBuckets-1) * bucket); true {
		if hist, herr := store.MLSeriesRecent(ctx, chstore.MLSignalTrace, nil, "", "", dwellFrom, cfg.BucketSec); herr == nil {
			mergeHistory(series, hist, dwellFrom.Unix(), last.Unix())
		}
	}

	sens := store.AnomalySensitivityForDetectors()
	_, loc := calendarFor(sens) // v0.10.2066: mevsimsel dilim (Davis ile ortak)
	dates, class := baselineDates(last, cfg.BaselineDays, sens.Calendar, loc)
	h := last.In(loc).Hour()
	hf, ht := max(h-1, 0), min(h+1, 23)
	t0 := time.Now()
	breq := chstore.MLBaselineRequest{Signal: chstore.MLSignalTrace, Dates: dates, HourFrom: hf, HourTo: ht, TargetSec: cfg.BucketSec, TZ: loc.String(),
		Fresh: d.freshParts(ctx, store, cfg, errTrusted, last), SkipPrefix: depPartPrefix}
	base, err := store.MLBaseline(ctx, breq)
	global.lastCHMs.Store(time.Since(t0).Milliseconds())
	if err != nil {
		return nil, err
	}
	dwellStart := last.Add(-time.Duration(cfg.DwellBuckets-1) * bucket).Unix()
	// eksik veri: VM'de nokta yok (scrape boşluğu) ≠ 0 → kovası eksik seri değerlendirilmez
	curOf := func(k string) []float64 {
		cur, ok := dwellWindow(series[k], dwellStart, last.Unix(), int64(cfg.BucketSec), false)
		if !ok {
			return nil
		}
		return cur
	}
	off := isOffDay(class)
	episodes := map[string]int{}
	if cfg.DetectorOn(detOpLatency) {
		if ec, eerr := store.MLEpisodeCounts(ctx, detOpLatency, now.Add(-7*24*time.Hour)); eerr == nil {
			episodes = ec
		}
	}
	var evs []chstore.MLEvent
	if cfg.DetectorOn(detSvcErrorRate) {
		d.cacheImpactBase(base, now) // v0.10.2377 (I2): yoklamanın tabanı
		if impErr == nil && !d.errBaseReady(cfg.MinBaselineSamples) {
			// Taban yok = yargı yok: açık koşu "düzeldi" diye kapanmasın.
			impErr = fmt.Errorf("taban oluşuyor (hiçbir servisin yeterli taban örneği yok; en az %d gerekir)", cfg.MinBaselineSamples)
			d.setImpBlind(true)
		}
		var errEvs []chstore.MLEvent
		for _, ev := range d.svcImpactEvents(deps, minute, base, impEnd, cfg, class, now) {
			fi, ok := svcFam[ev.Service]
			if svcErrAltDriven(ev) { // spanmetrics kolu sürdü: seri ifadesi connector ailesinden
				fi, ok = smFamIdx, true
			}
			if ok && famOf[fi] != nil {
				ev.Evidence = mergeEvidence(ev.Evidence, famOf[fi]) // v0.10.2221 (H5)
				ev.Evidence = mergeEvidence(ev.Evidence, map[string]any{errSourceKey: errSourceOf(fi)})
			}
			errEvs = append(errEvs, ev)
		}
		if !impMissed { // ölçülemeyen süre varsa şimdi yargılanır (impact_gap.go)
			d.markJudged(detSvcErrorRate, impEnd.Unix())
			errEvs = d.errReplay(ctx, deps, impFams, famOf, errEvs, cfg, class, now)
		}
		evs = append(evs, errEvs...)
	} else {
		d.clearCover(detSvcErrorRate)
	}
	if dsOn { // gölge: downstream (CLIENT span) hata oranı — Problem / bildirim yok (svc_downstream.go)
		evs = append(evs, d.downstreamEvents(deps, dsMin, base, evs, impEnd, cfg, class, now)...)
	}
	if rtOn { // v0.10.2385 (I4): 1 dk örnek + etki kuralı; taban bu tikin okumasından
		evs = append(evs, d.rtTick(ctx, deps, impFams, base, famOf, impEnd, cfg, class, now, rtBaseErr)...)
	}
	// v0.10.2474: uç nokta etki olayı (yazdığı uç nokta için op_error_rate
	// olayı tik sonunda düşer: dedupeEndpointOps).
	if epOn {
		evs = append(evs, d.epTick(ctx, deps, impFams, base, famOf, impEnd, cfg, class, now, epBaseErr)...)
	}
	if tailOn { // v0.10.2590 — gölge (endpoint_tail.go); endpoint_impact'ten bağımsız
		evs = append(evs, d.tailTick(ctx, quiet, impFams, base, impEnd, cfg, class, now)...)
	} else if !svcOnly {
		d.mu.Lock()
		d.tailNote = ""
		d.mu.Unlock()
	}
	for k := range series {
		svc, part, _ := strings.Cut(k, "\x00")
		route, m := splitTracePart(part)
		if m != "count" {
			continue
		}
		// trafik tabanı: count tabanı medyanı eşiğin altındaysa endpoint değerlendirilmez
		cntBase := base[k]
		if med, _ := medianMAD(cntBase); len(cntBase) < cfg.MinBaselineSamples || med < cfg.MinBaselineRate/float64(cfg.BucketSec)*float64(cfg.BucketSec) {
			continue
		}
		if cfg.DetectorOn(detThroughputDrop) && !off {
			if j := judge(curOf(k), cntBase, cfg, false); j.Fire && j.Direction == "down" && (deps.extends(detThroughputDrop, svc, route) || d.dayCap(detThroughputDrop, cfg, now)) {
				ev := d.event(detThroughputDrop, svc, route, j, last, cfg, class)
				if src := cntOf[chstore.MLSeriesKey(svc, route)]; src != nil {
					ev.Evidence = mergeEvidence(ev.Evidence, src) // v0.10.2222 (H6)
				}
				evs = append(evs, ev)
			}
		}
		if cfg.DetectorOn(detOpLatency) {
			// B2: yavaş istek oranı + mutlak etkilenen istek eşiği; v0.10.2059
			// (Davis S1) yanında p95 — aynı olay kimliği, tek olay
			// (opLatencyMeasure). Kronik desen (≥K epizot / 7 g) tek kayıt.
			sk := chstore.MLSeriesKey(svc, tracePart(route, "slow"))
			pk := chstore.MLSeriesKey(svc, tracePart(route, "p95"))
			c2 := cfg
			c2.MinBaselineRate = 0
			j := judge(curOf(sk), base[sk], c2, true)
			rate := series[k][last.Unix()]
			affected := slowAffected(j.Observed, rate, cfg.BucketSec)
			jp := judge(curOf(pk), base[pk], c2, true)
			if m := opLatencyMeasure(j, affected, jp, rate, cfg); m != "" && (deps.extends(detOpLatency, svc, route) || d.dayCap(detOpLatency, cfg, now)) {
				var ev chstore.MLEvent
				if m == "p95" {
					ev = d.event(detOpLatency, svc, route, jp, last, cfg, class)
					ev.Evidence = mergeEvidence(ev.Evidence, map[string]any{"measure": "p95", "unit": "ms", "slowSec": cfg.SlowRequestSec,
						"slowRatio": series[sk][last.Unix()], "episodes7d": episodes[chstore.MLSeriesKey(svc, route)]})
				} else {
					ev = d.event(detOpLatency, svc, route, j, last, cfg, class)
					ev.Evidence = mergeEvidence(ev.Evidence, map[string]any{"measure": "slow_ratio", "slowSec": cfg.SlowRequestSec, "affected": math.Round(affected),
						"p95Ms": series[pk][last.Unix()], "episodes7d": episodes[chstore.MLSeriesKey(svc, route)]})
				}
				if src := srcOf[chstore.MLSeriesKey(svc, route)]; src != nil {
					ev.Evidence = mergeEvidence(ev.Evidence, src)
				}
				if isChronic(episodes[chstore.MLSeriesKey(svc, route)], cfg.ChronicEpisodes) {
					ev.ID, ev.Stage = chstore.MLEventID("chronic:"+detOpLatency, svc, route), chstore.MLStageChronic
				}
				evs = append(evs, ev)
			}
		}
		if cfg.DetectorOn(detOpErrorRate) {
			ek := chstore.MLSeriesKey(svc, tracePart(route, "err_ratio"))
			// oran serisi: taban hacmi eşiği oran için anlamsız → geçici olarak sıfırla
			c2 := cfg
			c2.MinBaselineRate = 0
			if j := judge(curOf(ek), base[ek], c2, true); j.Fire && j.Observed >= 0.01 && (deps.extends(detOpErrorRate, svc, route) || d.dayCap(detOpErrorRate, cfg, now)) {
				ev := d.event(detOpErrorRate, svc, route, j, last, cfg, class)
				if src := errOf[chstore.MLSeriesKey(svc, route)]; src != nil {
					ev.Evidence = mergeEvidence(ev.Evidence, src) // v0.10.2221 (H5)
				}
				evs = append(evs, ev)
			}
		}
	}
	evs = dedupeEndpointOps(evs) // v0.10.2474: bir uç nokta = tek üye
	d.setImpactNote(impErr)
	if impErr != nil {
		log.Printf("[ml] svc_error_rate ölçülemedi (dedektör bu tik sessiz): %v", impErr)
	} else if svcBaseErr != nil && cfg.DetectorOn(detSvcErrorRate) {
		d.setSvcBaseNote(svcBaseErr)
	}
	if !measured && impMissed && len(evs) == 0 { // servis düzeyi de okunamadı: aile bütünüyle kör
		return nil, famErr
	}
	return evs, nil
}

func (d *TraceRED) event(det, svc, route string, j Judgement, last time.Time, cfg chstore.MLConfig, class string) chstore.MLEvent {
	raw, _ := json.Marshal(map[string]any{"source": "vm", "route": route, "dayClass": class, "mad": j.MAD, "dwell": cfg.DwellBuckets, "bucketSec": cfg.BucketSec, "baselineDays": cfg.BaselineDays})
	return chstore.MLEvent{
		ID: chstore.MLEventID(det, svc, route), Detector: det, Signal: chstore.MLSignalTrace, Stage: chstore.MLStageShadow,
		Service: svc, Code: route, StartedAt: last.UnixNano(), LastSeen: last.Add(time.Duration(cfg.BucketSec) * time.Second).UnixNano(),
		WindowSec: uint32(cfg.BucketSec), Baseline: j.Median, Observed: j.Observed, Score: math.Abs(j.Z), Direction: j.Direction, Evidence: string(raw),
	}
}
