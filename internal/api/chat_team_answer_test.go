package api

// chat_team_answer_test.go — v0.10.2543 (operatör 2026-12-04): "Takımımın
// servisleri nasıl?" cevabı döngü-önce yolda. Kilitlenenler: guided (v1)
// ekinin baytı aynı; v2 eki hüküm satırı + yalnız sapan değer vurgusu;
// döngü-önce turda ek SUNUCU YAZIMIYLA cevabın arkasında (model tek cümle
// yazsa da bütün satırlar + "+N servis daha"), araç sonucu tavanı onu kesmez,
// modele yalnız kısa hâli gider, model hata verince ek yine çıkar, doğrulayıcı
// eki işaretlemez; gösterim fikstürü gerçek handler'dan. Adlar sentetik.

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/cosre/uistream"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

var updateTeamAnswerFixtures = flag.Bool("update-team-answer", false, "takım cevabı fikstürlerini yeniden yaz")

const teamAnswerFixtureDir = "testdata/cosre_team_answer"

// taGroups — sabit iki exception grubu (sentetik).
func taGroups(at time.Time) exceptionGroupsEvidence {
	return exceptionGroupsEvidence{LookbackS: 86400, at: at, More: 2, Groups: []exGroupLine{
		{Fingerprint: "fp-a1", Type: "java.lang.IllegalStateException", Services: []string{"svc-alpha"}, Occurrences: 1240,
			LastSeen: at.Add(-4 * time.Minute).UnixNano(), Priority: "P2", Href: "/problems?exc=fp-a1"},
		{Fingerprint: "fp-b2", Type: "java.net.SocketTimeoutException", Services: []string{"svc-bravo", "svc-charlie"}, ServiceCount: 3,
			Occurrences: 87, LastSeen: at.Add(-40 * time.Minute).UnixNano(), Href: "/problems?exc=fp-b2"},
	}}
}

// taV1View — v1 (guided, cosre_v2 kapalı) ekinin sabit girdisi.
func taV1View() teamOverviewView {
	at := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	v := toView(toRows(18), taGroups(at))
	v.Team, v.Exc.Team = "team-orion", "team-orion"
	v.ServicesHref, _ = teamServicesPageHref("team-orion", teamAxisOwner)
	v.Exc.PageHref, _ = exceptionsPageTeamHref("team-orion", teamAxisOwner, "", false)
	return v
}

