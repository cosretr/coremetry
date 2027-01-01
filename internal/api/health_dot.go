package api

import (
	"context"
	"fmt"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// problemHealth — v0.10.2488 (entity tutarlılık denetimi dilim 4, Karar A2).
// Sağlık noktasının TEK tanımı: yalnız AÇIK Problem'lerden, listede yazan
// öncelikle (2027-01-01; önce şiddetten): en yüksek açık öncelik P1 → "red";
// başka açık Problem → "yellow"; yok → "green" (ön yüzde nötr halka, K5).
// Hata oranı eşikleri burada KULLANILMAZ — hata oranı sapması hücre
// rengidir (FE `lib/format/tone.ts` `errorTone`), sağlık değil.
//
// Noktayı besleyen her uç bunu çağırır: `/api/services` (api.go),
// `/api/services/metric-rank` (services_metric_rank.go), Logs kapsam seçicisi
// (logs_scope.go), servis haritası (topology.go). FE tek bileşen `components/coremetry/HealthDot.tsx`.
//
// `scoreHealth` (hata oranı dallı) yalnız deploy raporu / rollout ayrıntısının
// "deploy sonrası" hükmünde kalır — o bir nokta değil, deploy öncesi/sonrası
// RED karşılaştırmasının özeti.
func problemHealth(c chstore.OpenProblemCounts) (string, string) {
	if n := c.Total(); n > 0 {
		level, why := "yellow", fmt.Sprintf("%d open", n)
		if c.WorstPriority == "P1" {
			level = "red"
		}
		if c.WorstPriority != "" {
			why += ", highest " + c.WorstPriority
		}
		return level, why
	}
	return "green", ""
}

// applyOpenProblemCounts — servis satırlarına açık Problem sayısı, sağlık
// noktası ve (2026-12-18, "Problem" sütunu) en yüksek açık öncelik. Tek
// tanım: `/api/services` (api.go) ve `/api/services-metric-rank` aynı
// haritadan (openProblemCountsCached) aynı alanları doldurur.
func applyOpenProblemCounts(rows []chstore.ServiceSummary, counts map[string]chstore.OpenProblemCounts) {
	for i := range rows {
		c := counts[rows[i].Name]
		rows[i].OpenProblems = c.Total()
		rows[i].WorstPriority = c.WorstPriority
		rows[i].Health, rows[i].HealthReason = problemHealth(c)
	}
}

// applyOpenProblems — sayıları okur ve satırlara işler. Okunamazsa Health boş
// kalır (yeşil değil) ve yanıt "problems" bölümünü okunamadı diye bildirir:
// satırdaki 0 sayısı o zaman "Problem yok" demek değildir.
func (s *Server) applyOpenProblems(ctx context.Context, rows []chstore.ServiceSummary, fails *readFailures) {
	counts, err := s.openProblemCountsCached(ctx)
	if !fails.note("problems", err) {
		applyOpenProblemCounts(rows, counts)
	}
}
