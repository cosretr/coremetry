package api

// chat_ungrounded_retry.go — 2026-12-17 (prod dışa aktarımı, operatör onayı):
// veri okumadan yazılmış rakamlı cevap teslim edilmez, bir kez yeniden istenir.
//
// Prod örneği: "bu endpointte ortalama süreleri tablo olarak çıkart" devam
// sorusunda model hiç araç çağırmadı, sayıları önceki cevabın metninden yazdı;
// kullanıcı "†" işaretli ve "⚠ Kaynak: hiçbir telemetri aracı çağrılmadı"
// notlu bir tablo aldı. Not doğruydu ama sorunun cevabı değildi: aracı
// çağırmak bir tur ötedeydi.
//
// Şimdi döngünün cevap turunda, bu alışverişte hiçbir veri okunmamışken cevap
// kanıtta olmayan en az ungroundedMinClaims ölçüm taşıyorsa model bir ek tur
// alır: kendi taslağını ve hangi değerlerin okunmadığını görür, aracı çağırır
// ya da o değerleri yazmadan cevaplar. Araç kataloğu ve bütçe aynıdır; hak
// alışveriş başına BİR.
//
// Emniyet: ek tur hiçbir zaman bugünkünden kötü bitmez. Sonraki tur hata
// verir, süreye takılır ya da boş dönerse ilk cevap bugünkü gibi (işaretli)
// teslim edilir (restore).
//
// Kapı: v2 + doğrulama "enforce" (varsayılan). Doğrulama gölgede ya da
// kapalıyken davranış aynen. Karar doğrulayıcının sayısından çıkar; model adı
// okunmaz.

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/ai/provider"
	"github.com/cilcenk/coremetry/internal/copilot"
)

const (
	// ungroundedMinClaims — ek turu başlatan en az farklı ölçüm. Tek sayı
	// ("istersen 20 trace daha çekeyim") ek tur doğurmaz.
	ungroundedMinClaims = 2
	// ungroundedMinTime — ek tur için alışverişte kalması gereken süre.
	ungroundedMinTime = 30 * time.Second
	// chatUngroundedRetryLabel — operatörün gördüğü adım satırı.
	chatUngroundedRetryLabel = "cevaptaki değerler bu turda okunmamış — veriden yeniden isteniyor"
)

// ungroundedNoReadTools — başarılı dönse de ölçüm okumayan araçlar: çizim,
// bağlantı ve ad çözümü.
var ungroundedNoReadTools = map[string]bool{"render_chart": true, "build_link": true,
	"resolve_entity": true, "resolve_business_code": true, "resolve_oracle_operation": true}

// ungroundedRetry — alışverişin tek ek tur hakkı ve saklanan ilk cevap.
type ungroundedRetry struct {
	used  bool
	draft *copilot.ChatTurn
	// served — ikinci deneme de okumadı, sunucu kendisi okudu (chat_unread_fallback.go).
	served bool
}

// ungroundedIn — kararın girdisi.
type ungroundedIn struct {
	Turn        copilot.ChatTurn
	Tools       []string // veri döndüren + tohumlanmış araçlar
	Round, Max  int
	CallsLeft   int
	HasSpecs    bool
	CodeTurn    bool
	ApprovalRun bool
	// FollowUp / Question — QA 2026-12-19: konuşmanın ilk turu değil ve
	// kullanıcının bu turdaki sorusu (araçsız devam cevabı kapısı).
	FollowUp bool
	Question string
}

// next — cevap turu ek tur gerektiriyorsa konuşmaya eklenecek iki mesaj
// (taslak + düzeltme notu); nil = cevap teslim edilir.
func (u *ungroundedRetry) next(ctx context.Context, in ungroundedIn) []copilot.ChatMessage {
	if u.used {
		return nil
	}
	note := unreadNote(ctx, in)
	if note == "" {
		return nil
	}
	draft := in.Turn
	u.used, u.draft = true, &draft
	verifyTurnFrom(ctx).noteReread()
	return []copilot.ChatMessage{{Role: "assistant", Text: strings.TrimSpace(in.Turn.Text)}, {Role: "user", Text: note}}
}

