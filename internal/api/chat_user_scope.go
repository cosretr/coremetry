package api

// chat_user_scope.go — CoSRE v2 araç seti dilim 2 (docs/cosre/tools-audit.md
// §3, §9, §10 G9/G10, Q1/Q2/Q7; operatör onayı 2026-10-30).
//
// YALNIZ v2 sohbeti (POST /api/cosre/v2/chat). İşaret istek ctx'inde
// (cosreV2Chat koyar); v1 ucu işaretsiz → bu dosyanın hiçbir dalı koşmaz,
// v1 akışı ve kataloğu bayt bayt aynı.
//
//  1. user_scope — kullanıcının KENDİ servisleri, alışveriş başına bir kez:
//     oturum kimliği → users.team → team_aliases → service_metadata
//     ownerTeam VEYA sreTeam (mcptools.TeamServiceNames — sohbet emsali, G9;
//     Inbox'ın AND süzgeci DEĞİL, DECISIONS 2026-10-30). Kapsam `services[]`
//     (+ `team`) argümanı olarak, aracın şeması alıyorsa ve model vermediyse
//     çağrıdan ÖNCE enjekte edilir (applyUserScope; applyScreenContext'in
//     yanındaki dikiş). Model açıkça servis/takım verdiyse onunki kalır.
//  2. Q1 — takım boş / takım servis sahibi değil / kimlik yok / okuma hatası:
//     kapsam SESSİZCE genişlemez. data-scope{unscoped:true, reason} her
//     alışverişte; model bu konuşmada henüz sormadıysa BİR KEZ "Hangi takım?"
//     diye sorar (prompts.go ChatUserScopeAskTeamAddendum), sorduysa bir daha
//     sormaz ve kapsamsız çalışır.
//  3. Q2 — kaçış: istekte @-kapsam ya da /-komut varsa bu alışveriş kapsamsız
//     (reason "escape"); system_settings `ai.userScope.enabled=false` globalde
//     kapatır (reason "disabled"; ai_user_scope_settings.go).
//  4. G10/Q7 — v2 model alt kümesi prepareStep planıyla (v2SubsetPlan):
//     mcptools.V2Hidden araçları modelin spec listesinden düşer,
//     explain_log_spike şemasından serbest `query` çıkar (çağrı argümanından da
//     — V2StripArgs). Registry ve dış MCP sunucusu aynen.

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// data-scope reason değerleri (uistream.ScopeReasons ile eşit; test pinler).
const (
	scopeReasonTeam       = "team"
	scopeReasonNoIdentity = "no_identity"
	scopeReasonNoTeam     = "no_team"
	scopeReasonNoServices = "no_services"
	scopeReasonDisabled   = "disabled"
	scopeReasonEscape     = "escape"
	scopeReasonError      = "error"
	// scopeReasonPattern ("pattern", v0.10.2471) chat_service_set.go'da:
	// kapsam bir servis adı kalıbının kümesi (kapsamlı, unscoped=false).
)

// chatScopeEventKind — v1 olay türü; yalnız v2 yazıcısına ulaşır (v1OnlySink düşürür).
const chatScopeEventKind = "scope"

// scopeEventMaxServices — data-scope'ta adıyla taşınan servis tavanı.
const scopeEventMaxServices = 20

// userScope — alışverişin kullanıcı kapsamı.
type userScope struct {
	Unscoped bool
	Reason   string
	Team     string
	Services []string // TeamServiceNames sırası (alfabetik), MaxTeamServices tavanlı
	Trimmed  int
	// Pattern — v0.10.2471: kapsam bir servis adı kalıbı ("harvester-*");
	// Reason = scopeReasonPattern, Team boş (chat_service_set.go).
	Pattern string
}

// event — data-scope yükü (SAF): {unscoped, reason, count, team?, services?, trimmed?}.
func (u userScope) event() map[string]any {
	out := map[string]any{"unscoped": u.Unscoped, "reason": u.Reason, "count": len(u.Services) + u.Trimmed}
	if u.Team != "" {
		out["team"] = u.Team
	}
	if u.Pattern != "" { // v0.10.2471 — rozet: "Kapsam: harvester-* · N servis"
		out["pattern"] = u.Pattern
	}
	if len(u.Services) > 0 {
		svcs := u.Services
		if len(svcs) > scopeEventMaxServices {
			svcs = svcs[:scopeEventMaxServices]
		}
		out["services"] = append([]string(nil), svcs...)
	}
	if u.Trimmed > 0 {
		out["trimmed"] = u.Trimmed
	}
	return out
}

