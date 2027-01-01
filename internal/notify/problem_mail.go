package notify

// problem_mail.go — Problem e-postasının okunur düzeni (operatör onayı,
// 2027-01-01; örnek: docs/frontend/mockups/problem-maili.html). Okuyan kişi
// dedektörü değil sorunu görür: ne oldu, ne zamandır, normali ne, nerede, en
// sık hangi hata, öncesinde ne değişti ve tek tıkla Problem'in kendisi.
//
// KAPSAM: yalnız Problem. Exception grubu, P1 anonsu, Oracle özeti, incident,
// bakım özeti ve `legacy` şablonu eski düzende BAYT BAYT kalır
// (problem_mail_pin_test.go). Sohbet kanalları, webhook, e-posta konusu ve
// konuşma başlıkları da değişmez.
//
// KURAL: veri yoksa kutu ya da satır yazılmaz. Sıfır, tahmin ya da ölçülmemiş
// değer basılmaz. Dedektör iç ayrıntısı (güven, kapı, kaynak, kural, metrik)
// Problem'in sayfasındadır, mailde değil.
//
// Outlook (Word motoru): iç içe tablo, dolgu <td>'de, <a> dolgu taşımaz, flex
// ve grid yok. Her dinamik alan mailSeg / esc üzerinden kaçışlı basılır.

import (
	"cmp"
	"context"
	"fmt"
	"html"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/tzdefault"
)

const (
	mailRed   = "#dc2626"
	mailAmber = "#b45309"
	mailGreen = "#16a34a"
	mailGrey  = "#6b7280"
	mailInk   = "#111827"
)

// mailSeg — satır içi parça; Text "\n" taşıyabilir.
type mailSeg struct {
	Text string
	Bold bool
	Href string
}

func seg(s string) mailSeg  { return mailSeg{Text: s} }
func bold(s string) mailSeg { return mailSeg{Text: s, Bold: true} }

type mailFact struct{ Label, Value, Sub, Color string }

type mailRow struct {
	Label string
	Segs  []mailSeg
}

type mailLink struct{ Label, Href string }

// problemMail — mailin içeriği; HTML ve düz metin aynı yapıdan yazılır.
type problemMail struct {
	Color, Tag, Title, URL string
	Lead                   []mailSeg
	Facts                  []mailFact
	Chart                  *drawnChart
	Rows                   []mailRow
	AI                     string
	Links                  []mailLink
	Why, Mute, Kind, Quest string
}

// usesProblemMail — SAF: bu konu yeni Problem düzeniyle mi gider. Hayır
// diyenler eski düzende kalır (dosya başı, KAPSAM).
func usesProblemMail(p chstore.Problem) bool {
	return p.RuleID != "" && p.Kind != chstore.NotifyKindIncident &&
		!strings.HasPrefix(p.RuleID, "incident:") &&
		!strings.HasPrefix(p.RuleID, chstore.ExceptionGroupRulePrefix) &&
		!strings.HasPrefix(p.RuleID, "exception:") && p.RuleID != "exception-storm" && // bütün exception bildirimleri eski düzende (operatör)
		!strings.HasPrefix(p.ID, maintSummaryIDPrefix)
}

// mailBodies — e-postanın düz metin ve HTML gövdesi: Problem okunur düzende,
// öteki konular standart şablonda, görünüm yoksa (`legacy`, Test) eski biçimde.
func (n *Notifier) mailBodies(ctx context.Context, ch string, p chstore.Problem, rc *chstore.RootCauseHypothesis, ex mailExtras, ignore, q string) (string, string) {
	v := alertViewOf(ctx)
	switch {
	case v == nil:
		return n.withSREEmail(ctx, n.buildEmailBodyQ(p, rc, ignore, q), n.buildEmailHTMLQ(p, rc, ignore, q))
	case !usesProblemMail(p):
		return n.withSREEmail(ctx, n.buildEmailBodyTRQ(v, p, rc, ignore, q), n.buildEmailHTMLTRQ(v, p, rc, ignore, q))
	}
	m := n.composeProblemMail(v, p, rc, ex, ch, ignore, q)
	return n.withSREEmail(ctx, n.problemMailText(m), n.problemMailHTML(m))
}

// ── Ölçü: türün tek büyük sayısı ve düz başlığı ──────────────────────────

