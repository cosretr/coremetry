package api

// chat_state_resolve.go — v0.10.2324 (conversation-audit §6.1 A): konuşma
// durumunun DETERMİNİSTİK çözücüsü. Her v2 turunun başında, kademe
// zincirinden ÖNCE koşar (chat_state.go beginChatStateTurn); model çağrısı
// yoktur. SAF: girdi önceki durum + soru + saat + canlı kataloglar.
//
// Tanıdıkları:
//   - göreli zaman (Türkçe): "bugün", "dün", "geçen hafta", "bu hafta",
//     "dün aynı saatte" / "dün bu saatte" (QA 2026-12-20: pencere değil,
//     kıyas tabanı — compareCueBaseline), gün parçası ("sabah", "öğleden
//     sonra", "akşam", "gece", "dün gece"; "dün sabah" gibi birleşik),
//     "son N dakika/saat/gün" ve açık saat aralığı ("09:00-11:00", "9 ile 11
//     arası"; abs_window.go aynı ayrıştırıcı). Çıplak "dün" önceki pencere
//     bugünün bir dilimiyse AYNI dilimi bir gün geri kaydırır ("bu sabah" →
//     "dün sabah"); değilse dünün tamamı.
//   - ortam: canlı ortam kataloğunda tek anma (findEnvMentions).
//   - servis: varlık çözücüsü (mcptools.ResolveEntities, tam ad jetonu) — ad
//     eşlemesi burada yeniden yazılmaz.
//   - kanal kodu / fonksiyon kodu / problem kimliği: yalnız açık önekle
//     ("kanal kodu X1", "fonksiyon 4711", "problem P-42") ve rakam ya da büyük
//     harf taşıyan değerle.
//   - hitap: kullanıcının kendi yazımından (siz eki > sen eki > önceki >
//     varsayılan "sen").
//   - bekleyen öneri (offer): çıplak kabul ("bak", "evet", "devam", "olur",
//     "tamam", …) ve taze öneri → öneri yürütülür.
//
// Dilim 8 (yalnız argFill açıkken, chat_slots_context.go relativeDayWindow):
// "geçen salı", "N gün önce", "önceki gün", "hafta sonu" (+ gün dilimi);
// tırnak içi metin pencere sayılmaz. Bilerek TANIMADIKLARI: bulanık
// ifadeler ("geçenlerde", "bir ara", "birkaç gün önce"), birden çok pencere
// (kıyas guided'ın window_compare'inde kalır), bulanık servis adı (tek tam ad
// jetonu değilse çözücü aday listesine gider, durum DEĞİŞMEZ), takım adı.
//
// Devralma sınırı (yanlış devralma riski, audit §6.1 A): açık ifade kazanır;
// yeni açık servis eskisinin yerine geçer (operasyon ve trace düşer);
// devralma filo ifadesi / açık bırakma / servis kalıbı yokken (v0.10.2472:
// uzunluktan bağımsız, inheritsScope); öneri yalnız ÇIPLAK kabulde ve ömrü içinde yürür, başka her
// soru öneriyi siler; TTL'i geçmiş durum hiç okunmaz.

import (
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/cilcenk/coremetry/internal/mcptools"
)

const (
	// chatStateTTL — kapsam alanlarının ömrü (UpdatedAt'ten). Redis anahtarı
	// 24 s yaşar; bundan eski durum devralınmaz (D5 alanları dahil).
	chatStateTTL = 2 * time.Hour
	// chatOfferTTL — önerinin ömrü: "bak" bundan sonra öneriyi yürütmez.
	chatOfferTTL = 15 * time.Minute
)

// Hitap değerleri.
const (
	addressSen = "sen"
	addressSiz = "siz"
)

// stateWindow — çözülen pencere. ToMs 0 = şimdiye göreli.
type stateWindow struct {
	RangeS int64
	ToMs   int64
	Label  string
}

// stateResolveIn — çözücü girdisi.
type stateResolveIn struct {
	Question string
	Prev     ChatContext
	Now      time.Time
	Loc      *time.Location
	Services []string
	Envs     []string
	// HasPrior — konuşmada önceki kullanıcı turu var (ilk tur devralmaz; D5).
	HasPrior bool
	// Aliases — v0.10.2334 (G): konuşmanın düzeltmeleri + kullanıcının eş
	// adları (öncelik sırasıyla); açık ad yoksa katalogdan ÖNCE uygulanır.
	Aliases []mcptools.EntityAlias
	// ArgFill — cosre_conversation.argFill açık (chat_slots.go): pod yuvası
	// çözülür. Kapalıyken Pod / PodService hiç okunmaz ve yazılmaz.
	// PagePod / PagePodService — ekranın (pod / entity sayfası) pod'u ve servisi.
	ArgFill        bool
	PagePod        string
	PagePodService string
	// AskedPod / AskedPodService — dilim 8 (chat_slots_context.go): soruda
	// geçen ve entity modelinden DOĞRULANMIŞ pod ile sahibi servis ("" =
	// bilinmiyor). Çağıran yalnız ArgFill açıkken ve doğrulamadan sonra koyar.
	AskedPod        string
	AskedPodService string
}

