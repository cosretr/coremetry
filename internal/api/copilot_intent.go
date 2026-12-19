package api

// copilot_intent.go — v0.10.172 (operatör: "serbest sorular da sorulursa
// işe yarar mı?" → spec onayı; "RAG'a gitmesine gerek yok").
//
// Kademe 3.5: deterministik router (copilot_guided.go, kademe 1), çekmece
// bağlamı ve RAG eşleşmeyen serbest soruyu küçük model TEK katı-JSON
// çağrısıyla mevcut kılavuz niyetlerinden birine + slotlara (servis/env/
// pencere/kimlik) eşler; eşlerse cevap AYNI prefetch→anlatım yolundan
// (runGuidedRoute) gelir. Yerel 2B-sınıfı modelin iyi yaptığı tek şey
// (kısa yapılandırılmış çıktı) kullanılır, kötü yaptığı (çok turlu araç
// seçimi — "schema soup", copilot_guided.go başlığı) devreden çıkar.
//
// Güvenlik sınırları — model slot UYDURAMAZ:
//   - niyet beyaz listesi (intentAllowed): router'ın çözüm gerektiren
//     şekilleri (family/team/request_id) dışarıda,
//   - servis/env adı CANLI listeye doğrulanır (örneklenmiş alt-küme değil,
//     guidedServiceNames = ListServiceNames 2000); adlandırılmış ama
//     eşleşmeyen servis → none (yanlış kapsamda cevap vermektense sus),
//   - trace/span kimliği hex kontrolü, pencere snapRangeS basamağına,
//   - sınıflandırıcı hatası sessizce düşer (sonraki basamak), asla cevabı
//     kesmez.
// none → ayara göre (copilot.IntentClassifyMode): on_loop (v0.10.2472
// varsayılanı) = serbest tool döngüsü, saf genel bilgi araçsız; on_no_loop = tool'suz
// TEK anlatım çağrısıyla genel bilgi cevabı, başında "telemetriyle
// eşleşmedi" notu, altında öneri çipleri (v0.10.194; v0.10.2472'ye kadar
// varsayılan), on = serbest tool döngüsü (frontier). Saf çekirdekler
// parseIntentJSON + intentGeneralAnswer, copilot_intent_test.go'da
// tablo-testli; basamak sırası kaynak kapısıyla.

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/ai/aisurface"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
)

// intentAllowed — sınıflandırıcının üretebileceği niyetler (prompts.go
// systemIntentClassify listesiyle birebir).
var intentAllowed = map[string]guidedIntent{
	"problems": guidedProblems, "service_health": guidedServiceHealth, "root_cause": guidedRootCause,
	"slow_traces": guidedSlowTraces, "deploy_impact": guidedDeployImpact, "log_errors": guidedLogErrors,
	"pod_health": guidedPodHealth, "db_health": guidedDBHealth, "messaging_health": guidedMessagingHealth,
	"shift_summary": guidedShiftSummary, "my_services": guidedMyServices, "my_problems": guidedMyProblems,
	"my_exceptions": guidedMyExceptions, "self_meta": guidedSelfMeta, "trace_by_id": guidedTraceByID,
	"span_by_id": guidedSpanByID,
	// v0.10.429 (D1) — adı geçen takımın servisleri; `team` slotu canlı
	// takım kataloğuyla doğrulanır (uydurma takım → none).
	"team_services": guidedTeamServices,
	// v0.10.433 (D5) — alan süzgeçli log araması; logField/logValue slotları.
	"log_field": guidedLogField,
	// v0.10.436 (D2b) — içinde parça geçen trace'ler; searchText slotu.
	"trace_search": guidedTraceSearch,
	// v0.10.463 (D1) — servisi adıyla bul / servis listesi (find_entity.go).
	"find_entity": guidedFindEntity,
	// v0.10.809 — ürün yol tarifi ("nasıl bakarım / nereden görürüm"); LLM'siz
	// deterministik cevap (copilot_howto.go), tek tık bağlantı, otomatik geçiş yok.
	"how_to": guidedHowTo,
	// v0.10.819 — konu dışı (copilot_offtopic.go): deterministik kibar sınır +
	// yol tarifi; sunucu vetosu (servis/ortam/takım adı, kimlik, telemetri
	// sözcüğü) none'a düşürür. Slotlar okunmaz.
	"off_topic": guidedOffTopic,
	// v0.10.470 (F2-3) — namespace'teki servisler / namespace listesi; `namespace` slotu.
	"namespace_services": guidedNamespaceServices,
	// v0.10.1337 — servis raporu (operasyonlar + teknik hatalar + trace/log
	// kanıtı; copilot_service_report.go). Servis şart (intentNeedsService).
	"service_report": guidedServiceReport,
	// v0.10.1442 (R3) — hedefli kaynak sorusu (CPU/bellek/restart/JVM). Servis
	// slotu canlı katalogla; servissiz → bağlam servisi ya da "hangi servis?".
	// Pod/workload hedefi dar ön-sınıflandırıcıda (chat_resource_classify.go).
	"resource_investigation": guidedResourceInvestigation,
	// v0.10.2048 — servis sağlık kontrolü (copilot_service_healthcheck.go): LLM'siz
	// kural tabanlı kontrol listesi; yalnız açık "sağlık kontrolü / healthcheck /
	// runbook çalıştır" isteği (service_health'in "sağlıklı mı" soruları değişmez).
	"service_healthcheck": guidedServiceHealthcheck,
}