// mailStory — bir Problem türünün düz anlatımı.
type mailStory struct {
	Subject  string // ölçülemedi başlığının öznesi
	Title    string // sürerken
	Resolved string // düzelince ("" = başlık aynı kalır)
	Noun     string // ölçülemedi başlığındaki ad: "hata oranı"
	Normal   string // giriş cümlesinin sonu: "Normalde bu oran %0,3."
	Fact     *mailFact
	NormalIn string // kutunun altı: "normal %0,3"
	NowIn    string // yalnız sürerken kutunun altı: "en yüksek, şimdi %12"
	Extra    []mailFact
	Rows     []mailRow
	OpScoped bool // başlık zaten bir işlemi söylüyor
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func rateText(v float64) string { return chstore.TRNum(v) + " / sn" }

// mlArgNum — SAF: ML manşet anahtarındaki sayı ("6.8%", "2,900 ms", "5,200").
func mlArgNum(m *chstore.StdMsg, key string) (float64, bool) {
	s, ok := m.A[key].(string)
	if !ok {
		return 0, false
	}
	s = strings.ReplaceAll(strings.TrimSuffix(strings.TrimSuffix(s, "%"), " ms"), ",", "")
	v, err := strconv.ParseFloat(s, 64)
	return v, err == nil && finite(v)
}

func mlArg(m *chstore.StdMsg, key string) string {
	s, _ := m.A[key].(string)
	return s
}

// plainHeadline — SAF: standart manşet, tiresiz ve noktasız.
func plainHeadline(h string) string {
	return strings.TrimSuffix(strings.TrimSpace(strings.ReplaceAll(h, " — ", ", ")), ".")
}

var dbCallersRe = regexp.MustCompile(`([0-9]+) çağıran servis etkilendi \(([^)]+)\)`)

// engineRootRe — yeni motorun "Kök neden: <ad> (güven …): <gerekçe>" satırı.
var engineRootRe = regexp.MustCompile(`(?m)^Kök neden: (.+?)(?: \((?:güven zayıf|belirsiz)\))?(: .+)?$`)

var hostDiskRe = regexp.MustCompile(`(\S+) diski %[0-9]+ dolu, ([0-9.]+) GB boş · sunucu (.+?)(?: · |$)`)

// problemStory — SAF: tür → anlatım. Tanınmayan tür standart manşetle gider,
// kutusuz; anlamsız sayı (0/0, sinyal adedi) hiçbir türde basılmaz.
func problemStory(std chstore.ProblemStandard, p chstore.Problem) mailStory {
	sp := ""
	if std.Subject != "" {
		sp = std.Subject + ": "
	}
	v, n := p.Value, p.Threshold
	okV, okN := finite(v), finite(n) && n > 0
	down := p.Comparator == "<"
	s := mailStory{Subject: std.Subject, Title: plainHeadline(std.Headline)}
	// fact — birincil kutu; normal = taban mı, uyarı sınırı mı.
	fact := func(label, value, normalLabel, normal string) {
		s.Fact = &mailFact{Label: label, Value: value}
		if normal != "" {
			s.NormalIn = normalLabel + " " + normal
		}
	}
	limit := func(text string) {
		if okN {
			s.NormalIn, s.Normal = "uyarı sınırı "+text, "Uyarı sınırı "+text+"."
		}
	}

	if l := std.Lag; l != nil {
		s.Title = sp + "Kafka'da " + chstore.TRCount(l.Observed) + " mesaj birikti"
		s.Resolved, s.Noun = sp+"Kafka birikmesi bitti", "Kafka birikmesi"
		fact("Bekleyen mesaj", chstore.TRCount(l.Observed), "normal", chstore.TRCount(l.Baseline))
		s.Normal = "Normalde " + chstore.TRCount(l.Baseline) + " mesaj bekler."
		if l.Topic != "" {
			segs := []mailSeg{bold(l.Topic)}
			if l.More > 0 {
				segs = append(segs, seg(fmt.Sprintf("\n%d topic daha birikiyor", l.More)))
			}
			s.Rows = append(s.Rows, mailRow{"En çok nerede", segs})
		}
		if l.Pattern != "" {
			s.Rows = append(s.Rows, mailRow{"Not", []mailSeg{seg(l.Pattern)}})
		}
		return s
	}
	if m := std.HeadlineMsg; m != nil && strings.HasPrefix(m.K, "h.ml") {
		s.fromML(m)
		return s
	}

	switch std.Kind {
	case "anomaly.error_rate", "anomaly.error_rate.ramp":
		if !okV {
			return s
		}
		who := "işlemlerin"
		if std.Evidence.Source == chstore.StdSourceVM {
			who = "isteklerin" // VM sayacı istek sayar; span yedeği her işlemi
		}
		s.errRate(sp, who, v, n)
		if down {
			s.Title = sp + "hata oranı " + chstore.TRPct(v) + " oldu, olağandan düşük"
		}
	case "anomaly.p99_ms":
		if !okV {
			return s
		}
		s.latency(sp, "en yavaş %1", v, n)
		if down {
			s.Title = sp + "yanıt süresi " + chstore.TRMs(v) + "'ye indi, olağandan kısa"
		}
	case "svc_slowdown", "svc_slowdown.collapse":
		if !okV {
			return s
		}
		s.latency(sp, "en yavaş %1", v, n)
		s.Title = sp + "birçok işlem yavaşladı"
		if std.Kind == "svc_slowdown.collapse" {
			s.Title = sp + "trafik çöktü, kalan istekler yavaş"
		}
		if r, ok := slowestOp(p.Description); ok {
			s.Rows = append(s.Rows, r)
		}
	case "anomaly.request_rate":
		if !okV {
			return s
		}
		s.Title = sp + "trafik arttı"
		if okN && v < n {
			s.Title = sp + "trafik %" + chstore.TRNum((1-v/n)*100) + " azaldı"
		} else if down {
			s.Title = sp + "trafik azaldı"
		}
		s.Resolved, s.Noun = sp+"trafik normale döndü", "trafik"
		fact("Trafik", rateText(v), "normal", "")
		if okN {
			s.NormalIn = "normal " + rateText(n)
			s.Normal = "Normalde saniyede " + chstore.TRNum(n) + " istek gelir."
		}
	case "anomaly.service_silent":
		s.Title, s.Resolved, s.Noun = sp+"hiç istek gelmiyor", sp+"istekler yeniden geliyor", "trafik"
	case "db_health":
		if m := dbCallersRe.FindStringSubmatch(p.Description); m != nil {
			s.Rows = append(s.Rows, mailRow{"Etkilenen", []mailSeg{seg(m[1] + " servis: " + mailClip(m[2], 160))}})
		}
		if !okV {
			return s
		}
		switch p.Metric {
		case chstore.DBHealthMetricErrorPct:
			num := chstore.TRNum(v)
			s.Title = sp + "veritabanı çağrılarının %" + num + chstore.TRPossessive(num) + " hata veriyor"
			s.Resolved, s.Noun = sp+"veritabanı hataları normale döndü", "veritabanı hata oranı"
			fact("Hata oranı", chstore.TRPct(v), "", "")
			limit(chstore.TRPct(n))
		case chstore.DBHealthMetricP99Ms:
			s.Title = sp + "veritabanı yanıt süresi " + chstore.TRMs(v) + "'ye çıktı"
			s.Resolved, s.Noun = sp+"veritabanı yanıt süresi normale döndü", "veritabanı yanıt süresi"
			fact("Yanıt süresi", chstore.TRMs(v), "", "")
			limit(chstore.TRMs(n))
		default:
			s.Title = sp + "5 dakikada " + chstore.TRCount(v) + " veritabanı hatası"
			s.Resolved, s.Noun = sp+"veritabanı hataları normale döndü", "veritabanı hataları"
			fact("Veritabanı hatası", chstore.TRCount(v), "", "")
			limit(chstore.TRCount(n))
		}
	case "db_capacity":
		if okV && v > 0 {
			num := chstore.TRNum(v)
			s.Title = sp + "kapasitenin %" + num + chstore.TRPossessive(num) + " dolu"
			s.Resolved, s.Noun = sp+"kapasite normale döndü", "kapasite"
			fact("Doluluk", chstore.TRPct(v), "", "")
			limit(chstore.TRPct(n))
		}
	case "db_slow_stmt":
		if okV && v > 0 {
			s.Title, s.Noun = sp+"bir SQL ifadesi "+chstore.TRMs(v)+" sürüyor", "SQL ifadesinin süresi"
			fact("SQL süresi", chstore.TRMs(v), "", "")
			limit(chstore.TRMs(n))
		}
		if i := strings.Index(p.Description, " via "); i >= 0 && strings.HasPrefix(p.Description, "Slow SQL:") {
			if _, sql, ok := strings.Cut(p.Description[i:], ": "); ok && strings.TrimSpace(sql) != "" {
				s.Rows = append(s.Rows, mailRow{"SQL", []mailSeg{seg(mailClip(sql, 200))}})
			}
		}
	case "runtime.gc":
		if !okV || v <= 0 {
			return s
		}
		s.Noun = "Java bellek temizliği"
		s.Resolved = sp + "Java bellek temizliği normale döndü"
		if p.Metric == "runtime.jvm_gc" {
			s.Title = sp + "Java bellek temizliği uzun sürüyor"
			fact("Duraklama", chstore.TRMs(v), "", "")
			limit(chstore.TRMs(n))
		} else {
			s.Title = sp + "Java bellek temizliğine çok zaman harcıyor"
			fact("Temizliğe giden süre", chstore.TRPct(v), "", "")
			limit(chstore.TRPct(n))
		}
	case "runtime.host_disk":
		s.Noun = "disk doluluğu"
		if m := hostDiskRe.FindStringSubmatch(p.Description); m != nil {
			s.Subject = m[3]
			s.Title = m[3] + ": " + m[1] + " diski doluyor"
			s.Resolved = m[3] + ": " + m[1] + " diskinde yer açıldı"
			if gb, err := strconv.ParseFloat(m[2], 64); err == nil {
				s.Extra = append(s.Extra, mailFact{Label: "Boş yer", Value: chstore.TRNum(gb) + " GB"})
			}
		}
		if okV && v > 0 {
			fact("Doluluk", chstore.TRPct(v), "", "")
			limit(chstore.TRPct(n))
		}
	case "host_service", "iis_pool", "self", "runtime.dotnet":
		if d := mailDetail(p.Description); d != "" {
			s.Rows = append(s.Rows, mailRow{"Ayrıntı", []mailSeg{seg(d)}})
		}
	case "monitor":
		s.Noun = "kontrol"
		if _, r, ok := strings.Cut(p.Description, "Reason: "); ok {
			r, _, _ = strings.Cut(r, "\n")
			if r = mailClip(r, 200); r != "" {
				s.Rows = append(s.Rows, mailRow{"Hata", []mailSeg{seg(r)}})
			}
		}
	case "anomaly.ext_down":
		if _, r, ok := strings.Cut(p.Description, "Son hata: "); ok {
			r, _, _ = strings.Cut(r, ". Bu süre")
			if r = mailClip(r, 200); r != "" {
				s.Rows = append(s.Rows, mailRow{"Hata", []mailSeg{seg(r)}})
			}
		}
	case "anomaly.ext":
		if okV && v > 0 {
			fact("Değer", chstore.TRNum(v), "normal", "")
			if okN {
				s.NormalIn, s.Normal = "normal "+chstore.TRNum(n), "Normalde "+chstore.TRNum(n)+"."
			}
		}
	case "slo":
		s.Title, s.Noun = sp+"hata bütçesi hızla tükeniyor", "hata bütçesi"
		s.Resolved = sp + "hata bütçesi normale döndü"
		if okV && v > 0 {
			fact("Tükenme hızı", chstore.TRNum(v)+" kat", "", "")
			limit(chstore.TRNum(n) + " kat")
		}
	case "engine":
		if t := strings.TrimSpace(std.Impact.Primary.Text); t != "" {
			s.Rows = append(s.Rows, mailRow{"Etki", []mailSeg{seg(strings.TrimPrefix(t, "Etkilenen: "))}})
		}
		if m := engineRootRe.FindStringSubmatch(p.Description); m != nil {
			s.Rows = append(s.Rows, mailRow{"Olası neden", []mailSeg{bold(m[1]), seg(m[2] + "\nOtomatik tahmin, kesin değil.")}})
		}
		// Threshold burada olağan değer ya da (taban yoksa) sınırdır; hangisi
		// olduğu satırdan okunamadığı için normali yazılmaz.
		if !okV || v <= 0 {
			return s
		}
		switch {
		case p.Metric == "error_rate":
			s.Noun = "hata oranı"
			fact("Hata oranı", chstore.TRPct(v), "", "")
		case strings.HasSuffix(p.Metric, "_ms"):
			s.Noun = "yanıt süresi"
			fact("Yanıt süresi", chstore.TRMs(v), "", "")
		}
	case "anomaly_cluster":
		s.Title = sp + "sorun başka servislere yayılıyor"
		s.Resolved = sp + "yayılan sorun bitti"
	case "rule.builtin", "rule.user":
		ruleStory(&s, std, p)
	}
	return s
}

// ruleStory — operatörün ya da ürünün eşik kuralı: ölçülen değer ve sınır.
func ruleStory(s *mailStory, std chstore.ProblemStandard, p chstore.Problem) {
	who, name, ok := strings.Cut(strings.TrimSpace(std.Headline), "kural ihlali — ")
	if ok {
		s.Title = who + name + " kuralı tetiklendi"
		s.Resolved = who + name + " kuralı normale döndü"
	}
	if !finite(p.Value) || !finite(p.Threshold) || (p.Value == 0 && p.Threshold == 0) {
		return
	}
	f := func(v float64) string {
		switch std.Impact.Primary.Unit {
		case "%":
			return chstore.TRPct(v)
		case "ms":
			return chstore.TRMs(v)
		}
		return chstore.TRNum(v)
	}
	s.Fact = &mailFact{Label: "Değer", Value: f(p.Value)}
	s.NormalIn, s.Normal = "sınır "+f(p.Threshold), "Kuralın sınırı "+f(p.Threshold)+"."
}

// errRate — hata oranı anlatımı (yüzde). normal ≤ 0: olağan hâli hatasız.
func (s *mailStory) errRate(sp, who string, val, normal float64) {
	num := chstore.TRNum(val)
	s.Title = sp + who + " %" + num + chstore.TRPossessive(num) + " hata veriyor"
	s.Resolved, s.Noun = sp+"hata oranı normale döndü", "hata oranı"
	s.Fact = &mailFact{Label: "Hata oranı", Value: chstore.TRPct(val)}
	s.Normal = "Normalde neredeyse hiç hata yok."
	if finite(normal) && normal > 0 {
		s.NormalIn, s.Normal = "normal "+chstore.TRPct(normal), "Normalde bu oran "+chstore.TRPct(normal)+"."
	}
}

// latency — yanıt süresi anlatımı (ms); which = hangi istekler ("en yavaş %1").
func (s *mailStory) latency(sp, which string, val, normal float64) {
	s.Title = sp + "yanıt süresi " + chstore.TRMs(val) + "'ye çıktı"
	s.Resolved, s.Noun = sp+"yanıt süresi normale döndü", "yanıt süresi"
	s.Fact = &mailFact{Label: "Yanıt süresi", Value: chstore.TRMs(val)}
	s.NormalIn = which
	if finite(normal) && normal > 0 {
		s.NormalIn += ", normal " + chstore.TRMs(normal)
		s.Normal = "Normalde " + chstore.TRMs(normal) + "."
	}
}

// fromML — ML cümlesinin anahtarından anlatım. Değer cümledekiyle aynıdır;
// satırın Value'su hata oranında 0–1 kesirdir ve burada okunmaz.
func (s *mailStory) fromML(m *chstore.StdMsg) {
	svc, op := mlArg(m, "svc"), mlArg(m, "op")
	sp, who := svc+": ", "isteklerin"
	if op != "" {
		who, s.OpScoped = op+" isteklerinin", true
	}
	v, okV := mlArgNum(m, "v")
	n, _ := mlArgNum(m, "n")
	switch k := m.K; {
	case strings.HasPrefix(k, "h.mlErrPeak"), strings.HasPrefix(k, "h.mlEpErrPeak"):
		p, ok := mlArgNum(m, "p")
		if !ok {
			return
		}
		s.errRate(sp, who, p, n)
		if okV {
			s.Title = strings.TrimSuffix(s.Title, "veriyor") + "verdi, şimdi " + chstore.TRPct(v)
			s.NowIn = "en yüksek, şimdi " + chstore.TRPct(v)
		}
	case strings.HasPrefix(k, "h.mlErr"), strings.HasPrefix(k, "h.mlEpErr"):
		if okV {
			s.errRate(sp, who, v, n)
		}
	case strings.HasPrefix(k, "h.mlRt"), strings.HasPrefix(k, "h.mlEpRt"):
		if !okV {
			return
		}
		which := "orta değer"
		if strings.Contains(k, "RtSlow") {
			which = "en yavaş %10"
		}
		if op != "" {
			sp += op + " "
		}
		s.latency(sp, which, v, n)
	case strings.HasPrefix(k, "h.mlOom"):
		s.Subject = mlArg(m, "wl")
		s.Title = mlArg(m, "wl") + ": podlar bellek sınırını aştığı için kapatıldı"
		s.Resolved, s.Noun = mlArg(m, "wl")+": podlar artık bellek yüzünden kapanmıyor", "pod bellek durumu"
		s.Fact = &mailFact{Label: "Kapatılma", Value: mlArg(m, "m") + " kez", Sub: "son " + mlArg(m, "win") + " dakikada, " + mlArg(m, "n") + " pod"}
		if l := mlArg(m, "lim"); l != "" {
			s.Extra = append(s.Extra, mailFact{Label: "Bellek sınırı", Value: l + " Mi"})
		}
	case strings.HasPrefix(k, "h.mlMemLeak"):
		s.Subject = mlArg(m, "wl")
		s.Title = mlArg(m, "wl") + ": pod belleği sürekli artıyor"
		s.Resolved, s.Noun = mlArg(m, "wl")+": pod belleği artık artmıyor", "pod belleği"
		tr := func(k string) string { return strings.Replace(mlArg(m, k), ".", ",", 1) }
		s.Fact = &mailFact{Label: "Bellek", Value: tr("to"), Sub: mlArg(m, "win") + " saat önce " + tr("from")}
		if l := tr("lim"); l != "" {
			s.Extra = append(s.Extra, mailFact{Label: "Bellek sınırı", Value: l})
		}
		if sec, ok := m.A["etaSec"].(float64); ok && finite(sec) && sec > 0 {
			s.Normal = "Bu hızla sınıra yaklaşık " + durationWords(int64(sec)) + " sonra ulaşır."
		}
	}
}

// slowestOp — SAF: yaygın yavaşlama açıklamasındaki ilk işlem.
var slowestOpRe = regexp.MustCompile(`En yavaş: (.+?) ([0-9]+(?:\.[0-9]+)?) (ms|s) \(taban ([0-9]+(?:\.[0-9]+)?) (ms|s)\)`)

func slowestOp(desc string) (mailRow, bool) {
	m := slowestOpRe.FindStringSubmatch(desc)
	if m == nil {
		return mailRow{}, false
	}
	ms := func(num, unit string) string {
		v, _ := strconv.ParseFloat(num, 64)
		if unit == "s" {
			v *= 1000
		}
		return chstore.TRMs(v)
	}
	return mailRow{"En çok nerede", []mailSeg{bold(m[1]), seg("\n" + ms(m[2], m[3]) + ", normalde " + ms(m[4], m[5]))}}, true
}

// ── Zaman ───────────────────────────────────────────────────────────────

// durationWords — SAF: "26 dakika" · "3 saat 10 dakika" · "2 gün 3 saat".
func durationWords(sec int64) string {
	m := max(sec, 0) / 60
	switch h := m / 60; {
	case m < 1:
		return "1 dakikadan az"
	case h < 1:
		return fmt.Sprintf("%d dakika", m)
	case h < 24 && m%60 != 0:
		return fmt.Sprintf("%d saat %d dakika", h, m%60)
	case h < 24:
		return fmt.Sprintf("%d saat", h)
	case h%24 != 0:
		return fmt.Sprintf("%d gün %d saat", h/24, h%24)
	default:
		return fmt.Sprintf("%d gün", h/24)
	}
}

// sinceWords — SAF: "6 dakikadır" · "3 saattir" · "2 gündür".
func sinceWords(sec int64) string {
	w := durationWords(sec)
	switch {
	case strings.HasSuffix(w, "saat"):
		return w + "tir"
	case strings.HasSuffix(w, "gün"):
		return w + "dür"
	}
	return w + "dır"
}

// mailClock — SAF: "09:21"; başka gündeyse "31.12 09:21".
func mailClock(ns int64, now time.Time, loc *time.Location) string {
	t, nl := time.Unix(0, ns).In(loc), now.In(loc)
	if t.Year() != nl.Year() || t.YearDay() != nl.YearDay() {
		return t.Format("02.01 15:04")
	}
	return t.Format("15:04")
}

// atClock — SAF: "09:21'de".
func atClock(ns int64, now time.Time, loc *time.Location) string {
	t := time.Unix(0, ns).In(loc)
	n := t.Minute()
	if n == 0 {
		n = t.Hour()
	}
	return mailClock(ns, now, loc) + strings.TrimSuffix(numSuffixTR(n), "n")
}

// ── Dedektör açıklaması ─────────────────────────────────────────────────

// closeSuffixes — kapanışta açıklamaya eklenen gerekçelerin başı.
var closeSuffixes = []string{" · auto-resolved: ", " · resolved: ", " · merged into ", " Resolved on signal loss",
	" · 1 saattir ölçüm gelmiyor", " · kural tanımı değişti", " · kendiliğinden kapandı"}

// recovered — SAF: satır düzeldiği için mi kapandı. Kaynağı susan, kuralı
// kapatılan, susturulan ya da başka Problem'e katılan satır "düzeldi" diye
// anlatılmaz.
func recovered(desc string) bool {
	for _, x := range closeSuffixes[:len(closeSuffixes)-1] {
		if _, why, ok := strings.Cut(desc, x); ok && !strings.HasPrefix(why, "anomaly cleared") {
			return false
		}
	}
	return true
}

func mailClip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n])) + "…"
	}
	return s
}

