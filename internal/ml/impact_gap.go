package ml

// impact_gap.go — servis hata oranı ve yanıt süresi alarmının ölçülemeyen süresi.
//
// HATA (operatör, 2026-12-31): 5-6 dakikalık hata patlaması hiç kaydedilmedi;
// aynı kural geçmişe dönük koşunca P1 olarak açıyordu. Karar penceresi 5
// dakikadır: VM sorgusu bir kez süre aşımına düşünce aile 5 dk × 2ⁿ (en çok 1 sa)
// beklemeye giriyor, ölçüm dönünce arada bitmiş olaya kimse bakmıyordu.
//
// KURAL:
//   - Bu iki alarmın 1 dk'lık sorgusu en geç 2 dakikada yeniden denenir (retryAfter).
//   - Yargılanan son pencere bitişi tutulur (impactCover). Yeni bitiş ondan bir
//     dakikadan uzaksa aradaki pencere bitişleri AYNI kuralla sonradan yargılanır.
//   - Arada başlayıp bitmiş olay gerçek başlangıç ve bitişiyle KAPALI yazılır
//     (Problem ve bildirim üretmez: olay geçmiş). Hâlâ süren olay canlı olaydır,
//     yalnız başlangıcı geriye çekilir.
//   - Sonradan da okunamayan süre "ölçülemedi" aralığıdır (chstore.MLMeasureGap).

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	impactRetryFirst = time.Minute
	impactRetryMax   = 2 * time.Minute
	// errReplayMax / rtReplayMax — geriye dönük yargılamanın tavanı. Yanıt süresi
	// dakika başına ayrı bucket sorgusu ister: tik başına rtReplayPerTick dakika.
	errReplayMax    = 3 * time.Hour
	rtReplayMax     = time.Hour
	rtReplayPerTick = 15
	lateEventMax    = 300 // geçiş başına yazılan geçmiş olay (aşan log'a yazılır)
)

// alarmRetryFamily — SAF: kısa beklemeli sorgu ailesi mi (servis hata oranı ve
// yanıt süresinin 1 dk'lık sorguları). Consumer lag aynı öneki taşır, kapsam dışı.
func alarmRetryFamily(family string) bool {
	return family != lagImpactBackoff && (strings.HasPrefix(family, svcImpactBackoff) || strings.HasPrefix(family, rtBackoff))
}

// retryAfter — SAF: ailenin n. başarısızlıktan sonraki beklemesi.
func retryAfter(family string, failures int) time.Duration {
	if !alarmRetryFamily(family) {
		return backoffFor(failures)
	}
	if failures <= 1 {
		return impactRetryFirst
	}
	return impactRetryMax
}

// replaySpan — yargılanmamış pencere bitişleri: (from, to), iki uç hariç (unix sn).
type replaySpan struct {
	from, to int64
	min      map[int64]map[string]rtPick // yalnız yanıt süresi: tikler boyunca biriken dakikalar
}

// impactCover — bir alarmın yargılanan son pencere bitişi ve bekleyen aralıkları.
type impactCover struct {
	end  int64
	pend []replaySpan
	lost []chstore.MLMeasureGap // recorder alınca boşalır
}

// judged — SAF: end bitişi yargılandı. Arada atlanan bitiş varsa aralık açılır;
// tavanı aşan eski kısım kaybedilmiş sayılır.
func (c *impactCover) judged(det string, end int64, limit time.Duration) {
	if c.end == 0 || end <= c.end {
		c.end = max(c.end, end)
		return
	}
	if from := c.end; end-from > impactStepSec {
		if lim := end - int64(limit/time.Second); from < lim {
			c.lose(det, from, lim)
			from = lim
		}
		c.pend = append(c.pend, replaySpan{from: from, to: end})
	}
	c.end = end
}

func (c *impactCover) lose(det string, from, to int64) {
	if to > from {
		c.lost = append(c.lost, chstore.MLMeasureGap{Detector: det, From: from, To: to})
	}
}

// through — SAF: kesintisiz yargılanmış son bitiş (bekleyen aralık varsa onun başı).
func (c *impactCover) through() int64 {
	if len(c.pend) > 0 {
		return c.pend[0].from
	}
	return c.end
}