// intentNeedsService — servissiz anlamsız şekiller: model servis vermediyse
// ve ekranda bağlam servisi yoksa none. pod_health DIŞARIDA: servissiz hâli
// filo-geneli sıralama (copilot_guided.go, bilinçli).
var intentNeedsService = map[guidedIntent]bool{guidedServiceHealth: true, guidedRootCause: true, guidedServiceReport: true,
	guidedResourceInvestigation: true, // v0.10.1442 — hedefsiz kaynak incelemesi yok
	guidedServiceHealthcheck:    true} // v0.10.2048 — kontrol tek servisin

func intentClassifySchema() map[string]any {
	names := make([]string, 0, len(intentAllowed)+1)
	for k := range intentAllowed {
		names = append(names, k)
	}
	sort.Strings(names)
	names = append(names, "none")
	return objSchema(map[string]any{
		"intent":  map[string]any{"type": "string", "enum": names},
		"service": strProp(), "env": strProp(), "rangeS": numProp(),
		"traceId": strProp(), "spanId": strProp(),
		"team":     strProp(),                        // v0.10.429 (D1)
		"logField": strProp(), "logValue": strProp(), // v0.10.433 (D5)
		"searchText": strProp(), // v0.10.436 (D2b)
		"namespace":  strProp(), // v0.10.470 (F2-3)
		// v0.10.2480 (H) — karmaşıklık kademesi + alt sorular; düz metin
		// (enum değil): okuma hoşgörülü (parseIntentComplexity), katı şemaya bağlı değil.
		"complexity":   strProp(),
		"subQuestions": strArrayProp(),
	})
}

type intentJSON struct {
	Intent  string  `json:"intent"`
	Service string  `json:"service"`
	Env     string  `json:"env"`
	RangeS  float64 `json:"rangeS"`
	TraceID string  `json:"traceId"`
	SpanID  string  `json:"spanId"`
	Team    string  `json:"team"` // v0.10.429 (D1)
	// v0.10.433 (D5)
	LogField string `json:"logField"`
	LogValue string `json:"logValue"`
	// v0.10.436 (D2b)
	SearchText string `json:"searchText"`
	Namespace  string `json:"namespace"` // v0.10.470 (F2-3)
}

var (
	intentHex32 = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)
	intentHex16 = regexp.MustCompile(`^[0-9a-fA-F]{16}$`)
)

// stripJSONFence — ```json … ``` çitini ve önsöz/sonsözü soyar: ilk '{'…son '}'.
func stripJSONFence(raw string) string {
	i, j := strings.Index(raw, "{"), strings.LastIndex(raw, "}")
	if i < 0 || j <= i {
		return ""
	}
	return raw[i : j+1]
}

// matchLiveName — tam eş > harfe duyarsız eş > TEK benzersiz ÖNEK eşi
// (extractServiceEntity ile aynı kural: ≥3 karakter, sınır '-', '_', '.' —
// "check" "checkout-service"yi alamaz, "payment" → "payment-service" yalnız
// tek aday varsa). Yoksa "". Alt-dize eşi YOK (inceleme #1: "e" bir servisi
// yakalıyordu; env'de "p" → prod yanlış kapsam).
func matchLiveName(v string, live []string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	for _, n := range live {
		if n == v {
			return n
		}
	}
	lv := strings.ToLower(v)
	for _, n := range live {
		if strings.ToLower(n) == lv {
			return n
		}
	}
	if len(lv) < 3 {
		return ""
	}
	found := ""
	for _, n := range live {
		ls := strings.ToLower(n)
		if !strings.HasPrefix(ls, lv) {
			continue
		}
		if len(ls) > len(lv) && ls[len(lv)] != '-' && ls[len(lv)] != '_' && ls[len(lv)] != '.' {
			continue
		}
		if found != "" {
			return "" // belirsiz
		}
		found = n
	}
	return found
}

// parseIntentJSON — SAF: model çıktısı → rota + pencere (0 = belirtilmedi).
// ok=false ⇒ none. Eşleşmeyen env → none. v0.10.429 (D1): eşleşmeyen /
// belirsiz servis adı artık none DEĞİL — canlı katalogdan yakın adlar
// (nearNames) bulunursa guidedAskService rotası ("hangisini kastettin?");
// hiç yakın ad yoksa none (uydurma ad). Servis gerektiren niyet servissiz
// ve bağlamsızsa da sorar (adayları bundle doldurur).
func parseIntentJSON(raw string, services, envs, teams []string, ctxService string) (guidedRoute, int64, bool) {
	return parseIntentJSONWith(raw, services, envs, teams, ctxService, nil)
}

