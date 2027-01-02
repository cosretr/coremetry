package api

// chat_context.go — v0.10.478 (CoSRE Telemetry Agent Faz 4, F4-1; audit G9,
// Ek A {{ACTIVE_CONTEXT}}): SUNUCUDA tutulan yapılandırılmış sohbet bağlamı.
// Konuşma başına (kullanıcı + conversation id) Redis'te 24 s TTL; modelin
// hafızasına değil, bir tool çağrısının bağlı olduğu her şey buradan okunur.
//
// Doldurma: (1) her başarılı guided cevabın ardından rotadan (servis / aile /
// namespace / pencere / yalnız-hata / arama anahtarları) — set_context'i
// sunucu kendisi yapar; (2) serbest döngüde set_context / clear_context
// tool'ları (context_tools.go). Okuma: guided router'a VARSAYILAN (ekran
// bağlamı yoksa), serbest döngü prompt'una AKTİF BAĞLAM önsözü, operatöre
// çip. Kural (Ek A): açık ifade > sohbet bağlamı > ekran bağlamı.
//
// Konuşma id'si ilk turda henüz yok (kalıcılık cevaptan sonra id verir).
// v0.10.487 (Astra bulgusu #1 — sızıntı): "_" anahtarı YALNIZ id'siz turların
// köprüsüdür — kısa TTL (10 dk), id gelince oradan devralınır ve SİLİNİR;
// id'li konuşma "_"e ASLA yazmaz. Yeni bir konuşmanın İLK mesajı (tek mesajlık
// geçmiş) "_"i okumaz: önceki thread'in çalışma kümesi yeni thread'e sızmaz.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
)

