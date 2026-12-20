package api

// chat_rank_answer_test.go — v0.10.2550 (operatör 2026-12-04, prod cevabı):
// "Şu an en sorunlu servisler hangileri?" cevabının altı düzeltmesi. Kilitlenenler:
// (1) saatler kullanıcının diliminde (kullanıcı metni yerel; modele giden blokta
// dilim adı açık), (2) sunucu satırı hitaba uyar (varsayılan "sen"), (3) takım
// kapsamlı kullanıcıda sıralama takımın servisleri üzerinden ("tüm filo" deyince
// filo), (5) tanınan öneri tıklanabilir çip ("evet" ile aynı yol), (6) sıralama
// tablosu sunucu yazımı (model tek cümle yazsa da, model hata verse de tam).
// Gösterim fikstürü gerçek handler'dan. Adlar sentetik.

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	agentctx "github.com/cilcenk/coremetry/internal/ai/agent/context"
	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

var updateRankAnswerFixtures = flag.Bool("update-rank-answer", false, "sıralama cevabı fikstürlerini yeniden yaz")

const rankAnswerFixtureDir = "testdata/cosre_rank_answer"

func raIst(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Istanbul")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

// ── 1. saat dilimi (SAF) ────────────────────────────────────────────────

func TestChatLocalTimeSameInstantTwoZones(t *testing.T) {
	ist := raIst(t)
	at := time.Date(2026, 12, 3, 19, 37, 0, 0, time.UTC)
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	if got := clockStampTR(at, now, time.UTC); got != "03.12 19:37" {
		t.Errorf("UTC damga %q", got)
	}
	if got := clockStampTR(at, now, ist); got != "03.12 22:37" {
		t.Errorf("İstanbul damga %q", got)
	}
	if got := clockStampTR(at, at.Add(time.Hour), ist); got != "22:37" {
		t.Errorf("bugün yalnız saat: %q", got)
	}
	// Durum penceresi: aynı an iki dilimde; modele giden blokta dilim adı.
	prevNow := chatStateNow
	chatStateNow = func() time.Time { return now }
	t.Cleanup(func() { chatStateNow = prevNow })
	c := ChatContext{RangeS: 14400, WinToMs: at.UnixMilli(), RangeExplicit: true}
	if got := stateWindowLabel(c, time.UTC); got != "03.12 15:37 → 03.12 19:37" {
		t.Errorf("UTC etiket %q", got)
	}
	if got := stateWindowLabel(c, ist); got != "03.12 18:37 → 03.12 22:37" {
		t.Errorf("İstanbul etiket %q", got)
	}
	if line := chatStateLineTR(c, ist); !strings.Contains(line, "- pencere: 03.12 18:37 → 03.12 22:37 (Europe/Istanbul)") {
		t.Errorf("modele giden durum bloğunda yerel saat + dilim adı yok:\n%s", line)
	}
	if got := chatStateIntentLine(c, ist); !strings.Contains(got, "(Europe/Istanbul)") {
		t.Errorf("niyet satırında dilim adı yok: %q", got)
	}
	if got := withZoneTR("son 1 saat", ist); got != "son 1 saat" {
		t.Errorf("saatsiz etikete dilim eklenmemeli: %q", got)
	}
	// Ekran önsözü (modele) ve çip (kullanıcıya).
	sc := ChatScreenContext{RangeS: 14400, AnchorTo: at, Anchored: true, Loc: ist}
	if p := screenContextPreambleTR(sc); !strings.Contains(p, "2026-12-03 22:37 (Europe/Istanbul)'de BİTİYOR") || strings.Contains(p, "UTC") {
		t.Errorf("ekran önsözü yerel + dilimli olmalı:\n%s", p)
	}
	sc.Loc = time.UTC
	if p := screenContextPreambleTR(sc); !strings.Contains(p, "2026-12-03 19:37 (UTC)'de BİTİYOR") {
		t.Errorf("UTC bağlamında önsöz:\n%s", p)
	}
	// Sayfa önsözü: loc nil → bugünkü UTC baytı; loc verilince dilimli.
	pin := &agentctx.PageContext{Page: "services", TimeRange: &agentctx.PageRange{Preset: "custom", FromMs: at.Add(-4 * time.Hour).UnixMilli(), ToMs: at.UnixMilli()}}
	if p := agentctx.PreambleTR(nil, pin); !strings.Contains(p, "2026-12-03 15:37 → 2026-12-03 19:37 UTC") {
		t.Errorf("PreambleTR UTC baytı değişti:\n%s", p)
	}
	if p := agentctx.PreambleTRIn(nil, pin, ist); !strings.Contains(p, "2026-12-03 18:37 → 2026-12-03 22:37 (Europe/Istanbul)") {
		t.Errorf("PreambleTRIn yerel değil:\n%s", p)
	}
	// Exception grup damgası: loc nil → bugünkü bayt.
	if got := exGroupStampTR(at.UnixNano(), nil); got != "12-03 19:37 UTC" {
		t.Errorf("nil dilim baytı %q", got)
	}
	if got := exGroupStampTR(at.UnixNano(), ist); got != "12-03 22:37 (Europe/Istanbul)" {
		t.Errorf("yerel damga %q", got)
	}
}

// ── 6. sıralama tablosu (SAF) ───────────────────────────────────────────

func raRanked() []chstore.ErrorRank {
	// hata sayısı azalan (okuma sırası); oran: svc-05 en kötü.
	return []chstore.ErrorRank{
		{Name: "svc-01", Errors: 59187, Spans: 2040931},
		{Name: "svc-02", Errors: 19073, Spans: 63921},
		{Name: "svc-03", Errors: 9000, Spans: 64000},
		{Name: "svc-04", Errors: 4100, Spans: 200000},
		{Name: "svc-05", Errors: 3000, Spans: 6000},
		{Name: "svc-06", Errors: 900, Spans: 9000},
		{Name: "svc-07", Errors: 300, Spans: 30000},
		{Name: "svc-08", Errors: 120, Spans: 1200},
	}
}

func raRED(names []string) []chstore.ServiceSummary {
	out := make([]chstore.ServiceSummary, 0, len(names))
	for i, n := range names {
		out = append(out, chstore.ServiceSummary{Name: n, P99Ms: float64(200 + 100*i)})
	}
	return out
}

func TestRankTailRender(t *testing.T) {
	rows := rankRowsOf(raRanked(), raRED([]string{"svc-01", "svc-02", "svc-03", "svc-04", "svc-05", "svc-06", "svc-07"}))
	v := rankTailView{Team: "team-orion", TeamDefault: true, RangeS: 3600, Rows: rows, ServicesHref: "/services?ownerTeam=team-orion"}
	out := renderRankTailTR(v)
	for _, w := range []string{
		"\n\n**En çok hata veren servisler** — team-orion takımının servisleri (takım kapsamın), son 1 saat; hata sayısına göre ilk 8 servis içinde hata oranına göre:",
		"| svc-05 | **%50.00** | 3,000 | 6,000 | 600 ms |",
		"| svc-02 | **%29.84** | 19,073 | 63,921 | 300 ms |",
		"| svc-01 | **%2.90** | **59,187** | 2,040,931 | 200 ms |", // hata sayısında öne çıkan: eklendi, sayısı kalın
		"| svc-08 | **%10.00** | 120 | 1,200 | — |",                // oran listesinde; p99 okunamadı
		"_Hata sayısında öne çıktığı için eklendi: svc-01._",
		"+2 servis daha bu sıralamada. Tümü: [Servisler · team-orion](/services?ownerTeam=team-orion)",
	} {
		if !strings.Contains(out, w) {
			t.Errorf("ekte %q yok:\n%s", w, out)
		}
	}
	if strings.Contains(out, "| svc-07 |") || strings.Contains(out, "| svc-04 |") {
		t.Error("oran listesinde olmayan ve sayıca öne çıkmayan servis gösterilmemeli")
	}
	if !strings.Contains(renderRankTailTR(rankTailView{RangeS: 3600, Rows: rankRowsOf(raRanked()[:2], nil)}), "| svc-02 | **%29.84** | 19,073 | 63,921 | — |\n") {
		t.Error("p99 okunamazsa — yazılmalı")
	}
	if renderRankTailTR(rankTailView{RangeS: 3600}) != "" {
		t.Error("satır yoksa ek yok")
	}
	fleet := rankTailView{RangeS: 3600, Rows: rows}
	if b := rankTailBriefTR(fleet); !strings.Contains(b, "kapsam: tüm servisler") || !strings.Contains(b, "oranca en kötü: svc-05 %50.00") || strings.Contains(b, "**") {
		t.Errorf("modele giden olgular: %q", b)
	}
	if !strings.Contains(renderRankTailTR(fleet), "Tümü: [Servisler](/services)") {
		t.Error("filo linki")
	}
}

// ── 3. takım kapsamı (SAF) ──────────────────────────────────────────────

func TestRankScopeRoute(t *testing.T) {
	team := userScope{Reason: scopeReasonTeam, Team: "team-orion", Services: []string{"svc-01"}}
	fleetRoute := guidedRoute{Intent: guidedTopErrorServices}
	if r := rankScopeRoute(fleetRoute, team, false); r.Intent != guidedTeamTopErrors || r.Team != "team-orion" || !r.TeamDefault {
		t.Fatalf("kapsamlı kullanıcıda takım rotası bekleniyordu: %+v", r)
	}
	if r := rankScopeRoute(fleetRoute, team, true); r.Intent != guidedTopErrorServices {
		t.Fatal("'tüm filo' deyince filo kalır")
	}
	for _, u := range []userScope{{Unscoped: true, Reason: scopeReasonNoTeam}, {Reason: scopeReasonPattern, Pattern: "svc-*"}} {
		if r := rankScopeRoute(fleetRoute, u, false); r.Intent != guidedTopErrorServices {
			t.Fatalf("kapsamsız / kalıp kapsamında filo rotası aynen: %+v", u)
		}
	}
	ops := guidedRoute{Intent: guidedTopErrorOps, Service: "svc-01"}
	if r := rankScopeRoute(ops, team, false); r.Intent != guidedTopErrorOps {
		t.Fatal("servisli sıralama değişmez")
	}
	for _, q := range []string{"tüm filoda en hatalı servisler?", "filo geneli en sorunlu servisler", "tüm servisler arasında en kötüsü"} {
		if !clearsServiceSet(normalizeGuidedMsg(q)) {
			t.Errorf("%q filoyu açıkça istemeli", q)
		}
	}
	if !clearsServiceSet(normalizeGuidedMsg(rankFleetAsk)) {
		t.Error("filo önerisi çipi filoyu açıkça istemeli")
	}
	if got := rankSuggestions(guidedRoute{TeamDefault: true}, []string{"a", "b", "c"}); strings.Join(got, "|") != rankFleetAsk+"|a|b" {
		t.Errorf("öneriler: %q", got)
	}
}

// ── 5. öneri çipi (SAF) ─────────────────────────────────────────────────

func TestOfferChipRules(t *testing.T) {
	svcs := []string{"svc-01", "svc-02", "svc-03"}
	ans := "Oranca en kötüsü svc-02; svc-01 de sayıca önde. İstersen svc-02'nin hangi endpoint'te hata aldığına bakayım mı?"
	if got := offerNamedService(ans, svcs); got != "svc-02" {
		t.Fatalf("öneri cümlesindeki servis: %q", got)
	}
	if got := offerNamedService("İstersen svc-01 ve svc-02 hatalarına bakayım.", svcs); got != "" {
		t.Fatalf("iki ad → özne yok: %q", got)
	}
	o := detectOfferExt(ans, "", time.Now())
	if o == nil || o.Kind != "errors" {
		t.Fatalf("tanınan öneri: %+v", o)
	}
	o.Service = "svc-02"
	if got := offerChipLabelTR(o); got != "Evet, svc-02 hatalarına bak" {
		t.Errorf("etiket %q", got)
	}
	if got := offerChipLabelTR(&chatOffer{Kind: "logs"}); got != "Evet, logları göster" {
		t.Errorf("öznesiz etiket %q", got)
	}
	if got := offerChipLabelTR(&chatOffer{Kind: offerKindWindow, RangeS: 86400}); got != "Evet, son 1 güne bak" {
		t.Errorf("pencere etiketi %q", got)
	}
	if offerChipLabelTR(&chatOffer{Kind: "bilinmeyen"}) != "" || offerChipLabelTR(nil) != "" {
		t.Error("tanınmayan öneri çip almaz")
	}
	if detectOfferExt("İstersen başka bir konuya geçelim.", "", time.Now()) != nil {
		t.Error("türsüz öneri tanınmamalı")
	}
	// Başa eklenir; soru çipi tavanı 3.
	m := map[string]any{"followups": []chatFollowup{{Text: "q1"}, {Text: "q2"}, {Text: "q3"}, {Text: "lnk", Href: "/x"}}, "suggestions": []string{"q1"}}
	withOfferChip(m, o)
	fu := m["followups"].([]chatFollowup)
	if len(fu) != 4 || fu[0].Kind != fuKindOffer || fu[0].Text != offerAcceptText || fu[1].Text != "q1" || fu[2].Text != "q2" || fu[3].Href != "/x" {
		t.Fatalf("çipler: %+v", fu)
	}
	if !isOfferAccept(normalizeGuidedMsg(offerAcceptText)) {
		t.Fatal("çipin metni kabul ifadesi olmalı (yazıyla 'evet' ile aynı yol)")
	}
	empty := map[string]any{"suggestions": []string{"s1"}}
	withOfferChip(empty, o)
	if fu := empty["followups"].([]chatFollowup); len(fu) != 1 || empty["suggestions"].([]string)[0] != "s1" {
		t.Fatalf("followups yokken öneriler korunur: %+v", empty)
	}
	none := map[string]any{}
	withOfferChip(none, nil)
	if _, ok := none["followups"]; ok {
		t.Fatal("öneri yoksa çip yok")
	}
}

// ── gerçek handler (sahte depo okumaları + sahte model) ─────────────────

const (
	raTeam = "team-orion"
	raUID  = "u-ra"
	raConv = "conv-rank-answer"
	raQ    = "Şu an en sorunlu servisler hangileri?"
	// raA — modelin tek cümlesi + öneri (son cümle).
	raA = "Oranca en kötüsü svc-05, sayıca svc-01 önde. İstersen svc-05'in hangi endpoint'te hata aldığına bakayım mı?"
)

var (
	raFleet    = []string{"svc-01", "svc-02", "svc-03", "svc-04", "svc-05", "svc-06", "svc-07", "svc-08", "svc-09", "svc-10"}
	raTeamSvcs = []string{"svc-01", "svc-02", "svc-03", "svc-04", "svc-05", "svc-06", "svc-07", "svc-08"}
	// ekran: dün 4 saatlik mutlak aralık (15:37 → 19:37 UTC).
	raFrom = time.Date(2026, 12, 3, 15, 37, 0, 0, time.UTC).UnixMilli()
	raTo   = time.Date(2026, 12, 3, 19, 37, 0, 0, time.UTC).UnixMilli()
)

// raTopCalls — sahte sıralama okumasının gördüğü servis süzgeçleri.
type raTopCalls struct {
	mu    sync.Mutex
	svcs  [][]string
	calls int
}

func (c *raTopCalls) last() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.svcs) == 0 {
		return []string{"<çağrı yok>"}
	}
	return c.svcs[len(c.svcs)-1]
}

