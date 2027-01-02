package mcptools

// chat_question.go — v2 sohbetinde araca sunucudan geçen soru bilgisi: sorulan
// pencere, kıyas tabanı, sorunun metni. Model argümanı değildir, şema büyümez;
// dış MCP istemcisinde işaret yoktur ve gövde değişmez.

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/promptfmt"
)

// ChatQuestion — turun sorusundan sunucunun çıkardıkları.
type ChatQuestion struct {
	Text          string
	Window        time.Duration  // kullanıcının söylediği pencere (0 = söylemedi)
	EndpointShift time.Duration  // "düne göre": kötüleşme tabanının kayması (0 = önceki eşit pencere)
	Loc           *time.Location // kullanıcının saat dilimi
}

type chatQuestionKey struct{}

func WithChatQuestion(ctx context.Context, q ChatQuestion) context.Context {
	return context.WithValue(ctx, chatQuestionKey{}, q)
}

func chatQuestionFrom(ctx context.Context) ChatQuestion {
	if !ChatReadsOn(ctx) {
		return ChatQuestion{}
	}
	q, _ := ctx.Value(chatQuestionKey{}).(ChatQuestion)
	return q
}

// ── log artışı ───────────────────────────────────────────────────────

const (
	spikeMeaningPts   = 5.0 // artıştaki pay tabandakinden en az bu kadar puan büyük
	spikeMeaningRatio = 1.5 // ya da en az bu kat (ve 2 puandan çok)
	spikeMeaningMin   = 2.0
)

// meaningfulSpikeContributors — SAF: payı neredeyse değişmeyen değer artışla
// birlikte büyümüştür, onu açıklamaz (%55,3 → %55,6).
func meaningfulSpikeContributors(in []SpikeContributor) []SpikeContributor {
	out := []SpikeContributor{}
	for _, c := range in {
		if c.New || c.LiftPts >= spikeMeaningPts || c.LiftPts > spikeMeaningMin && c.SpikePct >= spikeMeaningRatio*c.BasePct {
			c.Rank = len(out) + 1
			out = append(out, c)
		}
	}
	return out
}

// spikeLocalTR — SAF: artışın saatleri kullanıcının diliminde, hazır metin;
// model epoch'tan saat çıkarırken dakikayı düşürüyordu.
func spikeLocalTR(from, to time.Time, loc *time.Location) string {
	f, t := from.In(loc), to.In(loc)
	end := t.Format("15:04")
	if f.YearDay() != t.YearDay() {
		end = t.Format("02.01 15:04")
	}
	return f.Format("02.01 15:04") + " ile " + end + " arası (" + loc.String() + ")"
}

// spikeAskedWindow — SAF: sorulan pencere modelin seçtiğinden darsa odur
// (0 = modelin seçimi kalır). Okuma asla büyümez.
func spikeAskedWindow(ctx context.Context, window string) time.Duration {
	w := chatQuestionFrom(ctx).Window
	picked := time.Duration(cosreWindowSeconds[window]) * time.Second
	if w <= 0 || picked <= 0 || w >= picked {
		return 0
	}
	return w
}

// patternsWindowGapTR — SAF: desen okuması en çok 30 dakikadır; daha uzun bir
// pencere sorulduysa aradaki fark açıkça yazılır.
func patternsWindowGapTR(ctx context.Context, read time.Duration) string {
	w := chatQuestionFrom(ctx).Window
	if w <= read {
		return ""
	}
	return fmt.Sprintf(" Sorulan pencere son %s; bu okuma yalnız son %s. Bunu söyle, sonucu sorulan pencerenin tamamı diye sunma.", durationTR(w), durationTR(read))
}

func durationTR(d time.Duration) string {
	h, m := int(d/time.Hour), int(d%time.Hour/time.Minute)
	switch {
	case h > 0 && m > 0:
		return fmt.Sprintf("%d saat %d dakika", h, m)
	case h > 0:
		return fmt.Sprintf("%d saat", h)
	}
	return fmt.Sprintf("%d dakika", m)
}

// ── kötüleşen endpoint'lerin tabanı ──────────────────────────────────

// endpointBase — kıyas tabanının adı: alan değeri ve Türkçesi.
func endpointBase(shift time.Duration) (key, tr string) {
	switch shift {
	case 0:
		return "previous_equal_window", "önceki eşit pencere"
	case 24 * time.Hour:
		return "same_window_yesterday", "dünün aynı saatleri"
	case 7 * 24 * time.Hour:
		return "same_window_last_week", "geçen haftanın aynı saatleri"
	}
	return "same_window_earlier", fmt.Sprintf("%s önceki aynı uzunlukta pencere", durationTR(shift))
}