// stateResolveOut — çözücü çıktısı. Next = bu turun durumu (kalıcı alanlar
// dahil); bayraklar bu turun ne söylediğini ve neyin devralınacağını taşır.
type stateResolveOut struct {
	Next  ChatContext
	Stale bool // önceki durum TTL dışıydı — yok sayıldı
	// Follow — v0.10.2501: tur önceki kapsamı devralır (devam sorusu ya da
	// kabul edilen öneri); skill kipi önceki skill kümesini bununla devralır.
	// PrevService — çözümden ÖNCEKİ servis (servis değişimi devralmayı keser).
	Follow         bool
	PrevService    string
	ServiceSet     bool
	EnvSet         bool
	WindowSet      bool
	InheritService bool
	InheritEnv     bool
	InheritWindow  bool
	Offer          *chatOffer // kabul edilen öneri (nil = yok)
	// Alias — v0.10.2334: servis bu turda bir eş addan çözüldü (nil = hayır).
	Alias *mcptools.EntityAlias
	// AddressMarked — bu turun yazımında açık hitap işareti ("" = yok).
	AddressMarked string
	// v0.10.2356 (S2, karar 12) — arama yuvaları: istemci IP'si bu turda
	// yazıldı / devralınır; uç nokta (Operation) ve süzgeçler devralınır;
	// SearchCleared "hepsi / tümü / filtresiz" ile IP + süzgeç silindi.
	ClientIPSet      bool
	InheritClientIP  bool
	InheritOperation bool
	InheritFilters   bool
	SearchCleared    bool
	// PodSet / InheritPod — pod yuvası bu turda ekrandan yazıldı / önceki
	// turdan devralınır (yalnız ArgFill açıkken; chat_slots.go resolvePodSlot).
	PodSet     bool
	InheritPod bool
	// CompareBaseline — QA 2026-12-20: soru kendisi bir kıyas ("dün bu
	// saatlerde", "geçen hafta bu zaman", "dünküyle kıyasla"); pencere
	// KAYDIRILMAZ, compare_windows'un baseline'ı buradan gelir
	// (compareAskBaseline; "" = kıyas deyişi yok).
	CompareBaseline string
	// BaseWin — kıyas tabanının soruda yazılan tam penceresi (sıfır = yazılmadı,
	// taban yalnız kaymadır).
	BaseWin stateWindow
	// FutureWindow — 2027-01-02: istenen saat henüz gelmedi (etiketi); cevabı
	// sunucu verir (chat_future_window.go). FutureBack dünün aynı saatleri.
	FutureWindow string
	FutureBack   stateWindow
}

// freshChatState — SAF: TTL'i geçmiş durumun kapsamı düşer (kalıcı işaretler
// kalır). UpdatedAt 0 = yaşı bilinmiyor (Redis TTL'i yönetir) → taze.
func freshChatState(c ChatContext, now time.Time) (ChatContext, bool) {
	if c.UpdatedAt <= 0 || now.Sub(time.Unix(0, c.UpdatedAt)) <= chatStateTTL {
		return c, false
	}
	return unscopedState(c), true
}

// unscopedState — SAF: kapsamı (servis, pencere, özne, okunanlar) düşmüş durum;
// kalıcı işaretler kalır.
func unscopedState(c ChatContext) ChatContext {
	return ChatContext{CodeSticky: c.CodeSticky, Pending: c.Pending, Address: c.Address, CodeOffer: c.CodeOffer, CodeTargets: c.CodeTargets,
		Team: c.Team, TeamOwn: c.TeamOwn, TeamPick: c.TeamPick, MyTeam: c.MyTeam}
}

// dropsSubjectRe — konuşulanı bırakma sözü.
var dropsSubjectRe = regexp.MustCompile(`(?:^|\s)(?:boş\s?ver\p{L}*|bos\s?ver\p{L}*|vazge[çc]\p{L}*|neyse)(?:\s|[.,!;:]|$)`)

// dropsSubject — SAF: konu bırakıldı VE yeni soru ürünün nasıl kullanılacağı.
// "boşver, loglara bak" aynı servistedir: özne kalır.
func dropsSubject(norm string, toks []string) bool {
	return dropsSubjectRe.MatchString(norm) && hasHowToShape(toks)
}

