package api

import (
	"reflect"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// problemSortWalk — handler akışının SAF taklidi: universe span sırası,
// match süzgeç; her sayfa servicesProblemPage ile, kalan okuma P hariç.
func problemSortWalk(t *testing.T, universe []string, match map[string]bool, counts map[string]chstore.OpenProblemCounts, dir string, limit int) []string {
	t.Helper()
	rowsOf := func(names []string, in, excl map[string]bool) []chstore.ServiceSummary {
		var out []chstore.ServiceSummary
		for _, n := range names {
			if !match[n] || (in != nil && !in[n]) || excl[n] {
				continue
			}
			out = append(out, chstore.ServiceSummary{Name: n})
		}
		return out
	}
	pset := servicesProblemSet(counts, nil, false)
	pm := map[string]bool{}
	for _, n := range pset {
		pm[n] = true
	}
	ordered := servicesProblemOrder(rowsOf(universe, pm, nil), counts, dir)
	var got []string
	for off := 0; ; off += limit {
		page, hasMore, err := servicesProblemPage(ordered, off, limit, func(lim, o int) ([]chstore.ServiceSummary, error) {
			rest := rowsOf(universe, nil, pm)
			if o >= len(rest) {
				return nil, nil
			}
			return rest[o:min(o+lim, len(rest))], nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(page) > limit {
			t.Fatalf("sayfa %d satır > limit %d", len(page), limit)
		}
		for _, r := range page {
			got = append(got, r.Name)
		}
		if !hasMore {
			break
		}
		if off > 100 {
			t.Fatal("sonsuz sayfa")
		}
	}
	return got
}

func TestServicesProblemSortAcrossPages(t *testing.T) {
	// span sırası (çoktan aza)
	universe := []string{"svc-a", "checkout", "svc-b", "login-api", "svc-c", "web-bff", "svc-d", "payments", "svc-e"}
	match := map[string]bool{}
	for _, n := range universe {
		match[n] = true
	}
	match["svc-e"] = false // süzgeç dışı
	counts := map[string]chstore.OpenProblemCounts{
		"checkout":  {Critical: 1, Warning: 1, WorstPriority: "P1"},
		"login-api": {Warning: 1, WorstPriority: "P3"},
		"web-bff":   {Critical: 3, WorstPriority: "P2"},
		"payments":  {Critical: 1, WorstPriority: "P2"},
		"gone-svc":  {Critical: 1, WorstPriority: "P1"}, // pencerede span'i yok
	}
	want := []string{"checkout", "web-bff", "payments", "login-api", "svc-a", "svc-b", "svc-c", "svc-d"}
	for _, limit := range []int{1, 2, 3, 50} {
		if got := problemSortWalk(t, universe, match, counts, "desc", limit); !reflect.DeepEqual(got, want) {
			t.Fatalf("desc limit=%d\n got %v\nwant %v", limit, got, want)
		}
	}
	// asc: açık Problem'li grup ters, Problem'siz servisler yine sonda.
	wantAsc := []string{"login-api", "payments", "web-bff", "checkout", "svc-a", "svc-b", "svc-c", "svc-d"}
	for _, limit := range []int{2, 3} {
		if got := problemSortWalk(t, universe, match, counts, "asc", limit); !reflect.DeepEqual(got, wantAsc) {
			t.Fatalf("asc limit=%d\n got %v\nwant %v", limit, got, wantAsc)
		}
	}
	// Hiç açık Problem yok → normal span sırası.
	if got := problemSortWalk(t, universe, match, nil, "desc", 4); !reflect.DeepEqual(got, []string{"svc-a", "checkout", "svc-b", "login-api", "svc-c", "web-bff", "svc-d", "payments"}) {
		t.Fatalf("Problem'siz: %v", got)
	}
}

func TestServicesProblemSetAllowlist(t *testing.T) {
	counts := map[string]chstore.OpenProblemCounts{"b": {Info: 1}, "a": {Warning: 2}, "c": {}, "": {Info: 1}}
	if got := servicesProblemSet(counts, nil, false); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("set = %v", got)
	}
	if got := servicesProblemSet(counts, []string{"b", "c"}, true); !reflect.DeepEqual(got, []string{"b"}) {
		t.Fatalf("allowlist kesişimi = %v", got)
	}
}

func TestApplyOpenProblemCountsWorstPriority(t *testing.T) {
	rows := []chstore.ServiceSummary{{Name: "checkout"}, {Name: "login-api"}}
	applyOpenProblemCounts(rows, map[string]chstore.OpenProblemCounts{"checkout": {Critical: 1, Info: 1, WorstPriority: "P1"}})
	if rows[0].OpenProblems != 2 || rows[0].WorstPriority != "P1" || rows[0].Health != "red" {
		t.Fatalf("checkout = %+v", rows[0])
	}
	if rows[1].OpenProblems != 0 || rows[1].WorstPriority != "" || rows[1].Health != "green" {
		t.Fatalf("login-api = %+v", rows[1])
	}
}
