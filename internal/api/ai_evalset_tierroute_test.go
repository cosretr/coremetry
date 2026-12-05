package api

import (
	"fmt"
	"strings"
	"testing"
)

// Kademe · rota sütunu ve klasik yol dökümü: raporda "klasik" yazan vakayı
// hangi kademenin cevapladığı görünür. Eski koşu (alan yok) "—" yazar.
func TestEvalTierRouteCell(t *testing.T) {
	for _, tc := range []struct {
		name string
		c    evalCaseResult
		want string
	}{
		{"tek çağrı / eski koşu", evalCaseResult{ID: "x"}, "—"},
		{"ajan izi alanları boş", evalCaseResult{Agent: &evalAgentTrail{}}, "—"},
		{"ajan kademe + rota", evalCaseResult{Agent: &evalAgentTrail{Tier: "guided", Route: "service_health"}}, "guided · service_health"},
		{"yalnız kademe", evalCaseResult{Agent: &evalAgentTrail{Tier: "intent"}}, "intent"},
		{"yalnız rota", evalCaseResult{Agent: &evalAgentTrail{Route: "wiki_answer"}}, "wiki_answer"},
		{"çok turlu: tekil, sırayla", evalCaseResult{Turns: []evalConvTurnResult{
			{Tier: "guided", Route: "service_health"}, {Tier: "loop", Route: loopFirstRoute},
			{Tier: "guided", Route: "service_health"}, {}, {Tier: "intent"},
		}}, "guided · service_health → loop · loop_first → intent"},
		{"çok turlu eski koşu", evalCaseResult{Turns: []evalConvTurnResult{{}, {}}}, "—"},
	} {
		if got := evalTierRouteCell(tc.c); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestEvalTierRouteBreakdown(t *testing.T) {
	ag := func(tier, route string) evalCaseResult {
		return evalCaseResult{Mode: evalModeAgent, Agent: &evalAgentTrail{Tier: tier, Route: route}}
	}
	if got := evalTierRouteBreakdown([]evalCaseResult{{ID: "eski"}, ag("loop", loopFirstRoute)}); got != "" {
		t.Errorf("klasik vaka yokken satır olmaz: %q", got)
	}
	cases := []evalCaseResult{
		ag("intent", "x"), ag("guided", "service_health"), ag("guided", "service_health"), ag("loop", loopFirstRoute),
		ag("wiki", ""), ag("intent", "x"), ag("guided", "service_health"),
	}
	if got, want := evalTierRouteBreakdown(cases), "guided · service_health 3, intent · x 2, wiki 1"; got != want {
		t.Errorf("döküm: %q, want %q", got, want)
	}
	// Sınır: 8 anahtar, kalan "diğer" olarak toplanır; eşit sayıda ada göre.
	var many []evalCaseResult
	for i := 0; i < 10; i++ {
		for j := 0; j <= i; j++ {
			many = append(many, ag(fmt.Sprintf("t%02d", i), ""))
		}
	}
	got := evalTierRouteBreakdown(many)
	if !strings.HasPrefix(got, "t09 10, t08 9,") || !strings.HasSuffix(got, "t02 3, diğer 3") {
		t.Errorf("sınırlı döküm: %q", got)
	}
}

func TestEvalRunReportTierRoute(t *testing.T) {
	cases := []evalCaseResult{
		{ID: "eski", Surface: "Problem", OK: true, ProfileID: "p"},
		{ID: "lf", Surface: evalAgentLoopSurface, OK: true, ProfileID: "p", Mode: evalModeAgent, Agent: &evalAgentTrail{Tier: "loop", Route: loopFirstRoute}},
		{ID: "gd", Surface: evalAgentLoopSurface, OK: true, ProfileID: "p", Mode: evalModeAgent, Agent: &evalAgentTrail{Tier: "guided", Route: "service_health"}},
		{ID: "conv", Surface: evalAgentLoopSurface, OK: false, ProfileID: "p", Turns: []evalConvTurnResult{
			{Tier: "intent", Route: "open_page"}, {Tier: "loop", Route: loopFirstRoute}}},
	}
	md := evalRunReport(evalRunSummary{ID: "r1", Status: evalStatusDone}, cases, nil, nil)
	for _, want := range []string{
		"- Klasik yol, kademe · rota: guided · service_health 1\n",
		"| Vaka | Profil | Yol | Kademe · rota | Sonuç |",
		"| eski | p | — | — | geçti |",
		"| lf | p | döngü-önce | loop · loop_first | geçti |",
		"| gd | p | klasik | guided · service_health | geçti |",
		"| conv | p | karışık | intent · open_page → loop · loop_first | kaldı |",
		"Kademe · rota = cevaplayan",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("raporda yok: %q\n---\n%s", want, md)
		}
	}
}