// resolveChatState — SAF çözücü.
func resolveChatState(in stateResolveIn) stateResolveOut {
	if in.Loc == nil {
		in.Loc = time.UTC
	}
	prev, stale := freshChatState(in.Prev, in.Now)
	out := stateResolveOut{Next: prev, Stale: stale, PrevService: prev.Service}
	norm := normalizeGuidedMsg(strings.TrimSpace(in.Question))
	toks := guidedTokens(norm)
	out.AddressMarked = addressMarker(toks)
	out.Next.Address = resolveAddress(toks, prev.Address)

	// Öneri: çıplak kabul + taze öneri → yürüt; başka her soru öneriyi siler.
	if o := prev.Offer; o != nil && in.HasPrior && (isOfferAccept(norm) || (in.ArgFill && isOfferAcceptExt(norm))) && offerFresh(*o, in.Now) {
		acc := *o
		out.Offer = &acc
		out.Next.Offer = nil
		out.InheritService = prev.Service != "" && !prev.FleetScope // QA 2026-12-20 — tüm servis turu eski servise dönmez
		out.InheritEnv = prev.Env != ""
		out.InheritWindow = prev.RangeExplicit && prev.RangeS > 0
		out.InheritPod = in.ArgFill && prev.Pod != ""
		out.Follow = true
		if in.ArgFill && acc.RangeS > 0 { // dilim 8 — önerinin penceresi ("son 24 saate bakayım mı")
			out.Next.RangeS, out.Next.WinToMs, out.Next.WinLabel, out.Next.RangeExplicit = acc.RangeS, acc.ToMs, fmtRangeTR(acc.RangeS), true
			if acc.ToMs > 0 {
				to := time.UnixMilli(acc.ToMs)
				out.Next.WinLabel = clockLabel(to.Add(-time.Duration(acc.RangeS)*time.Second), to, in.Loc)
			}
			out.WindowSet, out.InheritWindow = true, false
		}
		return out
	}
	out.Next.Offer = nil
	if in.ArgFill && in.HasPrior && dropsSubject(norm, toks) { // "neyse boşver, alarm nasıl kurulur": eski özne bırakıldı
		prev = unscopedState(prev)
		out.Next = prev
		out.Next.Address = resolveAddress(toks, prev.Address)
	}

	frozen := prev.WinAtMs > 0 && prev.WinToMs == prev.WinAtMs
	if frozen { // dondurulmuş pencere yalnız o tur içindi; konuşma göreli pencereye döner
		prev.WinToMs, out.Next.WinToMs = 0, 0
		prev.WinLabel = fmtRangeTR(prev.RangeS)
		out.Next.WinLabel = prev.WinLabel
	}
	wNorm, wToks := norm, toks
	partBase := partBaseAsk{}
	if in.ArgFill { // dilim 8 — tırnak içi metin pencere değildir; göreli gün ifadeleri önce
		wNorm = quotedTextRe.ReplaceAllString(norm, " ")
		wNorm = withoutDeniedTimes(wNorm)
		wNorm = clockNotTimeRe.ReplaceAllString(wNorm, " ~ ")
		partBase, wNorm = splitPartBase(wNorm)
		wToks = dropMentionedWords(guidedTokens(wNorm))
	}
	w, ok := stateWindow{}, false
	// QA 2026-12-20 (d2 "dün bu saatlerde nasıldı?"): sunucu pencereyi düne
	// kaydırıyor, model de üstüne compare_windows(baseline=last_week) çağırıyordu
	// → 11/12–12/12 ile 18/12–19/12 kıyaslandı. Kıyas deyişi pencereyi
	// kaydırmaz; bugünkü pencere kalır, kıyasın tabanı deyişten gelir.
	// 2027-01-02 — önce saat ifadesi: gün + gün dilimi + saat tek yerde birleşir
	// (chat_clock_window.go); kıyas deyişi saatlerden arta kalan metinde aranır.
	clock := turnClock{}
	if in.ArgFill {
		pinned := in.HasPrior && prev.RangeExplicit && prev.WinToMs > 0
		clock = resolveTurnClock(wNorm, prev, in.HasPrior && inheritsScope(in.Question, norm, toks), pinned, in.Now, in.Loc)
	}
	switch {
	case clock.Future != "":
		out.FutureWindow, out.FutureBack = clock.Future, clock.Back
	case clock.Set && clock.Base != "":
		w, ok, out.CompareBaseline, out.BaseWin = clock.Win, true, clock.Base, clock.BaseWin
	case clock.Set:
		w, ok = clock.Win, true
		if clock.Rest != "" {
			out.CompareBaseline = compareAskBaseline(clock.Rest, guidedTokens(clock.Rest), in.Now, in.Loc)
		}
	default:
		out.CompareBaseline = compareAskBaseline(wNorm, wToks, in.Now, in.Loc)
	}
	out.Next.CompareBase = out.CompareBaseline
	known := ok || clock.Future != ""
	if !known && out.CompareBaseline != "" {
		w, ok = compareTurnWindow(out.CompareBaseline, wNorm, prev, in.Now, in.Loc)
	}
	if !known && in.ArgFill && out.CompareBaseline == "" {
		w, ok = relativeDayWindow(wToks, in.Now, in.Loc)
	}
	if !known && !ok && out.CompareBaseline == "" {
		if in.ArgFill {
			wNorm = withoutCountPairs(wNorm) // "en yavaş 10-15 servis" saat değildir
		}
		w, ok = resolveTurnWindow(wNorm, wToks, prev, in.Now, in.Loc)
	}
	if ok {
		out.Next.RangeS, out.Next.WinToMs, out.Next.WinLabel, out.Next.RangeExplicit = w.RangeS, w.ToMs, w.Label, true
		out.WindowSet = true
	}
	if partBase.key != "" && out.FutureWindow == "" && out.CompareBaseline == "" {
		pw := w
		if !ok && in.HasPrior && prev.RangeExplicit && prev.WinToMs > 0 && inheritsScope(in.Question, norm, toks) {
			pw = stateWindow{RangeS: prev.RangeS, ToMs: prev.WinToMs}
		}
		if f2, t2, abs := pw.span(in.Now); abs || pw.Label == "bugün" {
			f1, t1 := partBase.window(f2, t2, in.Now, in.Loc)
			out.CompareBaseline = comparePairBase(f1, t1, f2, t2)
			out.BaseWin, _ = windowFrom(f1, t1, in.Now, clockLabel(f1, t1, in.Loc), false)
			if f2.Before(f1) { // "dün 20-22 bu sabaha göre": yeni dönem dilimdir
				out.CompareBaseline = comparePairBase(f2, t2, f1, t1)
				w, out.BaseWin = out.BaseWin, stateWindow{RangeS: pw.RangeS, ToMs: t2.UnixMilli(), Label: clockLabel(f2, t2, in.Loc)}
				out.Next.RangeS, out.Next.WinToMs, out.Next.WinLabel, out.Next.RangeExplicit = w.RangeS, w.ToMs, w.Label, true
				out.WindowSet = true
			}
		} else { // pencere şimdiye göreli: taban dilimin sonunda biter
			out.CompareBaseline = comparePartBase(partBase.key, partBase.day == "dün", in.Now, in.Loc)
		}
		out.Next.CompareBase = out.CompareBaseline
	}
	if out.Next.WinAtMs = 0; in.ArgFill && out.Next.WinToMs == 0 {
		out.Next.WinAtMs = in.Now.UnixMilli()
	}
	if in.ArgFill && in.HasPrior && !known && !ok && out.CompareBaseline == "" && prev.WinAtMs > 0 && prev.WinToMs == 0 && prev.RangeS > 0 &&
		partBase.key == "" && inheritsScope(in.Question, norm, toks) && backRefAsk(norm) {
		// "en sonuncusunu aç": liste önceki turun penceresinden; yeniden
		// hesaplanan "son 1 saat" ilk satırı dışarıda bırakıp doğru sayıyı bozuyordu.
		to := time.UnixMilli(prev.WinAtMs)
		out.Next.WinToMs, out.Next.WinAtMs = prev.WinAtMs, prev.WinAtMs
		out.Next.WinLabel = clockLabel(to.Add(-time.Duration(prev.RangeS)*time.Second), to, in.Loc)
		out.WindowSet = true
	}
	if ms := findEnvMentions(norm, in.Envs); len(ms) == 1 && len(ms[0].Values) == 1 {
		out.Next.Env = ms[0].Values[0]
		out.EnvSet = true
	}
	svcs := explicitStateServices(in.Question, in.Services)
	if len(svcs) == 0 && in.ArgFill {
		svcs = spacedServices(norm, in.Services) // "card servis" → card-service
	}
	if len(svcs) > 0 {
		if svcs[0] != prev.Service {
			out.Next.Operation, out.Next.Trace = "", "" // eski servisin öznesi yeni servise taşınmaz
		}
		if svcs[0] != prev.Service {
			out.Next = withoutFocus(out.Next)
			out.Next.Filters = nil // v0.10.2356 — süzgeçler eski servise aitti
		}
		out.Next.Service = svcs[0]
		out.Next.Services = nil
		if len(svcs) > 1 {
			out.Next.Services = svcs
		}
		out.ServiceSet = true
	} else if svc, a := aliasStateService(in.Question, in.Services, in.Aliases); a != nil {
		if svc != prev.Service {
			out.Next.Operation, out.Next.Trace = "", ""
			out.Next = withoutFocus(out.Next)
		}
		out.Next.Service, out.Next.Services = svc, nil
		out.ServiceSet, out.Alias = true, a
	}
	if v := codeAfter(chanCodeRe, in.Question); v != "" {
		out.Next.ChannelCode = v
	}
	if v := codeAfter(funcCodeRe, in.Question); v != "" {
		out.Next.FunctionCode = v
	}
	if v := codeAfter(problemRefRe, in.Question); v != "" && chatProblemIDRe.MatchString(v) {
		out.Next.Problem = v
	}
	scoped := inheritsScope(in.Question, norm, toks)
	follow := in.HasPrior && scoped
	out.Follow = follow
	// QA 2026-12-20 (paylaşılan konuşma, "genel error loglarına bak" → takımın
	// 48 servisi; ardından "Evet, 60 sn bekle: aynı aramayı …" account-service'te
	// koştu): tüm servis turu Service'i silmediği için sonraki devam turu iki
	// tur önceki servisi devralıyordu. Kapsam artık "son turun kapsamı":
	// tüm servis deyişi FleetScope yazar, açık servis siler, devam korur.
	switch {
	case out.ServiceSet:
		out.Next.FleetScope = false
	case wantsFleetScope(toks) || clearsServiceSet(norm):
		out.Next.FleetScope = true
	}
	out.InheritService = follow && !out.ServiceSet && prev.Service != "" && !out.Next.FleetScope
	out.InheritEnv = follow && !out.EnvSet && prev.Env != ""
	out.InheritWindow = follow && !out.WindowSet && prev.RangeExplicit && prev.RangeS > 0
	if rs := deployWindowFloor(toks, out.WindowSet, out.Next); rs > 0 { // QA 2026-12-19 — deploy sorusu kısa pencereyi devralmaz
		out.Next.RangeS, out.Next.WinToMs, out.Next.WinLabel, out.Next.RangeExplicit = rs, 0, fmtRangeTR(rs), true
		out.WindowSet, out.InheritWindow = true, false
	}
	// Arama yuvaları (IP, uç nokta, süzgeç) kısa devam kuralında kalır: uzun
	// soru yeni bir arama tarif ediyor olabilir ("aynı endpoint" ayrıca devralır).
	short := follow && utf8.RuneCountInString(norm) <= followUpMaxRunes
	resolveSearchSlots(&out, in.Question, norm, toks, short, in.HasPrior)
	if in.ArgFill {
		resolvePodSlot(&out, in, prev, scoped, follow)
	}
	return out
}

