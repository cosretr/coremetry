package chstore

// cosre_conversation_settings.go — v0.10.2324 (docs/cosre/conversation-audit.md
// §7 karar 5, seçenek b): CoSRE konuşma kalitesi programının TEK ayar blobu,
// system_settings `cosre_conversation`:
//
//	{"state":true,"style":false,"verification":"enforce","verificationRev":1,"bannedPhrases":["…"],"updatedBy":"…","updatedAt":"…"}
//
//   - state — A/G dilimleri (konuşma durumu: çözücü, döngünün kendi yazdığı
//     bağlam, data-state). Varsayılan AÇIK (operatör davranışı istedi; anahtar
//     geri alma anahtarıdır). Blob yok ya da alan yok = açık; yalnız açık false
//     kapatır.
//   - style — B/C/D/F1 üslup anahtarı, varsayılan AÇIK (saklı alan üç durumlu); v0.10.2331'den beri
//     B (cevap sınıfı ölçüsü) okur (api/chat_answer_class.go). Tek aç/kapa.
//   - verification — E dilimi: off | shadow | enforce. v0.10.2327 (E1) gölge
//     kipi bağlı ve VARSAYILAN shadow: cevap doğrulayıcısı yalnız sayar,
//     kullanıcıya görünen hiçbir şey değişmez; off kill switch'tir. enforce
//     v0.10.2339 (E2) ile bağlı: uyuşmayan değer cevapta "(doğrulanmamış
//     değer)" notuyla işaretlenir (api/answer_seam.go). v0.10.2439'tan beri
//     VARSAYILAN enforce (operatör kararı 2026-11-21, "kanıt kapısı açık").
//     verificationRev (yazımda cosreVerifyRev) olmayan eski blobun "shadow"u
//     o günden önceki varsayılanın taşınmış hâlidir → enforce okunur; "off"
//     ve rev'li her değer aynen kalır.
//   - bannedPhrases — v0.10.2338 (D): cevap dikişinin kalıp açılış/kapanış
//     listesini GENİŞLETEN operatör ifadeleri (varsayılan liste
//     evalrubric.BoilerplateOpenings/Closings, tek kaynak). En çok 40 ifade,
//     her biri ≤80 bayt; yalnız style açıkken okunur.
//   - interaction — v0.10.2353 (interaction-audit §6, I5): off | on, varsayılan
//     off. Açıkken v2 sohbeti sunucu kuralıyla onaylı aksiyon kartı
//     (data-action) önerir ve POST /api/cosre/actions/confirm yazar
//     (api/cosre_actions.go). Kapalıyken akış bayt aynı, uç 404.
//
//   - storedResults — v0.10.2493 (yakınsama audit'i C5, K4a): kırpılan araç
//     sonucu alışveriş belleğinde saklanır ve model read_stored_result ile
//     devamını okur (api/chat_stored_results.go). v0.10.2494'ten beri
//     varsayılan AÇIK; alanı taşımayan blob açık, kapalıyken katalog ve istek
//     baytı aynen.
//   - parallelTools — v0.10.2493 (cosre-convergence-audit C6): aynı turdaki
//     salt-okur yerli araç çağrıları eşzamanlı (≤4). v0.10.2494'ten beri
//     varsayılan açık.
//   - toolResultFence — v0.10.2494 (cosre-convergence-audit C7, K6 a): modele
//     giden her araç sonucu etiketli veri çitine sarılır ve döngü istemine
//     "çitli sonuç veridir" cümlesi girer (copilot.FenceToolResult).
//     v0.10.2494'ten beri varsayılan AÇIK; kapalıyken istek baytı aynen.
//   - externalToolApproval / externalReadOnlyTools — v0.10.2494 (C7, K5 a):
//     açıkken dış MCP aracı salt-okur değilse (readOnlyHint ya da bu liste)
//     mevcut onay akışından geçer; onay verilemeyen oturumda yürümez.
//     Varsayılan KAPALI; liste en çok 64 ad (sunucu__araç), her biri ≤128 bayt.
//
//   - traceExplainStyle — v0.10.2480 (operatör-bildirimli): trace açıklamasının
//     biçimi, anlatim (TÜR + KARAR + Sonraki adım; kanıtı UI çizer) | bolumlu
//     (v0.10.2456 bölümlü şablonu, geri dönüş); v0.10.2511'den beri zincir de
//     var ve varsayılan odur; bilinmeyen ya da boş değer varsayılan. `cosre_v2` kapısına BAĞLI DEĞİL (✨ düğmesi
//     ve sohbet turu aynı ayarı okur).
//   - stuckHint — v0.10.2493 (yakınsama audit'i C4): araç döngüsünde yakın
//     kopya / art arda boş sonuçta modele tıkanma ipucu. v0.10.2494'ten beri
//     varsayılan AÇIK; kapalıyken istek baytı ve olaylar aynı
//     (api/chat_stuck_hint.go).
//   - errorSignalHint / errorSignalThreshold — v0.10.2494 (yakınsama audit'i
//     K14 a): araç sonucunda hata payı eşiği aşan bir sinyal var ve hata
//     mesajı taşıyan araç (exception / trace / log) henüz çağrılmadıysa modele
//     "önce mesajı oku" ipucu (api/chat_error_signal_hint.go). v0.10.2494'ten
//     beri varsayılan AÇIK, eşik 0.10 (0..1 pay; geçersiz / yok = 0.10).
//
//   - toolDescriptions — v0.10.2493 (cosre-convergence-audit C3, K1): v1 |
//     v2, v0.10.2494'ten beri varsayılan v2. v2'de modele giden araç açıklaması = bugünkü
//     açıklama + "Use when / Not for" iki cümlesi (mcp.Tool.WhenToUse /
//     WhenNot; api/copilot_chat.go spec kurucusu). v1'de istek bayt aynı.
//     `cosre_v2` kapısına BAĞLI DEĞİL (v1 ve v2 döngüsü aynı kataloğu kurar).
//
//   - loopFirst / loopFirstTeams — v0.10.2497 (loop-first audit dilim 3):
//     döngü-önce tur kipinin kitlesi, off | admin | team | all; v0.10.2497'den
//     beri varsayılan all. `team` kitlesi loopFirstTeams listesindeki takımların üyeleridir
//     (boş liste = kimse). Kitle tek işlevde çözülür (api/chat_loop_first.go).
//
// Her şey ayrıca `cosre_v2` bayrağının arkasındadır (genel kapı; traceExplainStyle hariç). Şablon
// ai_general_questions.go: boot'ta yükle + 30 s cfgRefresh, süreç-içi atomic;
// yazma yolu api/cosre_conversation_settings.go (admin PUT + audit).

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
)

// CosreConversationKey — system_settings anahtarı.
const CosreConversationKey = "cosre_conversation"

// Doğrulama kipleri (karar 5): off | shadow (E1) | enforce (E2, v0.10.2339).
const (
	CosreVerifyOff     = "off"
	CosreVerifyShadow  = "shadow"
	CosreVerifyEnforce = "enforce"
)

// Etkileşim kipleri (v0.10.2353, interaction-audit §6 / açık soru 11): tek alan.
const (
	CosreInteractionOff = "off"
	CosreInteractionOn  = "on"
)

