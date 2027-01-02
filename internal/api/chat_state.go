package api

// chat_state.go — v0.10.2324 (conversation-audit §6.0 "konuşma durumu = kapsam
// + kanıt defteri, tek nesne"; §6.1 A; §7 kararları 2, 13, 14): CoSRE v2
// konuşma durumu.
//
// Nesne: ChatContext GENİŞLER (aynı Redis anahtarı, yeni alanlar omitempty —
// v1 hiç yazmaz, JSON bayt bayt eski). Kapsam: servis(ler), ortam, cluster,
// pencere {rangeS, toMs, etiket, açık mı}, kanal kodu, fonksiyon kodu,
// Problem, trace, operasyon, hitap, `offer`. Defter: son turun en çok 5
// olgusu {araç, kapsam, ad, değer, birim, pencere} — "kanıtı turlar arası
// taşı" ile aynı nesne; ikinci bir yapı yok.
//
// Kapı: YALNIZ v2 (cosreV2Marked) VE cosre_conversation.state açık. Kapalıyken
// hiçbir kanca koşmaz → v2 bu dilimden önceki hâliyle bayt bayt.
//
// Akış (copilot_chat.go):
//  1. beginChatStateTurn — kademelerden ÖNCE: (Redis yoksa istemcinin geri
//     yolladığı durum doğrulanıp alınır) → çözücü (chat_state_resolve.go) →
//     isteğin ekran alanlarına (service / env / rangeS / toMs) devralınan ya
//     da sorunun açık kapsamı yazılır. Sıra Ek A kuralıdır: açık ifade >
//     sohbet durumu > ekran. Bütün kademeler (guided, niyet, döngü) aynı
//     alanları zaten okuyor; araç argümanlarına ekran kapsamı enjeksiyonu
//     (chat_tool_scope.go) üstünden iner — ikinci bir mekanizma yok.
//  2. Döngü araç argümanından ve sonucundan durumu KENDİSİ yazar (noteTool);
//     modelin set_context çağırmasına bağlı değil.
//  3. Cevap çerçevesinden öneri (offer) okunur; "done"dan önce durum
//     kesinleşir (finalize), flush aynı defer'de yazar.
//
// Redis yokken (karar 2): istemci son durumu `context.state` ile geri
// yollar; alanlar canlı kataloglara doğrulanır (servis, ortam), biçimler
// kapalı kümedir; defter ASLA istemciden alınmaz → istemcinin yankıladığı
// durum hiçbir zaman doğrulayıcı (E) kanıtı olmaz (fromClient işareti).

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// chatOffer — sunucunun/asistanın önerdiği sonraki adım. Kind kapalı küme
// (offerKinds); istem metni SUNUCUDA kind + servisten kurulur (istemci yankısı
// metin taşıyamaz).
type chatOffer struct {
	Kind    string `json:"kind"`
	Service string `json:"service,omitempty"`
	Label   string `json:"label,omitempty"`
	At      int64  `json:"at"` // unix ms
	// RangeS — dilim 8 (yalnız argFill açıkken): öneri cümlesindeki pencere
	// ("son 24 saate bakayım mı"); kabulde turun penceresi olur.
	RangeS int64 `json:"rangeS,omitempty"`
	// ToMs — önerilen pencerenin bitişi (0 = şimdiye göreli).
	ToMs int64 `json:"toMs,omitempty"`
	// Ask — modelin öneri cümlesi, hazır istemden fazlasını söylüyorsa ("o iki
	// sorgunun trace'leri"). Yalnız sunucu durumunda; istemciye gitmez,
	// istemciden okunmaz.
	Ask string `json:"ask,omitempty"`
}

// chatFact — kanıt defterinin bir satırı.
type chatFact struct {
	Tool   string  `json:"tool"`
	Scope  string  `json:"scope,omitempty"`
	Name   string  `json:"name"`
	Value  float64 `json:"value"`
	Unit   string  `json:"unit,omitempty"`
	Window string  `json:"window,omitempty"`
}

const chatLedgerMax = 5

// offerKinds — kind → etiket kökü. Yeni tür = yeni satır + offerPrompt dalı.
var offerKinds = map[string]string{
	"logs":    "logları",
	"deploys": "deploy'ları",
	"traces":  "yavaş trace'leri",
	"pods":    "pod'ları",
	"errors":  "hataları",
}

// offerPrompt — SAF: kabul edilen önerinin yürütülecek soru metni.
func offerPrompt(o chatOffer) string {
	if o.Ask != "" {
		return "Önceki cevabının sonunda önerdiğin işi yap: «" + o.Ask + "»"
	}
	svc := strings.TrimSpace(o.Service)
	pre := ""
	if svc != "" {
		pre = svc + " "
	}
	switch o.Kind {
	case "logs":
		return pre + "loglarına bak"
	case "deploys":
		return pre + "için deploy var mı"
	case "traces":
		return pre + "yavaş trace'lerini göster"
	case "pods":
		return pre + "pod'larına bak"
	case "errors":
		return pre + "hatalarına bak"
	}
	return ""
}

// offerCueRe — cevabın son kısmında öneri dili; offerKindRes — öneri türü.
var offerCueRe = regexp.MustCompile(`(?i)(istersen|isterseniz|ister misin|ister misiniz|bakayım mı|bakalım mı|bakabilirim|bakabiliriz|sonraki adım|bir sonraki adım|bakmamı ister)`)

var offerKindRes = []struct {
	kind string
	re   *regexp.Regexp
}{
	{"logs", regexp.MustCompile(`(?i)\blog`)},
	{"deploys", regexp.MustCompile(`(?i)\b(deploy|rollout|sürüm)`)},
	{"traces", regexp.MustCompile(`(?i)\btrace`)},
	{"pods", regexp.MustCompile(`(?i)\bpod`)},
	{"errors", regexp.MustCompile(`(?i)\b(hata|exception)`)},
}

// detectOffer — SAF: cevabın SON paragrafında öneri dili + TEK öneri türü.
// Birden çok tür (belirsiz) ya da öneri dili yoksa nil — "bak" tahmin etmez.
// ext — dilim 8 (argFill açık): soru biçimli öneri (chat_slots_context.go
// detectOfferExt); kapalıyken bu gövde bayt bayt eski.
func detectOffer(answer, service string, now time.Time, ext bool) *chatOffer {
	if ext {
		return detectOfferExt(answer, service, now)
	}
	t := normalizeGuidedMsg(strings.TrimSpace(answer)) // "İstersen": (?i) İ'yi katlamaz
	if i := strings.LastIndex(t, "\n\n"); i >= 0 {
		t = t[i+2:]
	}
	if r := []rune(t); len(r) > 400 {
		t = string(r[len(r)-400:])
	}
	loc := offerCueRe.FindStringIndex(t)
	if loc == nil {
		return nil
	}
	tail := t[loc[0]:]
	kind := ""
	for _, k := range offerKindRes {
		if k.re.MatchString(tail) {
			if kind != "" {
				return nil
			}
			kind = k.kind
		}
	}
	if kind == "" {
		return nil
	}
	label := offerKinds[kind]
	if service != "" {
		label = service + " " + label
	}
	return &chatOffer{Kind: kind, Service: service, Label: label, At: now.UnixMilli()}
}

// chatStateOn — dilim kapısı: v2 VE cosre_conversation.state.
func chatStateOn(ctx context.Context) bool {
	return cosreV2Marked(ctx) && chstore.CurrentCosreConversation().State
}