// backRefRe — önceki turda gösterilen bir satıra ya da listeye dönüş.
var backRefRe = regexp.MustCompile(`(?:^|\s)(?:(?:sonuncusu|ilkin[ie]|birincisi|ikincisi|üçüncüsü|dördüncüsü|beşincisi)\p{L}*|(?:on|bun|şun)lar(?:dan|ın|ı|da)?|(?:o|bu|şu)\s+(?:satır|kayıt|trace|liste|hata|istek|sonu[çc])\p{L}*|listede\p{L}*)(?:\s|[.,;!?]|$)`)

// backNowRe — "devam ediyor mu", "düzeldi mi", "azaldı mı": şimdiyi sorar. Donuk
// pencere bitmiş hatayı sürüyor, yeni artışı yok gösterirdi.
var backNowRe = regexp.MustCompile(`(?:^|\s)(?:devam|sürüyor|sürer|sürmekte|düzel|çözül|azal|art(?:tı|ıyor|mış|ar)|tekrarl|(?:tekrar|yeniden|yine)\s+(?:ol|et|yaşan|gel|çık|başla|gör)|son\s+durum|(?:bit|geç|kesil|dur)(?:ti|di|du|miş|muş|iyor|uyor)\s+m)`)

// backRefAsk — SAF: soru önceki sonuca dönüyor ve "şu an"ı sormuyor.
func backRefAsk(norm string) bool {
	return backRefRe.MatchString(strings.NewReplacer("'", "", "’", "").Replace(norm)) && !clockNowRe.MatchString(norm) && !backNowRe.MatchString(norm)
}