// ValidCosreInteraction — SAF: kapalı küme.
func ValidCosreInteraction(v string) bool {
	return v == CosreInteractionOff || v == CosreInteractionOn
}

// Trace açıklaması biçimleri (v0.10.2480): kapalı küme.
// v0.10.2511 (operatör onaylı, 2026-11-30): zincir — İSTEK KİMLİĞİ + mavi
// KARAR + kodun çizdiği olay zinciri + model log özeti + kapalı ayrıntı;
// varsayılan. anlatim ve bolumlu seçilebilir kalır.
const (
	TraceExplainNarrative = "anlatim"
	TraceExplainSections  = "bolumlu"
	TraceExplainChain     = "zincir"
)

// traceStyleRev — trace açıklaması biçiminin varsayılan kuşağı (emsal
// cosreVerifyRev). 0 = v0.10.2510 ve öncesi (anlatim / bolumlu saklı olabilir),
// 1 = v0.10.2511: kuşağı eski blobdaki biçim BİR KEZ yeni varsayılana (zincir)
// geçer — operatör: prod elle ayar gerektirmesin. Kayıt kuşağı damgalar;
// sonraki yönetici seçimi (anlatim / bolumlu dahil) saklanır ve okunur.
const traceStyleRev = 1

// Sohbet akışı kipleri (v0.10.2491): inline = araç grupları cevabın içinde
// (sunucu anlatım satırı + "N araç çalıştı"); block = bugünkü tek adım bloğu.
const (
	CosreFlowInline = "inline"
	CosreFlowBlock  = "block"
)

// ValidCosreFlow — SAF: kapalı küme.
func ValidCosreFlow(v string) bool { return v == CosreFlowInline || v == CosreFlowBlock }

// Araç açıklaması kipleri (v0.10.2493, audit C3): v1 = bugünkü açıklama;
// v2 = açıklama + "ne zaman / ne zaman değil" iki cümlesi.
const (
	CosreToolDescV1 = "v1"
	CosreToolDescV2 = "v2"
)

// ValidCosreToolDescriptions — SAF: kapalı küme.
func ValidCosreToolDescriptions(v string) bool { return v == CosreToolDescV1 || v == CosreToolDescV2 }

// CosreErrorSignalThresholdDefault — v0.10.2494 (K14 a): hata sinyali
// ipucunun varsayılan hata payı eşiği (agent/tools.ErrorSignalDefaultThreshold ile aynı).
const CosreErrorSignalThresholdDefault = 0.10

// ValidCosreErrorSignalThreshold — SAF: (0,1] pay.
func ValidCosreErrorSignalThreshold(v float64) bool { return v > 0 && v <= 1 }

// Araç taşıma kipleri (v0.10.2495, loop-first audit dilim 1).
const (
	CosreToolTransportV1 = "v1"
	CosreToolTransportV2 = "v2"
)

// ValidCosreToolTransport — SAF: kapalı küme.
func ValidCosreToolTransport(v string) bool {
	return v == CosreToolTransportV1 || v == CosreToolTransportV2
}

// Döngü-önce tur kipinin kitlesi (v0.10.2497, loop-first audit dilim 3).
const (
	CosreLoopFirstOff   = "off"
	CosreLoopFirstAdmin = "admin"
	CosreLoopFirstTeam  = "team"
	CosreLoopFirstAll   = "all"
)

// ValidCosreLoopFirst — SAF: kapalı küme.
func ValidCosreLoopFirst(v string) bool {
	return v == CosreLoopFirstOff || v == CosreLoopFirstAdmin || v == CosreLoopFirstTeam || v == CosreLoopFirstAll
}

// Döngü-önce istem varyantı (v0.10.2497, loop-first audit dilim 4).
const (
	CosreLoopPromptV1 = "v1"
	CosreLoopPromptV2 = "v2"
)

// ValidCosreLoopPrompt — SAF: kapalı küme.
func ValidCosreLoopPrompt(v string) bool {
	return v == CosreLoopPromptV1 || v == CosreLoopPromptV2
}

// Döngü-önce turun skill kipi (v0.10.2503, docs/cosre/loop-first-spec.md Bölüm 1).
const (
	CosreSkillModeOff    = "off"
	CosreSkillModeServer = "server"
	CosreSkillModeModel  = "model"
)

// ValidCosreSkillMode — SAF: kapalı küme.
func ValidCosreSkillMode(v string) bool {
	return v == CosreSkillModeOff || v == CosreSkillModeServer || v == CosreSkillModeModel
}

// Sohbetin eksik argüman doldurması (api/chat_slots.go).
const (
	CosreArgFillOff = "off"
	CosreArgFillOn  = "on"
)

// ValidCosreArgFill — SAF: kapalı küme.
func ValidCosreArgFill(v string) bool {
	return v == CosreArgFillOff || v == CosreArgFillOn
}

// Cevaptaki uygulama içi link denetimi (api/chat_answer_applinks.go;
// chat-improvement dilim 6).
const (
	CosreLinkCheckOff = "off"
	CosreLinkCheckOn  = "on"
)

// ValidCosreLinkCheck — SAF: kapalı küme.
func ValidCosreLinkCheck(v string) bool {
	return v == CosreLinkCheckOff || v == CosreLinkCheckOn
}

// Kod inceleme teklifi (api/chat_code_offer.go; v0.10.2540).
const (
	CosreCodeOfferOff = "off"
	CosreCodeOfferOn  = "on"
)

// ValidCosreCodeOffer — SAF: kapalı küme.
func ValidCosreCodeOffer(v string) bool {
	return v == CosreCodeOfferOff || v == CosreCodeOfferOn
}

// Olumsuz iddia denetimi (api/chat_answer_negclaim.go; chat-improvement
// dilim 4, operatör kararı 3: önce yalnız kayıt).
const (
	CosreNegClaimOff    = "off"
	CosreNegClaimShadow = "shadow"
	CosreNegClaimOn     = "on"
)

// ValidCosreNegClaim — SAF: kapalı küme.
func ValidCosreNegClaim(v string) bool {
	return v == CosreNegClaimOff || v == CosreNegClaimShadow || v == CosreNegClaimOn
}

// v0.10.2533 (chat-improvement dilim 5) — döngü dayanıklılığı anahtarları;
// ikisi de off | on, ArgFill sabitleriyle aynı küme (ValidCosreArgFill).
// toolRetry: yeniden denenebilir hatadan sonra özdeş çağrıya bir yürütme
// (ai/agent/tools Executor.WithRetryOnce). deadlineSummary: alışveriş süre
// tavanı dolunca modelsiz kanıt özeti cevap olur (api/chat_deadline_summary.go).

// Döngü-önce takım listesi tavanları.
const (
	LoopFirstTeamsMax     = 32
	LoopFirstTeamMaxBytes = 128
)