func taWriteOrCompare(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join(teamAnswerFixtureDir, name)
	if *updateTeamAnswerFixtures {
		if err := os.MkdirAll(teamAnswerFixtureDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("fikstür okunamadı (-update-team-answer ile üret): %v", err)
	}
	if stableClips(string(want)) != stableClips(got) {
		t.Fatalf("%s gerçek çıktıdan farklı — -update-team-answer ile yenile:\n%s", name, got)
	}
}

// stableClips — SAF: 2 KB'a kırpılmış araç sonucunun metnini sabit uzunluğa
// indirir (yalnız karşılaştırmada). Kırpma ham duration_ms'i de sayar: süre iki
// haneye çıkınca metnin sonu bir karakter kısalır, normalize süreyi 0 yapsa da.
func stableClips(body string) string {
	const keep = 1700 // rune; kırpılmış metin ~1.820, sürenin oynattığı pay birkaç bayt
	lines := strings.Split(body, "\n")
	for i, ln := range lines {
		raw, ok := strings.CutPrefix(ln, "data: ")
		if !ok || !strings.Contains(raw, `"type":"data-tool-result"`) {
			continue
		}
		var part map[string]any
		if json.Unmarshal([]byte(raw), &part) != nil {
			continue
		}
		data, _ := part["data"].(map[string]any)
		text, _ := data["text"].(string)
		if rs := []rune(text); data["truncated"] == true && len(rs) > keep {
			data["text"] = string(rs[:keep])
			b, _ := json.Marshal(part)
			lines[i] = "data: " + string(b)
		}
	}
	return strings.Join(lines, "\n")
}

// v1.0.32 — v1.0.31 Release kapısı yavaş makinede düştü: araç ≥10 ms sürünce
// kırpılan metnin sonu oynuyordu. Süre karşılaştırmayı bozmaz, metin değişikliği
// ise hâlâ yakalanır.
func TestTeamAnswerFixtureIgnoresToolDuration(t *testing.T) {
	line := func(ms int, text string) string {
		b, err := json.Marshal(map[string]any{"type": "data-tool-result", "id": "s2", "data": uistream.ToolResultData(map[string]any{
			"tool": "team_overview", "ok": true, "bytes": 2839, "durationMs": ms, "preview": text, "truncated": true})})
		if err != nil {
			t.Fatal(err)
		}
		return normalizeTeamBody("data: " + string(b))
	}
	text := strings.Repeat("servis satırı; ", 200)
	fast := line(3, text)
	if fast == line(12, text) {
		t.Fatal("düzenek kırılganlığı üretmiyor: kırpma süreden etkilenmedi")
	}
	for _, ms := range []int{0, 12, 340, 12000} {
		if stableClips(line(ms, text)) != stableClips(fast) {
			t.Errorf("%d ms karşılaştırmayı bozdu", ms)
		}
	}
	if stableClips(line(3, "x"+text)) == stableClips(fast) {
		t.Error("metin değişikliği yakalanmadı")
	}
}

// v1 ekinin ve kanıt notunun baytları: golden v0.10.2542 kodundan üretildi
// (bu sürümden önceki çıktı); cosre_v2 kapalıyken (Emph=false) aynı kalır.
func TestTeamAnswerGuidedV1BytesUnchanged(t *testing.T) {
	v := taV1View()
	got := fmt.Sprintf("--- tail ---\n%s\n--- evidence note ---\n%s", renderTeamOverviewTR(v), teamOverviewEvidenceTR(v))
	taWriteOrCompare(t, "guided_v1_tail.golden", got)
	if teamOverviewBriefTR(v) != "" {
		t.Error("v1'de modele hüküm satırı gitmemeli")
	}
}

// v2: ekin başında hüküm satırı; tabloda yalnız sapan değer kalın.
func TestTeamAnswerV2VerdictAndEmphasis(t *testing.T) {
	v := taV1View()
	v.Emph = true
	v.Rows = []chstore.ServiceSummary{
		{Name: "svc-alpha", ErrorRate: 6.5, ErrorCount: 65, SpanCount: 1000, P99Ms: 900},
		{Name: "svc-bravo", ErrorRate: 1.0, ErrorCount: 10, SpanCount: 1000, P99Ms: 2400},
		{Name: "svc-charlie", ErrorRate: 0.4, ErrorCount: 4, SpanCount: 1000, P99Ms: 120},
	}
	v.Total, v.ReadSvcs, v.Trimmed = 4, 4, 0
	sum := &teamSummary{ProblemsOK: true}
	teamSummaryFromProblems(sum, []chstore.Problem{
		{ID: "p1", RuleID: "anomaly:svc-alpha:error_rate", Service: "svc-alpha", Metric: "error_rate", Priority: "P1"},
		{ID: "p2", RuleID: chstore.RuleSvcSlowdownPrefix + "svc-bravo", Service: "svc-bravo", Metric: "p99_ms", Priority: "P2"},
	}, false)
	v.Sum = sum
	out := renderTeamOverviewTR(v)
	wantVerdict := "**Özet:** 4 servis · hata oranı %1 ve üstü olan: 2 · açık Problem: 2 (P1: 1, P2: 1, P3: 0) · hata Problem'i olan servis: 1 · yavaşlık Problem'i olan servis: 1\n"
	if !strings.HasPrefix(out, "\n\n"+wantVerdict) {
		t.Fatalf("hüküm satırı:\n%s", out)
	}
	for _, row := range []string{
		"| svc-alpha | **%6.50** | 65 | 1,000 | 900 ms |",
		"| svc-bravo | **%1.00** | 10 | 1,000 | **2400 ms** |",
		"| svc-charlie | %0.40 | 4 | 1,000 | 120 ms |",
	} {
		if !strings.Contains(out, row) {
			t.Errorf("satır %q yok:\n%s", row, out)
		}
	}
	brief := teamOverviewBriefTR(v)
	if !strings.HasPrefix(brief, "Özet (sunucu hesabı): 4 servis · ") || strings.Contains(brief, "**") {
		t.Errorf("modele giden hüküm düz metin olmalı: %q", brief)
	}
	// Okunamayan Problem bölümü: parça yazılmaz (sıfır sanılmaz).
	v.Sum = &teamSummary{ProblemsOK: false}
	if got := strings.Join(teamOverviewVerdictParts(v), " · "); strings.Contains(got, "Problem") {
		t.Errorf("okunamayan Problem bölümü hükme girdi: %q", got)
	}
	v.Rows, v.Sum = nil, nil
	if got := teamOverviewVerdictParts(v); len(got) != 1 || got[0] != "4 servis" {
		t.Errorf("veri yokken yalnız servis sayısı: %q", got)
	}
}

// Hata oranı sapma eşiği ürünün tek tanımıyla aynı (FE errorTone).
func TestTeamErrToneMatchesFrontend(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "frontend", "src", "lib", "format", "tone.ts"))
	if err != nil {
		t.Skipf("tone.ts okunamadı: %v", err)
	}
	if !strings.Contains(string(b), fmt.Sprintf("if (pct >= %g) return 'warn';", teamErrTonePct)) {
		t.Fatalf("teamErrTonePct=%g FE errorTone 'warn' eşiğiyle aynı değil", teamErrTonePct)
	}
}

