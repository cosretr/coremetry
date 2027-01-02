package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	agentctx "github.com/cilcenk/coremetry/internal/ai/agent/context"
	"github.com/cilcenk/coremetry/internal/logstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

func TestFixedQuestionPlan(t *testing.T) {
	all := func(string) bool { return true }
	traces := &agentctx.PageContext{Page: "traces", Filters: []agentctx.PageFilter{
		{K: "status", Op: "=", V: []string{"error"}}, {K: "http.route", Op: "=", V: []string{"/orders"}}}}
	cases := []struct {
		name string
		in   subjectPrefetchIn
		tool string
		want []string
	}{
		{"açık problemler", subjectPrefetchIn{Question: "Açık problemlerin kök nedeni?"}, mcptools.LFProblemsName, []string{`"view":"root_cause"`}},
		{"elle yazan", subjectPrefetchIn{Question: "açık problemlerin kök nedeni ne"}, mcptools.LFProblemsName, []string{`"view":"root_cause"`}},
		{"takım servisleri", subjectPrefetchIn{Question: "Takımımın servisleri nasıl?", Team: "team-orion"}, mcptools.LFTeamOverviewName, []string{`"team":"team-orion"`, `"view":"services"`}},
		{"takım adıyla", subjectPrefetchIn{Question: "team-orion takımının en çok hata veren servisleri hangileri?", Team: "team-orion"}, mcptools.LFTeamOverviewName, []string{`"view":"top_errors"`}},
		{"takım hatalı", subjectPrefetchIn{Question: "Takımımın en hatalı servisleri?", Team: "team-orion"}, mcptools.LFTeamOverviewName, []string{`"view":"top_errors"`}},
		{"takım problemleri", subjectPrefetchIn{Question: "Takımımın açık problemleri?", Team: "team-orion"}, mcptools.LFTeamOverviewName, []string{`"view":"problems"`}},
		{"en yavaş servisler", subjectPrefetchIn{Question: "En yavaş servisler?"}, "list_services", nil},
		{"en sorunlu", subjectPrefetchIn{Question: "Şu an en sorunlu servisler hangileri?"}, mcptools.LFTopErrorsName, []string{`"breakdown":"services"`}},
		{"traces sayfası", subjectPrefetchIn{Question: "Bu penceredeki yavaş trace'lerin ortak noktası ne?", Page: traces, RangeS: 1800}, mcptools.FindTracesName,
			[]string{`"sort_by":"slowest"`, `"status":"error"`, `"key":"http.route"`, `"range_s":1800`}},
		// serbest sorular modele gider
		{"tek problem", subjectPrefetchIn{Question: "bu problemin kök nedeni ne"}, "", nil},
		{"takım bilinmiyor", subjectPrefetchIn{Question: "Takımımın servisleri nasıl?"}, "", nil},
		{"ek koşul", subjectPrefetchIn{Question: "en yavaş servislerin düne göre trafiği", Team: "team-orion"}, "", nil},
		{"takım gecikme", subjectPrefetchIn{Question: "takımımın en yavaş servisleri", Team: "team-orion"}, "", nil},
		{"yol tarifi", subjectPrefetchIn{Question: "açık problemleri nasıl kapatırım"}, "", nil},
	}
	for _, c := range cases {
		c.in.Offered = all
		tool, args, _ := subjectPrefetchPlan(c.in)
		if c.tool == "" {
			if f, ok := fixedQuestionPlan(c.in, "", 3600); ok {
				t.Errorf("%s: serbest soru önden okunmamalı: %+v", c.name, f)
			}
			continue
		}
		if tool != c.tool {
			t.Errorf("%s: araç %q, beklenen %q", c.name, tool, c.tool)
		}
		for _, w := range c.want {
			if !strings.Contains(string(args), w) {
				t.Errorf("%s: %s içinde %s yok", c.name, args, w)
			}
		}
	}
}

func TestNarrateOnlyFirstRound(t *testing.T) {
	plan := &v2LoopPlan{NarrateOnly: true}
	if p := v2Prepare(stepInput{V2: plan}); p.Ctx == nil || !strings.Contains(p.SystemAddendum, "OKUMA HAZIR") {
		t.Error("okuması hazır sorunun ilk turu araçsız anlatım olmalı")
	}
	if p := v2Prepare(stepInput{V2: plan, State: loopState{Round: 1}}); strings.Contains(p.SystemAddendum, "OKUMA HAZIR") {
		t.Error("sonraki tur serbest kalmalı")
	}
}