// mailDetail — SAF: okunur Türkçe dedektör cümlesi, bekletme ve kapanış notu
// olmadan. Yalnız cümlesi insan için yazılmış türlerde çağrılır.
func mailDetail(desc string) string { return mailClip(stripClosing(desc), 320) }

// stripClosing — SAF: bekletme ve kapanış notu olmadan dedektör cümlesi.
func stripClosing(desc string) string {
	desc = chstore.StripProblemHold(desc)
	for _, x := range closeSuffixes {
		desc, _, _ = strings.Cut(desc, x)
	}
	return desc
}

// storyOf — SAF: kapanan satırın anlatımı. Kapanış notu ML cümlesinin ve
// manşetin tanınmasını bozar; ölçü notsuz açıklamadan okunur.
func storyOf(v *alertView, p chstore.Problem) mailStory {
	std := v.Std
	if d := stripClosing(p.Description); d != p.Description {
		p.Description = d
		clean := chstore.StandardizeProblem(p, chstore.StdFacts{Now: v.Now})
		std.Headline, std.HeadlineMsg, std.Lag = clean.Headline, clean.HeadlineMsg, clean.Lag
	}
	return problemStory(std, p)
}

// ── Bağlantılar ─────────────────────────────────────────────────────────

// svcSlowdownMinMs — yaygın yavaşlamanın yavaş trace süzgeci; Problem sayfasıyla
// aynı (svcSlowdownPivots.ts). Kuralın Threshold'u taban değerdir, sınır değil.
const svcSlowdownMinMs = 5000

