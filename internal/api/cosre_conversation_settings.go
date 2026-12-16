package api

// cosre_conversation_settings.go — v0.10.2324 (conversation-audit §7 karar 5):
// CoSRE konuşma kalitesi blobunun operatör yüzeyi.
//
//   GET /api/ai/cosre-conversation → {state, style, verification, bannedPhrases?, interaction, evidence, updatedBy, updatedAt}  her rol (viewer GÖRÜR)
//   PUT /api/ai/cosre-conversation {state?, style?, verification?, bannedPhrases?, interaction?, evidence?}                       admin · audit settings.cosre_conversation.update
//
// Depo system_settings `cosre_conversation` (chstore/cosre_conversation_settings.go;
// boot + 30 s cfgRefresh). Bağlı olanlar: `state` (A dilimi, chat_state.go) ve
// v0.10.2327'den beri `verification` off | shadow (E1, answer_verify_turn.go);
// v0.10.2339'dan beri `enforce` de (E2, answer_seam.go); v0.10.2439'tan beri
// varsayılan enforce (operatör kararı 2026-11-21; shadow / off bu uçla geri
// dönüş, audit önce/sonra). ai_general_questions.go ile aynı duruş:
// requireCopilot'suz kurulum ayarı, GET atomic okuma.
//
// v0.10.2331 — `style` artık bağlı (B dilimi, chat_answer_class.go; varsayılan kapalı).
// v0.10.2338 — `bannedPhrases` (D, answer_seam.go): varsayılan kalıp listesini
// genişleten ≤40 ifade, her biri ≤80 bayt; tam liste yazılır (boş liste = ek yok).
// v0.10.2353 — `interaction` off | on (I5 onaylı aksiyon kartı, cosre_actions.go; varsayılan off).
// v0.10.2473 — `statusLine` (araç turu ara durum cümlesi; style'dan ayrıldı, varsayılan açık).
// v0.10.2480 — `traceExplainStyle` anlatim | bolumlu (v0.10.2511: | zincir, varsayılan) (trace açıklaması biçimi;
// trace_explain_narrative.go).
// v0.10.2493 — `toolDescriptions` v1 | v2 (audit C3; araç açıklamasına
// "ne zaman / ne zaman değil"; v0.10.2494'ten beri varsayılan v2, v1 = istek bayt aynı).
// v0.10.2493 — `storedResults` (yakınsama audit'i C5): kırpılan araç sonucu
// read_stored_result ile geri okunur (chat_stored_results.go; v0.10.2494'ten beri varsayılan açık).
// v0.10.2355 — `evidence` off | shadow | on (investigation-design karar 25, S1):
// kapsam kararı chat_scope_decision.go. v0.10.2533 — varsayılan shadow (karar 5).
// v0.10.2494 — `errorSignalHint` + `errorSignalThreshold` (K14 a): hata sinyali
// okunmadan neden söylenmesin ipucu (chat_error_signal_hint.go); v0.10.2494'ten
// beri varsayılan açık, eşik (0,1] pay, varsayılan 0.10.
// v0.10.2493 — `evidenceRules` (yakınsama audit'i C8): döngü istemine kanıt
// disiplini eki (chat_evidence_rules.go); v0.10.2494'ten beri varsayılan açık,
// Ayarlar › CoSRE'de anahtarı var.
// v0.10.2494 — `toolResultFence` (C7, K6 a): araç sonucu etiketli veri çitine
// sarılır (chat_tool_fence.go); varsayılan açık, kapalı = istek bayt aynı.
// v0.10.2494 — `externalToolApproval` + `externalReadOnlyTools` (C7, K5 a): dış
// MCP aracı salt-okur değilse onaya bağlı (chat_external_approval.go);
// liste ≤64 önekli ad, tam liste yazılır. Varsayılan kapalı = bayt aynı.
// v0.10.2494 — operatör kararı 2026-11-29: externalToolApproval dışındaki döngü
// ayarları varsayılan AÇIK, toolDescriptions v2 (chstore.DefaultCosreConversation;
// alan yok = varsayılan, yazılı false / "v1" kapalı).
// v0.10.2497 — `loopFirst` (off | admin | team | all, varsayılan all) +
// `loopFirstTeams` (loop-first audit dilim 3): döngü-önce tur kipinin kitlesi
// (chat_loop_first.go). Bilinmeyen değer 400; değişince ayrı audit satırı.
// v0.10.2497 — `loopPrompt` (v1 | v2, loop-first audit dilim 4): döngü-önce
// turun istem varyantı. Bilinmeyen değer 400; değişince ayrı audit satırı.
// v0.10.2501 — `skillMode` (off | server | model, varsayılan server;
// loop-first-spec Bölüm 1): döngü-önce turun skill kipi (chat_skill_mode.go).
// Bilinmeyen değer 400; değişince ayrı audit satırı.
// v0.10.2501 — `followUps` (varsayılan açık): döngü-önce cevabın sonraki adım
// çipleri (chat_next_steps.go). Değişince ayrı audit satırı.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
)