// chatStateNow — test dikişi (üretimde time.Now).
var chatStateNow = time.Now

// chatStateTurn — bir turun durum işlemi. nil = kapalı (her metot nil-güvenli).
type chatStateTurn struct {
	st       *chatContextState
	verify   *answerVerifyTurn // QA 2026-12-19 — turun doğrulayıcısı (nil = kapalı); finalize doğrulanmış değerleri taşır
	res      stateResolveOut
	svcNames []string
	loc      *time.Location
	facts    []chatFact
	read     []string // okunan ölçümler (chat_read_values.go)
	offer    *chatOffer
	// fixedOffer — cevabı sunucu yazdıysa önerisi de ondan (metinden okunmaz).
	fixedOffer *chatOffer
	answered   bool
	// otherSource — cevap konuşmanın dışında bir kaynağa dayandı (araç adımı ya
	// da belge kaynağı): telemetri işareti biter. Araçsız cevap işareti korur.
	otherSource bool
	finalized   bool
	// assumedSvc / assumedWin — v0.10.2332 (B): bu turda önceki turdan
	// devralınıp isteğe UYGULANAN servis ve pencere etiketi (varsay ve söyle).
	assumedSvc, assumedWin string
	// v0.10.2334 (G, chat_state_correction.go) — düzeltme ve konuşmanın eş adları.
	s          *Server
	uid        string                 // kullanıcı deposunun sahibi ("" = okunmadı / değerlendirme)
	aliases    []mcptools.EntityAlias // konuşma düzeltmeleri (en yeni önce)
	corr       *chatCorrection        // bu turda algılanan düzeltme (Right boşsa tur sonunda belirlenir)
	learned    *chatCorrection        // kesinleşen düzeltme (finalize)
	avoid      string                 // bu turda seçilmeyecek servis (düzeltilen ya da eş adın yanlış adayı)
	addrMarked string                 // bu turun açık hitap işareti
	// v0.10.2472 (chat_turn_rows.go) — bu turun kartta gösterilen satırları,
	// adım özetleri ve sıra sözüyle seçilen önceki satır (1 tabanlı; 0 = yok).
	rows  []chatRow
	steps []string
	// telemetry — v0.10.2623: bu turda başarılı bir telemetri okuması oldu.
	telemetry bool
	// dataRead — bu turda veri okuyan bir adım başarıyla koştu (yol tarifi, ad
	// çözümü ve çizim sayılmaz); varsayım cümlesi yalnız o zaman yazılır.
	dataRead bool
	// readSvcs / readRanges — başarılı çağrıların servis ve range_s argümanları;
	// varsayım cümlesi yalnız bunlarla uyuşursa yazılır.
	readSvcs []string
	// toolSvc — konuşmanın servisi bu turda araç argümanından geldi; svcMixed —
	// turda birden çok servis okundu, tek servis konu yapılmaz.
	toolSvc    string
	svcMixed   bool
	readRanges []int64
	picked     int
	// skills — v0.10.2501 (chat_skill_mode.go): skill kipi etkin turda duruma
	// yazılacak küme; nil = kip kapalı (alan yazılmaz).
	skills func() []string
	// slotLine — chat_slots.go: sorudan çıkan niyet yuvalarının öneri satırı
	// (yalnız argFill açıkken; promptLine'ın sonuna). "" = yok.
	slotLine string
	// argFill — dilim 8: cosre_conversation.argFill açık (sorudan pod, göreli
	// gün, soru biçimli öneri). Kapalıyken bu alanların hiçbiri okunmaz.
	argFill bool
	// tail — v0.10.2550: turun sunucu eki (döngü-önce; nil = yok). Öneri
	// algısı yalnız modelin metnini okur.
	tail func() string
	// msgTopic — bu turda sorulan kuyruk / topic (operasyon eşleşmesinden
	// çözüldü; chat_subject_prefetch.go). "" = yok.
	msgTopic string
	// question — turun kullanıcı metni.
	question string
}

// nowWindowS — "şu an" sorusunun penceresi.
const nowWindowS = 3600

// nowAsked — SAF: soru şimdiyi soruyor; süre ya da tavsiye değil.
func nowAsked(q string) bool {
	low := normalizeGuidedMsg(q)
	return clockNowRe.MatchString(low) && !clockAdviceRe.MatchString(low) && !guidedRangeRe.MatchString(low)
}

// setMsgTopic / topicAsked — nil-güvenli.
func (t *chatStateTurn) setMsgTopic(topic string) {
	if t != nil {
		t.msgTopic = topic
	}
}

func (t *chatStateTurn) topicAsked() string {
	if t == nil {
		return ""
	}
	return t.msgTopic
}

// focus — konuşmanın servis dışındaki öznesi (nil-güvenli).
func (t *chatStateTurn) focus() *chatFocus {
	if t == nil || t.st == nil {
		return nil
	}
	return t.st.ctx.Focus
}

// askedText — turun kullanıcı metni (nil-güvenli).
func (t *chatStateTurn) askedText() string {
	if t == nil {
		return ""
	}
	return t.question
}

// setTailSource — v0.10.2550: sunucu ekinin kaynağı (nil-güvenli).
func (t *chatStateTurn) setTailSource(f func() string) {
	if t != nil {
		t.tail = f
	}
}

// modelText — cevap metninden sunucu eki çıkarılmış hâli (ek yoksa aynen).
func (t *chatStateTurn) modelText(text string) string {
	if t.tail == nil {
		return text
	}
	head, tl, _ := splitServerTail(text, t.tail())
	if tl == "" {
		return text
	}
	return head
}

