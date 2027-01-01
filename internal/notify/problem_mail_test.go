package notify

// problem_mail_test.go — okunur Problem e-postası (2027-01-01, operatör onaylı
// örnek): türlere göre metin, bilinmeyenin yazılmaması, yaşam döngüsü,
// bağlantılar ve ek okumaların sınırı. Değişmeyen yüzeyler: problem_mail_pin_test.go.

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"math"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

type mailCase struct {
	name string
	p    chstore.Problem
	ex   mailExtras
}

// problemMailCases — üretimdeki satırlarla aynı biçimde, uydurma adlarla.
func problemMailCases() []mailCase {
	pr := func(id, rule, name, metric string, v, th float64, desc string) chstore.Problem {
		return chstore.Problem{ID: id, RuleID: rule, RuleName: name, Service: "odeme-servisi", Kind: chstore.ProblemKindService, Status: "open",
			Severity: "critical", Priority: "P1", PriorityReason: "critical + 15x threshold", Metric: metric, Value: v, Threshold: th,
			Description: desc, StartedAt: pinNow.Add(-6 * time.Minute).UnixNano()}
	}
	ml := chstore.MLSvcRulePrefix + "odeme-servisi"
	errP := pr("e1", ml, chstore.MLPromotedRuleNamePrefix+"servis anomalisi", "error_rate", 0.154, 0.01,
		chstore.MLErrRateSentence("odeme-servisi", 0.154, 0.003)+" "+chstore.RequestSplitSentence(chstore.StdRequestSplit{FailedPerMin: 382, OKPerMin: 2098})+" "+chstore.REDEvidenceVM+".")
	lat := pr("l1", "anomaly:odeme-servisi:p99_ms", "p99", "p99_ms", 1450, 320, "p99_ms spike on odeme-servisi")
	drop := pr("t1", "anomaly:odeme-servisi:request_rate", "trafik", "request_rate", 3.5, 40, "request_rate drop")
	drop.Comparator = "<"
	db := pr("d1", chstore.DBHealthRuleID("postgresql", "db-1", "siparis"), "DB health", chstore.DBHealthMetricErrorPct, 4.5, 2,
		"postgresql siparis veritabanında hata oranı %4.5 (eşik %2), 2 çağıran servis etkilendi (a, b) — 900 çağrı / 5 dk.")
	db.Kind, db.Service, db.Severity = chstore.ProblemKindDB, "postgresql@db-1/siparis", "warning"
	lag := pr("k1", chstore.MLGroupRulePrefix+"ev-1", chstore.MLPromotedRuleNamePrefix+"anomali grubu", "ml_group_signals", 1, 1,
		chstore.MLConsumerLagSentence("odeme-servisi", "siparis-olaylari", 12400, 300, 2)+" "+chstore.REDEvidenceVM+".")
	disk := pr("host-disk:sunucu-1:C:", chstore.RuleHostDisk, "Sunucu diski doluyor", chstore.HostDiskMetric, 92, 80, "C: diski %92 dolu, 4.1 GB boş · sunucu sunucu-1")
	oom := pr("o1", ml, chstore.MLPromotedRuleNamePrefix+"servis anomalisi", "oom_killed", 5, 3, chstore.MLPodOOMSentence("odeme", 3, 5, 512))
	rt := pr("m1", ml, chstore.MLPromotedRuleNamePrefix+"servis anomalisi", "p90_ms", 2900, 1750, chstore.MLResponseTimeSentence("odeme-servisi", chstore.MLRespSlow, 2900, 750)+" "+chstore.REDEvidenceVM+".")
	slow := pr("s1", chstore.RuleSvcSlowdownPrefix+"odeme-servisi", "yavaşlama", "p99_ms", 18200, 700,
		"odeme-servisi servisinde yaygın yavaşlama: p99 18.2 s — 09:20 kovası. En yavaş: POST /odeme 18.2 s (taban 120 ms), GET /a 9.0 s (taban 90 ms).")
	silent := pr("x1", "anomaly:odeme-servisi:service_silent", "sustu", "service_silent", 0, 0, "service went silent")
	hs := pr(chstore.HostServiceProblemID("sunucu-1", "OrdersSvc"), chstore.RuleHostService, "Windows servisi hatayla durdu", chstore.HostServiceMetric, 1, 1,
		"OrdersSvc çalışmıyor: beklenmedik biçimde durdu · sunucu sunucu-1")
	rule := pr("r1", "user-rule-1", "Ödeme hata sınırı", "error_rate", 6, 5, "error_rate = 6.00 (threshold > 5.00)")
	slo := pr("q1", "slo:1", "SLO burn-rate critical — ödeme", "burn_rate_5m", 14.4, 1, "SLO burn")
	group := pr("g1", chstore.MLGroupRulePrefix+"ev-9", chstore.MLPromotedRuleNamePrefix+"anomali grubu", "ml_group_signals", 2, 2, "odeme-servisi: özet cümlesi. ")
	eng := pr("n1", chstore.EngineProblemPrefix+chstore.EngineClassError, "odeme-servisi isteklerinin %15,4'ü hata veriyor", "error_rate", 15.4, 0.3,
		"odeme-servisi isteklerinin %15,4'ü hata veriyor\nKök neden: stok-servisi (güven zayıf): bağlantı reddediliyor\nEtkilenen: sepet, web")
	return []mailCase{
		{"hata oranı", errP, mailExtras{TopOp: "POST /odeme/onayla", TopOpShare: 82, ErrType: "ConnectException", ErrMessage: "stok-servisi bağlantıyı reddediyor", TraceID: "4bf92f3577b34da6a3ce929d0e0e4736",
			Deploy: &chstore.RecentDeploy{Version: "v2.3.1", TimeUnixNs: pinNow.Add(-9 * time.Minute).UnixNano()}}},
		{"yanıt süresi", lat, mailExtras{TraceID: "4bf92f3577b34da6a3ce929d0e0e4736"}},
		{"ml yanıt süresi", rt, mailExtras{}},
		{"yaygın yavaşlama", slow, mailExtras{}},
		{"trafik düşüşü", drop, mailExtras{}},
		{"servis sustu", silent, mailExtras{}},
		{"veritabanı", db, mailExtras{}},
		{"kafka birikmesi", lag, mailExtras{}},
		{"disk", disk, mailExtras{}},
		{"pod bellek", oom, mailExtras{}},
		{"windows servisi", hs, mailExtras{}},
		{"kural", rule, mailExtras{}},
		{"slo", slo, mailExtras{}},
		{"ml grubu", group, mailExtras{}},
		{"yeni motor", eng, mailExtras{}},
	}
}

