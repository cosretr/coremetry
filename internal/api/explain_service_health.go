package api

// explain_service_health.go — servis sağlığı ✨ Explain ("AI triage"; arama
// sonucu ✨ → sohbet açıklama turu, `?ai=service-health:<svc>:<fromNs>:<toNs>`).
//
// v0.10.1405 (Tek CoSRE adım 2; operatör: "Trace ve exception üzerinden
// çalışan Ask CoSRE açıklamaları güzel ama sanki ayrı drawer hissi, CoSRE
// bütünselliğine uymuyor."): api.go'dan taşındı; buildServiceHealthExplain'in
// iki çağıranı (HTTP düğmesi + sohbetin açıklama turu, pencere `?ai=` kodeğinin
// service-health:<svc>:<fromNs>:<toNs> segmentlerinden) aynı explainBuilt'i —
// yani aynı istem çiftini ve explainCacheKey(SystemPromptServiceHealth(), user,
// "") anahtarını — kullanır. Gövde v0.10.1404'teki handler'ın aynısı.
//
// 2026-12-19 (AI girişleri denetimi S13 + S15, D2 a / D8 a):
//   - HTTP ucu (POST /api/copilot/explain-service) kaldırıldı: istemcide
//     çağıranı yoktu. Kurucunun tek çağıranı sohbet açıklama turu (arama ✨,
//     `?ai=service-health:…`).
//   - Girdi artık guided "X nasıl" ile AYNI deterministik HÜKÜM satırıyla
//     başlar (serviceHealthVerdict; RED çifti readServiceREDPair, hatalı trace
//     serviceVerdictErrTraceFilter, açık problem tavanı serviceVerdictProblemCap).
//     İstem modelin seviyeyi ve oranı bu satırdan almasını söyler.

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/healthverdict"
)

// buildServiceHealthExplain — servisin üç RED serisi (RPS / hata oranı / P99)
// + açık problemleri, verilen pencerede.
func (s *Server) buildServiceHealthExplain(ctx context.Context, service string, from, to time.Time) (explainBuilt, error) {
	st := s.explainReads()
	// Service-name predicate as a structured filter — the
	// SpanMetricFilter API takes []FilterExpr, not a DSL
	// string. One filter chip is all we need here.
	svcFilter := []chstore.FilterExpr{{Key: "service.name", Op: "=", Values: []string{service}}}
	// v0.9.392 (Faz B-2) — üç ayrı sorgu tek Multi'ye indi: aynı WHERE,
	// tek CH taraması (SPA'nın batch yolu ile aynı şekil). Soft-fail aynı.
	redM, step, redErr := st.QuerySpanMetricMulti(ctx, chstore.SpanMetricBatchFilter{
		Filters: svcFilter, From: from, To: to, GroupBy: []string{"name"},
		Aggs: []chstore.SpanMetricAggSpec{
			{Name: "rate", Aggregation: "rate"},
			{Name: "error_rate", Aggregation: "error_rate"},
			{Name: "p99", Aggregation: "p99", Field: "duration_ms"},
		},
	})
	rps, errs, p99 := redM["rate"], redM["error_rate"], redM["p99"]

	// Active problems for context (guided guidedProblemFilter ile aynı süzgeç + tavan).
	probs, probErr := st.ListProblems(ctx, guidedProblemFilter(service, "", serviceVerdictProblemCap))
	var probLines string
	for _, p := range probs {
		pv, pt, pu := chstore.ProblemDisplay(p)
		probLines += fmt.Sprintf("  • [%s] %s — %s: value=%.2f%s threshold=%.2f%s\n",
			strings.ToUpper(p.Severity), p.RuleName, p.Metric, pv, pu, pt, pu)
	}

	openN := s.explainOpenProblems(ctx, probs)
	openN.Unread = probErr != nil
	snap := map[string]any{
		"service":              service,
		"window":               fmt.Sprintf("%s → %s", from.UTC().Format(time.RFC3339), to.UTC().Format(time.RFC3339)),
		"rpsByOperation":       summarizeHealthSeries(rps, 3),
		"errorRateByOperation": summarizeHealthSeries(errs, 3),
		"p99MsByOperation":     summarizeHealthSeries(p99, 3),
		"openProblems":         len(probs),
	}
	// Okunamayan bölüm sayı yazmaz: model 0'ı "sorun yok" diye anlatıyordu.
	if redErr != nil {
		snap["operationSeriesUnread"] = true
	}
	if probErr != nil {
		delete(snap, "openProblems")
		snap["openProblemsUnread"] = true
	}
	payload, _ := json.Marshal(snap)
	words := healthSeriesWordsTR(rps, errs, p99, healthFrameOf(from, to, step))
	user := fmt.Sprintf("%s%sService health snapshot:\n%s\n%s",
		s.serviceHealthExplainVerdict(ctx, st, service, from, to, openN),
		words,
		string(payload),
		func() string {
			if probLines == "" {
				return ""
			}
			return "Active problems:\n" + probLines
		}(),
	)
	b := newExplainBuilt(copilot.SystemPromptServiceHealth(), user)
	b.Label = service
	b.Service = service
	b.Links = []guidedAnswerLink{{Label: service + " servisini aç", Href: "/service?name=" + url.QueryEscape(service)}}
	return b, nil
}

