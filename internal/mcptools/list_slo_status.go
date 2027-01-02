package mcptools

// list_slo_status (v0.9.1089, Faz 4) — SLO tanımları + canlı durum +
// deterministik tükenme yörüngesi TEK çağrıda. Modelin "bütçe ne
// zaman biter"i uydurma alanı yok: HoursToExhaust/SafeBurn sunucunun
// projectBurnHours matematiğinden gelir (v0.9.1083 explain girdisiyle
// aynı kaynak).
//
// Maliyet şekli: her SLO için status+forecast birer sınırlı MV/rollup
// okuması. SLO'lar operatör-tanımlı ve azdır (onlarca); limit yine de
// tavanlıdır ve kesme count/total ile İFŞA edilir.

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcp"
)

type listSLOStatusArgs struct {
	Service string `json:"service,omitempty"`
	Limit   int    `json:"limit,omitempty"`
}

func listSLOStatusTool(d Deps) mcp.Tool {
	return mcp.Tool{
		Name:             "list_slo_status",
		ShortDescription: "SLO'lar: tanım, canlı SLI, kalan hata bütçesi, yanma hızı + DETERMİNİSTİK tükenme tahmini (hours_to_exhaust). Tükenmeyi kendin hesaplama, alanı oku.",
		WhenToUse:        "SLO status, remaining error budget and exhaustion forecast.",
		WhenNot:          "Raw error-rate trends; use get_service_health.",
		Description: "List SLOs with their definition (service, target, rolling window days, latency threshold), " +
			"live status (SLI, error-budget remaining, burn rate, healthy flag) and a DETERMINISTIC exhaustion forecast " +
			"(hours_to_exhaust, will_breach_within_24h, safe_burn). Use this to answer 'are we meeting our SLOs / which budget dies first' — " +
			"never estimate exhaustion yourself, the forecast field is the server's projection. " +
			"COST: NOT a pre-aggregate read. Each SLO runs bounded raw-span scans over its own " +
			"window (up to 30 days), so this fans out with the number of configured SLOs. " +
			"Call it once per investigation, never in a loop.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"service": map[string]any{
					"type":        "string",
					"description": "Only SLOs of this service (exact name). Empty = all.",
				},
				"limit": map[string]any{
					"type":        "integer",
					"minimum":     1,
					"maximum":     100,
					"description": "Max SLOs to return. Default 50.",
				},
			},
		},
		Handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			var a listSLOStatusArgs
			if len(raw) > 0 {
				if err := json.Unmarshal(raw, &a); err != nil {
					return nil, fmt.Errorf("decode args: %w", err)
				}
			}
			limit := clampLimit(a.Limit, 50, 100)
			slos, err := d.Store.ListSLOs(ctx)
			if err != nil {
				return nil, err
			}
			total := 0
			out := make([]map[string]any, 0, limit)
			for _, o := range slos {
				if a.Service != "" && o.Service != a.Service {
					continue
				}
				total++
				if len(out) >= limit {
					continue // sayaç dolsun — kesme dürüstçe ifşa edilir
				}
				row := map[string]any{"slo": o}
				// Durum/yörünge okumaları soft-fail: tek SLO'nun okuma
				// hatası listeyi düşürmez, yokluk alan yokluğuyla görünür.
				st, err := d.Store.ComputeSLOStatus(ctx, o)
				if err == nil && st != nil {
					row["status"] = st
				} else if err != nil {
					row["status_unread"] = true // "durum yok" değil, okunamadı
				}
				if fc, err := d.Store.ComputeSLOForecast(ctx, o, time.Hour); err == nil && fc != nil {
					row["forecast"] = sloForecastFields(fc, st, ChatReadsOn(ctx))
				}
				out = append(out, row)
			}
			return map[string]any{"slos": out, "count": len(out), "total": total, "has_more": total > len(out)}, nil // v0.10.407 — sayfa doluysa "hepsi bu" değil (CoSRE denetimi M3)
		},
	}
}

// sloForecastFields — SAF: tahmin alanları. Bütçe bitmişken "24 saat içinde
// ihlal edecek" yanlıştır: ihlal olmuştur. budget_exhausted bunu herkese söyler;
// sohbette alan da hüküm cümlesi de sunucudan gelir.
// Hedefi tutan (ör. %100 hedef, hiç hata yok) ya da olaysız SLO'da bütçe 0
// görünse de ihlal yoktur. st nil = durum okunamadı.
func sloForecastFields(fc *chstore.SLOForecast, st *chstore.SLOStatus, chat bool) map[string]any {
	gone := fc.BudgetRemaining <= 0 && (st == nil || (!st.Healthy && !st.NoData))
	out := map[string]any{
		"burn_rate":              fc.BurnRate,
		"hours_to_exhaust":       fc.HoursToExhaust,
		"will_breach_within_24h": fc.WillBreachWithin24h,
		"safe_burn":              fc.SafeBurn,
		"budget_remaining":       fc.BudgetRemaining,
		"budget_exhausted":       gone,
	}
	if !chat {
		return out
	}
	win := fmtWindowTR(fc.BurnWindowSec)
	out["burn_rate_window"] = "son " + win + "; status.burnRate ise SLO'nun bütün penceresidir, ikisini karıştırma"
	switch rate := hrNum(fc.BurnRate); {
	case gone:
		out["will_breach_within_24h"] = false
		delete(out, "hours_to_exhaust")
		tail := ", bütçe aşımı büyüyor."
		if fc.SafeBurn {
			tail = ", son " + win + " bütçeyi aşmıyor."
		}
		out["verdict"] = "Hata bütçesi BİTMİŞ, SLO zaten ihlalde; \"ihlal edecek\" deme. Yanma hızı son " + win + " için " + rate + " kat" + tail
	case fc.SafeBurn:
		out["verdict"] = "Bütçe duruyor; son " + win + " yanma hızı " + rate + " kat, bu hızla pencere içinde bitmez."
	case fc.WillBreachWithin24h:
		out["verdict"] = "Bütçe bitmedi ama bu hızla yaklaşık " + hrNum(fc.HoursToExhaust) + " saatte biter (24 saat içinde)."
	default:
		out["verdict"] = "Bütçe bitmedi; bu hızla yaklaşık " + hrNum(fc.HoursToExhaust) + " saatte biter."
	}
	return out
}