// inheritsScope — SAF (v0.10.2472): önceki kapsam (servis / ortam / pencere /
// arama yuvaları) devralınır mı. Uzunluk SINIR DEĞİL — 80 rünü aşan devam
// sorusu ("peki dün aynı saatte … ayrıca hata oranı da arttı mı, deploy
// sonrası mı") kapsamı düşürüyordu. Devralmayı yalnız soruda açık yeni
// kapsam keser: filo deyişi ("tüm", "genel", "filo"), açık bırakma
// ("kapsamı kaldır", "tüm servisler") ya da servis adı kalıbı ("harvester-*").
// Açık yeni servis ayrıca ServiceSet ile eskisinin yerine geçer.
func inheritsScope(q, norm string, toks []string) bool {
	if wantsFleetScope(toks) || clearsServiceSet(norm) {
		return false
	}
	_, pattern := parseServicePattern(q)
	return !pattern
}

// searchClearWords — v0.10.2356: arama yuvalarını (IP + süzgeç) silen çıplak sözcükler.
var searchClearWords = map[string]bool{"hepsi": true, "hepsini": true, "tümü": true, "tümünü": true, "filtresiz": true}

// clientIPMentionRe — soruda tam IPv4 (/8 /16 /24 CIDR olabilir), üç sekizli
// önek ("192.0.2.") ya da IPv6 adayı; Türkçe ek kesme işaretinden önce biter
// ("198.51.100.7'den"). Tarih ("18.11.2026") ve sürüm ("1.5") eşleşmez.
var clientIPMentionRe = regexp.MustCompile(`(?i)(?:^|[^0-9a-z.:])((?:\d{1,3}\.){3}\d{1,3}(?:/(?:8|16|24))?|(?:\d{1,3}\.){3}|[0-9a-f]{0,4}(?::[0-9a-f]{0,4}){2,7})(?:[^0-9a-z.:/]|$)`)

// clientIPMention — SAF: sorudaki ilk geçerli istemci IP'si (tam adres ya da
// sekizli öneki); "" = yok.
func clientIPMention(q string) string {
	for _, m := range clientIPMentionRe.FindAllStringSubmatch(q, 4) {
		if v, _, ok := mcptools.ParseClientIP(m[1], true); ok {
			return v
		}
	}
	return ""
}

// resolveSearchSlots — SAF (karar 12, §4.2): istemci IP'si açık anmada
// yazılır (yenisi eskinin yerine), kısa devam sorusunda devralınır; uç nokta
// (Operation) ve süzgeçler aynı kuralla — "aynı endpoint" / "bu endpoint"
// uzun soruda da devralır. "hepsi" / "tümü" / "filtresiz" IP ve süzgeci siler.
func resolveSearchSlots(out *stateResolveOut, q, norm string, toks []string, follow, hasPrior bool) {
	for _, t := range toks {
		if searchClearWords[t] {
			out.Next.ClientIP, out.Next.Filters, out.SearchCleared = "", nil, true
			break
		}
	}
	if ip := clientIPMention(q); ip != "" {
		out.Next.ClientIP, out.ClientIPSet = ip, true
	}
	out.InheritClientIP = follow && !out.ClientIPSet && out.Next.ClientIP != ""
	sameEndpoint := hasPrior && utf8.RuneCountInString(norm) <= followUpMaxRunes*2 &&
		(pronounSubject(norm) == "operation" || containsPhrase(norm, "aynı endpoint") || containsPhrase(norm, "ayni endpoint") || containsPhrase(norm, "aynı uç nokta"))
	out.InheritOperation = (follow || sameEndpoint) && out.Next.Operation != ""
	out.InheritFilters = (follow || sameEndpoint) && len(out.Next.Filters) > 0
}

