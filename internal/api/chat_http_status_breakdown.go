package api

// chat_http_status_breakdown.go — v0.10.2587: top_errors breakdown=status.
//
// Operatör (2026-12-06): "kasa-api'de 4xx oranı?", "hangi pod en çok 500
// veriyor?", login'de 4xx patlaması — sayım ve dağılım soruları. find_traces
// yalnız örnek trace verir (prod %5 örnekliyor). Bu kırılım servisin
// ÖRNEKLENMEMİŞ HTTP sunucu histogramından (VictoriaMetrics, servis sağlığının
// v0.10.1391 aile / etiket çözümü: resolveSvcREDInputs) okur: pencerede ve bir
// önceki eşit pencerede durum kodu × route × pod istek sayısı (iki anlık
// sorgu). Sınıf toplamları (2xx–5xx) + en çok 4xx/5xx satırı, önceki
// pencereyle kıyaslı. Ölçülemeyen boyut (pod etiketi yok, durum etiketi yok,
// VM yok) kanıtta açıkça yazılır — "0" sanılmaz. Model çağrısı yok.

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/runtimesig"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

const (
	lfAnswerStatus        lfAnswerKind = "status"
	statusBreakdownRows                = 15
	statusBreakdownBudget              = 8 * time.Second
)

// statusRowKey — satır kimliği (kod, route, pod).
type statusRowKey struct{ Code, Route, Pod string }

// statusRow — kanıt satırı: pencere ve önceki pencere istek sayısı.
type statusRow struct {
	statusRowKey
	Now, Prev float64
}

// statusBreakdown — saf hesap sonucu.
type statusBreakdown struct {
	ClassNow, ClassPrev map[string]float64 // "2xx".."5xx"
	Rows                []statusRow        // yalnız 4xx/5xx, Now azalan
	TotalRows           int                // 4xx/5xx satır sayısı (kesilmeden önce)
}

// statusBreakdownQueries — SAF: pencere ve önceki eşit pencere sorguları.
func statusBreakdownQueries(in svcREDInputs, service, podLabel string, winS int64) (cur, prev string) {
	v := metricChartVariant{Probe: in.fam.Probe, Names: []string{in.fam.names()}, Kind: "count", Match: in.fam.Match}
	sel := metricChartSelector(metricChartQueryInput{Variant: v, Service: service, SvcLabel: in.svcLabel, EnvMatcher: in.envMatcher}, "")
	by := []string{in.statusLabel}
	if in.routeLabelOK {
		by = append(by, in.fam.RouteLabel)
	}
	if podLabel != "" {
		by = append(by, podLabel)
	}
	head := fmt.Sprintf("sum by (%s) (increase(%s[%ds]", strings.Join(by, ", "), sel, winS)
	return head + "))", head + fmt.Sprintf(" offset %ds))", winS)
}

// statusClass — SAF: "503" → "5xx"; tanınmayan "" (sınıf toplamına girmez).
func statusClass(code string) string {
	n, err := strconv.Atoi(strings.TrimSpace(code))
	if err != nil || n < 100 || n > 599 {
		return ""
	}
	return strconv.Itoa(n/100) + "xx"
}