// ChatContext — yapılandırılmış çalışma kümesi.
type ChatContext struct {
	Cluster   string `json:"cluster,omitempty"`
	Namespace string `json:"namespace,omitempty"`
	Workload  string `json:"workload,omitempty"`
	Service   string `json:"service,omitempty"`
	// Mark — v2: konuşmanın ilk sorusunun izi (chat_explain_loop.go checkBridge).
	Mark string `json:"mark,omitempty"`
	Pod  string `json:"pod,omitempty"`
	// PodService — pod yuvasının bağlı olduğu servis ("" = bilinmiyor);
	// yalnız cosre_conversation.argFill açıkken durum çözücüsü yazar
	// (chat_slots.go resolvePodSlot) → kapalıyken JSON bayt bayt eski.
	PodService string `json:"podService,omitempty"`
	// RangeS — pencere (saniye); RangeExplicit: operatör/tool açıkça koydu
	// (ekran aralığını ezer). Rotadan gelen pencere explicit DEĞİLDİR.
	RangeS        int64 `json:"rangeS,omitempty"`
	RangeExplicit bool  `json:"rangeExplicit,omitempty"`
	ErrorsOnly    bool  `json:"errorsOnly,omitempty"`
	// Skills — v0.10.2501 (loop-first-spec 1.2 madde 5): son döngü-önce
	// alışverişin KENDİ skill kümesi; devam sorusu bunu devralır. Yalnız skill
	// kipi etkin turda yazılır.
	Skills []string `json:"skills,omitempty"`
	// Filters — son aramanın attribute süzgeçleri; SearchText — aranan değer.
	Filters    []chstore.FilterExpr `json:"filters,omitempty"`
	SearchText string               `json:"searchText,omitempty"`
	LastIntent string               `json:"lastIntent,omitempty"`
	// LastRoute — v0.10.479 (F4-2): son cevaplanan rota; takip mutasyonları
	// (chat_followups.go) bunu klonlayıp alan değiştirir.
	LastRoute *guidedRoute `json:"lastRoute,omitempty"`
	UpdatedAt int64        `json:"updatedAt,omitempty"`
	// CodeSticky — v0.10.1465 (chat_code_sticky.go): bu konuşmada kod okundu
	// (açık kod turu ya da başarılı read_source_code / search_code). Konuşmanın
	// ömrü boyunca her tur yerel profile sabitlenir, dış MCP kurulmaz. Çalışma
	// kümesi DEĞİLDİR: Empty / çip / önsöz / get_context görmez, clear_context
	// silmez; yalnız yeni konuşma (yeni kimlik) sıfırlar.
	CodeSticky bool `json:"codeSticky,omitempty"`
	// CodeOffer — v0.10.2540 (chat_code_offer.go): kod inceleme teklifi bu
	// konuşmada çıktı mı / kabul edildi mi. CodeSticky gibi çalışma kümesi
	// DEĞİL; clear_context ve durum TTL'i silmez, yalnız yeni konuşma sıfırlar.
	CodeOffer *codeOfferMark `json:"codeOffer,omitempty"`
	// CodeTargets — v0.10.2542 (chat_code_target.go): bu konuşmada seçilen kod
	// hedefleri (endpoint → servis / depo; depo → proje), ≤8. CodeOffer gibi
	// çalışma kümesi DEĞİL; katalog pinine yazılmaz.
	CodeTargets map[string]codeTarget `json:"codeTargets,omitempty"`
	// Pending — v0.10.1571 (chat_clarify.go): CoSRE'nin düz metinle sorduğu ve
	// cevabını bir SONRAKİ serbest metin turunda beklediği netleştirme sorusu.
	// CodeSticky gibi çalışma kümesi DEĞİLDİR (Empty / çip / önsöz görmez);
	// sonraki tur onu okur ve siler, 10 dk'dan eskisi yok sayılır.
	Pending *chatPendingAsk `json:"pending,omitempty"`
	// SourceChoice — v0.10.2381 (chat_source_ask.go): kullanıcının kaynak
	// sorusuna verdiği son cevap. Aynı soruyu doğuracak sonraki tur 30 dk
	// boyunca sormadan bu kaynağa gider. Pending gibi çalışma kümesi DEĞİLDİR.
	SourceChoice *chatSourceChoice `json:"sourceChoice,omitempty"`
	// GeneralAt — v0.10.2381: son cevap genel bilgi cevabıydı (unix ns). Hemen
	// sonraki serbest metin turu okur ve siler (genel sohbetin devamı kararı).
	GeneralAt int64 `json:"generalAt,omitempty"`
	// TelemetryAt — v0.10.2623: son cevap telemetri araçlarından geldi (unix
	// ns). Hemen sonraki tur kaynak sorusu doğuracaksa sormadan telemetriyle
	// sürer (chat_source_ask.go telemetryFollows). Çalışma kümesi DEĞİLDİR.
	TelemetryAt int64 `json:"telemetryAt,omitempty"`
	// Trace / Operation — v0.10.2138 (router boşlukları D5, YALNIZ v2 yazar;
	// chat_context_subject.go): önceki turun trace'i (32-hex) ve operasyon /
	// endpoint hedefi. Devam sorusu ("bu trace'te", "bu operasyon") ekranda
	// özne yoksa bunları devralır. v1'de hiç yazılmaz → JSON bayt bayt eski.
	Trace     string `json:"trace,omitempty"`
	Operation string `json:"operation,omitempty"`
	// v0.10.2324 (conversation-audit §6.0/§6.1 A, chat_state.go) — konuşma
	// durumu: YALNIZ v2 + cosre_conversation.state açıkken yazılır; v1'de hep
	// boş → JSON bayt bayt eski (D5 emsali). Pencere = RangeS + WinToMs (0 =
	// şimdiye göreli) + WinLabel + RangeExplicit.
	Services []string `json:"services,omitempty"`
	Env      string   `json:"env,omitempty"`
	WinToMs  int64    `json:"winToMs,omitempty"`
	WinLabel string   `json:"winLabel,omitempty"`
	// WinAtMs — göreli pencerenin okunduğu an (unix ms). WinToMs ona eşitse
	// pencere önceki sonuca dönen tur için donduruldu (chat_state_resolve.go).
	WinAtMs int64 `json:"winAtMs,omitempty"`
	// CompareBase — son turun kıyas tabanı; düzeltme turu ("18-22 arası ile bak")
	// yalnız tabanı değiştirir.
	CompareBase  string `json:"compareBase,omitempty"`
	ChannelCode  string `json:"channelCode,omitempty"`
	FunctionCode string `json:"functionCode,omitempty"`
	Problem      string `json:"problem,omitempty"`
	Address      string `json:"address,omitempty"` // sen | siz
	// Team — konuşmanın takımı (chat_team_state.go); TeamOwn: kullanıcının kendi
	// takımı; TeamPick: kartta son görülen seçim (aynı seçim yazılanı ezmez);
	// MyTeam: konuşma başka bir takıma geçtiyse kullanıcının kendi takımı.
	Team     string     `json:"team,omitempty"`
	TeamOwn  bool       `json:"teamOwn,omitempty"`
	TeamPick string     `json:"teamPick,omitempty"`
	MyTeam   string     `json:"myTeam,omitempty"`
	Offer    *chatOffer `json:"offer,omitempty"`  // sunucunun/asistanın önerdiği sonraki adım
	Ledger   []chatFact `json:"ledger,omitempty"` // son turun ≤5 olgusu (kanıt defteri)
	// Grounded — QA 2026-12-19 (answer_verify_carry.go): önceki turların
	// cevabında doğrulayıcıdan geçmiş ölçümler ve adlar ("443 ms", "%8,68"; en yenisi
	// başta, ≤ verifyGroundedMax). Sonraki turda aynı değer yeniden yazılınca
	// "bu turun verisinde bulunamadı" işareti almaz. İstemciye yansımaz.
	Grounded []string `json:"grounded,omitempty"`
	// Focus / TraceErr — servis dışındaki özne ve okunan trace'in hata kaynağı
	// (chat_focus.go).
	Focus    *chatFocus `json:"focus,omitempty"`
	TraceErr string     `json:"traceErr,omitempty"`
	// EchoAt — istemciye son yollanan durumun damgası (data-state updatedAt,
	// unix ms): aynı cümleyle başlayan iki konuşmanın köprüsü karışmasın.
	EchoAt int64 `json:"echoAt,omitempty"`
	// Read — son veri okuyan turun ölçümleri (chat_read_values.go). İstemciye
	// yansımaz; yankıdan kurulan durumda kanıt sayılmaz (noteState).
	Read []string `json:"read,omitempty"`
	// Corrections — v0.10.2334 (G, chat_state_correction.go): bu konuşmanın
	// varlık düzeltmeleri (≤5); aynı deyim konuşmada doğrudan yeni varlığa
	// çözülür, öneri kartı bir kez çıkar. Yalnız v2 + durum açıkken yazılır.
	Corrections []chatCorrection `json:"corrections,omitempty"`
	// ClientIP — v0.10.2356 (investigation-design S2, karar 12): aramanın
	// istemci IP'si (tam adres ya da IPv4 öneki "192.0.2."). Uç nokta mevcut
	// Operation, attribute süzgeçleri mevcut Filters yuvasında durur. Yalnız
	// v2 + durum açıkken yazılır; v1'de boş → JSON bayt bayt eski.
	ClientIP string `json:"clientIp,omitempty"`
	// Suggested — v0.10.2364 (interaction-audit I3, chat_suggestions.go): bu
	// konuşmada gösterilen / cevaplanan çip niyeti anahtarları (≤32); bir daha
	// önerilmez. Yalnız v2 + interaction açıkken yazılır.
	Suggested []string `json:"suggested,omitempty"`
	// ServiceSet — v0.10.2471 (chat_service_pattern.go): servis adı kalıbından
	// ("harvester-*") çözülen küme = konuşmanın kapsamı. Devam soruları aynı
	// kümede koşar; v2 döngüsüne kullanıcı kapsamı olarak iner. Kalıp
	// yazılmadıkça hiç yazılmaz → JSON bayt bayt eski. Çalışma kümesi DEĞİLDİR
	// (Empty / çip / önsöz görmez); ömrü serviceSetTTL.
	ServiceSet *chatServiceSet `json:"serviceSet,omitempty"`
	// Rows / Steps / Picked — v0.10.2472 (chat_turn_rows.go): son turun kartta
	// gösterilen satırları (≤20; tür + ad + kararlı kimlik), araç adımlarının
	// tek satırlık özetleri (≤6) ve sıra sözüyle seçilen satır (1 tabanlı).
	// "ikincisini aç" / "sonuncusu" bunlara çözülür. Yalnız v2 + durum açıkken
	// yazılır → v1 JSON bayt bayt eski. Çalışma kümesi DEĞİLDİR.
	Rows   []chatRow `json:"rows,omitempty"`
	Steps  []string  `json:"steps,omitempty"`
	Picked int       `json:"picked,omitempty"`
	// FleetScope — QA 2026-12-20 (chat_state_resolve.go): son turun kapsamı
	// açıkça tüm servislerdi ("genel", "tüm servisler", "kapsamı kaldır").
	// Service alanı eski servisi tutmaya devam eder (açık geri dönüş için),
	// ama devam turu onu DEVRALMAZ — "aynı aramayı daha uzun süreyle
	// tekrarla" önceki turun takım / tüm servis kapsamında koşar. Yeni açık
	// servis anması siler. Yalnız v2 + durum açıkken yazılır.
	FleetScope bool `json:"fleetScope,omitempty"`
}