// ── öneri ─────────────────────────────────────────────────────────────────

// offerAcceptPhrases — çıplak kabul (normalize, noktalama atılmış). Kapalı
// liste: "evet ama hataları" gibi içerik taşıyan mesaj öneri DEĞİLDİR.
var offerAcceptPhrases = map[string]bool{
	"bak": true, "bakalım": true, "bakalim": true, "bakın": true, "bakin": true,
	"bakar mısın": true, "bakar misin": true, "bakar mısınız": true, "bakar misiniz": true,
	"bakabilir misin": true, "bakabilir misiniz": true,
	"evet": true, "evet bak": true, "evet bakın": true, "evet lütfen": true, "lütfen": true, "lütfen bak": true,
	"devam": true, "devam et": true, "devam edin": true, "olur": true, "olur bak": true,
	"tamam": true, "tamam bak": true, "hadi": true, "hadi bak": true, "peki bak": true,
	"göster": true, "göster bakalım": true, "getir": true, "yap": true, "ok": true, "okey": true,
}

func isOfferAccept(norm string) bool {
	t := strings.Join(strings.Fields(strings.TrimFunc(norm, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsPunct(r)
	})), " ")
	return offerAcceptPhrases[t]
}

func offerFresh(o chatOffer, now time.Time) bool {
	return o.At > 0 && now.Sub(time.UnixMilli(o.At)) <= chatOfferTTL && (offerKinds[o.Kind] != "" || (o.Kind == offerKindWindow && o.RangeS > 0))
}

// ── pencere ───────────────────────────────────────────────────────────────

// dayPart — gün dilimi [başlangıç, bitiş) saat; bitiş 24'ü geçebilir.
type dayPart struct {
	from, to   int
	today, ago string // etiket: bugün / dün
}

var dayParts = map[string]dayPart{
	"sabah":   {6, 12, "bu sabah", "dün sabah"},
	"öğlen":   {12, 14, "bugün öğlen", "dün öğlen"},
	"öğleden": {12, 18, "bugün öğleden sonra", "dün öğleden sonra"},
	"akşam":   {18, 24, "bu akşam", "dün akşam"},
	"gece":    {0, 6, "bu gece", "dün gece"},
}

// dayPartOf — tokenlerdeki gün dilimi anahtarı ("" = yok).
func dayPartOf(toks []string) string {
	for i, t := range toks {
		// "aksama var mı", "aksamalar": arıza demektir; "akşama kadar" akşamdır.
		if (strings.HasPrefix(t, "aksama") || strings.HasPrefix(t, "akşama")) && (i+1 == len(toks) || !strings.HasPrefix(toks[i+1], "kadar") && !strings.HasPrefix(toks[i+1], "do")) {
			continue
		}
		switch {
		case strings.HasPrefix(t, "sabah"):
			return "sabah"
		case strings.HasPrefix(t, "öğleden"), strings.HasPrefix(t, "ögleden"):
			if i+1 < len(toks) && strings.HasPrefix(toks[i+1], "önce") {
				return "sabah"
			}
			return "öğleden"
		case t == "öğle", strings.HasPrefix(t, "öğlen"), strings.HasPrefix(t, "öğleyin"):
			if strings.HasPrefix(t, "öğlenden") && i+1 < len(toks) && strings.HasPrefix(toks[i+1], "sonra") {
				return "öğleden"
			}
			return "öğlen"
		case strings.HasPrefix(t, "akşam"), strings.HasPrefix(t, "aksam"):
			return "akşam"
		case t == "gece", t == "geceki", t == "gecesi":
			return "gece"
		}
	}
	return ""
}

func hasTok(toks []string, words ...string) bool {
	for _, t := range toks {
		for _, w := range words {
			if t == w {
				return true
			}
		}
	}
	return false
}

func dayStart(t time.Time, loc *time.Location) time.Time {
	l := t.In(loc)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, loc)
}

// windowFrom — SAF: [from, to) → stateWindow; gelecek uç şimdiye kırpılır.
// relative: pencere şimdiye göreli tutulur (ToMs 0).
func windowFrom(from, to, now time.Time, label string, relative bool) (stateWindow, bool) {
	if to.After(now) {
		to = now
	}
	if !to.After(from) {
		return stateWindow{}, false
	}
	w := stateWindow{RangeS: int64(to.Sub(from) / time.Second), Label: label}
	if w.RangeS < 60 {
		w.RangeS = 60
	}
	if !relative {
		w.ToMs = to.UnixMilli()
	}
	return w, true
}

func clockSpan(from, to time.Time, loc *time.Location) string {
	return from.In(loc).Format("15:04") + "–" + to.In(loc).Format("15:04")
}