func renderCase(n *Notifier, p chstore.Problem, ex mailExtras, life string) (string, string) {
	if life == LifeResolved || life == LifeUnmeasured {
		at := pinNow.UnixNano()
		p.Status, p.ResolvedAt, p.StartedAt = "resolved", &at, pinNow.Add(-26*time.Minute).UnixNano()
	}
	return n.mailBodies(withAlertView(context.Background(), pinView(p, life)), teamRoutingChannelName, p, nil, ex, "https://apm.example.test/sustur", "")
}

func must(t *testing.T, name, text string, want, bad []string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("%s: %q yok:\n%s", name, w, text)
		}
	}
	for _, b := range bad {
		if strings.Contains(text, b) {
			t.Errorf("%s: %q olmamalı:\n%s", name, b, text)
		}
	}
}

// Dedektörün iç dili hiçbir türün mailinde görünmez (sayfada duruyor).
var mailNoise = []string{"güven", "Güven", "kural:", "metrik:", "ciddiyet", "Dedektör", "VictoriaMetrics", "critical", "threshold", "örneklenmemiş",
	"ml_group_signals", "burn_rate", "NaN", "Inf", "—", "(eşik", "%0 ", ": 0 "}

func TestProblemMailSpeaksPlainlyPerKind(t *testing.T) {
	want := map[string][]string{
		"hata oranı": {"P1 · Yeni sorun\nodeme-servisi: isteklerin %15,4'ü hata veriyor\n09:21'de başladı, 6 dakikadır sürüyor. Normalde bu oran %0,3.\n",
			"Hata oranı: %15,4 (normal %0,3)\nHatalı istek: 382 / dk (2.480 istekten)\nSüre: 6 dk (sürüyor)\n",
			"En çok nerede: POST /odeme/onayla. Hataların %82'si burada\n", "En sık hata: stok-servisi bağlantıyı reddediyor. ConnectException\n",
			"Öncesinde: 09:18'de v2.3.1 yayına çıktı, sorundan 3 dakika önce. Neden bu olabilir, kesin değil.\n",
			"Hatalı bir trace'i aç: https://apm.example.test/trace?id=4bf92f35", "Bu mail ekip yönlendirmesiyle, P1 olduğu için gönderildi.\n"},
		"yanıt süresi":     {"yanıt süresi 1,45 sn'ye çıktı", "Yanıt süresi: 1,45 sn (en yavaş %1, normal 320 ms)", "Yavaş bir trace'i aç", "sort=duration"},
		"ml yanıt süresi":  {"yanıt süresi 2,9 sn'ye çıktı", "(en yavaş %10, normal 750 ms)", "sort=duration"},
		"yaygın yavaşlama": {"birçok işlem yavaşladı", "En çok nerede: POST /odeme. 18,2 sn, normalde 120 ms", "minMs=5000"},
		"trafik düşüşü":    {"trafik %91,2 azaldı", "Trafik: 3,5 / sn (normal 40 / sn)", "Servisi aç"},
		"servis sustu":     {"odeme-servisi: hiç istek gelmiyor", "Servisi aç"},
		"veritabanı":       {"veritabanı çağrılarının %4,5'i hata veriyor", "(uyarı sınırı %2)", "Etkilenen: 2 servis: a, b", "/database?env=&instance=db-1&name=siparis&"},
		"kafka birikmesi":  {"Kafka'da 12.400 mesaj birikti", "Bekleyen mesaj: 12.400 (normal 300)", "En çok nerede: siparis-olaylari. 2 topic daha", "tab=messaging"},
		"disk":             {"sunucu-1: C: diski doluyor", "Doluluk: %92 (uyarı sınırı %80)", "Boş yer: 4,1 GB"},
		"pod bellek":       {"odeme: podlar bellek sınırını aştığı için kapatıldı", "Kapatılma: 5 kez (son 15 dakikada, 3 pod)", "Bellek sınırı: 512 Mi", "tab=infra"},
		"windows servisi":  {"OrdersSvc servisi hatayla durdu", "Ayrıntı: OrdersSvc çalışmıyor", "/entity?id=host%3Asunucu-1"},
		"kural":            {"Ödeme hata sınırı kuralı tetiklendi", "Değer: %6 (sınır %5)", "hasError=true"},
		"slo":              {"hata bütçesi hızla tükeniyor", "Tükenme hızı: 14,4 kat", "Servisi aç"},
		"ml grubu":         {"odeme-servisi: özet cümlesi\n"},
		"yeni motor": {"isteklerinin %15,4'ü hata veriyor\n", "Hata oranı: %15,4\n", "Etki: sepet, web\n",
			"Olası neden: stok-servisi: bağlantı reddediliyor. Otomatik tahmin, kesin değil.\n", "hasError=true"},
	}
	n := pinNotifier()
	for _, c := range problemMailCases() {
		text, htm := renderCase(n, c.p, c.ex, LifeOpened)
		must(t, c.name, text, append(want[c.name], "Problem'i aç: https://apm.example.test/problems?problem="), mailNoise)
		if want[c.name] == nil {
			t.Errorf("%s: beklenen metin yok", c.name)
		}
		// HTML aynı içeriği taşır: düz metnin başlığı, kutuları ve bağlantıları.
		m := n.composeProblemMail(pinView(c.p, LifeOpened), c.p, nil, c.ex, "", "", "")
		if len(m.Facts) > 3 {
			t.Errorf("%s: %d kutu", c.name, len(m.Facts))
		}
		var parts []string
		parts = append(parts, m.Title, m.Tag)
		for _, f := range m.Facts {
			parts = append(parts, f.Label, f.Value, f.Sub)
			if f.Value == "" || f.Color == "" {
				t.Errorf("%s: boş ya da renksiz kutu %q", c.name, f.Label)
			}
		}
		for _, l := range m.Links {
			parts = append(parts, l.Label, l.Href)
		}
		for _, x := range parts {
			if !strings.Contains(htm, html.EscapeString(x)) {
				t.Errorf("%s: HTML'de %q yok", c.name, x)
			}
		}
	}
}