func init() {
	registerRoutesExtra("cosre-conversation", (*Server).registerCosreConversationRoutes)
}

// loopFirstAuditDetails — SAF: döngü-önce kitlesi değişiminin audit ayrıntısı
// (takım kimlikleri sayı olarak değil adlarıyla: kitlenin kendisi bu listedir).
func loopFirstAuditDetails(prev, saved chstore.CosreConversation) string {
	type side struct {
		LoopFirst      string   `json:"loopFirst"`
		LoopFirstTeams []string `json:"loopFirstTeams"`
	}
	mk := func(c chstore.CosreConversation) side {
		return side{LoopFirst: c.LoopFirst, LoopFirstTeams: append([]string{}, c.LoopFirstTeams...)}
	}
	b, _ := json.Marshal(map[string]side{"before": mk(prev), "after": mk(saved)})
	return string(b)
}

func (s *Server) registerCosreConversationRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/ai/cosre-conversation", s.getCosreConversation)
	mux.Handle("PUT /api/ai/cosre-conversation", auth.RequireRole(auth.RoleAdmin, http.HandlerFunc(s.putCosreConversation)))
}

// cosreConversationStore — depo dikişi (test sahte depo verir).
type cosreConversationStore interface {
	SaveCosreConversation(ctx context.Context, c chstore.CosreConversation) (chstore.CosreConversation, error)
}

var cosreConversationStoreOf = func(s *Server) cosreConversationStore {
	if s.store == nil {
		return nil
	}
	return s.store
}

func (s *Server) getCosreConversation(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, chstore.CurrentCosreConversation())
}

