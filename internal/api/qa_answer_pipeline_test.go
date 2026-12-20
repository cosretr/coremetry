package api

// QA 2026-12-19 — cevap hattı regresyonları: araçsız devam cevabı ek turu
// (chat_ungrounded_retry.go), deploy sorusunun pencere tabanı
// (chat_state_resolve.go), dipnotun önceki tur / katalog / öneri kanıtı
// (answer_verify.go, answer_verify_carry.go) ve sunucu satırı yankısı
// (chat_answer_echo.go).

import (
	"strings"
	"testing"
)

func TestNoToolTelemetryAnswer(t *testing.T) {
	st := ChatContext{Service: "checkout", RangeS: 3600, RangeExplicit: true}
	cases := []struct {
		name     string
		followUp bool
		tools    int
		q, ans   string
		st       ChatContext
		want     bool
	}{
		{"deploy iddiası araçsız", true, 0, "deploy oldu mu?", "`checkout` için son 1 saatte deploy yok.", st, true},
		{"yer tutucu okuma", true, 0, "son 6 saatte de böyle miydi?", "6 saati 1 saate kıyasladım; sayıları okuyorum.", st, true},
		{"deploy sonrası değişim", true, 0, "deploydan sonra bir şey değişti mi?", "Son 1 saatte deploy yok.", st, true},
		{"ilk tur", false, 0, "deploy oldu mu?", "Deploy yok.", st, false},
		{"araç çağrıldı", true, 1, "deploy oldu mu?", "Deploy yok.", st, false},
		{"özne yok", true, 0, "deploy oldu mu?", "Deploy yok.", ChatContext{}, false},
		{"sohbet", true, 0, "teşekkürler", "Rica ederim.", st, false},
		{"bilgi sorusu öznesiz", true, 0, "p99 nedir?", "Yüzde 99'luk dilim.", ChatContext{}, false},
		{"geri soru", true, 0, "deploy oldu mu?", "Hangi ortamdaki deploy'u soruyorsun?", st, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := noToolTelemetryAnswer(c.followUp, c.tools, c.q, c.st, c.ans); got != c.want {
				t.Fatalf("noToolTelemetryAnswer = %v, want %v", got, c.want)
			}
		})
	}
}

func TestDeployQuestionDoesNotInheritShortWindow(t *testing.T) {
	prev := ChatContext{Service: "checkout", RangeS: 3600, WinLabel: "son 1 saat", RangeExplicit: true}
	out := resolveQ("deploy oldu mu?", prev)
	if out.InheritWindow || !out.WindowSet || out.Next.RangeS != 86400 || out.Next.WinToMs != 0 {
		t.Fatalf("deploy sorusu 24 sa tabanı almalı: inherit=%v set=%v range=%d", out.InheritWindow, out.WindowSet, out.Next.RangeS)
	}
	if !out.InheritService || out.Next.Service != "checkout" {
		t.Fatalf("servis devralınmalı: %+v", out)
	}
	// Soruda açık pencere → dokunulmaz.
	if out := resolveQ("son 30 dakikada deploy oldu mu?", prev); out.Next.RangeS != 1800 {
		t.Fatalf("açık pencere korunmalı: %d", out.Next.RangeS)
	}
	// Deploy sorusu değil → kısa pencere devralınır.
	if out := resolveQ("hata oranı kaç?", prev); !out.InheritWindow || out.Next.RangeS != 3600 {
		t.Fatalf("deploy dışı soru pencereyi devralmalı: %+v", out)
	}
	// Pencere zaten tabandan uzun → aynen.
	long := prev
	long.RangeS = 7 * 86400
	if out := resolveQ("deploy oldu mu?", long); out.Next.RangeS != 7*86400 {
		t.Fatalf("uzun pencere kısalmamalı: %d", out.Next.RangeS)
	}
}