// mailWindow — SAF: Problem'in penceresi, Problem sayfasının trace ve log
// bağlantılarıyla aynı (serviceHref.ts eventLifespanWindow): başlangıçtan 1
// saat önce, bitişten (sürüyorsa şimdiden) 10 dakika sonra. Başlangıç yoksa "".
func mailWindow(p chstore.Problem, now time.Time) string {
	if p.StartedAt <= 0 {
		return ""
	}
	end := now.UnixNano()
	if p.ResolvedAt != nil && *p.ResolvedAt > p.StartedAt {
		end = *p.ResolvedAt
	}
	from := (p.StartedAt - int64(time.Hour)) / int64(time.Millisecond)
	to := (end + int64(10*time.Minute) + int64(time.Millisecond) - 1) / int64(time.Millisecond)
	if from <= 0 || to <= from {
		return ""
	}
	return fmt.Sprintf("custom:%d-%d", from, to)
}

// mailSlow — SAF: konu yavaşlık mı ve yavaş trace'in alt sınırı (ms).
// minMs 0 = sınır bilinmiyor, liste en yavaş üstte sıralanır. Alt sınır yalnız
// GERÇEK eşikten gelir (kural satırı): dedektör, ML ve yeni motor Threshold'a
// olağan değeri yazar, onun hemen üstü yavaş sayılmaz. Birim kuralı
// slowTracesHref.ts ile aynı: yalnız adı "_ms" ile biten ölçü milisaniyedir.
func mailSlow(std chstore.ProblemStandard, p chstore.Problem) (minMs int64, slow bool) {
	switch std.Kind {
	case "svc_slowdown":
		return svcSlowdownMinMs, true
	case "svc_slowdown.collapse":
		return 0, true
	}
	// "vm:" = operatörün serbest metrik kuralı; adından sinyal çıkarılmaz.
	if p.Comparator == "<" || strings.HasPrefix(p.Metric, "vm:") || !strings.HasSuffix(strings.TrimSpace(p.Metric), "_ms") {
		return 0, false
	}
	if strings.HasPrefix(std.Kind, "rule.") && finite(p.Threshold) && p.Threshold > 0 {
		return int64(math.Round(p.Threshold)), true
	}
	return 0, true
}

