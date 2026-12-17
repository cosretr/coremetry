package api

// chat_deadline_summary.go — v0.10.2533 (chat-improvement dilim 5, operatör
// kararı 4): alışveriş süre tavanı dolunca modelsiz kanıt özeti.
//
// Bugüne dek süre dolunca model yeniden çağrılmıyor ve kullanıcı yalnız
// hata cümlesini görüyordu; turda koşmuş araçların sonucu cevaba dönmüyordu.
// Şimdi (v2 + cosre_conversation.deadlineSummary=on) süre tavanı dolduğunda
// — kullanıcı iptali DEĞİL — turda koşan araçların step-result olaylarından
// deterministik, kısa, Türkçe bir özet cevap olur: neye bakıldığı, tek satırlık
// sonuç ya da hata, varsa sunucunun kurduğu kanıt linki ve cevabın
// tamamlanmadığını söyleyen tek cümle. Model çağrısı ve yorum yok. Araç
// sonucu yoksa ya da ayar kapalıysa bugünkü hata cümlesi aynen çıkar;
// künyedeki stop=deadline değişmez (başarısız tur kuyruğu onu okur).

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

const (
	// chatDeadlineSummarySteps — özetteki en çok satır.
	chatDeadlineSummarySteps = 8
)

// chatToolRetryOn — cosre_conversation.toolRetry != off (v1 + v2: ortak yürütücü).
func chatToolRetryOn() bool {
	return chstore.CurrentCosreConversation().ToolRetry != chstore.CosreArgFillOff
}

// chatDeadlineSummaryOn — tur kapısı: v2 VE cosre_conversation.deadlineSummary != off.
func chatDeadlineSummaryOn(ctx context.Context) bool {
	return cosreV2Marked(ctx) && chstore.CurrentCosreConversation().DeadlineSummary != chstore.CosreArgFillOff
}

// chatDeadlineDigest — alışveriş boyunca yürüyen çağrıların özeti; nil = kapalı.
type chatDeadlineDigest struct {
	steps []toolStepLine
	// pending — 2026-12-17: yayınlanmak üzere olan çağrının TAM sonuçtan
	// kurulan satırı (noteCall); olaydaki önizleme kırpık olabilir.
	pending *toolStepLine
}

// newChatDeadlineDigest — kapalıyken nil (wrapEmit emit'i aynen döner).
func newChatDeadlineDigest(ctx context.Context) *chatDeadlineDigest {
	if !chatDeadlineSummaryOn(ctx) {
		return nil
	}
	return &chatDeadlineDigest{}
}

// wrapEmit — step-result olaylarını gözler; olay baytı değişmez.
func (d *chatDeadlineDigest) wrapEmit(emit func(string, any)) func(string, any) {
	if d == nil {
		return emit
	}
	return func(kind string, v any) {
		if m, ok := v.(map[string]any); ok && kind == "step-result" {
			d.note(m)
		}
		emit(kind, v)
	}
}

// noteCall — step-result'tan hemen önce: satır argüman ve tam sonuçtan kurulur.
func (d *chatDeadlineDigest) noteCall(sum toolStepLine) {
	if d != nil {
		d.pending = &sum
	}
}

// note — yalnız YÜRÜYEN çağrı: atlanan (skipped), kayıttan / önbellekten
// karşılanan (served) ve load_skill satır olmaz.
func (d *chatDeadlineDigest) note(ev map[string]any) {
	pend := d.pending
	d.pending = nil
	tool, _ := ev["tool"].(string)
	if tool == "" || tool == mcptools.LoadSkillToolName || ev["skipped"] != nil || ev["served"] != nil {
		return
	}
	if pend == nil || pend.Tool != tool { // döngü dışı adım: yalnız önizleme var
		ok, _ := ev["ok"].(bool)
		preview, _ := ev["preview"].(string)
		sum := summarizeStep(tool, nil, preview, !ok)
		pend = &sum
	}
	pend.Href, _ = ev["href"].(string)
	d.steps = append(d.steps, *pend)
}

// answer — süre tavanı dolduysa (err DeadlineExceeded; kullanıcı iptali
// Canceled) ve en az bir araç koştuysa özet metni; aksi hâlde false.
func (d *chatDeadlineDigest) answer(err error, limit time.Duration) (string, bool) {
	if d == nil || len(d.steps) == 0 || !errors.Is(err, context.DeadlineExceeded) {
		return "", false
	}
	return chatDeadlineSummaryText(limit, d.steps), true
}

// Boş cevap özetinin baş ve son cümleleri (forEmpty).
const (
	chatEmptySummaryHeadTR   = "Model bu soruya cevap yazamadı. Bu turda bakılan yerler ve sonuçları:\n"
	chatEmptySummaryNoDataTR = "Model bu soruya cevap yazamadı; yapılan aramalar da kayıt döndürmedi. Bakılan yerler:\n"
	chatEmptySummaryTailTR   = "\n\nSoruyu daha dar sorarak yeniden deneyebilirsin."
)

// forEmpty — v0.10.2628 (prod eval, üç gece üst üste aynı vaka): model tavan
// turunda ya da yeniden denemeden sonra boş dönünce kullanıcı yalnız
// chatEmptyAnswerTR'yi görüyor, turda koşan okumaların sonucu cevaba
// dönmüyordu. honest o cümleyse ve araç koştuysa final metindeki cümle
// modelsiz özetle değişir. Süzgeçlerden ve sınıf tavanından SONRA çağrılır:
// özet kırpılmaz, kaynak künyesi ve ekler yerinde kalır. Model metni ("") ve
// kesik cevap cümlesi aynen; nil alıcı (ayar kapalı) aynen. Künyedeki
// stop=empty değişmez (başarısız tur kuyruğu onu okur).
func (d *chatDeadlineDigest) forEmpty(honest, final string) string {
	if d == nil || len(d.steps) == 0 || honest != chatEmptyAnswerTR {
		return final
	}
	head := chatEmptySummaryHeadTR
	if stepsAllEmpty(d.steps) {
		head = chatEmptySummaryNoDataTR
	}
	return strings.Replace(final, chatEmptyAnswerTR, head+stepSummaryLines(d.steps, chatDeadlineSummarySteps)+chatEmptySummaryTailTR, 1)
}

// chatDeadlineSummaryText — SAF: süre sınırı özeti (satırlar
// chat_step_summary_tr.go; boş cevap özeti aynı satırları kullanır).
func chatDeadlineSummaryText(limit time.Duration, steps []toolStepLine) string {
	return "Cevap süre sınırına (" + fmtChatDeadlineTR(limit) + ") takıldı ve tamamlanmadı. Bu turda bakılan yerler ve sonuçları:\n" +
		stepSummaryLines(steps, chatDeadlineSummarySteps)
}
