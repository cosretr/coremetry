package api

// chat_detail_route.go — CoSRE sohbeti: AYRINTI DEVRİ. Ayar
// `cosre_conversation.detailRoute` = off | on (varsayılan on; yalnız v2
// turunda okunur, argFill kuralıyla aynı küme). Model çağrısı yok; karar SAF.
//
// Sorun (ChatDetail değerlendirme kümesi, evalset/detail/slots.json): soru,
// guided / niyet kademesinin sabit akışının KARŞILAMADIĞI bir ayrıntı
// taşıyınca ("uyarı logları", "ilk hata logu", "5xx dönen istekler", "bu
// pod'un logları", "healthcheck geçen satırlar hariç", "geçen salı") ön kademe
// yine cevaplıyordu: uyarı soran hata akışını, ilk logu soran son hataları
// alıyordu. Döngü-önce tur (chat_loop_first.go) bu kademeleri zaten atlar;
// devir klasik yolda (döngü-önce kapsam dışı kullanıcı, loopFirst=off, eval
// classicPath) iş görür.
//
// Kural: ayrıntı chat_slots.go'nun niyet yuvalarından (http_status, severity,
// order, text, family; bu dosyayla match / exclude / attr) ve kapsamdan (bu
// turun pod'u: soru, ekran ya da durum; chat_slots_context.go) çıkar; geçmiş
// gün penceresi ("geçen salı", "3 gün önce") pencere bu turda çıpalanmadıysa
// (durum argFill kapalıyken onu yazmaz) ayrıntıdır. Guided rota seçildikten
// SONRA, demet koşmadan ÖNCE detailHonoured tablosuna bakılır: rotanın
// karşılamadığı bir ayrıntı varsa kademe cevaplamaz, tur sonraki kademelere ve
// araç döngüsüne iner (konuşma durumunun yuva önerisi satırıyla). Tabloda
// OLMAYAN rota (how_to, trace_by_id, open_page, takım rotaları …) hiç devretmez:
// blanket bypass yok.
//
// Görünürlük: devredilen turun etkileşim rotası `detail_handover_<yuva>`
// (aisurface rota karakter kümesi; ":" yazılamaz). Döngü-önce tur bu yola
// girmez, rotası loop_first kalır.
//
// Kapalıyken (off) ctx'e hiçbir şey konmaz, hiçbir okuma yapılmaz: yönlendirme,
// istek baytı ve durum bugünküyle aynı (TestDetailRouteOffByteIdentical).

import (
	"context"
	"regexp"
	"strings"
	"time"
	"unicode"

	agentctx "github.com/cilcenk/coremetry/internal/ai/agent/context"
	"github.com/cilcenk/coremetry/internal/chstore"
)

// chatDetailRouteOn — tur kapısı: v2 VE cosre_conversation.detailRoute != off.
func chatDetailRouteOn(ctx context.Context) bool {
	return cosreV2Marked(ctx) && chstore.CurrentCosreConversation().DetailRoute != chstore.CosreArgFillOff
}

// detailHandoverRoutePrefix — devredilen turun rota etiketi öneki.
const detailHandoverRoutePrefix = "detail_handover_"

// Ayrıntı türleri (rota etiketinin soneki; etikete yazılma önceliği kinds()'te).
const (
	detailHTTPStatus   = "http_status"
	detailSeverityWarn = "severity_warn"
	detailSeverityErr  = "severity_error"
	detailOrderOldest  = "order_oldest"
	detailText         = "text"
	detailMatch        = "match"
	detailExclude      = "exclude"
	detailAttr         = "attr"
	detailFamilyPool   = "family_db_pool"
	detailFamilyThread = "family_jvm_threads"
	detailPod          = "pod"
	detailPastDay      = "past_day"
)

// detailHonoured — guided rotası → KARŞILADIĞI ayrıntılar. Tabloda olmayan
// rota devretmez. Gerekçeler:
//   - log_errors yalnız error seviyesi, en yeni satırlar (uyarı / ilk log /
//     metin / hariç tutma süzgeci yok);
//   - log_field ve trace_search metin ve alan=değer süzgeci taşır;
//   - resource_investigation pod hedefi çözer ve JVM thread sayısını çizer
//     (resource_jvm.go jvm_threads); DB havuzu ailesi yok;
//   - db_health span'lerden DB çağrı kırılımıdır (havuz metriği değil);
//   - pod_health servisin pod listesidir (tek pod süzgeci yok);
//   - öteki telemetri demetleri ekrandaki / son pencereyi özetler, ayrıntı
//     süzgeci taşımaz.
var detailHonoured = map[guidedIntent]map[string]bool{
	guidedLogErrors:             {detailSeverityErr: true},
	guidedLogField:              {detailText: true, detailAttr: true},
	guidedTraceSearch:           {detailText: true, detailAttr: true},
	guidedResourceInvestigation: {detailFamilyThread: true, detailPod: true},
	guidedServiceHealth:         {},
	guidedServiceReport:         {},
	guidedServiceHealthcheck:    {},
	guidedProblems:              {},
	guidedRootCause:             {},
	guidedSlowTraces:            {},
	guidedFamilyTraces:          {},
	guidedFamilyHealth:          {},
	guidedEndpointCandidates:    {},
	guidedEndpointTraces:        {},
	guidedPodHealth:             {},
	guidedDBHealth:              {},
	guidedDeployImpact:          {},
	guidedServiceExceptions:     {},
	guidedTopErrorServices:      {},
	guidedTopErrorOps:           {},
}