// beginChatStateTurn — çözücüyü koşar ve isteği kapsamla günceller. Kapalıyken nil.
func (s *Server) beginChatStateTurn(ctx context.Context, req *chatRequest, st *chatContextState, emit func(string, any)) *chatStateTurn {
	if st == nil || !chatStateOn(ctx) || len(req.Messages) == 0 {
		return nil
	}
	now := chatClockNow(ctx, chatStateNow) // v0.10.2582 — değerlendirmede vakanın sabit saati
	loc := chatLocationNamed(req.Context.Tz, req.Context.TzOffsetMin)
	svcs, envs := s.guidedServiceNames(ctx), s.guidedEnvNames(ctx)
	// 2027-01-02 — konuşmanın sunucuda kaydı yoksa (Redis yok, süresi doldu ya da
	// köprü başka sekmenindi) istemcinin geri yolladığı durum geçer.
	if req.Context.State != nil && st.ctx.UpdatedAt == 0 && st.ctx.Service == "" && st.ctx.RangeS == 0 {
		if echo, ok := validateStateEcho(*req.Context.State, svcs, envs, now); ok {
			st.ctx, st.fromClient = mergeStateEcho(st.ctx, echo), true
		}
	}
	if p := req.Context.StatePatch; p != nil { // v0.10.2325 — istemcinin alan değişikliği (doğrulanır)
		if next, ok := applyStatePatch(st.ctx, *p, svcs, envs, now); ok && !chatContextEqual(st.ctx, next) {
			st.ctx, st.dirty = next, true
		}
	}
	stt := &chatStateTurn{st: st, svcNames: svcs, loc: loc, s: s, verify: verifyTurnFrom(ctx), question: lastUserText(req.Messages)}
	// v0.10.2334 (G) — kullanıcının kaydı (önbellekli tek nokta okuma; değerlendirmede yok).
	uid, prefs := s.cosreUserTurnPrefs(ctx)
	stt.uid = uid
	if st.ctx.Address == "" && prefs.Addr != "" { // karar 13 — yeni konuşma kullanıcının hitabıyla başlar
		st.ctx.Address = prefs.Addr
	}
	stt.aliases = conversationAliases(st.ctx)
	last := len(req.Messages) - 1
	hasPrior := chatUserTurns(req.Messages) > 1
	prevState, _ := freshChatState(st.ctx, now)
	rin := stateResolveIn{Question: req.Messages[last].Text, Prev: st.ctx, Now: now, Loc: loc, Services: svcs, Envs: envs,
		HasPrior: hasPrior, Aliases: stt.aliases}
	if chatArgFillOn(ctx) { // chat_slots.go — pod yuvası (kapalıyken girdi aynı)
		rin.ArgFill, stt.argFill = true, true
		rin.PagePod, rin.PagePodService = pagePod(req.Context.Page, req.Context.PinnedPage)
		if rin.PagePod != "" && rin.PagePodService == "" { // pod sayfası servisi yazmaz; sahibi entity modelinden
			if ok, owner := chatQuestionPodVerify(ctx, s, rin.PagePod); ok {
				rin.PagePodService = owner
			}
		}
		// dilim 8 — soruda pod adı biçiminde tek aday: entity modelinden doğrula (tur başına ≤ 1 çözümleme)
		if cand := questionPodCandidate(req.Messages[last].Text, svcs); cand != "" {
			if ok, owner := chatQuestionPodVerify(ctx, s, cand); ok {
				rin.AskedPod, rin.AskedPodService = cand, owner
			}
		}
	}
	res := resolveChatState(rin)
	// 2027-01-02 — ekranın servisi konuşmanın servisidir: yazılmazsa ilk aracın
	// argümanı (modelin tahmini) sonraki turların servisi olurdu.
	if svc := strings.TrimSpace(req.Context.Service); stt.argFill && res.Next.Service == "" && !res.Next.FleetScope && !res.ServiceSet &&
		containsFold(svcs, svc) && !scopeWiderThanPage(rin.Question) {
		res.Next.Service = svc
	}
	stt.noteCorrection(&res, prevState, req.Messages, svcs, envs, hasPrior)
	if label := stt.applyRowPick(&res, prevState, req, hasPrior); label != "" { // v0.10.2472 — "ikincisini aç"
		emit("step", map[string]string{"label": label})
	}
	stt.res = res
	if !chatContextEqual(st.ctx, res.Next) {
		st.ctx, st.dirty = res.Next, true
	}
	c := st.ctx
	if res.Offer != nil {
		if p := offerPrompt(*res.Offer); p != "" {
			req.Messages[last].Text = p
			emit("step", map[string]string{"label": "öneri yürütülüyor: " + res.Offer.Label})
		} else if res.Offer.Kind == offerKindWindow && stt.argFill { // dilim 8 — önceki soru önerinin penceresiyle
			if q := prevUserText(req.Messages); q != "" && !isOfferAccept(normalizeGuidedMsg(q)) && !isOfferAcceptExt(normalizeGuidedMsg(q)) {
				req.Messages[last].Text = q
				if res.Offer.ToMs > 0 {
					req.Messages[last].Text = pastQuestion(q, res.Offer.ToMs, now, loc)
				}
			}
			emit("step", map[string]string{"label": "öneri yürütülüyor: " + res.Offer.Label})
		}
	}
	if res.Alias != nil { // v0.10.2334 — eş addan çözülen servis bütün kademelere ekran servisi gibi iner
		req.Context.Service = c.Service
		emit("step", map[string]string{"label": "eş adın: «" + res.Alias.Phrase + "» → " + c.Service})
	}
	var inherited []string
	if res.InheritService && !screenDeixis(req.Messages[last].Text) && req.Context.Service != c.Service {
		req.Context.Service = c.Service
		inherited = append(inherited, c.Service)
		if !stt.argFill || !serviceTraced(c.Service, lastAssistantText(req.Messages)) { // konu aynıysa önek yok
			stt.assumedSvc = c.Service // v0.10.2332
		}
	}
	if res.EnvSet || (res.InheritEnv && concreteEnv(req.Context.Env) != c.Env) {
		req.Context.Env = c.Env
		if res.InheritEnv {
			inherited = append(inherited, c.Env)
		}
	}
	// v0.10.2543 — şeritte seçili aralık gönderimden ÖNCE kullanıcıya gösterilen değerdir; takip
	// sorusunda önceki turun açık penceresi onu sessizce ezmez. Öncelik: sorudaki tarih (WindowSet)
	// > turun kendi penceresi > seçici > önceki turdan devralma > ekran.
	if pickerKeepsWindow(res.WindowSet, res.InheritWindow, req.Context.RangePicked, req.Context.RangeS) {
		res.InheritWindow, stt.res.InheritWindow = false, false
	}
	// 2027-01-02 — "şu an" diyen soru ekranın saatler süren varsayılanını okumaz.
	if rc := &req.Context; stt.argFill && !res.WindowSet && !res.InheritWindow && !rc.RangePicked && rc.ToMs == 0 && rc.RangeS > nowWindowS && nowAsked(rin.Question) {
		rc.RangeS = nowWindowS
		emit("step", map[string]string{"label": "pencere: " + fmtRangeTR(nowWindowS)})
	}
	if res.WindowSet || res.InheritWindow {
		req.Context.RangeS, req.Context.ToMs = c.RangeS, c.WinToMs
		if res.InheritWindow {
			inherited = append(inherited, stateWindowLabel(c, loc))
			stt.assumedWin = assumedWindowPhrase(c, loc) // v0.10.2332
		}
	}
	// 2027-01-02 — "son deploy ne zaman" ekranın bir saatine bakıp "deploy yok" diyordu.
	if rc := &req.Context; stt.argFill && !res.WindowSet && !res.InheritWindow && !rc.RangePicked && rc.ToMs == 0 && rc.RangeS > 0 {
		if rs := deployWindowFloor(guidedTokens(normalizeGuidedMsg(rin.Question)), false, ChatContext{RangeS: int64(rc.RangeS)}); rs > 0 {
			rc.RangeS = rs
			emit("step", map[string]string{"label": "pencere: " + fmtRangeTR(rs)})
		}
	}
	inherited = append(inherited, searchSlotLabels(res, c)...) // v0.10.2356 — S2 arama yuvaları
	if len(inherited) > 0 {
		emit("step", map[string]string{"label": "bağlam (önceki turdan): " + strings.Join(inherited, " · ")})
	}
	if res.WindowSet {
		emit("step", map[string]string{"label": "pencere: " + stateWindowLabel(c, loc)})
	}
	return stt
}

// lastAssistantText — SAF: kullanıcının gördüğü son cevap ("" = ilk tur).
func lastAssistantText(msgs []copilot.ChatMessage) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "assistant" && strings.TrimSpace(msgs[i].Text) != "" {
			return msgs[i].Text
		}
	}
	return ""
}

// screenDeixis — soru ekrandakini işaret ediyor ("bu servis", "bu sayfa",
// "burada", "ekrandaki"): ekran servisi sohbet durumunu ezer.
func screenDeixis(q string) bool {
	n := normalizeGuidedMsg(q)
	for _, p := range []string{"bu servis", "bu sayfa", "burada", "ekrandaki", "bu ekran"} {
		if strings.Contains(n, p) {
			return true
		}
	}
	return false
}

