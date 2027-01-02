package mcptools

// Faz 4'ün son iki köprüsü (v0.9.1092):
//
//   - get_correlated_changes — "o anda başka ne değişti" sorusunun MV
//     okuması (GetCorrelatedChangesMV, v0.9.1062'de ham taramadan MV'ye
//     geçti — Faz 2.1; bu tool o ucuzlamanın MCP karşılığı).
//   - get_deploy_diff — bir deploy'un önce/sonra RED kıyası
//     (ComputeDeployImpact: p99/avg/err/rate deltaları). Model "deploy
//     mu bozdu"ya artık kendi pencere aritmetiğini kurmadan cevap verir.

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcp"
)

// round2 — SAF: 2 hane (modele 15 haneli ondalık gitmez).
func round2(v float64) float64 { return math.Round(v*100) / 100 }

// correlatedChangesMax — modele giden satır (skor sırasıyla); toplam ayrıca yazılır.
const correlatedChangesMax = 10

// correlatedSlowPool — "hangi servisler yavaşladı" okumasının adayı (sorgu tavanı).
const correlatedSlowPool = 500

// slowedServices — SAF: p99'u belirgin artanlar, artışa göre. Birleşik skor
// trafiği değişenleri öne alıyor, yavaşlayan servis listeye girmiyordu.
func slowedServices(in []chstore.ChangedService) []chstore.ChangedService {
	out := []chstore.ChangedService{}
	for _, c := range in {
		if c.BaselineP99Ms > 0 && c.P99DeltaPct > 25 && slices.ContainsFunc(c.Reasons, func(r string) bool { return strings.HasPrefix(r, "P99 ") }) {
			out = append(out, c)
		}
	}
	slices.SortStableFunc(out, func(a, b chstore.ChangedService) int { return cmp.Compare(b.P99DeltaPct, a.P99DeltaPct) })
	return out
}

// FleetChange — filo kıyası sorusunun araca sunucudan geçen bilgisi.
type FleetChange struct {
	ByError bool // sıra hata oranı artışına göre
	AskedS  int  // sorulan dönem (sn); aracın pencere tavanını aşıyorsa söylenir
}

type fleetChangeKey struct{}

// WithFleetChange — "en çok kötüleşen servisler, hata oranına göre": yalnız
// sohbet okumasında etkilidir.
func WithFleetChange(ctx context.Context, f FleetChange) context.Context {
	return context.WithValue(ctx, fleetChangeKey{}, f)
}

// worseErrorMinSpans — bundan az span'li pencerede hata oranı sıralanmaz.
const worseErrorMinSpans = 300

// worseByError — SAF: hata oranı en az bir puan artanlar, artışa göre. Yeni ya
// da az çağrılı servisin oranı sıralamaya girmez.
func worseByError(in []chstore.ChangedService, windowS, baselineS float64) []chstore.ChangedService {
	out := []chstore.ChangedService{}
	for _, c := range in {
		if (c.CurrentErr-c.BaselineErr)*100 > 1 && c.BaselineRate*baselineS >= worseErrorMinSpans && c.CurrentRate*windowS >= worseErrorMinSpans {
			out = append(out, c)
		}
	}
	slices.SortStableFunc(out, func(a, b chstore.ChangedService) int {
		return cmp.Compare(b.CurrentErr-b.BaselineErr, a.CurrentErr-a.BaselineErr)
	})
	return out
}

// correlatedChangeRow — UI satırının modele giden hâli: oranlar 0..100 yüzde
// (*_pct). UI tipi 0..1 kesir taşıyor; öbür araçlar yüzde verdiği için model
// 100 kat yanılıyordu.
type correlatedChangeRow struct {
	Service          string   `json:"service"`
	Direction        string   `json:"direction,omitempty"`
	Score            float64  `json:"score"`
	BaselineRate     float64  `json:"baseline_spans_per_s"`
	CurrentRate      float64  `json:"current_spans_per_s"`
	RateDeltaPct     float64  `json:"rate_delta_pct"`
	BaselineErrorPct float64  `json:"baseline_error_rate_pct"`
	CurrentErrorPct  float64  `json:"current_error_rate_pct"`
	BaselineP99Ms    float64  `json:"baseline_p99_ms"`
	CurrentP99Ms     float64  `json:"current_p99_ms"`
	P99DeltaPct      float64  `json:"p99_delta_pct"`
	Reasons          []string `json:"reasons,omitempty"`
}