// serviceScoped — SAF: Problem gerçekten bir servisin mi (trace, log ve deploy
// okuması anlamlı mı). Veritabanı, dış kaynak, sunucu ve kontrol dışarıda.
func serviceScoped(std chstore.ProblemStandard, p chstore.Problem) bool {
	if p.Service == "" || chstore.ProblemSubjectKind(p.Kind) != chstore.ProblemKindService || chstore.IsTopologyNodeName(p.Service) {
		return false
	}
	switch std.Family {
	case chstore.StdFamilyDB, chstore.StdFamilyExternal, chstore.StdFamilySelf, chstore.StdFamilyIncident:
		return false
	}
	switch std.Kind {
	case "monitor", "host_service", "iis_pool", "runtime.host_disk":
		return false
	}
	return true
}

// errorProblem — SAF: konu hata mı (hatalı trace ve log bağlantıları). Hata
// oranının DÜŞMESİ hata aramaz.
func errorProblem(std chstore.ProblemStandard, p chstore.Problem) bool {
	return std.Family == chstore.StdFamilyError && p.Comparator != "<"
}

// mailLinks — büyük düğmenin dışındaki bağlantılar.
func (n *Notifier) mailLinks(v *alertView, p chstore.Problem, ex mailExtras) []mailLink {
	base := n.PublicURL()
	if base == "" {
		return nil
	}
	var out []mailLink
	add := func(label, href string) { out = append(out, mailLink{label, href}) }
	scoped, rng := serviceScoped(v.Std, p), mailWindow(p, v.Now)
	q := func(kv ...string) string {
		u := url.Values{}
		for i := 0; i+1 < len(kv); i += 2 {
			u.Set(kv[i], kv[i+1])
		}
		if rng != "" {
			u.Set("range", rng)
		}
		// Açıkça boş ortam = bütün ortamlar. Yazılmazsa sayfa, okuyanın
		// tarayıcısında kalan ortam seçimiyle listeyi sessizce daraltır.
		u.Set("env", "")
		return u.Encode()
	}
	if v.Life == LifeUnmeasured {
		if scoped {
			return []mailLink{{"Servisi aç", base + "/service?" + q("name", p.Service)}}
		}
	} else if minMs, slow := mailSlow(v.Std, p); scoped && (errorProblem(v.Std, p) || slow) {
		sample, all, allQ := "Hatalı bir trace'i aç", "Hatalı trace'lerin tümü", q("service", p.Service, "hasError", "true", "rootOnly", "false")
		if !errorProblem(v.Std, p) {
			sample, all = "Yavaş bir trace'i aç", "Yavaş trace'lerin tümü"
			if minMs > 0 {
				allQ = q("service", p.Service, "minMs", strconv.FormatInt(minMs, 10), "rootOnly", "false")
			} else {
				allQ = q("service", p.Service, "sort", "duration", "rootOnly", "false")
			}
		}
		if v.Life == LifeResolved {
			sample = "Sorun sırasındaki bir trace'i aç"
		}
		if u := n.traceURL(ex.TraceID); u != "" {
			add(sample, u)
		}
		add(all, base+"/traces?"+allQ)
		add("Hata loglarını aç", base+"/logs?"+q("service", p.Service, "severity", "17"))
		if v.Std.Lag == nil {
			return out
		}
	}
	if v.Std.Kind == "db_health" {
		if sys, inst, db, ok := chstore.ParseDBHealthRuleID(p.RuleID); ok {
			kv := []string{"system", sys, "instance", inst}
			if db != "" {
				kv = append(kv, "name", db)
			}
			add("Veritabanını aç", base+"/database?"+q(kv...))
			return out
		}
	}
	// Türün kendi sayfası. Problem'in kendisine giden adım düğmeyle aynıdır.
	if h := v.Std.NextStep.Href; strings.HasPrefix(h, "/") && !strings.HasPrefix(h, "//") && !strings.HasPrefix(h, "/problems") {
		label := "İlgili sayfayı aç"
		switch {
		case strings.Contains(h, "tab=messaging"):
			label = "Kafka sekmesini aç"
		case strings.Contains(h, "tab=infra"):
			label = "Pod'ları aç"
		case strings.HasPrefix(h, "/service?"):
			label = "Servisi aç"
		case strings.HasPrefix(h, "/entity?"):
			label = "Sunucuyu aç"
		case strings.HasPrefix(h, "/hosts"):
			label = "Sunucu listesini aç"
		case strings.HasPrefix(h, "/databases"):
			label = "Veritabanlarını aç"
		case strings.HasPrefix(h, "/monitors"):
			label = "Kontrolleri aç"
		case strings.HasPrefix(h, "/external"):
			label = "Dış kaynağı aç"
		case strings.HasPrefix(h, "/system"):
			label = "Sistem sayfasını aç"
		}
		if strings.HasPrefix(h, "/service?") && rng != "" {
			h += "&" + url.Values{"range": {rng}}.Encode()
		}
		for _, page := range []string{"/service", "/entity", "/databases", "/external"} { // ortam seçimini okuyan sayfalar
			if path, _, query := strings.Cut(h, "?"); path == page && !strings.Contains(h, "env=") {
				h += map[bool]string{true: "&env=", false: "?env="}[query]
			}
		}
		add(label, base+h)
	}
	if len(out) == 0 && scoped {
		add("Servisi aç", base+"/service?"+q("name", p.Service))
	}
	return out
}

