package api

// chat_owner_direct.go — v0.10.2629 (operatör 2026-12-13: "kararlar için
// önerilerini yapalım"): envanter kaynak sorusunun DAR istisnası.
//
// Kural (v0.10.1942, operatör: "envanterde direkt cevap dönmesin önce sorsun")
// aynen durur: soru yüklü tabloda eşleşirse önce kaynak sorulur. Tek istisna,
// üç koşul birlikte sağlanınca: (1) soru bir SAHİPLİK sorusu ("kime ait",
// "sahibi kim", "sorumlusu", "hangi takım"), (2) yüklü envanterde satır
// eşleşti, (3) soruda bilinen bir takım ya da servis adı YOK. O zaman
// telemetride sorulacak bir varlık yoktur, sahiplik bilgisi de yalnız
// envanterdedir; kaynak sorulmadan envanterden cevaplanır. Seçim sessiz
// değildir: "Nasıl cevapladım" adımı nedeni yazar, öteki kaynaklar cevabın
// altında çip olarak kalır. Seçim hatırlanmaz (kullanıcı seçmedi).
//
// Ölçüm (prod kaydı, 13 gün): tek vaka — "<sunucu> sunucusu kime ait";
// envanterde 2 satır eşleşmişken kaynak soruldu.

import (
	"context"
	"strings"

	"github.com/cilcenk/coremetry/internal/copilot"
)

// routeOwnerDirect — etkileşim rotası (kayıt).
const routeOwnerDirect = "doc_owner_direct"

// ownerDirectStepTR — "Nasıl cevapladım" bağlam adımı.
const ownerDirectStepTR = "sahiplik sorusu · envanterde eşleşti, soruda bilinen takım / servis adı yok — kaynak sorulmadı"

// Katlanmış (memFold) soruda sahiplik işaretleri: sözcük önekleri ve ikili.
var (
	ownerAskStems   = []string{"sahib", "sahip", "sorumlu", "owner", "kimin"}
	ownerAskPhrases = []string{"kime ait", "kime bagli", "hangi takim", "hangi ekip", "hangi ekib"}
)

// isOwnershipAsk — SAF: soru bir sahiplik sorusu mu.
func isOwnershipAsk(q string) bool {
	toks := guidedTokens(memFold(q))
	if tokenHasPrefix(toks, ownerAskStems...) {
		return true
	}
	joined := " " + strings.Join(toks, " ") + " "
	for _, p := range ownerAskPhrases {
		if strings.Contains(joined, " "+p) {
			return true
		}
	}
	return false
}

// inventoryOwnerDirect — SAF: istisnanın (1) ve (3) koşulu. (2) çağıranındır
// (satır eşleşmesi olmadan bu yere gelinmez).
func inventoryOwnerDirect(q string, teams, services []string) bool {
	if !isOwnershipAsk(q) {
		return false
	}
	return extractTeamEntity(q, teams) == "" && extractServiceFullName(normalizeGuidedMsg(q), services) == ""
}

// ownerDirect — istisna bu soruda geçerli mi (katalog yalnız sahiplik işareti
// varsa okunur).
func (s *Server) ownerDirect(ctx context.Context, q string) bool {
	return isOwnershipAsk(q) && inventoryOwnerDirect(q, s.guidedTeamNames(ctx), s.guidedServiceNames(ctx))
}

// noteOwnerDirect — rota kaydı + bağlam adımı; turun kaynak kararı verildi.
func noteOwnerDirect(ctx context.Context, emit func(string, any)) {
	if turn := sourceTurnFrom(ctx); turn != nil {
		turn.resolved = true
	}
	chatExchangeFrom(ctx).noteRoute(routeOwnerDirect)
	emitGuidedContextStep(emit, ownerDirectStepTR)
}

// ownerDirectRoute — erken kademenin (chatDocOrEntityAskTier) cevabı: envanter
// satırları + öteki kaynakların çipleri.
func (s *Server) ownerDirectRoute(ctx context.Context, emit func(string, any), msgs []copilot.ChatMessage, q string, labels map[string]string) sourceRoute {
	noteOwnerDirect(ctx, emit)
	opts := sourceAskOptions(s.sourceAvail(ctx, q, true))
	return s.routeSourceChoice(ctx, emit, msgs, srcExcel, q, sourceAltChips(opts, srcExcel, labels))
}