// userScopeInput — çözümlemenin girdileri (okumalar çağıranda).
type userScopeInput struct {
	Enabled, Escape bool
	UserID          string
	Team            string
	LookupErr       error
	TeamServices    []string // TeamServiceNames(aliases, metadata, Team)
}

// resolveUserScopeCore — SAF karar tablosu (sıra önemli: anahtar → kaçış →
// kimlik → okuma hatası → takım → servis).
func resolveUserScopeCore(in userScopeInput) userScope {
	switch {
	case !in.Enabled:
		return userScope{Unscoped: true, Reason: scopeReasonDisabled}
	case in.Escape:
		return userScope{Unscoped: true, Reason: scopeReasonEscape}
	case in.UserID == "":
		return userScope{Unscoped: true, Reason: scopeReasonNoIdentity}
	case in.LookupErr != nil:
		return userScope{Unscoped: true, Reason: scopeReasonError}
	case strings.TrimSpace(in.Team) == "":
		return userScope{Unscoped: true, Reason: scopeReasonNoTeam}
	case len(in.TeamServices) == 0:
		return userScope{Unscoped: true, Reason: scopeReasonNoServices, Team: strings.TrimSpace(in.Team)}
	}
	svcs, trimmed := in.TeamServices, 0
	if len(svcs) > mcptools.MaxTeamServices {
		trimmed = len(svcs) - mcptools.MaxTeamServices
		svcs = svcs[:mcptools.MaxTeamServices]
	}
	return userScope{Reason: scopeReasonTeam, Team: strings.TrimSpace(in.Team), Services: append([]string(nil), svcs...), Trimmed: trimmed}
}

// requestScopeEscape — SAF: istek açık @-kapsam ya da /-komut taşıyor mu (Q2).
func requestScopeEscape(scope *chatScope, command string) bool {
	return chatScopeActive(scope, command)
}

// resolveUserScope — okumalar + karar. teamOverride (evalset fikstürü ya da v0.10.1725 "Takımını seç" kartının context.userTeam seçimi;
// chatEvalMode.UserTeam) doluysa users okunmaz.
func (s *Server) resolveUserScope(ctx context.Context, escape bool, teamOverride string) userScope {
	in := userScopeInput{Enabled: s.aiUserScopeEnabled(ctx), Escape: escape}
	if !in.Enabled || in.Escape {
		return resolveUserScopeCore(in)
	}
	if teamOverride != "" {
		in.UserID, in.Team = "evalset", teamOverride
	} else {
		s.readUserScopeTeam(ctx, &in, copilot.MetaFromContext(ctx).UserID)
	}
	s.readUserScopeServices(ctx, &in)
	return resolveUserScopeCore(in)
}

// readUserScopeTeam — kimlik → users.team okuması (v0.10.1855: /logs kapsamı
// da aynı okumayı kullanır — logs_scope.go). Boş kimlik / store yok → dokunmaz.
func (s *Server) readUserScopeTeam(ctx context.Context, in *userScopeInput, uid string) {
	if uid == "" || s.store == nil {
		return
	}
	u, err := s.store.GetUserByID(ctx, uid)
	switch {
	case err != nil:
		in.UserID, in.LookupErr = uid, err
	case u != nil: // nil = API token / silinmiş hesap → kimlik yok
		in.UserID, in.Team = uid, u.Team
	}
}

// userScopeServicesSeam — yalnız test: takım → sahip olunan servisler (nil = depo).
var userScopeServicesSeam func(team string) []string