// correlatedChangeRows — SAF: ilk n satır, 2 hane. Yalnız trafiği artan satır
// "worse" değil "traffic_up" olur (yük artışı tek başına bozulma değildir).
func correlatedChangeRows(in []chstore.ChangedService, n int) []correlatedChangeRow {
	out := make([]correlatedChangeRow, 0, min(len(in), n))
	for _, c := range in {
		if len(out) >= n {
			break
		}
		dir := c.Direction
		if dir == chstore.ChangeWorse && (c.CurrentErr-c.BaselineErr)*100 <= 1 && c.P99DeltaPct <= 25 {
			dir = "traffic_up"
		}
		out = append(out, correlatedChangeRow{Service: c.Service, Direction: dir, Score: round2(c.Score),
			BaselineRate: round2(c.BaselineRate), CurrentRate: round2(c.CurrentRate), RateDeltaPct: round2(c.RateDeltaPct),
			BaselineErrorPct: round2(c.BaselineErr * 100), CurrentErrorPct: round2(c.CurrentErr * 100),
			BaselineP99Ms: round2(c.BaselineP99Ms), CurrentP99Ms: round2(c.CurrentP99Ms), P99DeltaPct: round2(c.P99DeltaPct),
			Reasons: c.Reasons})
	}
	return out
}

// correlatedChangeCompat — dış istemcinin satırı: eski alanların tamamı
// (baselineErrorRate / currentErrorRate 0..1 kesir) + birimi adında olan yenileri.
// direction eski değeriyle kalır; ayrıntılı yön direction_detail'dedir.
type correlatedChangeCompat struct {
	chstore.ChangedService
	DirectionDetail  string  `json:"direction_detail,omitempty"`
	BaselineSpansPS  float64 `json:"baseline_spans_per_s"`
	CurrentSpansPS   float64 `json:"current_spans_per_s"`
	BaselineErrorPct float64 `json:"baseline_error_rate_pct"`
	CurrentErrorPct  float64 `json:"current_error_rate_pct"`
}

// correlatedChangesBody — SAF: sohbete ilk 10 satır, dış istemciye hepsi.
func correlatedChangesBody(changes []chstore.ChangedService, chat bool) map[string]any {
	if chat {
		rows := correlatedChangeRows(changes, correlatedChangesMax)
		return map[string]any{"changes": rows, "count": len(rows), "total": len(changes)}
	}
	named := correlatedChangeRows(changes, len(changes))
	rows := make([]correlatedChangeCompat, len(changes))
	for i, c := range changes {
		rows[i] = correlatedChangeCompat{ChangedService: c, DirectionDetail: named[i].Direction,
			BaselineSpansPS: named[i].BaselineRate, CurrentSpansPS: named[i].CurrentRate,
			BaselineErrorPct: named[i].BaselineErrorPct, CurrentErrorPct: named[i].CurrentErrorPct}
	}
	return map[string]any{"changes": rows, "count": len(rows), "total": len(rows)}
}

// baselineGapNote — SAF: taban penceresinde telemetri eksikse ne söyleneceği.
func baselineGapNote(covered, baseline float64) string {
	switch {
	case covered <= 0:
		return "No telemetry at all before this window: say there is no data to compare with; do not name a service as worse."
	case covered < 0.9*baseline:
		return fmt.Sprintf("Only %d of %d baseline minutes have telemetry; rates use the covered minutes. Say the comparison is weak.", int(covered/60), int(baseline/60))
	}
	return ""
}

// deployDiffMinCalls — iki yanda da bu kadar çağrı yoksa fark hesaplanmaz.
const deployDiffMinCalls = chstore.DeployDiffMinCalls

