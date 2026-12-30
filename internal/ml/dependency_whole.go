package ml

// dependency_whole.go — bağımlılık dedektörünün TAM okumaları. Düz anlık sorgu
// cevabı 1.000 seride sessizce keser; servis × hedef çiftleri bunu büyük
// kurulumda her tikte aşıyordu:
//   - çift listesi (count) kesilince servislerin bir bölümü hiç yargılanmıyordu;
//   - hata sayısı kesilince o çiftin hata oranı yanlışlıkla 0 yazılıyordu.
//
// Tavanlar sessiz değildir: her aşım ya hedef sayısını azaltır (her servis
// kalır, en az çağrılan hedefler düşer; log satırı) ya "ölçülemedi" notudur.
//
// YALITIM: her ailenin count, p95 ve err sorgusu kendi backoff anahtarını
// taşır; biri düşünce ötekiler sürer. Ölçülemeyen servisin açık koşusu tutulur
// (runBlind), "düzeldi" diye kapanmaz.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/promapi"
)

const (
	// depPairCap — aile başına izlenen servis × hedef çifti; üç aile en çok
	// 40.000 seri yazar (http count + p95, db ve messaging + err_ratio).
	depPairCap = 5000
	// p95 grupları: aynı anda en çok depP95Parallel sorgu. Bütün ailelerin
	// toplamı depP95Budget'i geçince yeni grup başlatılmaz (tik süresi öteki
	// dedektörlerle ortaktır); depP95MaxHeavy ağır hatadan sonra da.
	depP95Parallel = 4
	depP95Budget   = 30 * time.Second
	depP95MaxHeavy = 3
	// depErrTrustedRows — eski sürüm bu kadar satırı kesmeden okumuştur. Sınır
	// 1.000'di; satır sayısı gün içinde oynadığı için yarısı alınır.
	depErrTrustedRows = promapi.MaxSeriesParsed / 2
)

// depStore — tikin ClickHouse yüzü (*chstore.Store).
type depStore interface {
	InsertMLSeries(ctx context.Context, rows []chstore.MLSeriesRow) error
	MLSeriesRecent(ctx context.Context, signal string, parts []string, partPrefix, partSuffix string, since time.Time, targetSec int) (map[string][]chstore.MLPoint, error)
	MLStats(ctx context.Context, req chstore.MLStatsRequest) (map[string]chstore.MLSeriesStat, error)
	MLFullSince(ctx context.Context, key string, first time.Time) (time.Time, error)
	AnomalySensitivityForDetectors() chstore.AnomalySensitivityConfig
}

type depPair struct {
	svc, tgt string
	v        float64
}

func depPairsOf(rows []chstore.SpanMetricSeries, l depLabels) []depPair {
	out := make([]depPair, 0, len(rows))
	for _, r := range rows {
		lb := groupKeyLabels(r.GroupKey)
		if v, ok := instantValue(r); ok && lb[l.svc] != "" && lb[l.target] != "" {
			out = append(out, depPair{lb[l.svc], lb[l.target], v})
		}
	}
	return out
}

// trimDepPairs — SAF: çiftleri limite indirir. Bütün servislere aynı k uygulanır
// (Σ min(hedef, k) ≤ limit olan en büyük k, en az 1): az hedefli servis hepsini
// korur, çok hedefli servis en az çağrılanları bırakır. k = 0: kırpma yok.
func trimDepPairs(pairs []depPair, limit int) (kept []depPair, k int) {
	if len(pairs) <= limit {
		return pairs, 0
	}
	bySvc := map[string][]depPair{}
	most := 0
	for _, p := range pairs {
		bySvc[p.svc] = append(bySvc[p.svc], p)
		most = max(most, len(bySvc[p.svc]))
	}
	over := func(k int) bool {
		n := 0
		for _, ps := range bySvc {
			n += min(len(ps), k)
		}
		return n > limit
	}
	k = max(sort.Search(most, func(i int) bool { return over(i + 1) }), 1)
	for _, svc := range slices.Sorted(maps.Keys(bySvc)) {
		ps := bySvc[svc]
		sort.Slice(ps, func(i, j int) bool {
			if ps[i].v != ps[j].v {
				return ps[i].v > ps[j].v
			}
			return ps[i].tgt < ps[j].tgt
		})
		kept = append(kept, ps[:min(len(ps), k)]...)
	}
	return kept, k
}

