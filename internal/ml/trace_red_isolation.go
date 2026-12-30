package ml

// trace_red_isolation.go — RED ailelerinin birbirinden yalıtımı.
//
// HATA (prod dışa aktarımı, 2026-12-25): bir ailenin tek sorgusu düşünce
// TraceRED tiki bütünüyle hata dönüyordu; ölçülmüş aileler de atılıyordu.
// Prod'da büyük ailelerin etiket keşfi 2026-12-06'da (v0.10.2596) çalışmaya
// başladı, sorguları tike girdi ve op_latency / throughput_drop / yanıt süresi
// / uç nokta olayları 5-8 Aralık'ta kesildi. Hangi ailenin düştüğü dışa
// aktarımda yok; tik durumundaki not (Settings › ML) söyler.
// Backoff da korumuyordu: count, err, p95 ve yavaş pay TEK anahtarı
// paylaşıyordu, ucuz count sorgusunun başarısı pahalı sorgunun sayacını her
// tik sıfırlıyordu (bekleme 5 dakikada kalıyor, tik aralığı da 5 dakika).
//
// KURAL: düşen ölçü yalnız kendini susturur. count düşerse o ailenin işlem
// düzeyi ölçüleri yok sayılır (oran ve trafik tabanı onsuz yargılanamaz);
// öteki aileler sürer. Tik hatası yalnız HİÇBİR aile ölçülemediğinde döner.
// Ölçülemeyen ailenin açık koşusu kaçırma saymaz (runBlind); neden "kısmen
// ölçülüyor" notunda görünür.

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/anomaly"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/promapi"
)

// famMeasureQuery — ailenin bir ölçüsü: count | err | p95 | slow.
type famMeasureQuery struct{ expr, measure string }

// famMiss — ölçü → bu tikte ölçülemeyişinin nedeni.
type famMiss map[string]string

// errFamWaiting — ölçü backoff'ta: VM'e gidilmedi.
var errFamWaiting = errors.New("beklemede (backoff)")

// traceBackoffKey — SAF: ölçünün backoff anahtarı. count ailenin eski anahtarını
// (`trace:<aile>`) korur: geçmiş doldurma da onu okur (baseline_backfill.go).
func traceBackoffKey(family, measure string) string {
	if measure == "count" {
		return "trace:" + family
	}
	return "trace:" + family + ":" + measure
}

// missDiscovery — famMiss anahtarı: ailenin etiket keşfi düştü (önbellekte iyi
// sonuç da yok). O ailenin HER açık koşusu ölçülemedi sayılır.
const missDiscovery = "discovery"

// discoveryErr — ailenin son etiket keşfi hatası ("" = yok).
func (d *TraceRED) discoveryErr(family string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.discErr[family]
}

// setEPBlind — uç nokta penceresinin ölçülemeyen aileleri (epTick).
func (d *TraceRED) setEPBlind(w epWindow, fams []impFam) {
	m := map[string]bool{}
	for _, f := range fams {
		if w.blindFam[f.idx] {
			m[f.pin.ID] = true
		}
	}
	d.mu.Lock()
	d.epBlind = m
	d.mu.Unlock()
}

// setShadowBlind — gölge sorgunun (dsBlind / tailBlind) son durumu.
func (d *TraceRED) setShadowBlind(dst *bool, blind bool) {
	d.mu.Lock()
	*dst = blind
	d.mu.Unlock()
}

