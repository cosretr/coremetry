package ml

// dependency.go — ML trace T2 (v0.10.1758): bağımlılık gecikmesi. Operatör
// kararı (2026-10-31): kaynak VictoriaMetrics OTel CLIENT histogramları —
// db_summary_1m / topology_edges_5m örneklenmiş span'lerden türediği için
// (Collector tail sampling) KULLANILMAZ. Aileler: HTTP client, DB client,
// messaging client; servis × hedef (server.address / db.namespace /
// messaging.destination) etiketleri saatte bir keşfedilir. Aile başına 2
// gruplu sorgu (count, p95), adım = kova. Seri ml_series signal=trace part
// `dep|<aile>|<hedef>|count|p95`; taban CH takvim sınıfı × ±1 saat, aynı
// judge (yukarı). Trafik tabanı (minBaselineRate) altındaki hedef sessiz.
// Ailenin metriği VM'de yoksa o aile atlanır; hiçbiri yoksa sessiz + lastError.
//
// v0.10.2063 (Davis S2) — dependency_error_rate: DB ve messaging client
// hata ORANI = _count{error_type!=""} / _count, aynı çağıran × hedef
// anahtarında (count sorgusunun topk K'sı; part `dep|<aile>|<hedef>|err_ratio`).
// db_summary_5m / messaging_summary_5m KULLANILMAZ: başarılı span'ler
// Collector'da %5 örneklenir, hatalılar %100 → o tablolardan oran ~20 kat
// şişik. error_type etiketi ailede yoksa (saatlik etiket keşfi, ek sorgu yok)
// dedektör o ailede SUSAR ve tik durumunda "ölçülemedi" yazar — sağlıklı
// da anomali de denmez. Sorgu: hata oranı açıkken aile başına +1 (db +
// messaging = tik başına +2; gecikme kapalıysa count sorgusu da bu dedektöre
// yazılır: +4).

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	detDependencyLatency   = "dependency_latency"
	detDependencyErrorRate = "dependency_error_rate"
	depPartPrefix          = "dep|"
	// depErrorLabel — OTel semconv error.type (Prometheus adı).
	depErrorLabel = "error_type"
	// depErrMinObserved / depErrMinCount — hata oranı olayının mutlak kapıları:
	// oran ≥ %1 ve kovada ≥ 5 hatalı çağrı (az çağrıda tek hata olay değil).
	depErrMinObserved = 0.01
	depErrMinCount    = 5
)

// depFamily — bir client histogram ailesi (SAF tanım).
type depFamily struct {
	ID      string
	Metric  string // VM taban adı; seçici depSel (red_selector.go), parça adı orada eklenir
	Targets []string
	Scale   float64 // ms'ye çarpan
	// ErrorRate — v0.10.2063: dependency_error_rate bu ailede değerlendirilir.
	ErrorRate bool
}

var depFamilies = []depFamily{
	{ID: "http", Metric: "http_client_request_duration_seconds", Targets: []string{"server_address", "net_peer_name", "peer_service", "http_host"}, Scale: 1000},
	{ID: "db", Metric: "db_client_operation_duration_seconds", Targets: []string{"db_namespace", "db_name", "server_address", "db_system"}, Scale: 1000, ErrorRate: true},
	{ID: "messaging", Metric: "messaging_client_operation_duration_seconds", Targets: []string{"messaging_destination_name", "server_address"}, Scale: 1000, ErrorRate: true},
}

// depPart — SAF.
func depPart(fam, target, measure string) string {
	return depPartPrefix + fam + "|" + target + "|" + measure
}

func depFamPrefix(fam string) string { return depPartPrefix + fam + "|" }

// depQueries — SAF: (count, p95) PromQL.
func depQueries(f depFamily, svc, target string, winSec int) (count, p95 string) {
	by := svc + ", " + target
	w := fmt.Sprintf("%ds", winSec)
	count = fmt.Sprintf("sum by (%s) (rate(%s[%s]))", by, depSel(f, partCount), w)
	p95 = fmt.Sprintf("histogram_quantile(0.95, sum by (%s, le) (rate(%s[%s])))", by, depSel(f, partBucket), w)
	return
}

// depErrQuery — SAF (v0.10.2063): hatalı çağrı hızı (error_type dolu).
func depErrQuery(f depFamily, svc, target string, winSec int) string {
	return fmt.Sprintf("sum by (%s, %s) (rate(%s[%ds]))", svc, target, depSel(f, partCount, mSet(depErrorLabel)), winSec)
}