// Ölçüm ya da okuma yoksa kutu ve satır yoktur; sıfır yazılmaz.
func TestProblemMailOmitsWhatIsUnknown(t *testing.T) {
	n := pinNotifier()
	for _, c := range problemMailCases() {
		text, _ := renderCase(n, c.p, mailExtras{}, LifeOpened)
		must(t, c.name, text, nil, []string{"En sık hata", "Öncesinde", "Hatalı bir trace'i", "Yavaş bir trace'i", "Hataların %"})
		if c.name == "servis sustu" || c.name == "windows servisi" || c.name == "ml grubu" {
			must(t, c.name, text, []string{"Süre: 6 dk"}, []string{"Ölçülen", "Hata oranı", "değer", "eşik"})
		}
	}
	p := problemMailCases()[0].p
	p.StartedAt = pinNow.Add(-20 * time.Second).UnixNano()
	text, _ := renderCase(n, p, mailExtras{}, LifeOpened)
	must(t, "yeni başladı", text, []string{"09:26'da başladı. Normalde"}, []string{"Süre:", "sürüyor"})
	p.StartedAt = 0
	text, _ = renderCase(n, p, mailExtras{}, LifeOpened)
	must(t, "başlangıç yok", text, nil, []string{"başladı", "Süre:", "range="})
}

