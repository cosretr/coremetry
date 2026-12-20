package api

// chat_loop_first.go — v0.10.2497 (docs/cosre/loop-first-audit.md Bölüm 3,
// dilim 3): döngü-önce TUR KİPİ.
//
// Yeni bir kademe değildir (kademe sırası pinli): serbest döngünün tur
// kipidir, emsali kod turu (chat_code_turn.go). Açıkken soru sözcük
// yönlendiricisine uğramadan araç döngüsüne iner ve katalog audit tablosunun
// 12 aracıdır (chat_loopfirst_tools.go).
//
// Ayar `cosre_conversation.loopFirst` = off | admin | team | all; v0.10.2497'den
// beri varsayılan all (chstore.DefaultCosreConversation). Kitle TEK işlevde çözülür (loopFirstInScope). Kip yalnız v2 yolunda ve
// konuşma durumu açıkken uygulanır. Derin kip, kod turu ve yapışkan kod
// konuşması, panel / çekmece takibi (trace takibi dahil), yapısal açıklama,
// onay devamı, çip ve yönlendirme alışverişleri bugünkü kataloğu ve
// davranışı korur. Değerlendirme koşusu isteğindeki "loopFirst": true kipi
// yalnız o koşunun konuşma turlarında zorlar. v0.10.2510 — tek turlu
// değerlendirme vakası da canlı ayarı okur (kullanıcının turu hangi yoldan
// giderse vaka da oradan); koşu isteğindeki "classicPath": true her vakayı
// klasik yola sabitler (chatEvalMode.ClassicPath).
//
// Döngü-önce turun ATLADIĞI kademeler: servis adı kalıbı, endpoint kartı (iki
// kapı), rota turu planı, operasyon "neden" anlatımı, genel sohbet devamı,
// guided, çekmece ve niyet sınıflandırıcısı. ÖNDE KALANLAR: tur sınırı,
// yapışkan kod, yönlendirme, yapısal açıklama, kapsam / eğik komut, hafıza,
// netleştirme cevabı, kaynak sorusu (iki kapı), kaynak keşfi, satır arama
// (doc-rows), wiki, operasyon ön-getirmesi ve RAG (operatör kararı 6 a:
// kaynak sorusu, wiki, RAG ve satır arama döngüden önce kalır).
//
// Modelsiz dört kalıp (audit Bölüm 3): (1) eğik komut ve @ kapsamı kapsam
// kademesinde aynen; "sayfayı aç" guided'ın içindeydi → loopFirstOpenPage aynı
// yönlendirici ve aynı cevap işleviyle koşar. (2) Protokol turları ve (3)
// yapısal açıklama kipten önce döner. (4) Mesajın tamamı yapıştırılan bir
// trace / span / istek kimliğiyse araç seçimi turu atlanır: explain_trace
// doğrudan koşar ve sonucu konuşmaya tohumlanır (runLoopFirstPastedID).
//
// Kapalıyken: karar sıfır değerdir, hiçbir okuma yapılmaz, katalog, istem,
// istek gövdesi ve istemci olayları bayt aynıdır.

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	agenttools "github.com/cilcenk/coremetry/internal/ai/agent/tools"
	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/copilot/styledialogs"
	"github.com/cilcenk/coremetry/internal/mcptools"
	"github.com/cilcenk/coremetry/internal/reqid"
)

// loopFirstRoute — turun etkileşim satırındaki rota adı: yüzey
// `cosre-turn:loop/loop_first` olur (audit S1 / S2 sorguları bu adla ayırır).
const loopFirstRoute = "loop_first"

// loopFirstTurn — isteğin döngü-önce kararı. Sıfır değer = kapalı.
type loopFirstTurn struct {
	On bool
	// Forced — değerlendirme koşusu zorladı (canlı ayar okunmadı).
	Forced bool
}

// loopFirstInScope — kitlenin TEK çözüm işlevi (SAF): ayar + takım listesi +
// çağıranın rolü ve takımı → kapsamda mı. userTeam yalnız `team` kitlesinde
// çağrılır (okuma tembel). all = herkes; admin = admin rolü; team = listedeki
// takımların üyeleri, boş liste = kimse; off ve bilinmeyen değer = kimse.
func loopFirstInScope(setting string, teams []string, role string, userTeam func() string) bool {
	switch setting {
	case chstore.CosreLoopFirstAll:
		return true
	case chstore.CosreLoopFirstAdmin:
		return role == auth.RoleAdmin
	case chstore.CosreLoopFirstTeam:
		if len(teams) == 0 || userTeam == nil {
			return false
		}
		t := strings.TrimSpace(userTeam())
		if t == "" {
			return false
		}
		for _, x := range teams {
			if strings.EqualFold(strings.TrimSpace(x), t) {
				return true
			}
		}
	}
	return false
}