// unreadNote — cevap bu turda okunmamış veri hakkında iddia taşıyor mu: modele
// verilecek düzeltme notu, "" = cevap teslim edilebilir.
func unreadNote(ctx context.Context, in ungroundedIn) string {
	text := strings.TrimSpace(in.Turn.Text)
	if text == "" || in.Turn.Degenerated || in.Turn.Truncated() || !in.HasSpecs || in.CodeTurn || in.ApprovalRun ||
		in.Round+1 >= in.Max || in.CallsLeft <= 0 || !verifyEnforceOn(ctx) || !ungroundedSubject(ctx) {
		return ""
	}
	for _, t := range in.Tools {
		if !ungroundedNoReadTools[t] {
			return ""
		}
	}
	if dl, ok := ctx.Deadline(); ctx.Err() != nil || (ok && time.Until(dl) < ungroundedMinTime) {
		return ""
	}
	if toks := verifyTurnFrom(ctx).ungroundedValues(text); len(toks) >= ungroundedMinClaims {
		return copilot.ChatUngroundedValuesNote(toks)
	}
	if st := chatContextFromCtx(ctx); st != nil && noToolTelemetryAnswer(in.FollowUp, len(in.Tools), in.Question, st.ctx, text) {
		return copilot.ChatNoToolReadNote() // QA 2026-12-19 — rakamsız iddia ya da yer tutucu
	}
	return ""
}

// noToolTelemetryAnswer — SAF (QA 2026-12-19): devam turunda hiçbir araç
// çağrılmadan yazılmış telemetri cevabı. Canlı örnekler: "deploy oldu mu?"
// → "son 1 saatte deploy yok." ve "son 6 saatte de böyle miydi?" → "6 saati
// 1 saate kıyasladım; sayıları okuyorum." — ikisinde de rakamlı iddia yok
// (ungroundedMinClaims kapısına takılmaz), ama soru canlı veri istiyor.
// Soru sınıfı durum / hata avı / karşılaştırma ve konuşmanın öznesi var;
// cevap kullanıcıya geri sorulan tek bir soru ise (açıklama isteği) ek tur yok.
func noToolTelemetryAnswer(followUp bool, tools int, question string, st ChatContext, answer string) bool {
	if !followUp || tools > 0 || !stateHasSubject(st) {
		return false
	}
	switch answerClassHint(question, st, false) {
	case classStatus, classErrorHunt, classCompare:
	default:
		return false
	}
	a := strings.TrimSpace(answer)
	if noReadNeeded(a) {
		return false
	}
	return !(strings.HasSuffix(a, "?") && !strings.ContainsAny(a, ".!\n") && !strings.ContainsAny(a, "0123456789"))
}

// noReadNeeded — SAF: cevabın her cümlesi sohbet ("Rica ederim."), dürüst
// "yapamam" ya da teklif; okunabilecek bir veri hakkında iddia yok. Cümlelerden
// biri bile iddiaysa ("… yapamam, ama deploy yok") ek tur açılır.
func noReadNeeded(answer string) bool {
	n := 0
	for _, sent := range noReadSplitRe.Split(normalizeGuidedMsg(answer), -1) {
		sent = strings.TrimSpace(sent)
		if sent == "" {
			continue
		}
		if n++; strings.ContainsAny(sent, "0123456789") && !offerRe.MatchString(sent) {
			return false
		}
		if !smallTalkRe.MatchString(sent) && !honestInabilityRe.MatchString(sent) && !offerRe.MatchString(sent) {
			return false
		}
	}
	return n > 0
}

var (
	noReadSplitRe = regexp.MustCompile(`[.!?;\n]+`)
	// smallTalkRe — cümlenin TAMAMI sohbet.
	smallTalkRe = regexp.MustCompile(`^(tamam|peki|olur|elbette|tabii|ne demek|rica ederim|önemli değil|bir şey değil|görüşürüz|görüşmek üzere|hoşça ?kal(ın)?|güle güle|kolay gelsin|iyi (günler|akşamlar|geceler|çalışmalar)|sen de sağ ?ol|sağ ?ol|teşekkür(ler| ederim)?|her zaman|sevindim|merhaba|selam|buradayım|,|\s)+$`)
	// offerRe — bir sonraki adımı teklif eder, ölçüm söylemez.
	offerRe = regexp.MustCompile(`(yapabilirim|bakabilirim|gösterebilirim|kıyaslayabilirim|istersen \p{L}+[ae]y[ıi]m)$`)
)