func TestVerifyOfferSentenceNotClaimed(t *testing.T) {
	ev := verifyEvidence{Texts: []string{`{"service":"checkout","open_problems":0}`}}
	cases := []string{
		"Hayır, checkout için açık problem yok. İstersen son 24 saate genişletip gece açılıp kapanmış bir şey var mı bakayım.",
		"Dünkü p99 araçta yok.\n\nPencereyi 16–17 Aralık'a kaydırıp aynı kıyası tekrarlayayım mı?",
	}
	for _, ans := range cases {
		if mm := verifyAnswer(verifyTierLoop, ans, ev, nil).mismatches(); len(mm) > 0 {
			t.Fatalf("öneri cümlesi işaretlendi: %+v (%q)", mm, ans)
		}
	}
	// Gövdedeki uydurma değer işaretlenmeye devam eder (öneri maskesi yalnız öneriye).
	ans := "checkout'ta p99 871 ms. İstersen son 24 saate bakayım."
	mm := verifyAnswer(verifyTierLoop, ans, ev, nil).mismatches()
	if len(mm) != 1 || !strings.Contains(mm[0].Text, "871") {
		t.Fatalf("uydurma gövde değeri işaretlenmeli: %+v", mm)
	}
}

func TestVerifyEarlierTurnNameNotFootnoted(t *testing.T) {
	cat := []string{"orders", "checkout", "edge-gateway"}
	// Tur 1: trace edge-gateway'i gösterdi; cevap adı andı (doğrulandı).
	v1 := &answerVerifyTurn{catalog: cat}
	v1.addText(`{"trace":{"spans":[{"service":"edge-gateway"},{"service":"orders"}]}}`)
	v1.setAnswer(verifyTierLoop, "Hata orders'tan edge-gateway'e yansıyor.")
	carried := carryGrounded(v1.groundedValues(), nil)
	if !containsFold(carried, "edge-gateway") {
		t.Fatalf("doğrulanmış ad taşınmalı: %q", carried)
	}
	ans := "orders'ı yalnız checkout çağırıyor; edge-gateway bu pencerede listelenmedi."
	ev := `{"service":"orders","callers":[{"service":"checkout","calls":241}]}`
	// Tur 3: araç edge-gateway döndürmedi; taşınan ad kanıt.
	v3 := &answerVerifyTurn{catalog: cat}
	v3.noteState(&chatContextState{ctx: ChatContext{Service: "orders", Grounded: carried}})
	v3.addText(ev)
	v3.setAnswer(verifyTierLoop, ans)
	if r, _ := v3.run(); len(r.mismatches()) > 0 {
		t.Fatalf("önceki turda okunmuş ad işaretlenmemeli: %+v", r.mismatches())
	}
	// Konuşmada hiç okunmamış katalog adı işaretlenmeye devam eder.
	v4 := &answerVerifyTurn{catalog: cat}
	v4.addText(ev)
	v4.setAnswer(verifyTierLoop, ans)
	if r, _ := v4.run(); len(r.mismatches()) != 1 {
		t.Fatalf("okunmamış ad işaretlenmeli: %+v", r.Claims)
	}
}

func TestGroundedCarryAcrossTurns(t *testing.T) {
	// Tur 1: araç p99 443 ve hata %8,68 döndürdü; cevap ikisini yazdı, bir de uydurma 999 ms.
	v1 := &answerVerifyTurn{}
	v1.addText(`{"p99_ms":443,"error_rate_pct":8.68}`)
	v1.setAnswer(verifyTierLoop, "p99 443 ms, hata %8,68; en yavaş çağrı 999 ms.")
	got := v1.groundedValues()
	if !containsFold(got, "443 ms") || !containsFold(got, "%8,68") {
		t.Fatalf("doğrulanmış değerler taşınmalı: %q", got)
	}
	for _, g := range got {
		if strings.Contains(g, "999") {
			t.Fatalf("uyuşmayan değer taşınmamalı: %q", got)
		}
	}
	// Tur 2: araçlar p99 döndürmedi; durumdaki taşınan değerler kanıt.
	st := &chatContextState{ctx: ChatContext{Service: "checkout", Grounded: carryGrounded(got, nil)}}
	v2 := &answerVerifyTurn{}
	v2.noteState(st)
	v2.addText(`{"operation":"GetValuation","max_ms":1564}`)
	if mm := v2.ungroundedValues("Operasyon 1.564 ms; servis geneli p99 443 ms, hata %8,68."); len(mm) > 0 {
		t.Fatalf("önceki turun doğrulanmış değeri işaretlenmemeli: %q", mm)
	}
	// Gerçekten uydurulmuş değer hâlâ işaretlenir.
	if mm := v2.ungroundedValues("servis geneli p99 999 ms ve 777 istek."); len(mm) != 2 {
		t.Fatalf("uydurma değerler işaretlenmeli: %q", mm)
	}
	// İstemci yankısından gelen durum kanıt değildir.
	v3 := &answerVerifyTurn{}
	v3.noteState(&chatContextState{ctx: ChatContext{Grounded: []string{"443 ms"}}, fromClient: true})
	if mm := v3.ungroundedValues("p99 443 ms ve 12 hata."); len(mm) != 2 {
		t.Fatalf("istemci yankısı kanıt sayılmamalı: %q", mm)
	}
}

