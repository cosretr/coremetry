package cosrelearn

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

var toolExNow = time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

// toolExRow — uygun bir döngü-önce turu (testler tek alanı bozar).
func toolExRow(id string, at time.Time) chstore.CosreInteraction {
	return chstore.CosreInteraction{
		ExchangeID: id, ConversationID: "c-" + id, CreatedAt: at, UserID: "u1", UserEmail: "u1@example.test",
		Tier: "loop", Surface: "turn:loop/loop_first", Question: "checkout son 1 saatte neden yavaş",
		AnswerChars: 120, Model: "model-a", TotalMs: 4000, Status: "ok",
		Tools: []chstore.CosreTool{
			{Name: "resolve_entity", Args: `{"name":"checkout"}`, OK: true},
			{Name: "load_skill", Args: `{"skill":"traces"}`, OK: true},
			{Name: "service_health", Args: `{"service":"checkout","range_s":3600}`, OK: true},
			{Name: "find_traces", Args: `{"service":"checkout","sort":"slowest"}`, OK: true},
		},
	}
}

func TestToolExampleIneligible(t *testing.T) {
	old := toolExNow.Add(-time.Hour)
	base := func() ToolExampleInput { return ToolExampleInput{Row: toolExRow("e1", old), Team: "team-a"} }
	evalQs := []map[string]bool{QuestionTokens("payments hata oranı neden arttı")}
	for _, tc := range []struct {
		name string
		mut  func(*ToolExampleInput)
		want string
	}{
		{"uygun", func(*ToolExampleInput) {}, ""},
		{"hakem grounded", func(in *ToolExampleInput) { in.Verdict = "grounded" }, ""},
		{"hakem no_claims", func(in *ToolExampleInput) { in.Verdict = "no_claims" }, ""},
		{"döngü-önce değil", func(in *ToolExampleInput) { in.Row.Surface = "turn:loop" }, ToolExNotLoopFirst},
		{"şikâyet penceresi dolmadı", func(in *ToolExampleInput) { in.Row.CreatedAt = toolExNow.Add(-5 * time.Minute) }, ToolExSettling},
		{"başarısız tur", func(in *ToolExampleInput) { in.Failed = []string{FailReask} }, ToolExFailed},
		{"kanıtsız", func(in *ToolExampleInput) { in.Row.NoEvidence = true }, ToolExNoEvidence},
		{"boş cevap", func(in *ToolExampleInput) { in.Row.AnswerChars = 0 }, ToolExEmptyAnswer},
		{"boş cevap bayrağı", func(in *ToolExampleInput) { in.Row.EmptyAnswer = true }, ToolExEmptyAnswer},
		{"araç yok", func(in *ToolExampleInput) { in.Row.Tools = nil }, ToolExNoTools},
		{"araç hatası", func(in *ToolExampleInput) { in.Row.Tools[2].OK = false }, ToolExToolNotOK},
		{"arg_bad", func(in *ToolExampleInput) { in.Loop = &LoopShape{ArgChecked: 3, ArgBad: 1} }, ToolExArgBad},
		{"ungrounded", func(in *ToolExampleInput) { in.Verdict = "ungrounded" }, ToolExVerdict},
		{"judge_error", func(in *ToolExampleInput) { in.Verdict = "judge_error" }, ToolExVerdict},
		{"aday vaka kaynağı", func(in *ToolExampleInput) { in.Excluded = true }, ToolExEvalLeak},
		{"gömülü soru", func(in *ToolExampleInput) { in.Row.Question = "payments hata oranı neden arttı?" }, ToolExEvalLeak},
		{"takımsız", func(in *ToolExampleInput) { in.Team = " " }, ToolExNoTeam},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := base()
			in.Row.Tools = append([]chstore.CosreTool(nil), in.Row.Tools...)
			tc.mut(&in)
			if got := ToolExampleIneligible(in, evalQs, toolExNow); got != tc.want {
				t.Fatalf("gerekçe %q, beklenen %q", got, tc.want)
			}
		})
	}
}