// deployDiffPayload — SAF: deploy etkisi; oranlar yüzde, farkın birimi adında.
// Bir yan boşsa (yeni servis, henüz dolmamış pencere) fark YAZILMAZ: 0 → x
// "kötüleşme" diye okunuyordu.
func deployDiffPayload(im *chstore.DeployImpact) map[string]any {
	side := func(s chstore.DeployImpactStats) map[string]any {
		return map[string]any{"calls": s.Count, "error_rate_pct": round2(s.ErrorRate * 100),
			"p99_ms": round2(s.P99Ms), "avg_ms": round2(s.AvgMs), "spans_per_s": round2(s.RPS)}
	}
	impact := map[string]any{"service": im.Service, "version": im.Version, "window_s": im.WindowSec,
		"deploy_time_iso": time.Unix(0, im.DeployTimeNs).UTC().Format(time.RFC3339),
		"before":          side(im.Before), "after": side(im.After)}
	out := map[string]any{"found": true, "impact": impact}
	if im.Before.Count < deployDiffMinCalls || im.After.Count < deployDiffMinCalls {
		out["insufficient_baseline"] = true
		out["note"] = fmt.Sprintf("Too few calls to compare (before %d, after %d): say the deploy cannot be judged; do not call it better or worse.", im.Before.Count, im.After.Count)
		return out
	}
	impact["p99_delta_pct"] = round2(im.P99DeltaPct)
	impact["avg_delta_pct"] = round2(im.AvgDeltaPct)
	impact["error_rate_delta_points"] = round2(im.ErrorRateDeltaPct)
	return out
}

// deployImpactCompat — dış istemcinin impact nesnesi: eski alanlar (errorRate
// 0..1 kesir) aynen, yanlarında birimi adında olan yenileri. Kıyas
// yapılamıyorsa yeni fark alanları yazılmaz ve note nedenini söyler.
func deployImpactCompat(im *chstore.DeployImpact, named map[string]any) map[string]any {
	old := func(v any) map[string]any {
		out := map[string]any{}
		if b, err := json.Marshal(v); err == nil {
			_ = json.Unmarshal(b, &out)
		}
		return out
	}
	out := old(im)
	out["deployTimeNs"] = im.DeployTimeNs // float64'e düşüp yuvarlanmasın
	for k, v := range named {
		if k != "before" && k != "after" {
			out[k] = v
		}
	}
	for k, s := range map[string]chstore.DeployImpactStats{"before": im.Before, "after": im.After} {
		side := old(s)
		if n, ok := named[k].(map[string]any); ok {
			for f, v := range n {
				side[f] = v
			}
		}
		out[k] = side
	}
	return out
}

type getCorrelatedChangesArgs struct {
	AtISO     string `json:"at_iso,omitempty"`
	WindowS   int    `json:"window_s,omitempty"`
	BaselineS int    `json:"baseline_s,omitempty"`
}

