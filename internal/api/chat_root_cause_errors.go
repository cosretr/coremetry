package api

// chat_root_cause_errors.go — kök-neden demetinin HATA sorusu yarısı.
//
// Canlı QA (2026-12-19): "X hatalarının kök nedeni ne?" / "X hata oranı neden
// yüksek?" kök-neden demetine gidiyordu; demet hipotez + RED + BubbleUp +
// deploy + log deseni taşıyor ama hataların HANGİ operasyonda, HANGİ sınıfta
// (HTTP kodu / error.type) ve HANGİ aşağı hedefte yoğunlaştığını taşımıyordu.
// Sağlık demetinde bu bölümler var (get_service_health 3. ve 4. bölüm); hata
// sorusu kök-neden demetinde onlarsız "kesin sebep için yeterli kanıt yok"
// diyordu. Soru hata soruyorsa aynı rapor (60 sn önbellek, sağlık demetiyle
// paylaşılan okuma) okunur ve yalnız o iki bölüm kanıta eklenir.
//
// Ayrıca kök-neden demetinde HÜKÜM satırı yoktur; anlatıcı istemin biçim
// örneğinden "Sorunlu —" uydurup sona "ÖNERİLEN ADIM: Sorunlu" yazıyordu.
// rootCauseNarrationRuleTR bunu açıkça yasaklar.

import (
	"context"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/mcptools"
	"github.com/cilcenk/coremetry/internal/sourcestate"
)

// rootCauseErrorAsk — SAF: kök-neden sorusu hata soruyor mu (norm =
// normalizeGuidedMsg çıktısı).
func rootCauseErrorAsk(norm string) bool {
	return hasErrorSignal(guidedTokens(norm))
}

// rootCauseErrorEvidenceTR — SAF: rapor → kök-neden kanıtına eklenen hata
// bölümleri. Okuma hatası "hata yok" demez.
func rootCauseErrorEvidenceTR(rep mcptools.ServiceHealthReport, err error) string {
	if err != nil {
		return "HATA DAĞILIMI OKUNAMADI (" + string(sourcestate.Classify(err)) + ") — hataların hangi operasyon / sınıf / hedefte yoğunlaştığı bilinmiyor; UYDURMA.\n"
	}
	var b strings.Builder
	b.WriteString("HATA DAĞILIMI (hesaplanmış; hata sorusunun asıl kanıtı — hatalar hangi operasyonda, hangi baskın sınıfta ve hangi aşağı hedefte yoğunlaşıyor):\n")
	b.WriteString(mcptools.RenderErrorSectionsTR(rep))
	b.WriteString("KURAL: Hata sorusunda önce bu dağılımı söyle: en çok hata veren operasyon(lar), baskın sınıf (HTTP kodu / error.type) ve hata oranı yüksek aşağı hedef. " +
		"Baskın sınıf 4xx ise (istemci / iş kuralı reddi) bunu altyapı arızası diye sunma. Değerleri aynen aktar.\n")
	return b.String()
}

// rootCauseNarrationRuleTR — kök-neden demetinin kapanış kuralı. Demette HÜKÜM
// satırı yok: anlatım hüküm kelimesiyle başlamaz, "ÖNERİLEN ADIM" uydurmaz.
const rootCauseNarrationRuleTR = "\nKURAL: Yukarıdaki kök-neden hipotezi HESAPLANMIŞ bir sıralamadır, tahmin değil. " +
	"Onu anlat ve güven skorunu birlikte ver. Hipotez yoksa ya da güveni düşükse sebep UYDURMA — " +
	"hangi kanıta baktığını yaz ve 'kesin sebep için yeterli kanıt yok' de.\n" +
	"KURAL: Bu veride HÜKÜM satırı YOK — cevaba Sağlıklı / Dikkat / Sorunlu gibi bir hüküm kelimesiyle başlama ve 'ÖNERİLEN ADIM' satırı yazma; " +
	"ilk cümle sorunun cevabıdır (kanıtın gösterdiği neden ya da yoğunlaşma, yoksa 'kesin sebep için yeterli kanıt yok').\n"

// guidedRootCauseErrorStep — hata sorusunda get_service_health raporunun hata
// bölümlerini kök-neden kanıtına ekler (sağlık demetiyle AYNI okuma ve önbellek).
func (s *Server) guidedRootCauseErrorStep(ctx context.Context, emit func(string, any), b *strings.Builder, service, env string, from, to time.Time) {
	n := emitGuidedStep(emit, "get_service_health", withEnvArg(`{"service":"`+service+`"}`, env))
	rep, err := mcptools.ReadServiceHealthReport(ctx, s.mcpDeps(), service, env, from, to)
	text := rootCauseErrorEvidenceTR(rep, err)
	emitGuidedStepResult(emit, n, "get_service_health", text, err)
	b.WriteString("\n")
	b.WriteString(text)
}