// depTopkQuery — SAF: servis başına en yoğun k hedefin istek hızı (count
// serisi, le yok; vm_budget.go A adımı).
func depTopkQuery(f depFamily, svc, target string, k, winSec int) string {
	return fmt.Sprintf("topk by (%s) (%d, sum by (%s, %s) (rate(%s[%ds])))", svc, k, svc, target, depSel(f, partCount), winSec)
}

// depBatchP95Query — SAF: bir servis grubunun seçili hedeflerinin p95'i
// (vm_budget.go B adımı: ham bucket yalnız grup + hedef regex'iyle).
func depBatchP95Query(f depFamily, svc, target string, bt svcBatch, winSec int) string {
	return fmt.Sprintf("histogram_quantile(0.95, sum by (%s, %s, le) (rate(%s[%ds])))",
		svc, target, depSel(f, partBucket, mRe(svc, bt.svcRe), mRe(target, bt.tgtRe)), winSec)
}

// depErrRatios — SAF (v0.10.2063): seçili (count) çiftler için hata oranı.
// count: anahtar → istek/sn, errs: anahtar → hatalı istek/sn (hatasız çift
// sonuçta yok = 0; etiket ailede VAR olduğu için). count ≤ 0 → oran yok.
func depErrRatios(count, errs map[string]float64) map[string]float64 {
	out := make(map[string]float64, len(count))
	for k, c := range count {
		if c <= 0 {
			continue
		}
		out[k] = math.Min(1, errs[k]/c)
	}
	return out
}

// depErrFire — SAF (v0.10.2063): hata oranı olayı kapısı. j: oran serisinin
// kararı (yukarı); errPerSec: son kovada hatalı istek/sn.
func depErrFire(j Judgement, errPerSec float64, bucketSec int) bool {
	return j.Fire && j.Direction == "up" && j.Observed >= depErrMinObserved && errPerSec*float64(bucketSec) >= depErrMinCount
}

type depLabels struct {
	svc, target string
	hasErr      bool // v0.10.2063: error_type etiketi ailede var
	at          time.Time
	ok          bool
}

// Dependency — dedektör.
type Dependency struct {
	mu     sync.Mutex
	labels map[string]depLabels
	// unmeasured — v0.10.2063: son tikte ölçülemeyen dedektör → gerekçe.
	unmeasured map[string]string
	miss       depMisses            // son tikte ölçülemeyen bölümler (runBlind)
	topk, trim map[string]int       // aile → küçültülmüş K | uygulanan kırpma
	since      map[string]time.Time // aile → hata oranı tabanının başlangıcı
	capper
}

func NewDependency() *Dependency {
	return &Dependency{labels: map[string]depLabels{}, topk: map[string]int{}, trim: map[string]int{}, since: map[string]time.Time{}, capper: capper{daily: map[string]int{}}}
}

func (d *Dependency) Name() string { return "dependency" }

func (d *Dependency) Enabled(cfg chstore.MLConfig) bool {
	return cfg.DetectorOn(detDependencyLatency) || cfg.DetectorOn(detDependencyErrorRate)
}

// Unmeasured — v0.10.2063 (unmeasuredReporter): son tikte kaynağı olmadığı
// için ölçülemeyen dedektörler (tik durumunda "ölçülemedi").
func (d *Dependency) Unmeasured() map[string]string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.unmeasured) == 0 {
		return nil
	}
	out := make(map[string]string, len(d.unmeasured))
	for k, v := range d.unmeasured {
		out[k] = v
	}
	return out
}

// depLabelsOf — SAF: ailenin etiket adlarından servis ve hedef etiketi, hata
// etiketinin varlığı.
func depLabelsOf(names []string, svcLabel string, f depFamily) (svc, target string, hasErr bool) {
	return pickLabel(names, append([]string{svcLabel}, svcLabelCandidates...)), pickLabel(names, f.Targets),
		pickLabel(names, []string{depErrorLabel}) != ""
}

func (d *Dependency) famLabels(ctx context.Context, deps Deps, f depFamily, from, to time.Time) depLabels {
	d.mu.Lock()
	l, ok := d.labels[f.ID]
	d.mu.Unlock()
	if ok && time.Since(l.at) < time.Hour {
		return l
	}
	l = depLabels{at: time.Now()}
	if names, _, err := deps.VM.MetricLabelNamesIn(ctx, famDiscovery(f.Metric), from, to); err == nil {
		l.svc, l.target, l.hasErr = depLabelsOf(names, deps.VM.MetricLabelMap().Service, f)
		l.ok = l.svc != "" && l.target != ""
	}
	d.mu.Lock()
	d.labels[f.ID] = l
	d.mu.Unlock()
	return l
}