func (c ChatContext) Empty() bool {
	return c.Cluster == "" && c.Namespace == "" && c.Workload == "" && c.Service == "" && c.Pod == "" &&
		c.RangeS == 0 && !c.ErrorsOnly && len(c.Filters) == 0 && c.SearchText == ""
}

const chatContextTTL = 24 * time.Hour

// chatContextBridgeTTL — v0.10.487: id'siz köprü anahtarının ("_") ömrü.
const chatContextBridgeTTL = 10 * time.Minute

func chatContextKey(user, conv string) string {
	if conv == "" {
		conv = "_"
	}
	return "copilot:ctx:" + user + ":" + conv
}

// chatBridgeKey — kimliksiz turun anahtarı. v2'de konuşma izi taşır: kullanıcı
// başına tek köprü, başka sekmedeki konuşmayla eziliyordu.
func chatBridgeKey(user, mark string) string {
	if mark == "" {
		return chatContextKey(user, "")
	}
	return chatContextKey(user, "_:"+mark)
}

// chatContextState — istek ömrü boyunca ctx'te taşınan durum.
type chatContextState struct {
	user, conv string
	ctx        ChatContext
	dirty      bool
	// bridged — v0.10.487: id'li konuşma bağlamı "_" köprüsünden devraldı;
	// flush köprüyü siler (başka konuşmaya sızmasın).
	bridged bool
	// bridge — v2: kimliksiz köprünün konuşma izi ("" = ortak "_" anahtarı).
	bridge string
	// codeRead / codeLockSent — v0.10.1465 (chat_code_sticky.go): bu turda kod
	// okundu ya da konuşma zaten yapışkan (flush CodeSticky'yi yazar ve TTL'i
	// tazeler); code-lock olayı tur başına bir kez yayınlandı. Atomik: işaret
	// araç handler'ından konur.
	codeRead     atomic.Bool
	codeLockSent atomic.Bool
	// fromClient — v0.10.2324 (chat_state.go, karar 2): durum Redis'siz
	// kurulumda istemcinin yankısından geldi; doğrulayıcı kanıtı OLAMAZ.
	fromClient bool
	// aliasService — v0.10.2334 (G): bu turda servis konuşmanın eş adından
	// çözüldü; o ad doğrulayıcı kanıtı DEĞİLDİR (eşleme kanıta dokunmaz).
	aliasService string
}