// compareBaseline — bu turun kıyas deyişinin tabanı ("" = yok ya da durum kapalı).
func (t *chatStateTurn) compareBaseline() string {
	if t == nil {
		return ""
	}
	return t.res.CompareBaseline
}

// offerService — öneriye yazılan servis: tüm servis turunda (FleetScope)
// eski servis öneriye girmez (QA 2026-12-20 — "loglarına bak" kabulü
// takımın servislerinde kalsın, iki tur önceki servise dönmesin).
func (t *chatStateTurn) offerService() string {
	if t.st.ctx.FleetScope {
		return ""
	}
	return t.st.ctx.Service
}

// toolService — döngünün araç kapsamına inen durum servisi ("" = yok):
// bu turda açık anılan ya da devralınan servis.
func (t *chatStateTurn) toolService() string {
	if t == nil || !(t.res.ServiceSet || t.res.InheritService) {
		return ""
	}
	return t.st.ctx.Service
}

// searchSlotLabels — SAF (v0.10.2356): devralınan arama yuvalarının çip etiketleri.
func searchSlotLabels(res stateResolveOut, c ChatContext) []string {
	var out []string
	if res.InheritOperation {
		out = append(out, "uç nokta "+c.Operation)
	}
	if res.InheritClientIP {
		out = append(out, "istemci IP "+c.ClientIP)
	}
	if res.InheritPod { // chat_slots.go — yalnız argFill açıkken
		out = append(out, "pod "+c.Pod)
	}
	if res.InheritFilters {
		out = append(out, fmt.Sprintf("%d süzgeç", len(c.Filters)))
	}
	return out
}

// searchSlots — v0.10.2356 (S2, §4.2): araç argümanına sunucuda eklenecek
// arama yuvaları (bu turda yazılan ya da devralınan); kapalıyken boş.
func (t *chatStateTurn) searchSlots() (clientIP, operation string, filters []chstore.FilterExpr) {
	if t == nil {
		return "", "", nil
	}
	c := t.st.ctx
	if t.res.ClientIPSet || t.res.InheritClientIP {
		clientIP = c.ClientIP
	}
	if t.res.InheritOperation {
		operation = c.Operation
	}
	if t.res.InheritFilters {
		filters = c.Filters
	}
	return clientIP, operation, filters
}

// searchFollowUp — v0.10.2356 (S2, §4.2): tur, devam eden bir aramanın
// devamı mı (IP ya da süzgeç devralınıyor, ya da yeni IP önceki uç noktayla).
// Öyleyse guided kademesi atlanır ("aynı endpoint için dün" uç nokta listesine
// değil aramaya gider); döngü yuvaları argümana ekler. nil-güvenli.
func (t *chatStateTurn) searchFollowUp() bool {
	if t == nil {
		return false
	}
	r := t.res
	return r.InheritClientIP || r.InheritFilters || (r.ClientIPSet && r.InheritOperation)
}

// noteSearchTool — SAF (v0.10.2356): başarılı find_traces / search_logs
// çağrısının arama yuvaları: istemci IP'si, çözülen uç nokta operasyonu
// (sonucun applied.endpoint'i), kapalı süzgeçler.
func noteSearchTool(c ChatContext, name string, m map[string]any, content string) ChatContext {
	if name != mcptools.FindTracesName && name != mcptools.SearchLogsV2Name {
		return c
	}
	if v, _, ok := mcptools.ParseClientIP(argStr(m, "client_ip"), name == mcptools.FindTracesName); ok {
		c.ClientIP = v
	}
	if name != mcptools.FindTracesName {
		return c
	}
	var r struct {
		Applied struct {
			Endpoint struct {
				Operation string `json:"operation"`
			} `json:"endpoint"`
		} `json:"applied"`
	}
	if op := argStr(m, "operation"); op != "" {
		c.Operation = clipRunes(op, chatContextOperationMax)
	} else if json.Unmarshal([]byte(content), &r) == nil && r.Applied.Endpoint.Operation != "" {
		c.Operation = clipRunes(r.Applied.Endpoint.Operation, chatContextOperationMax)
	}
	if raw, ok := m["filters"]; ok {
		b, _ := json.Marshal(raw)
		var sf []mcptools.SearchFilter
		if json.Unmarshal(b, &sf) == nil {
			if fs := mcptools.V2SearchFilterExprs(sf); fs != nil {
				c.Filters = fs
			}
		}
	}
	return c
}

// topicMoved — aracın okuduğu servis konuşmanın yeni konusu mu: soruda çözücünün
// tanımadığı bir yazımla anıldı ("card servis") ve konuşmanınki anılmadı.
func (t *chatStateTurn) topicMoved(cur, read string) bool {
	return cur != "" && read != "" && !t.res.ServiceSet && !strings.EqualFold(cur, read) && !strings.EqualFold(read, t.avoid) &&
		containsFold(t.svcNames, read) && serviceTraced(read, t.question) && !serviceTraced(cur, t.question)
}

// fleetAsk — soru servis adı vermeden filo sıralaması ya da kötüleşeni soruyor:
// modelin baktığı servis konuşmanın servisi değildir.
func (t *chatStateTurn) fleetAsk() bool {
	toks := guidedTokens(normalizeGuidedMsg(t.question))
	least := (leastAsk(toks) || minAmountAsk(toks)) && tokenHasPrefix(toks, "endpoint", "servisler")
	if chatLoopCue(t.question) != loopCueRank && fleetEndpointSort(t.question) == "" && !fleetSlowedAsk(t.question) && !least {
		return false
	}
	low := normalizeGuidedMsg(t.question)
	for _, n := range t.svcNames {
		if containsWord(low, strings.ToLower(n)) {
			return false
		}
	}
	return true
}

// noteTool — döngünün başarılı araç çağrısı: argümandan kapsam (boş alana),
// sonuçtan defter olguları.
func (t *chatStateTurn) noteTool(name string, args json.RawMessage, content string, isErr bool) {
	if t == nil || isErr {
		return
	}
	var m map[string]any
	if json.Unmarshal(args, &m) != nil {
		return
	}
	t.noteReadArgs(name, m)
	c := t.st.ctx
	if v := argStr(m, "service"); v != "" && containsFold(t.svcNames, v) && !strings.EqualFold(v, t.avoid) && !t.fleetAsk() {
		switch {
		case c.Service == "" && !t.svcMixed:
			c.Service, t.toolSvc = v, v
		case t.toolSvc != "" && c.Service == t.toolSvc && !strings.EqualFold(v, t.toolSvc):
			// Aynı turda ikinci bir servis okundu: konu tek servis değil.
			c.Service, t.toolSvc, t.svcMixed = "", "", true
		}
	}
	if v := argStr(m, "service"); t.topicMoved(c.Service, v) {
		c = withoutFocus(c)
		c.Service, c.Services, c.Operation, c.Trace, c.Filters, c.FleetScope = v, nil, "", "", nil, false
	}
	if v := concreteEnv(argStr(m, "env")); v != "" && c.Env == "" {
		c.Env = v
	}
	if v := argStr(m, "trace_id"); v != "" {
		c = withContextTrace(c, v)
	}
	if v := argStr(m, "problem_id"); v != "" && chatProblemIDRe.MatchString(v) && !toolFoundNothing(content) {
		c.Problem = v
	}
	if f, ok := m["range_s"].(float64); ok && f >= 60 && c.RangeS == 0 {
		c.RangeS = int64(f)
		c.WinLabel = fmtRangeTR(c.RangeS)
	}
	c = noteFocus(c, name, m, content, t.svcNames)
	c = noteSearchTool(c, name, m, content) // v0.10.2356 — S2
	if svc, rows := exceptionSampleRows(name, content); svc != "" {
		// Okunan istisna grubunun servisi ve trace'leri sonraki tura taşınır.
		if c.Service == "" && !t.svcMixed && !t.fleetAsk() || pastedErrorAsk(t.question) {
			c.Service = svc
		}
		t.noteRows(rows)
	}
	if !chatContextEqual(t.st.ctx, c) {
		t.st.ctx, t.st.dirty = c, true
	}
	t.read = readValuesOf(t.read, content)
	scope := strings.Trim(argStr(m, "service")+" "+concreteEnv(argStr(m, "env")), " ")
	for _, f := range ledgerFacts(name, scope, stateWindowLabel(c, t.loc), content) {
		if len(t.facts) >= chatLedgerMax {
			break
		}
		t.facts = append(t.facts, f)
	}
}

