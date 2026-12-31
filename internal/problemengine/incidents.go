package problemengine

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/problemdetect"
)

// PastIncidents — tabandan çıkarılacak arıza dönemleri: eski motorun P1 / P2
// Problemleri (kapananlar ve açıklar), yalnız spoilsBaseline olanlar: ötekiler
// servisi boşuna tabansız bırakırdı. Motorun kendi pm: satırları sayılmaz: eski
// dedektörler `on` kipinde de yazar, liste kiple değişmesin. Okuma gün gün yapılır, çünkü satır tavanı
// çağrı başınadır; bir gün bile kesildiyse hata döner: yarım listeyle bazı
// serviste arızalı saat olağan sayılırdı.
func PastIncidents(r Reader) func(ctx context.Context, from, to time.Time) ([]problemdetect.Incident, error) {
	return func(ctx context.Context, from, to time.Time) ([]problemdetect.Incident, error) {
		cfg := chstore.CurrentProblemPriority()
		var out []problemdetect.Incident
		add := func(p chstore.Problem, end time.Time) {
			if chstore.IsEngineProblem(p.RuleID) || p.Service == "" || p.StartedAt <= 0 || !spoilsBaseline(p) {
				return
			}
			if prio, _ := chstore.PreviewProblemPriority(p, end.UnixNano(), cfg); prio == "P1" || prio == "P2" {
				out = append(out, problemdetect.Incident{Service: p.Service, From: time.Unix(0, p.StartedAt), To: end})
			}
		}
		for at := from; at.Before(to); at = at.Add(day) {
			end := at.Add(day)
			if end.After(to) {
				end = to
			}
			ps, err := r.ResolvedProblemsBetween(ctx, at, end)
			if err != nil {
				return nil, fmt.Errorf("kapanan problemler: %w", err)
			}
			if len(ps) >= resolvedLimit {
				return nil, fmt.Errorf("kapanan problemler kesildi: %s gününde %d satır tavanı", at.UTC().Format(time.DateOnly), resolvedLimit)
			}
			for _, p := range ps {
				if p.ResolvedAt != nil {
					add(p, time.Unix(0, *p.ResolvedAt))
				}
			}
		}
		snap, err := r.OpenProblemsSnapshot(ctx)
		if err != nil {
			return nil, fmt.Errorf("açık problemler: %w", err)
		}
		for _, p := range snap.All() { // görüntü paylaşımlı: yalnız kopya
			add(*p, to)
		}
		return out, nil
	}
}

// spoilsBaseline — kayıt servisin isteklerini bozmuş olabilir: hata ya da
// yavaşlama sınıfı ya da birden çok sinyalli ML grubu. Kaynak, exception, log ve
// dış kaynak kayıtları istek ölçüsünü kendiliğinden bozmaz.
func spoilsBaseline(p chstore.Problem) bool {
	if p.Metric == "log_query" || p.Metric == "watcher" || p.RuleID == "exception-storm" || strings.HasPrefix(p.Metric, "exception") {
		return false
	}
	c := chstore.ProblemCategory(p)
	return c == chstore.CategoryError || c == chstore.CategorySlowdown ||
		strings.HasPrefix(p.RuleID, chstore.MLGroupRulePrefix) && p.Metric == "ml_group_signals"
}
