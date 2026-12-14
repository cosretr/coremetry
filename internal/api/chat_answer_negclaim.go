package api

// chat_answer_negclaim.go — v0.10.2535 (docs/cosre/chat-improvement-audit.md
// §3 "Olumsuz iddia denetlenmiyor", dilim 4; operatör kararı 3: önce yalnız
// kayıt). Doğrulayıcı sayı ve kimlik denetliyor, YOKLUK iddiasını değil:
// model "hata yok" derken turun araç sonucu boş, kısmi, kırpık ya da
// kaynağa hiç erişilememiş olabiliyordu.
//
// Akış (ikinci geçiş YOK; doğrulayıcının toplayıcısı üstünde):
//   - araç sonucu toplanırken (answerVerifyTurn.addTool / addConversation)
//     her sonucun kaynak durumu negSourcesOf ile çıkarılır (SAF);
//   - kayıt defer'inde (answerVerifyTurn.finish) döngü kademesinin model
//     metninde olumsuz iddia aranır (negClaimFind, SAF, dar kalıp) ve
//     kaynak durumlarıyla karşılaştırılır (negClaimJudge, SAF); verify
//     kolonuna " neg=ok" ya da " neg=flag:<kaynak>:<neden>" eklenir;
//   - `on` kipinde cevap dikişi (answer_seam.go answer) dayanaksız iddiada
//     cevabın sonuna TEK dipnot cümlesi yazar. shadow / off: cevap bayt aynı.
//
// Karar (negClaimJudge):
//   - iddianın ilgili kaynağı: "log" iddiası → log kaynakları; "hata /
//     sorun / problem / anomali / exception" → turun bütün kaynakları;
//   - ilgili sonuçlardan EN AZ BİRİ koşmuş, tam ve hatasızsa (boş dahil)
//     iddia dayanaklıdır — şüphede işaretlenmez (shadow sayacı şişmesin);
//   - hiçbiri temiz değilse işaretlenir, neden en kısıtlayıcı olandır:
//     error (hata / erişilemedi / yetki / süre) > scope_empty (süzgeçsiz
//     yoklamada bu kapsamda HİÇ log yok) > partial (kısmi / gecikmiş /
//     uygulanamayan süzgeç) > truncated (limit / hasMore);
//   - ilgili hiçbir sonuç yoksa (araç koşmamış) neden "none".
//
// Yalnız döngü kademesi denetlenir: guided kanıtı sunucunun okuduğu bloktur
// (yapısal kaynak durumu yok), genel cevap zaten "veriye dayanmıyor" notu
// taşır. v1'de toplayıcı ve dikiş yok.

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/sourcestate"
)

// negSourcesMax — tur başına tutulan kaynak durumu tavanı (bellek).
const negSourcesMax = 256

// Kaynak türleri (iddia eşlemesi + dipnot adı).
const (
	negKindLogs    = "logs"
	negKindTraces  = "traces"
	negKindMetrics = "metrics"
	negKindOther   = "other"
	negKindAny     = "any" // iddia: bütün kaynaklar
)

// Kaynak durumları (karar önceliği negReasonRank).
const (
	negClean      = "clean"
	negError      = "error"
	negScopeEmpty = "scope_empty"
	negPartial    = "partial"
	negTruncated  = "truncated"
	negNone       = "none" // ilgili araç koşmamış
)

var negReasonRank = map[string]int{negError: 0, negScopeEmpty: 1, negPartial: 2, negTruncated: 3}

// negSource — bir araç sonucundaki tek kaynağın durumu.
type negSource struct {
	Kind  string
	State string
}

// negClaimModeOf — SAF: ayar değeri → kip (boş / bilinmeyen = shadow).
func negClaimModeOf(v string) string {
	if chstore.ValidCosreNegClaim(v) {
		return v
	}
	return chstore.CosreNegClaimShadow
}

// negClaimOn — dipnot anahtarı: v2 VE negativeClaim = on.
func negClaimOn(ctx context.Context) bool {
	return cosreV2Marked(ctx) && negClaimModeOf(chstore.CurrentCosreConversation().NegativeClaim) == chstore.CosreNegClaimOn
}

// ── kaynak durumu (SAF) ──────────────────────────────────────────────────

