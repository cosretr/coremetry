package api

// chat_answer_applinks_test.go — v0.10.2535 (chat-improvement dilim 6): cevaptaki
// uygulama içi link denetiminin karar tablosu, yanlış pozitif vakaları, App.tsx
// rota eşitliği, verify eki gidiş-dönüşü ve GERÇEK v2 handler'ında uçtan uca
// (açık: uydurma link sökülür, sayaç verify kolonunda; kapalı: cevap bayt aynı).
// Adlar nötr (checkout-api, orders).

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

const appLinkTrace = "4bf92f3577b34da6a3ce929d0e0e4736"

// appLinkFixture — araç çıktısı JSON'u (Go kodlayıcısının "&" kaçışıyla),
// operatör sorusu ve bir çip.
func appLinkFixture() *appLinkEvidence {
	tool := `{"traces":[{"traceId":"` + appLinkTrace + `","service":"checkout-api","operation":"POST /pay"}],` +
		`"href":"/logs?service=checkout-api&severity=17&range=custom:1000-2000",` +
		`"services":["payment gateway"],"pod":"orders-7d9f-x2"}`
	return newAppLinkEvidence(
		[]string{"checkout-api neden yavaş", tool},
		[]string{"/trace?id=" + appLinkTrace, "https://wiki.example.test/runbook"},
	)
}