func installRankReads(t *testing.T) *raTopCalls {
	t.Helper()
	rec := &raTopCalls{}
	teamBundleReadsSeam = &teamBundleReads{
		Names: func(context.Context, string) ([]string, int, error) { return raTeamSvcs, 0, nil },
		RED: func(_ context.Context, svcs []string, _, _ time.Time) ([]chstore.ServiceSummary, error) {
			return raRED(svcs), nil
		},
		Axis: func(context.Context, string) string { return teamAxisOwner },
		Top: func(_ context.Context, _, _ time.Time, svcs []string, limit int) ([]chstore.ErrorRank, error) {
			rec.mu.Lock()
			rec.svcs = append(rec.svcs, append([]string(nil), svcs...))
			rec.calls++
			rec.mu.Unlock()
			in := map[string]bool{}
			for _, s := range svcs {
				in[s] = true
			}
			var out []chstore.ErrorRank
			for i, n := range raFleet {
				if len(svcs) > 0 && !in[n] {
					continue
				}
				r := chstore.ErrorRank{Name: n, Errors: uint64(60000 / (i + 1)), Spans: uint64(200000 / (i + 1))}
				if n == "svc-05" {
					r.Spans = 24000 // oranca en kötü
				}
				out = append(out, r)
			}
			if len(out) > limit {
				out = out[:limit]
			}
			return out, nil
		},
	}
	userScopeServicesSeam = func(team string) []string {
		if team == raTeam {
			return raTeamSvcs
		}
		return nil
	}
	t.Cleanup(func() { teamBundleReadsSeam, userScopeServicesSeam = nil, nil })
	return rec
}

