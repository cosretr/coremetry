package api

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
)

// S16 — tek "Logları açıkla": niyet normalizasyonu, kapsam → parametre
// eşlemesi, servis kapsamının süzgeç düşürmesi, desen bağlantıları.

func TestNormalizeLogsExplainAsk(t *testing.T) {
	row := explainLogsRow{TsNs: "1700000000000000000", Service: "svc-a", Severity: "ERROR", Body: "boom"}
	cases := []struct {
		name string
		in   logsExplainAsk
		ok   bool
	}{
		{"query plain", logsExplainAsk{Scope: "query", Search: "timeout"}, true},
		{"query drops rows", logsExplainAsk{Scope: "query", Rows: []explainLogsRow{row}}, true},
		{"rows needs rows", logsExplainAsk{Scope: "rows"}, false},
		{"rows ok", logsExplainAsk{Scope: "rows", Rows: []explainLogsRow{row}}, true},
		{"pattern scope-wide (A11)", logsExplainAsk{Scope: "pattern", Service: "svc-a"}, true},
		{"pattern by label", logsExplainAsk{Scope: "pattern", PatternLabel: "payment call timeout"}, true},
		{"pattern by detector", logsExplainAsk{Scope: "pattern", Pattern: "oom"}, true},
		{"service needs service", logsExplainAsk{Scope: "service"}, false},
		{"service ok", logsExplainAsk{Scope: "service", Service: "svc-a"}, true},
		{"unknown scope", logsExplainAsk{Scope: "all"}, false},
		{"control char", logsExplainAsk{Scope: "query", Service: "a\nb"}, false},
		{"bad severity", logsExplainAsk{Scope: "query", Severity: 99}, false},
		{"too big", logsExplainAsk{Scope: "query", Search: strings.Repeat("x", logsExplainSearchMax+1)}, false},
	}
	for _, c := range cases {
		got, ok := normalizeLogsExplainAsk(&c.in)
		if ok != c.ok {
			t.Errorf("%s: ok=%v, want %v", c.name, ok, c.ok)
			continue
		}
		if ok && got.Scope != logsExplainScopeRows && len(got.Rows) != 0 {
			t.Errorf("%s: only the rows scope carries rows", c.name)
		}
	}
	// ters pencere düşer (sunucu son 1 saati alır)
	got, _ := normalizeLogsExplainAsk(&logsExplainAsk{Scope: "query", FromNs: 20, ToNs: 10})
	if got.FromNs != 0 || got.ToNs != 0 {
		t.Errorf("reversed window kept: %+v", got)
	}
}

func TestNormalizeExplainAskLogs(t *testing.T) {
	p := &logsExplainAsk{Scope: "service", Service: "svc-a"}
	a, ok := normalizeExplainAsk(&chatExplainAsk{Kind: "logs", ID: "service", Logs: p})
	if !ok || a.Logs == nil || a.ID != "service" {
		t.Fatalf("valid logs ask rejected: %+v %v", a, ok)
	}
	// kimlik ile yükün kapsamı ayrışırsa red
	if _, ok := normalizeExplainAsk(&chatExplainAsk{Kind: "logs", ID: "query", Logs: p}); ok {
		t.Error("scope mismatch accepted")
	}
	// yüksüz künye (arşiv) geçer; bilinmeyen kapsam geçmez
	if _, ok := normalizeExplainAsk(&chatExplainAsk{Kind: "logs", ID: "pattern"}); !ok {
		t.Error("archived meta without payload rejected")
	}
	if _, ok := normalizeExplainAsk(&chatExplainAsk{Kind: "logs", ID: "x"}); ok {
		t.Error("unknown scope accepted")
	}
	// arşiv sanitize'ı künyeyi korur
	if m := sanitizeChatExplain(&chatExplainMeta{Kind: "logs", ID: "rows", Label: "seçili satırlar"}); m == nil || m.Kind != "logs" {
		t.Errorf("sanitize dropped logs meta: %+v", m)
	}
}

func TestLogsExplainValuesAndServiceScopeDropsFilters(t *testing.T) {
	p := &logsExplainAsk{Scope: "service", Service: "svc-a", Env: "prod", Cluster: "c1", Search: "timeout",
		Severity: 17, Mine: true, Pattern: "oom", FromNs: 1e18, ToNs: 1e18 + 3600e9}
	q := logsExplainValues(p)
	for k, want := range map[string]string{"service": "svc-a", "env": "prod", "cluster": "c1", "search": "timeout",
		"severity": "17", "scope": "mine", "pattern": "oom", "from": "1000000000000000000"} {
		if got := q.Get(k); got != want {
			t.Errorf("%s=%q, want %q", k, got, want)
		}
	}
	sq, ok := serviceLogsSummaryQuery(q)
	if !ok {
		t.Fatal("service query rejected")
	}
	for _, k := range []string{"search", "severity", "pattern", "scope"} {
		if sq.Has(k) {
			t.Errorf("service scope must drop %s", k)
		}
	}
}

