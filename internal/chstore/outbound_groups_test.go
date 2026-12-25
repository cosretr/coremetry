package chstore

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// outbound_groups_test.go — v0.10.2687: /external gruplama kuralı + SQL sınırları.

func hostsOf(ms []outboundMember) string {
	out := []string{}
	for _, m := range ms {
		out = append(out, m.Host)
	}
	return strings.Join(out, ",")
}

func TestClassifyOutboundHosts(t *testing.T) {
	big := outboundMember{Host: "api.vendor.test", Callers: 3, Caller: "svc-a", Calls: 100000}
	many := func(prefix, caller string, n int, calls uint64) []outboundMember {
		var out []outboundMember
		for i := 0; i < n; i++ {
			out = append(out, outboundMember{Host: fmt.Sprintf("%s%d", prefix, i), Callers: 1, Caller: caller, Calls: calls})
		}
		return out
	}
	join := func(xs ...[]outboundMember) []outboundMember {
		out := []outboundMember{big}
		for _, x := range xs {
			out = append(out, x...)
		}
		return out
	}

	// 5 hedef grup kurar, 4 kurmaz; adı olan 4 hedef kendi satırında kalır.
	g := classifyOutboundHosts(join(many("job-", "scheduler", 5, 7), many("rpt-", "report", 4, 7)))
	if strings.Join(g.keys(), ",") != "caller:scheduler" || len(g.Members["caller:scheduler"]) != 5 || len(g.Own) != 5 {
		t.Errorf("eşik: keys=%v own=%s", g.keys(), hostsOf(g.Own))
	}

	// Grubu olmayan tekil IP'ler "diğer"e; tek IP kalırsa kendi satırında.
	g = classifyOutboundHosts(join(many("192.0.2.", "a", 2, 2), many("198.51.100.", "b", 1, 2), many("x", "c", 1, 2)))
	if got := hostsOf(g.Members[OutboundGroupRest]); got != "192.0.2.0,192.0.2.1,198.51.100.0" || hostsOf(g.Own) != "api.vendor.test,x0" {
		t.Errorf("diğer: %s own=%s", got, hostsOf(g.Own))
	}
	if g = classifyOutboundHosts(join(many("192.0.2.", "a", 1, 2))); len(g.keys()) != 0 || len(g.Own) != 2 {
		t.Errorf("tek IP grup oldu: %v", g.keys())
	}

	// %1 ve üstü hedef, çağıranı gruplu olsa da kendi satırında; eşik tam %1.
	ms := append(many("job-", "scheduler", 5, 1), outboundMember{Host: "own", Callers: 1, Caller: "scheduler", Calls: 100},
		outboundMember{Host: "rest", Callers: 2, Caller: "x", Calls: 9895})
	g = classifyOutboundHosts(ms) // toplam 10000 → MaxCalls 100
	if g.MaxCalls != 100 || hostsOf(g.Own) != "own,rest" {
		t.Errorf("%%1: max=%d own=%s", g.MaxCalls, hostsOf(g.Own))
	}

	// İki çağıranlı hedef hiçbir gruba girmez; hiçbir hedef kaybolmaz.
	ms = join(many("192.0.2.", "a", 7, 2))
	ms[3].Callers = 2
	g = classifyOutboundHosts(ms)
	n := len(g.Own)
	for _, k := range g.keys() {
		n += len(g.Members[k])
	}
	if hostsOf(g.Own) != "api.vendor.test,192.0.2.2" || n != len(ms) {
		t.Errorf("çok çağıran: own=%s toplam=%d/%d", hostsOf(g.Own), n, len(ms))
	}

	// Grup tavanı: fazlası kaybolmaz, kendi satırına döner.
	ms = []outboundMember{{Host: "big", Callers: 2, Calls: 10_000_000}}
	for i := 0; i <= outboundGroupsMax; i++ {
		ms = append(ms, many(fmt.Sprintf("h%d-", i), fmt.Sprintf("svc-%03d", i), 5, uint64(1+i))...)
	}
	g = classifyOutboundHosts(ms)
	if len(g.Callers) != outboundGroupsMax || len(g.Own) != 1+5 || g.Callers[0] != fmt.Sprintf("svc-%03d", outboundGroupsMax) {
		t.Errorf("grup tavanı: %d grup, own %d", len(g.Callers), len(g.Own))
	}
	if g = classifyOutboundHosts(nil); len(g.keys()) != 0 || len(g.Own) != 0 {
		t.Error("boş girdi")
	}
}