func TestProblemMailLifecycle(t *testing.T) {
	n := pinNotifier()
	c := problemMailCases()[0]
	text, htm := renderCase(n, c.p, c.ex, LifeResolved)
	must(t, "çözüldü", text, []string{"Çözüldü\nodeme-servisi: hata oranı normale döndü\n09:27'de düzeldi. Sorun 26 dakika sürdü.\n",
		"\nEn yüksek hata oranı: %15,4 (normal %0,3)\n", "Süre: 26 dk (09:01 – 09:27)", "Sorun sırasındaki bir trace'i aç", "yönlendirmesiyle gönderildi."},
		[]string{"Toplam", "Hatalı istek", "P1", "sürüyor"})
	must(t, "çözüldü rengi", htm, []string{mailGreen}, []string{mailRed})

	text, _ = renderCase(n, c.p, c.ex, LifeUpdate)
	must(t, "güncelleme", text, []string{"P1 · Sürüyor\n", "isteklerin %15,4'ü hata veriyor"}, nil)
	text, _ = renderCase(n, c.p, c.ex, LifeReopened)
	must(t, "yeniden", text, []string{"P1 · Yeniden başladı\n", "Daha önce kapanmıştı. 09:21'de yeniden başladı, 6 dakikadır sürüyor."}, nil)

	// Ölçülemeden kapanan: düzeldi denmez, yeni mail sözü verilmez (aynı
	// kimlikle açılan Problem'in ekip maili 90 gün tekrar etmiyor).
	for reason, why := range map[chstore.HoldReason]string{chstore.HoldUnread: "yanıt vermiyor", chstore.HoldNoData: "veri gelmiyor"} {
		p, expired := chstore.StepProblemHold(c.p, reason, pinNow.Add(-4*time.Hour), pinNow)
		if !expired {
			t.Fatal("süre dolmadı")
		}
		text, htm = renderCase(n, p, c.ex, LifeUnmeasured)
		must(t, string(reason), text, []string{"Kapandı, ölçülemedi\nodeme-servisi: hata oranı 3 saattir ölçülemiyor\nProblem bu yüzden kapatıldı. Düzeldiği doğrulanmadı.\n",
			"Ölçülemeyen süre: 3 sa", why, "Servisi aç: https://apm.example.test/service?env=&name=odeme-servisi"},
			[]string{"Çözüldü", "düzeldi.", "normale döndü", "yeni mail", "P1", "En çok nerede"})
		must(t, string(reason), htm, []string{mailGrey}, []string{mailGreen, mailRed})
	}

	// Kaynağı susan, kuralı kapatılan, susturulan satır düzelmiş sayılmaz.
	for desc, fixed := range map[string]bool{
		"": true, " · auto-resolved: anomaly cleared": true, " · kendiliğinden kapandı: servis anomalisi bitti": true,
		" · auto-resolved: source silent": false, " · auto-resolved: anomaly muted": false,
		" Resolved on signal loss, not recovery — the service stopped emitting spans.": false, " · kural tanımı değişti, bu grup artık ölçülmüyor": false,
		" · 1 saattir ölçüm gelmiyor (pod kaldırılmış olabilir)": false, " · merged into p9": false,
	} {
		p := c.p
		p.Description += desc
		text, htm = renderCase(n, p, c.ex, LifeResolved)
		if fixed {
			must(t, desc, text, []string{"Çözüldü\n", "hata oranı normale döndü", "\nEn yüksek hata oranı: %15,4 (normal %0,3)\n", "düzeldi."}, []string{"doğrulanmadı", "bitti"})
			continue
		}
		must(t, desc, text, []string{"Kapandı\n", "09:27'de kapandı. Sorun 26 dakika açık kaldı. Düzeldiği doğrulanmadı."}, []string{"Çözüldü", "normale döndü", "source silent"})
		must(t, desc, htm, nil, []string{mailGreen})
	}
}

// Açık ML satırında hata oranı düşmüş olabilir: en yüksek değer ve şimdi ayrı.
func TestProblemMailPeakAndNow(t *testing.T) {
	c := problemMailCases()[0]
	c.p.Description = chstore.MLErrRateSentence("odeme-servisi", 0.009, 0.003) + " " + chstore.REDEvidenceVM + "."
	text, _ := renderCase(pinNotifier(), c.p, mailExtras{}, LifeOpened)
	must(t, "tepe", text, []string{"isteklerin %15,4'ü hata verdi, şimdi %0,9\n", "Hata oranı: %15,4 (en yüksek, şimdi %0,9)"}, nil)
}