// toolFoundNothing — SAF: araç verilen kimlikte kayıt bulamadı ("found": false).
// Uydurma kimlik konuşmanın Problem'i olarak saklanınca sonraki tur "Çözülen:
// Problem P-00001" diye onu gerçek sanıyordu. get_runbook'ta "found" runbook'u
// anlatır: sonuç kuralı ya da servisi adıyla taşıyorsa Problem bulunmuştur.
func toolFoundNothing(content string) bool {
	var r struct {
		Found   *bool  `json:"found"`
		RuleID  string `json:"ruleId"`
		Service string `json:"service"`
	}
	if json.Unmarshal([]byte(content), &r) == nil {
		return r.Found != nil && !*r.Found && r.RuleID == "" && r.Service == ""
	}
	// Kırpılmış sonuç çözülmez; alan yine baştadır.
	return strings.Contains(content, `"found":false`) || strings.Contains(content, `"found": false`)
}

// noteFacts — v0.10.2327 (E1): kademenin sunucu olguları (guided özet sayıları)
// deftere; döngü olgularıyla aynı tavan.
func (t *chatStateTurn) noteFacts(facts []chatFact) {
	if t == nil {
		return
	}
	for _, f := range facts {
		if len(t.facts) >= chatLedgerMax {
			break
		}
		t.facts = append(t.facts, f)
	}
}

// toolAvoid — v0.10.2334 (G): bu turda araç argümanında seçilmeyecek servis;
// yalnız yerine konacak durum servisi varken (toolService) — model düzeltilen
// ya da eş adın yanlış adayını açıkça yazarsa argüman durum servisine çevrilir.
func (t *chatStateTurn) toolAvoid() string {
	if t == nil || t.toolService() == "" || strings.EqualFold(t.avoid, t.toolService()) {
		return ""
	}
	return t.avoid
}

type chatStateTurnKey struct{}

// withChatStateTurn — v0.10.2327: turun durum işlemi ctx'e (guided kademesi defter yazar); nil → ctx aynen.
func withChatStateTurn(ctx context.Context, t *chatStateTurn) context.Context {
	if t == nil {
		return ctx
	}
	ctx = mcptools.WithEntityAliases(ctx, t.aliases) // v0.10.2334 — resolve_entity konuşmanın eş adlarını görür
	return context.WithValue(ctx, chatStateTurnKey{}, t)
}

// stateTurnFrom — ctx'teki durum işlemi (kapalıyken nil; yöntemler nil-güvenli).
func stateTurnFrom(ctx context.Context) *chatStateTurn {
	t, _ := ctx.Value(chatStateTurnKey{}).(*chatStateTurn)
	return t
}

func containsFold(list []string, v string) bool {
	for _, s := range list {
		if strings.EqualFold(s, v) {
			return true
		}
	}
	return false
}

// ledgerFactKeys — sayısal olgu adları (son ek eşleşmesi).
var ledgerFactKeys = []string{"p50_ms", "p90_ms", "p95_ms", "p99_ms", "avg_ms", "latency_ms", "duration_ms",
	"error_rate", "error_pct", "err_pct", "error_count", "errors", "rps", "request_count", "requests", "open_problems"}

// ledgerFacts — SAF: araç JSON çıktısının üst ve bir alt düzeyindeki bilinen
// sayısal alanlar (sıra: anahtar adına göre deterministik).
func ledgerFacts(tool, scope, window, content string) []chatFact {
	var root map[string]any
	if json.Unmarshal([]byte(content), &root) != nil {
		return nil
	}
	var out []chatFact
	if f, ok := criticalStepFact(root, tool, window); ok {
		out = append(out, f) // "neden yavaştı" takibinin cevabı; sayaçlardan önce
	}
	var walk func(m map[string]any, prefix string, depth int)
	walk = func(m map[string]any, prefix string, depth int) {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if len(out) >= chatLedgerMax {
				return
			}
			switch v := m[k].(type) {
			case float64:
				if ledgerKey(k) {
					out = append(out, chatFact{Tool: tool, Scope: scope, Name: prefix + k, Value: v, Unit: ledgerUnit(k), Window: window})
				}
			case map[string]any:
				if depth == 0 {
					walk(v, k+".", 1)
				}
			}
		}
	}
	walk(root, "", 0)
	return out
}

func ledgerKey(k string) bool {
	lk := strings.ToLower(k)
	for _, s := range ledgerFactKeys {
		if lk == s || strings.HasSuffix(lk, "_"+s) {
			return true
		}
	}
	return false
}

func ledgerUnit(k string) string {
	lk := strings.ToLower(k)
	switch {
	case strings.HasSuffix(lk, "_ms"):
		return "ms"
	case strings.HasSuffix(lk, "_pct"):
		return "%"
	case strings.HasSuffix(lk, "rps"):
		return "req/s"
	}
	return ""
}

// wrapEmit — "answer" çerçevesinden öneri okunur; "done"dan önce durum kesinleşir.
func (t *chatStateTurn) wrapEmit(emit func(string, any)) func(string, any) {
	if t == nil {
		return emit
	}
	return func(kind string, payload any) {
		t.noteEvent(kind, payload) // v0.10.2472 — kartın satırları + adım özetleri
		switch kind {
		case "answer":
			t.answered = true
			if text := stripEnforceNote(stateAnswerText(payload)); text != "" { // v0.10.2439 — sunucu notu modelin önerisini örtmez
				text = t.modelText(text) // v0.10.2550 — sunucu eki öneri sanılmaz
				if t.offer = detectOffer(text, t.offerService(), chatStateNow(), t.argFill); t.argFill {
					t.offer = detectOfferIn(text, t.offerService(), chatStateNow(), t.st.ctx, chatLocOr(t.loc))
				}
				if t.offer != nil { // v0.10.2550 — öneri cümlesindeki tek servis adı özne; 2027-01-02 — durumdaki servisi de yener
					if svc := offerNamedService(text, t.svcNames); svc != "" && svc != t.offer.Service {
						t.offer.Label = svc + " " + strings.TrimPrefix(t.offer.Label, t.offer.Service+" ")
						t.offer.Service = svc
					}
					if t.argFill && t.offer.Kind != offerKindWindow {
						t.offer.Ask = offerAskText(text, t.svcNames)
					}
				}
				if t.fixedOffer != nil {
					t.offer = t.fixedOffer
				}
				if m, ok := payload.(map[string]any); ok { // v0.10.2550 — tanınan öneri tıklanabilir çip (chat_offer_chip.go)
					withOfferChip(m, t.offer)
				}
			}
		case "done":
			t.finalize()
			// v0.10.2325 — data-state: turun çözülmüş kapsamı (defter değerleri yok), "done"dan hemen önce.
			if w := chatStateWireOf(t.st.ctx, chatStateNow(), t.loc); !stateWireEmpty(w) {
				t.st.ctx.EchoAt, t.st.dirty = w.UpdatedAt, true
				emit(chatStateEventKind, w)
			}
			emit(kind, payload)
			if job := t.s.cosreUserAddressJob(t.uid, t.addrMarked); job != nil { // karar 13 — açık hitap kullanıcı deposuna (yalnız değişince; akışı beklemez)
				go job()
			}
			return
		}
		emit(kind, payload)
	}
}