// markJudged — kilitli sarmal. TraceRED alanları: cover (dedektör → kapsam).
func (d *TraceRED) markJudged(det string, end int64) {
	limit := errReplayMax
	if det == detSvcResponseTime {
		limit = rtReplayMax
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.cover == nil {
		d.cover = map[string]*impactCover{}
	}
	if d.cover[det] == nil {
		d.cover[det] = &impactCover{}
	}
	d.cover[det].judged(det, end, limit)
}

func (d *TraceRED) clearCover(det string) {
	d.mu.Lock()
	delete(d.cover, det)
	d.mu.Unlock()
}

// nextSpan — sıradaki bekleyen aralık. Kaynağın geri dönmediği süre tavanı
// geçerse aralık bırakılır ("ölçülemedi").
func (d *TraceRED) nextSpan(det string, now time.Time) (replaySpan, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	c := d.cover[det]
	for c != nil && len(c.pend) > 0 {
		s := c.pend[0]
		if now.Unix()-s.to <= int64(errReplayMax/time.Second) {
			return s, true
		}
		c.lose(det, s.from, s.to)
		c.pend = c.pend[1:]
	}
	return replaySpan{}, false
}

// closeSpan — aralık yargılandı; verisi hiç olmayan dakikalar "ölçülemedi" kalır.
func (d *TraceRED) closeSpan(det string, s replaySpan, has func(minute int64) bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	c := d.cover[det]
	if c == nil || len(c.pend) == 0 || c.pend[0].from != s.from {
		return
	}
	c.pend = c.pend[1:]
	var from int64
	for m := s.from; m <= s.to; m += impactStepSec {
		if m < s.to && !has(m) {
			if from == 0 {
				from = m
			}
			continue
		}
		if from > 0 {
			c.lose(det, from, m)
			from = 0
		}
	}
}

// ── geçmiş olaylar ───────────────────────────────────────────────────────

// lateVerdict — bir servisin bir pencere bitişindeki kararı.
type lateVerdict struct {
	emit bool // olay sürüyor (canlı kuralın impactEmit'i)
	last bool // bitişteki dakika ihlal
	ev   func() chstore.MLEvent
}

// lateEpisode — aralıkta bulunan olay. live: aralığın sonunda hâlâ sürüyor.
type lateEpisode struct {
	ev   chstore.MLEvent
	live bool
}

// lateEpisodes — SAF: (from, to) bitişlerini sırayla yargılar. Yeniden açılma
// penceresi içindeki ikinci ateşleme aynı olaydır (canlı epizot kuralı).
// Gözlenen = en kötü an; bitiş = son ihlal dakikasının sonu.
func lateEpisodes(from, to int64, decide func(end int64, open bool) lateVerdict) []lateEpisode {
	var out []lateEpisode
	open := false
	for e := from + impactStepSec; e < to; e += impactStepSec {
		v := decide(e, open)
		if !v.emit {
			open = false
			continue
		}
		ev, endNs := v.ev(), e*1e9
		n := len(out)
		if !open && (n == 0 || ev.StartedAt-out[n-1].ev.LastSeen > int64(episodeReopenWindow)) {
			ev.LastSeen = endNs
			out = append(out, lateEpisode{ev: ev})
			open = true
			continue
		}
		open = true
		cur := &out[n-1].ev
		started, last := cur.StartedAt, cur.LastSeen
		if v.last {
			last = endNs
		}
		if ev.Observed > cur.Observed {
			*cur = ev
		}
		cur.StartedAt, cur.LastSeen = started, last
	}
	if n := len(out); n > 0 && open && out[n-1].ev.LastSeen >= (to-2*impactStepSec)*1e9 {
		out[n-1].live = true
	}
	return out
}

// settleLate — bulunan olayları canlı akışla birleştirir. live = bu tikin canlı
// olayları (aynı dedektör; başlangıcı geri çekilir). Dönüş: canlı akışa girecek
// olaylar; biten olaylar d.late'e (recorder kapalı yazar).
func (d *TraceRED) settleLate(deps Deps, found map[string][]lateEpisode, live []chstore.MLEvent) []chstore.MLEvent {
	at := map[string]int{}
	for i, ev := range live {
		at[ev.Service] = i
	}
	svcs := make([]string, 0, len(found))
	for svc := range found {
		svcs = append(svcs, svc)
	}
	sort.Strings(svcs)
	var late []chstore.MLEvent
	dropped := 0
	for _, svc := range svcs {
		for _, ep := range found[svc] {
			i, on := at[svc]
			switch {
			case on && (ep.live || live[i].StartedAt-ep.ev.LastSeen <= int64(episodeReopenWindow)):
				live[i].StartedAt = min(live[i].StartedAt, ep.ev.StartedAt)
			case !on && deps.extends(ep.ev.Detector, svc, ""): // açık koşu arada bitti: gerçek bitişiyle uzar, sonra kapanır
				if s := deps.startedAt(ep.ev.Detector, svc, ""); s > 0 {
					ep.ev.StartedAt = min(ep.ev.StartedAt, s)
				}
				at[svc] = len(live)
				live = append(live, ep.ev)
			case len(late) >= lateEventMax:
				dropped++
			default:
				ev := ep.ev
				ev.ID = chstore.MLEpisodeID(ev.ID, time.Unix(0, ev.StartedAt))
				ev.Stage = chstore.MLStageClosed
				ev.Evidence = mergeEvidence(ev.Evidence, map[string]any{"late": true})
				late = append(late, ev)
			}
		}
	}
	if len(late) > 0 || dropped > 0 {
		log.Printf("[ml] ölçülemeyen süre sonradan okundu: %d geçmiş olay yazılacak, %d tavan dışı", len(late), dropped)
	}
	d.mu.Lock()
	d.late = append(d.late, late...)
	d.mu.Unlock()
	return live
}

// errReplay — servis hata oranının bekleyen aralığı: aile başına 2 aralık sorgusu.
func (d *TraceRED) errReplay(ctx context.Context, deps Deps, fams []impFam, famOf map[int]map[string]any, live []chstore.MLEvent, cfg chstore.MLConfig, class string, now time.Time) []chstore.MLEvent {
	s, ok := d.nextSpan(detSvcErrorRate, now)
	if !ok {
		return live
	}
	deps.meter = nil
	first := s.from - (impactWindow-1)*impactStepSec // ilk bitişin (from + 1 dk) ilk dakikası
	agg := newSvcAgg()
	for _, f := range fams {
		cq, eq := svcImpactQueries(f.pin, f.fl.svc, f.fl.status)
		for _, q := range []struct{ measure, expr string }{{"count", cq}, {"err", eq}} {
			rows, skip, err := vmRangeWhole(ctx, deps, svcImpactBackoff+f.pin.ID, q.expr, time.Unix(first+impactStepSec, 0), time.Unix(s.to, 0), impactStepSec, now)
			if skip || err != nil {
				log.Printf("[ml] svc_error_rate ölçülemeyen süre okunamadı, sonraki tik yeniden denenecek (beklemede=%v): %v", skip, err)
				return live
			}
			for _, r := range rows {
				svc := groupKeyLabels(r.GroupKey)[f.fl.svc]
				for _, p := range r.Points {
					agg.add(f.idx, svc, q.measure, p.Time/1e9/impactStepSec*impactStepSec-impactStepSec, p.Value)
				}
			}
		}
		agg.errRan(f.idx)
	}
	minute := map[string]map[int64]float64{}
	svcFam := agg.emit(minute)
	d.mu.Lock()
	base, sm := d.impBase, d.impBaseSM
	d.mu.Unlock()
	found := map[string][]lateEpisode{}
	for svc := range svcFam {
		alt := false
		eps := lateEpisodes(s.from, s.to, func(end int64, open bool) lateVerdict {
			samples := svcImpactSamples(minute, svc, end)
			v := svcImpactDecideBase(samples, base[svc], cfg.MinBaselineSamples, open)
			useAlt := false
			if smS, ok := svcSMSamples(minute, svc, end); ok {
				if sv := svcImpactDecideBase(smS, sm[svc], cfg.MinBaselineSamples, open); svcErrPickAlt(v, sv) {
					v, samples, useAlt = sv, smS, true
				}
			}
			if !v.Emit {
				return lateVerdict{}
			}
			tail := samples[len(samples)-1]
			return lateVerdict{emit: true, last: tail.OK && tail.Value >= v.Threshold, ev: func() chstore.MLEvent {
				alt = useAlt
				ev := svcImpactEvent(svc, samples, v, time.Unix(end, 0), 0, cfg, class)
				return errEvidence(ev, alt, svcFam[svc], famOf)
			}}
		})
		if len(eps) > 0 {
			found[svc] = eps
		}
	}
	countPart := "\x00" + tracePart(svcRoute, svcMeasureCount)
	has := map[int64]bool{}
	for k, byT := range minute {
		if strings.HasSuffix(k, countPart) {
			for t := range byT {
				has[t] = true
			}
		}
	}
	d.closeSpan(detSvcErrorRate, s, func(m int64) bool { return has[m] })
	return d.settleLate(deps, found, live)
}

// errEvidence — SAF: olay kaydının seri ifadesi için aile kanıtı (canlı tikle aynı).
func errEvidence(ev chstore.MLEvent, alt bool, fam int, famOf map[int]map[string]any) chstore.MLEvent {
	if alt {
		ev.Evidence = mergeEvidence(ev.Evidence, map[string]any{"measure": svcMeasureSMRatio, errSourceKey: errSourceSpanmetrics})
		fam = smFamIdx
	}
	if famOf[fam] != nil {
		ev.Evidence = mergeEvidence(ev.Evidence, famOf[fam])
		ev.Evidence = mergeEvidence(ev.Evidence, map[string]any{errSourceKey: errSourceOf(fam)})
	}
	return ev
}

// rtReplay — yanıt süresinin bekleyen aralığı: tik başına en çok rtReplayPerTick
// dakika okunur, aralık tamamlanınca yargılanır.
func (d *TraceRED) rtReplay(ctx context.Context, deps Deps, fams []impFam, famOf map[int]map[string]any, live []chstore.MLEvent, cfg chstore.MLConfig, class string, now time.Time) []chstore.MLEvent {
	s, ok := d.nextSpan(detSvcResponseTime, now)
	if !ok {
		return live
	}
	deps.meter = nil
	if s.min == nil {
		s.min = map[int64]map[string]rtPick{}
	}
	order := make([]int, 0, len(fams))
	for _, f := range fams {
		order = append(order, f.idx)
	}
	asked, full := 0, true
	for m := s.from - (impactWindow-1)*impactStepSec; m < s.to; m += impactStepSec {
		if _, ok := s.min[m]; ok {
			continue
		}
		if asked == rtReplayPerTick {
			full = false
			break
		}
		asked++
		got := map[int]map[string]rtPoint{}
		for _, f := range fams {
			rows, skip, err := d.rtBucketRows(ctx, deps, rtBackoff+f.pin.ID, f, impactStepSec, time.Unix(m+impactStepSec, 0), now)
			if skip || err != nil {
				log.Printf("[ml] svc_response_time ölçülemeyen süre okunamadı, sonraki tik yeniden denenecek (beklemede=%v): %v", skip, err)
				d.keepMinutes(s)
				return live
			}
			got[f.idx] = rtFromBuckets(rows, f.fl.svc, pinMsScale(f.pin))
		}
		s.min[m] = rtPickFirst(order, got)
	}
	if !full {
		d.keepMinutes(s)
		return live
	}
	d.mu.Lock()
	bases := d.rtBase
	d.mu.Unlock()
	found := map[string][]lateEpisode{}
	for _, svc := range rtEligible(bases, cfg.MinBaselineSamples) {
		eps := lateEpisodes(s.from, s.to, func(end int64, open bool) lateVerdict {
			w := rtWindow{end: end, min: s.min, blindFrom: -1}
			samples, fam := rtSamples(w, svc)
			pool := rtPoolOf(w, svc)
			v := rtDecide(samples, pool, bases[svc], cfg.MinBaselineSamples, open)
			if !v.Emit {
				return lateVerdict{}
			}
			tail := samples[v.Lead][impactWindow-1]
			return lateVerdict{emit: true, last: tail.OK && tail.Value >= v.M[v.Lead].Threshold, ev: func() chstore.MLEvent {
				ev := rtEvent(svc, samples, pool, v, time.Unix(end, 0), 0, cfg, class)
				if famOf[fam] != nil {
					ev.Evidence = mergeEvidence(ev.Evidence, famOf[fam])
				}
				return ev
			}}
		})
		if len(eps) > 0 {
			found[svc] = eps
		}
	}
	d.closeSpan(detSvcResponseTime, s, func(m int64) bool { return len(s.min[m]) > 0 })
	return d.settleLate(deps, found, live)
}

// keepMinutes — okunan dakikalar sonraki tike kalır (yeniden sorulmaz).
func (d *TraceRED) keepMinutes(s replaySpan) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if c := d.cover[detSvcResponseTime]; c != nil && len(c.pend) > 0 && c.pend[0].from == s.from {
		c.pend[0].min = s.min
	}
}