// Problem'in taşıdığı her şey mailde kalır: bakım notu, runbook, nöbet, AI
// özeti, hipotez, olay türü ve soru kanalı; hepsi kaçışlı.
func TestProblemMailKeepsContextAndEscapes(t *testing.T) {
	n := pinNotifier()
	c := problemMailCases()[0]
	p := c.p
	p.Service = `odeme<script>`
	p.RunbookURL, p.OncallURL, p.AISummary = "https://wiki.example.test/r", "https://oncall.example.test", "Bağlantı havuzu <dolu>\nikinci satır"
	p.Description = "x <i>y</i>"
	v := pinView(p, LifeOpened)
	v.Maint, v.Std.Impact.Callers, v.Std.Since.Episode = "Bakım yüzünden gecikti.", []string{"a", "b", "c", "d"}, 3
	rc := &chstore.RootCauseHypothesis{TopSuspect: "stok<b>", Confidence: 0.8, ExemplarTraceID: "abc",
		Candidates: []chstore.ScoredCause{{Service: "stok", Reason: "deployed v2 3m before onset"}}}
	text, htm := n.mailBodies(withAlertView(context.Background(), v), "Nöbet & SRE", p, rc, mailExtras{TopOp: "GET <x>", ErrType: "E<1>"}, "https://apm.example.test/s?a=1&b=2", "https://zoom.example.test/k")
	must(t, "metin", text, []string{"Bakım: Bakım yüzünden gecikti.", "Runbook: https://wiki.example.test/r", "Nöbet: https://oncall.example.test",
		"Etkilenen: a, b, c ve 1 servis daha", "Bu sorun 3. kez açılıyor.", "Yapay zekâ özeti:\nBağlantı havuzu", "Olası neden: stok<b>. Otomatik tahmin, kesin değil.",
		"Kanıt trace'ini aç: https://apm.example.test/trace?id=abc", "Bu mail Nöbet & SRE kanalından, P1 olduğu için gönderildi.",
		"Bu alarmı sustur: https://apm.example.test/s", "Olay türü: ", "https://zoom.example.test/k"}, []string{"güven", "onset", "%80"})
	must(t, "html", htm, []string{"x &lt;i&gt;y&lt;/i&gt;", "GET &lt;x&gt;", "E&lt;1&gt;", "stok&lt;b&gt;", "&lt;dolu&gt;<br>ikinci", "Nöbet &amp; SRE", "s?a=1&amp;b=2",
		`<html lang="tr">`, "Olay türü: ", "https://zoom.example.test/k", ">Problem'i aç</a>"}, []string{"<script>", "<i>", "GET <x>", "display:flex", "grid", "<dolu>"})
	// Word motoru <a> dolgusunu yok sayar; düğme dolgusu hücrede durmalı.
	if m := regexp.MustCompile(`<a [^>]*padding`).FindString(htm); m != "" {
		t.Errorf("<a> dolgu taşımamalı: %s", m)
	}
}

func TestProblemMailLinkWindowAndUnits(t *testing.T) {
	start := time.Date(2027, 1, 1, 9, 21, 0, 500, time.UTC).UnixNano()
	end := start + int64(30*time.Minute)
	before := start - 1
	for _, c := range []struct {
		name string
		p    chstore.Problem
		want string
	}{
		{"sürüyor: şimdiye kadar", chstore.Problem{StartedAt: start}, "custom:1798791660000-1798796220000"},
		{"bitti: bitişe kadar, yukarı yuvarlanır", chstore.Problem{StartedAt: start, ResolvedAt: &end}, "custom:1798791660000-1798797660001"},
		{"bitiş başlangıçtan önce: şimdi", chstore.Problem{StartedAt: start, ResolvedAt: &before}, "custom:1798791660000-1798796220000"},
		{"başlangıç yok: pencere yok", chstore.Problem{}, ""},
	} {
		if got := mailWindow(c.p, pinNow); got != c.want {
			t.Errorf("%s: %q, istenen %q", c.name, got, c.want)
		}
	}
	// Birim yalnız "_ms" ekiyle kanıtlanır (slowTracesHref.ts ile aynı kural);
	// alt sınır yalnız kuralın eşiğinden gelir, olağan değerden asla.
	for _, c := range []struct {
		kind, metric, cmp string
		threshold         float64
		want              int64
		slow              bool
	}{
		{"rule.user", "p99_ms", ">", 320.4, 320, true}, {"rule.builtin", "http_p99_ms", "", 3573.6, 3574, true}, {"rule.user", "p99_ms", "<", 320, 0, false},
		{"rule.user", "duration_seconds", ">", 3, 0, false}, {"rule.user", "latency", ">", 300, 0, false}, {"rule.user", "p99_s", ">", 3, 0, false},
		{"rule.user", "vm:app_ms", ">", 3, 0, false}, {"rule.user", "p99_ms", ">", 0, 0, true}, {"rule.user", "p99_ms", ">", math.Inf(1), 0, true},
		{"rule.user", "error_rate", ">", 5, 0, false}, {"anomaly.p99_ms", "p99_ms", ">", 320, 0, true}, {"anomaly_auto", "p90_ms", ">=", 750, 0, true},
		{"engine", "p50_ms", ">=", 90, 0, true}, {"svc_slowdown", "p99_ms", ">", 700, 5000, true}, {"svc_slowdown.collapse", "p99_ms", ">", 700, 0, true},
	} {
		got, slow := mailSlow(chstore.ProblemStandard{Kind: c.kind}, chstore.Problem{Metric: c.metric, Comparator: c.cmp, Threshold: c.threshold})
		if got != c.want || slow != c.slow {
			t.Errorf("%s %s %s %v: %d %v, istenen %d %v", c.kind, c.metric, c.cmp, c.threshold, got, slow, c.want, c.slow)
		}
	}
	text, _ := renderCase(pinNotifier(), problemMailCases()[0].p, mailExtras{}, LifeOpened)
	must(t, "bağlantılar", text, []string{
		"/traces?env=&hasError=true&range=custom%3A1798791660000-1798796220000&rootOnly=false&service=odeme-servisi",
		"/logs?env=&range=custom%3A1798791660000-1798796220000&service=odeme-servisi&severity=17"}, nil)
	// Hata oranının düşmesi hatalı trace aratmaz.
	p := pinProblem()
	p.Value, p.Threshold, p.Comparator = 0.05, 2, "<"
	text, _ = renderCase(pinNotifier(), p, mailExtras{}, LifeOpened)
	must(t, "düşüş", text, []string{"olağandan düşük"}, []string{"hasError"})
}