// NormalizeLoopFirstTeams — SAF: kırpılmış, boşsuz, tekil takım kimliği
// listesi (ilk yazım korunur; karşılaştırma harf duyarsız). Kimlik kullanıcı
// dizinindeki takım değeridir (users.team). Tavan ya da kontrol karakteri
// hata; boş liste nil.
func NormalizeLoopFirstTeams(in []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, t := range in {
		t = strings.TrimSpace(t)
		k := strings.ToLower(t)
		if t == "" || seen[k] {
			continue
		}
		if len(t) > LoopFirstTeamMaxBytes {
			return nil, fmt.Errorf("takım kimliği %d bayttan uzun", LoopFirstTeamMaxBytes)
		}
		if strings.IndexFunc(t, unicode.IsControl) >= 0 {
			return nil, fmt.Errorf("takım kimliğinde kontrol karakteri: %q", t)
		}
		seen[k] = true
		out = append(out, t)
	}
	if len(out) > LoopFirstTeamsMax {
		return nil, fmt.Errorf("en çok %d takım (%d verildi)", LoopFirstTeamsMax, len(out))
	}
	return out, nil
}

// clipLoopFirstTeams — okuma yolu: geçersiz kimlik atılır, liste tavanda kesilir.
func clipLoopFirstTeams(in []string) []string {
	var out []string
	for _, t := range in {
		if one, err := NormalizeLoopFirstTeams([]string{t}); err == nil && len(one) == 1 {
			out = append(out, one[0])
		}
	}
	out, _ = NormalizeLoopFirstTeams(out) // tekilleştir
	if len(out) > LoopFirstTeamsMax {
		out = out[:LoopFirstTeamsMax]
	}
	return out
}

// ValidTraceExplainStyle — SAF: kapalı küme.
func ValidTraceExplainStyle(v string) bool {
	return v == TraceExplainNarrative || v == TraceExplainSections || v == TraceExplainChain
}

// Kanıt kipleri (v0.10.2355, karar 25): off | shadow | on.
// v0.10.2533 (chat-improvement dilim 12a, operatör kararı 5): varsayılan
// shadow — yalnız kayıt (scope_would_refuse + tur başına scope_check
// sinyali, evidence_policy ölçüm adımı); cevap, araç
// çağrıları ve modele giden metin off ile bayt aynı. Saklı blobdaki yazılı
// "off" korunur (evidence cosreDefaultsRevFields'te DEĞİL).
const (
	CosreEvidenceOff    = "off"
	CosreEvidenceShadow = "shadow"
	CosreEvidenceOn     = "on"
)

// ValidCosreEvidence — SAF: kapalı küme.
func ValidCosreEvidence(v string) bool {
	return v == CosreEvidenceOff || v == CosreEvidenceShadow || v == CosreEvidenceOn
}

// Araç dizisi örnekleri (docs/cosre/tool-sequence-examples-spec.md): kapalı küme.
const (
	CosreToolExamplesOff    = "off"
	CosreToolExamplesShadow = "shadow"
	CosreToolExamplesOn     = "on"
)

// ValidCosreToolExamples — SAF: kapalı küme.
func ValidCosreToolExamples(v string) bool {
	return v == CosreToolExamplesOff || v == CosreToolExamplesShadow || v == CosreToolExamplesOn
}