func TestTemplateTurn(t *testing.T) {
	q, steps, ok := TemplateTurn("checkout son 1 saatte neden yavaş, trace 4bf92f3577b34da6a3ce929d0e0e4736 pod checkout-7d9f-abc",
		[]chstore.CosreTool{
			{Name: "resolve_entity", Args: `{"name":"checkout"}`},
			{Name: "load_skill", Args: `{"skill":"traces"}`},
			{Name: "service_health", Args: `{"service":"checkout","range_s":3600,"env":"prod-x"}`},
			{Name: "service_health", Args: `{"service":"checkout","range_s":3600,"env":"prod-x"}`},
			{Name: "pod_logs", Args: `{"pod":"checkout-7d9f-abc","limit":50,"since":1765880000000,"level":"error","query":"timeout talep"}`},
			{Name: "explain_trace", Args: `{"trace_id":"4bf92f3577b34da6a3ce929d0e0e4736","problem_id":"p-1","services":["checkout","orders"]}`},
		})
	if !ok {
		t.Fatal("şablon kurulmalı")
	}
	if q != "<servis> son 1 saatte neden yavaş, trace <trace_id> pod <pod>" {
		t.Errorf("soru şablonu: %q", q)
	}
	want := []ToolExampleStep{
		{Tool: "resolve_entity", Args: map[string]string{"name": "<servis>"}},
		{Tool: "service_health", Args: map[string]string{"service": "<servis>", "range_s": "3600", "env": "<ortam>"}},
		{Tool: "pod_logs", Args: map[string]string{"pod": "<pod>", "limit": "50", "since": "<zaman>", "level": "error", "query": "<metin>"}},
		{Tool: "explain_trace", Args: map[string]string{"trace_id": "<trace_id>", "problem_id": "<kimlik>", "services": "[<servis>]"}},
	}
	if len(steps) != len(want) {
		t.Fatalf("adımlar (load_skill atlanır, ardışık özdeş tekilleşir): %+v", steps)
	}
	for i := range want {
		if !sameStep(steps[i], want[i]) {
			t.Errorf("adım %d: %+v, beklenen %+v", i, steps[i], want[i])
		}
	}
	for _, st := range steps {
		for _, v := range st.Args {
			for _, leak := range []string{"checkout", "prod-x", "4bf92f", "timeout", "p-1"} {
				if strings.Contains(v, leak) {
					t.Errorf("argümanda değer kaldı: %q", v)
				}
			}
		}
	}
	for _, tc := range []struct {
		name  string
		tools []chstore.CosreTool
	}{
		{"bozuk JSON", []chstore.CosreTool{{Name: "service_health", Args: `{"service":"chec`}}},
		{"yalnız meta", []chstore.CosreTool{{Name: "load_skill", Args: `{}`}}},
		{"6'dan uzun", func() []chstore.CosreTool {
			var ts []chstore.CosreTool
			for i := range 7 {
				ts = append(ts, chstore.CosreTool{Name: "t" + string(rune('a'+i))})
			}
			return ts
		}()},
	} {
		if _, _, ok := TemplateTurn("soru", tc.tools); ok {
			t.Errorf("%s: şablon reddedilmeli", tc.name)
		}
	}
}