// parseIntentJSONWith — parseIntentJSON + bağımlılık kataloğu (depNames;
// chat_dep_target.go): db_health / messaging_health'te servis slotu canlı
// servis değilse önce o niyetin varlık kataloğuna (DB adı / messaging
// destination) bakılır; eşleşen ad rotanın DepTarget'ı olur, "hangi servis?"
// sorulmaz. depNames nil ⇒ eski davranış.
func parseIntentJSONWith(raw string, services, envs, teams []string, ctxService string, depNames func(guidedIntent) []string) (guidedRoute, int64, bool) {
	var in intentJSON
	if err := json.Unmarshal([]byte(stripJSONFence(raw)), &in); err != nil {
		return guidedRoute{}, 0, false
	}
	intent, ok := intentAllowed[strings.ToLower(strings.TrimSpace(in.Intent))]
	if !ok {
		return guidedRoute{}, 0, false
	}
	route := guidedRoute{Intent: intent}
	if intent == guidedOffTopic { // v0.10.819 — slot yok; servis adı çelişkisini veto (copilotChatIntent) çözer
		return route, 0, true
	}
	// v0.10.443 — slotlar ÖNCE: "hangisini kastettin?" rotası parçayı/alanı
	// taşımalı, yoksa çip boş sorguyla dönüp serbest döngüye düşüyordu.
	if intent == guidedTraceSearch { // v0.10.436 (D2b) — parça boş olamaz
		st := strings.TrimSpace(in.SearchText)
		if st == "" || len(st) > 256 {
			return guidedRoute{}, 0, false
		}
		route.SearchText, route.SearchSQL = st, sqlLikeRe.MatchString(st)
	}
	if intent == guidedLogField { // v0.10.433 (D5) — alan adı şekil kapısı, değer boş olamaz
		f, v := strings.TrimSpace(in.LogField), strings.TrimSpace(in.LogValue)
		if !logFieldNameOK(f) || v == "" || len(v) > 256 {
			return guidedRoute{}, 0, false
		}
		route.LogField, route.LogValue, route.LogContains = f, v, true
	}
	ask := func(opts []string) guidedRoute {
		return guidedRoute{Intent: guidedAskService, AskIntent: intent, ServiceOptions: opts,
			SearchText: route.SearchText, SearchSQL: route.SearchSQL, LogField: route.LogField, LogValue: route.LogValue, LogContains: route.LogContains}
	}
	// v0.10.463 (D1) — find_entity: servis slotu boşsa liste; tam/tek yakın ad
	// kart; 2+ yakın ad aday çipleri (deterministik, guidedAskService DEĞİL);
	// hiç yakın ad yoksa uydurma → none.
	if intent == guidedNamespaceServices { // v0.10.470 (F2-3) — çözüm handler'da (katalog)
		if ns := strings.TrimSpace(in.Namespace); ns != "" {
			return guidedRoute{Intent: guidedNamespaceServices, FindQuery: ns}, 0, true
		}
		return guidedRoute{Intent: guidedNamespaceServices, FindList: true}, 0, true
	}
	if intent == guidedFindEntity {
		sv := strings.TrimSpace(in.Service)
		if sv == "" {
			return guidedRoute{Intent: guidedFindEntity, FindList: true}, 0, true
		}
		if m := matchLiveName(sv, services); m != "" {
			return guidedRoute{Intent: guidedFindEntity, Service: m}, 0, true
		}
		switch opts := nearNames(sv, services, guidedServiceAskMax); len(opts) {
		case 0:
			return guidedRoute{}, 0, false
		case 1:
			return guidedRoute{Intent: guidedFindEntity, Service: opts[0]}, 0, true
		default:
			return guidedRoute{Intent: guidedFindEntity, ServiceOptions: opts, AskIntent: guidedFindEntity, FindQuery: sv}, 0, true
		}
	}
	if strings.TrimSpace(in.Service) != "" {
		// Bağımlılık kataloğunun TAM eşi, servisin yalnız ÖNEK eşinden önce gelir
		// ("ledger" DB'si "ledger-service"e kaymasın); tam servis adı yine kazanır.
		if !exactLiveName(in.Service, services) {
			route.DepTarget = depTargetFor(intent, in.Service, depNames) // servis değil, DB / destination varlığı
		}
		if route.DepTarget == "" {
			route.Service = matchLiveName(in.Service, services)
		}
		if route.Service == "" && route.DepTarget == "" {
			if opts := nearNames(in.Service, services, guidedServiceAskMax); len(opts) > 0 {
				r := ask(opts)
				r.AskQuery = strings.TrimSpace(in.Service) // ad katalogda yok: soru bunu söyler
				return r, 0, true
			}
			return guidedRoute{}, 0, false // katalogda yakın ad bile yok: uydurulmuş
		}
	}
	if route.Service == "" && intentNeedsService[intent] {
		if ctxService == "" {
			return ask(nil), 0, true
		}
		route.Service = ctxService
	}
	if intent == guidedTeamServices {
		team := matchLiveTeam(in.Team, teams)
		if team == "" {
			return guidedRoute{}, 0, false // takım kataloğunda yok: uydurma
		}
		route.Team = team
	}
	if strings.TrimSpace(in.Env) != "" {
		if route.Env = matchLiveName(in.Env, envs); route.Env == "" {
			route.Env = resolveEnvShortName(in.Env, envs) // v0.10.1380 — "eu-a" → tek canlı "prod-eu-a"
		}
		if route.Env == "" {
			return guidedRoute{}, 0, false
		}
	}
	switch intent {
	case guidedTraceByID:
		id := strings.TrimSpace(in.TraceID)
		if !intentHex32.MatchString(id) {
			return guidedRoute{}, 0, false
		}
		route.TraceID = strings.ToLower(id)
	case guidedSpanByID:
		id := strings.TrimSpace(in.SpanID)
		if !intentHex16.MatchString(id) {
			return guidedRoute{}, 0, false
		}
		route.SpanID = strings.ToLower(id)
	}
	var rangeS int64
	if in.RangeS > 0 && in.RangeS < 1e9 {
		rangeS = snapRangeS(int64(in.RangeS))
	}
	return route, rangeS, true
}