type chatCtxKey struct{}

func ctxWithChatContext(ctx context.Context, st *chatContextState) context.Context {
	return context.WithValue(ctx, chatCtxKey{}, st)
}

func chatContextFromCtx(ctx context.Context) *chatContextState {
	st, _ := ctx.Value(chatCtxKey{}).(*chatContextState)
	return st
}

// loadChatContext — kullanıcı + konuşma için bağlam (yoksa boş).
// firstTurn: geçmişte tek mesaj var (yeni konuşmanın ilk turu) — "_" köprüsü
// OKUNMAZ. conv boş + takip turu → "_"; conv dolu → kendi anahtarı, yoksa "_"
// köprüsünden devralır (bridged) ve flush köprüyü siler.
func (s *Server) loadChatContext(ctx context.Context, conv string, firstTurn bool) *chatContextState {
	return s.loadChatContextFor(ctx, conv, firstTurn, "")
}

// loadChatContextFor — mark: konuşmanın izi (v2; conversationMark), köprü yalnız o
// konuşmanındır.
func (s *Server) loadChatContextFor(ctx context.Context, conv string, firstTurn bool, mark string) *chatContextState {
	user := ""
	if claims := auth.FromContext(ctx); claims != nil {
		user = claims.UserID
	}
	st := &chatContextState{user: user, conv: strings.TrimSpace(conv), bridge: mark}
	if user == "" || s.cache == nil {
		return st
	}
	read := func(key string) (ChatContext, bool) {
		if b, ok, _ := s.cache.Get(ctx, key); ok && len(b) > 0 {
			var c ChatContext
			if json.Unmarshal(b, &c) == nil {
				return c, true
			}
		}
		return ChatContext{}, false
	}
	if st.conv != "" {
		if c, ok := read(chatContextKey(user, st.conv)); ok {
			st.ctx = c
			return st
		}
		if c, ok := read(chatBridgeKey(user, mark)); ok {
			st.ctx, st.bridged, st.dirty = c, true, true
		}
		return st
	}
	if firstTurn {
		return st
	}
	if c, ok := read(chatBridgeKey(user, mark)); ok {
		st.ctx = c
	}
	return st
}