// honestInabilityRe — SAF: cevap verinin okunmadığını değil, ürünün bunu
// yapamadığını / ölçmediğini söylüyor. "deploy yok", "telemetride hata yok" ve
// "bakmadım" buraya girmez: onlar okunabilecek bir şey hakkında iddiadır.
var honestInabilityRe = regexp.MustCompile(`(^|[^\p{L}])(yap|kur|değiştir|hesapla|başlat|durdur|sil|aç|kapat|düzelt|bil|çevir|ekle|gönder)(y?[ea])(mem|mam|miyorum|mıyorum|meyiz|mayız)($|[^\p{L}])|yetkim yok|salt okunur|(bir|uygun) (aracım|yolum) yok|telemetride (bu(nun)? |böyle )?(bir )?((veri|bilgi|alan|ölçü|sayı)\p{L}* )?yok|telemetri(de)? [^.!?\n]{0,40}(tutulmuyor|tutulmaz|ölçülmüyor)`)

// restore — ek turdan sonra döngü cevapsız kaldıysa ilk cevap geri gelir.
// Kullanıcı iptalinde gelmez (cevabı bekleyen yok).
func (u *ungroundedRetry) restore(ctx context.Context, turn *copilot.ChatTurn) bool {
	if u.draft == nil || errors.Is(ctx.Err(), context.Canceled) {
		return false
	}
	*turn, u.draft = *u.draft, nil
	return true
}

// scrubDraftMention — QA 2026-12-20: ek turdan sonra teslim edilen cevapta
// taslağa atıf ("Önceki cevabımı düzeltiyorum … 'veri yok' demiştim",
// "önceki turda verdiğim 132 / 1.397 … onları sil") silinir. Kök neden:
// next taslağı konuşmaya assistant mesajı olarak ekliyor; model onu
// kullanıcının gördüğü önceki cevap sanıp "düzeltiyordu" — kullanıcı o
// taslağı hiç görmedi. Yalnız ek tur bu alışverişte koştuysa ve taslak geri
// yüklenmediyse; turlar arası gerçek düzeltme (ek tursuz) dokunulmadan kalır.
func (u *ungroundedRetry) scrubDraftMention(turn *copilot.ChatTurn) {
	if u == nil || !u.used || u.draft == nil || turn == nil {
		return
	}
	if out := stripDraftCorrection(turn.Text); out != "" {
		turn.Text = out
	}
}

// draftRefRe — önceki cevaba / söylenmiş söze atıf; draftFixRe — o sözü
// geri alma. İkisi aynı cümlede olmalı (yalnız "önceki 6 saat" silinmez).
var (
	draftRefRe      = regexp.MustCompile(`(?i)(önceki\s+(cevab|yanıt|yanit|tur|mesaj)\S*|ilk\s+cevab\S*|demiştim|dediğim|söylemiştim|yazmıştım|verdiğim|belirtmiştim)`)
	draftFixRe      = regexp.MustCompile(`(?i)(düzelt|yanlış|yanlis|hatalı|geçersiz|\bsil\b|silin|dikkate alma|yok say)`)
	draftWrongLead  = regexp.MustCompile(`(?i)^\s*(bu\s+)?(yanlış|yanlis|hatalı)`)
	draftBlankRunRe = regexp.MustCompile(`\n{3,}`)
)

// stripDraftCorrection — SAF: taslağı düzelten cümle / yan cümleler düşer.
// Cümle hem atıf hem geri alma taşıyorsa ";" ile ayrılmış yan cümlelerinden
// atıf taşıyan ve ardından gelen "bu yanlış …" düşer; hiçbiri kalmazsa cümle
// düşer. Boş paragraf kalmaz; hepsi düşerse "" (çağıran metni korur).
func stripDraftCorrection(text string) string {
	paras := strings.Split(text, "\n")
	out := make([]string, 0, len(paras))
	changed := false
	for _, p := range paras {
		np, ch := stripDraftSentences(p)
		if ch {
			changed = true
			if strings.TrimSpace(np) == "" {
				continue
			}
		}
		out = append(out, np)
	}
	if !changed {
		return text
	}
	return strings.TrimSpace(draftBlankRunRe.ReplaceAllString(strings.Join(out, "\n"), "\n\n"))
}