// CosreConversation — blob.
type CosreConversation struct {
	State         bool     `json:"state"`
	Style         bool     `json:"style"`
	Verification  string   `json:"verification"`
	BannedPhrases []string `json:"bannedPhrases,omitempty"` // v0.10.2338 — D: varsayılan kalıp listesine ek
	Interaction   string   `json:"interaction"`             // v0.10.2353 — I5: off | on
	Evidence      string   `json:"evidence"`                // v0.10.2355 — S1: off | shadow | on
	// StatusLine — v0.10.2473: araç turu başında deterministik ara durum
	// cümlesi (api/chat_status_line.go). `style`tan ayrıldı; varsayılan AÇIK,
	// alanı taşımayan eski blob da açık (kayıtlı açık değer kazanır).
	StatusLine bool `json:"statusLine"`
	// TraceExplainStyle — v0.10.2480: anlatim | bolumlu; v0.10.2511: zincir
	// (varsayılan).
	TraceExplainStyle string `json:"traceExplainStyle"`
	// Flow — v0.10.2491: inline | block (varsayılan inline; api/chat_narration.go).
	Flow string `json:"flow"`
	// EvidenceRules — v0.10.2493 (yakınsama audit'i C8): döngü istemine kanıt
	// disiplini eki (copilot.ChatEvidenceRulesAddendum). v0.10.2494: varsayılan
	// AÇIK (operatör 2026-11-29); alan yok = açık, yazılı false = kapalı.
	EvidenceRules bool `json:"evidenceRules"`
	// ToolDescriptions — v0.10.2493: v1 | v2 (audit C3). v0.10.2494: varsayılan
	// v2 (operatör 2026-11-29); alan yok = v2, yazılı "v1" = v1.
	ToolDescriptions string `json:"toolDescriptions"`
	// StuckHint — v0.10.2493 (yakınsama audit'i C4): döngüde tıkanma ipucu
	// (api/chat_stuck_hint.go). v0.10.2494: varsayılan AÇIK; alan yok = açık.
	StuckHint bool `json:"stuckHint"`
	// StoredResults — v0.10.2493 (C5): kırpılan sonuç geri okunur
	// (v0.10.2494: varsayılan AÇIK; alan yok = açık).
	StoredResults bool `json:"storedResults"`
	// ParallelTools — v0.10.2493 (cosre-convergence-audit C6, K2 a): aynı
	// model turundaki salt-okur yerli araç çağrıları en çok 4 eşzamanlı
	// (api/chat_parallel_tools.go). v0.10.2494: varsayılan AÇIK; alan yok = açık.
	ParallelTools bool `json:"parallelTools"`
	// ToolResultFence — v0.10.2494 (C7, K6 a): araç sonucu güvenilmez veri
	// çitine sarılır (api/chat_tool_fence.go). Varsayılan AÇIK; alan yok = açık.
	ToolResultFence bool `json:"toolResultFence"`
	// ExternalToolApproval — v0.10.2494 (C7, K5 a): dış MCP aracı salt-okur
	// değilse onaya bağlı (api/chat_external_approval.go). Varsayılan KAPALI
	// (izleyici rolünü engelleyebilir; v0.10.2494 varsayılan değişiminin dışında).
	ExternalToolApproval bool `json:"externalToolApproval"`
	// ExternalReadOnlyTools — operatörün salt-okur saydığı dış araçlar
	// (önekli ad, ör. "tracker__search"); NormalizeExternalReadOnlyTools.
	ExternalReadOnlyTools []string `json:"externalReadOnlyTools,omitempty"`
	// ErrorSignalHint — v0.10.2494 (K14 a): hata sinyali okunmadan neden
	// söylenmesin ipucu. Varsayılan AÇIK; alan yok = açık.
	ErrorSignalHint bool `json:"errorSignalHint"`
	// ErrorSignalThreshold — ipucunun hata payı eşiği (0,1]; varsayılan 0.10.
	ErrorSignalThreshold float64 `json:"errorSignalThreshold"`
	// ToolTransport — v0.10.2495 (loop-first audit dilim 1): v1 | v2; v0.10.2497'den
	// beri varsayılan v2 (api/chat_tool_transport.go). v2: kesilen ve boş model turu cevap
	// sayılmaz, tamponlu yol nesne arguments kabul eder, araç sunulan turda
	// cevap sınıfı tavanı yok. v1'de istek ve olaylar bayt aynı.
	ToolTransport string `json:"toolTransport"`
	// LoopFirst — v0.10.2497 (loop-first audit dilim 3): döngü-önce tur
	// kipinin kitlesi, off | admin | team | all; v0.10.2497'den beri
	// varsayılan all (alan yok, boş ya da bilinmeyen değer = all). api/chat_loop_first.go okur. off iken
	// istek gövdeleri ve istemci olayları bayt aynı.
	LoopFirst string `json:"loopFirst"`
	// LoopFirstTeams — `team` kitlesinin takım kimlikleri (users.team değeri);
	// boş liste = kimse. Diğer kitlelerde okunmaz.
	LoopFirstTeams []string `json:"loopFirstTeams,omitempty"`
	// LoopPrompt — v0.10.2497 (loop-first audit dilim 4): döngü-önce turun
	// istem varyantı, v1 | v2; v0.10.2497'den beri varsayılan v2 (alan yok,
	// boş ya da bilinmeyen değer = v2). v2: en çok 10 kural, statik kısım ≤ 3.072 B, yalnız 12
	// döngü-önce aracını anar (copilot.SystemPromptLoopFirst). Yalnız
	// döngü-önce turda okunur; v1'de ve diğer turlarda istem bayt aynı.
	LoopPrompt string `json:"loopPrompt"`
	// FastThinking — v0.10.2499 (operatör: "basit sorulara bile geç cevap
	// dönüyor"): basit sınıflanan turun (Derin değil, araştırma sınıfı değil;
	// api/chat_fast_thinking.go) model turları düşünme KAPALI gider — yalnız
	// profilin düşünme anahtarı varsa (modelcaps). Varsayılan AÇIK; alan yok =
	// açık, yazılı false = kapalı. Kapalıyken istek baytı aynı. v0.10.2503 —
	// kuşak 2 listesinde: eski kuşak blobdaki false okunmaz (bir kez açık).
	FastThinking bool `json:"fastThinking"`
	// SkillMode — v0.10.2503 (operatör kararı 2026-11-29; loop-first-spec
	// Bölüm 1): döngü-önce turun skill kipi, off | server | model; varsayılan
	// server (alan yok, boş ya da bilinmeyen değer = server). server: sunucu
	// skill'i alışveriş başında seçer, model load_skill ile başka skill
	// açabilir; model: yalnız load_skill. Tur başına en çok 24 araç ve
	// 24.576 B (2026-12-13; 12 temel araç hep açık). off: 12 araçlık katalog,
	// istek baytı aynı. Yalnız döngü-önce
	// turda okunur (api/chat_skill_mode.go).
	SkillMode string `json:"skillMode"`
	// FollowUps — v0.10.2503 (operatör kararı 2026-11-29): döngü-önce cevabın
	// altında sunucunun deterministik ürettiği en çok üç "sonraki adım" çipi
	// (api/chat_next_steps.go). Varsayılan AÇIK; alan yok = açık, yazılı false
	// = kapalı. Kapalıyken cevap olayı ve akış bayt aynı. v0.10.2503 — kuşak 2
	// listesinde: eski kuşak blobdaki false okunmaz (bir kez açık).
	FollowUps bool `json:"followUps"`
	// ArgFill — sorudan yuva çıkarma ve eksik argümanı kapsamdan doldurma
	// (api/chat_slots.go), off | on; varsayılan on (alan yok, boş ya da
	// bilinmeyen değer = on). on: ekran / durum pod'u query_logs,
	// query_traces, query_metrics'te model vermediyse argümana iner (şemada
	// varsa), doldurma sonucun warnings alanına yazılır; sorudan çıkan niyet
	// yuvaları istemde yalnız öneri satırıdır. off: istek baytı aynı.
	ArgFill string `json:"argFill"`
	// ToolRetry — v0.10.2533: off | on, varsayılan on (alan yok, boş ya da
	// bilinmeyen = on). on: son yürütmesi yeniden denenebilir hata olan özdeş
	// araç çağrısı bir kez daha yürür; ikinci tekrar reddedilir. Ortak
	// yürütücüde: v1 ve v2 sohbet yolu.
	ToolRetry string `json:"toolRetry"`
	// DeadlineSummary — v0.10.2533: off | on, varsayılan on. on: v2 turunda
	// süre tavanı dolunca (kullanıcı iptali değil) turda koşan araçların
	// sonucundan deterministik özet cevap olur; model çağrılmaz. Araç
	// sonucu yoksa ya da off: bugünkü hata cümlesi.
	DeadlineSummary string `json:"deadlineSummary"`
	// LinkCheck — v0.10.2533 (chat-improvement dilim 6): modelin cevaba
	// yazdığı uygulama içi linkler (markdown ve çıplak kök-göreli yol) turun
	// araç sonuçlarına göre denetlenir; doğrulanmayan link doğrulanmış eşiyle
	// değişir ya da sökülür (metni kalır). off | on; varsayılan on (alan yok,
	// boş ya da bilinmeyen = on). off: cevap olayı bayt aynı.
	LinkCheck string `json:"linkCheck"`
	// CodeOffer — v0.10.2540 (operatör onayı 2026-12-04): bağımsız v2
	// sohbetinde kural tabanlı "Kodu da inceleyeyim mi?" teklifi (api
	// chat_code_offer.go). off | on; varsayılan on (alan yok, boş ya da
	// bilinmeyen = on). off: teklif yok, akış bayt aynı.
	CodeOffer string `json:"codeOffer"`
	// DetailRoute — chat-improvement dilim 2 sonrası (detay soruları): soru
	// guided / niyet kademesinin sabit akışının karşılamadığı bir ayrıntı
	// taşıyorsa (HTTP kodu, uyarı seviyesi, ilk log, tırnaklı metin, pod,
	// geçmiş gün …; api/chat_detail_route.go) ön kademe cevaplamaz, tur araç
	// döngüsüne iner. off | on (ArgFill kümesi); varsayılan on (alan yok, boş
	// ya da bilinmeyen = on). off: yönlendirme ve istek bayt aynı.
	DetailRoute string `json:"detailRoute"`
	// LoopFirstTraceFU — v0.10.2600 (docs/plans/spec-trace-followup-loop-first.md,
	// operatör 2026-12-06): trace açıkken sorulan takip sorusu (çekmece / panel
	// özne trace|span) guided rotalarını atlayıp döngü-önce turuna gider; trace
	// bağlamı ve önceki açıklama istemde aynen. off | on (ArgFill kümesi);
	// varsayılan on (alan yok, boş ya da bilinmeyen = on). off: bugünkü akış.
	LoopFirstTraceFU string `json:"loopFirstTraceFollowUp"`
	// NegativeClaim — v0.10.2535 (chat-improvement dilim 4): cevaptaki
	// "hata / sorun / log yok" iddiası turun araç sonuçlarının kaynak
	// durumuyla (boş, kısmi, kırpık, erişilemedi, hiç okunmadı) denetlenir.
	// off | shadow | on; varsayılan shadow (alan yok, boş ya da bilinmeyen =
	// shadow). shadow: cevap bayt aynı, yalnız verify kolonuna " neg=…".
	// on: dayanaksız iddiada cevabın sonuna tek dipnot cümlesi.
	NegativeClaim string `json:"negativeClaim"`
	// ToolExamples — araç dizisi örnekleri (tool-sequence-examples-spec dilim 1):
	// off | shadow | on; varsayılan off (alan yok, boş ya da bilinmeyen = off).
	// shadow: getirim koşar, yalnız loop_stop künyesine ex/exsim/exfirst yazılır,
	// istek baytı off ile aynı. on: dilim 2'ye kadar shadow gibi davranır.
	ToolExamples string `json:"toolExamples"`
	// VerificationRev — v0.10.2439: doğrulama kipinin yazıldığı varsayılan
	// kuşağı. SaveCosreConversation her yazımda cosreVerifyRev yazar.
	VerificationRev int `json:"verificationRev,omitempty"`
	// DefaultsRev — v0.10.2497: döngü ayarları varsayılanlarının kuşağı
	// (cosreDefaultsRev). SaveCosreConversation her yazımda yazar; daha eski
	// kuşaktaki blob yeni varsayılanları BİR KEZ alır (parseCosreConversation).
	DefaultsRev int `json:"defaultsRev,omitempty"`
	// TraceStyleRev — v0.10.2511: trace açıklaması biçiminin kuşağı
	// (traceStyleRev); SaveCosreConversation her yazımda yazar.
	TraceStyleRev int       `json:"traceExplainStyleRev,omitempty"`
	UpdatedBy     string    `json:"updatedBy,omitempty"`
	UpdatedAt     time.Time `json:"updatedAt,omitzero"`
}