// ── recorder ─────────────────────────────────────────────────────────────

// gapDetector — ölçülemeyen süresini izleyen dedektör.
type gapDetector interface {
	seedCover(covered map[string]int64)
	takeCover() (covered map[string]int64, lost []chstore.MLMeasureGap, late []chstore.MLEvent)
}

// seedCover — yeni lider saklı kapsamdan başlar: pod değişimi sırasında geçen
// süre de sonradan yargılanır. Süreçteki eski kapsam silinir.
func (d *TraceRED) seedCover(covered map[string]int64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.cover, d.late = map[string]*impactCover{}, nil
	for _, det := range []string{detSvcErrorRate, detSvcResponseTime} {
		if end := covered[det]; end > 0 {
			d.cover[det] = &impactCover{end: end}
		}
	}
}

func (d *TraceRED) takeCover() (map[string]int64, []chstore.MLMeasureGap, []chstore.MLEvent) {
	d.mu.Lock()
	defer d.mu.Unlock()
	covered := map[string]int64{}
	var lost []chstore.MLMeasureGap
	for det, c := range d.cover {
		covered[det] = c.through()
		lost = append(lost, c.lost...)
		c.lost = nil
	}
	late := d.late
	d.late = nil
	sort.Slice(lost, func(i, j int) bool { return lost[i].From < lost[j].From })
	return covered, lost, late
}