func TestCheckAnswerAppLinksTable(t *testing.T) {
	cases := []struct {
		name, in, want string
		st             appLinkStats
	}{
		// (a) araç sonucunda aynen geçen link kalır
		{"araç linki aynen", "Bkz. [loglar](/logs?service=checkout-api&severity=17&range=custom:1000-2000).",
			"Bkz. [loglar](/logs?service=checkout-api&severity=17&range=custom:1000-2000).", appLinkStats{Checked: 1}},
		// yanlış pozitif: sorgu sırası farklı
		{"sorgu sırası", "[loglar](/logs?range=custom:1000-2000&severity=17&service=checkout-api)",
			"[loglar](/logs?range=custom:1000-2000&severity=17&service=checkout-api)", appLinkStats{Checked: 1}},
		// yanlış pozitif: sondaki "/"
		{"sondaki eğik çizgi", "[iz](/trace/?id=" + appLinkTrace + ")", "[iz](/trace/?id=" + appLinkTrace + ")", appLinkStats{Checked: 1}},
		// yanlış pozitif: URL kodlaması (%20 ve +)
		{"URL kodlaması %20", "[servis](/service?name=payment%20gateway)", "[servis](/service?name=payment%20gateway)", appLinkStats{Checked: 1}},
		{"URL kodlaması +", "[servis](/service?name=payment+gateway)", "[servis](/service?name=payment+gateway)", appLinkStats{Checked: 1}},
		{"kodlanmış eğik çizgi değeri", "[op](/traces?service=checkout-api&name=POST%20%2Fpay)", "[op](/traces?service=checkout-api&name=POST%20%2Fpay)", appLinkStats{Checked: 1}},
		// (b) bilinen rota + kanıttaki kimlik (harf duyarsız)
		{"bilinen rota kanıttaki kimlik", "[pod](/pod?name=Orders-7d9f-x2&tab=logs)", "[pod](/pod?name=Orders-7d9f-x2&tab=logs)", appLinkStats{Checked: 1}},
		{"kimliksiz rota", "[problemler](/problems?sort=severity)", "[problemler](/problems?sort=severity)", appLinkStats{Checked: 1}},
		{"kimlik dışı alan denetlenmez", "[loglar](/logs?service=checkout-api&q=timeout&range=1h)", "[loglar](/logs?service=checkout-api&q=timeout&range=1h)", appLinkStats{Checked: 1}},
		{"UI yol parametresi", "[ayar](/settings/ai)", "[ayar](/settings/ai)", appLinkStats{Checked: 1}},
		// (d) uydurma kimlik sökülür, etiket kalır, cümle bozulmaz
		{"uydurma trace id", "Ayrıntı için [bu iz](/trace?id=0123456789abcdef0123456789abcdef) sayfasına bakın.",
			"Ayrıntı için bu iz sayfasına bakın.", appLinkStats{Checked: 1, Dropped: 1}},
		{"uydurma servis", "[servis](/service?name=ghost-svc)", "servis", appLinkStats{Checked: 1, Dropped: 1}},
		// (d) bilinmeyen rota sökülür
		{"bilinmeyen rota", "Şuraya bak: [panel](/nowhere/x).", "Şuraya bak: panel.", appLinkStats{Checked: 1, Dropped: 1}},
		// (c) aynı hedefin doğrulanmış linkiyle değişim (çoğul kök, yol kimliği)
		{"aynı hedef değişir", "[iz](/traces/" + appLinkTrace + ")", "[iz](/trace?id=" + appLinkTrace + ")", appLinkStats{Checked: 1, Replaced: 1}},
		// dış link kalır
		{"dış link", "[runbook](https://wiki.example.test/runbook) ve [x](https://other.example.test/a)",
			"[runbook](https://wiki.example.test/runbook) ve [x](https://other.example.test/a)", appLinkStats{}},
		// kod bloğu ve satır içi kod içindeki yol kalır
		{"kod çiti", "```\n[a](/nowhere/x)\n/trace?id=bad\n```\n", "```\n[a](/nowhere/x)\n/trace?id=bad\n```\n", appLinkStats{}},
		{"satır içi kod", "Yol `/trace?id=bad` ve ``[a](/nowhere)``.", "Yol `/trace?id=bad` ve ``[a](/nowhere)``.", appLinkStats{}},
		// görsel ve "//host" dokunulmaz
		{"görsel", "![g](/nowhere.png)", "![g](/nowhere.png)", appLinkStats{}},
		{"protokol-göreli", "[x](//evil.example.test/a)", "[x](//evil.example.test/a)", appLinkStats{}},
		// çıplak yol: geçerli kalır; uydurma tıklanmaz, metne dokunulmaz, sayılır
		{"çıplak geçerli", "Aç: /trace?id=" + appLinkTrace + ".", "Aç: /trace?id=" + appLinkTrace + ".", appLinkStats{Checked: 1}},
		{"çıplak uydurma", "Aç: /trace?id=ffff.", "Aç: /trace?id=ffff.", appLinkStats{Checked: 1, Bare: 1}},
		{"çıplak aynı hedef", "Aç /traces/" + appLinkTrace + " sayfasını", "Aç /trace?id=" + appLinkTrace + " sayfasını", appLinkStats{Checked: 1, Replaced: 1}},
		{"çıplak rota dışı yol", "Dosya /var/log/app.log ve /api/traces", "Dosya /var/log/app.log ve /api/traces", appLinkStats{}},
	}
	ev := appLinkFixture()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, st := checkAnswerAppLinks(c.in, ev)
			if got != c.want || st != c.st {
				t.Fatalf("\n in  %q\n got %q %+v\nwant %q %+v", c.in, got, st, c.want, c.st)
			}
		})
	}
}

// Kanıt yoksa denetim çalışmaz (nil); boş kanıtla bilinmeyen kimlik sökülür.
func TestCheckAnswerAppLinksNoEvidence(t *testing.T) {
	in := "[iz](/trace?id=abc)"
	if got, st := checkAnswerAppLinks(in, nil); got != in || st != (appLinkStats{}) {
		t.Fatalf("nil kanıt: %q %+v", got, st)
	}
	if got, _ := checkAnswerAppLinks(in, newAppLinkEvidence(nil, nil)); got != "iz" {
		t.Fatalf("boş kanıt: %q", got)
	}
}

// Rota tablosu App.tsx ile birebir (uydurma rota tabloda olamaz; yeni rota eklenince tablo da).
func TestAppLinkRoutesMatchAppTsx(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "frontend", "src", "App.tsx"))
	if err != nil {
		t.Skipf("App.tsx yok: %v", err)
	}
	seen := map[string]bool{}
	for _, m := range regexp.MustCompile(`<Route\s+path="([^"]+)"`).FindAllStringSubmatch(string(b), -1) {
		if m[1] != "*" {
			seen[m[1]] = true
		}
	}
	var fe []string
	for p := range seen {
		fe = append(fe, p)
	}
	sort.Strings(fe)
	got := append([]string(nil), appLinkRoutes...)
	sort.Strings(got)
	if strings.Join(fe, " ") != strings.Join(got, " ") {
		t.Fatalf("appLinkRoutes App.tsx ile ayrıştı:\n App.tsx %v\n tablo   %v", fe, got)
	}
}