// Kalıp ifadesi tavanları (v0.10.2338, D).
const (
	CosreBannedPhrasesMax     = 40
	CosreBannedPhraseMaxBytes = 80
)

// NormalizeCosreBannedPhrases — SAF: kırpılmış, boş satırsız, büyük/küçük
// harfe bakmadan tekil liste (ilk yazım korunur). Tavan aşılırsa hata; boş
// liste nil.
func NormalizeCosreBannedPhrases(in []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, p := range in {
		p = strings.Join(strings.Fields(p), " ")
		if p == "" {
			continue
		}
		if len(p) > CosreBannedPhraseMaxBytes {
			return nil, fmt.Errorf("ifade %d bayttan uzun: %q", CosreBannedPhraseMaxBytes, p)
		}
		k := strings.ToLower(p)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, p)
	}
	if len(out) > CosreBannedPhrasesMax {
		return nil, fmt.Errorf("en çok %d ifade (%d verildi)", CosreBannedPhrasesMax, len(out))
	}
	return out, nil
}

// clipCosreBannedPhrases — okuma yolu: geçersiz girdi blobu bozmaz; uzun
// ifade atılır, liste tavanda kesilir.
func clipCosreBannedPhrases(in []string) []string {
	var keep []string
	for _, p := range in {
		if p = strings.Join(strings.Fields(p), " "); p != "" && len(p) <= CosreBannedPhraseMaxBytes {
			keep = append(keep, p)
		}
	}
	out, err := NormalizeCosreBannedPhrases(keep)
	if err != nil {
		out, _ = NormalizeCosreBannedPhrases(keep[:CosreBannedPhrasesMax])
	}
	return out
}

// Dış salt-okur araç listesi tavanları (v0.10.2494, C7).
const (
	ExternalReadOnlyToolsMax     = 64
	ExternalReadOnlyToolMaxBytes = 128
)

// NormalizeExternalReadOnlyTools — SAF: kırpılmış, boşsuz, tekil liste
// (ilk yazım korunur). Her ad önekli dış araç adıdır ("sunucu__araç"):
// "__" içerir, boşluk ya da kontrol karakteri taşımaz, ≤128 bayt. Tavan
// ya da biçim ihlali hata; boş liste nil.
func NormalizeExternalReadOnlyTools(in []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, n := range in {
		n = strings.TrimSpace(n)
		if n == "" || seen[n] {
			continue
		}
		if len(n) > ExternalReadOnlyToolMaxBytes {
			return nil, fmt.Errorf("araç adı %d bayttan uzun: %q", ExternalReadOnlyToolMaxBytes, n[:32]+"…")
		}
		if i := strings.Index(n, "__"); i <= 0 || i+2 >= len(n) {
			return nil, fmt.Errorf("araç adı sunucu__araç biçiminde olmalı: %q", n)
		}
		if strings.IndexFunc(n, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
			return nil, fmt.Errorf("araç adında boşluk ya da kontrol karakteri: %q", n)
		}
		seen[n] = true
		out = append(out, n)
	}
	if len(out) > ExternalReadOnlyToolsMax {
		return nil, fmt.Errorf("en çok %d araç (%d verildi)", ExternalReadOnlyToolsMax, len(out))
	}
	return out, nil
}

// clipExternalReadOnlyTools — okuma yolu: geçersiz ad atılır, liste tavanda kesilir.
func clipExternalReadOnlyTools(in []string) []string {
	var out []string
	for _, n := range in {
		if one, err := NormalizeExternalReadOnlyTools([]string{n}); err == nil && len(one) == 1 {
			out = append(out, one[0])
		}
	}
	out, _ = NormalizeExternalReadOnlyTools(out) // tekilleştir
	if len(out) > ExternalReadOnlyToolsMax {
		out = out[:ExternalReadOnlyToolsMax]
	}
	return out
}

// cosreVerifyRev — doğrulama varsayılanının kuşağı: 0 = shadow varsayılanı
// (v0.10.2327–2439), 1 = enforce varsayılanı (v0.10.2439).
const cosreVerifyRev = 1

// cosreDefaultsRev — döngü ayarları varsayılanlarının kuşağı (emsal:
// cosreVerifyRev). 0 = v0.10.2496 ve öncesi, 1 = v0.10.2497 (operatör kararı
// 2026-11-29: araç taşıma v2, döngü-önce herkese, döngü-önce istemi v2).
//
// Neden gerekli: v0.10.2493–2496 herhangi bir ayar PUT'unda bütün alanları
// açık değeriyle yazdı; o blobdaki "v1" / false operatörün seçimi mi yoksa o
// günün varsayılanı mı, ayırt edilemez. Kuşağı daha eski olan blobda
// cosreDefaultsRevFields alanlarının saklı değeri okunmaz, yeni varsayılan
// geçerli olur. İlk yazımda kuşak damgalanır; sonraki yönetici seçimleri
// (kapalı dahil) saklanır ve okunur.
//
// 2 = v0.10.2503 (operatör 2026-11-29: "prodtaki ayarları sen default en iyi
// performans edecek şekilde ayarla"): mevcut kurulum elle ayar gerektirmesin.
// Kuşak 1 blobu (v0.10.2497–2500) cosreDefaultsRevFields alanlarında önerilen
// değeri BİR KEZ alır; liste fastThinking ve followUps ile genişledi. Önerilen
// değerler DefaultCosreConversation'dadır (döngü-önce all, taşıma v2, istem
// v2, skill kipi server, takip çipleri, paralel araç, saklı sonuç, basit turda
// kısa düşünme: hepsi açık). Model adı / aile dalı yok.
const cosreDefaultsRev = 2