func TestCarryGroundedCapAndOrder(t *testing.T) {
	var prev []string
	for i := 0; i < verifyGroundedMax; i++ {
		prev = append(prev, strings.Repeat("9", i+1)+" ms")
	}
	got := carryGrounded([]string{"1 ms", "9 ms"}, prev)
	if len(got) != verifyGroundedMax || got[0] != "1 ms" || got[1] != "9 ms" {
		t.Fatalf("yeni değerler başta, tekil, tavanlı olmalı: %q", got[:3])
	}
	if carryGrounded(nil, nil) != nil {
		t.Fatal("boş girdi nil olmalı")
	}
}

func TestStripServerEchoes(t *testing.T) {
	// Eski istemci / model yankısı: satır artık sunucuca basılmıyor (QA 2026-12-20) ama yankısı yine ayıklanır.
	warn := "⚠ Kaynak: hiçbir telemetri aracı çağrılmadı — bu cevap yalnız modelin kendi bilgisine dayanıyor, canlı veriye değil."
	in := "checkout için son 1 saate baktım.\n\n`checkout`: Son 1 saatte deploy yok.\n\n" + warn
	got := stripServerEchoes(in)
	if got != "`checkout`: Son 1 saatte deploy yok." {
		t.Fatalf("yankı ayıklanmalı: %q", got)
	}
	// Sıfır araçta sunucu künye eklemez (QA 2026-12-20): satır hiç kalmaz.
	final := got + loopSourceNoteTR(false, nil, nil, 0)
	if n := strings.Count(final, "⚠ Kaynak:"); n != 0 {
		t.Fatalf("künye %d kez", n)
	}
	// Yankısız metin aynen; gövdede "baktım." geçen uzun paragraf aynen.
	for _, s := range []string{"p99 443 ms.", "Loglara baktım. Hata yok.\n\nİstersen trace'e bakayım."} {
		if stripServerEchoes(s) != s {
			t.Fatalf("aynen kalmalı: %q", s)
		}
	}
	// Yalnız yankıdan ibaret metin aynen (boş cevap yolu ayrı).
	if stripServerEchoes(warn) != warn {
		t.Fatal("yalnız künye aynen kalmalı")
	}
}

func TestAssumeClauseNoDuplicateSubject(t *testing.T) {
	clause := assumeClauseTR("checkout", "son 1 saate")
	cases := []struct{ in, want string }{
		{"`checkout`: evet. Son 24 saatte 3 deploy var.", clause + "\n\nEvet. Son 24 saatte 3 deploy var."},
		{"`checkout`:\n\n- p99 443 ms", clause + "\n\n- p99 443 ms"},
		{"`orders`: hata yok.", clause + "\n\n`orders`: hata yok."},
		{clause + "\n\nHata yok.", clause + "\n\nHata yok."},
	}
	for _, c := range cases {
		out := withAssumeClause(map[string]any{"text": c.in}, clause).(map[string]any)
		if out["text"] != c.want {
			t.Fatalf("withAssumeClause(%q) = %q, want %q", c.in, out["text"], c.want)
		}
	}
	// Servis anmayan cümle öneki korur.
	win := assumeClauseTR("", "son 1 saate")
	out := withAssumeClause(map[string]any{"text": "`checkout`: hata yok."}, win).(map[string]any)
	if out["text"] != win+"\n\n`checkout`: hata yok." {
		t.Fatalf("pencere cümlesi öneki düşürmemeli: %q", out["text"])
	}
}