func raRig(t *testing.T, reply func(n int) (int, map[string]any)) (*Server, *splitLLM, *raTopCalls) {
	t.Helper()
	l := newSplitLLM(t, func(_ string, n int, _ map[string]any) (int, map[string]any) { return reply(n) })
	s, mc := newLoopTestServer(t, &loopLLM{srv: l.srv}, raUID)
	s.copilot.SetIntentClassify(copilot.IntentOff)
	names, _ := json.Marshal(raFleet)
	mc.m["copilot:guided:svcnames"] = names
	mc.m["copilot:guided:teamcat:v2"] = []byte(`[{"team":"` + raTeam + `","services":8,"owner":8}]`)
	setCosreV2(t, s, true)
	setLoopFirst(t, chstore.CosreLoopFirstAll)
	return s, l, installRankReads(t)
}

// raReply — 0: top_errors (servissiz), sonra modelin cevabı.
func raReply(answer string) func(int) (int, map[string]any) {
	return func(n int) (int, map[string]any) {
		if n == 0 {
			return 200, toolCallMsg([2]string{mcptools.LFTopErrorsName, `{"breakdown":"services"}`})
		}
		return 200, answerMsg(answer)
	}
}

type raAsk struct {
	q, tz string
	team  bool
	prior []map[string]any
}

