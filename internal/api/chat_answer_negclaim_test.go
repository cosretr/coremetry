package api

import (
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
)

// v0.10.2535 (chat-improvement dilim 4) — olumsuz iddia denetimi.

// Kalıp tablosu: yakalanması gerekenler ve yanlış pozitifler.
func TestNegClaimFindTable(t *testing.T) {
	for _, c := range []struct {
		in, want string
	}{
		// yakalanan
		{"Son 1 saatte hata yok.", negKindAny},
		{"Servis sağlıklı görünüyor; herhangi bir sorun görünmüyor.", negKindAny},
		{"Bu pencerede log bulunamadı.", negKindLogs},
		{"Hata logu yok.", negKindLogs},
		{"İlgili pod için log kaydı yok.", negKindLogs},
		{"Logları inceledim, logda da bir şey yok. Logları yok.", negKindLogs},
		{"Anomali tespit edilmedi.", negKindAny},
		{"Exception'lar görülmüyor.", negKindAny},
		{"Açık problem yok.", negKindAny},
		{"HATA YOK", negKindAny},
		{"Sorun yok gibi.", negKindAny},
		{"p95 1.830 ms; hata yok.\n\nlog yok.", negKindLogs}, // log iddiası önce
		// yakalanmayan (yanlış pozitif koruması)
		{"Hata yok değil; iki pod 5xx veriyor.", ""},
		{"Hata yok mu?", ""},
		{"Logda hata var mı, yoksa sorun yok mu?", ""},
		{"> hata yok\n\nKullanıcı yukarıdaki notu yazmış.", ""},
		{`Mesajda "hata yok" yazıyor ama 3 hata var.`, ""},
		{"Önceki not «sorun yok» diyordu.", ""},
		{"```\nlevel=info msg=\"hata yok\"\nlog yok\n```\nÇıktı yukarıda.", ""},
		{"Satır `log yok` dönüyor.", ""},
		{"Ödeme servisi dışında sorun yok.", ""},
		{"payments haricinde hata görünmüyor.", ""},
		{"search_logs aracı yok; query_logs ile baktım.", ""},
		{"Bu kurulumda log aracı yok.", ""},
		{"Katalog yok.", ""},
		{"Login sayfası yok.", ""},
		{"Log kaynağına erişilemedi, bu yüzden hata yok diyemem.", ""},
		{"Hata oranı %2, artış var.", ""},
		{"Sonuç kısmi olduğu için hata yok sonucu kesin değil.", ""},
		{"", ""},
	} {
		if got := negClaimFind(c.in); got != c.want {
			t.Errorf("%q → %q, beklenen %q", c.in, got, c.want)
		}
	}
}

