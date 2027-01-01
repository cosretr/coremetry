package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/evaluator"
)

const (
	weekDraft   = `{"id":"r1","service":"card-service","metric":"error_rate","comparator":">","threshold":5,"windowSec":300,"forSec":300}`
	normalDraft = `{"service":"card-service","metric":"error_rate","comparator":">","threshold":2,"windowSec":300,"forSec":300,"minSamples":100,
 "target":{"kind":"condition","base":"service","when":"normal","factor":3,"service":"card-service"}}`
)

type weekCalls []chstore.AlertRule

func weekServer(t *testing.T) (*Server, *weekCalls) {
	t.Helper()
	calls := &weekCalls{}
	oldB, oldS, oldT := buildRuleWeek, ruleWeekSensitivity, traceRuleStoreOf
	buildRuleWeek = func(_ *Server, _ context.Context, _ chstore.AnomalySensitivityConfig, r chstore.AlertRule, now time.Time) (evaluator.RuleWeekPreview, error) {
		*calls = append(*calls, r)
		if now.Unix()%300 != 0 {
			t.Errorf("aralığın sonu 5 dakikaya hizalı değil: %v", now)
		}
		return evaluator.RuleWeekPreview{Code: evaluator.RuleWeekOK, Opened: 3}, nil
	}
	ruleWeekSensitivity = func(*Server) chstore.AnomalySensitivityConfig { return chstore.AnomalySensitivityConfig{} }
	traceRuleStoreOf = func(*Server) traceRuleStore { return &fakeTraceRules{} }
	t.Cleanup(func() { buildRuleWeek, ruleWeekSensitivity, traceRuleStoreOf = oldB, oldS, oldT })
	return &Server{cache: newMemCache(), l1: newL1Cache(16), stats: newCacheStats()}, calls
}

func callWeek(s *Server, method, path, body, role string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	s.registerAlertRuleWeekRoutes(mux)
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req = req.WithContext(auth.ContextWithClaims(req.Context(), &auth.Claims{Email: "a@example.com", Role: role}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	return w
}

func TestRuleWeekPreviewRoute(t *testing.T) {
	const path = "/api/alert-rules/week-preview"
	for _, c := range []struct {
		name, body, role string
		status           int
		want             string
	}{
		{"düzenleyici", weekDraft, auth.RoleEditor, 200, `"opened":3`},
		{"yönetici", normalDraft, auth.RoleAdmin, 200, `"opened":3`},
		{"izleyici", weekDraft, auth.RoleViewer, 403, ""},
		{"bozuk gövde", `{`, auth.RoleEditor, 400, "invalid JSON"},
		{"watcher", `{"watcherJson":"{}"}`, auth.RoleEditor, 400, "watcher"},
		{"penceresiz", `{"metric":"error_rate","comparator":">","threshold":1}`, auth.RoleEditor, 400, "windowSec"},
		{"geçersiz hedef", strings.Replace(normalDraft, `"factor":3`, `"factor":1`, 1), auth.RoleEditor, 400, "factor"},
	} {
		s, _ := weekServer(t)
		if w := callWeek(s, "POST", path, c.body, c.role); w.Code != c.status || !strings.Contains(w.Body.String(), c.want) {
			t.Errorf("%s: %d %s", c.name, w.Code, w.Body)
		}
	}
}

// Ad, önem ve alıcı önizlemeyi değiştirmez (önbellekten); ölçüyü değiştiren her alan değiştirir.
func TestRuleWeekPreviewCache(t *testing.T) {
	s, calls := weekServer(t)
	post := func(mut func(map[string]any)) int {
		var m map[string]any
		_ = json.Unmarshal([]byte(normalDraft), &m)
		mut(m)
		b, _ := json.Marshal(m)
		if w := callWeek(s, "POST", "/api/alert-rules/week-preview", string(b), auth.RoleEditor); w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		return len(*calls)
	}
	target := func(k string, v any) func(map[string]any) {
		return func(m map[string]any) { m["target"].(map[string]any)[k] = v }
	}
	set := func(k string, v any) func(map[string]any) { return func(m map[string]any) { m[k] = v } }
	if post(func(map[string]any) {}) != 1 || post(set("name", "x")) != 1 || post(set("severity", "critical")) != 1 || post(set("notifyChannelIds", []string{"a"})) != 1 {
		t.Errorf("aynı ölçü yeniden okundu: %d", len(*calls))
	}
	want := 1
	for name, mut := range map[string]func(map[string]any){
		"kat": target("factor", 5), "alt sınır": set("threshold", 3), "pencere": set("windowSec", 600), "süre": set("forSec", 60),
		"bekleme": set("cooldownSec", 60), "en az istek": set("minSamples", 7), "yön": set("comparator", "<"), "kimlik": set("id", "r9"),
	} {
		if want++; post(mut) != want {
			t.Errorf("%s değişti, cevap önbellekten geldi", name)
		}
	}
}

func TestConditionRuleStatus(t *testing.T) {
	s, _ := weekServer(t)
	const path = "/api/alert-rules/condition-status"
	if w := callWeek(s, "GET", path, "", auth.RoleViewer); w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"at":0,"rules":{}}` {
		t.Errorf("boş durum: %d %s", w.Code, w.Body)
	}
	_ = s.cache.Set(context.Background(), evaluator.CondRuleStatusKey, []byte(`{"at":7,"rules":{"r1":{"code":"learning","days":2}}}`), time.Minute)
	if w := callWeek(s, "GET", path, "", auth.RoleViewer); !strings.Contains(w.Body.String(), `"r1":{"code":"learning","days":2}`) {
		t.Errorf("durum: %s", w.Body)
	}
}
