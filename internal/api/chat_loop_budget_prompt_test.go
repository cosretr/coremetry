package api

// v0.10.2493 (C2, K10 a) — istemdeki çağrı / tur sayısı alışverişin gerçek
// bütçesine eşit: varsayılan, ölçekli ve Derin kip.

import (
	"context"
	"regexp"
	"strconv"
	"testing"

	"github.com/cilcenk/coremetry/internal/copilot"
)

var loopCapRe = regexp.MustCompile(`en çok (\d+) tool çağrısı ve (\d+) tur`)

func TestLoopPromptDefaultMatchesBaseBudget(t *testing.T) {
	c, r := loopBudgetAt(0)
	if c != copilot.LoopPromptDefaultCalls || r != copilot.LoopPromptDefaultRounds {
		t.Fatalf("istem varsayılanı %d/%d, taban bütçe %d/%d", copilot.LoopPromptDefaultCalls, copilot.LoopPromptDefaultRounds, c, r)
	}
}

func TestLoopPromptCapEqualsBudget(t *testing.T) {
	cases := map[string]deepMode{
		"default":      {},
		"scaled":       {loopScale: 4},
		"problem":      {problemScope: true},
		"complex":      {complexity: complexityComplex},
		"deep":         {On: true},
		"deep+scaled":  {On: true, loopScale: 8},
		"deep+problem": {On: true, problemScope: true},
	}
	for name, dm := range cases {
		calls, rounds := dm.toolCalls(), dm.toolRounds()
		p := copilot.WithLoopBudget(chatAgentLoopCore(context.Background(), false)+dm.loopPrefix(), calls, rounds)
		all := loopCapRe.FindAllStringSubmatch(p, -1)
		if len(all) != 1 {
			t.Fatalf("%s: tavan cümlesi %d kez", name, len(all))
		}
		gc, _ := strconv.Atoi(all[0][1])
		gr, _ := strconv.Atoi(all[0][2])
		if gc != calls || gr != rounds {
			t.Fatalf("%s: istem %d/%d, bütçe %d/%d", name, gc, gr, calls, rounds)
		}
	}
}