func (r *Recorder) gapDetector() gapDetector {
	for _, det := range r.detectors {
		if g, ok := det.(gapDetector); ok {
			return g
		}
	}
	return nil
}

// loadCover — liderliğin ilk tikinde saklı kapsam. Okunamazsa sonraki tik dener.
func (r *Recorder) loadCover(ctx context.Context) {
	g := r.gapDetector()
	if g == nil || r.coverLoaded {
		return
	}
	st, err := r.store.GetMLMeasureState(ctx)
	if err != nil {
		log.Printf("[ml] ölçüm kapsamı okunamadı: %v", err)
		return
	}
	g.seedCover(st.Covered)
	r.measure, r.coverLoaded = st, true
}

// writeLate — tik sonunda: geçmiş olaylar KAPALI yazılır (koşu izleyicisine,
// Problem kararına ve bildirime girmez), kapsam ve ölçülemeyen aralıklar saklanır.
func (r *Recorder) writeLate(ctx context.Context, deps Deps, cfg chstore.MLConfig, isBatch func(string) bool, loadParts map[string]bool, gateMode string, now time.Time) error {
	g := r.gapDetector()
	if g == nil || !r.coverLoaded {
		return nil
	}
	covered, lost, late := g.takeCover()
	late, _ = batchFilter(late, isBatch, loadParts)
	started := map[string]time.Time{}
	for _, ev := range late {
		started[ev.ID] = time.Unix(0, ev.StartedAt).Add(impactViolations * impactStepSec * time.Second)
	}
	detected := func(id string) time.Time { return started[id] }
	errBudget, rtBudget := errRecordMaxPerTick, rtRecordMaxPerTick
	attachErrorRateRecords(ctx, deps, cfg, late, true, detected, nil, &errBudget, now)
	attachSvcRTRecords(ctx, deps, cfg, late, true, detected, nil, &rtBudget, now)
	var first error
	for _, ev := range late {
		if err := r.store.UpsertMLEvent(ctx, applyRecordContract(ev, gateMode)); err != nil && first == nil {
			first = fmt.Errorf("geçmiş olay yazılamadı: %w", err)
		}
	}
	next := r.measure.Advance(covered, lost, now)
	if err := r.store.SaveMLMeasureState(ctx, next); err != nil {
		if first == nil {
			first = fmt.Errorf("ölçüm kapsamı yazılamadı: %w", err)
		}
	}
	r.measure = next
	return first
}