// Verify eki: compact ↔ parseVerifyLinks; tür sayaçlarına karışmaz.
func TestAppLinkStatsVerifyRoundTrip(t *testing.T) {
	st := appLinkStats{Checked: 4, Replaced: 1, Dropped: 2, Bare: 1}
	c := "v1 tier=loop number=2/2/0/0 enforce=pass" + st.compact()
	got, ok := parseVerifyLinks(c)
	if !ok || got != st {
		t.Fatalf("%q → %+v %v", c, got, ok)
	}
	_, kinds, _, _, _ := parseVerifyCompact(c)
	if len(kinds) != 1 || kinds[0].Kind != "number" {
		t.Fatalf("links türlere karıştı: %+v", kinds)
	}
	agg := aggregateVerifyCompacts([]string{c, "v1 tier=loop number=1/1/0/0"})
	if agg.Links != (LoopHealthVerifyLinks{Turns: 1, Checked: 4, Replaced: 1, Dropped: 2, Bare: 1}) || agg.Checked != 3 {
		t.Fatalf("%+v", agg)
	}
	if (appLinkStats{}).compact() != "" {
		t.Fatal("denetlenen yoksa ek yazılmaz")
	}
}

// Cevap olayının sunucu linkleri doğrulanmış kümeye girer.
func TestAnswerPayloadHrefs(t *testing.T) {
	m := map[string]any{
		"links":        []guidedAnswerLink{{Href: "/service?name=a"}},
		"allowedLinks": []string{"/logs?service=a"},
		"evidence":     []mcptools.ChatEvidence{{Href: "/traces?service=a"}, {}},
	}
	got := answerPayloadHrefs(m)
	if strings.Join(got, " ") != "/service?name=a /logs?service=a /traces?service=a" {
		t.Fatalf("%v", got)
	}
}

func setLinkCheck(t *testing.T, v string) {
	t.Helper()
	prev := chstore.CurrentCosreConversation()
	c := prev
	c.LinkCheck = v
	chstore.SetCosreConversation(c)
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
}

var appLinkXIDRe = regexp.MustCompile(`"exchangeId":"[0-9a-f]+"`)

const appLinkAnswer = "checkout p95 1.830 ms. [checkout servisi](/service?name=checkout) ve " +
	"[örnek iz](/trace?id=0123456789abcdef0123456789abcdef) ile [panel](/nowhere/x)."

// Uçtan uca (gerçek v2 handler, sahte model + araç): açıkken uydurma iz ve
// bilinmeyen rota sökülür, kanıttaki servis linki kalır; sayaç verify
// kolonunda. Hiçbir text-delta'da uydurma link görünmez (zorla kipi taslağı dondurur).
func TestAppLinksSeamEndToEnd(t *testing.T) {
	loopFirstOff(t)
	setLinkCheck(t, chstore.CosreLinkCheckOn)
	body, vc, _ := enforceRun(t, chstore.CosreVerifyEnforce, enforceLoop(appLinkAnswer, ""), nil)
	want := "checkout p95 1.830 ms. [checkout servisi](/service?name=checkout) ve örnek iz ile panel."
	if got := v2AnswerText(body); got != want {
		t.Fatalf("\n got %q\nwant %q", got, want)
	}
	for _, d := range v2TextDeltas(t, body) {
		if strings.Contains(d, "](/nowhere") || strings.Contains(d, "](/trace?id=0123") {
			t.Fatalf("uydurma link taslakta göründü: %q", d)
		}
	}
	if len(vc.rows) != 1 || !strings.HasSuffix(vc.rows[0].Verify, " links=3/0/2/0") {
		t.Fatalf("verify kolonu: %+v", vc.rows)
	}
}

