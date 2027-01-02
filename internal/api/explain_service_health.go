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
	words := healthSeriesWordsTR(rps, errs, p99, step)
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
	// ortalamasının yarısını geçerse "oynak", altında "düz". Hüküm eşiği
	// DEĞİL (o healthverdict'te): yalnız modelin 153–1765 ms için "stabil"
	// demesini önleyen söz.
	healthSeriesVolatileSpread = 0.5
	// healthErrFlatPoints — hata oranı bu kadar puandan az oynadıysa "düz"
	// (%0,1 → %0,3 oransal olarak büyük, pratikte düz).
	healthErrFlatPoints = 1.0
)

// healthSeriesShapeTR — SAF: serinin hazır sözü.
func healthSeriesShapeTR(mn, mx, avg, flatFloor float64) string {
	if spread := mx - mn; spread > flatFloor && spread > healthSeriesVolatileSpread*math.Abs(avg) {
		return "oynak"
	}
	return "düz"
}

// healthErrSampleTR — SAF: hata oranının dayandığı istek sayısı azsa
// (serviceReportOpMinCalls altı) bunu söyleyen cümle; yeterliyse "".
// Sayı aynı operasyonun istek hızı × dilim süresidir.
func healthErrSampleTR(avgRPS, lastRPS float64, stepSec int) string {
	avg, last := math.Round(avgRPS*float64(stepSec)), math.Round(lastRPS*float64(stepSec))
	if stepSec <= 0 || avg <= 0 || last <= 0 || (avg >= serviceReportOpMinCalls && last >= serviceReportOpMinCalls) {
		return ""
	}
	return fmt.Sprintf(" AZ İSTEK: %d saniyelik dilimde ortalama %.0f, son dilimde %.0f istek var; tek bir hatalı istek son oranı yaklaşık %.0f puan değiştirir, son değer tek başına bozulma göstermez.",
		stepSec, avg, last, 100/last)
}

// healthSeriesWordsTR — SAF: JSON'daki serilerin (aynı ilk-3 seçim) düz sözü:
// aralık, son değer, oynak / düz ve az istekle hesaplanan hata oranı. Küçük
// model ham min / max sayılarını yorumlamasın; sayıların kendisi JSON'da durur.
func healthSeriesWordsTR(rps, errs, p99 []chstore.SpanMetricSeries, stepSec int) string {
	num := func(v float64) string {
		if math.Abs(v) >= 10 {
			return fmt.Sprintf("%.0f", v)
		}
		return trNum(v)
	}
	var b strings.Builder
	for _, x := range summarizeHealthSeries(p99, 3) {
		fmt.Fprintf(&b, "- %s p99: %s ile %s ms arasında, ortalama %s ms, son %s ms; %s.\n",
			x.Name, num(x.Min), num(x.Max), num(x.Avg), num(x.Current), healthSeriesShapeTR(x.Min, x.Max, x.Avg, 0))
	}
	calls := map[string]healthSeriesSummary{}
	for _, x := range summarizeHealthSeries(rps, len(rps)) {
		calls[x.Name] = x
	}
	for _, x := range summarizeHealthSeries(errs, 3) {
		if x.Max == 0 {
			fmt.Fprintf(&b, "- %s hata oranı: pencere boyunca %%0.\n", x.Name)
			continue
		}
		c := calls[x.Name] // yoksa 0 → istek sayısı bilinmiyor, cümle yazılmaz
		fmt.Fprintf(&b, "- %s hata oranı: %%%s ile %%%s arasında, dilimlerin ortalaması %%%s, son %%%s; %s.%s\n",
			x.Name, num(x.Min), num(x.Max), num(x.Avg), num(x.Current), healthSeriesShapeTR(x.Min, x.Max, x.Avg, healthErrFlatPoints),
			healthErrSampleTR(c.Avg, c.Current, stepSec))
	}
	for _, x := range summarizeHealthSeries(rps, 3) {
		fmt.Fprintf(&b, "- %s istek: dakikada %s ile %s arasında, ortalama %s, son %s; %s.\n",
			x.Name, num(x.Min*60), num(x.Max*60), num(x.Avg*60), num(x.Current*60), healthSeriesShapeTR(x.Min, x.Max, x.Avg, 0))
	}
	if b.Len() == 0 {
		return ""
	}
	return "OPERASYON SERİLERİ (sunucu hesabı; sayıyı ve oynak / düz sözünü aynen kullan):\n" + b.String() + "\n"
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