func intentSummary(route guidedRoute, rangeS int64, matched bool) string {
	if !matched {
		return "niyet: none — kılavuz şekline oturmadı"
	}
	parts := []string{"niyet: " + string(route.Intent)}
	if route.Service != "" {
		parts = append(parts, "servis: "+route.Service)
	}
	if route.Env != "" {
		parts = append(parts, "env: "+route.Env)
	}
	if rangeS > 0 {
		parts = append(parts, fmt.Sprintf("pencere: %ds", rangeS))
	}
	if route.TraceID != "" {
		parts = append(parts, "trace: "+route.TraceID)
	}
	if route.SpanID != "" {
		parts = append(parts, "span: "+route.SpanID)
	}
	if route.LogField != "" {
		parts = append(parts, fmt.Sprintf("alan: %s=%q", route.LogField, route.LogValue))
	}
	return strings.Join(parts, " · ")
}

// intentNoneSuggestions — "şöyle sorabilirsin" çipleri: ekranda servis varsa
// servis kapsamlı, yoksa küresel (guidedSuggestions'ın mevcut listeleri).
func intentNoneSuggestions(ctxService string) []string {
	if ctxService != "" {
		return guidedSuggestions(guidedRoute{Intent: guidedServiceHealth, Service: ctxService})
	}
	return guidedSuggestions(guidedRoute{Intent: guidedProblems})
}

// intentClassifyTimeout — istemci zaman aşımının çeyreği, [5 s, 25 s]:
// soğuk yerel model (AI sekmesi kopyası: "büyük modeli soğuk yükleyen yerel
// LLM") 25 s'yi aşabilir; aşınca basamak düşer ve on_no_loop'ta kaçınmak
// istediği serbest döngü koşar — operatör süreyi büyüttüyse burası da büyür (#14).
func intentClassifyTimeout(client time.Duration) time.Duration {
	t := client / 4
	if t > 25*time.Second {
		t = 25 * time.Second
	}
	if t < 5*time.Second {
		t = 5 * time.Second
	}
	return t
}

// intentStepArgs — adım çipinin args'ı küçük JSON (öteki çiplerle aynı biçim;
// 1500 karakterlik düz soru `intent_classify(…)` olarak basılıyordu, #11).
func intentStepArgs(q string) string {
	r := []rune(q)
	if len(r) > 120 {
		q = string(r[:120]) + "…"
	}
	b, _ := json.Marshal(map[string]string{"q": q})
	return string(b)
}

// systemPromptIntentText — test köprüsü (prompt metni copilot paketinde).
func systemPromptIntentText() string { return copilot.SystemPromptIntentClassify() }

const intentNoneAnswerTR = "Bu soruyu telemetriyle eşleyemedim — kılavuz soru şekillerinden hiçbirine oturmadı. Şu biçimlerde sorabilirsin:"

// intentGeneralNoteTR — v0.10.194: genel cevabın ÜSTÜNE sunucunun koyduğu not.
// Operatör direktifi "ama söylesin": cevabın telemetriden gelmediği modele
// bırakılmaz, sunucu yazar. Kapanışta "şöyle de sorabilirsin" — çipler altında.
const intentGeneralNoteTR = "_Bu soru telemetriyle eşleşmedi — genel bilgiyle cevaplıyorum; aşağıdakiler senin sisteminin verisine dayanmaz._"

// intentGeneralAnswer — SAF: model çıktısı → ekrana giden metin. Boş çıktı
// (model sustu) eski deterministik reddi döndürür ki operatör hiç değilse
// çipleri görsün; general=false ⇒ exchangeId yazılmaz (oylanacak model
// metni yok, #3 ile aynı gerekçe).
func intentGeneralAnswer(raw string) (text string, general bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return intentNoneAnswerTR, false
	}
	return intentGeneralNoteTR + "\n\n" + raw, true
}