// Ek toplayıcısı: aynı anahtar bir kez, tavan ve "+N ek daha" dürüstlüğü.
func TestLoopFirstTailsDedupAndCap(t *testing.T) {
	var x lfTails
	mk := func(key, body string) lfOut { return lfOut{tail: "\n\n" + body, tailKey: key} }
	x.add(mk("a", "A"))
	x.add(mk("a", "A tekrar"))
	x.add(lfOut{tailKey: "boş"})
	x.add(mk("b", "B"))
	x.add(mk("c", "C"))
	x.add(mk("d", "D"))
	got := x.text()
	if !strings.HasPrefix(got, "\n\nA\n\nB\n\nC\n\n_+1 ek daha") || strings.Contains(got, "tekrar") || strings.Contains(got, "\n\nD") {
		t.Fatalf("ekler: %q", got)
	}
	var big lfTails
	big.add(mk("x", strings.Repeat("x", lfTailMaxBytes)))
	if big.text() != "" || big.dropped != 1 {
		t.Fatalf("bayt tavanı: %q %d", big.text(), big.dropped)
	}
	if (&lfTails{}).text() != "" {
		t.Fatal("boş toplayıcı metin üretmemeli")
	}
}

// Dikiş: ek modelin bölgesinden ayrılır.
func TestSplitServerTail(t *testing.T) {
	h, tl, p := splitServerTail("model.\n\nEK", "\n\nEK")
	if h != "model." || tl != "\n\nEK" || p != "" {
		t.Fatalf("%q %q %q", h, tl, p)
	}
	if h, tl, _ := splitServerTail("model.", "\n\nEK"); h != "model." || tl != "" {
		t.Fatal("ek yoksa bütün metin baş")
	}
	if got := serverTailHrefs("[a](/services?ownerTeam=x) · [b](/problems?exc=fp)"); strings.Join(got, " ") != "/services?ownerTeam=x /problems?exc=fp" {
		t.Fatalf("hrefs: %q", got)
	}
}

// ── gerçek handler (sahte depo okumaları) ───────────────────────────────

const (
	taTeam = "team-orion"
	taQ    = "team-orion takımının servisleri nasıl?"
	taA    = "En kötü servis svc-01, hata oranı %12; takımın tek P1 Problem'i de bu serviste."
	// taAFlag — kanıtta olmayan değer taşıyan cümle (doğrulayıcı yalnız bunu işaretler).
	taAFlag = "En kötü servis svc-01, hata oranı %12; svc-01 için 1240 kez görülen bir hata grubu var."
	taUID   = "u-ta"
	taConv  = "conv-team-answer"
)