// compareCueBaseline — SAF (QA 2026-12-20): soru bugünkü pencereyi bir
// tabanla kıyaslıyor mu. "dün aynı saatte / bu saatte / bu saatlerde",
// "dünküyle", "düne göre", "dünle kıyasla" → yesterday; "geçen hafta bu
// zaman / aynı saatte / aynı gün", "geçen haftayla", "geçen haftaya göre"
// → last_week. Çıplak "dün" / "geçen hafta" kıyas DEĞİL (pencere sorusu).
func compareCueBaseline(norm string, toks []string) string {
	sameTime := func() bool {
		for _, p := range []string{"aynı saat", "ayni saat", "bu saat", "aynı zaman", "ayni zaman", "bu zaman", "aynı gün", "ayni gun"} {
			if strings.Contains(norm, p) {
				return true
			}
		}
		return false
	}
	if hasTok(toks, "dünküyle", "dunkuyle", "düne", "dune", "dünle", "dunle") || (hasTok(toks, "dün", "dun") && sameTime()) {
		return "yesterday"
	}
	lastWeek := strings.Contains(norm, "geçen hafta") || strings.Contains(norm, "gecen hafta")
	if lastWeek && (sameTime() || strings.Contains(norm, "haftayla") || strings.Contains(norm, "haftaya göre") || strings.Contains(norm, "haftaya gore")) {
		return "last_week"
	}
	return ""
}

// resolveTurnWindow — SAF: sorunun açık penceresi.
func resolveTurnWindow(norm string, toks []string, prev ChatContext, now time.Time, loc *time.Location) (stateWindow, bool) {
	today := dayStart(now, loc)
	yesterday := hasTok(toks, "dün", "dünkü", "dunku", "dun")
	// "dün aynı saatte / bu saatte" QA 2026-12-20'den beri pencere değil kıyas
	// deyişi (compareCueBaseline): çağıran bu dala o deyişle hiç gelmez.
	if strings.Contains(norm, "geçen hafta") || strings.Contains(norm, "gecen hafta") {
		monday := today.AddDate(0, 0, -((int(today.Weekday()) + 6) % 7))
		return windowFrom(monday.AddDate(0, 0, -7), monday, now, "geçen hafta", false)
	}
	if strings.Contains(norm, "bu hafta") {
		monday := today.AddDate(0, 0, -((int(today.Weekday()) + 6) % 7))
		return windowFrom(monday, now, now, "bu hafta", true)
	}
	if wins, ok := extractAbsoluteWindows(norm, now, loc); ok && len(wins) == 1 && looksLikeAbsoluteWindow(norm) {
		w := wins[0]
		if yesterday && !w.From.Before(today) {
			w.From, w.To = w.From.Add(-24*time.Hour), w.To.Add(-24*time.Hour)
		}
		return windowFrom(w.From, w.To, now, absWindowLabel(w, loc), false)
	}
	if key := dayPartOf(toks); key != "" {
		p := dayParts[key]
		base, label := today, p.today
		if yesterday {
			base, label = today.AddDate(0, 0, -1), p.ago
		}
		from, to := base.Add(time.Duration(p.from)*time.Hour), base.Add(time.Duration(p.to)*time.Hour)
		if key == "gece" && yesterday { // "dün gece" = dün 22:00 → bugün 06:00
			from, to = today.Add(-2*time.Hour), today.Add(6*time.Hour)
		}
		if !yesterday && from.After(now) { // gece 03'te "sabah" → dünün sabahı
			from, to, label = from.AddDate(0, 0, -1), to.AddDate(0, 0, -1), p.ago
		}
		return windowFrom(from, to, now, label+" ("+clockSpan(from, to, loc)+")", false)
	}
	if yesterday {
		// Çıplak "dün": önceki pencere bugünün bir dilimiyse aynı dilim dün.
		if prev.WinToMs > 0 && prev.RangeS > 0 && prev.RangeS <= 12*3600 {
			pTo := time.UnixMilli(prev.WinToMs)
			pFrom := pTo.Add(-time.Duration(prev.RangeS) * time.Second)
			if !pFrom.Before(today) {
				from, to := pFrom.Add(-24*time.Hour), pTo.Add(-24*time.Hour)
				label := "dün"
				for _, p := range dayParts {
					if strings.HasPrefix(prev.WinLabel, p.today) {
						label = p.ago
					}
				}
				return windowFrom(from, to, now, label+" ("+clockSpan(from, to, loc)+")", false)
			}
		}
		return windowFrom(today.AddDate(0, 0, -1), today, now, "dün", false)
	}
	if hasTok(toks, "bugün", "bugun", "bugünkü") {
		return windowFrom(today, now, now, "bugün", true)
	}
	if m := guidedRangeRe.FindStringSubmatch(norm); m != nil {
		if rs, ok := guidedRangeSExplicit(norm); ok && rs > 0 {
			return stateWindow{RangeS: rs, Label: fmtRangeTR(rs)}, true
		}
	}
	return stateWindow{}, false
}

// ── varlık ve kodlar ──────────────────────────────────────────────────────

// explicitStateServices — soruda TAM adla anılan servisler, varlık
// çözücüsünden (mcptools.ResolveEntities; jeton tam eşi). Bulanık aday
// durumu değiştirmez.
func explicitStateServices(question string, services []string) []string {
	if len(services) == 0 {
		return nil
	}
	var out []string
	for _, c := range mcptools.ResolveEntities(question, mcptools.EntityCatalogIndex{Services: services}, 5) {
		if c.Kind == "service" && c.Score >= 100 && c.Match == "exact" {
			out = append(out, c.Name)
		}
	}
	return out
}