// Listeyi açan her bağlantı bütün ortamları ister; yoksa okuyanın tarayıcısında
// kalan ortam seçimi listeyi sessizce daraltır.
func TestProblemMailLinksAllEnvs(t *testing.T) {
	n := pinNotifier()
	for _, c := range problemMailCases() {
		for _, life := range []string{LifeOpened, LifeResolved, LifeUnmeasured} {
			for _, l := range n.mailLinks(pinView(c.p, life), c.p, c.ex) {
				u, err := url.Parse(l.Href)
				if err != nil {
					t.Fatal(err)
				}
				switch u.Path {
				case "/traces", "/logs", "/service", "/database", "/databases", "/entity", "/external":
					if v, ok := u.Query()["env"]; !ok || len(v) != 1 || v[0] != "" {
						t.Errorf("%s / %s: %s bütün ortamları istemiyor", c.name, life, l.Href)
					}
				}
			}
		}
	}
}

// Renk önceliği izler, dedektörün şiddetini değil.
func TestMailColorFollowsPriority(t *testing.T) {
	for _, c := range []struct{ prio, sev, want string }{
		{"P1", "warning", mailRed}, {"P2", "critical", mailAmber}, {"P3", "critical", mailGrey}, {"", "critical", mailRed}, {"", "warning", mailGrey},
	} {
		if got := mailColor(&alertView{Life: LifeOpened}, chstore.Problem{Priority: c.prio, Severity: c.sev}); got != c.want {
			t.Errorf("%s/%s: %s, istenen %s", c.prio, c.sev, got, c.want)
		}
	}
}

// Kapanan satırda o anki değer yoktur: kutunun başlığı değerin hangi ana ait
// olduğunu söyler, "en yüksek" yalnız gerçekten en yükseği tutan satırda.
func TestClosedValueIsNotReadAsCurrent(t *testing.T) {
	n := pinNotifier()
	for _, c := range problemMailCases() {
		for _, life := range []string{LifeResolved, LifeUnmeasured} {
			text, _ := renderCase(n, c.p, mailExtras{}, life)
			must(t, c.name+" / "+life, text, map[string][]string{
				"hata oranı/" + LifeResolved: {"\nEn yüksek hata oranı: %15,4 (normal %0,3)\n"}, "hata oranı/" + LifeUnmeasured: {"\nEn yüksek hata oranı: %15,4 (normal %0,3)\n"},
				"ml yanıt süresi/" + LifeResolved: {"\nEn yüksek yanıt süresi: 2,9 sn (en yavaş %10, normal 750 ms)\n"},
				"yanıt süresi/" + LifeResolved:    {"\nSorun sırasındaki yanıt süresi: 1,45 sn (en yavaş %1, normal 320 ms)\n"},
				"veritabanı/" + LifeResolved:      {"\nSorun sırasındaki hata oranı: %4,5 (uyarı sınırı %2)\n"},
				"disk/" + LifeUnmeasured:          {"\nSon ölçülen doluluk: %92 (uyarı sınırı %80)\n"},
				"kafka birikmesi/" + LifeResolved: {"\nSorun sırasındaki bekleyen mesaj: 12.400 (normal 300)\n"},
			}[c.name+"/"+life], []string{"\nHata oranı:", "\nYanıt süresi:", "\nDoluluk:", "\nBekleyen mesaj:", "\nDeğer:", "\nTrafik:"})
		}
	}
}

// "en yüksek, şimdi %X" yalnız sürerken doğrudur.
func TestPeakSubOnlyWhileOpen(t *testing.T) {
	n := pinNotifier()
	p := problemMailCases()[0].p
	p.Description = "odeme-servisi servisinde hata oranı %15,4 (tepe), şimdi %6,2; normalde %0,3."
	text, _ := renderCase(n, p, mailExtras{}, LifeOpened)
	must(t, "açık", text, []string{"Hata oranı: %15,4 (en yüksek, şimdi %6,2)"}, nil)
	text, _ = renderCase(n, p, mailExtras{}, LifeResolved)
	must(t, "kapandı", text, []string{"En yüksek hata oranı: %15,4 (normal %0,3)"}, []string{"(en yüksek, şimdi"})
}