// endpointBaseNote — SAF: nottaki "önceki eşit pencere" okunan tabanla değişir.
func endpointBaseNote(note string, shift time.Duration) string {
	if shift == 0 {
		return note
	}
	_, tr := endpointBase(shift)
	note = "Kıyas tabanı " + tr + ". " + note
	return strings.NewReplacer(
		"Önceki eşit pencereye göre", "Bu tabana göre", "Önceki eşit pencerede", "Bu tabanda", "Önceki pencere okunamadı", "Taban okunamadı",
	).Replace(note)
}

// ── en az hata veren servisler ───────────────────────────────────────

const sortAscSuffix = " asc"

// sortHint — SAF: "error_rate asc" → ölçü ve yön.
func sortHint(h string) (key string, asc bool) {
	key = strings.TrimSuffix(h, sortAscSuffix)
	return key, key != h
}

// leastServices — SAF: ölçüsü en düşük n servis; eşitlikte çok çağrılan önce
// (hatasızlar arasında en çok iş yapan en anlamlısıdır). zero: ölçüsü 0 olanlar.
func leastServices(rows []chstore.ServiceSummary, key string, n int) (out []chstore.ServiceSummary, zero int) {
	val := func(r chstore.ServiceSummary) float64 {
		if key == "p99_ms" {
			return r.P99Ms
		}
		return r.ErrorRate
	}
	out = append(out, rows...)
	sort.SliceStable(out, func(i, j int) bool {
		if a, b := val(out[i]), val(out[j]); a != b {
			return a < b
		}
		return out[i].SpanCount > out[j].SpanCount
	})
	for _, r := range out {
		if val(r) == 0 {
			zero++
		}
	}
	return out[:min(n, len(out))], zero
}

// leastNoteTR — SAF: eşitlik sayısı; "ilk beşi" tek cevap gibi durmasın.
func leastNoteTR(read, zero, shown int) string {
	n := fmt.Sprintf("%d servis okundu, ölçüsü en düşük olandan yukarı sıralı.", read)
	if zero > shown {
		n += fmt.Sprintf(" Bunların %d tanesi hiç hata vermedi; gösterilenler aralarında en çok çağrı alanlardır. Bunu söyle.", zero)
	}
	return n
}

// ── adıyla runbook ───────────────────────────────────────────────────

// runbookAskWords — başlıkta aranmayan soru sözcükleri.
var runbookAskWords = map[string]bool{"runbook": true, "service": true, "servis": true, "servisi": true, "diyor": true, "var": true, "için": true, "ne": true, "nasıl": true, "yapıyoruz": true}

// runbookByName — SAF: servise bağlı runbook yokken başlığı soruyla örtüşen
// runbook. En az iki sözcük (servis adının parçası dahil, yalnız o değil)
// tutmalı; tek ortak sözcük başka konunun kaydını getirir.
func runbookByName(books []chstore.Runbook, service, question string) (chstore.Runbook, bool) {
	svcTerms := map[string]bool{}
	for _, t := range knowledgeTerms(service) {
		svcTerms[t] = true
	}
	best, bestN := chstore.Runbook{}, 0
	for _, rb := range books {
		if !rb.Enabled {
			continue
		}
		title, n, topic := strings.ToLower(rb.Title), 0, false
		for _, t := range knowledgeTerms(service + " " + question) {
			stem := []rune(t)
			if len(stem) > 5 { // ek farkı: "havuzu" / "havuzunda"
				stem = stem[:5]
			}
			if runbookAskWords[t] || !strings.Contains(title, string(stem)) {
				continue
			}
			n++
			topic = topic || !svcTerms[t]
		}
		if topic && n >= 2 && n > bestN {
			best, bestN = rb, n
		}
	}
	return best, bestN > 0
}

// ── kapsamsız attribute listesi ──────────────────────────────────────

const attrFleetServices = 3