// Kaynak durumu tablosu: araç sonucu → tür + durum.
func TestNegSourcesOfTable(t *testing.T) {
	for _, c := range []struct {
		name, tool, content string
		isErr               bool
		want                []negSource
	}{
		{"hata sonucu", "query_logs", "kaynağa erişilemedi", true, []negSource{{negKindLogs, negError}}},
		{"düz metin", "get_service_health", "servis sağlıklı", false, []negSource{{negKindOther, negClean}}},
		{"kırpık JSON", "query_logs", `{"tool":"query_logs","ok":true,"data":{"hasMore":`, false, nil},
		{"durumsuz JSON", "list_services", `{"services":["a","b"]}`, false, []negSource{{negKindOther, negClean}}},
		{"boş ve tam", "search_logs", `{"source":{"source":"logs","state":"empty","returned":0}}`, false, []negSource{{negKindLogs, negClean}}},
		{"erişilemedi", "search_logs", `{"source":{"source":"logs","state":"unreachable"}}`, false, []negSource{{negKindLogs, negError}}},
		{"yetki", "query_metrics", `{"source":{"source":"metrics","state":"unauthorized"}}`, false, []negSource{{negKindMetrics, negError}}},
		{"kısmi", "search_logs", `{"source":{"source":"logs","state":"partial","flags":["partial","empty"]}}`, false, []negSource{{negKindLogs, negPartial}}},
		{"gecikmiş", "search_traces", `{"source":{"source":"traces","state":"delayed"}}`, false, []negSource{{negKindTraces, negPartial}}},
		{"limit", "search_traces", `{"source":{"source":"traces","state":"truncated","returned":50,"limit":50}}`, false, []negSource{{negKindTraces, negTruncated}}},
		{"iki kaynak", "compare_periods", `{"sources":[{"source":"traces","state":"ok"},{"source":"logs","state":"timeout"}]}`, false,
			[]negSource{{negKindTraces, negClean}, {negKindLogs, negError}}},
		{"zarf ok=false", "query_logs", `{"tool":"query_logs","ok":false,"error":{"code":"backend","message":"x"}}`, false, []negSource{{negKindLogs, negError}}},
		{"zarf boş tam", "query_logs", `{"tool":"query_logs","ok":true,"empty":true,"data":{"hasMore":false,"logs":[]}}`, false, []negSource{{negKindLogs, negClean}}},
		{"süzgeçsiz sonda boş", "query_logs", `{"tool":"query_logs","ok":true,"empty":true,"data":{"hasMore":false,"scopeCheck":{"hasLogs":false},"logs":[]}}`, false, []negSource{{negKindLogs, negScopeEmpty}}},
		{"süzgeçsiz sonda dolu", "query_logs", `{"tool":"query_logs","ok":true,"empty":true,"data":{"hasMore":false,"scopeCheck":{"hasLogs":true},"logs":[]}}`, false, []negSource{{negKindLogs, negClean}}},
		{"yoklama koşmadı", "query_logs", `{"tool":"query_logs","ok":true,"empty":true,"data":{"scopeCheck":{"skipped":"budget"},"logs":[]}}`, false, []negSource{{negKindLogs, negClean}}},
		{"hasMore", "query_logs", `{"tool":"query_logs","ok":true,"data":{"hasMore":true,"logs":[{}]}}`, false, []negSource{{negKindLogs, negTruncated}}},
		{"uygulanamayan süzgeç", "query_logs", `{"tool":"query_logs","ok":true,"data":{"unapplied":["severity"],"logs":[]}}`, false, []negSource{{negKindLogs, negPartial}}},
		{"üst düzey partial", "service_sweep", `{"partial":true,"services":[]}`, false, []negSource{{negKindOther, negPartial}}},
		{"zarf + durum en kötüsü", "query_logs", `{"tool":"query_logs","ok":true,"source":{"source":"logs","state":"partial"},"data":{"scopeCheck":{"hasLogs":false}}}`, false, []negSource{{negKindLogs, negScopeEmpty}}},
	} {
		got := negSourcesOf(c.tool, c.content, c.isErr)
		if len(got) != len(c.want) {
			t.Errorf("%s: %+v, beklenen %+v", c.name, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s: %+v, beklenen %+v", c.name, got, c.want)
			}
		}
	}
}