// taServices — n sentetik servis; RED satırı ilk n-3'ünde (3 sessiz).
func taServices(n int) ([]string, []chstore.ServiceSummary) {
	names := make([]string, 0, n)
	var rows []chstore.ServiceSummary
	for i := 1; i <= n; i++ {
		name := fmt.Sprintf("svc-%02d", i)
		names = append(names, name)
		if i <= n-3 {
			rate := math.Round(1200/math.Pow(float64(i), 1.3)) / 100 // %12, %4.87, %2.88 … sapma birkaç serviste
			p99 := float64(100 + 10*i)
			if i == 3 {
				p99 = 2400 // gecikme ailesinden açık Problem'i olan servis
			}
			rows = append(rows, chstore.ServiceSummary{Name: name, ErrorRate: rate, ErrorCount: uint64(rate * 10), SpanCount: 1000, P99Ms: p99})
		}
	}
	return names, rows
}

// installTeamReads — takım demetinin okumalarını sahteyle değiştirir.
func installTeamReads(t *testing.T, n int) {
	t.Helper()
	names, rows := taServices(n)
	teamBundleReadsSeam = &teamBundleReads{
		Names: func(context.Context, string) ([]string, int, error) { return names, 0, nil },
		RED: func(context.Context, []string, time.Time, time.Time) ([]chstore.ServiceSummary, error) {
			out := append([]chstore.ServiceSummary(nil), rows...)
			mcptools.SortServicesByErrorRate(out)
			return out, nil
		},
		Summary: func(context.Context, string, []string, string, time.Time, time.Time) teamSummary {
			sum := teamSummary{DeploysOK: true, ExceptionsOK: true}
			teamSummaryFromProblems(&sum, []chstore.Problem{
				{ID: "p1", RuleID: "anomaly:svc-01:error_rate", Service: "svc-01", Metric: "error_rate", Priority: "P1"},
				{ID: "p2", RuleID: chstore.RuleSvcSlowdownPrefix + "svc-03", Service: "svc-03", Metric: "p99_ms", Priority: "P2"},
				{ID: "p3", RuleID: "anomaly:svc-07:error_rate", Service: "svc-07", Metric: "error_rate", Priority: "P3"},
			}, false)
			return sum
		},
		Axis: func(context.Context, string) string { return teamAxisOwner },
		Exceptions: func(_ context.Context, _ string, in teamExcInput, _, _ time.Time, _ int) teamExcView {
			// Sabit saat: fikstürde mutlak zaman damgası koşudan koşuya değişmesin.
			v := teamExcView{Team: in.Team, Services: len(in.Services), Axis: in.Axis, Ev: taGroups(time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC))}
			v.Ev.Groups[0].Services, v.Ev.Groups[1].Services = []string{"svc-01"}, []string{"svc-02", "svc-04"}
			v.PageHref, _ = exceptionsPageTeamHref(in.Team, in.Axis, "", false)
			return v
		},
	}
	t.Cleanup(func() { teamBundleReadsSeam = nil })
}

// taRig — sahte model (n. çağrı → durum kodu + mesaj) ve döngü-önce açık sunucu.
func taRig(t *testing.T, services int, reply func(n int) (int, map[string]any)) (*Server, *splitLLM) {
	t.Helper()
	l := newSplitLLM(t, func(_ string, n int, _ map[string]any) (int, map[string]any) { return reply(n) })
	s, mc := newLoopTestServer(t, &loopLLM{srv: l.srv}, taUID)
	s.copilot.SetIntentClassify(copilot.IntentOff)
	mc.m["copilot:guided:teamcat:v2"] = []byte(`[{"team":"` + taTeam + `","services":25,"owner":25}]`)
	setCosreV2(t, s, true)
	setLoopFirst(t, chstore.CosreLoopFirstAll)
	installTeamReads(t, services)
	return s, l
}