// loopFirstInputs — kararın SAF girdileri.
type loopFirstInputs struct {
	Setting  string
	Teams    []string
	Forced   bool // değerlendirme koşusu "loopFirst": true (konuşma kipi)
	V2State  bool // v2 yolu + konuşma durumu açık
	Blocked  bool // bugünkü kataloğu koruyan tur türü
	Role     string
	UserTeam func() string
}

// decideLoopFirst — SAF: koşullar sırayla.
func decideLoopFirst(in loopFirstInputs) loopFirstTurn {
	switch {
	case !in.V2State, in.Blocked:
		return loopFirstTurn{}
	case in.Forced:
		return loopFirstTurn{On: true, Forced: true}
	}
	return loopFirstTurn{On: loopFirstInScope(in.Setting, in.Teams, in.Role, in.UserTeam)}
}

// chatLoopFirstTurn — isteğin kararı. blocked: Derin, kod turu, yapışkan kod,
// panel takibi, yapısal açıklama, onay / çip / yönlendirme devamı. Ayar off
// ve zorlama yokken hiçbir şey okunmaz.
func (s *Server) chatLoopFirstTurn(ctx context.Context, c *auth.Claims, evm *chatEvalMode, blocked bool) loopFirstTurn {
	cc := chstore.CurrentCosreConversation()
	forced := evm != nil && evm.Conversation != nil && evm.Conversation.LoopFirst
	if !forced && (cc.LoopFirst == chstore.CosreLoopFirstOff || cc.LoopFirst == "") {
		return loopFirstTurn{}
	}
	role, uid := "", ""
	if c != nil {
		role, uid = c.Role, c.UserID
	}
	return decideLoopFirst(loopFirstInputs{
		Setting: cc.LoopFirst, Teams: cc.LoopFirstTeams, Forced: forced,
		V2State: chatStateOn(ctx), Blocked: blocked || evm.loopFirstBlocked(), Role: role, // v0.10.2510 — tek turlu vaka da canlı ayarı okur
		UserTeam: func() string {
			if evm != nil && evm.UserTeam != "" { // v0.10.2510 — değerlendirme: vakanın fikstür takımı (kapsamın kaynağı)
				return evm.UserTeam
			}
			var in userScopeInput
			s.readUserScopeTeam(ctx, &in, uid)
			return in.Team
		},
	})
}

// promptV2 — v0.10.2497 (audit dilim 4): tur döngü-önce VE
// cosre_conversation.loopPrompt = v2. Kip kapalıyken ayar okunmaz.
func (lf loopFirstTurn) promptV2() bool {
	return lf.On && chstore.CurrentCosreConversation().LoopPrompt == chstore.CosreLoopPromptV2
}

// loopFirstStaticPrompt — SAF: döngü-önce isteminin STATİK kısmı: kural
// gövdesi + dört sabit örnek diyalog (mevcut örnek düzeneğinin başlığı ve
// birleştirmesi; styledialogs.LoopFirst dosya sırasıyla). Tavanı
// TestLoopFirstPromptBudget pinler (≤ 3.072 B, ≤ 10 kural).
func loopFirstStaticPrompt() string {
	return copilot.SystemPromptLoopFirst() + copilot.StyleExamplesBlock(styledialogs.LoopFirstTexts())
}

// loopFirstPromptV2 — SAF: turun istemi. Statik kısım ÖNDE ve bayt sabit
// (önek önbelleği; audit Bölüm 5 "değişken bloklar sona alınır"), değişken
// bloklar sonda: hitap, ekran / sayfa / sohbet bağlamı, operatör kuralları,
// ön-getirme ekleri, plan, kimlik satırı, konuşma durumu. v1 isteminin
// parçalarından bu varyanta GİRMEYENLER: döngü çekirdeği ve systemChat (yerini
// kural gövdesi aldı), alan adı kuralı ve bağlantı süzgeci cümleleri (kod
// zorluyor), kanıt disiplini eki ve çit eki (kural 2 ve 10), yönlendirme
// ipucu ve Problem türü ipucu (tablo dışı araç adı anarlar).
func loopFirstPromptV2(addressee string, variable ...string) string {
	p := loopFirstStaticPrompt()
	if addressee != "" {
		p += "\n\n" + addressee
	}
	return p + strings.Join(variable, "")
}

