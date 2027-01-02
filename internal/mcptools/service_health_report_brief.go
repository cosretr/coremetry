package mcptools

// service_health_report_brief.go — 2026-12-19 (qa5): get_service_health
// raporunun MODELE giden kısa hâli (guided servis sağlığı demeti). Tam metin
// (RenderServiceHealthReportTR) adım çipinde aynen kalır. Fark:
//   - kaynak etiketi kısa (ilk ayraçtan önceki ad: "spans", "VictoriaMetrics");
//   - 2) bölümde span hata payı ve önceki pencere payı, demet aynı sayıları RED
//     satırında yazıyorsa tekrar yazılmaz (spanREDShown) — her sayı bir kez;
//   - 4) bölümde aşağı hedef açıklama eki (vm / topology sözlüğü) düşer;
//   - boş 5) / 6) bölüm tek kısa satır.
// Değerler rapordan AYNEN; bölüm sırası ve "SAĞLIK RAPORU" işareti aynı
// (anlatım istemi ServiceHealthAnswerOrder ona bakar).

import (
	"fmt"
	"strings"
)

// hrShortSrc — SAF: kaynak etiketinin adı (ilk " (", " ·", " —", ";" öncesi).
func hrShortSrc(s string) string {
	cut := len(s)
	for _, sep := range []string{" (", " ·", " —", ";", " +"} {
		if i := strings.Index(s, sep); i >= 0 && i < cut {
			cut = i
		}
	}
	return strings.TrimSpace(s[:cut])
}

// hrPartWindowTR — SAF: bölüm raporun penceresinden kısasını okuduysa etiketi.
// 3 saatlik toplamın yanında 1 saatlik sayılar "toplamla uyuşmuyor" diye
// okunuyordu. 0 = bilinmiyor, eski hâli.
func hrPartWindowTR(partS, reportS int) string {
	if partS <= 0 || reportS-partS < 60 {
		return ""
	}
	return ", YALNIZ son " + fmtWindowTR(partS) + "; toplamlar son " + fmtWindowTR(reportS)
}