// serviceHealthExplainVerdict — S13: guided HÜKÜM satırı (aynı okuma, aynı
// eşik). Servis düzeyi hata oranı satırı modelin anlatacağı TEK oran.
func (s *Server) serviceHealthExplainVerdict(ctx context.Context, st explainStore, service string, from, to time.Time, openN healthverdict.OpenProblems) string {
	cur, base, curErr, _ := readServiceREDPair(ctx, st, service, from, to)
	errTraces := 0
	if rows, _, _, err := st.GetTraces(ctx, serviceVerdictErrTraceFilter(service, "", from, to)); err == nil {
		errTraces = len(rows)
	}
	vl, vr, vn := serviceHealthVerdict(cur, base, curErr, openN, errTraces)
	out := renderServiceHealthVerdictTR(vl, vr, vn)
	if curErr == nil && cur.Spans > 0 {
		out += fmt.Sprintf("SERVİS HATA ORANI (span, 4xx dahil): %%%.2f (önceki pencere %%%.2f) · p99 %.0f ms\n", cur.ErrorRate, base.ErrorRate, cur.P99Ms)
	}
	// Okumalar ortam süzgeci uygulamaz (kodekte ortam yok); model bunu bilsin,
	// sayfada tek ortam seçiliyken cevap o ortama ait sanılmasın.
	return out + "KAPSAM: servisin bütün ortamları birlikte.\n\n"
}

// healthSeriesSummary — bir operasyon serisinin şekli (min / max / ort / son).
type healthSeriesSummary struct {
	Name    string  `json:"name"`
	Min     float64 `json:"min"`
	Max     float64 `json:"max"`
	Avg     float64 `json:"avg"`
	Current float64 `json:"current"`
}

// summarizeHealthSeries — SAF: seriyi küçük bir JSON şekline sıkıştırır.
// Compact the series into a small JSON blob the LLM can reason about — full
// point lists are token-heavy and the model only needs the shape (min / max /
// current / trend) per operation. We pick the top-N operations by rate so a
// noisy 50-operation service doesn't dominate the prompt. (v0.10.1405 —
// handler'ın kapanışından çıkarıldı; gövde ve alan sırası aynı.)
func summarizeHealthSeries(rows []chstore.SpanMetricSeries, topN int) []healthSeriesSummary {
	type bag struct {
		name string
		sum  float64
		cnt  int
		mn   float64
		mx   float64
		last float64
	}
	bags := []bag{}
	for _, s := range rows {
		b := bag{name: strings.Join(s.GroupKey, " / "), mn: 1e300}
		for _, p := range s.Points {
			b.sum += p.Value
			b.cnt++
			if p.Value < b.mn {
				b.mn = p.Value
			}
			if p.Value > b.mx {
				b.mx = p.Value
			}
			b.last = p.Value
		}
		if b.cnt > 0 {
			bags = append(bags, b)
		}
	}
	// Sort by sum desc, top N.
	for i := 0; i < len(bags); i++ {
		for j := i + 1; j < len(bags); j++ {
			if bags[j].sum > bags[i].sum {
				bags[i], bags[j] = bags[j], bags[i]
			}
		}
	}
	if len(bags) > topN {
		bags = bags[:topN]
	}
	out := make([]healthSeriesSummary, 0, len(bags))
	for _, b := range bags {
		avg := 0.0
		if b.cnt > 0 {
			avg = b.sum / float64(b.cnt)
		}
		out = append(out, healthSeriesSummary{
			Name: b.name, Min: b.mn, Max: b.mx, Avg: avg, Current: b.last,
		})
	}
	return out
}