func stripDraftSentences(p string) (string, bool) {
	var b strings.Builder
	changed := false
	for _, sent := range splitDraftSentences(p) {
		if !(draftRefRe.MatchString(sent) && draftFixRe.MatchString(sent)) {
			b.WriteString(sent)
			continue
		}
		changed = true
		body := strings.TrimRight(sent, " ")
		end := ""
		if n := len(body); n > 0 && strings.ContainsAny(body[n-1:], ".!?") {
			body, end = body[:n-1], body[n-1:]
		}
		var keep []string
		drop := false
		for _, c := range strings.Split(body, ";") {
			switch {
			case draftRefRe.MatchString(c):
				drop = true
				continue
			case drop && draftWrongLead.MatchString(c):
				continue
			}
			drop = false
			keep = append(keep, strings.TrimSpace(c))
		}
		if len(keep) > 0 {
			b.WriteString(strings.Join(keep, "; ") + end + " ")
		}
	}
	return strings.TrimRight(b.String(), " "), changed
}

// splitDraftSentences — SAF: ". ", "! ", "? " sonunda böler (ayraç cümlede
// kalır); "1.397" ve "%1,8" bölünmez.
func splitDraftSentences(p string) []string {
	var out []string
	start := 0
	for i := 0; i < len(p)-1; i++ {
		if strings.ContainsRune(".!?", rune(p[i])) && p[i+1] == ' ' {
			out = append(out, p[start:i+2])
			start = i + 2
		}
	}
	if start < len(p) {
		out = append(out, p[start:])
	}
	return out
}

// restoreUnusable — ek turun metni cevap değilse (yalnız düşünce bloğu) ilk
// cevap geri gelir.
func (u *ungroundedRetry) restoreUnusable(ctx context.Context, turn *copilot.ChatTurn) {
	if provider.IsSalvagedThinking(strings.TrimSpace(turn.Text)) {
		u.restore(ctx, turn)
	}
}

// ungroundedSubject — konuşma bir telemetri öznesi üzerinde mi. Genel bilgi
// cevabındaki sayı ("varsayılan 60 sn") araçla okunacak bir değer değildir.
func ungroundedSubject(ctx context.Context) bool {
	st := chatContextFromCtx(ctx)
	if st == nil {
		return false
	}
	c := st.ctx
	return c.Service != "" || c.Pod != "" || c.Workload != "" || c.Operation != "" || c.Trace != "" || c.Problem != "" || c.TelemetryAt != 0
}

// ungroundedValues — metindeki, o ana dek toplanan kanıtta bulunmayan farklı
// ölçümler (sayı, yüzde, süre); saat, tarih ve ad sayılmaz. Kayda dokunmaz.
func (v *answerVerifyTurn) ungroundedValues(text string) []string {
	if v == nil {
		return nil
	}
	v.mu.Lock()
	ev := v.evidenceLocked()
	ev.Texts = append(ev.Texts, v.said...) // önceki cevaplar ve açıklama: yinelenen değer yeniden okutmaz
	catalog := v.catalog
	v.mu.Unlock()
	var out []string
	for _, c := range verifyAnswer(verifyTierLoop, text, ev, catalog).mismatches() {
		switch c.Kind {
		case verifyKindNumber, verifyKindPercent, verifyKindDuration:
			if t := strings.TrimSpace(c.Text); t != "" && !containsFold(out, t) {
				out = append(out, t)
			}
		}
	}
	return out
}

// noteReread — kayıt: verify kolonuna " reread=1".
func (v *answerVerifyTurn) noteReread() {
	if v == nil {
		return
	}
	v.mu.Lock()
	v.reread = true
	v.mu.Unlock()
}
