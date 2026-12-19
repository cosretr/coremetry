package api

// service_health_verdict.go — CoSRE servis sağlık özeti (operatör isteği
// 2026-10-15: "bir servisin loguna, metriklerine hızlıca bakıp hata var mı
// diye dönsün, hatalı trace'lere yönlendirsin; sayfayı kendisi açmasın,
// kullanıcıyı yönlendirsin"). Hüküm MODELDEN değil, sabit eşiklerden:
// küçük model "sorunlu/sağlıklı" uydurmasın, kanıtta sayılarıyla gelsin.

import (
	"context"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/healthverdict"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// verdictErrSourceNoteTR — S4 (2026-12-19, D1 a): HÜKÜM'deki "hata oranı"
// span payıdır; aynı cevapta metrik 5xx oranı da geçer (sağlık raporu bölüm 1).
// Model iki oranı adıyla ayırsın (canlı tur r3/h1: %0.38 ve %4.94 yan yana).
const verdictErrSourceNoteTR = "HÜKÜM'deki hata oranı = " + mcptools.ErrNameSpanTR + " (span); " +
	mcptools.ErrNameMetricTR + " ayrı bir ölçüdür — iki oranı cevapta bu adlarla ayır.\n"

// v0.10.1276 (CoSRE adım 7) — eşikler ve gövde internal/healthverdict'e taşındı
// (service_health_sweep aynı eşiklerle operasyon/fonksiyon satırlarını
// puanlıyor; mcptools api'yi import edemez). Burası delegasyon; çıktı
// bayt-bayt aynı (service_health_verdict_golden_test.go).

// serviceHealthVerdict — SAF: (etiket, gerekçeler, önerilen adım).
func serviceHealthVerdict(cur, base aiRED, curErr error, open healthverdict.OpenProblems, errTraces int) (label string, reasons []string, next string) {
	return healthverdict.Service(hvRED(cur), hvRED(base), curErr, open, errTraces)
}

// openProblemsOf — SAF (2026-12-19): okunan açık problem satırları → hükmün
// sayısı + P1/P2 dağılımı. Öncelik okuma-anı alanı (enrichProblemsForRead
// doldurur); boş öncelik P1/P2 sayılmaz. Total = len(probs).
func openProblemsOf(probs []chstore.Problem) healthverdict.OpenProblems {
	o := healthverdict.OpenProblems{Total: len(probs)}
	for _, p := range probs {
		if healthverdict.SeverePriority(p.Priority) {
			o.Severe++
		}
	}
	return o
}

// hvRED — aiRED → hükmün okuduğu üç sayı.
func hvRED(r aiRED) healthverdict.RED {
	return healthverdict.RED{Spans: r.Spans, ErrorRate: r.ErrorRate, P99Ms: r.P99Ms}
}

// renderServiceHealthVerdictTR — SAF: kanıtın İLK satırı (model bunu anlatır).
func renderServiceHealthVerdictTR(label string, reasons []string, next string) string {
	return healthverdict.RenderTR(label, reasons, next)
}

// openProblemsSevereScan — liste tavanına (guided 10) dayanan okumada P1/P2
// sayımı için ikinci okumanın SINIRI. Öncelik CH'de yok (okuma anında Go'da
// hesaplanır), yani SQL öncelikle sıralayamaz; tavanlı liste started_at
// sırasıyla gelir ve 10. satırdan sonraki P1'i kaçırırdı.
const openProblemsSevereScan = 500

// openProblemsForVerdict — 2026-12-19: hükmün açık problem girdisi, satır
// sırasından BAĞIMSIZ. Liste tavana dayanmadıysa (toplam = satır sayısı) ek
// okuma yok; dayandıysa aynı süzgeçle en çok openProblemsSevereScan satır
// okunur ve öncelik listeyle AYNI zincirle (enrichProblemsForRead: deploy +
// öncelik; TestNoBarePriorityEnrich) hesaplanır.
func (s *Server) openProblemsForVerdict(ctx context.Context, f chstore.ProblemFilter, probs []chstore.Problem, total problemsTotal) healthverdict.OpenProblems {
	return openProblemsBreakdown(probs, total, func(limit int) ([]chstore.Problem, error) {
		f.Limit = limit
		rows, err := s.store.ListProblems(ctx, f)
		if err != nil {
			return nil, err
		}
		return s.enrichProblemsForRead(ctx, rows), nil
	})
}

// openProblemsBreakdown — SAF: rescan yalnız liste tavana dayandıysa çağrılır
// (önceliği dolu satırlar döner). Okuma düşerse listedeki dağılım kalır
// (bugünkü davranış). Total = bilinen toplam, yoksa görülen en çok satır.
func openProblemsBreakdown(probs []chstore.Problem, total problemsTotal, rescan func(limit int) ([]chstore.Problem, error)) healthverdict.OpenProblems {
	o := openProblemsOf(probs)
	if total.known && total.n <= uint64(len(probs)) {
		return o
	}
	if total.known {
		o.Total = int(total.n)
	}
	if rescan == nil {
		return o
	}
	rows, err := rescan(openProblemsSevereScan)
	if err != nil {
		return o
	}
	w := openProblemsOf(rows)
	o.Severe = max(o.Severe, w.Severe)
	o.Total = max(o.Total, w.Total)
	return o
}