const (
	// healthSeriesVolatileSpread — serinin en düşük–en yüksek farkı
	// ortalamasının yarısını geçerse "oynak". Hüküm eşiği DEĞİL (o
	// healthverdict'te): yalnız modelin 153–1765 ms için "stabil" demesini
	// önleyen söz.
	healthSeriesVolatileSpread = 0.5
	// healthSeriesTrendShare — oynak olmayan seride son üçte birin ortalaması
	// ilk üçte birinkinden bu oranda ayrılıyorsa "yükseliyor" / "düşüyor".
	healthSeriesTrendShare = 0.2
	// healthErrFlatPoints — hata oranı bu kadar puandan az oynadıysa "düz"
	// (%0,1 → %0,3 oransal olarak büyük, pratikte düz).
	healthErrFlatPoints = 1.0
	// healthErrVolatilePoints — hata oranı bu kadar puandan çok oynadıysa düz
	// denmez (oran yükseldikçe oransal eşik büyüyor: %30–%45).
	healthErrVolatilePoints = 10.0
	// healthSeriesMinPoints — bundan az dilimde eğilim sözü yazılmaz.
	healthSeriesMinPoints = 3
)

// healthFrame — sözlerin dayandığı dilim çerçevesi. Dilimler epoch'a hizalı,
// pencere değil: kenardaki yarım dilimin istek hızı düşük çıkar (hız =
// sayı / dilim süresi) ve düz trafik "son dilimde düştü" görünür. Sözler
// yalnız pencereye tam sığan dilimlerden kurulur; JSON olduğu gibi kalır.
type healthFrame struct {
	StepSec int
	FirstNs int64 // ilk tam dilimin başı
	EndNs   int64 // son tam dilimin sonu
}

// healthFrameOf — SAF. Dilim süresi bilinmiyorsa sıfır çerçeve: hiçbir dilim
// elenmez, sayıya dayanan sözler yazılmaz.
func healthFrameOf(from, to time.Time, stepSec int) healthFrame {
	if stepSec <= 0 {
		return healthFrame{}
	}
	st := int64(stepSec) * int64(time.Second)
	return healthFrame{StepSec: stepSec, FirstNs: (from.UnixNano() + st - 1) / st * st, EndNs: to.UnixNano() / st * st}
}

// buckets — penceredeki tam dilim sayısı (0 = bilinmiyor).
func (f healthFrame) buckets() int {
	if f.StepSec <= 0 || f.EndNs <= f.FirstNs {
		return 0
	}
	return int((f.EndNs - f.FirstNs) / (int64(f.StepSec) * int64(time.Second)))
}

// healthShape — bir operasyonun tam dilimlerden hesaplanan şekli.
type healthShape struct {
	healthSeriesSummary
	Vals []float64
	// TailGap — pencerenin son tam diliminde istek yok: "son" değer daha
	// eski bir dilimin.
	TailGap bool
}

// healthShapes — SAF: JSON'la aynı ilk-N seçim, tam dilimlerin değerleri.
// Hiç tam dilimi olmayan seri düşer (sayıları JSON'da durur).
func healthShapes(rows []chstore.SpanMetricSeries, topN int, f healthFrame) []healthShape {
	byName := map[string]chstore.SpanMetricSeries{}
	for _, s := range rows {
		byName[strings.Join(s.GroupKey, " / ")] = s
	}
	var out []healthShape
	for _, x := range summarizeHealthSeries(rows, topN) {
		full := chstore.SpanMetricSeries{GroupKey: []string{x.Name}}
		for _, p := range byName[x.Name].Points {
			if f.StepSec > 0 && (p.Time < f.FirstNs || p.Time >= f.EndNs) {
				continue
			}
			full.Points = append(full.Points, p)
		}
		sum := summarizeHealthSeries([]chstore.SpanMetricSeries{full}, 1)
		if len(sum) == 0 {
			continue
		}
		h := healthShape{healthSeriesSummary: sum[0]}
		for _, p := range full.Points {
			h.Vals = append(h.Vals, p.Value)
		}
		last := full.Points[len(full.Points)-1].Time
		h.TailGap = f.StepSec > 0 && last+int64(f.StepSec)*int64(time.Second) < f.EndNs
		out = append(out, h)
	}
	return out
}

// lastTR — "son" sözü; son tam dilimde istek yoksa bunu söyler.
func (h healthShape) lastTR() string {
	if h.TailGap {
		return "istek gelen son dilimde"
	}
	return "son"
}