// loopFirstAddenda — operasyon ön-getirmesinin istem ekleri (Exceptions grubu,
// küme kıyası), v1 istemindeki sırayla; ön-getirme yoksa "".
func (p *opPrefetch) loopFirstAddenda() string {
	return p.exceptionsPromptTR() + p.clusterPromptTR()
}

// loopFirstSelfMetaLine — audit Bölüm 3: guided self_meta rotası ("sen hangi
// modelsin") döngü-önce turda araç değildir; cevabı sunucunun isteme yazdığı
// tek satırdır. Model adı yapılandırmadan okunur (guided cevabın okuması),
// koda yazılmaz ve dal seçmez. Kip kapalıyken ya da model yokken "".
func (s *Server) loopFirstSelfMetaLine(ctx context.Context, lf loopFirstTurn) string {
	if !lf.On || s.copilot == nil {
		return ""
	}
	model := s.copilot.ModelFor(ctx)
	if model == "" {
		return ""
	}
	return "\nKİMLİK (sunucu yazdı): Sen CoSRE'sin, Coremetry'nin içine gömülü SRE asistanı; bu kurulumda çalışan model: `" + model +
		"`. Kendin ya da modelin sorulursa yalnız bunu söyle, araç çağırma.\n"
}

// noteLoopFirst — turun kaydı: rota adı (yüzey) + loop_stop künyesi. Yeni
// tablo / sütun yok.
func (x *chatExchange) noteLoopFirst() {
	if x == nil {
		return
	}
	x.mu.Lock()
	x.route = loopFirstRoute
	x.loopShape.LoopFirst = true
	x.mu.Unlock()
}

// ── prepareStep: turun listesi ──────────────────────────────────────────

// loopFirstStep — v2 planındaki döngü-önce işareti (nil = kip kapalı).
type loopFirstStep struct {
	// External — dış MCP araç adları: kayıt dışıdır, daraltılmaz ve tavana sayılmaz.
	External map[string]bool
	// Skill — v0.10.2501 (chat_skill_mode.go): skill kipi etkin turun durumu;
	// nil = kip kapalı (12 araçlık liste, bayt aynı).
	Skill *skillTurn
}

// step — açık turda plan işareti; kapalıyken nil (zincir bayt aynı).
func (lf loopFirstTurn) step(external map[string]bool, sk *skillTurn) *loopFirstStep {
	if !lf.On {
		return nil
	}
	if sk != nil {
		sk.external = external
	}
	return &loopFirstStep{External: external, Skill: sk}
}

// loopFirstKeepOrder — tavan dolunca listede KALMA önceliği (ilk = en son
// düşen). Çekirdek ikili (resolve_entity, service_health) başta; bilgi
// araması sonda: wiki ve RAG kademeleri döngünün önünde aynı işi görür.
var loopFirstKeepOrder = []string{
	"resolve_entity", mcptools.LFServiceHealthName, mcptools.LFProblemsName, mcptools.FindTracesName,
	mcptools.SearchLogsV2Name, mcptools.ExplainTraceName, mcptools.LFTopErrorsName, mcptools.LFTeamOverviewName,
	mcptools.LFMetricChartName, mcptools.LFCompareWindowsName, mcptools.LFDependenciesName, "search_knowledge",
}