func TestMergeLogsQueryAND(t *testing.T) {
	cases := [][3]string{
		{"", "a:b", "(a:b)"},
		{"x", "a:b", "x AND (a:b)"},
		{"x OR y", "a", "(x OR y) AND (a)"},
		{"(x OR y)", "a", "(x OR y) AND (a)"},
		{"x AND (a)", "a", "x AND (a)"},
		{"x", "", "x"},
		{"color", "a", "color AND (a)"},
	}
	for _, c := range cases {
		if got := mergeLogsQueryAND(c[0], c[1]); got != c[2] {
			t.Errorf("merge(%q,%q)=%q, want %q", c[0], c[1], got, c[2])
		}
	}
}

func TestLogsExplainPatternHrefs(t *testing.T) {
	links := []logsExplainPatternLink{{Kind: "new", Label: "db pool wait", Query: `body:"db pool"`}}
	p := &logsExplainAsk{Scope: "query", Service: "svc-a", Search: "timeout", Severity: 17, FromNs: 2e15, ToNs: 3e15}
	h := logsExplainPatternHrefs(p, links)
	if len(h) != 1 || !strings.HasPrefix(h[0].Href, "/logs?") || !strings.HasPrefix(h[0].Label, "Yeni: ") {
		t.Fatalf("hrefs: %+v", h)
	}
	u, _ := url.Parse(h[0].Href)
	if got := u.Query().Get("q"); got != `timeout AND (body:"db pool")` {
		t.Errorf("q=%q", got)
	}
	if u.Query().Get("range") != "custom:2000000000-3000000000" || u.Query().Get("severity") != "17" {
		t.Errorf("range/severity: %s", u.RawQuery)
	}
	// servis kapsamı: arama / seviye gitmez, desen tek başına
	p.Scope = "service"
	u, _ = url.Parse(logsExplainPatternHrefs(p, links)[0].Href)
	if got := u.Query().Get("q"); got != `(body:"db pool")` && got != `body:"db pool"` {
		t.Errorf("service q=%q", got)
	}
	if u.Query().Has("severity") {
		t.Error("service scope link carries severity")
	}
}

func TestRenderLogPatternsFocusTR(t *testing.T) {
	if renderLogPatternsFocusTR("") != "" {
		t.Error("empty focus must render nothing (HTTP package unchanged)")
	}
	if got := renderLogPatternsFocusTR("payment call timeout"); !strings.HasPrefix(got, "ODAK DESEN") || !strings.Contains(got, "payment call timeout") {
		t.Errorf("focus line: %q", got)
	}
	if (logPatternsScope{Pattern: "oom"}).empty() {
		t.Error("detector pattern must make the scope non-empty")
	}
}

// A11 aynen: odaksız desen kapsamı HTTP ucunun paketine bayt aynı (odak satırı
// yok) ve künye "bu kapsamdaki desenler" der.
func TestLogsPatternScopeWideMatchesHTTP(t *testing.T) {
	if got := logsPatternScopeLabelTR(""); got != "bu kapsamdaki desenler" {
		t.Errorf("label=%q", got)
	}
	if got := logsPatternScopeLabelTR("db pool wait"); got != "bu desen · db pool wait" {
		t.Errorf("label=%q", got)
	}
	sc := logPatternsScope{Service: "svc-a", Search: "timeout"}
	httpPkg := renderLogPatternsFocusTR("") + renderLogPatternsScopeEvidence(sc, nil, false)
	if httpPkg != renderLogPatternsScopeEvidence(sc, nil, false) {
		t.Error("empty focus changed the package")
	}
}

func TestBuildLogsScopeExplainHonestErrors(t *testing.T) {
	s := &Server{}
	_, err := s.buildLogsScopeExplain(context.Background(), aiSubject{Kind: "logs", ID: "query"})
	var ba *explainBadArgsError
	if !errors.As(err, &ba) || !strings.Contains(ba.msg, "yeniden") {
		t.Errorf("missing payload: %v", err)
	}
	_, err = s.buildLogsScopeExplain(context.Background(), aiSubject{Kind: "logs", ID: "query", Logs: &logsExplainAsk{Scope: "query"}})
	if !errors.As(err, &ba) || ba.msg != errExplainLogsUnconfigured.Error() {
		t.Errorf("no log backend: %v", err)
	}
}

// Eski HTTP uçlarının rota etiketi yerine: ES / CH sayaçları turu kapsamıyla görür.
func TestLogsExplainQueryTag(t *testing.T) {
	if got := logsExplainQueryTag("service"); got != "chat:logs-explain:service" {
		t.Errorf("tag=%q", got)
	}
}