// detailTurn — turun ayrıntıları (devir kararının girdisi).
type detailTurn struct {
	Slots   chatSlots
	Pod     string // bu turun pod'u (soru, ekran ya da durum); "" = yok
	PastDay string // çıpalanmamış geçmiş gün penceresinin etiketi; "" = yok
}

// kinds — SAF: turun ayrıntı türleri, sabit sırada.
func (d detailTurn) kinds() []string {
	s := d.Slots
	var out []string
	add := func(on bool, k string) {
		if on {
			out = append(out, k)
		}
	}
	add(s.HTTPStatus != "", detailHTTPStatus)
	add(s.Severity == "warn", detailSeverityWarn)
	add(s.Order == "oldest", detailOrderOldest)
	add(s.Text != "" && s.Match == "", detailText)
	add(s.Match != "", detailMatch)
	add(s.Exclude != "", detailExclude)
	add(s.AttrKey != "", detailAttr)
	add(s.Family == "db_pool", detailFamilyPool)
	add(s.Family == "jvm_threads", detailFamilyThread)
	add(d.Pod != "", detailPod)
	add(d.PastDay != "", detailPastDay)
	add(s.Severity == "error", detailSeverityErr) // en genel ayrıntı: etikette en son
	return out
}

// detailUnhonoured — SAF: rotanın karşılamadığı ilk ayrıntı ("" = devir yok).
func detailUnhonoured(intent guidedIntent, d detailTurn) string {
	honoured, listed := detailHonoured[intent]
	if !listed {
		return ""
	}
	for _, k := range d.kinds() {
		if !honoured[k] {
			return k
		}
	}
	return ""
}

type detailTurnKey struct{}

// withDetailTurn — turun ayrıntıları ctx'e (nil = kapalı, ctx aynen).
func withDetailTurn(ctx context.Context, d *detailTurn) context.Context {
	if d == nil {
		return ctx
	}
	return context.WithValue(ctx, detailTurnKey{}, d)
}

func detailTurnFrom(ctx context.Context) *detailTurn {
	d, _ := ctx.Value(detailTurnKey{}).(*detailTurn)
	return d
}

// detailHandover — guided / niyet kademesinin demet öncesi kapısı: rota bu
// turun ayrıntısını karşılamıyorsa true ve etkileşim rotası
// detail_handover_<yuva> olur. Ayrıntı yoksa (kapalı ayar dahil) false.
func detailHandover(ctx context.Context, route guidedRoute) bool {
	d := detailTurnFrom(ctx)
	if d == nil {
		return false
	}
	k := detailUnhonoured(route.Intent, *d)
	if k == "" {
		return false
	}
	chatExchangeFrom(ctx).noteRoute(detailHandoverRoutePrefix + k)
	return true
}

// detailTurnInput — buildDetailTurn'ün SAF girdileri.
type detailTurnInput struct {
	Question string
	Services []string // canlı servis adları (pod adayı servis adı olamaz)
	StatePod string   // durumun bu turda yazdığı pod (soru ya da ekran)
	Page     *agentctx.PageContext
	Pinned   *agentctx.PageContext
	Anchored bool // pencere bu turda mutlak bitişe çıpalandı (durum ya da ekran)
	Now      time.Time
	Loc      *time.Location
}

// buildDetailTurn — SAF: turun ayrıntıları. Pod önceliği: durum > ekran >
// sorudaki pod biçimli tek jeton (doğrulanmadan; yalnız devir kararı için,
// argümana girmez).
func buildDetailTurn(in detailTurnInput) detailTurn {
	d := detailTurn{Slots: extractChatSlots(in.Question)}
	d.Pod = in.StatePod
	if d.Pod == "" {
		d.Pod, _ = pagePod(in.Page, in.Pinned)
	}
	if d.Pod == "" {
		d.Pod = questionPodCandidate(in.Question, in.Services)
	}
	if !in.Anchored {
		norm := quotedTextRe.ReplaceAllString(normalizeGuidedMsg(in.Question), " ")
		loc := in.Loc
		if loc == nil {
			loc = time.UTC
		}
		if w, ok := relativeDayWindow(dropMentionedWords(guidedTokens(norm)), in.Now, loc); ok {
			d.PastDay = w.Label
		}
	}
	return d
}

// turnPod — durumun BU TURDA yazdığı pod (devralınan değil).
func (t *chatStateTurn) turnPod() string {
	if t == nil || t.st == nil || !t.res.PodSet {
		return ""
	}
	return t.st.ctx.Pod
}