// Karar tablosu: ilgili kaynak + en kısıtlayıcı neden; şüphede işaretlenmez.
func TestNegClaimJudgeTable(t *testing.T) {
	logsOK := negSource{negKindLogs, negClean}
	logsErr := negSource{negKindLogs, negError}
	logsTrunc := negSource{negKindLogs, negTruncated}
	logsScope := negSource{negKindLogs, negScopeEmpty}
	tracesOK := negSource{negKindTraces, negClean}
	tracesPart := negSource{negKindTraces, negPartial}
	for _, c := range []struct {
		name  string
		claim string
		srcs  []negSource
		want  negVerdict
	}{
		{"iddia yok", "", []negSource{logsErr}, negVerdict{}},
		{"araç koşmamış", negKindAny, nil, negVerdict{Claim: true, Flagged: true, Kind: negKindAny, Reason: negNone}},
		{"log iddiası, yalnız trace okundu", negKindLogs, []negSource{tracesOK}, negVerdict{Claim: true, Flagged: true, Kind: negKindLogs, Reason: negNone}},
		{"log iddiası, log tam", negKindLogs, []negSource{logsOK}, negVerdict{Claim: true}},
		{"log iddiası, log erişilemedi", negKindLogs, []negSource{tracesOK, logsErr}, negVerdict{Claim: true, Flagged: true, Kind: negKindLogs, Reason: negError}},
		{"log iddiası, biri tam biri hatalı", negKindLogs, []negSource{logsErr, logsOK}, negVerdict{Claim: true}},
		{"en kısıtlayıcı neden", negKindLogs, []negSource{logsTrunc, logsScope, logsErr}, negVerdict{Claim: true, Flagged: true, Kind: negKindLogs, Reason: negError}},
		{"kapsam boş > kırpık", negKindLogs, []negSource{logsTrunc, logsScope}, negVerdict{Claim: true, Flagged: true, Kind: negKindLogs, Reason: negScopeEmpty}},
		{"genel iddia, bir kaynak tam", negKindAny, []negSource{logsErr, tracesOK}, negVerdict{Claim: true}},
		{"genel iddia, hepsi bozuk", negKindAny, []negSource{tracesPart, logsTrunc}, negVerdict{Claim: true, Flagged: true, Kind: negKindTraces, Reason: negPartial}},
	} {
		if got := negClaimJudge(c.claim, c.srcs); got != c.want {
			t.Errorf("%s: %+v, beklenen %+v", c.name, got, c.want)
		}
	}
}

// Dipnot: tek cümle, hangi kaynak; ikinci kez yazılmaz; işaretsizse metin aynen.
func TestNegClaimNote(t *testing.T) {
	v := negVerdict{Claim: true, Flagged: true, Kind: negKindLogs, Reason: negError}
	if got := negClaimNoteTR(v); got != "Not: log kaynağı tam okunamadı (erişilemedi); 'yok' sonucu kesin değil." {
		t.Fatalf("%q", got)
	}
	if got := negClaimNoteTR(negVerdict{Claim: true, Flagged: true, Kind: negKindAny, Reason: negNone}); got != "Not: veri kaynağı bu turda okunmadı; 'yok' sonucu kesin değil." {
		t.Fatalf("%q", got)
	}
	once := withNegClaimNote("Log yok.\n", v)
	if once != "Log yok.\n\n"+negClaimNoteTR(v) || withNegClaimNote(once, v) != once {
		t.Fatalf("%q", once)
	}
	if withNegClaimNote("Log yok.", negVerdict{Claim: true}) != "Log yok." {
		t.Fatal("dayanaklı iddiaya dipnot yazıldı")
	}
}

// Verify eki gidiş-dönüşü: compact ↔ parseVerifyNeg; türlere karışmaz; panel toplamı.
func TestNegClaimVerifyRoundTrip(t *testing.T) {
	flag := negVerdict{Claim: true, Flagged: true, Kind: negKindLogs, Reason: negScopeEmpty}
	ok := negVerdict{Claim: true}
	if (negVerdict{}).compact() != "" || ok.compact() != " neg=ok" || flag.compact() != " neg=flag:logs:scope_empty" {
		t.Fatalf("%q %q", ok.compact(), flag.compact())
	}
	c1 := "v1 tier=loop number=2/2/0/0 enforce=pass links=1/0/0/0" + flag.compact()
	c2 := "v1 tier=loop number=1/1/0/0" + ok.compact()
	if claim, f := parseVerifyNeg(c1); !claim || !f {
		t.Fatalf("%q", c1)
	}
	if claim, f := parseVerifyNeg(c2); !claim || f {
		t.Fatalf("%q", c2)
	}
	if claim, _ := parseVerifyNeg("v1 tier=loop number=1/1/0/0 neg=bozuk"); claim {
		t.Fatal("tanınmayan ek iddia sayıldı")
	}
	_, kinds, _, _, _ := parseVerifyCompact(c1)
	if len(kinds) != 1 || kinds[0].Kind != "number" {
		t.Fatalf("neg türlere karıştı: %+v", kinds)
	}
	agg := aggregateVerifyCompacts([]string{c1, c2, "v1 tier=loop number=1/1/0/0"})
	if agg.NegClaim != (LoopHealthVerifyNeg{Turns: 2, Flagged: 1}) || agg.Links.Turns != 1 || agg.Checked != 4 {
		t.Fatalf("%+v", agg)
	}
}