func raPost(t *testing.T, s *Server, a raAsk) string {
	t.Helper()
	cx := map[string]any{"conversation": raConv, "rangeS": 14400, "toMs": raTo,
		"page": map[string]any{"page": "services", "path": "/services", "timeRange": map[string]any{"preset": "custom", "fromMs": raFrom, "toMs": raTo}}}
	if a.tz != "" {
		cx["tz"] = a.tz
	}
	if a.team {
		cx["userTeam"] = raTeam
	}
	msgs := append(append([]map[string]any(nil), a.prior...), map[string]any{"role": "user", "text": a.q})
	raw, _ := json.Marshal(map[string]any{"messages": msgs, "context": cx})
	r := httptest.NewRequest(http.MethodPost, "/api/cosre/v2/chat", bytes.NewReader(raw))
	ctx := auth.ContextWithClaims(context.Background(), &auth.Claims{UserID: raUID, Email: raUID + "@example.test", Role: auth.RoleViewer})
	r = r.WithContext(withCosreV2Loop(ctx))
	w := httptest.NewRecorder()
	s.copilotChatWith(w, r, v2ChatSink)
	return w.Body.String()
}

func raPart(t *testing.T, body, typ string) map[string]any {
	t.Helper()
	for _, p := range v2Parts(t, body) {
		if p["type"] == typ {
			d, _ := p["data"].(map[string]any)
			return d
		}
	}
	return nil
}

