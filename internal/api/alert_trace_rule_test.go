package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/evaluator"
)

type fakeTraceRules struct {
	ready bool
	err   error
	calls []time.Duration
}

func (f *fakeTraceRules) TraceRuleWeightReady() bool { return f.ready }

func (f *fakeTraceRules) TraceRulePoints(_ context.Context, _ chstore.AlertRule, from, to time.Time, lim chstore.TraceRuleLimits) ([]chstore.TraceRulePoint, error) {
	f.calls = append(f.calls, to.Sub(from))
	if f.err != nil {
		return nil, f.err
	}
	var out []chstore.TraceRulePoint
	for at := from.Add(time.Minute); !at.After(to); at = at.Add(time.Minute) {
		v := 1.0
		if m := len(out); m >= 10 && m < 20 || m >= 40 && m < 45 { // iki açılış
			v = 9
		}
		out = append(out, chstore.TraceRulePoint{T: at.UnixNano(), N: uint64(v), V: &v})
	}
	return out, nil
}

func traceRuleServer(t *testing.T, f *fakeTraceRules) *Server {
	t.Helper()
	old := traceRuleStoreOf
	traceRuleStoreOf = func(*Server) traceRuleStore { return f }
	t.Cleanup(func() { traceRuleStoreOf = old })
	return &Server{cache: newMemCache(), l1: newL1Cache(16), stats: newCacheStats()}
}

func callTraceRule(s *Server, method, path, body, role string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	s.registerAlertTraceRuleRoutes(mux)
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req = req.WithContext(auth.ContextWithClaims(req.Context(), &auth.Claims{Email: "a@example.com", Role: role}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	return w
}

func TestTraceRuleStatus(t *testing.T) {
	s := traceRuleServer(t, &fakeTraceRules{ready: true})
	if w := callTraceRule(s, "GET", "/api/alert-rules/trace-status", "", auth.RoleViewer); w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"at":0,"rules":{},"weightReady":true}` {
		t.Errorf("boş durum: %d %s", w.Code, w.Body)
	}
	_ = s.cache.Set(context.Background(), evaluator.TraceRuleStatusKey, []byte(`{"at":7,"rules":{"r1":{"code":"timeout","samples":0}}}`), time.Minute)
	if w := callTraceRule(s, "GET", "/api/alert-rules/trace-status", "", auth.RoleViewer); !strings.Contains(w.Body.String(), `"r1":{"code":"timeout"`) {
		t.Errorf("durum: %s", w.Body)
	}
}

// Ağırlık yokken başarılı istekleri de sayan ölçü kaydedilmez; var olan kural durdurulabilir.
func TestTraceRuleSamplingGate(t *testing.T) {
	rule := func(metric string, onlyErrors, enabled bool) chstore.AlertRule {
		return chstore.AlertRule{Metric: metric, Comparator: ">", Threshold: 5, Severity: "warning", WindowSec: 300, Enabled: enabled,
			Target: &chstore.RuleTarget{Kind: chstore.RuleTargetTraceQuery, Service: "checkout", OnlyErrors: onlyErrors}}
	}
	for _, c := range []struct {
		name  string
		r     chstore.AlertRule
		ready bool
		ok    bool
	}{
		{"hatalı sayısı", rule(chstore.TraceMetricErrorCount, false, true), false, true},
		{"yalnız hatalı", rule(chstore.TraceMetricCount, true, true), false, true},
		{"oran, ağırlık yok", rule(chstore.TraceMetricErrorRate, false, true), false, false},
		{"oran, ağırlık var", rule(chstore.TraceMetricErrorRate, false, true), true, true},
		{"oran, durdurma", rule(chstore.TraceMetricErrorRate, false, false), false, true},
	} {
		if err := traceRuleServer(t, &fakeTraceRules{ready: c.ready}).validateRuleTarget(c.r); (err == nil) != c.ok {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

// Problem grafiği: süzgeçli kural en çok 1 saat okunur, özetten okunan 24 saat.
func TestTraceRuleSeriesSpan(t *testing.T) {
	rule := chstore.AlertRule{ID: "r", Metric: chstore.TraceMetricErrorCount, Comparator: ">", Threshold: 5, Severity: "warning", WindowSec: 300,
		Target: &chstore.RuleTarget{Kind: chstore.RuleTargetTraceQuery, Service: "checkout"}}
	for env, want := range map[string]time.Duration{"": 24 * time.Hour, "prod": time.Hour} {
		f := &fakeTraceRules{}
		s := traceRuleServer(t, f)
		r := rule
		tg := *rule.Target
		tg.Env = env
		r.Target = &tg
		w := httptest.NewRecorder()
		s.serveTraceRuleSeries(w, httptest.NewRequest("GET", "/x", nil), r, time.Now().Add(-72*time.Hour), time.Time{})
		if w.Code != 200 || len(f.calls) != 1 || f.calls[0] != want || !strings.Contains(w.Body.String(), `"service":"checkout"`) {
			t.Errorf("ortam %q: %d %v", env, w.Code, f.calls)
		}
	}
}