func TestNewExternalGroup(t *testing.T) {
	ms := []outboundMember{
		{Host: "192.0.2.1", Caller: "b", Calls: 100, Errors: 4}, {Host: "192.0.2.2", Caller: "a", Calls: 100, Errors: 5},
		{Host: "198.51.100.7", Caller: "a", Calls: 1, Errors: 1},
	}
	// ErrTargets: %4 sayılmaz, %5 ve üstü sayılır (tek hata grubu kırmızı yapmaz).
	g := newExternalGroup(OutboundGroupRest, ms, "192.0.2")
	if g.Caller != "" || g.Targets != 3 || g.Matched != 2 || g.ErrTargets != 2 || g.Calls != 201 || g.Callers != 2 ||
		strings.Join(g.CallerNames, ",") != "a,b" {
		t.Errorf("%+v", g)
	}
	if g = newExternalGroup("caller:a", ms[1:2], ""); g.Caller != "a" || g.Matched != 1 {
		t.Errorf("%+v", g)
	}
}

func TestOutboundIPHost(t *testing.T) {
	for h, want := range map[string]bool{"192.0.2.1": true, "192.0.2.1:8443": true, "192.0.2.1:": false,
		"1.2.3": false, "192.0.2.1.nip.test": false, "api.vendor.test": false, "": false} {
		if outboundIPHostRe.MatchString(h) != want {
			t.Errorf("%q → %v", h, !want)
		}
	}
	if strings.ContainsAny(outboundIPHostRegex, "?{}\\") {
		t.Error("regex bind / parametre / kaçış karakteri taşıyor")
	}
}

func TestTopOutboundHosts(t *testing.T) {
	ms := []outboundMember{{Host: "b", Calls: 2}, {Host: "a", Calls: 2}, {Host: "e", Calls: 2, Errors: 1}, {Host: "z", Calls: 9}}
	if h, capped := topOutboundHosts(ms); strings.Join(h, ",") != "z,e,a,b" || capped {
		t.Errorf("%v %v", h, capped)
	}
	if h, capped := topOutboundHosts(make([]outboundMember, outboundHostsLimit+1)); len(h) != outboundHostsLimit || !capped {
		t.Errorf("tavan: %d %v", len(h), capped)
	}
}

func TestValidOutboundGroupKey(t *testing.T) {
	for k, want := range map[string]bool{"rest": true, "caller:x": true, "caller:": false, "": false, "x": false} {
		if ValidOutboundGroupKey(k) != want {
			t.Errorf("%q", k)
		}
	}
}

// Bind sayısı, zaman sınırı, LIMIT, süre sınırı; ağırlıklı ikizler.
func TestOutboundGroupSQL(t *testing.T) {
	to := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	from := to.Add(-time.Hour)
	for _, scope := range []OutboundScope{OutboundScopeAll, OutboundScopeExternal} {
		scopeSQL, scopeArgs := outboundScopeFilter(scope, from, to)
		for _, env := range []string{"", "prod"} {
			has := env != ""
			grp := len(outboundGroupArgs([]string{"a"}, from, to, env, scopeArgs, 5))
			member := 2 + len(scopeArgs)
			if has {
				member++
			}
			for name, c := range map[string]struct {
				sql  string
				args int
			}{
				"üyelik": {outboundMembersSQL(outboundTableFine, has, scopeSQL), member},
				"grup":   {outboundGroupsSQL(outboundTableFine, has, scopeSQL), grp},
				"spark":  {outboundGroupSparkSQL(outboundTableFine, 120, has, scopeSQL), grp},
			} {
				if n := strings.Count(c.sql, "?"); n != c.args {
					t.Errorf("%s/%s/%q: %d bind, %d arg\n%s", name, scope, env, n, c.args, c.sql)
				}
				for _, must := range []string{"LIMIT ", "max_execution_time = ", "time_bucket >= ? AND time_bucket < ?", "FROM " + outboundTableFine + "\n"} {
					if !strings.Contains(c.sql, must) {
						t.Errorf("%s: %q yok", name, must)
					}
				}
				w := weighSQLWith(weightCov{since: time.Unix(1, 0), full: true}, c.sql)
				if !strings.Contains(w, "w_span_count_state") || strings.Contains(w, "countMerge(span_count_state)") {
					t.Errorf("%s: ağırlıklı ikize dönüşmüyor", name)
				}
				if strings.Count(w, "?") != c.args {
					t.Errorf("%s: ağırlıklı metin bind sayısını değiştirdi", name)
				}
			}
		}
	}
}