// copilotChatIntent — kademe 3.5 (bkz. dosya başlığı). handled=false ⇒
// sonraki basamak (serbest döngü) sürer.
// tzOffsetMin/tzName (v0.10.758) — sohbet bağlamının dilimi; guided kanıt saatleri için.
func (s *Server) copilotChatIntent(ctx context.Context, emit func(string, any), msgs []copilot.ChatMessage, ctxService, ctxOperation, explain string, ctxRangeS int64, ctxEnv string, anchorTo time.Time, tzOffsetMin int, tzName string) (handled, ok bool) {
	mode := s.copilot.IntentClassifyMode()
	if mode == copilot.IntentOff || !s.copilot.Active() {
		return false, false
	}
	question := strings.TrimSpace(lastUserText(msgs))
	if question == "" {
		return false, false
	}
	// Katalog okunamadıysa (CH anlık hatası) basamak ATLANIR: parseIntentJSON
	// adlandırılmış her servisi reddeder ve on_no_loop'ta operatör bir CH
	// hıçkırığı yüzünden "eşleyemedim" alırdı (inceleme #4); deterministik
	// router gibi zarifçe bir sonraki basamağa düşer.
	svcNames := s.guidedServiceNames(ctx)
	if len(svcNames) == 0 {
		return false, false
	}
	// v0.10.1442 (R3) — kaynak ismi taşıyan soruda önce dar kaynak
	// sınıflandırıcısı (chat_resource_classify.go): güven ≥0.6 + canlı hedef
	// doğrulaması geçerse rota oradan; aksi hâlde aşağıdaki yol AYNEN koşar.
	if rroute, rrange, ok := s.resourceClassifyFallback(ctx, emit, question, ctxService, svcNames, anchorTo); ok {
		return s.intentDispatch(ctx, emit, rroute, rrange, question, msgs, explain, ctxService, ctxOperation, ctxRangeS, ctxEnv, anchorTo, tzOffsetMin, tzName)
	}
	// Sınıflandırıcıya kırpık KOPYA; anlatıma (runGuidedRoute) tam metin (#13).
	q := question
	if r := []rune(q); len(r) > 1500 {
		q = string(r[:1500])
	}
	const tool = "intent_classify"
	i := emitStepChipOrigin(emit, tool, intentStepArgs(q), "intent")
	t0 := time.Now()
	// Sınıflandırma çağrısı KÖK exchange'i taşımaz: aynı exchange_id altında
	// ikinci ai_calls satırı geri bildirim/KB adayı JOIN'lerini ikiye
	// katlıyordu (inceleme #2); satır yine yazılır (surface chat-intent),
	// oylanamaz. v0.10.1153 — çocuk kimlik ("kök:chat-intent"): tam eşitlik
	// JOIN'ine girmez ama /ai etkileşiminin altında gruplanır.
	m := copilot.MetaFromContext(ctx)
	m.ExchangeID = aisurface.ChildExchangeID(m.ExchangeID, aisurface.ChatIntent)
	cctx, cancel := context.WithTimeout(copilot.WithMeta(ctx, m), intentClassifyTimeout(s.copilot.ClientTimeout()))
	cq := q
	if chatStateOn(ctx) { // v0.10.2324 — sınıflandırıcı konuşma durumunu görür (D5 notu; chat_state.go)
		if st := chatContextFromCtx(ctx); st != nil {
			cq += chatStateIntentLine(st.ctx, chatLoc(ctx))
		}
	}
	raw, err := s.copilotExplainJSONSurface(cctx, "chat-intent", copilot.SystemPromptIntentClassify(), cq, intentClassifySchema())
	cancel()
	if err != nil {
		emitStepEvidence(emit, i, tool, "", err) // panelde görünür; cevap kesilmez
		return false, false
	}
	complexityTurnFrom(ctx).note(raw) // v0.10.2480 (H) — karmaşıklık kademesi aynı çıktıdan (okunamazsa düşüş)
	route, rangeS, matched := parseIntentJSONWith(raw, svcNames, s.guidedEnvNames(ctx), s.guidedTeamNames(ctx), ctxService,
		func(in guidedIntent) []string { return s.depTargetNames(ctx, in, anchorTo) })
	// v0.10.819 — off_topic SUNUCU VETOSU: mesajda canlı servis/ortam/takım adı,
	// kimlik ya da telemetri sözcüğü varsa sınıflandırıcıya inanılmaz → none
	// (mevcut yol: on_no_loop'ta genel cevap, on'da serbest döngü). Yanlış
	// off_topic gerçek telemetri sorusunu reddederdi; yanlış veto eski cevap.
	vetoNote := ""
	// v0.10.2347 (operatör bulgusu: "java 25 kod örneği virtual thread kullansın"
	// → "Hangi servisi kastettin? Adaylar: …virtualpos…") — sınıflandırıcı servis
	// isteyen bir niyet seçip servis slotunu sorudaki sıradan bir kelimeyle
	// doldurunca yakın ad eşleşmesi alakasız servisleri soruyordu. Soruda tam
	// servis adı da, telemetri işareti de yoksa bu "hangi servis" sorusu
	// tek başına sorulmaz: kullanıcı seçer.
	// v0.10.2381 — bu soru da TEK kaynak sorusu (chat_source_ask.go): "nerede
	// arayayım: telemetride, wikide, envanterde; yoksa genel bilgi olarak mı".
	sourceAlt := matched && route.Intent == guidedAskService && len(route.ServiceOptions) > 0 && generalKnowledgeShape(question, svcNames, s.guidedEnvNames(ctx))
	if sourceAlt {
		vetoNote = " · genel bilgi seçeneği: telemetri işareti yok"
	}
	// v0.10.2472 — döngü işareti (chat_loop_cue.go): sınıflandırıcı sıralama /
	// sayma / kıyas sorusunu problems / slow_traces'e eşlediyse rota alınmaz;
	// soru eşlenmemiş sayılır ve aşağıda araç döngüsüne iner. on_no_loop'ta
	// (operatörün açık "döngü yok" seçimi) veto yok: none orada araçsız cevaptır.
	cue := chatLoopCue(question)
	if matched && mode != copilot.IntentOnNoLoop && cue != loopCueNone && loopCueVetoesGuided(route.Intent) {
		route, matched = guidedRoute{}, false
		vetoNote = " · döngü işareti: " + string(cue)
	}
	offTopicVetoed := false
	if matched && route.Intent == guidedOffTopic {
		if why, vetoed := offTopicVetoFor(question, svcNames, s.guidedEnvNames(ctx), s.guidedTeamNames(ctx), cosreV2Marked(ctx)); vetoed {
			route, matched, offTopicVetoed = guidedRoute{}, false, true
			vetoNote = " · off_topic vetosu: " + why
		} else if why != "" { // v0.10.2123 — yalnız v2: genel sözcük vetosu uygulanmadı
			vetoNote = " · off_topic vetosu uygulanmadı (genel sözcük): " + why
		}
	}
	if i > 0 {
		// Özet + modelin HAM JSON'u: yanlış-ama-geçerli niyette operatör
		// modelin ne dediğini görür (#10); süre 161 panel sözleşmesi.
		text := intentSummary(route, rangeS, matched) + vetoNote + "\n" + strings.TrimSpace(raw)
		preview, trunc := clipStepPreview(text)
		emit("step-result", map[string]any{
			"i": i, "tool": tool, "ok": true, "preview": preview, "truncated": trunc,
			"bytes": len(text), "durationMs": time.Since(t0).Milliseconds(),
		})
	}
	if sourceAlt {
		// Soru basıldıysa ya da hatırlanan kaynak cevapladıysa tur biter; aksi
		// hâlde (tek seçenek, kaynak zaten seçilmiş) olağan "hangi servis" sorusu.
		h, hok, done, semit := s.intentSourceAsk(ctx, emit, msgs, sourceAskSite{Route: "service_or_general_ask", Question: question,
			Lead: sourceLeadServiceTR(route.ServiceOptions)})
		if done {
			return h, hok
		}
		emit = semit
	}
	if !matched {
		// Router boşluk raporu (chstore.RouterGaps) serbest döngüye düşen
		// soruları surface='chat' ile sayar; on_no_loop'ta o satır hiç
		// yazılmaz — none sonucu ayrı yüzeyle kaydedilir ki rapor kör
		// kalmasın (#6). Exchange'siz: KB adayı JOIN'ine girmez.
		s.copilot.RecordUsage(copilot.WithMeta(ctx, copilot.CallMeta{Surface: "chat-intent-none", UserID: m.UserID, UserEmail: m.UserEmail,
			ExchangeID: aisurface.ChildExchangeID(m.ExchangeID, aisurface.ChatIntentNone)}), t0, // v0.10.1153 — turun altında
			0, 0, 0, "ok", "", question, strings.TrimSpace(raw))
		// v0.10.2381 — hiçbir kaynakta kanıt yok ve soru ne genel ne telemetri
		// biçiminde: sessizce tek yola düşmek yerine kaynak sorulur
		// (shouldAskUnknownSource; ana sohbet dışında / kaynak seçilmişse kapalı).
		h, hok, done, semit := s.unknownSourceAsk(ctx, emit, msgs, question, offTopicVetoed)
		if done {
			return h, hok
		}
		emit = semit
		// v0.10.2472 — on_loop (varsayılan): eşlenmeyen soru araç döngüsüne;
		// yalnız saf genel bilgi / serbest sohbet araçsız genel cevapta kalır.
		// on / off zaten döngüye iner; on_no_loop açık seçimdir, eski yol aynen.
		if mode == copilot.IntentOnLoop {
			if cue != loopCueNone || !intentNoneStaysGeneral(question, svcNames, s.guidedEnvNames(ctx)) {
				if chatStateOn(ctx) { // karar 14 çipi (aşağıdaki on_no_loop dalıyla aynı)
					if st := chatContextFromCtx(ctx); st != nil && stateHasSubject(st.ctx) {
						emit("step", map[string]string{"label": "niyet eşleşmedi — konuşmanın öznesiyle araç döngüsüne"})
					}
				}
				return false, false
			}
			mode = copilot.IntentOnNoLoop // saf genel bilgi: eski araçsız cevap
		}
		if mode != copilot.IntentOnNoLoop {
			return false, false
		}
		// v0.10.2324 — karar 14 (yalnız v2 + durum açık): durumda özne varken
		// "none" araçsız genel cevaba değil serbest döngüye gider ("bak", "peki dün?").
		if chatStateOn(ctx) {
			if st := chatContextFromCtx(ctx); st != nil && stateHasSubject(st.ctx) {
				emit("step", map[string]string{"label": "niyet eşleşmedi — konuşmanın öznesiyle araç döngüsüne"})
				return false, false
			}
		}
		// v0.10.194 — Operator-reported ("türkiyenin başkenti neresi" → çipli
		// red): "eşleştiremese de cevap versin, LLM'e sorup ama söylesin".
		// none artık son söz değil: tool'suz TEK anlatım çağrısı (chat-general
		// yüzeyi, varsayılan profil) genel bilgiyle cevaplar; not sunucudan,
		// çipler yine altında. Model hata verirse eski deterministik red gider —
		// cevap hiçbir zaman kesilmez. Akış (delta) AÇIK: RAG'ın "önce reddi gör,
		// sonra gerçek cevap" çift-cevap riski burada yok, altında basamak yok.
		// Şeffaflık paneli iki LLM çağrısını da görür (inceleme #5); soru
		// sınıflandırıcıyla aynı 1500 rune'luk kırpık kopya (#7).
		const gtool = "general_answer"
		gi := emitStepChipOrigin(emit, gtool, intentStepArgs(q), "intent")
		gt0 := time.Now()
		emitGeneralNote(ctx, emit) // v0.10.2338 — D: v2+üslup açıkken not adım çipine (answer_seam.go)
		var classLine string
		ctx, classLine = answerStyleNarration(ctx, answerClassGeneral(q)) // v0.10.2331 — B; üslup kapalıyken ctx aynen, satır ""
		graw, gerr := s.copilotStreamSurface(ctx, "chat-general", answerStyleGeneralPrompt(ctx, answerClassGeneral(q))+classLine, q,
			func(d string) { emit("delta", map[string]string{"text": d}) })
		graw = answerEndClean(ctx, graw)
		text, general := generalAnswerText(ctx, graw) // v0.10.2338 — üslup açıkken not metne girmez
		// Akış ORTASINDA kopan çağrı (yerel model, kesik stream) metni TAŞIR
		// (stream.go: "mid-stream hatası token sayılarını taşır"); operatörün
		// ekranda gördüğü kısmi cevap redde çevrilmez — yalnız hiç metin
		// yoksa eski red (inceleme #1).
		if gerr != nil && strings.TrimSpace(graw) == "" {
			text, general = intentNoneAnswerTR, false
		}
		if gerr != nil {
			emitStepEvidence(emit, gi, gtool, "", gerr)
		} else if gi > 0 {
			preview, trunc := clipStepPreview(strings.TrimSpace(graw))
			emit("step-result", map[string]any{
				"i": gi, "tool": gtool, "ok": true, "preview": preview, "truncated": trunc,
				"bytes": len(graw), "durationMs": time.Since(gt0).Milliseconds(),
			})
		}
		ans := map[string]any{"text": text, "suggestions": intentNoneSuggestions(ctxService)}
		if general {
			chatContextFromCtx(ctx).noteGeneral(time.Now())        // v0.10.2381 — devam sorusu genel sohbeti sürdürür (chat_source_ask.go)
			verifyTurnFrom(ctx).setAnswer(verifyTierGeneral, graw) // v0.10.2327 — E1 gölge: canlı veri beklenmez
			// Model metni oylanabilir (exchangeId = sohbetin kendi alışverişi;
			// sınıflandırma çağrısı exchange'siz kalmaya devam eder, #2).
			ans["exchangeId"] = copilot.MetaFromContext(ctx).ExchangeID
			ans["links"] = s.answerRequestIDLinks(ctx, graw, ctxService)
		}
		// general değilse exchangeId YOK: deterministik sunucu metni oylanamaz (#3).
		emit("answer", ans)
		return true, true
	}
	// v0.10.1458 — anahtar (ai.generalQuestions) açıksa model cevaplar ve
	// satırını kendi yüzeyiyle (chat-offtopic-general) yazar: işaret satırı o
	// durumda YAZILMAZ. Kapalıyken (ya da zararlı istekte) bayt bayt v0.10.819.
	if route.Intent == guidedOffTopic && !s.offTopicGeneralEnabled(question) {
		// Konu dışı satırı ayrı yüzeyle (chat-offtopic): /ai kullanım listesi
		// kullanıcıların ne sorduğunu türüyle görür; model koşmadı (0 token),
		// exchange'siz (oylanmaz). Cevap runGuidedRoute → guidedOffTopicAnswer.
		s.copilot.RecordUsage(copilot.WithMeta(ctx, copilot.CallMeta{Surface: "chat-offtopic", UserID: m.UserID, UserEmail: m.UserEmail,
			ExchangeID: aisurface.ChildExchangeID(m.ExchangeID, aisurface.ChatOffTopic)}), t0, // v0.10.1153 — turun altında
			0, 0, 0, "ok", "", question, offTopicAnswerText(question, ctxService))
	}
	return s.intentDispatch(ctx, emit, route, rangeS, question, msgs, explain, ctxService, ctxOperation, ctxRangeS, ctxEnv, anchorTo, tzOffsetMin, tzName)
}