// countPairs — ailenin izlenen çiftleri ve istek hızları. Cevap sığmazsa servis
// başına hedef sayısı yarıya iner ve süreç boyunca öyle kalır: eksik servis
// yerine eksik hedef.
func (d *Dependency) countPairs(ctx context.Context, deps Deps, f depFamily, l depLabels, cfg chstore.MLConfig, at, now time.Time) ([]depPair, error) {
	d.mu.Lock()
	k := cfg.VMTargetCardinality
	if have := d.topk[f.ID]; have > 0 {
		k = min(k, have)
	}
	d.mu.Unlock()
	for {
		rows, skip, err := vmInstantWhole(ctx, deps, "dep:"+f.ID, depTopkQuery(f, l.svc, l.target, k, cfg.BucketSec), at, now)
		if skip {
			return nil, errFamWaiting
		}
		if errors.Is(err, promapi.ErrTooLarge) && k > 1 {
			k /= 2
			d.mu.Lock()
			d.topk[f.ID] = k
			d.mu.Unlock()
			log.Printf("[ml] bağımlılık %s: çift listesi sığmadı, servis başına en çok %d hedef izleniyor", f.ID, k)
			continue
		}
		if err != nil {
			return nil, err
		}
		pairs, trimmed := trimDepPairs(depPairsOf(rows, l), depPairCap)
		d.noteTrim(f.ID, trimmed, len(rows))
		return pairs, nil
	}
}

// noteTrim — kırpma değişince bir kez loglanır.
func (d *Dependency) noteTrim(fam string, k, pairs int) {
	d.mu.Lock()
	was := d.trim[fam]
	d.trim[fam] = k
	d.mu.Unlock()
	if k != was && k > 0 {
		log.Printf("[ml] bağımlılık %s: %d çift var, tavan %d; servis başına en çok çağrılan %d hedef izleniyor", fam, pairs, depPairCap, k)
	}
}

// p95Pairs — seçili çiftlerin p95'i, servis grupları halinde. missed: grubu
// okunamayan servisler, why nedeni. Bütün gruplar TEK backoff kararıdır: hiçbiri
// okunamadıysa ve hata ağırsa aile bekler; en az biri okunduysa beklemez, yoksa
// tek ağır grup bütün aileyi susturur.
func (d *Dependency) p95Pairs(ctx context.Context, deps Deps, f depFamily, l depLabels, bySvc map[string][]string, cfg chstore.MLConfig, at, now, deadline time.Time) (out []depPair, missed map[string]bool, why error) {
	batches := svcBatches(bySvc, cfg.VMServiceBatch)
	observe := deps.ObserveVM
	deps.ObserveVM = nil // grup başına aşağıda sayılır
	missed = map[string]bool{}
	_, skip, err := vmGuarded(deps, "dep:"+f.ID+":p95", now, func() ([]chstore.SpanMetricSeries, error) {
		var mu sync.Mutex
		var wg sync.WaitGroup
		var heavy error
		read, heavies := 0, 0
		slots := make(chan struct{}, depP95Parallel)
		miss := func(bt svcBatch, err error) { // mu tutulur
			for s := range bt.allowed {
				missed[s] = true
			}
			if why == nil {
				why = err
			}
		}
		for _, bt := range batches {
			slots <- struct{}{}
			mu.Lock()
			stop := heavies >= depP95MaxHeavy || !time.Now().Before(deadline) || ctx.Err() != nil
			if stop {
				miss(bt, errors.New("p95 sorgularının süresi doldu"))
			}
			mu.Unlock()
			if stop {
				<-slots
				continue
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { <-slots }()
				t0 := time.Now()
				rows, cut, err := instantUpTo(ctx, deps.VM, depBatchP95Query(f, l.svc, l.target, bt, cfg.BucketSec), at, svcSeriesCap)
				if err == nil && cut {
					err = errCut()
				}
				took := time.Since(t0)
				mu.Lock()
				defer mu.Unlock()
				if observe != nil {
					observe(took)
				}
				if err != nil {
					miss(bt, err)
					if heavyVMError(err) {
						heavy, heavies = err, heavies+1
					}
					return
				}
				read++
				for _, p := range depPairsOf(rows, l) {
					if bt.allowed[p.svc][p.tgt] {
						out = append(out, p)
					}
				}
			}()
		}
		wg.Wait()
		if read == 0 && heavy != nil {
			return nil, heavy
		}
		return nil, nil
	})
	if skip {
		why = errFamWaiting
	} else if err != nil {
		why = err // beklemeye alındığını da söyler
	}
	if skip || err != nil {
		for s := range bySvc {
			missed[s] = true
		}
	}
	return out, missed, why
}

