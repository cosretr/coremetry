package api

// Wiki açık ve kapılar geçerliyken döngü-önce tur sayfa arayıp okuyabilir;
// kapılardan biri kapalıysa katalog bayt bayt aynıdır. Ayrıca kapalı wiki'nin
// cevabı bitirmemesi, yoklamanın zaman çapası ve kısa anlatım biçimi.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

type wikiTurnOpt struct {
	local, token, wikiOff bool
	q                     string
}

func wikiTurnBodies(t *testing.T, o wikiTurnOpt, script func(n int) map[string]any) lfRun {
	t.Helper()
	l := newSplitLLM(t, func(_ string, n int, _ map[string]any) (int, map[string]any) { return 200, script(n) })
	s, _ := splitServer(t, l, nil, false)
	setCosreV2(t, s, true)
	p := s.copilot.Profiles()
	for i := range p {
		p[i].LocalOnly = o.local
	}
	s.copilot.SetProfiles(p, "main", nil)
	if !o.wikiOff {
		withIndexedWiki(t, probeOtherPages)
	}
	ft := &fakeTools{}
	ft.install(t)
	raw, _ := json.Marshal(map[string]any{"messages": []map[string]any{{"role": "user", "text": o.q}}})
	c := &auth.Claims{UserID: "u1", Email: "u1@example.test", Role: auth.RoleViewer}
	if o.token {
		c.UserID = "token:1"
		s.meUsers.put(c.UserID, &chstore.User{ID: c.UserID, Email: c.Email}, time.Now())
	}
	w := serveV2(s, httptest.NewRequest("POST", "/api/cosre/v2/chat", bytes.NewReader(raw)).WithContext(auth.ContextWithClaims(context.Background(), c)))
	return lfRun{bodies: l.bodies(), stream: w.Body.String(), tools: ft}
}

func TestLoopFirstWikiToolsOnTheWire(t *testing.T) {
	setLoopFirst(t, chstore.CosreLoopFirstAll)
	setSkillMode(t, chstore.CosreSkillModeServer)
	const q = "kampanya onayı kimden alınır?"
	answer := func(int) map[string]any { return answerMsg("Onayı ekip lideri verir.") }
	open := wikiTurnBodies(t, wikiTurnOpt{local: true, q: q}, func(n int) map[string]any {
		switch n {
		case 0:
			return toolCallMsg([2]string{mcptools.WikiSearchToolName, `{"query":"kampanya onayı"}`})
		case 1:
			return toolCallMsg([2]string{mcptools.WikiReadToolName, `{"project":"Platform","wiki":"Platform.wiki","path":"/Platform/Sertifikalar"}`})
		}
		return answerMsg("Onayı ekip lideri verir.")
	})
	if len(open.bodies) != 3 {
		t.Fatalf("arama + okuma + cevap bekleniyordu: %d", len(open.bodies))
	}
	got := lfOfferedTools(t, open.bodies[0])
	if !containsString(got, mcptools.WikiSearchToolName) || !containsString(got, mcptools.WikiReadToolName) {
		t.Fatalf("wiki açık: iki araç da sunulmalı: %v", got)
	}
	if len(got) > mcptools.SkillMaxTools || !strings.Contains(lfSystemPrompt(t, open.bodies[0]), "WİKİ: ") {
		t.Fatalf("tavan / istem eki: %d araç", len(got))
	}
	for _, n := range []string{mcptools.WikiSearchToolName, mcptools.WikiReadToolName} {
		if len(lfCallsOf(open.tools, n)) != 1 {
			t.Errorf("%s yürümeliydi", n)
		}
	}
	// Kapı kapalı: istek baytı wiki'siz kurulumla aynı.
	for name, o := range map[string]wikiTurnOpt{"yerel profil yok": {q: q}, "API token'ı": {local: true, token: true, q: q}} {
		base := o
		base.wikiOff = true
		a, b := wikiTurnBodies(t, o, answer), wikiTurnBodies(t, base, answer)
		if len(a.bodies) == 0 || !reflect.DeepEqual(lfDigests(a.bodies), lfDigests(b.bodies)) {
			t.Errorf("%s: istek baytı değişti", name)
		}
	}
	// Telemetri sorusu: araç yok, istek aynı.
	tq := "checkout hata oranı nasıl?"
	a, b := wikiTurnBodies(t, wikiTurnOpt{local: true, q: tq}, answer), wikiTurnBodies(t, wikiTurnOpt{local: true, wikiOff: true, q: tq}, answer)
	if !reflect.DeepEqual(lfDigests(a.bodies), lfDigests(b.bodies)) {
		t.Error("telemetri sorusunun isteği değişti")
	}
}