// cosreConversationPut — PUT gövdesi; nil alan = saklı değer korunur.
type cosreConversationPut struct {
	State                *bool     `json:"state"`
	Style                *bool     `json:"style"`
	Verification         *string   `json:"verification"`
	BannedPhrases        *[]string `json:"bannedPhrases"`          // v0.10.2338 — D
	Interaction          *string   `json:"interaction"`            // v0.10.2353 — I5
	Evidence             *string   `json:"evidence"`               // v0.10.2355 — S1
	StatusLine           *bool     `json:"statusLine"`             // v0.10.2473 — ara durum cümlesi
	TraceStyle           *string   `json:"traceExplainStyle"`      // v0.10.2480 — anlatim | bolumlu; v0.10.2511 — | zincir
	Flow                 *string   `json:"flow"`                   // v0.10.2491 — inline | block
	EvidenceRules        *bool     `json:"evidenceRules"`          // v0.10.2493 — C8 kanıt disiplini eki
	ToolDesc             *string   `json:"toolDescriptions"`       // v0.10.2493 — v1 | v2
	StuckHint            *bool     `json:"stuckHint"`              // v0.10.2493 — tıkanma ipucu (C4)
	StoredResults        *bool     `json:"storedResults"`          // v0.10.2493 — C5
	ParallelTools        *bool     `json:"parallelTools"`          // v0.10.2493 — C6 eşzamanlı salt-okur araçlar
	ToolFence            *bool     `json:"toolResultFence"`        // v0.10.2494 — C7 araç sonucu çiti
	ExtApproval          *bool     `json:"externalToolApproval"`   // v0.10.2494 — C7 dış araç onayı
	ExtReadOnly          *[]string `json:"externalReadOnlyTools"`  // v0.10.2494 — C7 salt-okur dış araç listesi
	ErrorSignalHint      *bool     `json:"errorSignalHint"`        // v0.10.2494 — K14 a
	ErrorSignalThreshold *float64  `json:"errorSignalThreshold"`   // v0.10.2494 — (0,1]
	ToolTransport        *string   `json:"toolTransport"`          // v0.10.2495 — v1 | v2 (loop-first dilim 1)
	LoopFirst            *string   `json:"loopFirst"`              // v0.10.2497 — off | admin | team | all (loop-first dilim 3)
	LoopFirstTeams       *[]string `json:"loopFirstTeams"`         // v0.10.2497 — `team` kitlesinin takım kimlikleri (tam liste)
	LoopPrompt           *string   `json:"loopPrompt"`             // v0.10.2497 — v1 | v2 (loop-first dilim 4)
	SkillMode            *string   `json:"skillMode"`              // v0.10.2501 — off | server | model (loop-first-spec Bölüm 1)
	FollowUps            *bool     `json:"followUps"`              // v0.10.2501 — sonraki adım çipleri (chat_next_steps.go)
	FastThinking         *bool     `json:"fastThinking"`           // v0.10.2499 — basit turda düşünme kapalı
	ArgFill              *string   `json:"argFill"`                // off | on — yuva çıkarma + kapsamdan doldurma (chat_slots.go)
	ToolRetry            *string   `json:"toolRetry"`              // v0.10.2533 — off | on, yeniden denenebilir hatada tek tekrar
	DeadlineSummary      *string   `json:"deadlineSummary"`        // v0.10.2533 — off | on, süre dolunca modelsiz kanıt özeti
	LinkCheck            *string   `json:"linkCheck"`              // v0.10.2533 — off | on — cevaptaki uygulama içi link denetimi (chat_answer_applinks.go)
	CodeOffer            *string   `json:"codeOffer"`              // v0.10.2540 — off | on — kod inceleme teklifi (chat_code_offer.go)
	DetailRoute          *string   `json:"detailRoute"`            // off | on — ayrıntılı soru ön kademeden döngüye (chat_detail_route.go)
	LoopFirstTraceFU     *string   `json:"loopFirstTraceFollowUp"` // v0.10.2600 — off | on: trace takibi döngü-önce (chat_trace_followup_lf.go)
	NegativeClaim        *string   `json:"negativeClaim"`          // v0.10.2535 — off | shadow | on — olumsuz iddia denetimi (chat_answer_negclaim.go)
	ToolExamples         *string   `json:"toolExamples"`           // off | shadow | on — araç dizisi örnekleri (chat_tool_examples.go)
}