// intentDispatch — eşlenen rotanın ortak kuyruğu (genel sınıflandırıcı ve
// v0.10.1442 kaynak ön-sınıflandırıcısı): ortam/pencere varsayılanları →
// runGuidedRoute → sohbet bağlamı.
func (s *Server) intentDispatch(ctx context.Context, emit func(string, any), route guidedRoute, rangeS int64, question string, msgs []copilot.ChatMessage, explain, ctxService, ctxOperation string, ctxRangeS int64, ctxEnv string, anchorTo time.Time, tzOffsetMin int, tzName string) (handled, ok bool) {
	// v0.10.1327 — log_errors + hedef sorusu ("hangi servise giderken hata
	// alıyor") → en yavaş trace kırılımı (chat_trace_drill.go).
	route = intentTraceDrillUpgrade(route, question)
	route = intentResourceEnrich(route, question)
	if route.Env == "" && ctxEnv != "" {
		route.Env = ctxEnv
	}
	if rangeS == 0 {
		switch {
		case route.Intent == guidedShiftSummary:
			rangeS = 12 * 3600 // guided ile aynı varsayılan (vardiya)
		case route.Intent == guidedServiceReport:
			rangeS = serviceReportDefaultRangeS // v0.10.1337 — guided ile aynı varsayılan (son 1 saat)
		case route.Intent == guidedResourceInvestigation:
			rangeS = resDefaultRangeS // v0.10.1442 — guided ile aynı varsayılan (son 1 saat)
		case ctxRangeS > 0:
			rangeS = snapRangeS(ctxRangeS)
		default:
			rangeS = 3600
		}
	}
	if detailHandover(ctx, route) { // chat_detail_route.go — rota sorunun ayrıntısını karşılamıyor: araç döngüsüne
		return false, false
	}
	handled, ok = s.runGuidedRoute(ctx, emit, route, rangeS, question, msgs, explain, ctxService, ctxOperation, "", anchorTo, chatLocationNamed(tzName, tzOffsetMin)) // v0.10.758
	if handled {
		s.noteChatContextRoute(ctx, route, rangeS, false) // v0.10.478 (F4-1)
	}
	return handled, ok
}