// negKindOf — SAF: kaynak adı (sourcestate.Status.Source) ya da araç adı → tür.
func negKindOf(name string) string {
	n := strings.ToLower(name)
	switch {
	case strings.Contains(n, "log"):
		return negKindLogs
	case strings.Contains(n, "trace"), strings.Contains(n, "span"):
		return negKindTraces
	case strings.Contains(n, "metric"):
		return negKindMetrics
	}
	return negKindOther
}

// negStatusState — SAF: sourcestate durumu (+ bayraklar) → karar durumu.
func negStatusState(state string, flags []string) string {
	all := append([]string{state}, flags...)
	worst := negClean
	for _, f := range all {
		var s string
		switch sourcestate.State(f) {
		case sourcestate.OK, sourcestate.Empty:
			continue
		case sourcestate.Partial, sourcestate.Delayed:
			s = negPartial
		case sourcestate.Truncated:
			s = negTruncated
		default:
			if !(sourcestate.Status{State: sourcestate.State(f)}).Usable() {
				s = negError
			}
		}
		if s != "" && (worst == negClean || negReasonRank[s] < negReasonRank[worst]) {
			worst = s
		}
	}
	return worst
}

// negEnvelope — araç zarflarının durum taşıyan alanları (cosreResult +
// eski zarfların üst düzey bayrakları).
type negEnvelope struct {
	Tool      string          `json:"tool"`
	OK        *bool           `json:"ok"`
	Error     json.RawMessage `json:"error"`
	Partial   bool            `json:"partial"`
	Truncated bool            `json:"truncated"`
	Data      *struct {
		HasMore    bool     `json:"hasMore"`
		Truncated  bool     `json:"truncated"`
		Partial    bool     `json:"partial"`
		Unapplied  []string `json:"unapplied"`
		ScopeCheck *struct {
			HasLogs *bool `json:"hasLogs"`
		} `json:"scopeCheck"`
	} `json:"data"`
}

// negSourcesOf — SAF: bir araç sonucunun kaynak durumları. Hata sonucu tek
// "error"; JSON değilse (ya da durum taşımıyorsa) tek "clean" — araç koştu,
// tam okundu varsayılır (şüphede işaretlenmez). Ayrıştırılamayan JSON
// (kırpık kopya) nil: ne temizler ne işaretler.
func negSourcesOf(tool, content string, isErr bool) []negSource {
	kind := negKindOf(tool)
	if isErr {
		return []negSource{{Kind: kind, State: negError}}
	}
	c := strings.TrimSpace(content)
	if !strings.HasPrefix(c, "{") {
		return append([]negSource{{Kind: kind, State: negClean}}, negTextLogSources(c)...)
	}
	var env negEnvelope
	if json.Unmarshal([]byte(c), &env) != nil {
		return nil
	}
	// zarf düzeyi durum: cosreResult (ok / error / data) ve üst düzey bayraklar
	top := negClean
	worse := func(s string) {
		if top == negClean || negReasonRank[s] < negReasonRank[top] {
			top = s
		}
	}
	if (env.OK != nil && !*env.OK) || (len(env.Error) > 0 && string(env.Error) != "null") {
		worse(negError)
	}
	if env.Partial {
		worse(negPartial)
	}
	if env.Truncated {
		worse(negTruncated)
	}
	if d := env.Data; d != nil {
		if d.ScopeCheck != nil && d.ScopeCheck.HasLogs != nil && !*d.ScopeCheck.HasLogs {
			worse(negScopeEmpty)
		}
		if d.Partial || len(d.Unapplied) > 0 {
			worse(negPartial)
		}
		if d.HasMore || d.Truncated {
			worse(negTruncated)
		}
	}
	srcs := stepSourceStatuses(c)
	if len(srcs) == 0 {
		return []negSource{{Kind: kind, State: top}}
	}
	out := make([]negSource, 0, len(srcs))
	for _, s := range srcs {
		k := negKindOf(s.Source)
		if k == negKindOther {
			k = kind
		}
		st := negStatusState(s.State, s.Flags)
		if top != negClean && (st == negClean || negReasonRank[top] < negReasonRank[st]) {
			st = top
		}
		out = append(out, negSource{Kind: k, State: st})
	}
	return out
}