// mergeCosreConversationPut — SAF: istek + mevcut → yeni blob; yalnız
// istekte gelen alanlar değişir, kapalı kümeli alanın bilinmeyen değeri hata.
func mergeCosreConversationPut(cur chstore.CosreConversation, in cosreConversationPut) (chstore.CosreConversation, error) {
	if in.State == nil && in.Style == nil && in.Verification == nil && in.BannedPhrases == nil && in.Interaction == nil && in.Evidence == nil && in.StatusLine == nil && in.TraceStyle == nil && in.Flow == nil && in.EvidenceRules == nil && in.ToolDesc == nil && in.StuckHint == nil && in.StoredResults == nil && in.ParallelTools == nil && in.ToolFence == nil && in.ExtApproval == nil && in.ExtReadOnly == nil && in.ErrorSignalHint == nil && in.ErrorSignalThreshold == nil && in.ToolTransport == nil && in.LoopFirst == nil && in.LoopFirstTeams == nil && in.LoopPrompt == nil && in.FastThinking == nil && in.SkillMode == nil && in.FollowUps == nil && in.ArgFill == nil && in.ToolRetry == nil && in.DeadlineSummary == nil && in.LinkCheck == nil && in.NegativeClaim == nil && in.CodeOffer == nil && in.DetailRoute == nil && in.LoopFirstTraceFU == nil && in.ToolExamples == nil {
		return cur, fmt.Errorf("state, style, verification, bannedPhrases, interaction, evidence, statusLine, traceExplainStyle, flow, evidenceRules, toolDescriptions, stuckHint, storedResults, parallelTools, toolResultFence, externalToolApproval, externalReadOnlyTools, errorSignalHint, errorSignalThreshold, toolTransport, loopFirst, loopFirstTeams, loopPrompt, fastThinking, skillMode, followUps, argFill, toolRetry, deadlineSummary, linkCheck, negativeClaim, codeOffer, detailRoute ya da toolExamples alanı zorunlu")
	}
	out := cur
	if in.State != nil {
		out.State = *in.State
	}
	if in.Style != nil {
		out.Style = *in.Style // v0.10.2331 — B dilimi bağlı (chat_answer_class.go); varsayılan açık
	}
	if in.StatusLine != nil {
		out.StatusLine = *in.StatusLine // v0.10.2473 — style'dan ayrı (chat_status_line.go); varsayılan açık
	}
	if in.Verification != nil {
		if !chstore.ValidCosreVerification(*in.Verification) {
			return cur, fmt.Errorf("verification: off | shadow | enforce")
		}
		out.Verification = *in.Verification
	}
	if in.BannedPhrases != nil {
		bp, err := chstore.NormalizeCosreBannedPhrases(*in.BannedPhrases)
		if err != nil {
			return cur, fmt.Errorf("bannedPhrases: %v", err)
		}
		out.BannedPhrases = bp
	}
	if in.Interaction != nil {
		if !chstore.ValidCosreInteraction(*in.Interaction) {
			return cur, fmt.Errorf("interaction: off | on")
		}
		out.Interaction = *in.Interaction
	}
	if in.Evidence != nil {
		if !chstore.ValidCosreEvidence(*in.Evidence) {
			return cur, fmt.Errorf("evidence: off | shadow | on")
		}
		out.Evidence = *in.Evidence
	}
	if in.TraceStyle != nil { // v0.10.2480
		if !chstore.ValidTraceExplainStyle(*in.TraceStyle) {
			return cur, fmt.Errorf("traceExplainStyle: zincir | anlatim | bolumlu")
		}
		out.TraceExplainStyle = *in.TraceStyle
	}
	if in.Flow != nil { // v0.10.2491
		if !chstore.ValidCosreFlow(*in.Flow) {
			return cur, fmt.Errorf("flow: inline | block")
		}
		out.Flow = *in.Flow
	}
	if in.EvidenceRules != nil { // v0.10.2493 — C8 (chat_evidence_rules.go); varsayılan kapalı
		out.EvidenceRules = *in.EvidenceRules
	}
	if in.ToolDesc != nil { // v0.10.2493
		if !chstore.ValidCosreToolDescriptions(*in.ToolDesc) {
			return cur, fmt.Errorf("toolDescriptions: v1 | v2")
		}
		out.ToolDescriptions = *in.ToolDesc
	}
	if in.StuckHint != nil {
		out.StuckHint = *in.StuckHint // v0.10.2493 — C4; varsayılan kapalı
	}
	if in.StoredResults != nil { // v0.10.2493
		out.StoredResults = *in.StoredResults
	}
	if in.ParallelTools != nil { // v0.10.2493
		out.ParallelTools = *in.ParallelTools
	}
	if in.ToolFence != nil { // v0.10.2494 — C7
		out.ToolResultFence = *in.ToolFence
	}
	if in.ExtApproval != nil { // v0.10.2494 — C7 (K5 a)
		out.ExternalToolApproval = *in.ExtApproval
	}
	if in.ExtReadOnly != nil {
		l, err := chstore.NormalizeExternalReadOnlyTools(*in.ExtReadOnly)
		if err != nil {
			return cur, fmt.Errorf("externalReadOnlyTools: %v", err)
		}
		out.ExternalReadOnlyTools = l
	}
	if in.ErrorSignalHint != nil { // v0.10.2494 — K14 a
		out.ErrorSignalHint = *in.ErrorSignalHint
	}
	if in.ErrorSignalThreshold != nil {
		if !chstore.ValidCosreErrorSignalThreshold(*in.ErrorSignalThreshold) {
			return cur, fmt.Errorf("errorSignalThreshold: 0 < eşik ≤ 1")
		}
		out.ErrorSignalThreshold = *in.ErrorSignalThreshold
	}
	if in.ToolTransport != nil { // v0.10.2495
		if !chstore.ValidCosreToolTransport(*in.ToolTransport) {
			return cur, fmt.Errorf("toolTransport: v1 | v2")
		}
		out.ToolTransport = *in.ToolTransport
	}
	if in.LoopFirst != nil { // v0.10.2497
		if !chstore.ValidCosreLoopFirst(*in.LoopFirst) {
			return cur, fmt.Errorf("loopFirst: off | admin | team | all")
		}
		out.LoopFirst = *in.LoopFirst
	}
	if in.LoopFirstTeams != nil {
		l, err := chstore.NormalizeLoopFirstTeams(*in.LoopFirstTeams)
		if err != nil {
			return cur, fmt.Errorf("loopFirstTeams: %v", err)
		}
		out.LoopFirstTeams = l
	}
	if in.LoopPrompt != nil { // v0.10.2497 — dilim 4
		if !chstore.ValidCosreLoopPrompt(*in.LoopPrompt) {
			return cur, fmt.Errorf("loopPrompt: v1 | v2")
		}
		out.LoopPrompt = *in.LoopPrompt
	}
	if in.FastThinking != nil { // v0.10.2499
		out.FastThinking = *in.FastThinking
	}
	if in.SkillMode != nil { // v0.10.2501
		if !chstore.ValidCosreSkillMode(*in.SkillMode) {
			return cur, fmt.Errorf("skillMode: off | server | model")
		}
		out.SkillMode = *in.SkillMode
	}
	if in.FollowUps != nil { // v0.10.2501
		out.FollowUps = *in.FollowUps
	}
	if in.ArgFill != nil {
		if !chstore.ValidCosreArgFill(*in.ArgFill) {
			return cur, fmt.Errorf("argFill: off | on")
		}
		out.ArgFill = *in.ArgFill
	}
	if in.ToolRetry != nil { // v0.10.2533 — dilim 5
		if !chstore.ValidCosreArgFill(*in.ToolRetry) {
			return cur, fmt.Errorf("toolRetry: off | on")
		}
		out.ToolRetry = *in.ToolRetry
	}
	if in.DeadlineSummary != nil { // v0.10.2533 — dilim 5
		if !chstore.ValidCosreArgFill(*in.DeadlineSummary) {
			return cur, fmt.Errorf("deadlineSummary: off | on")
		}
		out.DeadlineSummary = *in.DeadlineSummary
	}
	if in.LinkCheck != nil { // v0.10.2533
		if !chstore.ValidCosreLinkCheck(*in.LinkCheck) {
			return cur, fmt.Errorf("linkCheck: off | on")
		}
		out.LinkCheck = *in.LinkCheck
	}
	if in.CodeOffer != nil { // v0.10.2540
		if !chstore.ValidCosreCodeOffer(*in.CodeOffer) {
			return cur, fmt.Errorf("codeOffer: off | on")
		}
		out.CodeOffer = *in.CodeOffer
	}
	if in.DetailRoute != nil { // chat_detail_route.go
		if !chstore.ValidCosreArgFill(*in.DetailRoute) {
			return cur, fmt.Errorf("detailRoute: off | on")
		}
		out.DetailRoute = *in.DetailRoute
	}
	if in.LoopFirstTraceFU != nil { // v0.10.2600
		if !chstore.ValidCosreArgFill(*in.LoopFirstTraceFU) {
			return cur, fmt.Errorf("loopFirstTraceFollowUp: off | on")
		}
		out.LoopFirstTraceFU = *in.LoopFirstTraceFU
	}
	if in.NegativeClaim != nil { // v0.10.2535
		if !chstore.ValidCosreNegClaim(*in.NegativeClaim) {
			return cur, fmt.Errorf("negativeClaim: off | shadow | on")
		}
		out.NegativeClaim = *in.NegativeClaim
	}
	if in.ToolExamples != nil {
		if !chstore.ValidCosreToolExamples(*in.ToolExamples) {
			return cur, fmt.Errorf("toolExamples: off | shadow | on")
		}
		out.ToolExamples = *in.ToolExamples
	}
	return out, nil
}