func TestMailWords(t *testing.T) {
	for _, c := range []struct {
		sec         int64
		want, since string
	}{
		{0, "1 dakikadan az", "1 dakikadan azdır"}, {60, "1 dakika", "1 dakikadır"}, {3599, "59 dakika", "59 dakikadır"}, {3600, "1 saat", "1 saattir"},
		{11400, "3 saat 10 dakika", "3 saat 10 dakikadır"}, {86400, "1 gün", "1 gündür"}, {183600, "2 gün 3 saat", "2 gün 3 saattir"},
	} {
		if got := durationWords(c.sec); got != c.want {
			t.Errorf("%d: %q", c.sec, got)
		}
		if got := sinceWords(c.sec); got != c.since {
			t.Errorf("%d: %q", c.sec, got)
		}
	}
	for clock, want := range map[string]string{"09:00": "09:00'da", "10:20": "10:20'de", "09:13": "09:13'te", "09:40": "09:40'ta", "00:00": "00:00'da", "09:18": "09:18'de"} {
		c, _ := time.Parse("15:04", clock)
		at := time.Date(2027, 1, 1, c.Hour(), c.Minute(), 0, 0, time.UTC).UnixNano()
		if got := atClock(at, pinNow, time.UTC); got != want {
			t.Errorf("%s: %q", clock, got)
		}
	}
	if got := atClock(pinNow.Add(-10*time.Hour).UnixNano(), pinNow, time.UTC); got != "31.12 23:27'de" {
		t.Errorf("dün: %q", got)
	}
}

// ── Ek okumalar ─────────────────────────────────────────────────────────

type fakeMailStore struct {
	calls atomic.Int32
	err   error
	block chan struct{} // doluysa ctx'e bakmadan bekler
}

func (f *fakeMailStore) hit() error {
	f.calls.Add(1)
	if f.block != nil {
		<-f.block
	}
	return f.err
}

func (f *fakeMailStore) TopErrorOperations(context.Context, string, time.Time, time.Time, int) ([]chstore.ErrorRank, error) {
	return []chstore.ErrorRank{{Name: "POST /odeme/onayla", Errors: 82}}, f.hit()
}
func (f *fakeMailStore) TopErrorServices(context.Context, time.Time, time.Time, []string, int) ([]chstore.ErrorRank, error) {
	return []chstore.ErrorRank{{Name: "odeme-servisi", Errors: 100}}, f.hit()
}
func (f *fakeMailStore) ServiceErrorExceptionTypes(context.Context, string, time.Time, time.Time) ([]chstore.ExceptionTypeCount, bool, error) {
	return []chstore.ExceptionTypeCount{{Type: "A", Count: 3}, {Type: "ConnectException", Count: 9}}, false, f.hit()
}
func (f *fakeMailStore) NewestExceptionGroupsByType(_ context.Context, _ string, types []string, _ time.Time) (map[string]chstore.ExceptionTypeGroup, error) {
	return map[string]chstore.ExceptionTypeGroup{types[0]: {Message: types[0] + " mesajı"}}, f.hit()
}
func (f *fakeMailStore) FindExemplarRollup(_ context.Context, r chstore.ExemplarReq) (*chstore.Exemplar, error) {
	return &chstore.Exemplar{TraceID: "trace-" + string(r.Kind)}, f.hit()
}
func (f *fakeMailStore) EnrichProblemsWithDeploys(_ context.Context, ps []chstore.Problem, _ time.Duration) []chstore.Problem {
	if f.hit() == nil {
		ps[0].RecentDeploy = &chstore.RecentDeploy{Version: "v2.3.1", TimeUnixNs: ps[0].StartedAt - int64(3*time.Minute)}
	}
	return ps
}

