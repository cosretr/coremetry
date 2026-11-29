package api

// chat_tool_transport.go — v0.10.2495 (docs/cosre/loop-first-audit.md Bölüm 2,
// dilim 1, B): kesilen ve boş model turu cevap sayılmaz. Ayar
// cosre_conversation.toolTransport = v1 (varsayılan) | v2. v1'de durum nil:
// her yöntem no-op, istek baytı ve olaylar A commit'iyle aynı
// (chat_tool_transport_parity_test.go).
//
// v2'de dört düzeltme:
//  1. finish_reason=length turunda argümanı tam ve geçerli JSON nesnesi
//     olmayan çağrı YÜRÜTÜLMEZ. Hiç geçerli çağrı kalmadıysa model tur ve
//     çağrı bütçesi içinde BİR ek tur alır (istem sonuna kısa not); o da
//     kesilirse ya da tur kalmadıysa alışveriş "truncated" nedeniyle biter ve
//     kullanıcı kısa, dürüst bir Türkçe cümle görür. Kesik FİNAL metin teslim
//     edilir ama "truncated" nedenini taşır ve sonuna kısa bir not eklenir.
//  2. Boş final metin (sağlayıcının düşünce kurtarmasından sonra) cevap
//     sayılmaz: bir yeniden deneme turu, sonra dürüst cümle + "empty".
//  3. Tamponlu yol nesne arguments kabul eder (copilot.WithLenientToolArgs).
//  4. Araç sunulan turda cevap sınıfı tavanı uygulanmaz
//     (copilot.WithoutAnswerCap; model adı dalı yok, tur türüne bakar).

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
)

// Durma nedenleri (chat_stop.go kapalı kümesine ek; cosrelearn loopStopKnown aynası).
const (
	stopTruncated stopReason = "truncated" // model çıktısı uzunluk sınırında kesildi
	stopEmpty     stopReason = "empty"     // model boş cevap döndü
)

// Kullanıcının gördüğü dürüst cümleler.
const (
	chatTruncatedAnswerTR = "Modelin cevabı uzunluk sınırında kesildi ve araç çağrısı tamamlanamadı; bu soruya güvenilir bir cevap üretemedim. Soruyu daraltıp yeniden sorabilirsin."
	chatEmptyAnswerTR     = "Model boş cevap döndü; bu soruya cevap üretemedim. Soruyu yeniden ya da daha dar sorabilirsin."
	chatTruncatedNoteTR   = "\n\n_(Cevap modelin uzunluk sınırında kesildi; eksik olabilir.)_"
	// Adım etiketleri (yalnız v2 ayarında görünür).
	chatTruncatedRetryLabel = "model çıktısı kesildi — araç çağrısı yeniden isteniyor"
	chatEmptyRetryLabel     = "model boş cevap döndü — yeniden deneniyor"
)

type toolTransportKey struct{}

// chatToolTransport — alışveriş başına v2 durumu; nil = v1.
type chatToolTransport struct {
	truncRetried bool
	emptyRetried bool
	note         string // sonraki normal turun istem eki (bir kez)
}

// withToolTransport — ayar v2 ise durumu ve sağlayıcı seçeneğini ctx'e koyar;
// v1'de ctx aynen.
func withToolTransport(ctx context.Context) context.Context {
	if chstore.CurrentCosreConversation().ToolTransport != chstore.CosreToolTransportV2 {
		return ctx
	}
	ctx = copilot.WithLenientToolArgs(ctx)
	return context.WithValue(ctx, toolTransportKey{}, &chatToolTransport{})
}

func toolTransportOf(ctx context.Context) *chatToolTransport {
	t, _ := ctx.Value(toolTransportKey{}).(*chatToolTransport)
	return t
}

// prompt — normal turun istemi; bekleyen not varsa bir kez sona eklenir.
func (t *chatToolTransport) prompt(base string) string {
	if t == nil || t.note == "" {
		return base
	}
	n := t.note
	t.note = ""
	return base + n
}

// completeArgs — SAF: argüman tam ve geçerli bir JSON nesnesi mi.
func completeArgs(in json.RawMessage) bool {
	s := strings.TrimSpace(string(in))
	return strings.HasPrefix(s, "{") && json.Valid([]byte(s))
}

// truncatedCalls — kesilen turda yürütülecek çağrılar. retry=true: hiç geçerli
// çağrı kalmadı ve ek tur hakkı var (not kuruldu, döngü `continue`); fail=true:
// ek tur da kesildi ya da tur kalmadı (alışveriş truncated ile biter).
func (t *chatToolTransport) truncatedCalls(turn copilot.ChatTurn, round, maxRounds int) (keep []copilot.ToolCall, retry, fail bool) {
	if t == nil || !turn.Truncated() || len(turn.ToolCalls) == 0 {
		return turn.ToolCalls, false, false
	}
	for _, tc := range turn.ToolCalls {
		if completeArgs(tc.Input) {
			keep = append(keep, tc)
		}
	}
	if len(keep) > 0 {
		return keep, false, false
	}
	if !t.truncRetried && round+1 < maxRounds {
		t.truncRetried = true
		t.note = copilot.ChatTruncatedCallNote()
		return nil, true, false
	}
	return nil, false, true
}

// emptyFinal — çağrısız turun metni boş. retry=true: bir yeniden deneme turu
// (not kuruldu); aksi hâlde honest = gösterilecek cümle. v1'de ("", false).
func (t *chatToolTransport) emptyFinal(turn copilot.ChatTurn, round, maxRounds int) (honest string, retry bool) {
	if t == nil || strings.TrimSpace(turn.Text) != "" {
		return "", false
	}
	if !t.emptyRetried && round+1 < maxRounds {
		t.emptyRetried = true
		t.note = copilot.ChatEmptyAnswerNote()
		return "", true
	}
	if turn.Truncated() {
		return chatTruncatedAnswerTR, false
	}
	return chatEmptyAnswerTR, false
}

// finalStop — çağrısız final turun durma nedeni: kesik → truncated, boş →
// empty, aksi hâlde stopAnswered. v1'de daima stopAnswered.
func (t *chatToolTransport) finalStop(turn copilot.ChatTurn) stopReason {
	switch {
	case t == nil:
		return stopAnswered
	case strings.TrimSpace(turn.Text) == "" && turn.Truncated():
		return stopTruncated
	case strings.TrimSpace(turn.Text) == "":
		return stopEmpty
	case turn.Truncated():
		return stopTruncated
	}
	return stopAnswered
}

// markFinal — kesik final metne kısa not (dürüst cümle değilse). v1'de aynen.
func (t *chatToolTransport) markFinal(text string, turn copilot.ChatTurn) string {
	if t == nil || !turn.Truncated() || strings.TrimSpace(turn.Text) == "" {
		return text
	}
	return text + chatTruncatedNoteTR
}

// liftAnswerCap — araç sunulan normal turda cevap sınıfı tavanı yok (v2).
func (t *chatToolTransport) liftAnswerCap(ctx context.Context, in stepInput, specs []copilot.ToolSpec) context.Context {
	if t == nil || in.Kind != stepNormal || len(specs) == 0 || copilot.NoToolCallsSet(ctx) {
		return ctx
	}
	return copilot.WithoutAnswerCap(ctx)
}