// Kapalıyken cevap bayt aynı ve verify kolonunda ek yok; linksiz cevapta
// açık / kapalı akış bayt aynı.
func TestAppLinksOffByteIdentical(t *testing.T) {
	loopFirstOff(t)
	setLinkCheck(t, chstore.CosreLinkCheckOff)
	body, vc, _ := enforceRun(t, chstore.CosreVerifyEnforce, enforceLoop(appLinkAnswer, ""), nil)
	if got := v2AnswerText(body); got != appLinkAnswer {
		t.Fatalf("kapalı cevabı değiştirdi: %q", got)
	}
	if len(vc.rows) != 1 || strings.Contains(vc.rows[0].Verify, "links=") {
		t.Fatalf("verify kolonu: %+v", vc.rows)
	}
	plain := map[string]string{}
	for _, mode := range []string{chstore.CosreLinkCheckOff, chstore.CosreLinkCheckOn} {
		t.Run(mode, func(t *testing.T) {
			setLinkCheck(t, mode)
			b, _, _ := enforceRun(t, chstore.CosreVerifyShadow, enforceLoop(verifyFlowAnswer, ""), nil)
			plain[mode] = appLinkXIDRe.ReplaceAllString(normalizeChatStream(b), `"exchangeId":"X"`) // alışveriş kimliği rastgele
		})
	}
	if plain["off"] == "" || plain["off"] != plain["on"] {
		a, b := strings.Split(plain["off"], "\n"), strings.Split(plain["on"], "\n")
		for i := 0; i < len(a) && i < len(b); i++ {
			if a[i] != b[i] {
				t.Logf("satır %d\n off %s\n on  %s", i, a[i], b[i])
			}
		}
		t.Fatal("linksiz cevapta açık / kapalı akış farklı")
	}
}

// Ayar: alan yok / boş / bilinmeyen = on; yazılı off okunur; PUT doğrular.
func TestCosreLinkCheckSetting(t *testing.T) {
	if chstore.DefaultCosreConversation().LinkCheck != chstore.CosreLinkCheckOn {
		t.Fatal("varsayılan on olmalı")
	}
	cur := chstore.DefaultCosreConversation()
	off := chstore.CosreLinkCheckOff
	out, err := mergeCosreConversationPut(cur, cosreConversationPut{LinkCheck: &off})
	if err != nil || out.LinkCheck != off {
		t.Fatalf("%v %q", err, out.LinkCheck)
	}
	bad := "maybe"
	if _, err := mergeCosreConversationPut(cur, cosreConversationPut{LinkCheck: &bad}); err == nil {
		t.Fatal("bilinmeyen değer reddedilmeli")
	}
}

// Zorla kipi kapalıyken (gölge) taslak aynen akar; otoriter cevap düzeltilmiş
// metni taşır (çevirici taslağı geri alır, answer metni yazar).
func TestAppLinksShadowAnswerCorrected(t *testing.T) {
	loopFirstOff(t)
	setLinkCheck(t, chstore.CosreLinkCheckOn)
	body, vc, _ := enforceRun(t, chstore.CosreVerifyShadow, enforceLoop(appLinkAnswer, ""), nil)
	want := "checkout p95 1.830 ms. [checkout servisi](/service?name=checkout) ve örnek iz ile panel."
	if got := v2AnswerText(body); got != want {
		t.Fatalf("\n got %q\nwant %q", got, want)
	}
	if len(vc.rows) != 1 || !strings.HasSuffix(vc.rows[0].Verify, " links=3/0/2/0") {
		t.Fatalf("verify kolonu: %+v", vc.rows)
	}
}

func TestHasAppLinkCandidate(t *testing.T) {
	for in, want := range map[string]bool{
		"p95 12 ms/s":                 false,
		"Dosya /var/log/app.log":      false,
		"[a](/x)":                     true,
		"Aç /logs?service=a":          true,
		"[d](https://x.example.test)": false,
	} {
		if got := hasAppLinkCandidate(in); got != want {
			t.Errorf("%q → %v", in, got)
		}
	}
}