// computeStatusBreakdown — SAF: iki anlık sonuç → sınıf toplamları + satırlar.
func computeStatusBreakdown(cur, prev []chstore.SpanMetricSeries, statusLabel, routeLabel, podLabel string) statusBreakdown {
	b := statusBreakdown{ClassNow: map[string]float64{}, ClassPrev: map[string]float64{}}
	read := func(series []chstore.SpanMetricSeries, class map[string]float64, add func(statusRowKey, float64)) {
		for _, s := range series {
			if len(s.Points) == 0 {
				continue
			}
			v := s.Points[len(s.Points)-1].Value
			if v <= 0 || v != v { // NaN
				continue
			}
			l := groupKeyLabelMap(s.GroupKey)
			k := statusRowKey{Code: l[statusLabel], Route: l[routeLabel], Pod: l[podLabel]}
			c := statusClass(k.Code)
			if c == "" {
				continue
			}
			class[c] += v
			if c == "4xx" || c == "5xx" {
				add(k, v)
			}
		}
	}
	rows := map[statusRowKey]*statusRow{}
	read(cur, b.ClassNow, func(k statusRowKey, v float64) {
		r := rows[k]
		if r == nil {
			r = &statusRow{statusRowKey: k}
			rows[k] = r
		}
		r.Now += v
	})
	read(prev, b.ClassPrev, func(k statusRowKey, v float64) {
		if r := rows[k]; r != nil {
			r.Prev += v
			return
		}
		rows[k] = &statusRow{statusRowKey: k, Prev: v}
	})
	for _, r := range rows {
		b.Rows = append(b.Rows, *r)
	}
	sort.Slice(b.Rows, func(i, j int) bool {
		a, c := b.Rows[i], b.Rows[j]
		if a.Now != c.Now {
			return a.Now > c.Now
		}
		if a.Prev != c.Prev {
			return a.Prev > c.Prev
		}
		return fmt.Sprint(a.statusRowKey) < fmt.Sprint(c.statusRowKey)
	})
	b.TotalRows = len(b.Rows)
	if len(b.Rows) > statusBreakdownRows {
		b.Rows = b.Rows[:statusBreakdownRows]
	}
	return b
}

// groupKeyLabelMap — SAF: vmetrics GroupKey ("k=\"v\"") → map (ml.groupKeyLabels ikizi; paket sınırı).
func groupKeyLabelMap(gk []string) map[string]string {
	out := make(map[string]string, len(gk))
	for _, kv := range gk {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if u, err := strconv.Unquote(v); err == nil {
			v = u
		}
		out[k] = v
	}
	return out
}

// renderStatusBreakdownTR — SAF: modele giden kanıt metni.
func renderStatusBreakdownTR(service string, rangeS int64, b statusBreakdown, routeOK, podOK bool, notes []string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "HTTP durum kodu dağılımı — %s, son %s (VictoriaMetrics HTTP sunucu histogramı, örneklenmemiş istek sayısı; \"önce\" = bir önceki eşit pencere).\n",
		service, fmtAgoTR(rangeS))
	total := 0.0
	for _, v := range b.ClassNow {
		total += v
	}
	cls := make([]string, 0, 4)
	for _, c := range []string{"2xx", "3xx", "4xx", "5xx"} {
		now, prev := b.ClassNow[c], b.ClassPrev[c]
		if now == 0 && prev == 0 {
			continue
		}
		share := ""
		if total > 0 {
			share = fmt.Sprintf(" (%%%.1f)", 100*now/total)
		}
		cls = append(cls, fmt.Sprintf("%s %s%s, önce %s", c, statusCount(now), share, statusCount(prev)))
	}
	if len(cls) == 0 {
		sb.WriteString("Bu pencerede servisin durum kodlu HTTP isteği yok.\n")
	} else {
		sb.WriteString("Sınıflar: " + strings.Join(cls, " · ") + "\n")
	}
	if len(b.Rows) == 0 {
		sb.WriteString("4xx / 5xx satırı yok.\n")
	} else {
		cols := []string{"kod"}
		if routeOK {
			cols = append(cols, "route")
		}
		if podOK {
			cols = append(cols, "pod")
		}
		cols = append(cols, "şimdi", "önce")
		fmt.Fprintf(&sb, "En çok 4xx / 5xx (%d / %d satır): %s\n", len(b.Rows), b.TotalRows, strings.Join(cols, " · "))
		for _, r := range b.Rows {
			parts := []string{r.Code}
			if routeOK {
				parts = append(parts, orDash(r.Route))
			}
			if podOK {
				parts = append(parts, orDash(r.Pod))
			}
			parts = append(parts, statusCount(r.Now), statusCount(r.Prev))
			sb.WriteString("- " + strings.Join(parts, " · ") + "\n")
		}
	}
	if !podOK {
		sb.WriteString("Not: histogram pod etiketi taşımıyor — pod kırılımı YOK.\n")
	}
	for _, n := range notes {
		sb.WriteString("Not: " + n + "\n")
	}
	return strings.TrimSpace(sb.String())
}