func stateAnswerText(payload any) string {
	switch p := payload.(type) {
	case map[string]any:
		s, _ := p["text"].(string)
		return s
	case map[string]string:
		return p["text"]
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return ""
	}
	s, _ := m["text"].(string)
	return s
}

// finalize — turun sonu (bir kez): çözücünün açık / devralınan penceresi
// kademe yazımlarına karşı korunur (guided rotası kaba basamağı yazar), öneri
// ve defter son turun olur.
func (t *chatStateTurn) finalize() {
	if t == nil || t.finalized {
		return
	}
	t.finalized = true
	c := t.st.ctx
	if t.res.WindowSet || t.res.InheritWindow {
		w := t.res.Next
		c.RangeS, c.WinToMs, c.WinLabel, c.RangeExplicit = w.RangeS, w.WinToMs, w.WinLabel, true
	}
	if t.answered {
		c.Offer = t.offer
	}
	if k := t.corr; k != nil { // v0.10.2334 — düzeltme kesinleşir: yeni varlık eskisinden farklı
		if k.Right == "" {
			k.Right = c.Service
		}
		if k.Right != "" && !strings.EqualFold(k.Right, k.Wrong) {
			c.Corrections = withCorrection(c.Corrections, *k)
			learned := c.Corrections[len(c.Corrections)-1]
			t.learned = &learned
		}
	}
	switch { // v0.10.2623 — telemetri turu işareti; başka cevap siler
	case t.telemetry:
		c.TelemetryAt = time.Now().UnixNano()
	case t.answered && (t.otherSource || c.GeneralAt != 0):
		c.TelemetryAt = 0
	}
	if t.skills != nil { // v0.10.2501 — alışverişin kendi skill kümesi (boşsa devraldığı)
		c.Skills = t.skills()
	}
	c.Ledger = append([]chatFact(nil), t.facts...)
	if len(c.Ledger) == 0 {
		c.Ledger = nil
	}
	c.Grounded = carryGrounded(t.verify.groundedValues(), c.Grounded) // QA 2026-12-19 — doğrulanmış değerler sonraki turun kanıtı
	if len(t.read) > 0 {
		c.Read = t.read // okumayan tur ("teşekkürler") öncekinin kanıtını silmez
	}
	c.Rows, c.Steps, c.Picked = finalRows(c.Rows, t.rows, t.picked), t.steps, 0 // v0.10.2472
	if len(t.rows) == 0 && t.picked > 0 {
		c.Picked = t.picked
	}
	if !chatContextEqual(t.st.ctx, c) {
		t.st.ctx, t.st.dirty = c, true
	}
}

// stateWindowLabel — SAF: durum penceresinin insan etiketi. v0.10.2550 — loc:
// turun dilimi (kullanıcının; nil = kurulum varsayılanı); önceden hep kurulum dilimi.
func stateWindowLabel(c ChatContext, loc *time.Location) string {
	// v0.10.2480 (E) — bitişi geçmişte olan pencere "son N dakika" diye
	// yazılmaz (operatör: 19:37'de biten 15 dk 21:07'de "son 15 dakika" görünüyordu).
	if c.WinLabel != "" && (c.WinToMs <= 0 || !strings.HasPrefix(c.WinLabel, "son ")) {
		return c.WinLabel
	}
	if c.RangeS > 0 {
		return pastWindowLabelTR(c.RangeS, c.WinToMs, chatStateNow(), chatLocOr(loc))
	}
	return c.WinLabel
}

// chatStateLineTR — döngü isteminin SONUNA giden durum bloğu (değişken
// bloklar sonda — §6.0). AKTİF SOHBET BAĞLAMI önsözünde olmayan alanlar +
// defter. Boşsa "". v0.10.2550 — pencerenin saatleri turun diliminde, dilim adı açık.
func chatStateLineTR(c ChatContext, loc *time.Location) string {
	var lines []string
	if w := stateWindowLabel(c, loc); w != "" && c.RangeExplicit {
		lines = append(lines, "- pencere: "+withZoneTR(w, loc))
	}
	if c.Env != "" {
		lines = append(lines, "- ortam: "+c.Env)
	}
	if len(c.Services) > 1 {
		lines = append(lines, "- servisler: "+strings.Join(c.Services, ", "))
	}
	if c.ChannelCode != "" {
		lines = append(lines, "- kanal kodu: "+c.ChannelCode)
	}
	if c.FunctionCode != "" {
		lines = append(lines, "- fonksiyon kodu: "+c.FunctionCode)
	}
	if c.Problem != "" {
		lines = append(lines, "- problem: "+c.Problem)
	}
	if l := focusLineTR(c.Focus, loc); l != "" {
		lines = append(lines, l)
	}
	if c.TraceErr != "" {
		lines = append(lines, "- okunan trace: "+c.TraceErr)
	}
	if c.ClientIP != "" { // v0.10.2356 — S2
		lines = append(lines, "- istemci IP: "+c.ClientIP)
	}
	if c.Address == addressSiz {
		lines = append(lines, "- hitap: siz (kullanıcı siz diye yazıyor; cevapta siz kullan)")
	}
	var b strings.Builder
	if len(lines) > 0 {
		b.WriteString("\n\nKONUŞMA DURUMU (sunucu tutar; kullanıcı değiştirmedikçe bu kapsamla çalış, devraldığın alanı cevapta bir kez söyle):\n")
		b.WriteString(strings.Join(lines, "\n"))
	}
	if len(c.Ledger) > 0 {
		b.WriteString("\n\nÖNCEKİ TURUN OLGULARI (araç çıktısından; bu turda yeniden okumadan yeni sayı türetme):\n")
		for _, f := range c.Ledger {
			fmt.Fprintf(&b, "- %s", f.Tool)
			if f.Scope != "" {
				fmt.Fprintf(&b, " %s", f.Scope)
			}
			fmt.Fprintf(&b, " · %s=%s", f.Name, strconv.FormatFloat(f.Value, 'f', -1, 64))
			if f.Unit != "" {
				fmt.Fprintf(&b, " %s", f.Unit)
			}
			if f.Window != "" {
				fmt.Fprintf(&b, " · %s", f.Window)
			}
			b.WriteByte('\n')
		}
	}
	b.WriteString(chatRowsLineTR(c.Rows, c.Steps)) // v0.10.2472 — önceki turun satırları + adımları (sınırlı veri bloğu)
	return b.String()
}