// Uçtan uca: üç alıcıya üç mail gider, ek bilgiler bir kez okunur.
func TestProblemMailReadsOnceForAllRecipients(t *testing.T) {
	m := newMailRig(t)
	src := &fakeMailStore{}
	m.n.mailSrc = src
	m.n.SetPublicURL("https://apm.example.test")
	m.n.SetActionSigner(func(_, _, who string, _ time.Duration) (string, error) { return "imza-" + who, nil })
	m.n.smtp, m.n.smtpRead = SMTPSettings{Host: "127.0.0.1", Port: m.port, From: "coremetry@example.test"}, time.Now()
	p := problemMailCases()[0].p
	ctx := withAlertView(context.Background(), pinView(p, LifeOpened))
	cfg, _ := json.Marshal(EmailChannelConfig{Recipients: []string{"a@example.test", "b@example.test", "c@example.test"}})
	if err := m.n.sendEmail(ctx, chstore.NotificationChannel{Name: "ops", Type: "email", Config: cfg}, p); err != nil {
		t.Fatal(err)
	}
	m.wantMails(t, 3, "üç alıcı")
	// İkinci e-posta kanalı da aynı sonucu kullanır.
	if err := m.n.sendEmail(ctx, chstore.NotificationChannel{Name: "ops2", Type: "email", Config: cfg}, p); err != nil {
		t.Fatal(err)
	}
	if got := src.calls.Load(); got != 6 {
		t.Errorf("okuma sayısı %d, istenen 6 (her okuyucu bir kez)", got)
	}
	// SMTP yoksa mail de yok, okuma da yok.
	src.calls.Store(0)
	m.n.smtp = SMTPSettings{}
	_ = m.n.sendEmail(withAlertView(context.Background(), pinView(p, LifeOpened)), chstore.NotificationChannel{Type: "email", Config: cfg}, p)
	if got := src.calls.Load(); got != 0 {
		t.Errorf("gönderilmeyen mail için %d okuma", got)
	}
}

func TestProblemMailReadsScope(t *testing.T) {
	n := pinNotifier()
	count := func(p chstore.Problem, life string) (int32, mailExtras) {
		f := &fakeMailStore{}
		n.mailSrc = f
		x := n.mailExtrasFor(context.Background(), pinView(p, life), p)
		return f.calls.Load(), x
	}
	byName := map[string]chstore.Problem{}
	for _, c := range problemMailCases() {
		byName[c.name] = c.p
	}
	for _, c := range []struct {
		name, life string
		want       int32
	}{
		{"hata oranı", LifeOpened, 6}, {"hata oranı", LifeReopened, 6}, {"hata oranı", LifeResolved, 6},
		{"hata oranı", LifeUpdate, 0}, {"hata oranı", LifeUnmeasured, 0},
		{"yanıt süresi", LifeOpened, 2}, {"trafik düşüşü", LifeOpened, 1}, {"kafka birikmesi", LifeOpened, 1},
		{"veritabanı", LifeOpened, 0}, {"disk", LifeOpened, 0}, {"windows servisi", LifeOpened, 0},
	} {
		if got, _ := count(byName[c.name], c.life); got != c.want {
			t.Errorf("%s / %s: %d okuma, istenen %d", c.name, c.life, got, c.want)
		}
	}
	_, x := count(byName["hata oranı"], LifeOpened)
	if x.TopOp != "POST /odeme/onayla" || x.TopOpShare != 82 || x.ErrType != "ConnectException" || x.ErrMessage != "ConnectException mesajı" ||
		x.TraceID != "trace-error" || x.Deploy == nil {
		t.Errorf("okunanlar %+v", x)
	}
	if _, x = count(byName["yanıt süresi"], LifeOpened); x.TraceID != "trace-slow" || x.TopOp != "" {
		t.Errorf("yavaşlık okumaları %+v", x)
	}
}

// Okunamayan satır düşer; takılan depo maili süre sınırından fazla bekletmez.
func TestProblemMailReadsFailSoft(t *testing.T) {
	p := problemMailCases()[0].p
	v := pinView(p, LifeOpened)
	if x := readMailExtras(context.Background(), &fakeMailStore{err: errors.New("x")}, nil, v, p); x != (mailExtras{}) {
		t.Errorf("hata satır üretti: %+v", x)
	}
	stuck := &fakeMailStore{block: make(chan struct{})}
	defer close(stuck.block)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	begin := time.Now()
	if x := readMailExtras(ctx, stuck, nil, v, p); x != (mailExtras{}) {
		t.Errorf("takılan okuma satır üretti: %+v", x)
	}
	if d := time.Since(begin); d > 2*time.Second {
		t.Errorf("takılan depo maili %v bekletti", d)
	}
	if mailReadsMax > 3*time.Second {
		t.Errorf("okuma tavanı %v", mailReadsMax)
	}
}

func TestMailReadWindowBounded(t *testing.T) {
	start := pinNow.Add(-5 * time.Hour)
	end := pinNow.Add(-time.Hour).UnixNano()
	from, to, _ := mailReadWindow(chstore.Problem{StartedAt: start.UnixNano()}, pinNow)
	if !to.Equal(pinNow) || to.Sub(from) != mailReadSpan {
		t.Errorf("süren: %v %v", from, to)
	}
	from, to, _ = mailReadWindow(chstore.Problem{StartedAt: start.UnixNano(), ResolvedAt: &end}, pinNow)
	if !from.Equal(start.Add(-mailReadLead)) || to.Sub(from) != mailReadSpan {
		t.Errorf("biten: %v %v", from, to)
	}
	if _, _, ok := mailReadWindow(chstore.Problem{}, pinNow); ok {
		t.Error("başlangıçsız satır okunmaz")
	}
}