func TestToolExampleRowRoundTrip(t *testing.T) {
	ex, ok := BuildToolExample(ToolExampleInput{Row: toolExRow("e1", toolExNow.Add(-time.Hour)), Team: "team-a",
		Loop: &LoopShape{Skills: "traces+health", Ex: 1, ExRan: true}, Verdict: "grounded"},
		ToolExampleEnv{Class: func(string) string { return "cause" }, CatalogVer: "v-test"}, toolExNow)
	if !ok {
		t.Fatal("örnek kurulmalı")
	}
	if !ex.FromEx || !ex.Grounded || ex.AnswerClass != "cause" || len(ex.Skills) != 2 || ex.Skills[0] != "health" {
		t.Errorf("künye alanları: %+v", ex)
	}
	if ex.ID != ToolExampleRowID("e1") || !strings.HasPrefix(ex.ID, ToolExampleIDPrefix) {
		t.Errorf("deterministik kimlik: %q", ex.ID)
	}
	v, err := ToolExampleRow(ex)
	if err != nil || len(v.QueryString) > ToolExampleRowMaxBytes || v.Page != chstore.CosreToolExamplePage {
		t.Fatalf("satır: %v %d", err, len(v.QueryString))
	}
	for _, leak := range []string{"checkout", "\"answer\"", "output"} {
		if strings.Contains(strings.ToLower(v.QueryString), leak) {
			t.Errorf("satırda değer / cevap izi: %q in %s", leak, v.QueryString)
		}
	}
	back, ok := DecodeToolExample(v)
	if !ok || back.ID != ex.ID || len(back.Steps) != 3 {
		t.Fatalf("geri okuma: %+v", back)
	}
	v.Name = ""
	if _, ok := DecodeToolExample(v); ok {
		t.Error("tombstone okunmamalı")
	}
}

func TestPlanToolExamplePool(t *testing.T) {
	env := ToolExampleEnv{UserTeams: map[string]string{"u1": "team-a"}}
	at := toolExNow.Add(-2 * time.Hour)
	e2 := toolExRow("e2", at.Add(time.Hour)) // yeniden sorma penceresinin dışında
	e2.Question = "orders hata oranı ne durumda"
	rows := []chstore.CosreInteraction{toolExRow("e1", at), e2}
	// Oy sinyali (👎) uygunluğu etkilemez: girdi olarak yok sayılır.
	sigs := []chstore.CosreSignal{{ExchangeID: "e1", Kind: SigThumbsDown}, {ExchangeID: "e2", Kind: SigThumbsUp}}
	plan := PlanToolExamplePool(rows, sigs, nil, nil, env, toolExNow)
	if len(plan.Add) != 2 || len(plan.Drop) != 0 {
		t.Fatalf("iki yeni satır beklenir (oy etkisiz): %+v", plan)
	}
	// Mevcut satır (gizli) yeniden yazılmaz; pencere dışı satır düşer.
	hidden := plan.Add[0]
	hidden.Hidden = true
	stale := ToolExample{V: ToolExampleVersion, ID: "toolex-old", Team: "team-a", At: toolExNow.Add(-31 * 24 * time.Hour).UnixMilli(),
		Steps: []ToolExampleStep{{Tool: "x"}}}
	plan = PlanToolExamplePool(rows, sigs, nil, []ToolExample{hidden, stale}, env, toolExNow)
	if len(plan.Add) != 1 || plan.Add[0].ID == hidden.ID {
		t.Errorf("mevcut satır yeniden yazılmamalı: %+v", plan.Add)
	}
	if len(plan.Drop) != 1 || plan.Drop[0].ID != "toolex-old" {
		t.Errorf("pencere dışı satır düşmeli: %+v", plan.Drop)
	}
	// Başarısız tur (loop_stop round_cap) ve ungrounded girmez.
	sigs = append(sigs, chstore.CosreSignal{ExchangeID: "e1", Kind: SigLoopStop, Detail: "stop=round_cap rounds=6 calls=6 tools=12 schema_bytes=100 loop_first=1"})
	plan = PlanToolExamplePool(rows, sigs, map[string]string{"e2": "ungrounded"}, nil, env, toolExNow)
	if len(plan.Add) != 0 {
		t.Errorf("round_cap ve ungrounded düşmeli: %+v", plan.Add)
	}
}

