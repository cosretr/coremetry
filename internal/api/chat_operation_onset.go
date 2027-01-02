package api

// chat_operation_onset.go — "ne zamandan beri?" (prod dışa aktarımı
// 2026-12-16): ön-getirme yalnız pencere ile önceki eşit pencerenin toplamını
// taşıyordu; başlangıcı soran soru cevapsız kalıyordu. Burada dilimli seyir
// okunur (chstore OperationREDSeries) ve başlangıç DETERMİNİSTİK hesaplanır:
// model yalnız söyler, kestirmez.

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	opHistoryMinS     = 24 * 3600      // en kısa seyir: son 24 saat
	opHistoryMaxS     = 14 * 24 * 3600 // MV okuması sınırlı kalsın
	opHistoryMaxSlots = 56
	opOnsetMinCalls   = 5 // daha az çağrılı dilimin yüzdeliği gürültüdür
	opOnsetMinSlots   = 6 // daha az dilimde başlangıç aranmaz
)

// opHistory — seyrin kanıtı. nil = okunmadı.
type opHistory struct {
	From, To time.Time
	StepS    int
	Points   []chstore.OpREDPoint
	Failed   bool
}

// opHistoryPlan — SAF: seyir penceresi ve dilim boyu. RED penceresinin en az
// iki katı (öncesi görünsün), 24 saat ile 14 gün arası; 14 günden uzun
// pencerede pencerenin kendisi.
func opHistoryPlan(rangeS int64, to time.Time) (from time.Time, stepS int) {
	span := max(rangeS, min(max(2*rangeS, opHistoryMinS), opHistoryMaxS))
	stepS = 86400
	for _, st := range []int{1800, 3600, 3 * 3600, 6 * 3600, 12 * 3600} {
		if span/int64(st) <= opHistoryMaxSlots {
			stepS = st
			break
		}
	}
	// Dilim başına hizalı: ilk dilim yarım kalıp düşük görünmesin.
	return to.Add(-time.Duration(span) * time.Second).Truncate(time.Duration(stepS) * time.Second), stepS
}

func (s *Server) readOpHistory(ctx context.Context, svc string, t opTarget, rangeS int64, to time.Time) *opHistory {
	h := &opHistory{To: to}
	h.From, h.StepS = opHistoryPlan(rangeS, to)
	route := ""
	if !t.HasSpan {
		route = t.Route
	}
	pts, err := s.store.OperationREDSeries(ctx, svc, t.Name, route, h.From, to, h.StepS)
	h.Points, h.Failed = pts, err != nil
	return h
}

// opOnset — tek ölçünün başlangıcı.
type opOnset struct {
	At            time.Time
	Before, After float64 // ortancalar
	Single        bool    // yalnız son dilim yüksek
}

// findOnset — SAF: seriyi iki düzeye en iyi bölen nokta (iki yanın ortancasına
// log uzaklık toplamı en küçük). Yükseliş sayılması için sonrası / öncesi
// ratio katını ve mutlak farkı aşmalı, sonraki dilimlerin en az üçte ikisi
// orta çizginin üstünde kalmalı (tek sıçrama başlangıç değildir). Tek kalan son
// dilim yalnız oranın iki katında ve Single işaretiyle döner.
func findOnset(at []time.Time, v []float64, floor, ratio, minAbs float64) (opOnset, bool) {
	n := len(v)
	if n < opOnsetMinSlots || len(at) != n {
		return opOnset{}, false
	}
	lv := make([]float64, n)
	for i, x := range v {
		lv[i] = math.Log(max(x, floor))
	}
	best, bestCost := 0, math.Inf(1)
	for k := 2; k <= n-1; k++ {
		ml, mr := medianF(lv[:k]), medianF(lv[k:])
		cost := 0.0
		for i, x := range lv {
			if i < k {
				cost += math.Abs(x - ml)
			} else {
				cost += math.Abs(x - mr)
			}
		}
		if cost < bestCost-1e-9 {
			best, bestCost = k, cost
		}
	}
	o := opOnset{At: at[best], Before: medianF(v[:best]), After: medianF(v[best:]), Single: best == n-1}
	need := ratio
	if o.Single {
		need *= 2
	}
	if max(o.After, floor) < need*max(o.Before, floor) || o.After-o.Before < minAbs {
		return opOnset{}, false
	}
	mid, above := (medianF(lv[:best])+medianF(lv[best:]))/2, 0
	for _, x := range lv[best:] {
		if x > mid {
			above++
		}
	}
	return o, 3*above >= 2*(n-best)
}

// medianF — SAF: ortanca (girdi değişmez; boş → 0).
func medianF(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	c := append([]float64(nil), v...)
	sort.Float64s(c)
	if m := len(c) / 2; len(c)%2 == 1 {
		return c[m]
	} else {
		return (c[m-1] + c[m]) / 2
	}
}