// loopFirstOffer — SAF: turun listesi. Tavan (12 araç, 12.288 B; audit
// "12 tavanı tur başınadır") yerli araçlar üzerinde tutulur: tablonun araçları
// ve yardımcılar (read_stored_result, onaylı araçlar). Yardımcı hep kalır ve
// YER DEĞİŞTİREREK girer: tavan aşılıyorsa tablonun araçlarından, kalma
// önceliğinin sonundan başlayarak ve konuşmada çağrılmamış olanlardan düşülür.
// Düşen araç alışverişin evreninde kalır: model adını yine de çağırırsa çağrı
// yürür ve tanımı sonraki turlarda geri gelir (narrowSpecs). Dış araçlar
// sayılmaz ve düşmez. Sıra girdinin sırasıdır; araç eklenmez.
func loopFirstOffer(specs []copilot.ToolSpec, conv []copilot.ChatMessage, external map[string]bool) []copilot.ToolSpec {
	called := map[string]bool{}
	for _, m := range conv {
		for _, tc := range m.ToolCalls {
			called[tc.Name] = true
		}
	}
	drop := map[string]bool{}
	native := func() []copilot.ToolSpec {
		out := make([]copilot.ToolSpec, 0, len(specs))
		for _, sp := range specs {
			if !external[sp.Name] && !drop[sp.Name] {
				out = append(out, sp)
			}
		}
		return out
	}
	for i := len(loopFirstKeepOrder) - 1; i >= 0; i-- {
		cur := native()
		if len(cur) <= mcptools.LoopFirstMaxTools && specCatalogSize(cur).Bytes() <= mcptools.LoopFirstMaxBytes {
			break
		}
		if n := loopFirstKeepOrder[i]; !called[n] {
			drop[n] = true
		}
	}
	if len(drop) == 0 {
		return specs
	}
	out := make([]copilot.ToolSpec, 0, len(specs))
	for _, sp := range specs {
		if !drop[sp.Name] {
			out = append(out, sp)
		}
	}
	return out
}

// loopFirstPlan — prepareStep adımı (v2SubsetPlan'dan hemen sonra): döngü-önce
// turun listesi. Kip kapalıyken plan aynen (bayt aynı).
func loopFirstPlan(in stepInput, p stepPlan) stepPlan {
	if in.V2 == nil || in.V2.LoopFirst == nil {
		return p
	}
	if sk := in.V2.LoopFirst.Skill; sk != nil {
		return sk.plan(in, p) // v0.10.2501 — skill kipi: 12 araç + odak skill'in uzman penceresi, 24 araç tavanı
	}
	src := p.Specs
	if src == nil {
		src = in.Specs
	}
	p.Specs = loopFirstOffer(src, in.Conv, in.V2.LoopFirst.External)
	return p
}

// ── kalıp 1: "sayfayı aç" ───────────────────────────────────────────────

// loopFirstOpenPage — guided atlanırken modelsiz kalan tek rota: "sayfayı aç".
// Aynı yönlendirici (routeGuidedIntentExt) ve aynı cevap işlevi
// (runGuidedRoute) koşar; sayfa sözcüğü yoksa katalog okunmaz. Öznesiz
// "sayfasını aç" konuşma durumundaki servisi devralır.
func (s *Server) loopFirstOpenPage(ctx context.Context, emit func(string, any), msgs []copilot.ChatMessage, ctxService string, req *chatRequest, anchorTo time.Time) (handled, ok bool) {
	q := strings.TrimSpace(lastUserText(msgs))
	norm := normalizeGuidedMsg(q)
	if q == "" || !hasOpenPageSignal(guidedTokens(norm)) {
		return false, false
	}
	route := routeGuidedIntentExt(q, s.guidedServiceNames(ctx), s.guidedEnvNames(ctx), s.guidedTeamNames(ctx), ctxService, s.oracleOpsEnabled(), nil)
	if route.Intent != guidedOpenPage {
		return false, false
	}
	if route.Service == "" && route.Page == "overview" {
		route.Service = ctxService
	}
	rangeS := guidedRangeS(q)
	if _, explicit := guidedRangeSExplicit(norm); !explicit && req.Context.RangeS > 0 {
		rangeS = snapRangeS(int64(req.Context.RangeS))
	}
	return s.runGuidedRoute(ctx, emit, route, rangeS, q, msgs, "", ctxService, "", "", anchorTo, chatLocationNamed(req.Context.Tz, req.Context.TzOffsetMin))
}

// ── kalıp 4: yapıştırılan kimlik ────────────────────────────────────────

// loopFirstPastedID — SAF: mesajın TAMAMI tek bir kimlik mi. 32 hex = trace,
// 16 hex = span; isRequestID yapılandırılmış istek kimliğini tanır.
func loopFirstPastedID(msg string, isRequestID func(string) bool) (lfIDKind, string, bool) {
	m := strings.TrimSpace(msg)
	if m == "" || strings.ContainsAny(m, " \t\r\n") {
		return "", "", false
	}
	low := strings.ToLower(m)
	switch {
	case isHex32(low):
		return lfIDTrace, low, true
	case isLowerHexLen(low, 16):
		return lfIDSpan, low, true
	case isRequestID != nil && isRequestID(m):
		return lfIDRequest, m, true
	}
	return "", "", false
}