func taPost(t *testing.T, s *Server) string {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"messages": []map[string]any{{"role": "user", "text": taQ}}, "context": map[string]any{"conversation": taConv}})
	r := httptest.NewRequest(http.MethodPost, "/api/cosre/v2/chat", bytes.NewReader(raw))
	ctx := auth.ContextWithClaims(context.Background(), &auth.Claims{UserID: taUID, Email: taUID + "@example.test", Role: auth.RoleViewer})
	r = r.WithContext(withCosreV2Loop(ctx))
	w := httptest.NewRecorder()
	s.copilotChatWith(w, r, v2ChatSink)
	return w.Body.String()
}

func taToolCall(n int) (int, map[string]any) { return taToolCallWith(taA)(n) }

func taToolCallWith(answer string) func(int) (int, map[string]any) {
	return func(n int) (int, map[string]any) {
		if n == 0 {
			return 200, toolCallMsg([2]string{mcptools.LFTeamOverviewName, `{"team":"` + taTeam + `"}`})
		}
		return 200, answerMsg(answer)
	}
}

// v2Answer — otoriter cevap metni: akıştaki SON metin bloğu (answer olayı
// taslağı geri alıp kendi bloğunu yazar).
func v2Answer(t *testing.T, body string) string {
	t.Helper()
	var cur strings.Builder
	last := ""
	for _, p := range v2Parts(t, body) {
		switch p["type"] {
		case "text-start":
			cur.Reset()
		case "text-delta":
			s, _ := p["delta"].(string)
			cur.WriteString(s)
		case "text-end":
			last = cur.String()
		}
	}
	return last
}

// modelSawToolResult — modele giden ikinci istekteki araç sonucu içeriği.
func modelSawToolResult(t *testing.T, l *splitLLM) string {
	t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, raw := range l.raw[1:] {
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		msgs, _ := body["messages"].([]any)
		for _, m := range msgs {
			mm, _ := m.(map[string]any)
			if mm["role"] == "tool" {
				s, _ := mm["content"].(string)
				return s
			}
		}
	}
	t.Fatal("modele araç sonucu gitmedi")
	return ""
}

// Pin: model tek cümle yazsa da kullanıcıya giden cevap tablonun bütün
// satırlarını (tavana kadar) ve "+N servis daha" satırını taşır; 25 servisli
// takımda araç sonucu tavanı tabloyu kesmez; modele ek değil kısa hâli gider;
// doğrulayıcı eki işaretlemez; seçici çipler ve linkler guided'daki gibi.
func TestTeamAnswerLoopFirstServerTail(t *testing.T) {
	s, l := taRig(t, 25, taToolCallWith(taAFlag))
	body := taPost(t, s)
	ans := v2Answer(t, body)
	if !strings.Contains(ans[:strings.Index(ans, "**Özet:**")], "1240 †") {
		t.Errorf("modelin kanıtsız değeri işaretlenmeli (doğrulayıcı açık):\n%s", ans)
	}
	if !strings.HasPrefix(ans, "En kötü servis svc-01, hata oranı %12;") {
		t.Fatalf("cevap modelin cümlesiyle başlamalı:\n%s", ans)
	}
	for i := 1; i <= teamOverviewListMax; i++ {
		if !strings.Contains(ans, fmt.Sprintf("| svc-%02d |", i)) {
			t.Errorf("tablo satırı svc-%02d yok", i)
		}
	}
	for _, w := range []string{"**Özet:** 25 servis · ", "+10 servis daha (7 tanesi daha düşük hata oranlı, 3 tanesi bu pencerede span üretmedi). Tümü: [Servisler · team-orion](/services?ownerTeam=team-orion)",
		"**Son exception grupları**", "[Exceptions/Errors'ta aç · team-orion](/problems?owner=team-orion&s_exception-inbox-v2=lastSeen.desc)",
		"**" + teamOverviewClosingQ + "**", "1,240 oluşum"} {
		if !strings.Contains(ans, w) {
			t.Errorf("cevapta %q yok:\n%s", w, ans)
		}
	}
	tailStart := strings.Index(ans, "**Özet:**")
	if tailStart < 0 || strings.Contains(ans[tailStart:], "†") {
		t.Errorf("ek doğrulayıcıda işaretlenmemeli:\n%s", ans)
	}
	seen := modelSawToolResult(t, l)
	if strings.Contains(seen, "| svc-") || strings.Contains(seen, teamOverviewClosingQ+"** Alttaki") {
		t.Errorf("ek modele gitmemeli:\n%s", seen)
	}
	if !strings.Contains(seen, `"server_tail":"Özet (sunucu hesabı): 25 servis`) || !strings.Contains(seen, "TEKRAR YAZMA") {
		t.Errorf("modele kısa hâl + KURAL gitmeli:\n%s", seen)
	}
	for _, w := range []string{teamPickHealthLabel, teamPickExcLabel} {
		if !strings.Contains(body, w) {
			t.Errorf("seçici çip %q yok", w)
		}
	}
	if !strings.Contains(body, "svc-01 · Overview") {
		t.Error("guided cevap linkleri (en kötü servis Overview) yok")
	}
}