// promptLine — döngü istemi bloğu (nil-güvenli).
func (t *chatStateTurn) promptLine() string {
	if t == nil {
		return ""
	}
	return chatStateLineTR(t.st.ctx, t.loc) + t.slotLine
}

// toolPod — chat_slots.go: araç kapsamına inen pod yuvası ve servisi (bu
// turda ekrandan yazılan ya da devralınan); argFill kapalıyken "".
func (t *chatStateTurn) toolPod() (pod, service string) {
	if t == nil || !(t.res.PodSet || t.res.InheritPod) {
		return "", ""
	}
	return t.st.ctx.Pod, t.st.ctx.PodService
}

// windowSlot — dilim 8: bu turda sorudan (ya da kabul edilen öneriden)
// çözülen pencerenin etiketi; argFill kapalıyken "".
func (t *chatStateTurn) windowSlot() string {
	if t == nil || !t.argFill || !t.res.WindowSet {
		return ""
	}
	return t.st.ctx.WinLabel
}

// setSlotLine — chat_slots.go: niyet yuvalarının öneri satırı (nil-güvenli).
func (t *chatStateTurn) setSlotLine(line string) {
	if t != nil {
		t.slotLine = line
	}
}

// chatStateIntentLine — niyet sınıflandırıcısının girdisine eklenen tek satır
// (D5 notu: sınıflandırıcı bağlamı görmüyordu). Boşsa "".
func chatStateIntentLine(c ChatContext, loc *time.Location) string {
	var parts []string
	if c.Service != "" {
		parts = append(parts, "servis "+c.Service)
	}
	if w := stateWindowLabel(c, loc); w != "" && c.RangeExplicit {
		parts = append(parts, "pencere "+withZoneTR(w, loc))
	}
	if c.Env != "" {
		parts = append(parts, "ortam "+c.Env)
	}
	if len(parts) == 0 {
		return ""
	}
	return "\n\n(konuşma bağlamı: " + strings.Join(parts, " · ") + ")"
}

// stateHasSubject — karar 14: durumda özne (servis, trace, operasyon,
// problem) var mı.
func stateHasSubject(c ChatContext) bool {
	return c.Service != "" || c.Trace != "" || c.Operation != "" || c.Problem != "" || c.Focus != nil
}

// ── istemci yankısı (Redis yok, karar 2) ───────────────────────────────────

// chatStateWire — data-state yükü ve context.state yankısının ORTAK şekli
// (kapsam; defter değerleri yok).
type chatStateWire struct {
	Service      string            `json:"service,omitempty"`
	Services     []string          `json:"services,omitempty"`
	Env          string            `json:"env,omitempty"`
	Cluster      string            `json:"cluster,omitempty"`
	Window       *chatStateWireWin `json:"window,omitempty"`
	ChannelCode  string            `json:"channelCode,omitempty"`
	FunctionCode string            `json:"functionCode,omitempty"`
	Problem      string            `json:"problem,omitempty"`
	Trace        string            `json:"trace,omitempty"`
	Operation    string            `json:"operation,omitempty"`
	Address      string            `json:"address,omitempty"`
	Offer        *chatStateWireOff `json:"offer,omitempty"`
	UpdatedAt    int64             `json:"updatedAt,omitempty"` // unix ms
	ClientIP     string            `json:"clientIp,omitempty"`  // v0.10.2356 — S2 (yankı IP biçimine doğrulanır)
	// Konuşmanın takımı; katalog doğrulaması resolveTeamTurn'de.
	Team     string `json:"team,omitempty"`
	TeamOwn  bool   `json:"teamOwn,omitempty"`
	TeamPick string `json:"teamPick,omitempty"`
	MyTeam   string `json:"myTeam,omitempty"`
}

type chatStateWireWin struct {
	RangeS   int64  `json:"rangeS"`
	ToMs     int64  `json:"toMs,omitempty"`
	Label    string `json:"label,omitempty"`
	Explicit bool   `json:"explicit,omitempty"`
}

type chatStateWireOff struct {
	Kind  string `json:"kind"`
	Label string `json:"label,omitempty"`
	At    int64  `json:"at,omitempty"`
	// RangeS / ToMs — önerilen pencere (yoksa öneri yalnız türdür).
	RangeS int64 `json:"rangeS,omitempty"`
	ToMs   int64 `json:"toMs,omitempty"`
}

var stateCodeRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,16}$`)

// validateStateEcho — SAF: istemcinin geri yolladığı durum. Servis / ortam
// canlı kataloğa, biçimler kapalı kümeye; geçmeyen alan DÜŞER. Operasyon
// katalog okuması pahalı olduğundan yankıdan alınmaz. updatedAt yok ya da
// TTL dışı → hiçbiri.
func validateStateEcho(in chatStateWire, svcs, envs []string, now time.Time) (chatStateWire, bool) {
	if in.UpdatedAt <= 0 || now.Sub(time.UnixMilli(in.UpdatedAt)) > chatStateTTL || time.UnixMilli(in.UpdatedAt).After(now.Add(time.Minute)) {
		return chatStateWire{}, false
	}
	out := chatStateWire{UpdatedAt: in.UpdatedAt, Team: requestUserTeam(in.Team), TeamOwn: in.TeamOwn, TeamPick: requestUserTeam(in.TeamPick), MyTeam: requestUserTeam(in.MyTeam)}
	if v := canonicalIn(svcs, in.Service); v != "" {
		out.Service = v
	}
	for _, s := range in.Services {
		if v := canonicalIn(svcs, s); v != "" && len(out.Services) < 5 {
			out.Services = append(out.Services, v)
		}
	}
	if v := canonicalIn(envs, in.Env); v != "" {
		out.Env = v
	}
	if w := in.Window; w != nil && w.RangeS >= 60 && w.RangeS <= 30*86400 {
		if _, anchored := chatAnchorTime(w.ToMs, now); w.ToMs == 0 || anchored {
			out.Window = &chatStateWireWin{RangeS: w.RangeS, ToMs: w.ToMs, Label: clipRunes(strings.TrimSpace(w.Label), 60), Explicit: w.Explicit}
		}
	}
	if stateCodeRe.MatchString(in.ChannelCode) {
		out.ChannelCode = in.ChannelCode
	}
	if stateCodeRe.MatchString(in.FunctionCode) {
		out.FunctionCode = in.FunctionCode
	}
	if chatProblemIDRe.MatchString(in.Problem) {
		out.Problem = in.Problem
	}
	if traceIDRe.MatchString(in.Trace) {
		out.Trace = strings.ToLower(in.Trace)
	}
	if in.Address == addressSen || in.Address == addressSiz {
		out.Address = in.Address
	}
	if v, _, ok := mcptools.ParseClientIP(in.ClientIP, true); ok { // v0.10.2356
		out.ClientIP = v
	}
	if o := in.Offer; o != nil {
		v := chatStateWireOff{Kind: o.Kind, At: o.At}
		if _, anchored := chatAnchorTime(o.ToMs, now); o.RangeS >= 60 && o.RangeS <= 30*86400 && (o.ToMs == 0 || anchored) {
			v.RangeS, v.ToMs = o.RangeS, o.ToMs
		}
		if offerKinds[o.Kind] != "" && out.Service != "" || o.Kind == offerKindWindow && v.RangeS > 0 {
			out.Offer = &v
		}
	}
	return out, true
}

func canonicalIn(list []string, v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	for _, s := range list {
		if strings.EqualFold(s, v) {
			return s
		}
	}
	return ""
}

// mergeStateEcho — SAF: doğrulanmış yankı boş Redis durumunun üstüne.
func mergeStateEcho(c ChatContext, e chatStateWire) ChatContext {
	c.Service, c.Services, c.Env = e.Service, e.Services, e.Env
	if w := e.Window; w != nil {
		c.RangeS, c.WinToMs, c.WinLabel, c.RangeExplicit = w.RangeS, w.ToMs, w.Label, w.Explicit
	}
	c.ChannelCode, c.FunctionCode, c.Problem, c.Trace, c.Address = e.ChannelCode, e.FunctionCode, e.Problem, e.Trace, e.Address
	c.ClientIP = e.ClientIP // v0.10.2356
	c.Team, c.TeamOwn, c.TeamPick, c.MyTeam = e.Team, e.TeamOwn, e.TeamPick, e.MyTeam
	if o := e.Offer; o != nil {
		c.Offer = &chatOffer{Kind: o.Kind, Service: e.Service, Label: e.Service + " " + offerKinds[o.Kind], At: o.At, RangeS: o.RangeS, ToMs: o.ToMs}
		if o.Kind == offerKindWindow {
			c.Offer.Label = fmtRangeTR(o.RangeS)
		}
	}
	c.UpdatedAt = e.UpdatedAt * int64(time.Millisecond)
	c.Ledger = nil
	return c
}

// chatStateWireOf — SAF: durumun tel görünümü (data-state; defter yok).
func chatStateWireOf(c ChatContext, now time.Time, loc *time.Location) chatStateWire {
	w := chatStateWire{Service: c.Service, Services: c.Services, Env: c.Env, Cluster: c.Cluster,
		ChannelCode: c.ChannelCode, FunctionCode: c.FunctionCode, Problem: c.Problem, Trace: c.Trace,
		Operation: c.Operation, Address: c.Address, UpdatedAt: now.UnixMilli(), ClientIP: c.ClientIP,
		Team: c.Team, TeamOwn: c.TeamOwn, TeamPick: c.TeamPick, MyTeam: c.MyTeam}
	if c.RangeS > 0 {
		w.Window = &chatStateWireWin{RangeS: c.RangeS, ToMs: c.WinToMs, Label: stateWindowLabel(c, loc), Explicit: c.RangeExplicit}
	}
	if o := c.Offer; o != nil {
		w.Offer = &chatStateWireOff{Kind: o.Kind, Label: o.Label, At: o.At, RangeS: o.RangeS, ToMs: o.ToMs}
	}
	return w
}

// stateWireEmpty — data-state yayınlanmaz (kapsam yok).
func stateWireEmpty(w chatStateWire) bool {
	return w.Service == "" && w.Env == "" && w.Cluster == "" && w.Window == nil && w.ChannelCode == "" &&
		w.FunctionCode == "" && w.Problem == "" && w.Trace == "" && w.Operation == "" && w.Offer == nil && w.ClientIP == "" && w.Team == ""
}

// chatStateEventKind — v0.10.2325: data-state olayı (yalnız v2 yazıcısına
// ulaşır; v1OnlySink düşürür — chat_stop_event.go v2OnlyEventKinds).
const chatStateEventKind = "state"

// chatStatePatch — istemcinin `context.statePatch`i (v0.10.2325, karar 4
// sözleşmesi; arayüzde düzenleme henüz yok). nil alan dokunmaz; Clear
// listedeki alanları siler. Doğrulama yankı ile aynı kurallar.
type chatStatePatch struct {
	Service *string           `json:"service,omitempty"`
	Env     *string           `json:"env,omitempty"`
	Window  *chatStateWireWin `json:"window,omitempty"`
	Clear   []string          `json:"clear,omitempty"`
}

// applyStatePatch — SAF: geçersiz alan varsa yama BÜTÜNÜYLE reddedilir
// (ok=false) — yarım uygulanmış düzenleme yok.
func applyStatePatch(c ChatContext, p chatStatePatch, svcs, envs []string, now time.Time) (ChatContext, bool) {
	for _, f := range p.Clear {
		switch f {
		case "service":
			c.Service, c.Services, c.Operation, c.Trace = "", nil, "", ""
			c = withoutFocus(c)
		case "env":
			c.Env = ""
		case "window":
			c.RangeS, c.WinToMs, c.WinLabel, c.RangeExplicit = 0, 0, "", false
		case "offer":
			c.Offer = nil
		default:
			return c, false
		}
	}
	if p.Service != nil {
		v := canonicalIn(svcs, *p.Service)
		if v == "" {
			return c, false
		}
		if v != c.Service {
			c.Operation, c.Trace = "", ""
			c = withoutFocus(c)
		}
		c.Service, c.Services = v, nil
	}
	if p.Env != nil {
		v := canonicalIn(envs, *p.Env)
		if v == "" {
			return c, false
		}
		c.Env = v
	}
	if w := p.Window; w != nil {
		if w.RangeS < 60 || w.RangeS > 30*86400 {
			return c, false
		}
		if _, anchored := chatAnchorTime(w.ToMs, now); w.ToMs != 0 && !anchored {
			return c, false
		}
		label := clipRunes(strings.TrimSpace(w.Label), 60)
		if label == "" {
			label = fmtRangeTR(w.RangeS)
		}
		c.RangeS, c.WinToMs, c.WinLabel, c.RangeExplicit = w.RangeS, w.ToMs, label, true
	}
	return c, true
}

// noteCorrection — v0.10.2334 (G): düzeltme ipucu + önceki turun servisi →
// bu turun durumu. Yeni açık ad (ya da eş ad) eskisinden farklıysa düzeltme
// hemen bilinir; ad yoksa eski servis DEVRALINMAZ ve tur sonunda okunan
// servis yeni varlık olur (finalize). prev: TTL süzülmüş önceki durum.
func (t *chatStateTurn) noteCorrection(res *stateResolveOut, prev ChatContext, msgs []copilot.ChatMessage, svcs, envs []string, hasPrior bool) {
	t.addrMarked = res.AddressMarked
	if hasPrior && prev.Service != "" && len(msgs) > 0 && correctionCue(msgs[len(msgs)-1].Text) {
		phrase := aliasPhraseOf(previousUserText(msgs), svcs, envs)
		switch {
		case res.ServiceSet && !strings.EqualFold(res.Next.Service, prev.Service):
			t.corr = &chatCorrection{Phrase: phrase, Wrong: prev.Service, Right: res.Next.Service}
		case !res.ServiceSet:
			res.InheritService = false
			res.Next.Service, res.Next.Services, res.Next.Operation, res.Next.Trace = "", nil, "", ""
			res.Next = withoutFocus(res.Next)
			t.corr = &chatCorrection{Phrase: phrase, Wrong: prev.Service}
		}
		if t.corr != nil {
			t.avoid = prev.Service
		}
	}
	if a := res.Alias; a != nil {
		t.st.aliasService = res.Next.Service
		if t.avoid == "" {
			t.avoid = svcIDName(a.Not)
		}
	}
}

// pickerKeepsWindow — SAF (v0.10.2543): devralınacak pencere seçicinin aralığına yol verir mi.
// Yalnız devralma varken, soruda açık pencere yokken ve seçici gerçekten bir aralık gönderdiyse.
func pickerKeepsWindow(windowSet, inheritWindow, rangePicked bool, rangeS int64) bool {
	return inheritWindow && !windowSet && rangePicked && rangeS > 0
}
