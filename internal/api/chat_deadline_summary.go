package api

// chat_deadline_summary.go — v0.10.2533 (chat-improvement dilim 5, operatör
// kararı 4): alışveriş süre tavanı dolunca modelsiz kanıt özeti.
//
// Bugüne dek süre dolunca model yeniden çağrılmıyor ve kullanıcı yalnız
// hata cümlesini görüyordu; turda koşmuş araçların sonucu cevaba dönmüyordu.
// Şimdi (v2 + cosre_conversation.deadlineSummary=on) süre tavanı dolduğunda
// — kullanıcı iptali DEĞİL — turda koşan araçların step-result olaylarından
// deterministik, kısa, Türkçe bir özet cevap olur: araç adı, tek satırlık
// sonuç ya da hata sınıfı, varsa sunucunun kurduğu kanıt linki ve cevabın
// tamamlanmadığını söyleyen tek cümle. Model çağrısı ve yorum yok. Araç
// sonucu yoksa ya da ayar kapalıysa bugünkü hata cümlesi aynen çıkar;
// künyedeki stop=deadline değişmez (başarısız tur kuyruğu onu okur).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

const (
	// chatDeadlineSummarySteps — özetteki en çok araç satırı.
	chatDeadlineSummarySteps = 8
	// chatDeadlineSummaryLineRunes — bir sonuç satırının rune tavanı.
	chatDeadlineSummaryLineRunes = 160
)

// chatToolRetryOn — cosre_conversation.toolRetry != off (v1 + v2: ortak yürütücü).
func chatToolRetryOn() bool {
	return chstore.CurrentCosreConversation().ToolRetry != chstore.CosreArgFillOff
}

// chatDeadlineSummaryOn — tur kapısı: v2 VE cosre_conversation.deadlineSummary != off.
func chatDeadlineSummaryOn(ctx context.Context) bool {
	return cosreV2Marked(ctx) && chstore.CurrentCosreConversation().DeadlineSummary != chstore.CosreArgFillOff
}

// chatDeadlineStep — özetin bir satırı (yürüyen çağrının step-result'ı).
type chatDeadlineStep struct {
	Tool    string
	OK      bool
	Preview string
	Href    string
}

// chatDeadlineDigest — alışveriş boyunca yürüyen çağrıların özeti; nil = kapalı.
type chatDeadlineDigest struct {
	steps []chatDeadlineStep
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

// note — yalnız YÜRÜYEN çağrı: atlanan (skipped), kayıttan / önbellekten
// karşılanan (served) ve load_skill satır olmaz.
func (d *chatDeadlineDigest) note(ev map[string]any) {
	tool, _ := ev["tool"].(string)
	if tool == "" || tool == mcptools.LoadSkillToolName || ev["skipped"] != nil || ev["served"] != nil {
		return
	}
	ok, _ := ev["ok"].(bool)
	preview, _ := ev["preview"].(string)
	href, _ := ev["href"].(string)
	d.steps = append(d.steps, chatDeadlineStep{Tool: tool, OK: ok, Preview: preview, Href: href})
}

// answer — süre tavanı dolduysa (err DeadlineExceeded; kullanıcı iptali
// Canceled) ve en az bir araç koştuysa özet metni; aksi hâlde false.
func (d *chatDeadlineDigest) answer(err error, limit time.Duration) (string, bool) {
	if d == nil || len(d.steps) == 0 || !errors.Is(err, context.DeadlineExceeded) {
		return "", false
	}
	return chatDeadlineSummaryText(limit, d.steps), true
}

// chatEmptySummaryHeadTR — boş cevap özetinin baş cümlesi (forEmpty).
const chatEmptySummaryHeadTR = "Model bu soruya cevap metni üretmedi; aşağıda turda koşan araçların sonuçları var " +
	"(model yorumu yok). Soruyu daha dar sorarak yeniden deneyebilirsin.\n"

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
	return strings.Replace(final, chatEmptyAnswerTR, chatStepSummaryText(chatEmptySummaryHeadTR, d.steps), 1)
}

// chatDeadlineSummaryText — SAF: özet metni. Sonuç satırı ham önizlemenin
// tek satıra indirilmiş, kırpılmış hâlidir (satır içi kod; yorum yok).
func chatDeadlineSummaryText(limit time.Duration, steps []chatDeadlineStep) string {
	return chatStepSummaryText("Bu alışveriş "+fmtChatDeadlineTR(limit)+" tavanına dayandığı için cevap tamamlanmadı; "+
		"aşağıda turda koşan araçların sonuçları var (model yorumu yok).\n", steps)
}

// chatStepSummaryText — SAF: baş cümle + araç başına tek satır (süre özeti ve
// boş cevap özeti aynı gövdeyi kullanır).
func chatStepSummaryText(head string, steps []chatDeadlineStep) string {
	var b strings.Builder
	b.WriteString(head)
	for i, st := range steps {
		if i == chatDeadlineSummarySteps {
			fmt.Fprintf(&b, "- … ve %d araç daha\n", len(steps)-i)
			break
		}
		fmt.Fprintf(&b, "\n- **%s** — %s", st.Tool, chatDeadlineStepLine(st))
		if st.Href != "" {
			fmt.Fprintf(&b, " · [aç](%s)", st.Href)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// chatDeadlineStepLine — SAF: bir çağrının tek satırı.
func chatDeadlineStepLine(st chatDeadlineStep) string {
	if !st.OK {
		var te struct {
			Error string `json:"error"`
		}
		if json.Unmarshal([]byte(st.Preview), &te) == nil && te.Error != "" {
			return "hata (" + te.Error + ")"
		}
		return "hata"
	}
	line := clipRunes(oneLine(st.Preview), chatDeadlineSummaryLineRunes)
	if line == "" {
		return "boş sonuç"
	}
	return "`" + strings.ReplaceAll(line, "`", "'") + "`"
}