func raFollowups(t *testing.T, body string) (kinds, labels, texts []string, sugg []string) {
	t.Helper()
	d := raPart(t, body, "data-followups")
	if d == nil {
		return nil, nil, nil, nil
	}
	fu, _ := d["followups"].([]any)
	for _, f := range fu {
		m, _ := f.(map[string]any)
		k, _ := m["kind"].(string)
		l, _ := m["label"].(string)
		x, _ := m["text"].(string)
		kinds, labels, texts = append(kinds, k), append(labels, l), append(texts, x)
	}
	for _, s := range d["suggestions"].([]any) {
		sugg = append(sugg, s.(string))
	}
	return
}

// systemPrompt — modele giden ilk isteğin sistem mesajı.
func raSystem(t *testing.T, l *splitLLM) string {
	t.Helper()
	var body map[string]any
	_ = json.Unmarshal(l.bodies()[0], &body)
	msgs, _ := body["messages"].([]any)
	var b strings.Builder
	for _, m := range msgs {
		mm, _ := m.(map[string]any)
		if mm["role"] == "system" {
			s, _ := mm["content"].(string)
			b.WriteString(s)
		}
	}
	return b.String()
}

// Kapsamlı kullanıcı + İstanbul dilimi: sıralama takımın servisleri üzerinden,
// tablo sunucu yazımı, model tek cümle; anlatım satırı yerel saat ve "sen";
// modele giden ekran bağlamı dilim adlı; öneri çipi önde, "Tüm filoda" önerisi.
func TestRankAnswerTeamScopedLoopFirst(t *testing.T) {
	s, l, top := raRig(t, raReply(raA))
	body := raPost(t, s, raAsk{q: raQ, tz: "Europe/Istanbul", team: true})
	if got := strings.Join(top.last(), ","); got != strings.Join(raTeamSvcs, ",") {
		t.Fatalf("sıralama takım süzgeciyle çağrılmalı, gelen %q\n%s", got, body)
	}
	ans := v2Answer(t, body)
	if !strings.HasPrefix(ans, "Oranca en kötüsü svc-05, sayıca svc-01 önde.") {
		t.Fatalf("cevap modelin cümlesiyle başlamalı:\n%s", ans)
	}
	for _, w := range []string{
		"**En çok hata veren servisler** — team-orion takımının servisleri (takım kapsamın)",
		"| svc-05 | **%50.00** |", "| svc-01 |", "Tümü: [Servisler · team-orion](/services?ownerTeam=team-orion)",
	} {
		if !strings.Contains(ans, w) {
			t.Errorf("cevapta %q yok:\n%s", w, ans)
		}
	}
	seen := modelSawToolResult(t, l)
	if strings.Contains(seen, "| svc-") || !strings.Contains(seen, "TEKRAR YAZMA") || !strings.Contains(seen, `"team":"team-orion"`) ||
		!strings.Contains(seen, "kapsam: team-orion takımının servisleri (takım kapsamın)") {
		t.Errorf("modele tablo değil kısa hâl + takım kapsamı gitmeli:\n%s", seen)
	}
	nar := raPart(t, body, "data-narration")
	if c, _ := nar["context"].(string); c != "Servisler sayfasındasın, 03.12 18:37 → 03.12 22:37 aralığına bakıyorsun." {
		t.Errorf("anlatım satırı yerel saat + 'sen' olmalı: %q", c)
	}
	if sys := raSystem(t, l); !strings.Contains(sys, "2026-12-03 22:37 (Europe/Istanbul)'de BİTİYOR") || strings.Contains(sys, "19:37 UTC") {
		t.Errorf("modele giden ekran bağlamı yerel + dilim adlı olmalı:\n%s", sys)
	}
	if !strings.Contains(body, `"label":"pencere: 03.12 22:37'de bitiyor"`) {
		t.Error("adım etiketi yerel saat olmalı")
	}
	kinds, labels, texts, sugg := raFollowups(t, body)
	if len(kinds) == 0 || kinds[0] != fuKindOffer || labels[0] != "Evet, svc-05 hatalarına bak" || texts[0] != offerAcceptText {
		t.Fatalf("öneri çipi başta olmalı: %v %v %v", kinds, labels, texts)
	}
	if len(sugg) == 0 || sugg[0] != rankFleetAsk || len(sugg) > rankSuggestMax {
		t.Errorf("öneriler: ilk 'Tüm servislerde…', en çok 3: %q", sugg)
	}
}

