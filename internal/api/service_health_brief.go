package api

// service_health_brief.go — 2026-12-19 (qa5): servis sağlığı demetinin MODELE
// giden kanıt metni. Canlı ölçüm (döngü-önce, Qwen): service_health sonucu
// 8–16 KB idi; aynı RED sayıları hüküm, servis bağlamı, sağlık raporu 2) ve
// tarama "servis RED" bölümünde 3–4 kez, açık problem sayısı üç kez, tarama
// bulgularının gerekçeleri hem hükümde hem TARAMA'da geçiyordu; boş adımlar
// ("SLO tanımlı değil", "açık problem yok", "yeni şablon yok") ayrı bloktu.
//
// Burada her sayı bir kez yazılır, boş adımlar tek "Boş adımlar:" satırına
// iner. Adım çipleri (list_slo_status, service_context, list_problems,
// trace_search, log_*, service_health_sweep, get_service_health,
// health_verdict) değişmez: kullanıcı her adımın tam çıktısını görmeye devam
// eder (işlev kaybı yok); kısalan yalnız modelin okuduğu metin.
//
// İki görünüm:
//   - tam (genel "nasıl?" sorusu): hüküm + RED/baseline + SAĞLIK RAPORU (kısa)
//     + SLO + problemler + iş kırılımı/komşular + hatalı trace'ler + TEK log
//     bloğu + TARAMA (kısa) + boş adımlar satırı;
//   - RedOnly (tek ölçü sorusu, singleMetricAsk): hüküm + RED + baseline +
//     metrik RED satırı (~1 KB).
// HÜKÜM metni ve sayıları aynen (renderServiceHealthVerdictTR çıktısı).