// spacedServices — SAF: tiresiz yazılmış tam servis adları ("card servis",
// "mobile bff", "fraud scoring servisi"); katalogda birebir karşılığı olan.
func spacedServices(norm string, services []string) []string {
	toks := guidedTokens(norm)
	byKey := make(map[string]string, len(services))
	for _, s := range services {
		byKey[strings.ToLower(s)] = s
	}
	var out []string
	for i := 0; i < len(toks); i++ {
		for n := min(5, len(toks)-i); n >= 2; n-- { // uzun ad önce
			parts := append([]string(nil), toks[i:i+n]...)
			if l := parts[n-1]; strings.HasPrefix(l, "servis") && !strings.HasPrefix(l, "servisler") {
				parts[n-1] = "service"
			}
			if s := byKey[strings.Join(parts, "-")]; s != "" {
				if !containsString(out, s) {
					out = append(out, s)
				}
				i += n - 1
				break
			}
		}
	}
	return out
}

// aliasStateService — v0.10.2334 (G): eş ad → servis; iki çözücü yolunun
// ORTAK fonksiyonu (mcptools.ApplyEntityAliases) servis kataloğuyla. Bayat
// hedef (katalogda yok) yok sayılır.
func aliasStateService(question string, services []string, aliases []mcptools.EntityAlias) (string, *mcptools.EntityAlias) {
	if len(aliases) == 0 || len(services) == 0 {
		return "", nil
	}
	c, a := mcptools.ApplyEntityAliases(question, mcptools.EntityCatalogIndex{Services: services}, aliases, nil)
	if a == nil || len(c) != 1 || c[0].Kind != "service" {
		return "", nil
	}
	return c[0].Name, a
}

var (
	chanCodeRe   = regexp.MustCompile(`(?i)\bkanal(?:\s+kodu)?\s*[:=]?\s*([A-Za-z0-9_-]{1,16})`)
	funcCodeRe   = regexp.MustCompile(`(?i)\bfonksiyon(?:\s+kodu)?\s*[:=]?\s*([A-Za-z0-9_-]{1,16})`)
	problemRefRe = regexp.MustCompile(`(?i)\bproblem(?:\s+(?:id|no|kimliği))?\s*[:#=]?\s*([A-Za-z0-9][A-Za-z0-9:_.-]{1,79})`)
)

// codeAfter — SAF: önekten sonraki değer; rakam ya da (≥2 harfli) tamamen
// büyük harf taşımıyorsa yok ("kanal kodu nedir" kod değildir).
func codeAfter(re *regexp.Regexp, q string) string {
	m := re.FindStringSubmatch(q)
	if m == nil {
		return ""
	}
	v := m[1]
	hasDigit, allUpper := false, len(v) >= 2
	for _, r := range v {
		if unicode.IsDigit(r) {
			hasDigit = true
		}
		if unicode.IsLetter(r) && !unicode.IsUpper(r) {
			allUpper = false
		}
	}
	if !hasDigit && !allUpper {
		return ""
	}
	return v
}

// ── hitap ─────────────────────────────────────────────────────────────────

var sizSuffixes = []string{"mısınız", "misiniz", "musunuz", "müsünüz", "ınız", "iniz", "unuz", "ünüz", "yınız", "yiniz"}
var senSuffixes = []string{"mısın", "misin", "musun", "müsün"}

// resolveAddress — SAF: kullanıcının yazımından hitap. Siz işareti sen
// işaretinden önce okunur; işaret yoksa önceki, o da yoksa "sen".
func resolveAddress(toks []string, prev string) string {
	if m := addressMarker(toks); m != "" {
		return m
	}
	if prev != "" {
		return prev
	}
	return addressSen
}

// addressMarker — SAF: yazımdaki açık hitap işareti ("" = yok).
func addressMarker(toks []string) string {
	siz, sen := false, false
	for _, t := range toks {
		switch t {
		case "siz", "size", "sizin", "sizde", "sizden", "bakın", "bakin", "lütfen":
			if t != "lütfen" {
				siz = true
			}
			continue
		case "sen", "sana", "senin", "sende", "senden", "bak", "göster", "getir":
			sen = true
			continue
		}
		for _, s := range sizSuffixes {
			if strings.HasSuffix(t, s) && utf8.RuneCountInString(t) > utf8.RuneCountInString(s)+1 {
				siz = true
			}
		}
		for _, s := range senSuffixes {
			if strings.HasSuffix(t, s) {
				sen = true
			}
		}
	}
	switch {
	case siz:
		return addressSiz
	case sen:
		return addressSen
	}
	return ""
}

// deployWindowFloor — SAF (QA 2026-12-19): pencere yazmayan deploy sorusu
// ("deploy oldu mu?") önceki turun kısa penceresini (son 1 saat) devralmaz;
// deploy aramasının tabanı guidedDeployMinLookback (24 sa) uygulanır. Canlı
// örnek: servis ~2 saat önce deploy olmuştu, cevap "son 1 saatte deploy yok"
// dedi. Dönüş = yeni pencere (s); 0 = dokunma (soruda pencere var, deploy
// sorusu değil, geçmişte biten pencere ya da pencere zaten ≥ taban). Konuşmanın
// penceresi yoksa ekranın kısa aralığı beginChatStateTurn'de aynı tabana çıkar.
func deployWindowFloor(toks []string, windowSet bool, c ChatContext) int64 {
	floor := int64(guidedDeployMinLookback / time.Second)
	if windowSet || c.WinToMs != 0 || c.RangeS <= 0 || c.RangeS >= floor || !tokenHasPrefix(toks, "deploy", "rollout") {
		return 0
	}
	return floor
}
