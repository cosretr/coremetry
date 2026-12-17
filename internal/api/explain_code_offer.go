package api

// explain_code_offer.go — açıklama cevabının altındaki kod sorusunun verisi
// (operatör, 2026-12-17: "Kodu da incele'yi developer fark etsin … soru sorsun,
// chip gibi olmasın"). Önyüz bunu çip değil soru kartı olarak çizer: hangi
// dosyanın hangi satırında ne oldu, açıp düzeltme önereyim mi. Veri eldeki
// stack'ten; depo okuması yok. Sıra kod çekmeninkiyle aynı (RankFrames), yani
// kartın söylediği satır incelemenin ilk açtığı satırdır.

import (
	"context"
	"strings"

	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/devops"
	"github.com/cilcenk/coremetry/internal/stackparse"
)

// codeOfferHint — FE ChatCodeHint. Boş alanlar = bilinmiyor; hepsi boşsa kart
// genel soruyu sorar.
type codeOfferHint struct {
	File      string `json:"file,omitempty"`
	Line      int    `json:"line,omitempty"`
	Method    string `json:"method,omitempty"` // "OrderMapper.toRequest"
	ExType    string `json:"exType,omitempty"` // kısa ad
	Service   string `json:"service,omitempty"`
	Operation string `json:"operation,omitempty"` // stack yokken trace'in ana operasyonu
}

// newCodeOfferHint — SAF.
func newCodeOfferHint(stack, exType, service, operation string, appPrefixes []string) *codeOfferHint {
	h := codeOfferHint{Service: service}
	if fr := stackparse.RankFrames(stackparse.ParseJava(stack), 1, appPrefixes); len(fr) > 0 && fr[0].File != "" && fr[0].Line > 0 {
		h.File, h.Line = fr[0].File, fr[0].Line
		h.Method = shortTypeName(fr[0].Class) + "." + fr[0].Method
		h.ExType = shortTypeName(exType)
		return &h
	}
	if operation != "" {
		h.Operation = operation
		return &h
	}
	return nil
}

// shortTypeName — "com.example.OrderMapper" → "OrderMapper".
func shortTypeName(s string) string {
	s = strings.TrimSpace(s)
	return s[strings.LastIndex(s, ".")+1:]
}

func (s *Server) codeOfferHintFor(stack, exType, service, operation string) *codeOfferHint {
	if !s.explainCodeConfigured() {
		return nil
	}
	return newCodeOfferHint(stack, exType, service, operation, s.devops.Snapshot().AppPrefixes)
}

// finishCodeAnswer — SAF: kod cevabının alıntıları kaynaktan tamamlanır
// (ExpandQuotes) ve "Kod bulgusu"nun andığı satırlar kod bloğu olarak eklenir.
func finishCodeAnswer(out string, cc devops.CodeContext) string {
	return copilot.WithFindingQuote(devops.ExpandQuotes(out, cc), cc.FindingQuote)
}

// noteExplainCodeRead — kod okunan açıklama turu da konuşmayı yerel modele
// kilitler (chat_code_sticky.go madde 1): cevap artık kaynak satırları taşır ve
// geçmişte kalır. Kod okunamadıysa kilit yok.
func (s *Server) noteExplainCodeRead(ctx context.Context, emit func(string, any), cc devops.CodeContext) {
	if !cc.Empty() {
		noteCodeRead(chatContextFromCtx(ctx), emit)
	}
}
