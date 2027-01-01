package problemengine

// whynot.go — eski motorun P1 dediği kaydı yeni motorun neden açmadığı, düz
// cümleyle. Söylenemiyorsa boş döner; ekran "bilinmiyor" yazar.

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
)

// explainer — son ölçümünü gerekçelendirebilen dedektör.
type explainer interface {
	Explain(svc, measure string) (string, bool)
}

// whyNot — p: açık eski kayıt.
func (t *term) whyNot(det Detector, p chstore.Problem) string {
	if c := t.fatal[p.ID]; c != nil && c.since == 0 && len(c.n) > 0 {
		return fmt.Sprintf("son 5 dakikada %s kez oldu, Problem için en az %d gerekir", pc.Num(max(0, c.n[len(c.n)-1]-c.n[0])), fatalMin)
	}
	switch p.Metric {
	case chstore.MLMemLeakMetric:
		return "bellek artışı tek başına Problem açmaz; servisin kendisinde bozulma ölçülmedi"
	case chstore.MLCPUThrottleMetric:
		return "CPU kısıtlaması tek başına Problem açmaz; servisin kendisinde bozulma ölçülmedi"
	}
	x, ok := det.(explainer)
	if !ok || !strings.HasPrefix(p.RuleID, chstore.PromotedAnomalyRulePrefix) || p.Service == "" {
		return ""
	}
	var measures []string
	switch p.Metric {
	case "error_rate":
		measures = []string{pc.MErr}
	case "p50_ms":
		measures = []string{pc.MMedian}
	case "p90_ms", "p95_ms":
		measures = []string{pc.MP90}
	case "ml_group_lag", chstore.MLGroupLagPatternMetric:
		measures = []string{pc.MLag}
	case chstore.MLOOMMetric:
		return ""
	default: // birkaç sinyalin grubu
		measures = []string{pc.MErr, pc.MMedian}
	}
	var out []string
	for _, m := range measures {
		why, ok := x.Explain(p.Service, m)
		if !ok {
			return "" // ölçü bozuk görülüyor: neden başka yerde, uydurulmaz
		}
		if len(out) == 0 || out[0] != why {
			out = append(out, why)
		}
	}
	return strings.Join(out, "; ")
}

// openedBy — bu tikte açılan, bildirimi v2'nin olacağı Problemler; anahtar kök
// olayın "tür:ölçü" adıdır. Günlük sayımda hangi kalıbın çok açtığı görülür.
func (t *term) openedBy(ops []pc.Op, cur []*pc.Problem) map[string]int {
	out := map[string]int{}
	for _, op := range ops {
		if op.Kind == "open" && t.sendable(op.ProblemID) {
			out[t.kindOf(op.ProblemID, cur)]++
		}
	}
	return out
}

func (t *term) kindOf(id string, cur []*pc.Problem) string {
	root := ""
	for _, p := range cur {
		if p.ID == id {
			root = p.Root.Entity
		}
	}
	var best *pc.Event
	for _, e := range t.st.Events(id) {
		if !e.Opens {
			continue
		}
		if best == nil || (e.Entity == root) != (best.Entity == root) && e.Entity == root ||
			(e.Entity == root) == (best.Entity == root) && cmp.Or(cmp.Compare(e.StartNs, best.StartNs), strings.Compare(e.ID, best.ID)) < 0 {
			best = e
		}
	}
	if best == nil {
		return "bilinmiyor"
	}
	return best.Kind + ":" + best.Measure
}