// healthSeriesShapeTR — SAF: serinin hazır sözü. points: değerler hata oranı
// (yüzde puanı) ise mutlak puan eşikleri de uygulanır.
func healthSeriesShapeTR(vals []float64, points bool) string {
	n := len(vals)
	if n < healthSeriesMinPoints {
		return "eğilim için yeterli dilim yok"
	}
	mean := func(vs []float64) float64 {
		sum := 0.0
		for _, v := range vs {
			sum += v
		}
		return sum / float64(len(vs))
	}
	mn, mx := vals[0], vals[0]
	for _, v := range vals {
		mn, mx = math.Min(mn, v), math.Max(mx, v)
	}
	spread, floor := mx-mn, 0.0
	if points {
		floor = healthErrFlatPoints
	}
	if spread <= floor {
		return "düz"
	}
	if spread > healthSeriesVolatileSpread*math.Abs(mean(vals)) {
		return "oynak"
	}
	head, tail := mean(vals[:n/3]), mean(vals[n-n/3:])
	if d := tail - head; math.Abs(d) > floor && math.Abs(d) >= healthSeriesTrendShare*math.Abs(head) {
		if d > 0 {
			return "yükseliyor"
		}
		return "düşüyor"
	}
	if points && spread > healthErrVolatilePoints {
		return "oynak"
	}
	return "düz"
}

// healthErrSampleTR — SAF: SON hata oranı az istekten hesaplandıysa
// (serviceReportOpMinCalls altı) dayandığı sayıları söyleyen cümle; yoksa "".
// İstek sayısı aynı operasyonun istek hızı × dilim süresidir. Cümle yalnız
// sayıyı verir, "bozulma yok" demez: 15 istekten 15'i hatalı olabilir.
func healthErrSampleTR(errPct, lastRPS float64, stepSec int) string {
	n := math.Round(lastRPS * float64(stepSec))
	if stepSec <= 0 || n <= 0 || n >= serviceReportOpMinCalls {
		return ""
	}
	return fmt.Sprintf(" AZ İSTEK: son oran %d saniyelik tek dilimden; o dilimde %.0f istek var, hatalı olan %.0f. Tek bir istek bu oranı yaklaşık %.0f puan değiştirir.",
		stepSec, n, math.Round(errPct*n/100), 100/n)
}

// healthNum — SAF: sıfır olmayan değer "0" yazılmaz (küçük değerde iki
// anlamlı basamak).
func healthNum(v float64) string {
	a := math.Abs(v)
	switch {
	case a >= 10:
		return fmt.Sprintf("%.0f", v)
	case a >= 1 || a == 0:
		return trNum(v)
	case a < 1e-9:
		return "0'a çok yakın"
	}
	s := strconv.FormatFloat(v, 'f', int(math.Ceil(-math.Log10(a)))+1, 64)
	return strings.Replace(strings.TrimRight(strings.TrimRight(s, "0"), "."), ".", ",", 1)
}

// healthPct — SAF: yüzde; 100'ün altındaki oran "100" diye yuvarlanmaz.
func healthPct(v float64) string {
	if v <= 99 || v >= 100 {
		return healthNum(v)
	}
	return strings.Replace(strconv.FormatFloat(math.Min(math.Round(v*100)/100, 99.99), 'f', -1, 64), ".", ",", 1)
}