// mergeScopedAttrs — SAF: birkaç servisin anahtarları tek listede, sayılar toplam.
func mergeScopedAttrs(sets [][]chstore.ServiceAttrRow, top int) []chstore.ServiceAttrRow {
	type key struct{ k, scope string }
	at := map[key]int{}
	var out []chstore.ServiceAttrRow
	for _, set := range sets {
		for _, r := range set {
			i, ok := at[key{r.Key, r.Scope}]
			if !ok {
				at[key{r.Key, r.Scope}] = len(out)
				out = append(out, r)
				continue
			}
			out[i].Occurrences += r.Occurrences
			if len(out[i].SampleValues) == 0 {
				out[i].SampleValues = r.SampleValues
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Occurrences > out[j].Occurrences })
	return out[:min(top, len(out))]
}

// ── trace'in logları ─────────────────────────────────────────────────

// stampTraceLogWindow — SAF: trace'in logları kendi saatlerinde arandı; boşsa
// aralığı büyütmek yeni satır getirmez. "Bağlı log yok" hükmü yalnız süzgeçsiz
// ve tam okumada verilir.
func stampTraceLogWindow(out map[string]any, from, to time.Time, rows int, p searchLogsPlan, partial bool) {
	out["from_iso"], out["to_iso"] = iso(from), iso(to)
	if rows > 0 {
		return
	}
	const own = "bu trace'in kendi saatleri arandı (span saatlerinin 5 dakika öncesi ve sonrası)"
	filters := traceLogFilters(p)
	switch {
	case partial:
		out["reasons"] = []string{own + "; log deposu kısmi yanıt verdi ve satır gelmedi. Log olup olmadığı bilinmiyor; yok deme"}
	case len(filters) > 0:
		out["reasons"] = []string{own + "; süzgece uyan satır yok (" + strings.Join(filters, ", ") + "). Trace'in başka logları olabilir: süzgeci bırakıp yeniden ara. Aralığı genişletmek sonucu değiştirmez"}
	default:
		out["reasons"] = []string{own + ", ona bağlı log satırı yok; aralığı genişletmek sonucu değiştirmez. Servis log yazmıyor ya da satıra trace kimliği koymuyor olabilir"}
	}
}

// traceLogFilters — SAF: trace kapsamını daraltan süzgeçlerin adları.
func traceLogFilters(p searchLogsPlan) []string {
	var out []string
	add := func(name, v string) {
		if v != "" {
			out = append(out, name+"="+v)
		}
	}
	if p.SevMin > 0 {
		add("severity", p.Severity)
	}
	add("words", p.Words)
	add("exclude", p.Exclude)
	add("client_ip", p.ClientIP)
	add("pod", p.Pod)
	add("env", p.Env)
	return out
}

// ── iş kuralı reddi ──────────────────────────────────────────────────

var (
	businessRejectRe = regexp.MustCompile(`insufficient (?:funds|balance|credit|stock)|balance (?:is )?(?:below|insufficient|too low)|` +
		`(?:transfer|transaction|withdrawal|card|credit|spending|daily|monthly|account|customer) (?:\pL+ )?limit (?:is )?exceeded|exceeds (?:the )?(?:daily|monthly|card|credit|account|transfer) limit|` +
		`(?:account|card) (?:is )?(?:closed|blocked|frozen|expired|inactive)|(?:loan|card|payment|credit|application|kyc)(?: \pL+)? (?:declined|rejected)|consent (?:is )?(?:revoked|expired)|` +
		`yetersiz (?:bakiye|limit|stok)|bakiye(?:niz|si)? yetersiz|(?:gunluk|aylik|kart|kredi|havale|hesap) limit\pL* (?:asildi|asiyor|yetersiz)|(?:hesap|kart) (?:kapali|bloke\pL*)|(?:basvuru|kredi) reddedildi`)
	technicalFailRe = regexp.MustCompile(`time[ds]?[ -]?out|deadline|connect|refused|\breset\b|unavailable|unreachable|circuit|rate.?limit|throttl|too many|memory|\bpool\b|thread|deadlock|` +
		`\bora-|sqlstate|internal (?:server )?error|null ?pointer|unauthori|forbidden|permission|zaman asimi|baglant|erisile|ulasila|beklenmeyen|sistem hatasi|\bariza|teknik`)
	rejectFolder = strings.NewReplacer("İ", "i", "I", "i", "ı", "i", "Ş", "s", "ş", "s", "Ğ", "g", "ğ", "g", "Ü", "u", "ü", "u", "Ö", "o", "ö", "o", "Ç", "c", "ç", "c", "_", " ")
)

// BusinessRejectMessage — SAF: hata metni iş kuralı reddi söylüyor ve teknik
// arıza izi taşımıyor ("insufficient funds"). Kuşkuda false.
func BusinessRejectMessage(msg string) bool {
	text := strings.ToLower(rejectFolder.Replace(msg))
	return businessRejectRe.MatchString(text) && !technicalFailRe.MatchString(text)
}

// businessRejectNoteTR — SAF: trace'teki hataların HEPSİ iş kuralı reddi
// söylüyorsa hazır hüküm. Kuşkuda "" : gerçek arızaya iş reddi demek ipucu
// vermemekten kötüdür. Mesajsız hata yalnız kökte kabul edilir (alttaki ret
// yukarı yansır).
func businessRejectNoteTR(errs []etErr, total int, rootService, rootName string) string {
	said := ""
	if len(errs) == 0 || total != len(errs) {
		return ""
	}
	for _, e := range errs {
		msg := strings.TrimSpace(e.Status + " " + e.ExMsg)
		text := strings.ToLower(rejectFolder.Replace(msg + " " + e.ExType))
		switch {
		case msg == "" && e.ExType == "" && e.Service == rootService && e.Name == rootName:
		case technicalFailRe.MatchString(text) || !businessRejectRe.MatchString(text):
			return ""
		case said == "":
			said = promptfmt.FenceSafe(msg)
		}
	}
	if said == "" {
		return ""
	}
	return "İş kuralı reddi, arıza değil: hata metinleri bunu söylüyor (\"" + truncateRunes(said, 80) + "\") ve teknik arıza izi yok. İstek kural gereği reddedilmiş; kök neden, bozulma ya da arıza diye anlatma."
}
