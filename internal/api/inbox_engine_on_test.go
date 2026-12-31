package api

import (
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// Gölgede ve kapalıyken Problems sayfası bugünküyle aynıdır: aynı tür varsayılanı,
// aynı önbellek anahtarı, aynı gövde; ?old= yok sayılır.
func TestInboxEngineShadowUnchanged(t *testing.T) {
	s := &Server{}
	for _, mode := range []string{chstore.ProblemEngineOff, chstore.ProblemEngineShadowMode} {
		restore := chstore.SetProblemEngineModeForTest(mode)
		q := inboxBadgeQuery("")
		key, _ := s.inboxView(q)
		old := url.Values{}
		for k, v := range q {
			old[k] = v
		}
		old.Set(inboxOldParam, "1")
		oldKey, _ := s.inboxView(old)
		badge, features := inboxCountKey(""), shellFeatures(false)
		restore()
		if q.Get("kind") != "problem,exception,anomaly" || key != oldKey || strings.Contains(key+badge, ":engine=") {
			t.Errorf("%s: kind=%s\n%s\n%s\n%s", mode, q.Get("kind"), key, oldKey, badge)
		}
		if features["problemEngine"] != false {
			t.Errorf("%s: kabuk bayrağı açık", mode)
		}
		if b := withInboxEngine(map[string]any{"total": 1}, false, false, 7); !reflect.DeepEqual(b, map[string]any{"total": 1}) {
			t.Errorf("%s: gövde değişti: %v", mode, b)
		}
	}
}

func TestInboxEngineOnDefaults(t *testing.T) {
	s := &Server{}
	restore := chstore.SetProblemEngineModeForTest(chstore.ProblemEngineShadowMode)
	shadowBadge := inboxCountKey("")
	restore()
	defer chstore.SetProblemEngineModeForTest(chstore.ProblemEngineOn)()

	q := inboxBadgeQuery("")
	if q.Get("kind") != "problem" || shellFeatures(false)["problemEngine"] != true {
		t.Fatalf("varsayılan tür %q", q.Get("kind"))
	}
	hidden, _ := s.inboxView(q)
	q.Set(inboxOldParam, "1")
	all, _ := s.inboxView(q)
	if hidden == all || !strings.HasSuffix(hidden, ":engine=hide") || !strings.HasSuffix(all, ":engine=all") {
		t.Errorf("anahtarlar ayrışmalı:\n%s\n%s", hidden, all)
	}
	if inboxCountKey("") == shadowBadge {
		t.Error("rozet eski kipin sayısını paylaşır")
	}
	if b := withInboxEngine(map[string]any{}, true, true, 7); b["engineOn"] != true || b["engineOldHidden"] != 7 {
		t.Errorf("gizlenen sayılmalı: %v", b)
	}
	if b := withInboxEngine(map[string]any{}, true, false, 7); b["engineOldHidden"] != 0 {
		t.Errorf("gösterilirken gizli satır yok: %v", b)
	}
	if sc := inboxEngineScope(chstore.ProblemCountScope{}, true); sc.EngineOwned != chstore.EngineOwnedHide {
		t.Error("çip sayısı listeyle aynı satırları saymalı")
	}
}

// Sayım cümlesi listede olmayan anomaliyi saymaz; tür çipleri sayar.
func TestCountShownKinds(t *testing.T) {
	items := []InboxItem{
		{Kind: "problem", Priority: "P2", StartedAt: 200}, {Kind: "anomaly", Priority: "P3", StartedAt: 50},
		{Kind: "exception", Priority: "P1", StartedAt: 100, Exception: &InboxExceptionRef{Fingerprint: "ora:1"}},
	}
	counts := inboxFacetCounts(items)
	if oldest := countShownKinds(counts, items, []string{"problem"}); oldest != 100 {
		t.Errorf("en eski %d", oldest)
	}
	if counts["P1"] != 1 || counts["P2"] != 1 || counts["P3"] != 0 || counts["anomaly"] != 1 {
		t.Errorf("%v", counts)
	}
}

// Kapanan görünümü ve açık liste aynı süzgeci taşır.
func TestInboxEngineWiring(t *testing.T) {
	for _, f := range []string{"inbox.go", "inbox_closed.go"} {
		if src := readFileT(t, f); !strings.Contains(src, "HideEngineOwned:") || !strings.Contains(src, "withInboxEngine(") {
			t.Errorf("%s: süzgeç bağlı değil", f)
		}
	}
}