// "tüm filo" deyince süzgeçsiz; cevap filoyu söyler.
func TestRankAnswerFleetAsked(t *testing.T) {
	s, l, top := raRig(t, raReply(raA))
	body := raPost(t, s, raAsk{q: "Tüm filoda şu an en sorunlu servisler hangileri?", tz: "UTC", team: true})
	if got := top.last(); len(got) != 0 {
		t.Fatalf("filo sorusu süzgeçsiz olmalı: %q", got)
	}
	if ans := v2Answer(t, body); !strings.Contains(ans, "**En çok hata veren servisler** — tüm servisler, 03.12 15:37 → 03.12 19:37;") {
		t.Fatalf("filo başlığı:\n%s", ans)
	}
	if seen := modelSawToolResult(t, l); !strings.Contains(seen, "kapsam: tüm servisler") {
		t.Errorf("modele filo kapsamı gitmeli:\n%s", seen)
	}
	nar := raPart(t, body, "data-narration")
	if c, _ := nar["context"].(string); c != "Servisler sayfasındasın, 03.12 15:37 → 03.12 19:37 aralığına bakıyorsun." {
		t.Errorf("UTC bağlamında anlatım satırı: %q", c)
	}
}

// Kapsamsız kullanıcı (userTeam yok, kimlikten takım okunamıyor): filo.
func TestRankAnswerUnscopedStaysFleet(t *testing.T) {
	s, _, top := raRig(t, raReply(raA))
	raPost(t, s, raAsk{q: raQ, tz: "UTC"})
	if got := top.last(); len(got) != 0 {
		t.Fatalf("kapsamsız kullanıcıda filo: %q", got)
	}
}