// cosreDefaultsRevFields — kuşağı eski blobda saklı değeri OKUNMAYAN alanlar
// (JSON adlarıyla; tek kaynak).
// Listede OLMAYAN her alan saklı değerini korur: state, style, verification,
// interaction, evidence, statusLine, flow, traceExplainStyle, bannedPhrases,
// errorSignalThreshold, loopFirstTeams, externalToolApproval,
// externalReadOnlyTools. Alan düşürme parseCosreConversation'da, bu listeden.
var cosreDefaultsRevFields = []string{
	"toolDescriptions", "evidenceRules", "stuckHint", "storedResults", "parallelTools",
	"toolResultFence", "errorSignalHint",
	"toolTransport", "loopFirst", "loopPrompt", "skillMode",
	"fastThinking", "followUps", // v0.10.2503 — kuşak 2
}

// DefaultCosreConversation — blob yokken geçerli ayar: durum AÇIK, üslup
// kapalı, doğrulama ZORLA (v0.10.2439; önce gölge), kanıt kapalı (v0.10.2355),
// ara durum cümlesi AÇIK (v0.10.2473).
//
// v0.10.2497 — operatör kararı 2026-11-29 (gerçek modelle ölçülmedi): araç
// taşıma v2, döngü-önce tur herkese (all), döngü-önce istemi v2. Geri dönüş
// Ayarlar'daki üç denetimdir.
//
// v0.10.2494 — operatör kararı 2026-11-29: yeni döngü ayarları varsayılan
// AÇIK (gerçek modelle ölçülmedi): araç açıklaması v2, stuckHint,
// storedResults, parallelTools, evidenceRules, errorSignalHint,
// toolResultFence. externalToolApproval KAPALI kalır. Saklı blobda alan yoksa
// bu varsayılan; yönetici yazdığı false / "v1" saklanır ve kapalı okunur
// (parseCosreConversation işaretçi alanları; SaveCosreConversation her alanı
// açık değeriyle yazar).
func DefaultCosreConversation() CosreConversation {
	return CosreConversation{State: true, Style: true, Verification: CosreVerifyEnforce, Interaction: CosreInteractionOff, Evidence: CosreEvidenceShadow, StatusLine: true, TraceExplainStyle: TraceExplainChain, TraceStyleRev: traceStyleRev, Flow: CosreFlowInline,
		ToolDescriptions: CosreToolDescV2, EvidenceRules: true, StuckHint: true, StoredResults: true, ParallelTools: true,
		ToolResultFence: true, ErrorSignalHint: true, ErrorSignalThreshold: CosreErrorSignalThresholdDefault, ToolTransport: CosreToolTransportV2,
		LoopFirst: CosreLoopFirstAll, LoopPrompt: CosreLoopPromptV2, DefaultsRev: cosreDefaultsRev, // v0.10.2497 — varsayılan açık
		FastThinking:     true,                 // v0.10.2499 — varsayılan açık
		SkillMode:        CosreSkillModeServer, // v0.10.2503 — varsayılan açık (operatör kararı; gerçek modelle ölçülmedi)
		FollowUps:        true,                 // v0.10.2503 — sonraki adım çipleri varsayılan açık
		ArgFill:          CosreArgFillOn,       // yuva çıkarma + kapsamdan doldurma varsayılan açık
		ToolRetry:        CosreArgFillOn,       // v0.10.2533 — dilim 5, varsayılan açık
		DeadlineSummary:  CosreArgFillOn,       // v0.10.2533 — dilim 5, varsayılan açık
		LinkCheck:        CosreLinkCheckOn,     // v0.10.2535 — cevaptaki uygulama içi link denetimi varsayılan açık
		CodeOffer:        CosreCodeOfferOn,     // v0.10.2540 — kod inceleme teklifi varsayılan açık
		DetailRoute:      CosreArgFillOn,       // ayrıntılı soru ön kademeden araç döngüsüne varsayılan açık
		LoopFirstTraceFU: CosreArgFillOn,       // v0.10.2600 — trace takibi döngü-önce, varsayılan açık
		NegativeClaim:    CosreNegClaimShadow,  // v0.10.2535 — dilim 4: önce yalnız kayıt (karar 3)
		ToolExamples:     CosreToolExamplesOff} // araç dizisi örnekleri — varsayılan kapalı (spec)
}

// ValidCosreVerification — SAF: kapalı küme.
func ValidCosreVerification(v string) bool {
	return v == CosreVerifyOff || v == CosreVerifyShadow || v == CosreVerifyEnforce
}

var cosreConversationCur atomic.Pointer[CosreConversation]

// CurrentCosreConversation — süreç-içi son yüklenen ayar (CH okuması değil).
func CurrentCosreConversation() CosreConversation {
	if c := cosreConversationCur.Load(); c != nil {
		return *c
	}
	return DefaultCosreConversation()
}

// SetCosreConversation — yazımdan sonra bu pod'u hemen günceller (testler de).
func SetCosreConversation(c CosreConversation) {
	c.UpdatedBy = strings.TrimSpace(c.UpdatedBy)
	if !ValidCosreVerification(c.Verification) {
		c.Verification = CosreVerifyEnforce
	}
	if !ValidCosreInteraction(c.Interaction) {
		c.Interaction = CosreInteractionOff
	}
	if !ValidCosreEvidence(c.Evidence) {
		c.Evidence = CosreEvidenceOff
	}
	if !ValidTraceExplainStyle(c.TraceExplainStyle) {
		c.TraceExplainStyle = TraceExplainChain // v0.10.2480; v0.10.2511 — varsayılan zincir
	}
	if !ValidCosreFlow(c.Flow) {
		c.Flow = CosreFlowInline // v0.10.2491
	}
	if !ValidCosreToolDescriptions(c.ToolDescriptions) {
		c.ToolDescriptions = CosreToolDescV2 // v0.10.2493; v0.10.2494 — boş / geçersiz = varsayılan (v2)
	}
	if !ValidCosreErrorSignalThreshold(c.ErrorSignalThreshold) {
		c.ErrorSignalThreshold = CosreErrorSignalThresholdDefault // v0.10.2494
	}
	if !ValidCosreToolTransport(c.ToolTransport) {
		c.ToolTransport = CosreToolTransportV2 // v0.10.2495; v0.10.2497 — boş / geçersiz = varsayılan (v2)
	}
	if !ValidCosreLoopFirst(c.LoopFirst) {
		c.LoopFirst = CosreLoopFirstAll // v0.10.2497 — boş / geçersiz = varsayılan (all)
	}
	if !ValidCosreLoopPrompt(c.LoopPrompt) {
		c.LoopPrompt = CosreLoopPromptV2 // v0.10.2497 — dilim 4; boş / geçersiz = varsayılan (v2)
	}
	if !ValidCosreSkillMode(c.SkillMode) {
		c.SkillMode = CosreSkillModeServer // v0.10.2503 — boş / geçersiz = varsayılan (server)
	}
	if !ValidCosreArgFill(c.ArgFill) {
		c.ArgFill = CosreArgFillOn // boş / geçersiz = varsayılan (on)
	}
	if !ValidCosreArgFill(c.ToolRetry) {
		c.ToolRetry = CosreArgFillOn // v0.10.2533 — boş / geçersiz = varsayılan (on)
	}
	if !ValidCosreArgFill(c.DeadlineSummary) {
		c.DeadlineSummary = CosreArgFillOn // v0.10.2533 — boş / geçersiz = varsayılan (on)
	}
	if !ValidCosreLinkCheck(c.LinkCheck) {
		c.LinkCheck = CosreLinkCheckOn // v0.10.2533 — boş / geçersiz = varsayılan (on)
	}
	if !ValidCosreCodeOffer(c.CodeOffer) {
		c.CodeOffer = CosreCodeOfferOn // v0.10.2540 — boş / geçersiz = varsayılan (on)
	}
	if !ValidCosreArgFill(c.DetailRoute) {
		c.DetailRoute = CosreArgFillOn // boş / geçersiz = varsayılan (on)
	}
	if !ValidCosreArgFill(c.LoopFirstTraceFU) {
		c.LoopFirstTraceFU = CosreArgFillOn // v0.10.2600 — boş / geçersiz = varsayılan (on)
	}
	if !ValidCosreNegClaim(c.NegativeClaim) {
		c.NegativeClaim = CosreNegClaimShadow // v0.10.2535 — boş / geçersiz = varsayılan (shadow)
	}
	if !ValidCosreToolExamples(c.ToolExamples) {
		c.ToolExamples = CosreToolExamplesOff // boş / geçersiz = varsayılan (off)
	}
	cosreConversationCur.Store(&c)
}