func (s *Server) putCosreConversation(w http.ResponseWriter, r *http.Request) {
	st := cosreConversationStoreOf(s)
	if st == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "ayar deposu yok")
		return
	}
	var in cosreConversationPut
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10) // v0.10.2338 — 40 × 80 B ifade + JSON payı; v0.10.2494 — 64 × 128 B dış araç adı
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSONError(w, http.StatusBadRequest, "geçersiz JSON: "+err.Error())
		return
	}
	prev := chstore.CurrentCosreConversation()
	next, err := mergeCosreConversationPut(prev, in)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	next.UpdatedAt = time.Now().UTC()
	if c := auth.FromContext(r.Context()); c != nil {
		next.UpdatedBy = c.Email
		if next.UpdatedBy == "" {
			next.UpdatedBy = c.UserID
		}
	}
	saved, err := st.SaveCosreConversation(r.Context(), next)
	if err != nil {
		writeErr(w, err)
		return
	}
	chstore.SetCosreConversation(saved) // sahte depo testleri için de yayınla
	s.audit(r, "settings.cosre_conversation.update", "settings", chstore.CosreConversationKey,
		fmt.Sprintf(`{"before":{"state":%v,"style":%v,"verification":%q,"bannedPhrases":%d,"interaction":%q,"evidence":%q,"statusLine":%v,"traceExplainStyle":%q,"flow":%q,"evidenceRules":%v,"toolDescriptions":%q,"stuckHint":%v,"storedResults":%v,"parallelTools":%v,"toolResultFence":%v,"externalToolApproval":%v,"externalReadOnlyTools":%d,"errorSignalHint":%v,"errorSignalThreshold":%v},"after":{"state":%v,"style":%v,"verification":%q,"bannedPhrases":%d,"interaction":%q,"evidence":%q,"statusLine":%v,"traceExplainStyle":%q,"flow":%q,"evidenceRules":%v,"toolDescriptions":%q,"stuckHint":%v,"storedResults":%v,"parallelTools":%v,"toolResultFence":%v,"externalToolApproval":%v,"externalReadOnlyTools":%d,"errorSignalHint":%v,"errorSignalThreshold":%v}}`,
			prev.State, prev.Style, prev.Verification, len(prev.BannedPhrases), prev.Interaction, prev.Evidence, prev.StatusLine, prev.TraceExplainStyle, prev.Flow, prev.EvidenceRules, prev.ToolDescriptions, prev.StuckHint, prev.StoredResults, prev.ParallelTools, prev.ToolResultFence, prev.ExternalToolApproval, len(prev.ExternalReadOnlyTools), prev.ErrorSignalHint, prev.ErrorSignalThreshold,
			saved.State, saved.Style, saved.Verification, len(saved.BannedPhrases), saved.Interaction, saved.Evidence, saved.StatusLine, saved.TraceExplainStyle, saved.Flow, saved.EvidenceRules, saved.ToolDescriptions, saved.StuckHint, saved.StoredResults, saved.ParallelTools, saved.ToolResultFence, saved.ExternalToolApproval, len(saved.ExternalReadOnlyTools), saved.ErrorSignalHint, saved.ErrorSignalThreshold))
	if prev.ToolTransport != saved.ToolTransport { // v0.10.2495 — ayrı audit satırı (ortak satır değişmez)
		s.audit(r, "settings.cosre_conversation.update", "settings", chstore.CosreConversationKey,
			fmt.Sprintf(`{"before":{"toolTransport":%q},"after":{"toolTransport":%q}}`, prev.ToolTransport, saved.ToolTransport))
	}
	if prev.LoopFirst != saved.LoopFirst || !slices.Equal(prev.LoopFirstTeams, saved.LoopFirstTeams) { // v0.10.2497 — ayrı audit satırı (ortak satır değişmez)
		s.audit(r, "settings.cosre_conversation.update", "settings", chstore.CosreConversationKey, loopFirstAuditDetails(prev, saved))
	}
	if prev.LoopPrompt != saved.LoopPrompt { // v0.10.2497 — ayrı audit satırı (ortak satır değişmez)
		s.audit(r, "settings.cosre_conversation.update", "settings", chstore.CosreConversationKey,
			fmt.Sprintf(`{"before":{"loopPrompt":%q},"after":{"loopPrompt":%q}}`, prev.LoopPrompt, saved.LoopPrompt))
	}
	if prev.FastThinking != saved.FastThinking { // v0.10.2499 — ayrı audit satırı (ortak satır değişmez)
		s.audit(r, "settings.cosre_conversation.update", "settings", chstore.CosreConversationKey,
			fmt.Sprintf(`{"before":{"fastThinking":%v},"after":{"fastThinking":%v}}`, prev.FastThinking, saved.FastThinking))
	}
	if prev.SkillMode != saved.SkillMode { // v0.10.2501 — ayrı audit satırı (ortak satır değişmez)
		s.audit(r, "settings.cosre_conversation.update", "settings", chstore.CosreConversationKey,
			fmt.Sprintf(`{"before":{"skillMode":%q},"after":{"skillMode":%q}}`, prev.SkillMode, saved.SkillMode))
	}
	if prev.FollowUps != saved.FollowUps { // v0.10.2501 — ayrı audit satırı (ortak satır değişmez)
		s.audit(r, "settings.cosre_conversation.update", "settings", chstore.CosreConversationKey,
			fmt.Sprintf(`{"before":{"followUps":%v},"after":{"followUps":%v}}`, prev.FollowUps, saved.FollowUps))
	}
	if prev.ArgFill != saved.ArgFill { // ayrı audit satırı (ortak satır değişmez)
		s.audit(r, "settings.cosre_conversation.update", "settings", chstore.CosreConversationKey,
			fmt.Sprintf(`{"before":{"argFill":%q},"after":{"argFill":%q}}`, prev.ArgFill, saved.ArgFill))
	}
	if prev.ToolRetry != saved.ToolRetry || prev.DeadlineSummary != saved.DeadlineSummary { // v0.10.2533 — ayrı audit satırı (ortak satır değişmez)
		s.audit(r, "settings.cosre_conversation.update", "settings", chstore.CosreConversationKey,
			fmt.Sprintf(`{"before":{"toolRetry":%q,"deadlineSummary":%q},"after":{"toolRetry":%q,"deadlineSummary":%q}}`, prev.ToolRetry, prev.DeadlineSummary, saved.ToolRetry, saved.DeadlineSummary))
	}
	if prev.LinkCheck != saved.LinkCheck { // v0.10.2533 — ayrı audit satırı (ortak satır değişmez)
		s.audit(r, "settings.cosre_conversation.update", "settings", chstore.CosreConversationKey,
			fmt.Sprintf(`{"before":{"linkCheck":%q},"after":{"linkCheck":%q}}`, prev.LinkCheck, saved.LinkCheck))
	}
	if prev.CodeOffer != saved.CodeOffer { // v0.10.2540 — ayrı audit satırı (ortak satır değişmez)
		s.audit(r, "settings.cosre_conversation.update", "settings", chstore.CosreConversationKey,
			fmt.Sprintf(`{"before":{"codeOffer":%q},"after":{"codeOffer":%q}}`, prev.CodeOffer, saved.CodeOffer))
	}
	if prev.DetailRoute != saved.DetailRoute { // chat_detail_route.go — ayrı audit satırı (ortak satır değişmez)
		s.audit(r, "settings.cosre_conversation.update", "settings", chstore.CosreConversationKey,
			fmt.Sprintf(`{"before":{"detailRoute":%q},"after":{"detailRoute":%q}}`, prev.DetailRoute, saved.DetailRoute))
	}
	if prev.LoopFirstTraceFU != saved.LoopFirstTraceFU { // v0.10.2600 — ayrı audit satırı (ortak satır değişmez)
		s.audit(r, "settings.cosre_conversation.update", "settings", chstore.CosreConversationKey,
			fmt.Sprintf(`{"before":{"loopFirstTraceFollowUp":%q},"after":{"loopFirstTraceFollowUp":%q}}`, prev.LoopFirstTraceFU, saved.LoopFirstTraceFU))
	}
	if prev.NegativeClaim != saved.NegativeClaim { // v0.10.2535 — ayrı audit satırı (ortak satır değişmez)
		s.audit(r, "settings.cosre_conversation.update", "settings", chstore.CosreConversationKey,
			fmt.Sprintf(`{"before":{"negativeClaim":%q},"after":{"negativeClaim":%q}}`, prev.NegativeClaim, saved.NegativeClaim))
	}
	if prev.ToolExamples != saved.ToolExamples { // araç dizisi örnekleri — ayrı audit satırı (ortak satır değişmez)
		s.audit(r, "settings.cosre_conversation.update", "settings", chstore.CosreConversationKey,
			fmt.Sprintf(`{"before":{"toolExamples":%q},"after":{"toolExamples":%q}}`, prev.ToolExamples, saved.ToolExamples))
	}
	writeJSON(w, saved)
}
