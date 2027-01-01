package chstore

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Form (traceRule.ts) ile sunucu aynı anahtar sınıflarını kullanır: ayrışırsa form
// "taşındı" der, kayıt 400 döner ya da süzgeç başka kayıtta aranır.
func TestTraceRuleKeySetsMatchTheForm(t *testing.T) {
	b, err := os.ReadFile("../../frontend/src/components/coremetry/alerts/traceRule.ts")
	if err != nil {
		t.Fatal(err)
	}
	set := func(name string) []string {
		m := regexp.MustCompile(`(?s)const ` + name + ` = new Set\(\[(.*?)\]\)`).FindStringSubmatch(string(b))
		if m == nil {
			t.Fatalf("%s not found in traceRule.ts", name)
		}
		var out []string
		for _, q := range regexp.MustCompile(`'([^']+)'`).FindAllStringSubmatch(m[1], -1) {
			out = append(out, q[1])
		}
		slices.Sort(out)
		return out
	}

	forbidden := slices.Clone(traceRuleNoKeys)
	for k := range traceRuleOwnFields {
		forbidden = append(forbidden, k)
	}
	slices.Sort(forbidden)
	if got := set("FORBIDDEN_KEYS"); !slices.Equal(got, forbidden) {
		t.Errorf("FORBIDDEN_KEYS\n got %v\nwant %v", got, forbidden)
	}

	keys := []string{OpGroupFilterKey, RouteShapeFilterKey, NameShapeFilterKey, StmtHashFilterKey, ClusterRuleKey}
	for k := range wellKnown {
		keys = append(keys, k)
	}
	for k := range wellKnownResource {
		keys = append(keys, k)
	}
	for _, a := range promotedAttrs {
		keys = append(keys, a.keys...)
	}
	var entry []string
	for _, k := range keys {
		if !traceRuleAnySpanKey(k) && !slices.Contains(forbidden, k) && !slices.Contains(entry, k) {
			entry = append(entry, k)
		}
	}
	slices.Sort(entry)
	if got := set("ENTRY_KEYS"); !slices.Equal(got, entry) {
		t.Errorf("ENTRY_KEYS\n got %v\nwant %v", got, entry)
	}

	ops := regexp.MustCompile(`const ANY_SPAN_OPS = new Set\(\[(.*?)\]\)`).FindStringSubmatch(string(b))
	if ops == nil || strings.Join(regexp.MustCompile(`'[^']+'`).FindAllString(ops[1], -1), " ") != "'"+strings.Join(traceRulePositiveOps, "' '")+"'" {
		t.Errorf("ANY_SPAN_OPS %v, want %v", ops, traceRulePositiveOps)
	}
}