// onsets — p99 ve hata oranı başlangıçları; usable = yeterli çağrılı dilim.
func (h *opHistory) onsets() (lat, errs opOnset, latOK, errOK bool, usable []chstore.OpREDPoint) {
	var at []time.Time
	var p99, er []float64
	for _, p := range h.Points {
		if p.Calls < opOnsetMinCalls {
			continue
		}
		usable = append(usable, p)
		at, p99, er = append(at, p.Start), append(p99, p.P99Ms), append(er, p.ErrorRate())
	}
	lat, latOK = findOnset(at, p99, 1, 1.5, 10)
	errs, errOK = findOnset(at, er, 0.005, 2, 0.01)
	return lat, errs, latOK, errOK, usable
}

func ratePctTR(f float64) string { return "%" + trNum(f*100) }

// onsetText — SAF: modele giden "ne zamandan beri" satırları ("" = seyir yok).
func (h *opHistory) onsetText(loc *time.Location) string {
	if h == nil {
		return ""
	}
	if h.Failed {
		return "Ne zamandan beri: dilimli seyir okunamadı; başlangıç zamanı söylenemez.\n"
	}
	span := fmtAgoTR(int64(h.To.Sub(h.From) / time.Second))
	lat, errs, latOK, errOK, usable := h.onsets()
	if len(usable) < opOnsetMinSlots {
		return fmt.Sprintf("Ne zamandan beri: son %s içinde yeterli çağrı alan dilim az (%d); başlangıç hesaplanamadı.\n", span, len(usable))
	}
	line := func(name string, o opOnset, ok bool, f func(float64) string, val func(chstore.OpREDPoint) float64) string {
		if ok {
			tail := "o zamandan beri sürüyor"
			if o.Single {
				tail = "yalnız son dilim, kesin değil"
			}
			return fmt.Sprintf("Ne zamandan beri (%s): %s diliminde yükseldi, %s; öncesi ortanca %s, sonrası %s.\n",
				name, stampIn(o.At, "02.01 15:04", loc), tail, f(o.Before), f(o.After))
		}
		vals, top := make([]float64, len(usable)), usable[0]
		for i, p := range usable {
			vals[i] = val(p)
			if val(p) > val(top) {
				top = p
			}
		}
		return fmt.Sprintf("Ne zamandan beri (%s): son %s içinde kalıcı bir yükselme yok; ortanca %s, en yüksek %s (%s).\n",
			name, span, f(medianF(vals)), f(val(top)), stampIn(top.Start, "02.01 15:04", loc))
	}
	return line("p99", lat, latOK, endpointDurTR, func(p chstore.OpREDPoint) float64 { return p.P99Ms }) +
		line("hata oranı", errs, errOK, ratePctTR, chstore.OpREDPoint.ErrorRate)
}

// onsetSentence — SAF: kartın değişim cümlesine ek; yalnız kesin başlangıçta ve
// kart zaten değişim söylüyorsa.
func (h *opHistory) onsetSentence(delta string, loc *time.Location) string {
	if h == nil || h.Failed || delta == "" {
		return ""
	}
	lat, errs, latOK, errOK, _ := h.onsets()
	var parts []string
	if latOK && !lat.Single {
		parts = append(parts, fmt.Sprintf("p99 %s diliminden beri yüksek (öncesi %s)", stampIn(lat.At, "02.01 15:04", loc), endpointDurTR(lat.Before)))
	}
	if errOK && !errs.Single {
		parts = append(parts, fmt.Sprintf("hata oranı %s diliminden beri yüksek (öncesi %s)", stampIn(errs.At, "02.01 15:04", loc), ratePctTR(errs.Before)))
	}
	if len(parts) == 0 {
		return ""
	}
	s := strings.Join(parts, "; ")
	return " " + strings.ToUpper(s[:1]) + s[1:] + "."
}

// table — SAF: dilimli seyir ("" = yok).
func (h *opHistory) table(loc *time.Location) string {
	if h == nil || len(h.Points) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Seyir (yeniden eskiye, %s dilimler%s; dilim başı · çağrı · hata · p50 / p95 / p99):\n", fmtAgoTR(int64(h.StepS)), zoneTagTR(loc))
	for i := len(h.Points) - 1; i >= 0; i-- { // tavan eskileri kırpar
		p := h.Points[i]
		fmt.Fprintf(&b, "- %s · %s · %s · %s / %s / %s\n", stampIn(p.Start, "02.01 15:04", loc), fmtTRCount(p.Calls), ratePctTR(p.ErrorRate()),
			endpointDurTR(p.P50Ms), endpointDurTR(p.P95Ms), endpointDurTR(p.P99Ms))
	}
	return b.String()
}

// opLatencyDetailTR — SAF: p50 / p95 / ortalama satırı ("" = ölçülmedi).
func opLatencyDetailTR(c, pr chstore.OpRED) string {
	var parts []string
	for _, x := range []struct {
		name      string
		cur, prev float64
	}{{"ortalama", c.AvgMs, pr.AvgMs}, {"p50", c.P50Ms, pr.P50Ms}, {"p95", c.P95Ms, pr.P95Ms}} {
		if x.cur <= 0 {
			continue
		}
		s := x.name + " " + endpointDurTR(x.cur)
		if x.prev > 0 {
			s += " (önce " + endpointDurTR(x.prev) + ")"
		}
		parts = append(parts, s)
	}
	if len(parts) == 0 {
		return ""
	}
	return "Yanıt süresi: " + strings.Join(parts, " · ") + "\n"
}