// Toplayıcı: hata sonucu konuşmadan, tam çıktı addTool'dan; kip off ve
// döngü dışı kademe karar üretmez; finish eki yazar.
func TestNegClaimVerifyTurnCollect(t *testing.T) {
	mk := func(mode string) *answerVerifyTurn {
		v := &answerVerifyTurn{negMode: mode}
		v.addConversation([]copilot.ChatMessage{{ToolResults: []copilot.ToolResult{
			{Name: "query_logs", IsError: true, Content: "zaman aşımı"},
			{Name: "query_traces", Content: `{"tool":"query_traces","ok":true,"data":{"hasMore":true}}`},
		}}})
		v.setAnswer(verifyTierLoop, "Bu pencerede log yok.")
		return v
	}
	v := mk(chstore.CosreNegClaimShadow)
	if got := v.negVerdict(); got != (negVerdict{Claim: true, Flagged: true, Kind: negKindLogs, Reason: negError}) {
		t.Fatalf("%+v", got)
	}
	out, ok := v.finish()
	if !ok || !strings.HasSuffix(out.Compact, " neg=flag:logs:error") {
		t.Fatalf("%q", out.Compact)
	}
	v.addTool("query_logs", nil, `{"tool":"query_logs","ok":true,"empty":true,"data":{"hasMore":false,"logs":[]}}`)
	if got := v.negVerdict(); got != (negVerdict{Claim: true}) {
		t.Fatalf("tam boş log sonucu iddiayı temellendirmeli: %+v", got)
	}
	off := mk(chstore.CosreNegClaimOff)
	if got := off.negVerdict(); got != (negVerdict{}) {
		t.Fatalf("off: %+v", got)
	}
	if out, _ := off.finish(); strings.Contains(out.Compact, "neg=") {
		t.Fatalf("off: %q", out.Compact)
	}
	g := mk(chstore.CosreNegClaimShadow)
	g.setAnswer(verifyTierGuided, "Log yok.")
	if got := g.negVerdict(); got != (negVerdict{}) {
		t.Fatalf("guided denetlenmez: %+v", got)
	}
}

// Ayar: varsayılan shadow; alan yok / boş / bilinmeyen = shadow; PUT doğrular.
func TestCosreNegClaimSetting(t *testing.T) {
	if chstore.DefaultCosreConversation().NegativeClaim != chstore.CosreNegClaimShadow {
		t.Fatal("varsayılan shadow olmalı")
	}
	if negClaimModeOf("") != chstore.CosreNegClaimShadow || negClaimModeOf("x") != chstore.CosreNegClaimShadow || negClaimModeOf("on") != chstore.CosreNegClaimOn {
		t.Fatal("kip okuması")
	}
	cur := chstore.DefaultCosreConversation()
	for _, m := range []string{chstore.CosreNegClaimOff, chstore.CosreNegClaimShadow, chstore.CosreNegClaimOn} {
		m := m
		out, err := mergeCosreConversationPut(cur, cosreConversationPut{NegativeClaim: &m})
		if err != nil || out.NegativeClaim != m {
			t.Fatalf("%s: %v %q", m, err, out.NegativeClaim)
		}
	}
	bad := "enforce"
	if _, err := mergeCosreConversationPut(cur, cosreConversationPut{NegativeClaim: &bad}); err == nil {
		t.Fatal("bilinmeyen değer reddedilmeli")
	}
}