// Sayfanın listesini soran soru takım istemez; takım biçimli soru ister.
func TestPageQuestionNeedsNoTeam(t *testing.T) {
	c := teamScopeCtxFrom("", "", false, "", &agentctx.PageContext{Page: "traces"})
	if needsTeamScope(c, "Bu penceredeki yavaş trace'lerin ortak noktası ne?") {
		t.Error("Traces sayfasının sorusu takım sormamalı")
	}
	for _, q := range []string{"takımımın yavaş trace'leri", "servis sağlığı nasıl"} {
		if !needsTeamScope(c, q) {
			t.Errorf("%q takım istemeli", q)
		}
	}
	if !servicePicked(teamScopeCtx{Service: "orders-api"}, true) || servicePicked(teamScopeCtx{Service: "orders-api"}, false) {
		t.Error("karttan seçilen servis takım sorusunu kapatmalı")
	}
}

func TestTeamAnswerChipsCarryTeam(t *testing.T) {
	got := nextStepChips(nextStepIn{Called: []string{mcptools.LFTeamOverviewName}, Team: "team-orion"})
	if len(got) != 1 || got[0].Text != "team-orion takımının en çok hata veren servisleri hangileri?" {
		t.Errorf("çip takımı taşımalı: %+v", got)
	}
	if c := withTeamName([]chatFollowup{{Text: "Takımımın açık problemleri?"}}, "team-orion"); c[0].Text != "team-orion takımının açık problemleri?" {
		t.Errorf("takip çipi: %q", c[0].Text)
	}
}

func TestPastWindowLabelDatesBothEnds(t *testing.T) {
	now := time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC)
	to := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	if got := pastWindowLabelTR(86400, to.UnixMilli(), now, time.UTC); !strings.Contains(got, "01.01 00:00 → 02.01 00:00") {
		t.Errorf("bitiş günü yazılmalı: %q", got)
	}
}

// Takımın log istisnaları sorunun penceresiyle okunur, adım takımı söyler ve
// geçmiş pencere "son 1gün" diye yazılmaz.
func TestTeamLogExcAskedWindow(t *testing.T) {
	to := time.Now().Add(-9 * time.Hour).Truncate(time.Minute)
	from := to.Add(-24 * time.Hour)
	run := func(ctx context.Context, lf *fakeLogExcStore) (logExcOutcome, map[string]any) {
		s := &Server{logs: lf, cache: &ctxMemCache{m: map[string][]byte{}}}
		evs, emit := captureEmit()
		p := s.startLogExc(ctx, emit, teamLogExcScope(nil, nil, "team-orion", []string{"a-api", "b-api"}, "", from, to))
		o := p.wait()
		for _, e := range *evs {
			if m, ok := e.payload.(map[string]any); ok && m["tool"] == logExcTool {
				if raw, ok := m["args"].(string); ok {
					a := map[string]any{}
					_ = json.Unmarshal([]byte(raw), &a)
					return o, a
				}
			}
		}
		t.Fatal("adım yok")
		return o, nil
	}
	v2 := withCosreV2Loop(context.Background())
	lf := &fakeLogExcStore{res: logExcFixture(from, to)}
	o, a := run(v2, lf)
	if lf.last.To.Sub(lf.last.From) != 24*time.Hour || lf.last.MaxWindow != logstore.LogExceptionsAskWindow {
		t.Errorf("sorunun penceresi okunmalı: %v", lf.last.To.Sub(lf.last.From))
	}
	if a["team"] != "team-orion" || a["services"] != float64(2) || a["window_s"] != float64(86400) {
		t.Errorf("adım kapsamı: %v", a)
	}
	if got := renderLogExcSectionTR(o, time.UTC); strings.Contains(strings.SplitN(got, "\n", 2)[0], "son ") {
		t.Errorf("geçmiş pencere 'son' yazılmamalı: %q", got)
	}
	// v1 sohbeti bir saatte kalır
	lf = &fakeLogExcStore{res: logExcFixture(from, to)}
	if run(context.Background(), lf); lf.last.To.Sub(lf.last.From) != time.Hour {
		t.Errorf("v1 penceresi: %v", lf.last.To.Sub(lf.last.From))
	}
	// yalnız son parça okunduysa söylenir
	o.FromMs, o.AskedFromMs = to.Add(-time.Hour).UnixMilli(), from.UnixMilli()
	if got := renderLogExcSectionTR(o, time.UTC); !strings.Contains(got, "penceresinin yalnız bu kısmı okundu") {
		t.Errorf("kısmi okuma yazılmalı: %q", got)
	}
}