// ── İçerik ──────────────────────────────────────────────────────────────

// mailColor — SAF: sürerken önceliğin, kapanınca sonucun rengi.
func mailColor(v *alertView, p chstore.Problem) string {
	switch v.Life {
	case LifeResolved:
		if recovered(p.Description) {
			return mailGreen
		}
		return mailGrey
	case LifeUnmeasured:
		return mailGrey
	}
	switch strings.TrimSpace(p.Priority) {
	case "P1":
		return mailRed
	case "P2":
		return mailAmber
	case "":
		if strings.EqualFold(p.Severity, "critical") {
			return mailRed
		}
	}
	return mailGrey
}

// lowerTR — SAF: cümle içi küçük harf ("Hata oranı" → "hata oranı"); kısaltma kalır ("SQL süresi").
func lowerTR(s string) string {
	r := []rune(s)
	if len(r) < 2 || unicode.IsUpper(r[1]) {
		return s
	}
	r[0] = unicode.TurkishCase.ToLower(r[0])
	return string(r)
}

// mailTag — SAF: yaşam döngüsünün düz karşılığı.
func mailTag(life string, p chstore.Problem) string {
	s := "Sürüyor"
	switch life {
	case LifeResolved:
		if recovered(p.Description) {
			return "Çözüldü"
		}
		return "Kapandı"
	case LifeUnmeasured:
		return "Kapandı, ölçülemedi"
	case LifeOpened:
		s = "Yeni sorun"
	case LifeReopened:
		s = "Yeniden başladı"
	}
	if pr := strings.TrimSpace(p.Priority); pr != "" {
		return pr + " · " + s
	}
	return s
}

// composeProblemMail — içeriğin tamamı. ch = gönderen kanalın adı, ignore =
// alıcıya özel susturma bağlantısı ("" = yok), q = soru kanalı.
func (n *Notifier) composeProblemMail(v *alertView, p chstore.Problem, rc *chstore.RootCauseHypothesis, ex mailExtras, ch, ignore, q string) problemMail {
	loc := tzdefault.Location()
	st := storyOf(v, p)
	m := problemMail{Color: mailColor(v, p), Tag: mailTag(v.Life, p), Title: st.Title, URL: n.subjectURL(p),
		AI: strings.TrimSpace(p.AISummary), Chart: ex.Chart, Links: n.mailLinks(v, p, ex), Mute: ignore, Quest: q}
	ended := v.Life == LifeResolved || v.Life == LifeUnmeasured
	fixed := recovered(p.Description)

	// Ölçü kutusu: sürerken normaliyle. Kapanan satırda o anki değer YOKTUR
	// (dedektörler Value'yu bilerek son ihlalde bırakır, v0.9.977); başlık
	// değerin hangi ana ait olduğunu söyler ki şu anki sanılmasın. "En yüksek"
	// yalnız ML servis satırında doğrudur: Value orada sorun boyunca en yükseği tutar.
	if st.Fact != nil {
		f := *st.Fact
		if f.Sub == "" {
			f.Sub = cmp.Or(st.NowIn, st.NormalIn)
		}
		f.Color = m.Color
		if ended {
			f.Color, f.Sub = mailInk, st.NormalIn
			when := "Sorun sırasındaki"
			if v.Life == LifeUnmeasured {
				when = "Son ölçülen"
			}
			if chstore.IsMLSvcProblem(p.RuleID) && finite(p.Value) && p.Value > 0 && v.Std.Lag == nil {
				switch {
				case p.Metric == "error_rate":
					f.Value, when = chstore.TRPct(p.Value*100), "En yüksek"
				case strings.HasSuffix(p.Metric, "_ms"):
					f.Value, when = chstore.TRMs(p.Value), "En yüksek"
				}
			}
			f.Label = when + " " + lowerTR(f.Label)
		}
		m.Facts = append(m.Facts, f)
	}
	if !ended {
		if r := v.Std.Impact.Requests; r != nil && r.FailedPerMin > 0 {
			m.Facts = append(m.Facts, mailFact{"Hatalı istek", chstore.TRCount(r.FailedPerMin) + " / dk",
				chstore.TRCount(r.FailedPerMin+r.OKPerMin) + " istekten", mailInk})
		} else if x := math.Round(v.Std.Impact.FailedPerMin); x >= 1 && finite(x) {
			m.Facts = append(m.Facts, mailFact{"Hata", chstore.TRCount(x) + " / dk", "yaklaşık", mailInk})
		}
		m.Facts = append(m.Facts, st.Extra...)
	}

	start := p.StartedAt
	switch v.Life {
	case LifeUnmeasured:
		what := "ölçüm alınamıyor"
		if st.Noun != "" {
			what = st.Noun + " " + sinceWords(int64(chstore.ProblemHoldMax/time.Second)) + " ölçülemiyor"
		} else {
			what = sinceWords(int64(chstore.ProblemHoldMax/time.Second)) + " " + what
		}
		m.Title = what
		if s := st.Subject; s != "" {
			m.Title = s + ": " + what
		}
		m.Lead = []mailSeg{seg("Problem bu yüzden kapatıldı. "), bold("Düzeldiği doğrulanmadı.")}
		m.Facts = append(m.Facts, mailFact{"Ölçülemeyen süre", trDuration(int64(chstore.ProblemHoldMax / time.Second)), "", mailInk})
		why := "Ölçümün okunduğu kaynak yanıt vermiyor ya da eksik yanıt veriyor."
		if strings.Contains(p.Description, string(chstore.HoldNoData)) {
			why = "Bu ölçüm için veri gelmiyor."
		}
		m.Rows = append(m.Rows, mailRow{"Neden", []mailSeg{seg(why)}},
			mailRow{"Ne yapmalı", []mailSeg{seg("Şu anki durumu elle kontrol et; sorun sürüyor olabilir.")}})
	case LifeResolved:
		end := v.Std.Since.LastSeen
		if p.ResolvedAt != nil {
			end = *p.ResolvedAt
		}
		if fixed && st.Resolved != "" {
			m.Title = st.Resolved
		}
		verb, tail := "düzeldi", "sürdü"
		if !fixed {
			verb, tail = "kapandı", "açık kaldı"
		}
		if end > 0 {
			m.Lead = append(m.Lead, seg(atClock(end, v.Now, loc)+" "+verb+"."))
		}
		if start > 0 && end > start {
			sec := (end - start) / int64(time.Second)
			m.Lead = append(m.Lead, seg(" Sorun "+durationWords(sec)+" "+tail+"."))
			if sec >= 60 {
				m.Facts = append(m.Facts, mailFact{"Süre", trDuration(sec), mailClock(start, v.Now, loc) + " – " + mailClock(end, v.Now, loc), mailInk})
			}
		}
		if !fixed {
			m.Lead = append(m.Lead, seg(" "), bold("Düzeldiği doğrulanmadı."))
		}
	default:
		if start > 0 {
			verb := "başladı"
			if v.Life == LifeReopened {
				m.Lead = append(m.Lead, seg("Daha önce kapanmıştı. "))
				verb = "yeniden başladı"
			}
			sec := v.Now.Unix() - start/int64(time.Second)
			if sec >= 60 {
				m.Lead = append(m.Lead, seg(atClock(start, v.Now, loc)+" "+verb+", "+sinceWords(sec)+" sürüyor."))
				m.Facts = append(m.Facts, mailFact{"Süre", trDuration(sec), "sürüyor", mailInk})
			} else {
				m.Lead = append(m.Lead, seg(atClock(start, v.Now, loc)+" "+verb+"."))
			}
		}
		if st.Normal != "" {
			m.Lead = append(m.Lead, seg(" "+st.Normal))
		}
		if e := v.Std.Since.Episode; e > 1 {
			m.Lead = append(m.Lead, seg(fmt.Sprintf(" Bu sorun %d. kez açılıyor.", e)))
		}
	}
	for i := range m.Facts {
		if m.Facts[i].Color == "" {
			m.Facts[i].Color = mailInk
		}
	}
	if len(m.Facts) > 3 {
		m.Facts = append(m.Facts[:2:2], m.Facts[len(m.Facts)-1]) // ölçü, en yakın ek, süre
	}

	if v.Maint != "" {
		m.Rows = append([]mailRow{{"Bakım", []mailSeg{seg(v.Maint)}}}, m.Rows...)
	}
	if v.Life != LifeUnmeasured {
		m.Rows = append(m.Rows, st.Rows...)
		if !st.OpScoped {
			m.Rows = append(m.Rows, ex.opRow()...)
		}
		m.Rows = append(m.Rows, ex.errRow()...)
		if c := v.Std.Impact.Callers; len(c) > 0 {
			txt := strings.Join(c[:min(3, len(c))], ", ")
			if len(c) > 3 {
				txt += fmt.Sprintf(" ve %d servis daha", len(c)-3)
			}
			m.Rows = append(m.Rows, mailRow{"Etkilenen", []mailSeg{seg(txt)}})
		}
		m.Rows = append(m.Rows, deployRow(p, rc, ex, v.Now, loc)...)
	}
	if rc != nil && !slices.ContainsFunc(st.Rows, func(r mailRow) bool { return r.Label == "Olası neden" }) { // yeni motor kökü kendi söyler
		segs := []mailSeg{bold(rc.TopSuspect)}
		if rc.TopSuspect == p.Service {
			segs = append(segs, seg(" (servisin kendisi)"))
		}
		segs = append(segs, seg("\nOtomatik tahmin, kesin değil."))
		if u := n.traceURL(rc.ExemplarTraceID); u != "" {
			segs = append(segs, seg(" "), mailSeg{Text: "Kanıt trace'ini aç", Href: u})
		}
		m.Rows = append(m.Rows, mailRow{"Olası neden", segs})
	}
	if p.RunbookURL != "" {
		m.Rows = append(m.Rows, mailRow{"Runbook", []mailSeg{{Text: p.RunbookURL, Href: p.RunbookURL}}})
	}
	if p.OncallURL != "" {
		m.Rows = append(m.Rows, mailRow{"Nöbet", []mailSeg{{Text: p.OncallURL, Href: p.OncallURL}}})
	}
	m.Why, m.Kind = mailWhy(ch, p.Priority, ended), chstore.ProblemNotifyKind(p)
	return m
}