// pastedIDRun — tohumlanan çağrının sonucu (runSuggestionIntent ikizi).
type pastedIDRun struct {
	ran               bool
	conv              []copilot.ChatMessage
	tools             []string
	executed, skipped int
	link              guidedAnswerLink
	hasLink           bool
}

// runLoopFirstPastedID — kalıp 4: araç seçimi turu yok, explain_trace
// doğrudan koşar ve çağrı + sonuç konuşmaya eklenir; cevabı döngünün ilk
// model çağrısı yazar. Kip kapalı, kimlik yok ya da araç bu turda sunulmuyor
// → ran=false (akış aynen).
func (s *Server) runLoopFirstPastedID(ctx context.Context, emit func(string, any), exec *agenttools.Executor, lf loopFirstTurn, offered bool, question string, conv []copilot.ChatMessage) pastedIDRun {
	if !lf.On || !offered {
		return pastedIDRun{}
	}
	kind, id, ok := loopFirstPastedID(question, func(m string) bool {
		if s.store == nil { // saat dilimi ayarı depodan okunur; depo yoksa istek kimliği çözülemez
			return false
		}
		_, isReq := reqid.Parse(m, reqid.Location(s.reqidTZSetting(ctx)))
		return isReq
	})
	if !ok {
		return pastedIDRun{}
	}
	args, _ := json.Marshal(map[string]string{string(kind): id})
	return s.runSeededLoopCall(ctx, emit, exec, mcptools.ExplainTraceName, "loop-first-pasted-id", args, conv, nil)
}

// runSeededLoopCall — sunucunun döngüden ÖNCE koştuğu tek araç çağrısı: adım
// çipi + kapsam kapısı + Executor + kanıt kaydı + konuşma çifti (modelin
// çağırmasıyla aynı defter). keep nil değilse ve başarılı sonucu reddederse
// (ör. okuma hatası metni) çip kalır ama çift konuşmaya, denetime ve künyeye
// GİRMEZ — model aracı kendisi çağırabilir.
func (s *Server) runSeededLoopCall(ctx context.Context, emit func(string, any), exec *agenttools.Executor, tool, callID string, args []byte, conv []copilot.ChatMessage, keep func(content string) bool) pastedIDRun {
	stepN := emitStepChipInput(emit, tool, string(args), "", args)
	out := pastedIDRun{ran: true}
	oc, gated := v2LoopPlanFrom(ctx).scopeCheck(tool, args)
	if !gated {
		oc = exec.Call(mcptools.WithEvidenceScale(ctx, toolEvidenceScale(v2LoopPlanFrom(ctx), s.evidenceScale(ctx))), tool, args)
	}
	content, isErr := oc.Content, oc.IsError
	kept := keep == nil || (oc.Executed && !isErr && keep(content))
	if oc.Executed {
		out.executed = 1
		preview, truncated := chatStepPreview(tool, content, isErr)
		emit("step-result", map[string]any{
			"i": stepN, "tool": tool, "ok": !isErr, "preview": preview, "truncated": truncated,
			"bytes": len(content), "durationMs": oc.Duration.Milliseconds(),
		})
		if !isErr && kept {
			out.tools = append(out.tools, tool)
			stateTurnFrom(ctx).noteTool(tool, args, content, false)
			if x := chatExchangeFrom(ctx); x != nil {
				x.verify.addTool(tool, args, content)
			}
			out.link, out.hasLink = toolResultDeepLink(tool, content)
		}
	} else {
		out.skipped = 1
		emit("step-result", skippedStepResult(stepN, tool, content, oc.Kind))
	}
	if lft := lfTurnFrom(ctx); lft != nil && oc.Executed && kept {
		lft.next.note(tool, isErr) // v0.10.2501 — sonraki adım çiplerinin tetikleyicisi (kapalıyken no-op)
	}
	lfTurnFrom(ctx).drainTo(emit, stateTurnFrom(ctx)) // trace kanıt kartı: model başka araç çağırmazsa döngü boşaltmaz
	if !kept {
		out.conv = conv
		return out
	}
	raw := content
	content, _ = clampToolResultForLoopScaled(v2LoopPlanFrom(ctx), content, s.evidenceScale(ctx))
	// Sunucunun önden koştuğu çağrı da modelin kendi çağrısı gibi saatleri
	// kullanıcının diliminde görür (copilot_chat.go döngü yolunun aynası;
	// QA 2026-12-20: hata mesajı ön okumasında model UTC saati yazdı).
	content = localizeToolResultForModel(ctx, raw, content, isErr)
	if oc.Executed && !isErr {
		chatExchangeFrom(ctx).noteToolModelView(stepN, content) // replay dilim 1 — satıra modelin gördüğü metin
	}
	out.conv = append(append([]copilot.ChatMessage(nil), conv...),
		copilot.ChatMessage{Role: "assistant", ToolCalls: []copilot.ToolCall{{ID: callID, Name: tool, Input: args}}},
		copilot.ChatMessage{Role: "user", ToolResults: []copilot.ToolResult{{CallID: callID, Name: tool, IsError: isErr, Content: content}}},
	)
	return out
}