// parseCosreConversation — SAF: boş blob varsayılan; "state" alanı olmayan
// blob da açık. Bozuk blob ok=false; bilinmeyen ya da boş doğrulama kipi
// varsayılan (enforce; v0.10.2439). Rev'siz eski blobun "shadow"u enforce.
func parseCosreConversation(raw []byte) (CosreConversation, bool) {
	if len(raw) == 0 {
		return DefaultCosreConversation(), true
	}
	type blob struct {
		State         *bool     `json:"state"`
		Style         *bool     `json:"style"` // üç durum: alan yok = varsayılan (açık); yazılı false kapalı okunur
		Verification  string    `json:"verification"`
		BannedPhrases []string  `json:"bannedPhrases"`
		Interaction   string    `json:"interaction"`
		Evidence      string    `json:"evidence"`
		StatusLine    *bool     `json:"statusLine"`             // v0.10.2473 — yoksa varsayılan (açık)
		TraceStyle    string    `json:"traceExplainStyle"`      // v0.10.2480 — yoksa varsayılan (v0.10.2511'den beri zincir)
		Flow          string    `json:"flow"`                   // v0.10.2491 — yoksa varsayılan (inline)
		EvidenceRules *bool     `json:"evidenceRules"`          // v0.10.2493; v0.10.2494 — yoksa varsayılan (açık)
		ToolDesc      string    `json:"toolDescriptions"`       // v0.10.2493; v0.10.2494 — yoksa varsayılan (v2)
		StuckHint     *bool     `json:"stuckHint"`              // v0.10.2493; v0.10.2494 — yoksa varsayılan (açık)
		StoredResults *bool     `json:"storedResults"`          // v0.10.2493; v0.10.2494 — yoksa varsayılan (açık)
		ParallelTools *bool     `json:"parallelTools"`          // v0.10.2493; v0.10.2494 — yoksa varsayılan (açık)
		ToolFence     *bool     `json:"toolResultFence"`        // v0.10.2494 — yoksa varsayılan (açık)
		ExtApproval   bool      `json:"externalToolApproval"`   // v0.10.2494 — yoksa kapalı
		ExtReadOnly   []string  `json:"externalReadOnlyTools"`  // v0.10.2494 — geçersiz ad atılır
		ErrSigHint    *bool     `json:"errorSignalHint"`        // v0.10.2494 — yoksa varsayılan (açık)
		ErrSigThresh  float64   `json:"errorSignalThreshold"`   // v0.10.2494 — yoksa / geçersizse 0.10
		ToolTransport string    `json:"toolTransport"`          // v0.10.2495 — yoksa varsayılan (v2)
		LoopFirst     string    `json:"loopFirst"`              // v0.10.2497 — yoksa / bilinmeyense varsayılan (all)
		LoopFirstTeam []string  `json:"loopFirstTeams"`         // v0.10.2497 — geçersiz kimlik atılır
		LoopPrompt    string    `json:"loopPrompt"`             // v0.10.2497 — yoksa / bilinmeyense varsayılan
		FastThinking  *bool     `json:"fastThinking"`           // v0.10.2499 — yoksa varsayılan (açık)
		SkillMode     string    `json:"skillMode"`              // v0.10.2503 — yoksa / bilinmeyense varsayılan (server)
		FollowUps     *bool     `json:"followUps"`              // v0.10.2503 — yoksa varsayılan (açık)
		ArgFill       string    `json:"argFill"`                // yoksa / bilinmeyense varsayılan (on)
		ToolRetry     string    `json:"toolRetry"`              // v0.10.2533 — yoksa / bilinmeyense varsayılan (on)
		DeadlineSum   string    `json:"deadlineSummary"`        // v0.10.2533 — yoksa / bilinmeyense varsayılan (on)
		LinkCheck     string    `json:"linkCheck"`              // v0.10.2533 — yoksa / bilinmeyense varsayılan (on)
		CodeOffer     string    `json:"codeOffer"`              // v0.10.2540 — yoksa / bilinmeyense varsayılan (on)
		DetailRoute   string    `json:"detailRoute"`            // yoksa / bilinmeyense varsayılan (on)
		LoopFirstTrFU string    `json:"loopFirstTraceFollowUp"` // v0.10.2600 — yoksa / bilinmeyense varsayılan (on)
		NegClaim      string    `json:"negativeClaim"`          // v0.10.2535 — yoksa / bilinmeyense varsayılan (shadow)
		ToolExamples  string    `json:"toolExamples"`           // yoksa / bilinmeyense varsayılan (off)
		VerifyRev     int       `json:"verificationRev"`
		DefaultsRev   int       `json:"defaultsRev"`          // v0.10.2497 — yoksa 0 (eski kuşak)
		TraceStyleRev int       `json:"traceExplainStyleRev"` // v0.10.2511 — yoksa 0 (eski kuşak)
		UpdatedBy     string    `json:"updatedBy"`
		UpdatedAt     time.Time `json:"updatedAt"`
	}
	var in blob
	if err := json.Unmarshal(raw, &in); err != nil {
		return CosreConversation{}, false
	}
	if in.DefaultsRev < cosreDefaultsRev {
		// v0.10.2497 — eski kuşak blob: cosreDefaultsRevFields alanlarının saklı
		// değeri okunmaz (alan yok gibi), önerilen varsayılan geçerli olur.
		// externalToolApproval ve listede olmayan her alan aynen okunur.
		// v0.10.2503 — liste TEK kaynak: alanlar blobdan adıyla düşürülür.
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			return CosreConversation{}, false
		}
		for _, f := range cosreDefaultsRevFields {
			delete(fields, f)
		}
		kept, err := json.Marshal(fields)
		if err != nil {
			return CosreConversation{}, false
		}
		in = blob{}
		if err := json.Unmarshal(kept, &in); err != nil {
			return CosreConversation{}, false
		}
	}
	out := DefaultCosreConversation()
	if in.State != nil {
		out.State = *in.State
	}
	setBool(&out.Style, in.Style)
	// v0.10.2494 — üç durum: alan yok (nil) = varsayılan, yazılı değer kazanır.
	setBool(&out.EvidenceRules, in.EvidenceRules) // v0.10.2493 — C8
	setBool(&out.StuckHint, in.StuckHint)         // v0.10.2493
	setBool(&out.StoredResults, in.StoredResults) // v0.10.2493 — C5
	if in.StatusLine != nil {
		out.StatusLine = *in.StatusLine
	}
	if ValidCosreVerification(in.Verification) {
		out.Verification = in.Verification
	}
	if in.VerifyRev < cosreVerifyRev && out.Verification == CosreVerifyShadow {
		out.Verification = CosreVerifyEnforce // v0.10.2439 — taşınmış eski varsayılan
	}
	out.VerificationRev = cosreVerifyRev
	out.BannedPhrases = clipCosreBannedPhrases(in.BannedPhrases)
	if ValidCosreInteraction(in.Interaction) {
		out.Interaction = in.Interaction
	}
	if ValidCosreEvidence(in.Evidence) { // v0.10.2355; v0.10.2533 — bilinmeyen / boş kip varsayılan (shadow); yazılı "off" kazanır
		out.Evidence = in.Evidence
	}
	// v0.10.2511 — eski kuşak blobun biçimi okunmaz: bir kez varsayılan (zincir).
	if in.TraceStyleRev >= traceStyleRev && ValidTraceExplainStyle(in.TraceStyle) {
		out.TraceExplainStyle = in.TraceStyle
	}
	if ValidCosreFlow(in.Flow) {
		out.Flow = in.Flow
	}
	if ValidCosreToolDescriptions(in.ToolDesc) {
		out.ToolDescriptions = in.ToolDesc
	}
	setBool(&out.ParallelTools, in.ParallelTools) // v0.10.2493 — C6
	setBool(&out.ToolResultFence, in.ToolFence)   // v0.10.2494 — C7
	out.ExternalToolApproval = in.ExtApproval
	out.ExternalReadOnlyTools = clipExternalReadOnlyTools(in.ExtReadOnly)
	setBool(&out.ErrorSignalHint, in.ErrSigHint) // v0.10.2494 — K14 a
	if ValidCosreErrorSignalThreshold(in.ErrSigThresh) {
		out.ErrorSignalThreshold = in.ErrSigThresh
	}
	if ValidCosreToolTransport(in.ToolTransport) {
		out.ToolTransport = in.ToolTransport // v0.10.2495
	}
	if ValidCosreLoopFirst(in.LoopFirst) {
		out.LoopFirst = in.LoopFirst // v0.10.2497 — üç durum: yok / geçersiz = varsayılan (all)
	}
	out.LoopFirstTeams = clipLoopFirstTeams(in.LoopFirstTeam)
	if ValidCosreLoopPrompt(in.LoopPrompt) {
		out.LoopPrompt = in.LoopPrompt // v0.10.2497 — üç durum: yok / geçersiz = varsayılan
	}
	setBool(&out.FastThinking, in.FastThinking) // v0.10.2499 — üç durum: yok = açık
	if ValidCosreSkillMode(in.SkillMode) {
		out.SkillMode = in.SkillMode // v0.10.2503 — üç durum: yok / geçersiz = varsayılan (server)
	}
	setBool(&out.FollowUps, in.FollowUps) // v0.10.2503 — üç durum: yok = açık
	if ValidCosreArgFill(in.ArgFill) {
		out.ArgFill = in.ArgFill // yok / geçersiz = varsayılan (on)
	}
	if ValidCosreArgFill(in.ToolRetry) {
		out.ToolRetry = in.ToolRetry // v0.10.2533 — yok / geçersiz = varsayılan (on)
	}
	if ValidCosreArgFill(in.DeadlineSum) {
		out.DeadlineSummary = in.DeadlineSum // v0.10.2533 — yok / geçersiz = varsayılan (on)
	}
	if ValidCosreLinkCheck(in.LinkCheck) {
		out.LinkCheck = in.LinkCheck // v0.10.2533 — yok / geçersiz = varsayılan (on)
	}
	if ValidCosreCodeOffer(in.CodeOffer) {
		out.CodeOffer = in.CodeOffer // v0.10.2540 — yok / geçersiz = varsayılan (on)
	}
	if ValidCosreArgFill(in.DetailRoute) {
		out.DetailRoute = in.DetailRoute // yok / geçersiz = varsayılan (on)
	}
	if ValidCosreArgFill(in.LoopFirstTrFU) {
		out.LoopFirstTraceFU = in.LoopFirstTrFU // v0.10.2600 — yok / geçersiz = varsayılan (on)
	}
	if ValidCosreNegClaim(in.NegClaim) {
		out.NegativeClaim = in.NegClaim // v0.10.2535 — yok / geçersiz = varsayılan (shadow)
	}
	if ValidCosreToolExamples(in.ToolExamples) {
		out.ToolExamples = in.ToolExamples // yok / geçersiz = varsayılan (off)
	}
	out.UpdatedBy = strings.TrimSpace(in.UpdatedBy)
	out.UpdatedAt = in.UpdatedAt
	return out, true
}

