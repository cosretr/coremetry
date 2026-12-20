package mcptools

// log_severity_coverage.go — v0.10.2665 (operatör ölçümü 2026-12-20: prod
// logların büyük kısmında seviye alanı yok ya da kayıt `message` içinde
// açılmamış JSON). "ERROR logu yok" cevabı kapsamın çoğunluğu seviyesizken
// "hata yok" DEĞİLDİR. CoSRE log araçlarının (get_log_histogram, query_logs,
// search_logs) ortak yardımcısı; metin logstore.UnknownSeverityNoteTR'de tek
// yerde. Araç AÇIKLAMALARI büyümez (skill-mode tavanı) — not sonuçta.

import (
	"context"
	"time"

	"github.com/cilcenk/coremetry/internal/logstore"
)

// logSeverityCoverageMinBudget — kapsam okuması için gereken en az süre.
const logSeverityCoverageMinBudget = 500 * time.Millisecond

// logSeverityCoverageNote — SAF: ERROR sayısı 0 ve seviyesiz pay eşik
// üstündeyse Türkçe not; değilse "".
func logSeverityCoverageNote(errorCount int64, unknownShare float64) string {
	if errorCount > 0 {
		return ""
	}
	return logstore.UnknownSeverityNoteTR(unknownShare)
}

// probeLogSeverityCoverage — seviye süzgeçli boş sonuçta aynı kapsamın (seviye
// süzgeci HARİÇ) seviyesiz payını TEK sınırlı okumayla ölçer ve notu döner.
// Backend yeteneği yoksa (CH), bütçe yetmezse ya da okuma düşerse "" — araç
// cevabı bozulmaz (kapsam yoklaması ayrıca "hata yok deme" der).
func probeLogSeverityCoverage(ctx context.Context, st logstore.Store, f logstore.Filter, budget time.Duration) string {
	if f.SeverityMin == 0 || budget < logSeverityCoverageMinBudget {
		return ""
	}
	r, ok := st.(logstore.SeverityCoverageReader)
	if !ok {
		return ""
	}
	cctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	c, err := r.SeverityCoverage(cctx, f)
	if err != nil || c.Total == 0 {
		return ""
	}
	return logSeverityCoverageNote(0, c.Share)
}