// Hitap: kullanıcı "siz" yazınca sunucu satırı "siz".
func TestRankAnswerAddressSiz(t *testing.T) {
	s, _, _ := raRig(t, raReply(raA))
	body := raPost(t, s, raAsk{q: "Şu an en sorunlu servisler hangileri, bakar mısınız?", tz: "UTC", team: true})
	nar := raPart(t, body, "data-narration")
	if c, _ := nar["context"].(string); c != "Servisler sayfasındasınız, 03.12 15:37 → 03.12 19:37 aralığına bakıyorsunuz." {
		t.Errorf("siz tercihi: %q", c)
	}
}

// Model hata verince tablo yine çıkar (sunucu notu + ek).
func TestRankAnswerModelErrorStillShowsTable(t *testing.T) {
	s, _, _ := raRig(t, func(n int) (int, map[string]any) {
		if n == 0 {
			return raReply(raA)(0)
		}
		return http.StatusBadRequest, nil
	})
	ans := v2Answer(t, raPost(t, s, raAsk{q: raQ, tz: "Europe/Istanbul", team: true}))
	if !strings.HasPrefix(ans, lfTailFailNoteTR) || !strings.Contains(ans, "| svc-05 |") || !strings.Contains(ans, "Tümü: [Servisler · team-orion]") {
		t.Fatalf("model hatasında tablo çıkmalı:\n%s", ans)
	}
}