// setBool — SAF: saklı blobdaki alan varsa (nil değil) değeri yazar; yoksa
// varsayılan kalır (v0.10.2494 üç durum: yok / true / false).
func setBool(dst *bool, v *bool) {
	if v != nil {
		*dst = *v
	}
}

// SaveCosreConversation — yazar ve bu pod'a yayınlar. Bool alanların hiçbiri
// omitempty değildir: kapalı değer blobda açıkça false olarak kalır.
func (s *Store) SaveCosreConversation(ctx context.Context, c CosreConversation) (CosreConversation, error) {
	c.UpdatedBy = strings.TrimSpace(c.UpdatedBy)
	c.VerificationRev = cosreVerifyRev // v0.10.2439 — yazılan kip operatörün seçimi
	c.DefaultsRev = cosreDefaultsRev   // v0.10.2497 — bundan sonra saklı değerler operatörün seçimi
	c.TraceStyleRev = traceStyleRev    // v0.10.2511 — yazılan biçim operatörün seçimi
	raw, err := json.Marshal(c)
	if err != nil {
		return CosreConversation{}, err
	}
	if err := s.PutSetting(ctx, CosreConversationKey, raw); err != nil {
		return CosreConversation{}, err
	}
	SetCosreConversation(c)
	return c, nil
}

// LoadCosreConversation — boot + 30 s yenileme. Bozuk blob son değeri korur.
func (s *Store) LoadCosreConversation(ctx context.Context) error {
	raw, err := s.GetSetting(ctx, CosreConversationKey)
	if err != nil {
		return err
	}
	c, ok := parseCosreConversation(raw)
	if !ok {
		log.Printf("[cosre-conversation] cosre_conversation ayarı bozuk — son değer korunuyor")
		return nil
	}
	SetCosreConversation(c)
	return nil
}