// depUnmeasuredNote — SAF (v0.10.2063): hata oranının ölçülemediği aileler
// → durum notu ("" = hepsi ölçüldü). measured: en az bir aile ölçüldü mü.
func depUnmeasuredNote(missing []string, measured bool) string {
	if len(missing) == 0 {
		return ""
	}
	why := strings.Join(missing, ", ") + " client histogramında " + depErrorLabel + " etiketi (ya da metrik) yok"
	if measured {
		return "kısmen ölçülüyor: " + why
	}
	return "ölçülemedi: " + why
}

func (d *Dependency) Tick(ctx context.Context, deps Deps, cfg chstore.MLConfig, now time.Time) ([]chstore.MLEvent, error) {
	return d.tick(ctx, deps, deps.Store, cfg, now)
}

func (d *Dependency) tick(ctx context.Context, deps Deps, store depStore, cfg chstore.MLConfig, now time.Time) ([]chstore.MLEvent, error) {
	wantLat, wantErr := cfg.DetectorOn(detDependencyLatency), cfg.DetectorOn(detDependencyErrorRate)
	if deps.VM == nil || !deps.VM.Configured() {
		d.setUnmeasured(wantErr, "ölçülemedi: VictoriaMetrics yapılandırılmamış")
		return nil, fmt.Errorf("VictoriaMetrics yapılandırılmamış: bağımlılık ML sessiz (tail sampling nedeniyle rollup kullanılmaz)")
	}
	bucket := time.Duration(cfg.BucketSec) * time.Second
	last := lastCompleteBucket(now, cfg.BucketSec, cfg.IngestLagSec)
	from, to := last.Add(-time.Duration(cfg.DwellBuckets+1)*bucket), last.Add(bucket)
	series := map[string]map[int64]float64{}
	put := func(svc, part string, v float64) {
		series[chstore.MLSeriesKey(svc, part)] = map[int64]float64{last.Unix(): v}
	}
	fams := 0
	miss := depMisses{}
	var firstErr error
	fail := func(det, fam string, svcs map[string]bool, err error) {
		if firstErr == nil {
			firstErr = fmt.Errorf("vm dep %s: %w", fam, err)
		}
		miss.add(det, fam, svcs, err)
	}
	var errMissing []string
	latMeasured, errMeasured := false, false
	errNow := map[string]float64{}     // err_ratio anahtarı → hatalı istek/sn (son kova)
	labOf := map[string]depLabels{}    // v0.10.2234 (H9): kayıt için aile etiketleri
	errSince := map[string]time.Time{} // aile → hata oranı tabanının geçerli başlangıcı
	reads := deps                      // backoff atlaması aile başına nottur (depMisses), tiki kör saymaz
	reads.meter = nil
	deadline := time.Now().Add(depP95Budget)
	for _, f := range depFamilies {
		famErr := wantErr && f.ErrorRate
		if !wantLat && !famErr {
			continue
		}
		l := d.famLabels(ctx, deps, f, from, to)
		if !l.ok {
			if famErr {
				errMissing = append(errMissing, f.ID)
			}
			continue
		}
		fams++
		labOf[f.ID] = l
		// A: servis başına en çok K hedef — count serisi ucuz (le yok)
		pairs, err := d.countPairs(ctx, reads, f, l, cfg, to, now)
		if err != nil {
			if wantLat {
				fail(detDependencyLatency, f.ID, nil, err)
			}
			if famErr {
				fail(detDependencyErrorRate, f.ID, nil, err)
			}
			continue
		}
		bySvc := map[string][]string{}
		count := make(map[string]float64, len(pairs)) // svc\x00tgt → istek/sn
		for _, p := range pairs {
			put(p.svc, depPart(f.ID, p.tgt, "count"), p.v)
			bySvc[p.svc] = append(bySvc[p.svc], p.tgt)
			count[p.svc+"\x00"+p.tgt] = p.v
		}
		// C (v0.10.2063): hata oranı — aile başına TEK sorgu, sonuç count'un
		// seçtiği çiftlere süzülür. Ucuzdur, p95'ten önce sorulur.
		switch {
		case famErr && !l.hasErr:
			errMissing = append(errMissing, f.ID)
		case famErr:
			errs, trusted, err := d.errPairs(ctx, reads, f, l, cfg, to, now)
			if err != nil {
				fail(detDependencyErrorRate, f.ID, nil, err)
				break
			}
			errMeasured = true
			errSince[f.ID] = d.errSince(ctx, store, f.ID, trusted, last)
			for k, ratio := range depErrRatios(count, errs) {
				svc, tgt, _ := strings.Cut(k, "\x00")
				part := depPart(f.ID, tgt, "err_ratio")
				put(svc, part, ratio)
				errNow[chstore.MLSeriesKey(svc, part)] = errs[k]
			}
		}
		// B: p95 servis grupları halinde, yalnız seçili hedefler (ham bucket taraması sınırlı)
		if wantLat && len(bySvc) > 0 {
			p95, missed, why := d.p95Pairs(ctx, reads, f, l, bySvc, cfg, to, now, deadline)
			for _, p := range p95 {
				put(p.svc, depPart(f.ID, p.tgt, "p95"), p.v*f.Scale)
			}
			switch {
			case len(missed) == 0:
				latMeasured = true
			case len(missed) >= len(bySvc):
				fail(detDependencyLatency, f.ID, nil, why)
			default:
				fail(detDependencyLatency, f.ID, missed, why)
			}
		}
	}
	defer func() { d.setMiss(miss, errMissing, latMeasured, errMeasured, wantErr) }()
	if fams == 0 {
		return nil, fmt.Errorf("VM'de client histogram ailesi/etiketi yok (http/db/messaging client duration)")
	}
	if firstErr != nil && len(series) == 0 {
		return nil, firstErr
	}
	var srows []chstore.MLSeriesRow
	for k, byB := range series {
		svc, part := splitKey(k)
		for b, v := range byB {
			srows = append(srows, chstore.MLSeriesRow{Signal: chstore.MLSignalTrace, Service: svc, Part: part, Bucket: time.Unix(b, 0), BucketSec: uint32(cfg.BucketSec), Count: v})
		}
	}
	if err := store.InsertMLSeries(ctx, srows); err != nil {
		return nil, err
	}
	deps.meter.observeRows(srows)
	cal, loc := calendarFor(store.AnomalySensitivityForDetectors())
	dates, class := baselineDates(last, cfg.BaselineDays, cal, loc)
	h := last.In(loc).Hour()
	t0 := time.Now()
	breq := chstore.MLStatsRequest{MLBaselineRequest: chstore.MLBaselineRequest{Signal: chstore.MLSignalTrace, Dates: dates, HourFrom: max(h-1, 0), HourTo: min(h+1, 23),
		TargetSec: cfg.BucketSec, TZ: loc.String()}, PartPrefix: depPartPrefix, MinSamples: cfg.MinBaselineSamples}
	for fam, since := range errSince {
		breq.Match = append(breq.Match, chstore.MLFreshMatch{Prefix: depFamPrefix(fam), Suffix: "|err_ratio", Since: since})
	}
	base, err := store.MLStats(ctx, breq)
	global.lastCHMs.Store(time.Since(t0).Milliseconds())
	if err != nil {
		return nil, err
	}
	dwellStart := last.Add(-time.Duration(cfg.DwellBuckets-1) * bucket).Unix()
	// dwell geçmişi CH'den (instant sorgu yalnız son kovayı verir)
	if hist, herr := store.MLSeriesRecent(ctx, chstore.MLSignalTrace, nil, depPartPrefix, "", time.Unix(dwellStart, 0), cfg.BucketSec); herr == nil {
		mergeHistory(series, hist, dwellStart, last.Unix())
	}
	errMeasured = false
	for fam := range errSince {
		if depErrBaseReady(errNow, base, fam) {
			errMeasured = true
		} else {
			// Taban yok = yargı yok: açık koşu "düzeldi" diye kapanmasın.
			miss.add(detDependencyErrorRate, fam, nil, fmt.Errorf("taban oluşuyor (hiçbir çiftin yeterli taban örneği yok; en az %d gerekir)", cfg.MinBaselineSamples))
		}
	}
	c2 := cfg
	c2.MinBaselineRate = 0 // oran serisi: hacim tabanı count'tan
	var evs []chstore.MLEvent
	for k := range series {
		svc, part := splitKey(k)
		if !strings.HasSuffix(part, "|count") {
			continue
		}
		cb := base[k]
		if cb.N < cfg.MinBaselineSamples || cb.Med < cfg.MinBaselineRate/float64(cfg.BucketSec) {
			continue // trafik tabanı (count = istek/sn)
		}
		stem := strings.TrimSuffix(part, "|count")
		target := strings.TrimPrefix(stem, depPartPrefix)
		ev := func(det string, j Judgement, unit string, extra map[string]any) chstore.MLEvent {
			e := map[string]any{"source": "vm", "target": target, "dayClass": class,
				"mad": j.MAD, "unit": unit, "dwell": cfg.DwellBuckets, "bucketSec": cfg.BucketSec, "baselineDays": cfg.BaselineDays}
			for x, v := range extra {
				e[x] = v
			}
			if fam, _, _ := strings.Cut(target, "|"); labOf[fam].ok { // v0.10.2234 (H9): seri etiketleri tik anında
				e["svcLabel"], e["targetLabel"] = labOf[fam].svc, labOf[fam].target
			}
			return chstore.MLEvent{ID: chstore.MLEventID(det, svc, target), Detector: det,
				Signal: chstore.MLSignalTrace, Stage: chstore.MLStageShadow, Service: svc, Code: target,
				StartedAt: last.UnixNano(), LastSeen: to.UnixNano(), WindowSec: uint32(cfg.BucketSec), Baseline: j.Median, Observed: j.Observed,
				Score: math.Abs(j.Z), Direction: "up", Evidence: mergeEvidence("", e)}
		}
		if wantLat {
			pk := chstore.MLSeriesKey(svc, stem+"|p95")
			if cur, ok := dwellWindow(series[pk], dwellStart, last.Unix(), int64(cfg.BucketSec), false); ok {
				if j := judgeStat(cur, base[pk], cfg); j.Fire && (deps.extends(detDependencyLatency, svc, target) || d.take(detDependencyLatency, cfg, now)) {
					evs = append(evs, ev(detDependencyLatency, j, "ms", nil))
				}
			}
		}
		ek := chstore.MLSeriesKey(svc, stem+"|err_ratio")
		if en, measured := errNow[ek]; wantErr && measured {
			if cur, ok := dwellWindow(series[ek], dwellStart, last.Unix(), int64(cfg.BucketSec), false); ok {
				if j := judgeStat(cur, base[ek], c2); depErrFire(j, en, cfg.BucketSec) && (deps.extends(detDependencyErrorRate, svc, target) || d.take(detDependencyErrorRate, cfg, now)) {
					evs = append(evs, ev(detDependencyErrorRate, j, "ratio", map[string]any{"errors": math.Round(en * float64(cfg.BucketSec)),
						"calls": math.Round(series[k][last.Unix()] * float64(cfg.BucketSec))}))
				}
			}
		}
	}
	return evs, nil
}