// ── yeni niyet yuvaları: match / exclude / attr (chat_slots.go'dan çağrılır) ──

// detailWordCue — SAF: i'den sonraki en çok iki sözcükten biri öneklerden
// biriyle başlıyor mu.
func detailWordCue(words []string, i int, prefixes ...string) bool {
	for j := i + 1; j < len(words) && j <= i+2; j++ {
		for _, p := range prefixes {
			if strings.HasPrefix(words[j], p) {
				return true
			}
		}
	}
	return false
}

var (
	matchAllCues = []string{"kelime", "sözcü", "sozcu", "geçen", "gecen", "içeren", "iceren", "word", "contain"}
	matchAnyCues = []string{"kelime", "sözcü", "sozcu", "biri", "word"}
)

// matchSlot — SAF: "hem A hem B kelimesi geçen" → all_words "A B";
// "A ya da / veya B kelimelerinden biri" → any_word "A B". İşaret sözcüğü
// şart ("hem log hem trace" süzgeç değildir).
func matchSlot(words []string) (match, text string) {
	for i := 0; i+3 < len(words); i++ {
		if words[i] == "hem" && words[i+2] == "hem" && detailWordCue(words, i+3, matchAllCues...) {
			return "all_words", words[i+1] + " " + words[i+3]
		}
		if words[i] == "both" && words[i+2] == "and" && detailWordCue(words, i+3, matchAllCues...) {
			return "all_words", words[i+1] + " " + words[i+3]
		}
	}
	for i := 1; i+1 < len(words); i++ {
		a, b, at := words[i-1], "", i+1
		switch {
		case words[i] == "veya" || words[i] == "yada" || words[i] == "or":
			b = words[i+1]
		case words[i] == "ya" && i+2 < len(words) && words[i+1] == "da":
			b, at = words[i+2], i+2
		default:
			continue
		}
		if detailWordCue(words, at, matchAnyCues...) {
			return "any_word", a + " " + b
		}
	}
	return "", ""
}

// excludeNouns — "X geçen satırlar hariç" kalıbında atlanan isimler.
var excludeNouns = map[string]bool{"satır": true, "satir": true, "satırlar": true, "satirlar": true, "satırları": true,
	"loglar": true, "logları": true, "loglari": true, "log": true, "kayıtlar": true, "kayıtları": true, "lines": true, "logs": true}

// excludeVerbs — "X geçen / içeren satırlar hariç".
var excludeVerbs = map[string]bool{"geçen": true, "gecen": true, "içeren": true, "iceren": true, "olan": true}

// excludeSlot — SAF: "X geçen satırlar hariç" / "X hariç" / "excluding X" /
// "except X" → X (tek sözcük).
func excludeSlot(words []string) string {
	for i, w := range words {
		switch w {
		case "hariç", "haric":
			j := i - 1
			for j >= 0 && excludeNouns[words[j]] {
				j--
			}
			if j >= 0 && excludeVerbs[words[j]] {
				j--
			}
			if j >= 0 && !excludeNouns[words[j]] && !excludeVerbs[words[j]] {
				return words[j]
			}
		case "excluding", "except":
			if i+1 < len(words) {
				return words[i+1]
			}
		}
	}
	return ""
}

// attrKeyRe — noktalı öznitelik anahtarı ("tenant.id", "payment.method").
var attrKeyRe = regexp.MustCompile(`^[a-z_][a-z0-9_]*(\.[a-z0-9_]+)+$`)

// attrValueWords — anahtarla değer arasındaki bağlaç.
var attrValueWords = map[string]bool{"değeri": true, "degeri": true, "is": true, "eşit": true, "esit": true, "=": true}

// attrSlot — SAF: "<anahtar> değeri <değer>" / "<anahtar>=<değer>" (anahtar
// noktalı olmalı). Değer sorudaki yazımıyla (büyük / küçük harf korunur).
func attrSlot(q string) (key, val string) {
	orig := attrFields(q)
	low := make([]string, len(orig))
	for i, w := range orig {
		low[i] = normalizeGuidedMsg(w)
	}
	for i, w := range low {
		if k, v, ok := strings.Cut(w, "="); ok && attrKeyRe.MatchString(k) && v != "" {
			_, ov, _ := strings.Cut(orig[i], "=")
			return k, ov
		}
		if attrKeyRe.MatchString(w) && i+2 < len(low) && attrValueWords[low[i+1]] {
			return w, orig[i+2]
		}
	}
	return "", ""
}

// attrFields — sorunun sözcükleri: boşlukla bölünür, baş / sondaki noktalama
// ve kesme ekleri ("kart'ı") atılır; "=" ayrı sözcük olabilir.
func attrFields(q string) []string {
	var out []string
	for _, w := range strings.Fields(q) {
		if i := strings.IndexAny(w, "'’"); i > 0 {
			w = w[:i]
		}
		w = strings.TrimFunc(w, func(r rune) bool { return unicode.IsPunct(r) && r != '=' })
		if w != "" {
			out = append(out, w)
		}
	}
	return out
}