import (
	"fmt"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// Kısa görünüm sınırları.
const (
	svcBriefBusinessTop = 3   // CHANNEL_CODE / FUNCTION_CODE kırılımında ilk N
	svcBriefNeighbours  = 3   // upstream / downstream ilk N (+N daha)
	svcBriefTraces      = 3   // hatalı trace satırı
	svcBriefLogGroups   = 4   // log şablon grubu
	svcBriefLogBody     = 120 // log örneği rune tavanı
)

// svcHealthParts — demetin okumaları (SAF birleştiricinin girdisi).
type svcHealthParts struct {
	Service string
	RangeS  int64
	RedOnly bool
	Verdict string // hüküm + kaynak notu, AYNEN
	EnvLine string // ortam RED satırı (env verildiyse)
	Cx      *aiServiceContext
	SLOText string
	SLOSet  bool // en az bir SLO tanımlı
	// Problemler: okunduysa ProbsRead; boşsa ProbsText "".
	ProbsRead bool
	ProbsText string
	// Hatalı trace'ler: okunduysa TracesRead.
	TracesRead bool
	Traces     []chstore.TraceRow
	Logs       *guidedLogParts // nil = okunmadı / RedOnly
	Sweep      *mcptools.SweepResult
	Report     *mcptools.ServiceHealthReport
	V2         bool // v2 sohbeti: bölümün kısa penceresi yazılır
}

// composeServiceHealthEvidenceTR — SAF: modelin okuduğu servis sağlığı kanıtı.
func composeServiceHealthEvidenceTR(p svcHealthParts) string {
	var b strings.Builder
	b.WriteString(p.Verdict)
	b.WriteString(p.EnvLine)
	redShown := false
	if p.Cx != nil {
		red := svcBriefREDLines(p.Cx)
		redShown = red != ""
		b.WriteString(red)
	}
	if p.RedOnly {
		if p.Report != nil {
			if line := svcBriefMetricLine(*p.Report); line != "" {
				b.WriteString(line)
			}
			// Hata oranının paydası (saklanan span / hatalı span): model oranı
			// sorulunca sayıyı kendisi türetmesin (QA 2026-12-19 tur 5b, "2.841 †").
			if line := svcBriefReportLine(*p.Report, "2) Trace hataları"); line != "" {
				b.WriteString(line)
			}
		}
		b.WriteString("(Tek ölçü sorusu: kısa görünüm — hüküm, RED ve baseline.)\n")
		return b.String()
	}
	if p.Report != nil {
		rep := *p.Report
		if !p.V2 {
			rep.ErrorOps.WindowS, rep.Technical.WindowS = 0, 0
		}
		b.WriteString(mcptools.RenderServiceHealthReportBriefTR(rep, redShown))
	}
	var empty []string
	if p.SLOSet {
		b.WriteString(p.SLOText)
	} else if p.SLOText != "" {
		empty = append(empty, "SLO tanımlı değil (hedef UYDURMA)")
	}
	if p.ProbsRead {
		if strings.TrimSpace(p.ProbsText) == "" {
			empty = append(empty, "açık problem yok")
		} else {
			b.WriteString(p.ProbsText)
		}
	}
	if p.Cx != nil {
		b.WriteString(svcBriefContextLines(p.Cx, p.Report))
	}
	if p.TracesRead {
		if len(p.Traces) == 0 {
			empty = append(empty, "hatalı trace yok")
		} else {
			b.WriteString(svcBriefTracesLine(p.Traces))
		}
	}
	if p.Logs != nil {
		lt, le := renderLogBriefTR(*p.Logs, p.Service, p.RangeS)
		b.WriteString(lt)
		empty = append(empty, le...)
	}
	if p.Sweep != nil {
		st, se := renderSweepBriefTR(*p.Sweep)
		b.WriteString(st)
		empty = append(empty, se...)
	}
	if len(empty) > 0 {
		b.WriteString("Boş adımlar (bakıldı, veri yok): " + strings.Join(empty, "; ") + ".\n")
	}
	return b.String()
}

// svcBriefREDLines — SAF: servis bağlamının RED ve Baseline satırları (aynen).
func svcBriefREDLines(cx *aiServiceContext) string {
	var b strings.Builder
	for _, l := range strings.SplitAfter(renderServiceSnapshot(cx), "\n") {
		if strings.HasPrefix(l, "RED: ") || strings.HasPrefix(l, "Baseline") {
			b.WriteString(l)
		}
	}
	if cx.curErr == nil && cx.Current.Spans == 0 {
		b.WriteString("Bu pencerede span verisi yok.\n")
	}
	return b.String()
}

// svcBriefReportLine — SAF: kısa raporun verilen başlıkla başlayan satırı
// (numarasız); yoksa "".
func svcBriefReportLine(r mcptools.ServiceHealthReport, head string) string {
	full := mcptools.RenderServiceHealthReportBriefTR(r, true)
	i := strings.Index(full, head)
	if i < 0 {
		return ""
	}
	line := full[i:]
	if j := strings.Index(line, "\n"); j >= 0 {
		line = line[:j+1]
	}
	return line[strings.Index(line, " ")+1:]
}

// svcBriefMetricLine — SAF: raporun 1) metrik satırı (RedOnly görünümü).
func svcBriefMetricLine(r mcptools.ServiceHealthReport) string {
	full := mcptools.RenderServiceHealthReportBriefTR(mcptools.ServiceHealthReport{WindowS: r.WindowS, Metrics: r.Metrics}, true)
	i := strings.Index(full, "1) Metrikler")
	if i < 0 {
		return ""
	}
	line := full[i:]
	if j := strings.Index(line, "\n"); j >= 0 {
		line = line[:j+1]
	}
	return strings.TrimPrefix(line, "1) ")
}

// svcBriefContextLines — SAF: servis bağlamının RED dışı satırları; kırılım
// ve komşular ilk N, deploy raporun Bağlam satırında varsa tekrar yazılmaz.
func svcBriefContextLines(cx *aiServiceContext, rep *mcptools.ServiceHealthReport) string {
	c := *cx
	c.Business = make(map[string][]chstore.BusinessSlice, len(cx.Business))
	for k, v := range cx.Business {
		if len(v) > svcBriefBusinessTop {
			v = v[:svcBriefBusinessTop]
		}
		c.Business[k] = v
	}
	if len(c.Upstream) > svcBriefNeighbours {
		c.Upstream = c.Upstream[:svcBriefNeighbours]
	}
	if len(c.Downstream) > svcBriefNeighbours {
		c.Downstream = c.Downstream[:svcBriefNeighbours]
	}
	if rep != nil && rep.Context.LastDeploy != nil {
		c.Deploys = nil
	}
	if rep != nil && rep.Technical.Status == mcptools.HRStatusOK {
		c.TopErrors = nil // hata türleri raporun 4) teknik hatalar bölümünde
	}
	var b strings.Builder
	for i, l := range strings.SplitAfter(renderServiceSnapshot(&c), "\n") {
		if i == 0 || l == "" || strings.HasPrefix(l, "RED: ") || strings.HasPrefix(l, "Baseline") {
			continue // başlık (servis + pencere sonuç zarfında) ve RED satırları yukarıda
		}
		b.WriteString(l)
	}
	return b.String()
}

// svcBriefTracesLine — SAF: en yeni hatalı trace'ler tek satırda.
func svcBriefTracesLine(rows []chstore.TraceRow) string {
	parts := make([]string, 0, svcBriefTraces)
	for i, r := range rows {
		if i >= svcBriefTraces {
			break
		}
		parts = append(parts, fmt.Sprintf("%s · %s · %.0f ms", r.TraceID, r.RootName, r.DurationMs))
	}
	s := "Son hatalı trace'ler: " + strings.Join(parts, "; ")
	if len(rows) > svcBriefTraces {
		s += fmt.Sprintf(" (+%d)", len(rows)-svcBriefTraces)
	}
	return s + "\n"
}

// renderLogBriefTR — SAF: TEK log bloğu. Severity dağılımı bir satır, şablon
// grupları bir kez (ilk 4, örnek satır + trace), yeni şablon ve pattern
// eşleşmesi varsa. Boş okumalar "Boş adımlar" satırına döner.
func renderLogBriefTR(p guidedLogParts, service string, rangeS int64) (string, []string) {
	var b strings.Builder
	var empty []string
	sev := renderLogErrorsEvidenceTR(p.series, nil, service, rangeS)
	if i := strings.Index(sev, "\n"); i >= 0 {
		sev = sev[:i]
	}
	sev = strings.Replace(strings.Replace(sev, ", servis: "+service, "", 1), "Log severity dağılımı", "severity", 1)
	if p.sampleOK && len(p.recs) > 0 {
		what := "hata satırı"
		if p.fallback {
			what = "satır (hata seviyeli yok — seviyesiz son loglar)"
		}
		lo, hi := p.recs[0].Timestamp, p.recs[0].Timestamp
		for _, r := range p.recs {
			lo, hi = min(lo, r.Timestamp), max(hi, r.Timestamp)
		}
		fmt.Fprintf(&b, "LOGLAR — %s. Son %d %s (%s), şablon grupları (örneklem içi sayı):\n",
			sev, len(p.recs), what, fmtDurTR(time.Duration(hi-lo)))
		groups, rest := groupLogSample(p.recs, svcBriefLogGroups)
		for _, g := range groups {
			ex := strings.Join(strings.Fields(g.Example), " ")
			if r := []rune(ex); len(r) > svcBriefLogBody {
				ex = string(r[:svcBriefLogBody]) + "…"
			}
			fmt.Fprintf(&b, "- ×%d %s", g.Count, ex)
			if g.TraceID != "" {
				fmt.Fprintf(&b, " (trace %s)", g.TraceID)
			}
			b.WriteString("\n")
		}
		if rest > 0 {
			fmt.Fprintf(&b, "- diğer gruplar: %d satır\n", rest)
		}
	} else {
		b.WriteString("LOGLAR — " + sev + ".\n")
		if p.sampleOK {
			empty = append(empty, "son log örnekleminde hata satırı yok")
		}
	}
	if p.tplOK {
		if len(p.tpls) == 0 {
			empty = append(empty, "pencerede yeni log şablonu yok")
		} else {
			b.WriteString(renderNewLogTemplatesTR(p.tpls, p.tsvcs, rangeS))
		}
	}
	b.WriteString(renderLogExcBriefTR(p.logExc)) // v0.10.2666 — yalnız teknik grup varsa
	if len(p.pats) == 0 {
		empty = append(empty, "bilinen hata pattern'i eşleşmesi yok")
	} else {
		pt := renderLogErrorsEvidenceTR(nil, p.pats, service, rangeS)
		if i := strings.Index(pt, "\n"); i >= 0 {
			b.WriteString(pt[i+1:])
		}
	}
	return b.String(), empty
}

// renderSweepBriefTR — SAF: TARAMA bloğunun kısa hâli. Bulgu gerekçeleri ilk
// 3 bulgu için hükümde ("tarama: …") zaten yazılı → burada yalnız 4. ve
// sonrası için; log özeti bulgu başına bir satır. Bölümlerden "servis RED"
// (RED satırında) ve dolu "sorunluların logları" (bulgu satırlarında) düşer;
// boş / atlanan bölümler "Boş adımlar"a, okunamayan bölüm kendi satırında.
func renderSweepBriefTR(sw mcptools.SweepResult) (string, []string) {
	var b strings.Builder
	var empty []string
	sc := sw.Scanned
	fmt.Fprintf(&b, "TARAMA (deterministik eşik, model değil): %d pod, %d operasyon, %d fonksiyon (%s), %d JVM pod'u",
		sc.Pods, sc.Operations, sc.Functions, sc.FunctionsSource, sc.JVMPods)
	if len(sw.Findings) == 0 {
		b.WriteString("; sorunlu bulgu yok.\n")
	} else {
		b.WriteString("; sorunlular (gerekçe HÜKÜM'de):\n")
		for i, f := range sw.Findings {
			where := ""
			if f.Cluster != "" {
				where = " (" + f.Cluster
				if f.Namespace != "" {
					where += "/" + f.Namespace
				}
				where += ")"
			}
			fmt.Fprintf(&b, "%d) %s %s%s%s [%s]", f.Rank, mcptools.SweepFindingLabelTR(f.Kind, ""), f.Name, sweepSpanKindTR(f.SpanKind), where, f.Level)
			if i >= 3 && len(f.Reasons) > 0 {
				b.WriteString(" — " + strings.Join(f.Reasons, "; "))
			}
			if f.Logs != nil {
				b.WriteString("; loglar: " + f.Logs.Summary)
				if len(f.Logs.Rows) > 0 && !strings.Contains(f.Logs.Summary, "ilki:") {
					l := f.Logs.Rows[0]
					b.WriteString(" · " + l.Severity + " " + mcptools.LogBodyPreview(l.Body, 160))
				}
			}
			b.WriteString("\n")
		}
		if sw.FindingsHasMore {
			b.WriteString("(+ daha fazla bulgu)\n")
		}
	}
	var ok, clean, none []string
	for _, sec := range sw.Sections {
		switch sec.State {
		case "empty":
			if sec.Name != "problems" { // açık problem sayısı raporun Bağlam satırında
				none = append(none, sweepSectionLabelTR(sec.Name))
			}
		case "skipped":
			none = append(none, sweepSectionLabelTR(sec.Name)+" atlandı ("+firstClauseTR(sec.Summary)+")")
		case "ok":
			switch {
			case sec.Name == "red" || (sec.Name == "logs" && len(sw.Findings) > 0):
				// RED satırında / bulgu satırlarında
			case strings.Contains(sec.Summary, "0 kritik, 0 uyarı"):
				clean = append(clean, sweepSectionLabelTR(sec.Name))
			default:
				ok = append(ok, sweepSectionBriefTR(sec))
			}
		default:
			ok = append(ok, strings.TrimSuffix(strings.TrimPrefix(sweepSectionLineTR(sec), "- "), "\n"))
		}
	}
	if len(clean) > 0 {
		ok = append(ok, "sorunsuz: "+strings.Join(clean, ", "))
	}
	if len(ok) > 0 {
		b.WriteString("Taranan bölümler: " + strings.Join(ok, "; ") + ".\n")
	}
	if len(none) > 0 {
		empty = append(empty, "tarama: "+strings.Join(none, ", "))
	}
	return b.String(), empty
}

// sweepSectionLabelTR — SAF: bölümün Türkçe adı (sweepSectionLineTR'nin etiketi).
func sweepSectionLabelTR(name string) string {
	switch name {
	case "deploys":
		return "deploy"
	case "k8s":
		return "k8s"
	}
	l := sweepSectionLineTR(mcptools.SweepSection{Name: name, State: "ok"})
	return strings.TrimSuffix(strings.TrimPrefix(l, "- "), ": \n")
}

// firstClauseTR — SAF: özetin ilk cümleciği (" — " öncesi).
func firstClauseTR(s string) string {
	if i := strings.Index(s, " — "); i > 0 {
		return s[:i]
	}
	return s
}

// sweepSectionBriefTR — SAF: dolu bölümün kısa satırı (notsuz; not yalnız
// sorunlu bölümde anlam taşır ve orada sweepSectionLineTR aynen kalır).
func sweepSectionBriefTR(sec mcptools.SweepSection) string {
	n := sec
	n.Note = ""
	return strings.TrimSuffix(strings.TrimPrefix(sweepSectionLineTR(n), "- "), "\n")
}

// singleMetricAsk — SAF (qa5): soru TEK bir RED ölçüsünü mü soruyor ("hata
// oranı kaç?", "p99 ne?", "istek hızı?"). Kısa (≤8 sözcük), bir ölçü sözcüğü
// taşıyan ve genel / açıklama / kıyas sözcüğü taşımayan soru. Doğruysa servis
// sağlığı demeti kısa görünümle (RedOnly) koşar. Girdi normalizeGuidedMsg'den.
func singleMetricAsk(norm string) bool {
	toks := guidedTokens(norm)
	if len(toks) == 0 || len(toks) > 8 {
		return false
	}
	metric := tokenHasPrefix(toks, "p99", "p95", "p90", "p75", "p50", "latency", "gecikme", "rps", "throughput")
	for _, ph := range []string{"hata oran", "error rate", "istek hız", "istek sayı", "yanıt süre", "cevap süre", "response time", "kaç istek"} {
		if strings.Contains(norm, ph) {
			metric = true
		}
	}
	if !metric {
		return false
	}
	if tokenHasPrefix(toks, "nasıl", "durum", "sağlık", "saglik", "health", "neden", "niye", "sebep", "why", "kök", "analiz", "detay",
		"sorun", "problem", "log", "trace", "kıyas", "karşılaştır", "compare", "dün", "geçen", "önceki", "hafta", "deploy", "pod",
		"operasyon", "endpoint", "grafik", "çiz", "özet", "rapor", "tara", "trend", "değiş", "yüksel", "art", "düş") {
		return false
	}
	return !strings.Contains(norm, "ne oldu")
}