func setNegClaim(t *testing.T, v string) {
	t.Helper()
	prev := chstore.CurrentCosreConversation()
	c := prev
	c.NegativeClaim = v
	chstore.SetCosreConversation(c)
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
}

// negClaimAnswer — log aracı koşmayan turda "log yok" iddiası (dayanaksız: none).
const negClaimAnswer = "checkout p95 1.830 ms. Bu pencerede log yok."

// Uçtan uca (gerçek v2 handler, sahte model + araç): off ve shadow'da cevap
// ve akış bayt aynı; shadow verify kolonuna ek yazar, off yazmaz; on cevabın
// sonuna dipnot koyar.
func TestNegClaimSeamEndToEnd(t *testing.T) {
	loopFirstOff(t)
	setLinkCheck(t, chstore.CosreLinkCheckOff)
	streams := map[string]string{}
	answers := map[string]string{}
	verifies := map[string]string{}
	for _, mode := range []string{chstore.CosreNegClaimOff, chstore.CosreNegClaimShadow, chstore.CosreNegClaimOn} {
		t.Run(mode, func(t *testing.T) {
			setNegClaim(t, mode)
			body, vc, _ := enforceRun(t, chstore.CosreVerifyShadow, enforceLoop(negClaimAnswer, ""), nil)
			streams[mode] = appLinkXIDRe.ReplaceAllString(normalizeChatStream(body), `"exchangeId":"X"`)
			answers[mode] = v2AnswerText(body)
			if len(vc.rows) != 1 {
				t.Fatalf("verify kolonu: %+v", vc.rows)
			}
			verifies[mode] = vc.rows[0].Verify
		})
	}
	if answers["off"] != negClaimAnswer || answers["shadow"] != negClaimAnswer {
		t.Fatalf("off / shadow cevabı değiştirdi: %q / %q", answers["off"], answers["shadow"])
	}
	if streams["off"] == "" || streams["off"] != streams["shadow"] {
		t.Fatal("off / shadow akışı farklı")
	}
	if strings.Contains(verifies["off"], "neg=") {
		t.Fatalf("off ek yazdı: %q", verifies["off"])
	}
	if !strings.HasSuffix(verifies["shadow"], " neg=flag:logs:none") || !strings.HasSuffix(verifies["on"], " neg=flag:logs:none") {
		t.Fatalf("shadow / on eki: %q / %q", verifies["shadow"], verifies["on"])
	}
	want := negClaimAnswer + "\n\nNot: log kaynağı bu turda okunmadı; 'yok' sonucu kesin değil."
	if answers["on"] != want {
		t.Fatalf("on:\n got %q\nwant %q", answers["on"], want)
	}
}

// İddiasız cevapta on kipi de akışı değiştirmez.
func TestNegClaimOnNoClaimByteIdentical(t *testing.T) {
	loopFirstOff(t)
	setLinkCheck(t, chstore.CosreLinkCheckOff)
	plain := map[string]string{}
	for _, mode := range []string{chstore.CosreNegClaimOff, chstore.CosreNegClaimOn} {
		t.Run(mode, func(t *testing.T) {
			setNegClaim(t, mode)
			b, vc, _ := enforceRun(t, chstore.CosreVerifyShadow, enforceLoop(verifyFlowAnswer, ""), nil)
			plain[mode] = appLinkXIDRe.ReplaceAllString(normalizeChatStream(b), `"exchangeId":"X"`)
			if len(vc.rows) != 1 || strings.Contains(vc.rows[0].Verify, "neg=") {
				t.Fatalf("verify kolonu: %+v", vc.rows)
			}
		})
	}
	if plain["off"] == "" || plain["off"] != plain["on"] {
		t.Fatal("iddiasız cevapta off / on akışı farklı")
	}
}
