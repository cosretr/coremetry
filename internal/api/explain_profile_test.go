package api

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
)

const (
	xrProfileID     = "ab12cd34"
	xrProfileStacks = `java/lang/Thread.run;org/springframework/web/servlet/FrameworkServlet.service;com/ornek/siparis/SiparisServisi.dogrula;java/util/regex/Matcher.find 600
java/lang/Thread.run;org/springframework/web/servlet/FrameworkServlet.service;com/ornek/siparis/SiparisServisi.dogrula 100
java/lang/Thread.run;com/ornek/rapor/RaporIsi.calistir;java/util/regex/Matcher.find 50
java/lang/Thread.run;java/util/concurrent/locks/LockSupport.park 250
`
)

func TestProfileExplainEvidence(t *testing.T) {
	s := &Server{}
	explainStoreSeam = xrStore{}
	t.Cleanup(func() { explainStoreSeam = nil })
	b, err := s.buildProfileExplain(context.Background(), xrProfileID)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"servis=orders-api · tür=cpu · pod/sunucu=orders-api-1",
		"ÖLÇÜ: örnek sayısı, toplam 1000",
		"işlem %75,0 · kilit/bekleme %25,0",
		"uygulama %10,0 · kitaplık %0,0 · çalışma zamanı %90,0",
		"1. java/util/regex/Matcher.find — kendi %65,0, toplam %65,0 [çalışma zamanı] ← com/ornek/siparis/SiparisServisi.dogrula (%60,0)",
		"- com/ornek/siparis/SiparisServisi.dogrula — toplam %70,0, kendi %10,0",
		"→ com/ornek/siparis/SiparisServisi.dogrula %70,0\n→ java/util/regex/Matcher.find %60,0",
	} {
		if !strings.Contains(b.User, want) {
			t.Errorf("kanıtta yok: %s\n%s", want, b.User)
		}
	}
	if b.System != copilot.SystemPromptProfile() || b.Label != "orders-api" || b.Unexplained != "" || strings.Contains(b.User, "NOT:") {
		t.Fatalf("künye %+v", b)
	}
	if len(b.Links) != 1 || b.Links[0].Href != "/profile?id="+xrProfileID {
		t.Fatalf("bağlantı %+v", b.Links)
	}
}

func TestProfileExplainBounded(t *testing.T) {
	root := &chstore.FlameNode{Name: "root", Value: 400}
	n := root
	for i := range 400 { // 400 kat derin, adları uzun
		c := &chstore.FlameNode{Name: "com/ornek/" + strings.Repeat("x", 400) + "/S" + strings.Repeat("i", i%7) + ".m", Value: int64(400 - i), Self: 1}
		n.Children = []*chstore.FlameNode{c}
		n = c
	}
	out := renderProfileExplainTR(&chstore.ProfileRow{SampleCount: 40}, root, "bytes")
	if len(out) > 12_000 {
		t.Fatalf("kanıt %d bayt", len(out))
	}
	if !strings.Contains(out, "NOT: yalnız 40 örnek") || strings.Contains(out, "ZAMANIN TÜRÜ") {
		t.Fatalf("az örnek notu ya da bellek ayrımı yanlış:\n%s", out[:400])
	}
}

// Sohbet turu uçtan uca: ilk tur üretir, ikinci tur önbellekten; olmayan profil LLM'siz.
func TestProfileExplainChatTurn(t *testing.T) {
	p := newDefProvider(t, "Ne görülüyor: ", "işlem ağırlıklı.")
	s := xrServer(t, p)
	run := func(id string) (map[string]any, bool) {
		var evs []xtEvent
		ctx := copilot.WithMeta(context.Background(), copilot.CallMeta{ExchangeID: "x-" + id})
		h, ok := s.chatExplainTurn(ctx, xtRecorder(&evs), &chatExplainAsk{Kind: "profile", ID: id, Src: "button"}, time.UTC)
		if !h {
			t.Fatalf("tur ele alınmadı: %s", xtKinds(evs))
		}
		return xtAnswer(t, evs), ok
	}
	a, ok := run(xrProfileID)
	meta, _ := a["explain"].(chatExplainMeta)
	if !ok || a["text"] != "Ne görülüyor: işlem ağırlıklı." || meta.Kind != "profile" || meta.Label != "orders-api" {
		t.Fatalf("cevap %+v", a)
	}
	if a, _ = run(xrProfileID); a["cached"] != true || p.requests() != 1 {
		t.Fatalf("ikinci tur önbellekten değil: %d istek", p.requests())
	}
	if a, _ = run("yok"); p.requests() != 1 || !strings.Contains(a["text"].(string), "Profil") {
		t.Fatalf("olmayan profil: %+v", a)
	}
}