// runFamilyQueries — bir ailenin sorguları (ilk sıra count). each yalnız
// ölçülen ölçü için çağrılır. err = ilk VM hatası (atlama hata değildir).
// svc (nil olabilir) sorulan count / err cevabının KESİLMEMİŞ halini alır:
// servis tabanı bütün route'ları toplar. each'e giden satırlar bugünkü gibi ilk
// promapi.MaxSeriesParsed seridir; işlem düzeyi dedektörlerin kapsamı değişmez.
func runFamilyQueries(ctx context.Context, deps Deps, pin anomaly.REDFamilyPin, qs []famMeasureQuery, at, now time.Time, each func(famMeasureQuery, []chstore.SpanMetricSeries), svc svcBaseReads) (miss famMiss, err error) {
	deps.meter = nil // yalıtım: atlama trace_red ailesini bütünüyle kör işaretlemez
	miss = famMiss{}
	for _, q := range qs {
		limit := 0
		if svc != nil && (q.measure == "count" || q.measure == "err") {
			limit = svcSeriesCap
		}
		rows, cut, skip, qerr := vmInstantUpTo(ctx, deps, traceBackoffKey(pin.ID, q.measure), q.expr, at, now, limit)
		if limit > 0 {
			svc.put(q.measure, rows, cut, skip, qerr)
			rows = rows[:min(len(rows), promapi.MaxSeriesParsed)]
		}
		if skip {
			qerr = errFamWaiting
		} else if qerr != nil && err == nil {
			err = fmt.Errorf("vm %s/%s: %w", pin.ID, q.measure, qerr)
		}
		if qerr == nil {
			each(q, rows)
			continue
		}
		miss[q.measure] = truncRunes(qerr.Error(), 120)
		if q.measure == "count" || ctx.Err() != nil {
			break
		}
	}
	return miss, err
}

func (d *TraceRED) setFamMiss(m map[string]famMiss) {
	d.mu.Lock()
	d.famMiss = m
	d.mu.Unlock()
}

func (d *TraceRED) setImpBlind(b bool) {
	d.mu.Lock()
	d.impBlind = b
	d.mu.Unlock()
}

// opMeasures — SAF: işlem düzeyi dedektörün okuduğu ölçüler (nil = işlem düzeyi
// değil; servis / uç nokta dedektörlerinin kendi sorguları ve notu var).
func opMeasures(det string) []string {
	switch det {
	case detOpLatency:
		return []string{"count", "p95", "slow"}
	case detOpErrorRate:
		return []string{"count", "err"}
	case detThroughputDrop:
		return []string{"count"}
	}
	return nil
}

// famMissNotes — SAF: dedektör → "kısmen ölçülüyor" notu.
func famMissNotes(miss map[string]famMiss) map[string]string {
	out := map[string]string{}
	fams := make([]string, 0, len(miss))
	for id := range miss {
		fams = append(fams, id)
	}
	sort.Strings(fams)
	for _, det := range []string{detOpLatency, detOpErrorRate, detThroughputDrop} {
		var parts []string
		for _, id := range fams {
			for _, m := range opMeasures(det) {
				if why, ok := miss[id][m]; ok {
					parts = append(parts, famEmptyLabel(id)+" "+m+": "+why)
				}
			}
		}
		if len(parts) > 0 {
			out[det] = "kısmen ölçülüyor: " + strings.Join(parts, "; ")
		}
	}
	return out
}

// opRunBlind — açık koşu son tikte ölçülemedi mi (svc_response_time'ın kendi
// kuralı runBlind'de). İşlem düzeyi: koşunun ailesi (kanıt redFamily)
// dedektörün okuduğu bir ölçüyü kaçırdıysa evet; uç nokta / servis / gölge:
// kendi sorguları. Ailesi bilinmeyen koşu, herhangi bir aile kaçırdıysa tutulur.
func (d *TraceRED) opRunBlind(ev chstore.MLEvent) bool {
	fam, _ := evidenceMap(ev.Evidence)["redFamily"].(string)
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.discoveryBlindLocked(fam) {
		return true
	}
	switch ev.Detector {
	case detSvcErrorRate:
		return d.impBlind
	case detSvcDownstream:
		return d.dsBlind
	case detEndpointTail:
		return d.tailBlind
	case detEndpointImpact:
		return d.epBlind[fam] || (fam == "" && len(d.epBlind) > 0)
	}
	for id, miss := range d.famMiss {
		if fam != "" && id != fam {
			continue
		}
		for _, m := range opMeasures(ev.Detector) {
			if _, ok := miss[m]; ok {
				return true
			}
		}
	}
	return false
}

// discoveryBlindLocked — koşunun ailesinin etiket keşfi düştü mü (d.mu tutulur).
func (d *TraceRED) discoveryBlindLocked(fam string) bool {
	for id, miss := range d.famMiss {
		if _, ok := miss[missDiscovery]; ok && (fam == "" || id == fam) {
			return true
		}
	}
	return false
}