// Dış MCP kapısı ada bakar: döngü-önce evrenine giren iki araç da düşer. Bayt
// ölçümü: iki tanım, istem eki ve tavan.
func TestLoopFirstWikiToolsCostAndGates(t *testing.T) {
	withIndexedWiki(t, probeOtherPages)
	s, _ := newLoopTestServer(t, noLLM(t), "u-w")
	s.copilot = switchTestService(true)
	chat := skillTestChat(t, s)
	c := &auth.Claims{UserID: "u-1", Role: auth.RoleViewer}
	ctx := auth.ContextWithClaims(context.Background(), c)
	know := newSkillTurn(chstore.CosreSkillModeServer, mcptools.SkillKnowledge)
	extra := s.loopFirstWikiTools(ctx, know, chat)
	if len(extra) != 2 {
		t.Fatalf("iki wiki aracı bekleniyordu: %d", len(extra))
	}
	if left := wikiToolsFor(extra, c, true); len(left) != 0 {
		t.Errorf("dış MCP varken wiki aracı kaldı: %d", len(left))
	}
	if left := dropSensitiveChatTools(extra); len(left) != 0 {
		t.Errorf("yerel profil kapısı wiki aracını düşürmeli: %d", len(left))
	}
	if len(s.loopFirstWikiTools(ctx, newSkillTurn(chstore.CosreSkillModeServer, mcptools.SkillLogs), chat)) != 0 || len(s.loopFirstWikiTools(ctx, nil, chat)) != 0 {
		t.Error("telemetri turunda / skill kipi kapalıyken eklenmez")
	}
	base := know.catalog(s.loopFirstCatalog(chat, "viewer"), chat)
	for _, guided := range []bool{false, true} {
		size := func(ts ...int) int {
			all := base
			if len(ts) > 0 {
				all = append(append(all[:0:0], base...), extra...)
			}
			offer := newSkillTurn(chstore.CosreSkillModeServer, mcptools.SkillKnowledge).offer(loopFirstSpecs(all, guided), nil)
			sz := specCatalogSize(offer)
			if sz.Tools > mcptools.SkillMaxTools || sz.Bytes() > mcptools.SkillMaxBytes {
				t.Errorf("tavan aşıldı: %d araç %d B", sz.Tools, sz.Bytes())
			}
			return sz.Bytes()
		}
		without, with := size(), size(1)
		t.Logf("toolDescriptions v2=%v bilgi turu kataloğu %d B, wiki araçlarıyla %d B (+%d); istem eki %d B", guided, without, with, with-without, len(loopFirstWikiPromptTR(extra)))
		if with-without > 3072 {
			t.Errorf("wiki araçlarının maliyeti %d B", with-without)
		}
	}
}

func v2Session() context.Context { return withCosreV2Loop(sessionCtx()) }