func getCorrelatedChangesTool(d Deps) mcp.Tool {
	return mcp.Tool{
		Name:             "get_correlated_changes",
		ShortDescription: "Pencerede trafiği / hata oranı / p99'u en çok DEĞİŞEN servisler (baseline'a karşı işaretli delta + skor). 'Bu olayın çevresinde başka ne değişti' — at_iso = olay başlangıcı.",
		WhenToUse:        "Ranking which services changed most around an incident time.",
		WhenNot:          "One service's detailed diff; use compare_baseline.",
		Description: "Rank services whose traffic/error-rate/p99 CHANGED most in a window vs the preceding baseline " +
			"(per service: baseline vs current rate, error rate, p99 + signed delta percentages and a combined score). " +
			"Use it to answer 'what else changed around this incident' — pass at_iso = the incident start. " +
			"Reads the 5-minute pre-aggregate, so it is cheap; window_s is clamped to [300, 21600] (the aggregate's floor/budget).",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"at_iso": map[string]any{
					"type":        "string",
					"description": "Window START as RFC3339 (e.g. incident start). Empty = now - window_s.",
				},
				"window_s": map[string]any{
					"type":        "integer",
					"minimum":     300,
					"maximum":     21600,
					"description": "Comparison window seconds starting at at_iso. Default 600.",
				},
				"baseline_s": map[string]any{
					"type":        "integer",
					"minimum":     300,
					"maximum":     86400,
					"description": "Baseline seconds BEFORE the window. Default 4× window_s.",
				},
			},
		},
		Handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			var a getCorrelatedChangesArgs
			if len(raw) > 0 {
				if err := json.Unmarshal(raw, &a); err != nil {
					return nil, fmt.Errorf("decode args: %w", err)
				}
			}
			window := a.WindowS
			if window <= 0 {
				window = 600
			}
			if window < 300 {
				window = 300 // MV tabanı — 5dk altı bu aggregate'te yok
			}
			if window > 21600 {
				window = 21600
			}
			baseline := a.BaselineS
			if baseline <= 0 {
				baseline = window * 4
			}
			at := nowOrAnchor(ctx).Add(-time.Duration(window) * time.Second)
			var yearNote string
			var err error
			if a.AtISO != "" {
				t, err := time.Parse(time.RFC3339, a.AtISO)
				if err != nil {
					return nil, fmt.Errorf("at_iso RFC3339 değil: %w", err)
				}
				at = t
				if yearNote, err = checkWindowYear(ctx, d, "at_iso", at, wallNow()); err != nil {
					return nil, err
				}
			}
			chat, covered := ChatReadsOn(ctx), 0.0
			var changes []chstore.ChangedService
			fleet, _ := ctx.Value(fleetChangeKey{}).(FleetChange)
			byErr := chat && fleet.ByError
			slowed := chat && !byErr && chatReadHintsFrom(ctx).serviceSort == "p99_ms"
			if chat {
				top := chstore.ChangedServicesTop
				if slowed || byErr { // yavaşlayan servis trafik sıralamasının altında kalabilir
					top = correlatedSlowPool
				}
				changes, covered, err = d.Store.GetCorrelatedChangesCovered(ctx, at, window, baseline, top)
			} else {
				changes, err = d.Store.GetCorrelatedChangesMV(ctx, at, window, baseline)
			}
			if err != nil {
				return nil, err
			}
			if slowed {
				changes = slowedServices(changes)
			}
			if byErr {
				baseS := float64(baseline)
				if covered > 0 { // hız tabanın dolu süresine bölündü
					baseS = covered
				}
				changes = worseByError(changes, float64(window), baseS)
			}
			out := correlatedChangesBody(changes, chat)
			if slowed {
				out["sorted_by"] = "p99_delta_pct"
				out["note"] = "Only services whose p99 rose more than 25% against the baseline_s seconds right before this window; total is their count. Empty list = no service slowed down that much; if baseline_gap is present follow it first."
			}
			if byErr {
				out["sorted_by"] = "error_rate_increase"
				out["note"] = fmt.Sprintf("Only services whose error rate rose by more than 1 percentage point, largest rise first; services with fewer than %d spans in either period are left out. Empty list = no service worsened that much; if baseline_gap is present follow it first.", worseErrorMinSpans)
			}
			if chat && fleet.AskedS > window {
				out["window_limit_note"] = fmt.Sprintf("The question covers %d hours but this read compares only the last %d hours with the %d hours before them. Say this limit in the answer.", (fleet.AskedS+1800)/3600, window/3600, baseline/3600)
			}
			if note := baselineGapNote(covered, float64(baseline)); chat && note != "" {
				out["baseline_gap"] = note
			}
			if yearNote != "" {
				out["window_note"] = yearNote
			}
			out["window_s"], out["baseline_s"], out["at_iso"] = window, baseline, at.UTC().Format(time.RFC3339)
			if chat { // gerçek model tabanı "dünün aynı saati" diye anlattı; taban bitişik dönemdir
				out["baseline_from_iso"] = at.Add(-time.Duration(baseline) * time.Second).UTC().Format(time.RFC3339)
				out["baseline_to_iso"] = at.UTC().Format(time.RFC3339)
				out["baseline_note"] = "baseline = the whole period right before the window (baseline_from_iso to baseline_to_iso), not the same hours yesterday"
			}
			return out, nil
		},
	}
}