// flushChatContext — kirliyse yaz: id'li konuşma KENDİ anahtarına (24 s) ve
// köprüden devraldıysa köprüyü siler; id'siz tur yalnız köprüye (10 dk).
func (s *Server) flushChatContext(ctx context.Context, st *chatContextState) {
	if st == nil {
		return
	}
	if st.codeRead.Load() { // v0.10.1465 — yapışkan işaret her turda yeniden yazılır (24 s TTL tazelenir)
		st.ctx.CodeSticky, st.dirty = true, true
	}
	if !st.dirty || st.user == "" || s.cache == nil {
		return
	}
	st.ctx.UpdatedAt = time.Now().UnixNano()
	b, err := json.Marshal(st.ctx)
	if err != nil {
		return
	}
	if st.conv == "" {
		_ = s.cache.Set(ctx, chatBridgeKey(st.user, st.bridge), b, chatContextBridgeTTL)
	} else {
		_ = s.cache.Set(ctx, chatContextKey(st.user, st.conv), b, chatContextTTL)
		if st.bridged {
			_ = s.cache.Del(ctx, chatBridgeKey(st.user, st.bridge))
			st.bridged = false
		}
	}
	st.dirty = false
}

// contextPatchFromRoute — SAF: cevaplanan rotadan bağlam yaması. explicitRange:
// soru açık pencere taşıdı (guidedRangeSExplicit). Boş alanlar dokunmaz.
func contextPatchFromRoute(c ChatContext, route guidedRoute, rangeS int64, explicitRange bool) (ChatContext, bool) {
	before := c
	switch {
	case route.Service != "":
		c.Service = route.Service
	case len(route.Family) == 1:
		c.Service = route.Family[0]
	}
	if route.Intent == guidedNamespaceServices && route.FindQuery != "" && !route.FindList {
		c.Namespace = route.FindQuery
	}
	if route.Intent == guidedFamilyTraces || route.Intent == guidedTraceSearch || route.Intent == guidedSlowTraces || route.Intent == guidedEndpointTraces {
		c.ErrorsOnly = route.TraceErrorsOnly
	}
	if (route.Intent == guidedEndpointCandidates || route.Intent == guidedEndpointTraces) && route.SearchText != "" { // v0.10.688
		c.SearchText = route.SearchText
		c.Filters = nil
	}
	if route.Intent == guidedTraceSearch && route.SearchText != "" {
		c.SearchText = route.SearchText
		c.Filters = nil
		for _, k := range route.SearchKeys {
			if len(route.OracleCodes) > 0 { // v0.10.1133 — değer operasyon adı değil, çevrilen KOD(lar)
				c.Filters = append(c.Filters, oracleCodeFilter(k, route.OracleCodes))
				continue
			}
			c.Filters = append(c.Filters, chstore.FilterExpr{Key: k, Op: "=", Values: []string{route.SearchText}})
		}
	}
	// v0.10.819 — cevap-yalnız niyetler (konu dışı sınır, yol tarifi) pencereyi
	// ve son rotayı DEĞİŞTİRMEZ: LastRoute'a yazılsalardı "son 1 saate genişlet"
	// takibi sınırı/yol tarifini yeniden oynatır, sentezlenen pencere operatörün
	// açık penceresini ezerdi (çelişkili inceleme 2026-09-19). Servis yaması kalır.
	answerOnly := route.Intent == guidedOffTopic || route.Intent == guidedHowTo
	if rangeS > 0 && !answerOnly {
		c.RangeS = rangeS
		if explicitRange {
			c.RangeExplicit = true
		}
	}
	if route.Intent != guidedNone && !answerOnly {
		c.LastIntent = string(route.Intent)
		lr := route
		c.LastRoute = &lr
	}
	return c, !chatContextEqual(before, c)
}

