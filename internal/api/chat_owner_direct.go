package api

// chat_owner_direct.go — v0.10.2629 (operatör 2026-12-13: "kararlar için
// önerilerini yapalım"): envanter kaynak sorusunun DAR istisnası.
//
// Kural (v0.10.1942, operatör: "envanterde direkt cevap dönmesin önce sorsun")
// aynen durur: soru yüklü tabloda eşleşirse önce kaynak sorulur. Tek istisna,
// dört koşul birlikte sağlanınca: (1) soru bir SAHİPLİK sorusu ("kime ait",
// "sahibi kim", "sorumlusu", "hangi takım"), (2) yüklü envanterde satır
// eşleşti, (3) eşleşen satırlar bir SAHİPLİK SÜTUNU taşıyor (Takım, Ekip,
// Sahip, Sorumlu, Owner, Team — dolu değerle): envanter soruyu gerçekten
// cevaplayabiliyor, (4) soruda bilinen bir takım ya da servis adı YOK. O
// zaman kaynak sorulmadan envanterden cevaplanır. Sahiplik sütunu olmayan
// tablo (ör. yalnız Cluster / Sunucu / Ortam) soruyu cevaplayamaz: eskisi
// gibi sorulur (v0.10.2465'in komşu vakası "c1ocp sunucuları hangi ekipte"). Seçim sessiz
// değildir: "Nasıl cevapladım" adımı nedeni yazar, öteki kaynaklar cevabın
// altında çip olarak kalır. Seçim hatırlanmaz (kullanıcı seçmedi).
//
// Ölçüm (prod kaydı, 13 gün): tek vaka — "<sunucu> sunucusu kime ait";
// envanterde 2 satır eşleşmişken kaynak soruldu.

import (
	"context"
	"strings"
)

// routeOwnerDirect — etkileşim rotası (kayıt).
const routeOwnerDirect = "doc_owner_direct"

// ownerDirectStepTR — "Nasıl cevapladım" bağlam adımı.
const ownerDirectStepTR = "sahiplik sorusu · envanter satırı sahiplik sütunu taşıyor, soruda bilinen takım / servis adı yok — kaynak sorulmadı"

// Katlanmış (memFold) soruda sahiplik işaretleri. Türkçe kökler ek alır
// ("sahibi", "sorumlusu"); eşleşen sözcük YALNIZ harften oluşmalı ve kökten en
// çok ownerStemTail harf uzun olmalı: "sahibinden.com", "owner-service",
// "ownerreferences" gibi ad / terim belirteçleri sahiplik sorusu sayılmaz.
var (
	ownerAskStems   = []string{"sahib", "sahip", "sorumlu", "kimin"}
	ownerAskWords   = []string{"owner", "owners", "ownership"}
	ownerAskPhrases = []string{"kime ait", "kime bagli", "hangi takim", "hangi ekip", "hangi ekib"}
)

const ownerStemTail = 8

// isOwnershipAsk — SAF: soru bir sahiplik sorusu mu.
func isOwnershipAsk(q string) bool {
	toks := guidedTokens(memFold(q))
	for _, t := range toks {
		if strings.ContainsAny(t, "._-0123456789") {
			continue // ad / terim belirteci
		}
		if containsStr(ownerAskWords, t) {
			return true
		}
		for _, stem := range ownerAskStems {
			if strings.HasPrefix(t, stem) && len(t) <= len(stem)+ownerStemTail {
				return true
			}
		}
	}
	joined := " " + strings.Join(toks, " ") + " "
	for _, p := range ownerAskPhrases {
		if strings.Contains(joined, " "+p) {
			return true
		}
	}
	return false
}

// inventoryOwnerDirect — SAF: istisnanın (1) ve (4) koşulu. (2) çağıranındır
// (satır eşleşmesi olmadan bu yere gelinmez), (3) rowsCarryOwner.
func inventoryOwnerDirect(q string, teams, services []string) bool {
	if !isOwnershipAsk(q) {
		return false
	}
	return extractTeamEntity(q, teams) == "" && extractServiceFullName(normalizeGuidedMsg(q), services) == ""
}

// ownerColumnStems — katlanmış sütun adında sahiplik işareti (sözcük öneki).
var ownerColumnStems = []string{"takim", "ekip", "ekib", "sahip", "sahib", "sorumlu", "owner", "team"}

// rowsCarryOwner — SAF: eşleşen satırlardan en az biri dolu bir sahiplik
// sütunu taşıyor mu (istisnanın (3) koşulu).
func rowsCarryOwner(rows []docRowMatch) bool {
	for _, r := range rows {
		for _, c := range r.Cells {
			if strings.TrimSpace(c.Val) != "" && tokenHasPrefix(guidedTokens(memFold(c.Key)), ownerColumnStems...) {
				return true
			}
		}
	}
	return false
}

// ownerDirect — istisna bu soruda geçerli mi (katalog yalnız sahiplik işareti
// varsa okunur). Sonuç sourceAskSite.OwnerDirect'e yazılır: istisna yalnız
// kaynak sorusunun GERÇEKTEN sorulacağı noktada devreye girer
// (sourceAskOrReuse); zorlanmış kaynak, bu turda verilmiş karar, hatırlanan
// seçim ve telemetri devamı eskisi gibi önce gelir.
func (s *Server) ownerDirect(ctx context.Context, q string, rows []docRowMatch) bool {
	return isOwnershipAsk(q) && rowsCarryOwner(rows) && inventoryOwnerDirect(q, s.guidedTeamNames(ctx), s.guidedServiceNames(ctx))
}

// noteOwnerDirect — rota kaydı + bağlam adımı.
func noteOwnerDirect(ctx context.Context, emit func(string, any)) {
	chatExchangeFrom(ctx).noteRoute(routeOwnerDirect)
	emitGuidedContextStep(emit, ownerDirectStepTR)
}