// Model nihai cevabı üretemezse okunan ek yine çıkar: hata cümlesi yerine
// tek satırlık not + tablo.
func TestTeamAnswerLoopFirstModelErrorStillShowsTail(t *testing.T) {
	s, _ := taRig(t, 25, func(n int) (int, map[string]any) {
		if n == 0 {
			return taToolCall(0)
		}
		return http.StatusBadRequest, nil
	})
	body := taPost(t, s)
	ans := v2Answer(t, body)
	if !strings.HasPrefix(ans, lfTailFailNoteTR) || !strings.Contains(ans, "| svc-15 |") || !strings.Contains(ans, teamOverviewClosingQ) {
		t.Fatalf("model hatasında ek çıkmalı:\n%s\n--- gövde ---\n%s", ans, body)
	}
}

// Ek yokken (takım dışı rota) hata yolu bugünkü gibi.
func TestLoopFirstFailAnswerNeedsTail(t *testing.T) {
	var lt *lfTurn
	if _, ok := lt.failAnswer(nil); ok {
		t.Fatal("nil toplayıcı")
	}
	lt = &lfTurn{}
	if _, ok := lt.failAnswer(nil); ok {
		t.Fatal("eksiz tur hata yoluna düşmeli")
	}
	lt.tails.add(lfOut{tail: "\n\nEK", tailKey: "k"})
	if _, ok := lt.failAnswer(context.Canceled); ok {
		t.Fatal("kullanıcı iptalinde cevap yazılmaz")
	}
	if txt, ok := lt.failAnswer(context.DeadlineExceeded); !ok || txt != lfTailFailNoteTR {
		t.Fatal("süre dolunca not + ek")
	}
}

// ── gösterim fikstürü (F) ──────────────────────────────────────────────

var volatileTeam = regexp.MustCompile(`"(winFromMs|winToMs|fromMs|toMs|from_ms|to_ms|ts|tsMs|updatedAt)":[0-9]+`)

// volatileRange — bağlantıların mutlak penceresi (range=custom:<ms>-<ms>).
var volatileRange = regexp.MustCompile(`range=custom:[0-9]+-[0-9]+`)

func normalizeTeamBody(body string) string {
	body = volatileTeam.ReplaceAllStringFunc(normalizeV2Body(body), func(m string) string {
		return m[:strings.Index(m, ":")] + ":0"
	})
	return volatileRange.ReplaceAllString(body, "range=custom:0-0")
}

// TestTeamAnswerDemoFixtures — döngü-önce takım turunun v2 akış gövdeleri
// GERÇEK handler'dan (sahte depo okumaları + sahte model); testdata'daki
// fikstürle karşılaştırılır. -update-team-answer yeniden yazar.
func TestTeamAnswerDemoFixtures(t *testing.T) {
	s, _ := taRig(t, 25, taToolCall)
	ok := normalizeTeamBody(taPost(t, s))
	s2, _ := taRig(t, 25, func(n int) (int, map[string]any) {
		if n == 0 {
			return taToolCall(0)
		}
		return http.StatusBadRequest, nil
	})
	fail := normalizeTeamBody(taPost(t, s2))
	taWriteOrCompare(t, "loop_first.sse", ok)
	taWriteOrCompare(t, "loop_first_model_error.sse", fail)
}