func chatContextEqual(a, b ChatContext) bool {
	a.UpdatedAt, b.UpdatedAt = 0, 0
	ab, _ := json.Marshal(a)
	bb, _ := json.Marshal(b)
	return string(ab) == string(bb)
}

// applyContextPatch — SAF: tool'un yaması (map) → bağlam; bilinmeyen alan
// hata (model alan uydurmasın).
func applyContextPatch(c ChatContext, patch map[string]any) (ChatContext, error) {
	for k, v := range patch {
		switch k {
		case "cluster", "namespace", "workload", "service", "pod", "search_text":
			s, ok := v.(string)
			if !ok {
				return c, fmt.Errorf("%s: metin olmalı", k)
			}
			s = strings.TrimSpace(s)
			switch k {
			case "cluster":
				c.Cluster = s
			case "namespace":
				c.Namespace = s
			case "workload":
				c.Workload = s
			case "service":
				c.Service = s
			case "pod":
				c.Pod = s
			case "search_text":
				c.SearchText = s
			}
		case "range_s":
			f, ok := v.(float64)
			if !ok || f < 60 || f > 30*86400 {
				return c, fmt.Errorf("range_s: 60…2592000 saniye")
			}
			c.RangeS, c.RangeExplicit = int64(f), true
		case "errors_only":
			b, ok := v.(bool)
			if !ok {
				return c, fmt.Errorf("errors_only: boolean")
			}
			c.ErrorsOnly = b
		case "filters":
			raw, _ := json.Marshal(v)
			var fs []chstore.FilterExpr
			if err := json.Unmarshal(raw, &fs); err != nil {
				return c, fmt.Errorf("filters: %v", err)
			}
			if err := chstore.ValidateFilters(fs); err != nil {
				return c, fmt.Errorf("filters: %v", err)
			}
			c.Filters = fs
		default:
			return c, fmt.Errorf("bilinmeyen bağlam alanı %q (cluster, namespace, workload, service, pod, range_s, errors_only, filters, search_text)", k)
		}
	}
	return c, nil
}