// v0.10.2689 — grubun ortak yol tablosu: iki grup türü × env × arama × metot ×
// odak için bind sayısı, sınırlar ve ağırlıklı ikiz.
func TestOutboundGroupPathsSQL(t *testing.T) {
	to := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	from := to.Add(-time.Hour)
	cl := outboundGrouping{MaxCalls: 5, Callers: []string{"a", "b"}}
	path := "/v1/x"
	for _, scope := range []OutboundScope{OutboundScopeAll, OutboundScopeExternal} {
		scopeSQL, scopeArgs := outboundScopeFilter(scope, from, to)
		for _, key := range []string{OutboundGroupRest, "caller:a"} {
			for i := 0; i < 8; i++ {
				q := OutboundReadQuery{From: from, To: to, Scope: scope}
				if i&1 != 0 {
					q.Env = "prod"
				}
				if i&2 != 0 {
					q.Q = "v1"
				}
				if i&4 != 0 {
					q.Method = "GET"
				}
				rest := key == OutboundGroupRest
				srt := ParseOutboundGroupPathsSort("targets", "")
				for name, c := range map[string]struct {
					sql  string
					args int
				}{
					"yollar": {outboundGroupPathsSQL(outboundTableFine, srt, rest, q.Method != "", q.Env != "", q.Q != "", scopeSQL),
						len(outboundGroupKeyArgs(key, cl, from, q, scopeArgs, nil)) + 2},
					"hedefler": {outboundGroupPathHostsSQL(outboundTableFine, rest, q.Method != "", q.Env != "", scopeSQL),
						len(outboundGroupKeyArgs(key, cl, from, q, scopeArgs, &path))},
				} {
					if n := strings.Count(c.sql, "?"); n != c.args {
						t.Errorf("%s/%s/%s/%d: %d bind, %d arg\n%s", name, scope, key, i, n, c.args, c.sql)
					}
					for _, must := range []string{"LIMIT ", "max_execution_time = ", "time_bucket >= ? AND time_bucket < ?", "host GLOBAL IN ("} {
						if !strings.Contains(c.sql, must) {
							t.Errorf("%s: %q yok", name, must)
						}
					}
					w := weighSQLWith(weightCov{since: time.Unix(1, 0), full: true}, c.sql)
					if strings.Contains(w, "countMerge(span_count_state)") || strings.Count(w, "?") != c.args {
						t.Errorf("%s: ağırlıklı ikiz bozuk", name)
					}
				}
			}
		}
	}
	if sql := outboundGroupPathsSQL("", ParseOutboundGroupPathsSort("targets", "asc"), true, false, false, false, ""); !strings.Contains(sql, "ORDER BY targets ASC, path ASC") {
		t.Error("hedef sayısına göre sıralama yok")
	}
	if s := ParseOutboundGroupPathsSort("path; DROP", ""); s.Key != "calls" {
		t.Errorf("beyaz liste dışı sıralama geçti: %+v", s)
	}
	// Gruplu servis yokken NOT IN listesi boş kalmaz.
	args := outboundGroupKeyArgs(OutboundGroupRest, outboundGrouping{MaxCalls: 1}, from, OutboundReadQuery{From: from, To: to}, nil, nil)
	if l, ok := args[len(args)-1].([]string); !ok || len(l) != 1 {
		t.Errorf("boş NOT IN: %v", args)
	}
}