// intentResourceEnrich — SAF (v0.10.1442): genel sınıflandırıcının
// resource_investigation rotası yalnız servis taşır; aile / cluster / drill
// isteği router'ın aynı jeton kurallarından doldurulur (ön-sınıflandırıcı
// rotası zaten dolu gelir).
func intentResourceEnrich(route guidedRoute, question string) guidedRoute {
	if route.Intent != guidedResourceInvestigation || route.ResFamily != "" {
		return route
	}
	toks := guidedTokens(normalizeGuidedMsg(question))
	if route.ResFamily = resourceFamilyOf(toks, true); route.ResFamily == "" {
		route.ResFamily = resFamAll
	}
	route.ResCluster = resClusterMention(toks)
	route.ResDrillAsk = resDrillAskOf(toks, route.ResFamily)
	return route
}

// matchLiveTeam — v0.10.429 (D1): takım adı/kodu canlı katalogla; katlanmış
// tam eş (NormTeamName — 2 harfli kodlar geçerli) ya da jeton eşi
// (extractTeamEntity ile aynı tolerans). matchLiveName'in ≥3 önek tabanı
// burada YOK: "SY" gerçek bir koddur.
func matchLiveTeam(v string, teams []string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	fv := chstore.NormTeamName(v)
	for _, t := range teams {
		if chstore.NormTeamName(t) == fv {
			return t
		}
	}
	return extractTeamEntity(v, teams)
}

// generalKnowledgeShape — SAF (v0.10.2347): soru canlı bir servisi TAM adıyla
// anmıyor ve hiçbir telemetri işareti (hata, yavaşlık, log, deploy, pod,
// kuyruk, DB, sağlık, problem, "neden") taşımıyor mu. Böyle bir soruda karar
// kullanıcıya bırakılır: "hangi servis" ve "envanterden mi" sorularına
// "genel bilgi" (ve envanterde "wiki") seçeneği eklenir.
func generalKnowledgeShape(question string, services, envs []string) bool {
	msg := normalizeGuidedMsg(question)
	toks := guidedTokens(msg)
	if len(toks) == 0 || extractServiceEntity(msg, services, envs) != "" {
		return false
	}
	if serviceIntentFor(msg, toks) != guidedNone || hasLogSignal(toks) || hasErrorSignal(toks) ||
		hasHealthSignal(toks) || hasProblemSignal(toks) || hasSlowTraceSignal(msg) {
		return false
	}
	return extractTraceID(msg) == "" && extractSpanID(msg) == "" && !hasStructuredRequestID(msg)
}