func TestPlanToolExamplePoolCaps(t *testing.T) {
	var existing []ToolExample
	for i := range ToolExamplePoolMax + 20 {
		existing = append(existing, ToolExample{V: ToolExampleVersion, ID: ToolExampleRowID(string(rune(0x100 + i))), Team: "team-a",
			At: toolExNow.Add(-time.Duration(i+1) * time.Minute).UnixMilli(), FromEx: i%3 != 0, Steps: []ToolExampleStep{{Tool: "x"}}})
	}
	plan := PlanToolExamplePool(nil, nil, nil, existing, ToolExampleEnv{}, toolExNow)
	kept := len(existing) - len(plan.Drop)
	nonEx, withEx := 0, 0
	dropped := map[string]bool{}
	for _, d := range plan.Drop {
		dropped[d.ID] = true
	}
	for _, e := range existing {
		if dropped[e.ID] {
			continue
		}
		if e.FromEx {
			withEx++
		} else {
			nonEx++
		}
	}
	if kept > ToolExamplePoolMax {
		t.Errorf("tavan %d aşıldı: %d", ToolExamplePoolMax, kept)
	}
	if withEx > nonEx {
		t.Errorf("kendini besleme tavanı: örnekli %d > örneksiz %d", withEx, nonEx)
	}
}

func TestLoopStopToolExampleFields(t *testing.T) {
	base := LoopShape{Stop: "answer", Rounds: 2, LoopFirst: true}
	if d := LoopStopDetail(base); strings.Contains(d, " ex=") {
		t.Fatalf("getirim koşmadı: künye bayt aynı olmalı: %q", d)
	}
	l := base
	l.ExRan = true
	if d := LoopStopDetail(l); !strings.Contains(d, " ex=0") || strings.Contains(d, "exsim") {
		t.Errorf("örnek yok: yalnız ex=0: %q", d)
	}
	l.Ex, l.ExSim, l.ExFirst = 2, 47, "resolve_entity"
	d := LoopStopDetail(l)
	if !strings.Contains(d, " ex=2 exsim=47 exfirst=resolve_entity") {
		t.Errorf("künye: %q", d)
	}
	back := ParseLoopStopDetail(d)
	if !back.ExRan || back.Ex != 2 || back.ExSim != 47 || back.ExFirst != "resolve_entity" {
		t.Errorf("geri okuma: %+v", back)
	}
}

// Builder oy okumaz (votes_weak_test emsali): kaynakta oy okuyucusu ya da oy sinyali adı yok.
func TestToolExampleBuilderReadsNoVotes(t *testing.T) {
	b, err := os.ReadFile("tool_examples.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	for _, n := range append([]string{"SigThumbs", "ai_feedback FINAL", "AIFeedback"}, readerNeedles...) {
		if strings.Contains(src, n) {
			t.Errorf("tool_examples.go %q okumamalı", n)
		}
	}
}

type fakeToolExStore struct {
	rows    []chstore.CosreInteraction
	written []chstore.SavedView
}

func (f *fakeToolExStore) ListCosreToolExampleSources(context.Context, time.Time, time.Time) ([]chstore.CosreInteraction, error) {
	return f.rows, nil
}
func (f *fakeToolExStore) ListCosreSignals(context.Context, time.Time, time.Time) ([]chstore.CosreSignal, error) {
	return nil, nil
}
func (f *fakeToolExStore) CosreGroundingVerdicts(context.Context, time.Time, time.Time) (map[string]string, error) {
	return nil, nil
}
func (f *fakeToolExStore) ListCosreToolExampleRows(context.Context) ([]chstore.SavedView, error) {
	return f.written, nil
}
func (f *fakeToolExStore) UpsertCosreToolExampleRows(_ context.Context, rows []chstore.SavedView) error {
	f.written = append(f.written, rows...)
	return nil
}

func TestRunToolExamplePoolIdempotent(t *testing.T) {
	st := &fakeToolExStore{rows: []chstore.CosreInteraction{toolExRow("e1", toolExNow.Add(-time.Hour))}}
	env := ToolExampleEnv{UserTeams: map[string]string{"u1": "team-a"}}
	a, d, err := RunToolExamplePool(context.Background(), st, env, toolExNow)
	if err != nil || a != 1 || d != 0 {
		t.Fatalf("ilk koşu: %d %d %v", a, d, err)
	}
	a, d, err = RunToolExamplePool(context.Background(), st, env, toolExNow)
	if err != nil || a != 0 || d != 0 {
		t.Fatalf("ikinci koşu yazmamalı: %d %d %v", a, d, err)
	}
}