// Yerel profil yokken: wiki adıyla sorulmadıysa soru diğer kademelere kalır.
func TestWikiClosedDoesNotEndTurn(t *testing.T) {
	withIndexedWiki(t, probeOtherPages)
	s := guidedTestServer(t)
	prev := localOnlyTestSeam
	localOnlyTestSeam = func() bool { return false }
	t.Cleanup(func() { localOnlyTestSeam = prev })
	run := func(ctx context.Context, q string) (*[]emitted, bool) {
		ev, emit := collectEmit()
		h, _ := s.wikiChatAnswer(ctx, emit, []copilot.ChatMessage{{Role: "user", Text: q}}, wikiTierContext{})
		return ev, h
	}
	const q = "loan-service yavaşlarsa ne yapmalıyım, runbook var mı?"
	if _, h := run(v2Session(), q); h {
		t.Error("v2: kapalı wiki runbook sorusunu bitirmemeli")
	}
	if ev, h := run(v2Session(), "wikide loan-service runbook'u var mı?"); !h || answerOf(t, *ev)["text"] != localOnlyWikiClosedText {
		t.Error("wiki adıyla sorulduysa kapalı olduğu söylenmeli")
	}
	if _, h := run(sessionCtx(), q); !h {
		t.Error("v1 aynen")
	}
}

const goLivePage = "# Canlıya alma\nCanlıya çıkış günleri salı ve perşembe. Cuma günü saat 15:00 sonrası canlıya çıkılmaz; acil düzeltme için ekip lideri onayı gerekir.\n## Kapılar\nTest raporu ve geri dönüş planı ekli olmalı."
const eodPage = "# EOD çalışma penceresi\nEOD işi her gece 23:30'da başlar, en geç 02:00'de biter. Bu aralıkta toplu sorgu çalıştırılmaz."

// Wiki açıkken işaretsiz süreç soruları wiki'den cevaplanır, takım sorulmaz.
func TestWikiOpenAnswersProcessQuestions(t *testing.T) {
	withIndexedWiki(t, probePages(map[string]string{"/Süreç/Canlıya alma": goLivePage, "/Süreç/EOD çalışma penceresi": eodPage}))
	seen := withFakeNarrator(t, "**Özet:** Cuma 15:00'ten önce çıkabilirsin [1].\n\n> [!TIP] Salı daha uygun.")
	s := guidedTestServer(t)
	for _, q := range []string{"cuma günü canlıya çıkabilir miyiz?", "EOD saat kaçta bitiyor, o aralıkta sorgu çalıştırabilir miyim?"} {
		n := len(*seen)
		_, ev, h := runProbeTier(t, s, v2Session(), q, wikiTierContext{})
		if !h || len(*seen) != n+1 {
			t.Errorf("%q: wiki'den cevaplanmalıydı", q)
			continue
		}
		txt, _ := answerOf(t, ev)["text"].(string)
		if strings.Contains(txt, "Özet") || strings.Contains(txt, "[!TIP]") || !strings.Contains(txt, "Cuma 15:00") || !strings.Contains(txt, "Salı daha uygun.") {
			t.Errorf("rapor kalıbı kaldı: %q", txt)
		}
		if strings.Contains((*seen)[n], "**Özet:**") || !strings.Contains((*seen)[n], "2-4 cümle") {
			t.Errorf("%q: kısa istem gitmeli", q)
		}
	}
	v2 := v2Session()
	if wikiProbeTelemetryAnchor(wikiProbeQuestion(v2, "EOD saat kaçta bitiyor")) || !wikiProbeTelemetryAnchor(wikiProbeQuestion(v2, "saat 15'te kaç istek geldi")) {
		t.Error("yalnız 'saat kaç' çapa sayılmaz")
	}
	if q1 := "EOD saat kaçta bitiyor"; wikiProbeQuestion(sessionCtx(), q1) != q1 {
		t.Error("v1 aynen")
	}
}

func TestDropReportShape(t *testing.T) {
	in := "Özet: kısa cevap\n\n### Adımlar\n1. Dur\n\n> [!WARNING]\n> Geri alınamaz.\n\n```bash\n### yorum\n```"
	want := "kısa cevap\n\n**Adımlar**\n1. Dur\n\nGeri alınamaz.\n\n```bash\n### yorum\n```"
	if got := dropReportShape(in); got != want {
		t.Errorf("got %q", got)
	}
}