// RenderServiceHealthReportBriefTR — SAF: raporun kısa kanıt metni.
// spanREDShown: demet span RED + baseline satırını ayrıca yazıyor.
func RenderServiceHealthReportBriefTR(r ServiceHealthReport, spanREDShown bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s (pencere %s", HealthReportMarker, fmtWindowTR(r.WindowS))
	if r.Env != "" {
		fmt.Fprintf(&b, ", ortam %s", r.Env)
	}
	b.WriteString("; cevap bu bölüm sırasıyla, kaynağıyla):\n")

	m := r.Metrics
	fmt.Fprintf(&b, "1) Metrikler [%s, örneklenmemiş]: ", hrShortSrc(m.Source))
	if s := hrStatusTR(m.Status, m.Note); s != "" || m.Current == nil {
		b.WriteString(s + "\n")
	} else {
		// Değerli bölüm tam metinle aynı satırı yazar (sayılar ve fark aynen).
		full := RenderServiceHealthReportTR(ServiceHealthReport{Metrics: m})
		if i := strings.Index(full, "1) Metrikler ["); i >= 0 {
			line := full[i:]
			if j := strings.Index(line, "\n"); j >= 0 {
				line = line[:j]
			}
			if k := strings.Index(line, "]: "); k >= 0 {
				line = line[k+3:]
			}
			b.WriteString(line)
		}
		b.WriteString("\n")
	}

	t := r.TraceErrors
	fmt.Fprintf(&b, "2) Trace hataları — ÖRNEKLENMİŞ [%s]: ", hrShortSrc(t.Source))
	if s := hrStatusTR(t.Status, t.Note); s != "" && t.Status != HRStatusNone {
		b.WriteString(s + "\n")
	} else {
		var parts []string
		if spanREDShown {
			parts = append(parts, "hata payı ve önceki pencere RED satırında")
			if t.Trend != "" {
				parts = append(parts, "eğilim "+t.Trend)
			}
		} else {
			parts = append(parts, fmt.Sprintf("saklanan %d span'in %d'i hatalı (%s %%%s)", t.StoredSpans, t.ErrorSpans, ErrNameSpanTR, hrNum(t.ErrorSharePct)))
			if t.PriorErrorSharePct != nil && t.PriorErrorSpans != nil {
				parts = append(parts, fmt.Sprintf("önceki pencere %%%s (%d hatalı span) → eğilim %s", hrNum(*t.PriorErrorSharePct), *t.PriorErrorSpans, t.Trend))
			}
		}
		if t.ErrorTraces != nil {
			parts = append(parts, fmt.Sprintf("hatalı trace %d (son %s)", *t.ErrorTraces, fmtWindowTR(t.ErrorTracesWindowS)))
		}
		b.WriteString(strings.Join(parts, "; ") + ". Saklanan span'ler içindeki pay, gerçek hata oranı DEĞİL.\n")
	}

	o := r.ErrorOps
	fmt.Fprintf(&b, "3) En çok hata veren operasyonlar [%s%s]: ", hrShortSrc(o.Source), hrPartWindowTR(o.WindowS, r.WindowS))
	if s := hrStatusTR(o.Status, o.Note); s != "" {
		b.WriteString(s + "\n")
	} else {
		b.WriteString("\n")
		for _, x := range o.Rows {
			fmt.Fprintf(&b, "- %s: %d hata", x.Operation, x.Errors)
			if x.ErrorPct != nil {
				fmt.Fprintf(&b, " (hata %%%s)", hrNum(*x.ErrorPct))
			}
			fmt.Fprintf(&b, ", baskın %s (%%%s)", x.Dominant, hrNum(x.DominantPct))
			if x.SampleTrace != "" {
				b.WriteString(", örnek trace " + x.SampleTrace)
			}
			b.WriteString("\n")
		}
	}

	te := r.Technical
	fmt.Fprintf(&b, "4) Teknik hatalar [%s%s]: ", hrShortSrc(te.Source), hrPartWindowTR(te.WindowS, r.WindowS))
	if s := hrStatusTR(te.Status, te.Note); s != "" {
		b.WriteString(s)
	} else {
		var parts []string
		for _, p := range []string{hrCountsTR("error.type", te.ErrorType), hrCountsTR("HTTP", te.HTTPStatus), hrCountsTR("gRPC", te.GRPCStatus), hrCountsTR("DB", te.DB)} {
			if p != "" {
				parts = append(parts, p)
			}
		}
		if len(parts) == 0 {
			parts = append(parts, "etiket yok")
		}
		b.WriteString(strings.Join(parts, "; "))
	}
	b.WriteString("; aşağı hedefler: ")
	if len(te.Downstream) == 0 {
		b.WriteString(te.DownstreamStatus)
	} else {
		parts := make([]string, 0, len(te.Downstream))
		for _, x := range te.Downstream {
			s := fmt.Sprintf("%s hata %%%s (%s)", x.Target, hrNum(x.ErrorPct), x.Source)
			if x.Dominant != "" {
				s += " baskın " + x.Dominant
			}
			parts = append(parts, s)
		}
		b.WriteString(strings.Join(parts, ", ") + " (vm = örneklenmemiş)")
	}
	b.WriteString("\n")

	e := r.Exceptions
	if s := hrStatusTR(e.Status, e.Note); s != "" {
		fmt.Fprintf(&b, "5) Exception'lar: %s\n", s)
	} else {
		fmt.Fprintf(&b, "5) Exception'lar [%s]:\n", hrShortSrc(e.Source))
		for _, g := range e.Groups {
			kind := "tekrarlayan"
			if g.Kind == "new" {
				kind = "yeni"
			}
			fmt.Fprintf(&b, "- %s", g.Type)
			if g.Message != "" {
				fmt.Fprintf(&b, ": %q", g.Message)
			}
			fmt.Fprintf(&b, " — %d kez, ilk %s, son %s, %s\n", g.Occurrences, g.FirstSeen, g.LastSeen, kind)
		}
		if e.HasMore {
			b.WriteString("- (daha fazla grup var)\n")
		}
	}

	ms := r.Messaging
	if s := hrStatusTR(ms.Status, ms.Note); s != "" {
		fmt.Fprintf(&b, "6) Messaging: %s", s)
	} else {
		fmt.Fprintf(&b, "6) Messaging [%s]: ", hrShortSrc(ms.Source))
		if ms.Family != nil && ms.Family.State == "metric" {
			b.WriteString("Kafka istemci metriği ailesi " + ms.Family.Family + "; ")
		}
		parts := make([]string, 0, len(ms.Topics))
		for _, x := range ms.Topics {
			parts = append(parts, fmt.Sprintf("%s %s (%s): %d span, hata %%%s, p95 %s ms", x.System, x.Destination, x.Role, x.Spans, hrNum(x.ErrorPct), hrNum(x.P95Ms)))
		}
		b.WriteString(strings.Join(parts, "; "))
	}
	b.WriteString("; consumer lag: ")
	if len(ms.Lag) == 0 {
		b.WriteString(ms.LagStatus)
	} else {
		parts := make([]string, 0, len(ms.Lag))
		for _, l := range ms.Lag {
			parts = append(parts, fmt.Sprintf("%s son %s / en yüksek %s kayıt", l.Topic, hrNum(l.Last), hrNum(l.Max)))
		}
		b.WriteString(strings.Join(parts, ", ") + " — " + ms.LagStatus)
	}
	b.WriteString("\n")

	// Bağlam satırı tam metinle aynı (son satır: açık problem, anomali, deploy).
	full := RenderServiceHealthReportTR(ServiceHealthReport{Context: r.Context})
	if i := strings.Index(full, "Bağlam: "); i >= 0 {
		b.WriteString(full[i:])
	}
	return b.String()
}