// mailWhy — SAF: neden gönderildiği; yalnız bilinen yol ve öncelik. Ekip maili
// kuralın hedefindeki bir ekibe de gidebilir, o yüzden ekip adı yazılmaz.
func mailWhy(ch, prio string, ended bool) string {
	s := "Bu mail"
	switch {
	case ch == teamRoutingChannelName:
		s += " ekip yönlendirmesiyle"
	case ch != "":
		s += " " + ch + " kanalından"
	}
	if strings.TrimSpace(prio) == "P1" && !ended {
		s += ", P1 olduğu için"
	}
	if s == "Bu mail" {
		return "" // yol da öncelik de bilinmiyor
	}
	return strings.Replace(s, "mail,", "mail", 1) + " gönderildi."
}

// deployRow — sorundan hemen önceki yayın. Okunamadıysa Problem'in ya da
// hipotezin taşıdığı yayın kullanılır; hiçbiri yoksa satır yok.
func deployRow(p chstore.Problem, rc *chstore.RootCauseHypothesis, ex mailExtras, now time.Time, loc *time.Location) []mailRow {
	d := ex.Deploy
	if d == nil {
		d = p.RecentDeploy
	}
	if d == nil && rc != nil {
		d = rc.RecentDeploy
	}
	if d == nil || d.TimeUnixNs <= 0 || p.StartedAt <= 0 || d.TimeUnixNs > p.StartedAt {
		return nil
	}
	segs := []mailSeg{seg(atClock(d.TimeUnixNs, now, loc) + " ")}
	if d.Version != "" {
		segs = append(segs, bold(d.Version), seg(" yayına çıktı, "))
	} else {
		segs = append(segs, seg("yeni sürüm yayına çıktı, "))
	}
	gap := "sorundan hemen önce"
	if s := (p.StartedAt - d.TimeUnixNs) / int64(time.Second); s >= 60 {
		gap = "sorundan " + durationWords(s) + " önce"
	}
	return []mailRow{{"Öncesinde", append(segs, seg(gap+". Neden bu olabilir, kesin değil."))}}
}

// ── Yazım: HTML ─────────────────────────────────────────────────────────

const mailFont = `font-family:Segoe UI,Roboto,Helvetica,Arial,sans-serif`

func segsHTML(segs []mailSeg) string {
	var b strings.Builder
	for _, s := range segs {
		t := strings.ReplaceAll(html.EscapeString(s.Text), "\n", "<br>")
		switch {
		case s.Href != "":
			t = `<a href="` + html.EscapeString(s.Href) + `" style="color:#2563eb">` + t + `</a>`
		case s.Bold:
			t = "<b>" + t + "</b>"
		}
		b.WriteString(t)
	}
	return b.String()
}