// readUserScopeServices — takım → sahip olunan servisler (ownerTeam VEYA sreTeam).
func (s *Server) readUserScopeServices(ctx context.Context, in *userScopeInput) {
	if in.UserID == "" || in.LookupErr != nil || strings.TrimSpace(in.Team) == "" {
		return
	}
	if userScopeServicesSeam != nil { // v0.10.2550 — yalnız test (gerçek handler, depo yok)
		in.TeamServices = userScopeServicesSeam(strings.TrimSpace(in.Team))
		return
	}
	if s.store == nil {
		return
	}
	mds, err := s.store.ListServiceMetadata(ctx)
	if err != nil {
		in.LookupErr = err
		return
	}
	in.TeamServices = mcptools.TeamServiceNames(s.teamAliasesCtx(ctx), mds, strings.TrimSpace(in.Team))
}

// teamAlreadyAsked — SAF: konuşmada bir asistan turu takımı sordu mu (Q1 "bir kez").
func teamAlreadyAsked(msgs []copilot.ChatMessage) bool {
	for _, m := range msgs {
		if m.Role == "assistant" && strings.Contains(strings.ToLower(m.Text), copilot.ChatUserScopeAskMarker) {
			return true
		}
	}
	return false
}

// userScopeAddendum — SAF: kapsamın döngü eki (prompts.go accessor'larından).
// Kaçış ve kapalı anahtar ek ÜRETMEZ (operatörün açık seçimi / eski davranış).
func userScopeAddendum(u userScope, msgs []copilot.ChatMessage) string {
	switch {
	case !u.Unscoped && u.Reason == scopeReasonPattern: // v0.10.2471 — servis adı kalıbı kümesi
		return copilot.ChatServicePatternScopeAddendum(u.Pattern, len(u.Services)+u.Trimmed, u.Services)
	case !u.Unscoped:
		return copilot.ChatUserScopeAddendum(u.Team, len(u.Services)+u.Trimmed)
	case u.Reason == scopeReasonEscape || u.Reason == scopeReasonDisabled:
		return ""
	case teamAlreadyAsked(msgs):
		return copilot.ChatUserScopeUnscopedAddendum()
	}
	return copilot.ChatUserScopeAskTeamAddendum()
}

// ── v2 döngü işareti + planı ───────────────────────────────────────────

type cosreV2LoopKey struct{}
type v2LoopPlanKey struct{}

// withCosreV2Loop — istek v2 ucundan geldi (cosreV2Chat).
func withCosreV2Loop(ctx context.Context) context.Context {
	return context.WithValue(ctx, cosreV2LoopKey{}, true)
}

// cosreV2Marked — ctx v2 işaretli mi (v1: false).
func cosreV2Marked(ctx context.Context) bool {
	on, _ := ctx.Value(cosreV2LoopKey{}).(bool)
	return on
}

// v2LoopPlan — v2 döngüsünün alışveriş sabiti (kapsam + ek).
type v2LoopPlan struct {
	Scope    userScope
	Addendum string
	// Budget — araç seti dilim 4 (ai_loop_budget_settings.go): `ai.loopBudget`
	// ile daraltılmış alışveriş bütçesi. Sıfır değer = sabitler (eski yol).
	Budget loopBudget
	// Gate — v0.10.2355 (investigation-design S1): kapsam kararı
	// (chat_scope_decision.go); nil = değerlendirilmez (evidence off vb.).
	Gate *scopeGate
	// Evidence — v0.10.2360 (S3): kanıt adayları ve ekleme kararı
	// (chat_evidence_policy.go); nil = kanıt kapalı.
	Evidence *evidenceTurn
	// Investigate — v0.10.2361 (S4): bu turda kanıt paketi koştu; istem
	// bölümü (chat_investigate.go) yalnız o zaman eklenir.
	Investigate bool
	// Redirect — v0.10.2368 (I2, chat_step_redirect.go): yönlendirmenin araç
	// ailesi; ilk normal tur yalnız onu görür. "" = yok.
	Redirect string
	// LoopFirst — v0.10.2497 (loop-first audit dilim 3, chat_loop_first.go):
	// döngü-önce turun plan işareti; nil = kip kapalı (zincir bayt aynı).
	LoopFirst *loopFirstStep
	// FleetAsked — v0.10.2550 (chat_rank_tail.go): soru kapsamı açıkça bırakıyor
	// ("tüm servisler", "tüm filo", "filo geneli" — setClearPhrases); sıralama
	// aracı takım kapsamına çevrilmez.
	FleetAsked bool
	// MetricAsk — 2026-12-19 (qa5, service_health_brief.go): soru tek bir RED
	// ölçüsünü soruyor (singleMetricAsk); service_health genel görünümü kısa
	// (hüküm + RED + baseline) döner.
	MetricAsk bool
	// Periods — soruda iki gün dilimi varsa çözülmüş hâlleri (chat_two_periods.go).
	Periods []askedPeriod
	// NarrateOnly — hazır sorunun okuması bitti (chat_fixed_questions.go).
	NarrateOnly bool
	// Rules — sorunun şeklinden gelen kısa kurallar (chat_question_rules.go).
	Rules []copilot.QuestionRule
}