// healthSeriesWordsTR — SAF: JSON'daki serilerin (aynı ilk-3 seçim) düz sözü:
// aralık, son değer, oynak / düz / yükseliyor / düşüyor ve az istekle
// hesaplanan hata oranı. Küçük model ham min / max sayılarını yorumlamasın;
// sayıların kendisi JSON'da durur.
func healthSeriesWordsTR(rps, errs, p99 []chstore.SpanMetricSeries, f healthFrame) string {
	num := healthNum
	total := f.buckets()
	var lead, b strings.Builder
	leadP99, leadErr := healthLeadSeries(healthShapes(p99, 3, f), false), healthLeadSeries(healthShapes(errs, 3, f), true)
	// to — satır öne çıkanlara mı, kalanlara mı yazılır.
	to := func(name, pick string) *strings.Builder {
		if name == pick && pick != "" {
			return &lead
		}
		return &b
	}
	for _, x := range healthShapes(p99, 3, f) {
		fmt.Fprintf(to(x.Name, leadP99), "- %s p99: %s ile %s ms arasında, ortalama %s ms, %s %s ms; %s.\n",
			x.Name, num(x.Min), num(x.Max), num(x.Avg), x.lastTR(), num(x.Current), healthSeriesShapeTR(x.Vals, false))
	}
	calls := map[string]healthShape{}
	for _, x := range healthShapes(rps, len(rps), f) {
		calls[x.Name] = x
	}
	for _, x := range healthShapes(errs, 3, f) {
		if x.Max == 0 {
			fmt.Fprintf(&b, "- %s hata oranı: pencere boyunca %%0.\n", x.Name)
			continue
		}
		always := ""
		if x.Min > 0 && len(x.Vals) >= healthSeriesMinPoints {
			always = " Hata istek gelen her dilimde var."
		}
		c := calls[x.Name] // yoksa 0 → istek sayısı bilinmiyor, cümle yazılmaz
		fmt.Fprintf(to(x.Name, leadErr), "- %s hata oranı: %%%s ile %%%s arasında, dilimlerin ortalaması %%%s, %s %%%s; %s.%s%s\n",
			x.Name, healthPct(x.Min), healthPct(x.Max), healthPct(x.Avg), x.lastTR(), healthPct(x.Current), healthSeriesShapeTR(x.Vals, true),
			always, healthErrSampleTR(x.Current, c.Current, f.StepSec))
	}
	for _, x := range healthShapes(rps, 3, f) {
		if n := len(x.Vals); n < total {
			// Sorgu isteksiz dilimi döndürmez: aralık yalnız dolu dilimlerin.
			zeroed := append(append([]float64(nil), x.Vals...), make([]float64, total-n)...)
			fmt.Fprintf(&b, "- %s istek: %d dilimin yalnız %d tanesinde istek var; o dilimlerde dakikada %s ile %s arasında, %s %s; pencere ortalaması dakikada %s; %s.\n",
				x.Name, total, n, num(x.Min*60), num(x.Max*60), x.lastTR(), num(x.Current*60), num(x.Avg*60*float64(n)/float64(total)), healthSeriesShapeTR(zeroed, false))
			continue
		}
		fmt.Fprintf(&b, "- %s istek: dakikada %s ile %s arasında, ortalama %s, son %s; %s.\n",
			x.Name, num(x.Min*60), num(x.Max*60), num(x.Avg*60), num(x.Current*60), healthSeriesShapeTR(x.Vals, false))
	}
	if b.Len()+lead.Len() == 0 {
		return ""
	}
	out := "OPERASYON SERİLERİ (sunucu hesabı, yalnız tam dilimler; sayıyı ve oynak / düz / yükseliyor / düşüyor sözünü aynen kullan, snapshot'taki \"current\" yarım dilim olabilir):\n"
	if lead.Len() > 0 {
		out += "ÖNE ÇIKAN (sunucu seçti; cevapta en çok bunlar anılır):\n" + lead.String()
	}
	if b.Len() > 0 {
		out += "DİĞER SERİLER (bağlam; cevapta sayma):\n" + b.String()
	}
	return out + "\n"
}

// healthLeadSeries — SAF: öne çıkan seri; model dokuz satırın dokuzunu da
// tekrar ediyordu. Yükselen ve oynak serilerden tepesi en yüksek olan; eşitlikte
// yükselen. Söz büyüklükten önce gelince 14 ms'lik artış 9 saniyelik oynak
// seriyi bağlama indiriyordu.
// Düz, düşen ve (hata oranında) hep %0 olan seri öne çıkmaz.
func healthLeadSeries(xs []healthShape, points bool) string {
	name, rank, peak := "", 0, 0.0
	for _, x := range xs {
		r := map[string]int{"yükseliyor": 2, "oynak": 1}[healthSeriesShapeTR(x.Vals, points)]
		if points && r == 0 && x.Min > 0 {
			r = 1 // düz ama sürekli hata
		}
		if r > 0 && (name == "" || x.Max > peak || x.Max == peak && r > rank) {
			name, rank, peak = x.Name, r, x.Max
		}
	}
	return name
}

// explainOpenProblems — arama ✨ HÜKÜM'ü için açık problem kırılımı (P1/P2 =
// Sorunlu). Öncelik guided yolla aynı zincirden (enrichProblemsForRead);
// depo bağlı değilse (test sunucusu) yalnız sayım.
func (s *Server) explainOpenProblems(ctx context.Context, probs []chstore.Problem) healthverdict.OpenProblems {
	if s.store == nil {
		return healthverdict.OpenProblems{Total: len(probs)}
	}
	return openProblemsOf(s.enrichProblemsForRead(ctx, probs))
}