// clearContextFields — SAF: alan listesi boşsa hepsi.
func clearContextFields(c ChatContext, fields []string) (ChatContext, error) {
	if len(fields) == 0 {
		return ChatContext{CodeSticky: c.CodeSticky, Pending: c.Pending, CodeOffer: c.CodeOffer, CodeTargets: c.CodeTargets}, nil // v0.10.1465 — yapışkan kod işareti çalışma kümesi değil; v0.10.1571 — bekleyen soru da
	}
	for _, f := range fields {
		switch strings.TrimSpace(f) {
		case "cluster":
			c.Cluster = ""
		case "namespace":
			c.Namespace = ""
		case "workload":
			c.Workload = ""
		case "service":
			c.Service = ""
		case "pod":
			c.Pod, c.PodService = "", ""
		case "range_s", "range":
			c.RangeS, c.RangeExplicit = 0, false
		case "errors_only":
			c.ErrorsOnly = false
		case "filters":
			c.Filters = nil
		case "search_text":
			c.SearchText = ""
		default:
			return c, fmt.Errorf("bilinmeyen bağlam alanı %q", f)
		}
	}
	return c, nil
}

// chatContextPreambleTR — serbest döngü prompt önsözü (ekran bağlamının
// ikizi; Ek A ACTIVE_CONTEXT). Boşsa boş dize.
func chatContextPreambleTR(c ChatContext) string {
	if c.Empty() && c.Trace == "" && c.Operation == "" { // v0.10.2138 — v2 özne alanları (v1'de hep boş)
		return ""
	}
	var b strings.Builder
	b.WriteString("AKTİF SOHBET BAĞLAMI — önceki turlarda çözülen çalışma kümesi (set_context ile güncellenir):\n")
	if c.Cluster != "" {
		fmt.Fprintf(&b, "- cluster: %s\n", c.Cluster)
	}
	if c.Namespace != "" {
		fmt.Fprintf(&b, "- namespace: %s\n", c.Namespace)
	}
	if c.Workload != "" {
		fmt.Fprintf(&b, "- workload: %s\n", c.Workload)
	}
	if c.Service != "" {
		fmt.Fprintf(&b, "- servis: %s\n", c.Service)
	}
	if c.Pod != "" {
		fmt.Fprintf(&b, "- pod: %s\n", c.Pod)
	}
	if c.Operation != "" { // v0.10.2138 — yalnız v2 yazar
		fmt.Fprintf(&b, "- operasyon: %s\n", c.Operation)
	}
	if c.Trace != "" { // v0.10.2138 — yalnız v2 yazar
		fmt.Fprintf(&b, "- trace: %s\n", c.Trace)
	}
	if c.RangeS > 0 {
		fmt.Fprintf(&b, "- zaman aralığı: %s (range_s=%d)\n", fmtRangeTR(c.RangeS), c.RangeS)
	}
	if c.ErrorsOnly {
		b.WriteString("- yalnız hatalı trace'ler\n")
	}
	if c.SearchText != "" {
		fmt.Fprintf(&b, "- aranan değer: %q\n", c.SearchText)
	}
	if len(c.Filters) > 0 {
		fb, _ := json.Marshal(c.Filters)
		fmt.Fprintf(&b, "- süzgeçler: %s\n", string(fb))
	}
	b.WriteString("\"onun içinde\", \"bu servisin\", \"aynı filtreyle\", \"son 1 saate genişlet\", \"sadece hatalı olanlar\" gibi ifadeler BU kümeyi değiştirir, sıfırdan başlamaz.\n\n") // v0.10.1324 — yalnız ilk cümle: "konu değişirse pencereyi koru" ve set_context kuralı döngü çekirdeğinin BAĞLAM KURALLARI'nda zaten var; "Boş argümanı buradan doldur …" emri kalktı (kapsamı sunucu uygular)
	return b.String()
}