// Tanınmayan öneri çip almaz; tanınan önerinin çipi "evet" turunu öneriyle yürütür.
func TestRankAnswerOfferChipAcceptAndUnknown(t *testing.T) {
	s, _, _ := raRig(t, raReply("Oranca en kötüsü svc-05. İstersen başka bir konuya geçelim."))
	body := raPost(t, s, raAsk{q: raQ, tz: "UTC", team: true})
	if kinds, _, _, _ := raFollowups(t, body); len(kinds) > 0 && kinds[0] == fuKindOffer {
		t.Fatalf("tanınmayan öneriye çip uydurulmamalı: %v", kinds)
	}

	s2, l2, _ := raRig(t, func(n int) (int, map[string]any) {
		switch n {
		case 0:
			return raReply(raA)(0)
		case 1:
			return 200, answerMsg(raA)
		}
		return 200, answerMsg("svc-05 hatalarına baktım.")
	})
	first := raPost(t, s2, raAsk{q: raQ, tz: "UTC", team: true})
	_, _, texts, _ := raFollowups(t, first)
	if len(texts) == 0 || texts[0] != offerAcceptText {
		t.Fatalf("öneri çipi yok: %v", texts)
	}
	prior := []map[string]any{{"role": "user", "text": raQ}, {"role": "assistant", "text": v2Answer(t, first)}}
	second := raPost(t, s2, raAsk{q: texts[0], tz: "UTC", team: true, prior: prior})
	var last map[string]any
	_ = json.Unmarshal(l2.bodies()[len(l2.bodies())-1], &last)
	if q := lastUserContent(last); q != "svc-05 hatalarına bak" {
		t.Fatalf("çip kabul turu öneriyi yürütmeli (yazıyla 'evet' ile aynı yol); modele giden %q\n%s", q, second)
	}
	if !strings.Contains(second, "öneri yürütülüyor: svc-05 hataları") {
		t.Error("öneri yürütme adımı görünmeli")
	}
}

// ── gösterim fikstürü ───────────────────────────────────────────────────

func raWriteOrCompare(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join(rankAnswerFixtureDir, name)
	if *updateRankAnswerFixtures {
		if err := os.MkdirAll(rankAnswerFixtureDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("fikstür okunamadı (-update-rank-answer ile üret): %v", err)
	}
	if string(want) != got {
		t.Fatalf("%s gerçek çıktıdan farklı — -update-rank-answer ile yenile:\n%s", name, got)
	}
}

// raVolatile — durumun güncelleme damgası (koşudan koşuya değişir).
var raVolatile = regexp.MustCompile(`"updatedAt":[0-9]+`)

func raNormalize(body string) string {
	return raVolatile.ReplaceAllString(normalizeTeamBody(body), `"updatedAt":0`)
}

// TestRankAnswerDemoFixtures — kapsamlı kullanıcının sıralama turu (İstanbul
// dilimi, dünkü ekran aralığı) ve model hatası: v2 akış gövdeleri GERÇEK
// handler'dan. -update-rank-answer yeniden yazar.
func TestRankAnswerDemoFixtures(t *testing.T) {
	s, _, _ := raRig(t, raReply(raA))
	ok := raNormalize(raPost(t, s, raAsk{q: raQ, tz: "Europe/Istanbul", team: true}))
	s2, _, _ := raRig(t, func(n int) (int, map[string]any) {
		if n == 0 {
			return raReply(raA)(0)
		}
		return http.StatusBadRequest, nil
	})
	fail := raNormalize(raPost(t, s2, raAsk{q: raQ, tz: "Europe/Istanbul", team: true}))
	raWriteOrCompare(t, "loop_first.sse", ok)
	raWriteOrCompare(t, "loop_first_model_error.sse", fail)
	if strings.Contains(ok+fail, "UTC aralığına") {
		t.Error("fikstürde UTC anlatım satırı kalmamalı")
	}
}