// ── kaynak sorusu ve RAG: döngünün önünde kalan orta kademeler ──────────

// guidedShapedQuestion — SAF (v0.10.2506): soru guided yönlendiricisinde bir
// rotaya oturuyor mu. Modelsiz; loopFirstOpenPage ile aynı yönlendirici.
func guidedShapedQuestion(q string, services, envs, teams []string, ctxService string, oracleOps bool) bool {
	q = strings.TrimSpace(q)
	if q == "" {
		return false
	}
	return routeGuidedIntentExt(q, services, envs, teams, ctxService, oracleOps, nil).Intent != guidedNone
}

// loopFirstGuidedShaped — v0.10.2506 (operatör: "servis sağlığı nasıl" gibi
// hazır sorularda bile "telemetriden mi, wikiden mi" soruluyor). Klasik yolda
// kaynak sorusu yalnız guided'a OTURMAYAN soruda çıkar: guided önce koşar,
// oturan soruyu telemetriden cevaplar (chat_clarify.go chatSourceAskTier).
// Döngü-önce tur guided'ı atladığı için bu ön koşul kaybolmuştu; aynı
// yönlendirici burada yalnız sorulur (cevabı yine döngü verir).
func (s *Server) loopFirstGuidedShaped(ctx context.Context, msgs []copilot.ChatMessage, ctxService string) bool {
	return guidedShapedQuestion(lastUserText(msgs), s.guidedServiceNames(ctx), s.guidedEnvNames(ctx), s.guidedTeamNames(ctx), ctxService, s.oracleOpsEnabled())
}

// loopFirstFrontTiers — operatör kararı 6 (a): döngü-önce turda kaynak sorusu
// ve RAG döngüden ÖNCE kalır; aynı blokta duran çekmece ve niyet
// sınıflandırıcısı atlanır. Kademe adları bugünkü adlardır.
func (s *Server) loopFirstFrontTiers(ctx context.Context, emit func(string, any), cspan *chatSpan, req *chatRequest, tc wikiTierContext, cst *chatContextState) (context.Context, func(string, any), bool) {
	// v0.10.2510 — tek turlu değerlendirme vakası klasik yoldaki kapıların
	// aynısını görür: kaynak sorusu yok (cevaplanacak ikinci tur yok), döngü
	// sondası RAG'ı da atlar. nil (üretim) → ikisi de false, akış aynen.
	evm := chatEvalModeFrom(ctx)
	// v0.10.2506 — kaynak sorusunun ön koşulu geri geldi (loopFirstGuidedShaped).
	if !evm.singleTurn() && !s.loopFirstGuidedShaped(ctx, req.Messages, req.Context.Service) {
		sr := s.chatSourceAskTier(ctx, emit, req.Messages, tc, cst)
		if sr.handled {
			cspan.tierNamed(sr.tier, sr.ok)
			emit("done", map[string]bool{"ok": sr.ok})
			return ctx, emit, true
		}
		ctx, emit = sr.ctx, sr.emit
	}
	if evm.skipGuided() {
		return ctx, emit, false
	}
	handled, rok := s.ragChatAnswer(ctx, emit, req.Messages, req.Context.Service, cst.telemetryTurn(req.Messages))
	if !handled {
		return ctx, emit, false
	}
	if sourceAsked(ctx) { // gevşek satır eşleşmesi kaynak sorusuyla bitti
		cspan.tier("clarify", rok)
	} else {
		cspan.tier("rag", rok)
	}
	emit("done", map[string]bool{"ok": rok})
	return ctx, emit, true
}