type getDeployDiffArgs struct {
	Service string `json:"service"`
	Version string `json:"version,omitempty"`
	WindowS int    `json:"window_s,omitempty"`
	RangeS  int    `json:"range_s,omitempty"`
}

func getDeployDiffTool(d Deps) mcp.Tool {
	return mcp.Tool{
		Name:             "get_deploy_diff",
		ShortDescription: "Bir deploy'un ÖNCESİ/SONRASI RED kıyası (p99, avg, hata oranı, istek hızı + işaretli delta; artı = kötüleşme). 'Deploy mu bozdu'. version boşsa en yeni deploy.",
		WhenToUse:        "Answering 'did this deploy break it' with before/after RED.",
		WhenNot:          "Listing which deploys happened; use list_deploys.",
		Description: "Before/after RED comparison for one deploy of a service: p99, avg latency, error rate and " +
			"request rate over a symmetric window around the version's first-seen time, with signed delta percentages " +
			"(positive = worse). Use after list_problems/get_correlated_changes point at a service to answer 'did the deploy break it'. " +
			"Omit version to diff the NEWEST deploy found in range_s. Bounded span scan around a single timestamp — keep window_s modest.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"service": map[string]any{
					"type":        "string",
					"description": "Exact service name (from list_services). Required.",
				},
				"version": map[string]any{
					"type":        "string",
					"description": "Deploy version to diff. Empty = the newest deploy in range_s.",
				},
				"window_s": map[string]any{
					"type":        "integer",
					"minimum":     60,
					"maximum":     21600,
					"description": "Before/after window seconds on EACH side of the deploy. Default 600.",
				},
				"range_s": map[string]any{
					"type":        "integer",
					"minimum":     0,
					"maximum":     604800,
					"description": "How far back to look for the deploy marker. Default 86400 (24h).",
				},
			},
			"required": []string{"service"},
		},
		Handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			var a getDeployDiffArgs
			if len(raw) > 0 {
				if err := json.Unmarshal(raw, &a); err != nil {
					return nil, fmt.Errorf("decode args: %w", err)
				}
			}
			if a.Service == "" {
				return nil, fmt.Errorf("service zorunlu — önce list_services")
			}
			rangeS := a.RangeS
			if rangeS <= 0 {
				rangeS = 86400
			}
			to := nowOrAnchor(ctx)
			from := to.Add(-time.Duration(rangeS) * time.Second)
			deploys, err := d.Store.GetServiceDeploys(ctx, a.Service, from, to)
			if err != nil {
				return nil, err
			}
			if len(deploys) == 0 {
				return map[string]any{
					"found": false,
					"note":  fmt.Sprintf("pencerede %s için deploy marker'ı yok (placeholder sürümler elenir)", a.Service),
				}, nil
			}
			// GetServiceDeploys zaman sıralı döner; istenen sürümü ara,
			// yoksa EN YENİsini al.
			pick := deploys[len(deploys)-1]
			if a.Version != "" {
				found := false
				for _, dep := range deploys {
					if dep.Version == a.Version {
						pick, found = dep, true
						break
					}
				}
				if !found {
					return map[string]any{
						"found": false,
						"note":  fmt.Sprintf("sürüm %q pencerede yok; mevcutlar için version'ı boş bırak", a.Version),
					}, nil
				}
			}
			impact, err := d.Store.ComputeDeployImpact(ctx, a.Service, pick.Version, pick.TimeUnixNs, a.WindowS)
			if err != nil {
				return nil, err
			}
			out := deployDiffPayload(impact)
			if named, ok := out["impact"].(map[string]any); ok && !ChatReadsOn(ctx) {
				out["impact"] = deployImpactCompat(impact, named)
			}
			return out, nil
		},
	}
}