// negTextLogMarkers — sunucunun düz metin kanıt demetindeki log okuması
// bölümleri (chat_trace_drill.go renderTraceDrillLogsScaledTR) → durum.
// Sıra önemli: okunamadı cümleleri önce.
var negTextLogMarkers = []struct{ marker, state string }{
	{"Loglar OKUNAMADI (", negError},
	{"Loglar: log deposu yapılandırılmamış", negError},
	{"O TRACE'LERİN LOGLARI (", negClean},
}

// negTextLogCapNote — log okuması kayıt tavanına ulaştı (kırpık).
const negTextLogCapNote = "kayıt tavanına ulaştı"

// negTextLogSources — SAF (v0.10.2634): düz metin kanıt demetinin (sunucunun
// önden okuyup döngüye TEK sonuç olarak tohumladığı `guided_prefetch` /
// `operation_prefetch`) içindeki log okumaları.
//
// 30 günlük prod kaydı (2026-11-13 → 12-13): olumsuz iddia denetimi 24 turda
// koştu, 8'ini `logs:none` ile işaretledi; sekizinde de model "bu trace
// id'lerine bağlı log kaydı yok" diyordu ve o okumayı sunucu aynı turda
// yapmıştı (trace_drill_logs adımı). Demet tek metin sonuç olduğu için
// içindeki log okuması kaynak sayılmıyor, iddia "araç koşmadı" görünüyordu.
func negTextLogSources(c string) []negSource {
	var out []negSource
	for _, m := range negTextLogMarkers {
		if !strings.Contains(c, m.marker) {
			continue
		}
		st := m.state
		if st == negClean && strings.Contains(c, negTextLogCapNote) {
			st = negTruncated
		}
		out = append(out, negSource{Kind: negKindLogs, State: st})
	}
	return out
}

// ── iddia tespiti (SAF) ──────────────────────────────────────────────────

var (
	// negClaimRe — dar kalıp: (isim + Türkçe ek) [en çok iki dolgu sözcüğü]
	// olumsuzluk. Önü harf / rakam / alt çizgi değil ("search_logs",
	// "katalog" yakalanmaz); arkası harf değil ("login" yakalanmaz).
	negClaimRe = regexp.MustCompile(`(?:^|[^\p{L}\p{N}_])` +
		`(hata(?:sı|lar|ları)?|sorun(?:u|lar|ları)?|problem(?:i|ler|leri)?|anomali(?:si|ler|leri)?|` +
		`log(?:u|lar|ları|['’](?:u|lar|ları))?|exception(?:lar|ları|['’](?:lar|ları))?|istisna(?:sı|lar|ları)?)` +
		`(?:\s+(?:kaydı|kayıt|kayıtları|izi|belirtisi|bulgusu|satırı|satırları|mesajı|da|de|bir|görünür)){0,2}` +
		`\s+(yok|yoktur|görünmüyor|görülmüyor|bulunamadı|bulunmuyor|bulunmadı|bulunmamaktadır|tespit edilmedi|gözlenmedi|gözlemlenmedi|rastlanmadı)` +
		`(?:$|[^\p{L}])`)
	// negQuoteRe — alıntı aralıkları (çift tırnak, akıllı tırnak, köşeli tırnak).
	negQuoteRe = regexp.MustCompile(`"[^"\n]*"|“[^”\n]*”|«[^»\n]*»`)
	// negInlineCodeRe — satır içi kod.
	negInlineCodeRe = regexp.MustCompile("`+[^`\n]*`+")
)

// negClaimHedges — cümlede geçerse iddia sayılmaz: olumsuzluğun
// olumsuzu, istisna ("X dışında sorun yok"), modelin kendi çekincesi.
var negClaimHedges = []string{
	"değil", "dışında", "haricinde", "hariç", "diyemem", "diyemeyiz", "denemez", "söylenemez",
	"anlamına gelmez", "erişilemedi", "okunamadı", "kısmi", "eksik", "doğrulanamadı", "bilinmiyor",
}