// chatContextChipTR — operatöre görünen özet.
func chatContextChipTR(c ChatContext, loc *time.Location) string {
	if c.Empty() {
		return ""
	}
	var parts []string
	for _, p := range []string{c.Cluster, c.Namespace, c.Workload, c.Service, c.Pod} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	if c.RangeS > 0 {
		parts = append(parts, stateWindowLabel(c, loc)) // v0.10.2480 (E) — geçmişte biten pencere "son N" değil
	}
	if c.ErrorsOnly {
		parts = append(parts, "yalnız hatalı")
	}
	if c.SearchText != "" {
		parts = append(parts, "\""+c.SearchText+"\"")
	}
	return "sohbet bağlamı: " + strings.Join(parts, " · ")
}

// contextToolView — get_context çıktısı (tool JSON şekli).
func contextToolView(c ChatContext) map[string]any {
	out := map[string]any{}
	if c.Cluster != "" {
		out["cluster"] = c.Cluster
	}
	if c.Namespace != "" {
		out["namespace"] = c.Namespace
	}
	if c.Workload != "" {
		out["workload"] = c.Workload
	}
	if c.Service != "" {
		out["service"] = c.Service
	}
	if c.Pod != "" {
		out["pod"] = c.Pod
	}
	if c.RangeS > 0 {
		out["range_s"] = c.RangeS
	}
	if c.ErrorsOnly {
		out["errors_only"] = true
	}
	if len(c.Filters) > 0 {
		out["filters"] = c.Filters
	}
	if c.SearchText != "" {
		out["search_text"] = c.SearchText
	}
	if c.LastIntent != "" {
		out["last_intent"] = c.LastIntent
	}
	return out
}

// chatContextTools — mcptools.Deps kapanışları: tool handler'ları ctx'teki
// state'i okur/yazar; bağlam state'i yoksa (dış MCP çağrısı) dürüst hata.
func (s *Server) chatContextGet(ctx context.Context) (map[string]any, error) {
	st := chatContextFromCtx(ctx)
	if st == nil {
		return nil, fmt.Errorf("sohbet bağlamı yalnız in-app CoSRE sohbetinde tutulur (bu çağrıda konuşma yok)")
	}
	return contextToolView(st.ctx), nil
}

func (s *Server) chatContextSet(ctx context.Context, patch map[string]any) (map[string]any, error) {
	st := chatContextFromCtx(ctx)
	if st == nil {
		return nil, fmt.Errorf("sohbet bağlamı yalnız in-app CoSRE sohbetinde tutulur (bu çağrıda konuşma yok)")
	}
	next, err := applyContextPatch(st.ctx, patch)
	if err != nil {
		return nil, err
	}
	st.ctx, st.dirty = next, true
	return contextToolView(st.ctx), nil
}

func (s *Server) chatContextClear(ctx context.Context, fields []string) (map[string]any, error) {
	st := chatContextFromCtx(ctx)
	if st == nil {
		return nil, fmt.Errorf("sohbet bağlamı yalnız in-app CoSRE sohbetinde tutulur (bu çağrıda konuşma yok)")
	}
	next, err := clearContextFields(st.ctx, fields)
	if err != nil {
		return nil, err
	}
	st.ctx, st.dirty = next, true
	return contextToolView(st.ctx), nil
}

// noteChatContextRoute — başarılı guided cevabın ardından rotadan yama.
func (s *Server) noteChatContextRoute(ctx context.Context, route guidedRoute, rangeS int64, explicitRange bool) {
	st := chatContextFromCtx(ctx)
	if st == nil {
		return
	}
	if next, changed := contextPatchFromRoute(st.ctx, route, rangeS, explicitRange); changed {
		st.ctx, st.dirty = next, true
	}
	if cosreV2Marked(ctx) { // v0.10.2138 — özne (trace) yalnız v2 (chat_context_subject.go)
		st.noteContextSubject(v2SubjectPatch(st.ctx, route))
	}
	if chatStateOn(ctx) && route.Env != "" && !route.EnvInherited { // v0.10.2324 — rotanın açık ortamı durumda (chat_state.go)
		next := st.ctx
		next.Env = route.Env
		st.noteContextSubject(next)
	}
}