// vmPodLabel — SAF (v0.10.2587): serinin pod kimliği etiketi. Go'nun tek
// pod sırası (runtimesig.PodGroupBy: host.name → k8s.pod.name →
// service.instance.id; operatör 2026-12-03: prod HTTP / JVM serilerinde pod
// adı host_name'de) VM yazımıyla (nokta → alt çizgi) önce; yoksa LabelMap'in
// pod rolü. Hiçbiri yoksa "".
func vmPodLabel(lm vmetrics.LabelMap, labels map[string]bool) string {
	for _, k := range runtimesig.PodGroupBy {
		if l := strings.ReplaceAll(strings.TrimPrefix(k, "resource."), ".", "_"); labels[l] {
			return l
		}
	}
	if pr := vmetrics.ResolveLabelRole(vmetrics.RolePod, lm, labels, true); pr.Applied() {
		return pr.Label
	}
	return ""
}

// statusCount — SAF: increase() ondalıklı olabilir → en yakın tamsayı (fmtCountTR).
func statusCount(v float64) string { return fmtCountTR(uint64(v + 0.5)) }

// lfStatusBreakdown — top_errors breakdown=status: okur, kanıtı kaydediciye yazar.
func (s *Server) lfStatusBreakdown(ctx context.Context, cp *lfRecorder, route guidedRoute, to time.Time, rangeS int64) bool {
	rd0, isVM := s.metricChartReaderFor()
	rd, _ := rd0.(redFamilyReader)
	if !isVM || rd == nil {
		cp.text = "HTTP durum kodu dağılımı ölçülemedi: metrik kaynağı VictoriaMetrics değil ya da yapılandırılmamış."
		if cosreV2Marked(ctx) {
			cp.text += " Trace'lerdeki hata mesajları için aynı servisi breakdown=operations ile oku; oradaki sayılar hatalı span'dir, durum kodu değil."
		}
		return true
	}
	vctx, cancel := context.WithTimeout(ctx, statusBreakdownBudget)
	defer cancel()
	var probe svcHTTPREDProbe
	in, ok := s.resolveSvcREDInputs(vctx, rd, route.Service, route.Env, to, &probe)
	switch {
	case !ok:
		cp.text = fmt.Sprintf("HTTP durum kodu dağılımı ölçülemedi: %s servisinin HTTP sunucu histogramı VictoriaMetrics'te bulunamadı ya da etiketleri okunamadı.", route.Service)
		return true
	case in.fam.Kind != redKindHTTP:
		cp.text = fmt.Sprintf("HTTP durum kodu dağılımı yok: %s servisi %s sunucu histogramı yazıyor (HTTP değil).", route.Service, in.fam.Label)
		return true
	case in.statusLabel == "":
		cp.text = "HTTP durum kodu dağılımı ölçülemedi: histogram durum kodu etiketi taşımıyor (0 sanılmasın)."
		return true
	}
	podLabel := ""
	lm := rd.MetricLabelMap().Normalized()
	if labels, err := s.redFamilyLabelSet(vctx, rd, in.fam.Probe, redFamilySvcLabel(lm), route.Service, to); err == nil {
		podLabel = vmPodLabel(lm, labels)
	}
	curQ, prevQ := statusBreakdownQueries(in, route.Service, podLabel, rangeS)
	cur, err := rd.QueryPromQLInstant(vctx, curQ, to)
	if err != nil {
		cp.text = "HTTP durum kodu dağılımı okunamadı (VictoriaMetrics sorgusu): " + err.Error()
		return true
	}
	prev, perr := rd.QueryPromQLInstant(vctx, prevQ, to)
	notes := append([]string(nil), in.notes...)
	if perr != nil {
		notes = append(notes, "önceki pencere okunamadı — \"önce\" sütunu 0 değil, ÖLÇÜLMEDİ")
		prev = nil
	}
	b := computeStatusBreakdown(cur, prev, in.statusLabel, in.fam.RouteLabel, podLabel)
	cp.text = renderStatusBreakdownTR(route.Service, rangeS, b, in.routeLabelOK, podLabel != "", notes)
	return true
}