// negClaimFind — SAF: model metnindeki olumsuz iddianın kaynak türü
// (negKindLogs ya da negKindAny); yoksa "". Kod çiti, satır içi kod,
// alıntı (">" satırı ve tırnak içi) ve soru cümlesi denetlenmez. Birden
// çok iddiada log iddiası önce gelir (ilgili kaynak daha dar).
func negClaimFind(text string) string {
	var plain strings.Builder
	fence := ""
	for _, ln := range strings.SplitAfter(text, "\n") {
		t := strings.TrimLeft(ln, " \t")
		if fence != "" {
			if strings.HasPrefix(t, fence) {
				fence = ""
			}
			plain.WriteString("\n")
			continue
		}
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			fence = t[:3]
			plain.WriteString("\n")
			continue
		}
		if strings.HasPrefix(t, ">") {
			plain.WriteString("\n")
			continue
		}
		plain.WriteString(ln)
	}
	s := negInlineCodeRe.ReplaceAllString(plain.String(), " ")
	s = negQuoteRe.ReplaceAllString(s, " ")
	found := ""
	for _, sp := range seamSentences(s) {
		sent := s[sp[0]:sp[1]]
		if strings.Contains(sent, "?") {
			continue
		}
		f := seamFold(sent)
		hedged := false
		for _, h := range negClaimHedges {
			if strings.Contains(f, h) {
				hedged = true
				break
			}
		}
		if hedged {
			continue
		}
		for _, m := range negClaimRe.FindAllStringSubmatch(f, -1) {
			if strings.HasPrefix(m[1], "log") {
				return negKindLogs
			}
			found = negKindAny
		}
	}
	return found
}

// ── karar (SAF) ──────────────────────────────────────────────────────────

// negVerdict — turun olumsuz iddia kararı.
type negVerdict struct {
	Claim   bool
	Flagged bool
	Kind    string // işaretlenen kaynağın türü
	Reason  string // negError | negScopeEmpty | negPartial | negTruncated | negNone
}

// negClaimJudge — SAF: iddia türü + turun kaynak durumları → karar.
func negClaimJudge(claim string, srcs []negSource) negVerdict {
	if claim == "" {
		return negVerdict{}
	}
	v := negVerdict{Claim: true}
	worst := negSource{}
	for _, s := range srcs {
		if claim == negKindLogs && s.Kind != negKindLogs {
			continue
		}
		if s.State == negClean {
			return v // ilgili kaynak en az bir kez tam okundu: dayanaklı
		}
		if worst.State == "" || negReasonRank[s.State] < negReasonRank[worst.State] {
			worst = s
		}
	}
	v.Flagged = true
	if worst.State == "" {
		v.Kind, v.Reason = claim, negNone
		return v
	}
	v.Kind, v.Reason = worst.Kind, worst.State
	return v
}

// compact — verify kolonundaki ek: iddia yoksa "", dayanaklıysa " neg=ok",
// değilse " neg=flag:<tür>:<neden>".
func (v negVerdict) compact() string {
	switch {
	case !v.Claim:
		return ""
	case !v.Flagged:
		return " neg=ok"
	}
	return " neg=flag:" + v.Kind + ":" + v.Reason
}

// negKindTR — dipnottaki kaynak adı.
var negKindTR = map[string]string{
	negKindLogs: "log", negKindTraces: "trace", negKindMetrics: "metrik", negKindOther: "veri", negKindAny: "veri",
}

// negReasonTR — dipnottaki neden.
var negReasonTR = map[string]string{
	negError: "erişilemedi", negScopeEmpty: "bu kapsamda hiç log yok", negPartial: "sonuç kısmi",
	negTruncated: "sonuç limite takıldı",
}

// negClaimNoteTR — SAF: `on` kipinin dipnotu (tek cümle; hangi kaynak).
func negClaimNoteTR(v negVerdict) string {
	name := negKindTR[v.Kind]
	if name == "" {
		name = "veri"
	}
	if v.Reason == negNone {
		return "Not: " + name + " kaynağı bu turda okunmadı; 'yok' sonucu kesin değil."
	}
	return "Not: " + name + " kaynağı tam okunamadı (" + negReasonTR[v.Reason] + "); 'yok' sonucu kesin değil."
}

// withNegClaimNote — SAF: dipnot cevabın sonuna (zorla kipinin dipnotundan
// önce; o hep son paragraf kalır). Aynı dipnot ikinci kez yazılmaz.
func withNegClaimNote(text string, v negVerdict) string {
	if !v.Flagged {
		return text
	}
	note := negClaimNoteTR(v)
	t := strings.TrimRight(text, " \t\n")
	if strings.HasSuffix(t, note) {
		return text
	}
	if t == "" {
		return note
	}
	return t + "\n\n" + note
}