// problemMailHTML — HTML parça. Kart masaüstünde 600 px (Outlook genişliği
// öznitelikten okur); telefonda ekran kadar daralır, kutular alt alta iner.
func (n *Notifier) problemMailHTML(m problemMail) string {
	esc := html.EscapeString
	const tbl = `<table role="presentation" cellpadding="0" cellspacing="0" border="0"`
	td := func(style, inner string) string {
		return `<td style="` + mailFont + `;` + style + `">` + inner + `</td>`
	}
	var b strings.Builder
	w := func(s string) { b.WriteString(s) }
	w(`<!DOCTYPE html><html lang="tr"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">` +
		`<style>@media (max-width:480px){.pad{padding:18px 16px !important}.fact{display:block !important;width:auto !important}.lab{width:88px !important}}</style></head>` +
		`<body style="margin:0;padding:0" bgcolor="#f3f4f6">`)
	w(tbl + ` width="100%" bgcolor="#f3f4f6"><tr><td align="center" style="padding:20px 12px">`)
	w(tbl + ` width="600" bgcolor="#ffffff" style="width:100%;max-width:600px;border:1px solid #e5e7eb">`)
	w(`<tr><td height="5" bgcolor="` + m.Color + `" style="height:5px;font-size:0;line-height:5px">&nbsp;</td></tr>`)
	w(`<tr><td class="pad" align="left" style="padding:22px 24px">`)
	title := esc(m.Title)
	if m.URL != "" {
		title = `<a href="` + esc(m.URL) + `" style="color:#111827;text-decoration:none">` + title + `</a>`
	}
	w(tbl + ` width="100%"><tr>` + td("font-size:13px;font-weight:600;color:"+m.Color, esc(m.Tag)) + `</tr><tr>` +
		td("font-size:21px;line-height:1.3;font-weight:600;padding:6px 0 0;color:#111827", title) + `</tr>`)
	if len(m.Lead) > 0 {
		w(`<tr>` + td("font-size:15px;line-height:1.5;color:#374151;padding:8px 0 0", segsHTML(m.Lead)) + `</tr>`)
	}
	w(`<tr><td height="16" style="height:16px;font-size:0;line-height:16px">&nbsp;</td></tr></table>`)
	if m.URL != "" {
		w(tbl + `><tr><td bgcolor="#111827" style="padding:11px 24px"><a href="` + esc(m.URL) + `" style="` + mailFont +
			`;color:#ffffff;text-decoration:none;font-size:15px;font-weight:600">Problem'i aç</a></td></tr></table>`)
	}
	if len(m.Facts) > 0 {
		w(tbl + ` width="100%" style="margin:20px 0 0;border-collapse:collapse"><tr>`)
		for _, f := range m.Facts {
			sub := esc(f.Sub)
			if sub == "" {
				sub = "&nbsp;"
			}
			w(fmt.Sprintf(`<td class="fact" width="%d%%" valign="top" style="%s;padding:12px 14px;border:1px solid #e5e7eb">`, 100/len(m.Facts), mailFont) +
				`<div style="font-size:12px;color:#6b7280">` + esc(f.Label) + `</div>` +
				`<div style="font-size:22px;font-weight:600;color:` + f.Color + `;padding:2px 0">` + esc(f.Value) + `</div>` +
				`<div style="font-size:12px;color:#6b7280">` + sub + `</div></td>`)
		}
		w(`</tr></table>`)
	}
	w(m.Chart.html())
	if len(m.Rows) > 0 {
		w(tbl + ` width="100%" style="margin:14px 0 0">`)
		for _, r := range m.Rows {
			w(`<tr><td class="lab" width="120" valign="top" style="` + mailFont + `;padding:9px 12px 9px 0;font-size:13px;color:#6b7280;border-top:1px solid #eef0f3">` +
				esc(r.Label) + `</td><td valign="top" style="` + mailFont + `;padding:9px 0;font-size:14px;line-height:1.45;color:#111827;border-top:1px solid #eef0f3;word-break:break-word">` +
				segsHTML(r.Segs) + `</td></tr>`)
		}
		w(`</table>`)
	}
	if m.AI != "" {
		w(tbl + ` width="100%" style="margin:6px 0 0"><tr><td bgcolor="#f9fafb" style="` + mailFont + `;padding:12px 14px;font-size:14px;line-height:1.5;color:#374151">` +
			`<div style="font-size:12px;color:#6b7280;padding:0 0 4px">Yapay zekâ özeti</div>` + strings.ReplaceAll(esc(m.AI), "\n", "<br>") + `</td></tr></table>`)
	}
	if len(m.Links) > 0 {
		var ls []string
		for _, l := range m.Links {
			ls = append(ls, `<a href="`+esc(l.Href)+`" style="color:#2563eb">`+esc(l.Label)+`</a>`)
		}
		w(tbl + ` width="100%" style="margin:14px 0 0"><tr>` + td("font-size:13px;line-height:1.9;padding:10px 0 0;border-top:1px solid #eef0f3", strings.Join(ls, ` &nbsp;·&nbsp; `)) + `</tr></table>`)
	}
	w(`</td></tr></table>`)
	why := esc(m.Why)
	if m.Mute != "" {
		why += ` <a href="` + esc(m.Mute) + `" style="color:#6b7280">Bu alarmı sustur</a>`
	}
	w(tbl + `><tr><td align="center" style="` + mailFont + `;font-size:12px;color:#6b7280;padding:12px 0 0;line-height:1.6">` + why + `</td></tr>` +
		`<tr><td style="` + mailFont + `;padding:4px 0 0;font-size:11px;color:#9ca3af" align="center">` + n.kindFooterHTML(m.Kind, mailFont) + `</td></tr>` +
		questionRowHTML(m.Quest, mailFont) + `</table>`)
	w(`</td></tr></table></body></html>`)
	return b.String()
}

// ── Yazım: düz metin ────────────────────────────────────────────────────

func segsText(segs []mailSeg) string {
	var b strings.Builder
	for _, s := range segs {
		b.WriteString(strings.ReplaceAll(s.Text, "\n", ". "))
		if s.Href != "" && s.Href != s.Text {
			b.WriteString(": " + s.Href)
		}
	}
	return b.String()
}

// problemMailText — HTML ile aynı içerik, aynı sırada.
func (n *Notifier) problemMailText(m problemMail) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n%s\n", m.Tag, m.Title)
	if t := strings.TrimSpace(segsText(m.Lead)); t != "" {
		b.WriteString(t + "\n")
	}
	if m.URL != "" {
		fmt.Fprintf(&b, "\nProblem'i aç: %s\n", m.URL)
	}
	b.WriteString("\n")
	for _, f := range m.Facts {
		if f.Sub != "" {
			fmt.Fprintf(&b, "%s: %s (%s)\n", f.Label, f.Value, f.Sub)
		} else {
			fmt.Fprintf(&b, "%s: %s\n", f.Label, f.Value)
		}
	}
	if m.Chart != nil {
		b.WriteString(m.Chart.Alt + "\n")
	}
	for _, r := range m.Rows {
		fmt.Fprintf(&b, "%s: %s\n", r.Label, segsText(r.Segs))
	}
	if m.AI != "" {
		fmt.Fprintf(&b, "\nYapay zekâ özeti:\n%s\n", m.AI)
	}
	if len(m.Links) > 0 {
		b.WriteString("\n")
		for _, l := range m.Links {
			fmt.Fprintf(&b, "%s: %s\n", l.Label, l.Href)
		}
	}
	b.WriteString("\n")
	if m.Why != "" {
		b.WriteString(m.Why + "\n")
	}
	if m.Mute != "" {
		fmt.Fprintf(&b, "Bu alarmı sustur: %s\n", m.Mute)
	}
	b.WriteString(n.kindFooterText(m.Kind))
	if m.Quest != "" {
		b.WriteString(questionLineText(m.Quest) + "\n")
	}
	return b.String()
}