// setUnmeasured — dependency_error_rate'in ölçülemedi notu (açık değilse silinir).
func (d *Dependency) setUnmeasured(on bool, note string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !on || note == "" {
		d.unmeasured = nil
		return
	}
	d.unmeasured = map[string]string{detDependencyErrorRate: note}
}

// setMiss — tikin ölçülemeyen bölümleri: not (Settings › ML) ve runBlind.
func (d *Dependency) setMiss(miss depMisses, errMissing []string, latMeasured, errMeasured, wantErr bool) {
	notes := map[string]string{}
	if n := miss.note(detDependencyLatency, latMeasured); n != "" {
		notes[detDependencyLatency] = n
	}
	if wantErr {
		n := miss.note(detDependencyErrorRate, errMeasured)
		if u := depUnmeasuredNote(errMissing, errMeasured); n == "" {
			n = u
		} else if u != "" {
			n += "; " + u
		}
		if n != "" {
			notes[detDependencyErrorRate] = n
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.miss, d.unmeasured = miss, notes
}

// depErrBaseReady — SAF: ailenin ölçülen çiftlerinden en az birinin hata oranı
// tabanı var mı (tabanlar MinBaselineSamples ile süzülmüş gelir). Bu tik
// ölçülen çifti olmayan ailede söylenecek bir şey yoktur.
func depErrBaseReady(errNow map[string]float64, base map[string]chstore.MLSeriesStat, fam string) bool {
	seen := false
	for k := range errNow {
		if _, part := splitKey(k); !strings.HasPrefix(part, depFamPrefix(fam)) {
			continue
		}
		if base[k].N > 0 {
			return true
		}
		seen = true
	}
	return !seen
}

// judgeStat — SAF: özet tabanla yukarı yönlü karar.
func judgeStat(cur []float64, b chstore.MLSeriesStat, cfg chstore.MLConfig) Judgement {
	return judgeMM(cur, b.Med, b.MAD, b.N, cfg, true)
}