func withV2LoopPlan(ctx context.Context, p *v2LoopPlan) context.Context {
	if p.evidenceOf().on() {
		ctx = mcptools.WithEvidenceParts(ctx) // S3: araçlar kanıt ek alanlarını yazar
	}
	return context.WithValue(ctx, v2LoopPlanKey{}, p)
}

// v2LoopPlanFrom — döngü turunun v2 planı; v1'de nil.
func v2LoopPlanFrom(ctx context.Context) *v2LoopPlan {
	p, _ := ctx.Value(v2LoopPlanKey{}).(*v2LoopPlan)
	return p
}

// v2SubsetPlan — prepareStep adımı: v2 model alt kümesi + kapsam eki. v1 (V2 nil) aynen.
func v2SubsetPlan(in stepInput, p stepPlan) stepPlan {
	if in.V2 == nil {
		return p
	}
	sub := make([]copilot.ToolSpec, 0, len(in.Specs))
	for _, sp := range in.Specs {
		if mcptools.V2Hidden(sp.Name) {
			continue
		}
		sp.InputSchema = mcptools.V2NarrowSchema(sp.Name, sp.InputSchema)
		sub = append(sub, sp)
	}
	p.Specs = sub
	p.SystemAddendum += in.V2.Addendum + in.V2.investigateAddendum() + copilot.QuestionRules(in.V2.Rules) // v0.10.2361 — S4 araştırma bölümü
	return p
}

// v2Prepare — v2 zinciri: alt küme + ek önce, sonra tavan / yineleme ayarları.
var v2Prepare = prepareChain(v2SubsetPlan, loopFirstPlan, redirectFamilyPlan, narrateOnlyPlan, capTurnPlan, degenRetryPlan) // v0.10.2368 — I2 aile daraltması; v0.10.2497 — döngü-önce turun listesi (kapalıyken aynen)

// applyUserScope — SAF: v2 çağrı argümanı. (1) v2'de düşen argümanlar
// silinir; (2) kapsamlıysa ve şema `services` (dizi) alıyorsa ve model boş
// bıraktıysa kapsam servisleri, `team` alıyorsa ve boşsa takım konur.
// Model verdiyse modelinki kalır. applied = kapsam enjekte edildi mi.
func applyUserScope(tool string, args json.RawMessage, schema map[string]any, u userScope) (json.RawMessage, bool) {
	args, _ = mcptools.V2StripArgs(tool, args)
	if u.Unscoped || len(u.Services) == 0 || schema == nil {
		return args, false
	}
	props, _ := schema["properties"].(map[string]any)
	sp, hasSvcs := props["services"].(map[string]any)
	if !hasSvcs || sp["type"] != "array" {
		return args, false
	}
	m := map[string]any{}
	if len(strings.TrimSpace(string(args))) > 0 {
		if err := json.Unmarshal(args, &m); err != nil || m == nil {
			return args, false
		}
	}
	if list, _ := m["services"].([]any); len(list) > 0 {
		return args, false
	}
	if t := argStr(m, "team"); t != "" && !strings.EqualFold(t, u.Team) {
		return args, false // model başka bir takımı adlandırdı: araç o takımı çözer
	}
	m["services"] = u.Services
	if _, hasTeam := props["team"]; hasTeam && u.Team != "" && argStr(m, "team") == "" {
		m["team"] = u.Team
	}
	b, err := json.Marshal(m)
	if err != nil {
		return args, false
	}
	return b, true
}