// errPairs — çift → hatalı istek/sn; ya tamdır ya hata. Kesik cevapta eksik
// çift "hatasız" sayılırdı.
func (d *Dependency) errPairs(ctx context.Context, deps Deps, f depFamily, l depLabels, cfg chstore.MLConfig, at, now time.Time) (errs map[string]float64, trusted bool, err error) {
	rows, skip, err := vmInstantWhole(ctx, deps, "dep:"+f.ID+":err", depErrQuery(f, l.svc, l.target, cfg.BucketSec), at, now)
	if skip {
		return nil, false, errFamWaiting
	}
	if err != nil {
		return nil, false, err
	}
	errs = make(map[string]float64, len(rows))
	for _, p := range depPairsOf(rows, l) {
		errs[p.svc+"\x00"+p.tgt] = p.v
	}
	return errs, len(rows) <= depErrTrustedRows, nil
}

// errSince — ailenin hata oranı tabanının geçerli ilk kovası (TraceRED.fullSince
// emsali): eski err cevabı kesilmiş olabilecekse taban bu kovadan başlar.
// İşaret okunamazsa bu tik taban yoktur, sonraki tik yeniden dener.
func (d *Dependency) errSince(ctx context.Context, store depStore, fam string, trusted bool, bucket time.Time) time.Time {
	d.mu.Lock()
	since, ok := d.since[fam]
	d.mu.Unlock()
	if ok {
		return since
	}
	first := bucket
	if trusted {
		first = time.Unix(1, 0)
	}
	since, err := store.MLFullSince(ctx, chstore.MLDepErrFullSincePrefix+fam, first)
	if err != nil {
		log.Printf("[ml] bağımlılık hata oranı tabanı işareti (%s) okunamadı (bu tik sessiz): %v", fam, err)
		return bucket
	}
	d.mu.Lock()
	d.since[fam] = since
	d.mu.Unlock()
	return since
}

// depMiss — bir ailenin son tikte ölçülemeyen bölümü; svcs nil = hepsi.
type depMiss struct {
	why  string
	svcs map[string]bool
}

// depMisses — dedektör → aile → ölçülemeyen bölüm.
type depMisses map[string]map[string]depMiss

func (m depMisses) add(det, fam string, svcs map[string]bool, why error) {
	if m[det] == nil {
		m[det] = map[string]depMiss{}
	}
	m[det][fam] = depMiss{why: truncRunes(why.Error(), 160), svcs: svcs}
}

// note — SAF: tik durumundaki not; "" = eksik yok.
func (m depMisses) note(det string, measured bool) string {
	var parts []string
	for _, fam := range slices.Sorted(maps.Keys(m[det])) {
		x := m[det][fam]
		if x.svcs != nil {
			parts = append(parts, fmt.Sprintf("%s (%d servis): %s", fam, len(x.svcs), x.why))
			measured = true
			continue
		}
		parts = append(parts, fam+": "+x.why)
	}
	if len(parts) == 0 {
		return ""
	}
	head := "ölçülemedi: "
	if measured {
		head = "kısmen ölçülüyor: "
	}
	return head + strings.Join(parts, "; ")
}

// runBlind — recorder kancası: açık koşunun servisi bu ailede son tikte
// ölçülemedi mi.
func (d *Dependency) runBlind(ev chstore.MLEvent) bool {
	fam, _, _ := strings.Cut(ev.Code, "|")
	d.mu.Lock()
	defer d.mu.Unlock()
	m, ok := d.miss[ev.Detector][fam]
	return ok && (m.svcs == nil || m.svcs[ev.Service])
}
