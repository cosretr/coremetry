package api

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/cosrelearn"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

func setToolExamples(t *testing.T, mode string) {
	t.Helper()
	prev := chstore.CurrentCosreConversation()
	c := prev
	c.ToolExamples = mode
	chstore.SetCosreConversation(c)
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
}

func withToolExamplePool(t *testing.T, exs ...cosrelearn.ToolExample) {
	t.Helper()
	prev := toolExamplePoolCur.Load()
	setToolExamplePool(exs)
	t.Cleanup(func() { toolExamplePoolCur.Store(prev) })
}

func toolEx(id, team, q string, at int64, steps ...cosrelearn.ToolExampleStep) cosrelearn.ToolExample {
	return cosrelearn.ToolExample{V: cosrelearn.ToolExampleVersion, ID: id, Team: team, QuestionTpl: q,
		Tokens: cosrelearn.ToolExampleTokens(q), Steps: steps, At: at}
}

func step(tool string, args ...string) cosrelearn.ToolExampleStep {
	m := map[string]string{}
	for i := 0; i+1 < len(args); i += 2 {
		m[args[i]] = args[i+1]
	}
	return cosrelearn.ToolExampleStep{Tool: tool, Args: m}
}

// Döngü-önce yüzey rotası cosrelearn aynasıyla aynı (kurucu yüzeyi böyle süzer).
func TestToolExampleLoopFirstRouteMirror(t *testing.T) {
	if cosrelearn.LoopFirstSurfaceRoute != loopFirstRoute {
		t.Fatalf("ayna %q ≠ %q", cosrelearn.LoopFirstSurfaceRoute, loopFirstRoute)
	}
}

func TestPickToolExamples(t *testing.T) {
	catalog := map[string]map[string]bool{
		"resolve_entity": {"name": true},
		"service_health": {"service": true, "range_s": true},
		"find_traces":    {"service": true, "sort": true},
		"free_schema":    nil, // şema bilinmiyor → anahtar denetlenmez
	}
	slow := toolEx("a", "team-a", "<servis> son 1 saatte neden yavaş", 10,
		step("resolve_entity", "name", "<servis>"), step("service_health", "service", "<servis>", "range_s", "3600"))
	slowDup := toolEx("b", "team-a", "<servis> neden yavaş", 20,
		step("resolve_entity", "name", "<servis>"), step("service_health", "service", "<servis>"))
	traces := toolEx("c", "team-a", "<servis> yavaş trace göster", 5, step("find_traces", "service", "<servis>", "sort", "slowest"))
	offCat := toolEx("d", "team-a", "<servis> son 1 saatte neden yavaş", 30, step("gone_tool", "service", "<servis>"))
	oldArg := toolEx("e", "team-a", "<servis> son 1 saatte neden yavaş", 40, step("service_health", "svc", "<servis>"))
	free := toolEx("f", "team-a", "<servis> son 1 saatte neden yavaş", 1, step("free_schema", "anything", "x"))
	hidden := toolEx("g", "team-a", "<servis> son 1 saatte neden yavaş", 50, step("find_traces"))
	hidden.Hidden = true
	unrelated := toolEx("h", "team-a", "kafka consumer lag nedir", 60, step("find_traces"))

	q := toolExampleQuery{Question: "<servis> son 1 saatte neden yavaş", Catalog: catalog}
	for _, tc := range []struct {
		name string
		pool []cosrelearn.ToolExample
		q    toolExampleQuery
		want []string
	}{
		{"en iyi, aynı dizi tekilleşir", []cosrelearn.ToolExample{slow, slowDup, traces}, q, []string{"a", "c"}},
		{"katalog dışı araç düşer", []cosrelearn.ToolExample{offCat}, q, nil},
		{"eski argüman anahtarı düşer", []cosrelearn.ToolExample{oldArg}, q, nil},
		{"şema bilinmiyor → kabul", []cosrelearn.ToolExample{free}, q, []string{"f"}},
		{"gizli düşer", []cosrelearn.ToolExample{hidden}, q, nil},
		{"eşik altı", []cosrelearn.ToolExample{unrelated}, q, nil},
		{"boş soru", []cosrelearn.ToolExample{slow}, toolExampleQuery{Question: "??", Catalog: catalog}, nil},
		{"en çok 2", []cosrelearn.ToolExample{slow, traces, free}, q, []string{"a", "f"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, h := range pickToolExamples(tc.pool, tc.q) {
				got = append(got, h.Ex.ID)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("seçim %v, beklenen %v", got, tc.want)
			}
		})
	}
	// Aynı cevap sınıfı ve aynı skill kümesi +0,1'er.
	bonus := slow
	bonus.AnswerClass, bonus.Skills = "cause", []string{"health", "traces"}
	base := pickToolExamples([]cosrelearn.ToolExample{slow}, q)
	qb := q
	qb.Class, qb.Skills = "cause", []string{"traces", "health"}
	more := pickToolExamples([]cosrelearn.ToolExample{bonus}, qb)
	if len(base) != 1 || len(more) != 1 || more[0].Score-base[0].Score < 0.199 {
		t.Fatalf("sınıf + skill eki: %v → %v", base, more)
	}
}

// Takım süzgeci: yalnız kullanıcının takımının örnekleri; takımsız → yok; gizli bellekte yok.
func TestToolExamplePoolTeamFilter(t *testing.T) {
	a := toolEx("a", "team-a", "x", 1, step("t"))
	b := toolEx("b", "team-b", "x", 1, step("t"))
	h := toolEx("h", "team-a", "x", 1, step("t"))
	h.Hidden = true
	none := toolEx("n", "", "x", 1, step("t"))
	withToolExamplePool(t, a, b, h, none)
	if got := currentToolExamples("team-a"); len(got) != 1 || got[0].ID != "a" {
		t.Fatalf("team-a: %+v", got)
	}
	if got := currentToolExamples(""); len(got) != 0 {
		t.Fatalf("takımsız kullanıcıya örnek yok: %+v", got)
	}
}

func TestToolExamplesShadowNote(t *testing.T) {
	withToolExamplePool(t, toolEx("a", "team-a", "<servis> son 1 saatte neden yavaş", 1, step("resolve_entity", "name", "<servis>")))
	tools := []mcp.Tool{{Name: "resolve_entity", InputSchema: map[string]any{"properties": map[string]any{"name": map[string]any{}}}}}
	us := userScope{Team: "team-a", Services: []string{"checkout"}}
	const q = "checkout son 1 saatte neden yavaş"
	setToolExamples(t, chstore.CosreToolExamplesOff)
	if n := toolExamplesShadow(loopFirstTurn{On: true}, q, us, tools, nil); n.Ran {
		t.Fatalf("off: getirim koşmamalı: %+v", n)
	}
	setToolExamples(t, chstore.CosreToolExamplesShadow)
	if n := toolExamplesShadow(loopFirstTurn{}, q, us, tools, nil); n.Ran {
		t.Fatalf("döngü-önce değil: koşmamalı: %+v", n)
	}
	n := toolExamplesShadow(loopFirstTurn{On: true}, q, us, tools, nil)
	if !n.Ran || n.N != 1 || n.First != "resolve_entity" || n.Sim < 35 {
		t.Fatalf("shadow notu: %+v", n)
	}
	if n := toolExamplesShadow(loopFirstTurn{On: true}, q, userScope{}, tools, nil); !n.Ran || n.N != 0 {
		t.Fatalf("takımsız: koşar, örnek yok: %+v", n)
	}
	x := &chatExchange{}
	x.noteToolExamples(n)
	x.noteToolExamples(toolExampleNote{}) // boş not dokunmaz
	if !x.loopShape.ExRan || x.loopShape.Ex != 1 || x.loopShape.ExFirst != "resolve_entity" {
		t.Fatalf("künye: %+v", x.loopShape)
	}
	(*chatExchange)(nil).noteToolExamples(n)
}

// Dilim 1 sözleşmesi: shadow (örnek BULUNSA da) istek baytı off ile aynı.
func TestToolExamplesShadowSameRequestBytes(t *testing.T) {
	setLoopFirst(t, chstore.CosreLoopFirstAll)
	setSkillMode(t, chstore.CosreSkillModeOff)
	withToolExamplePool(t, toolEx("a", "team-a", "checkout sağlığı nasıl", 1, // sahte kapsamda servis listesi yok: soru şablonsuz eşleşir
		step(mcptools.LFServiceHealthName), step("resolve_entity")))
	prevTeam, prevObs := toolExamplesTeamSeam, toolExamplesObserve
	t.Cleanup(func() { toolExamplesTeamSeam, toolExamplesObserve = prevTeam, prevObs })
	toolExamplesTeamSeam = func() string { return "team-a" }
	var notes []toolExampleNote
	toolExamplesObserve = func(n toolExampleNote) { notes = append(notes, n) }
	call := &[2]string{mcptools.LFServiceHealthName, `{"service":"checkout"}`}
	const q = "checkout sağlığı nasıl?"

	setToolExamples(t, chstore.CosreToolExamplesOff)
	off := lfV2Exchange(t, auth.RoleViewer, q, call)
	if len(notes) != 0 {
		t.Fatalf("off: getirim koşmamalı: %+v", notes)
	}
	setToolExamples(t, chstore.CosreToolExamplesShadow)
	shadow := lfV2Exchange(t, auth.RoleViewer, q, call)
	if len(notes) != 1 || notes[0].N != 1 {
		t.Fatalf("shadow: örnek bulunmalı (test ısırmalı): %+v", notes)
	}
	if !reflect.DeepEqual(lfDigests(off.bodies), lfDigests(shadow.bodies)) {
		t.Fatal("shadow: model istek gövdeleri off ile bayt aynı olmalı")
	}
	if off.stream != shadow.stream {
		t.Fatal("shadow: istemci akışı off ile aynı olmalı")
	}
	for _, b := range shadow.bodies {
		if strings.Contains(string(b), "İŞE YARAYAN ARAÇ SIRASI") {
			t.Fatal("dilim 1'de istem bloğu yok")
		}
	}
}

func TestMergeCosreConversationPutToolExamples(t *testing.T) {
	cur := chstore.DefaultCosreConversation()
	for _, tc := range []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"shadow", chstore.CosreToolExamplesShadow, false},
		{"on", chstore.CosreToolExamplesOn, false},
		{"off", chstore.CosreToolExamplesOff, false},
		{"maybe", "", true},
	} {
		v := tc.in
		got, err := mergeCosreConversationPut(cur, cosreConversationPut{ToolExamples: &v})
		if (err != nil) != tc.wantErr || (!tc.wantErr && got.ToolExamples != tc.want) {
			t.Errorf("%q → %q %v", tc.in, got.ToolExamples, err)
		}
	}
}

func TestEmbeddedEvalQuestionTokens(t *testing.T) {
	if n := len(embeddedEvalQuestionTokens()); n < 50 {
		t.Fatalf("gömülü küme soruları okunmalı (sızıntı süzgeci): %d", n)
	}
	got := jsonUserStrings([]byte(`{"cases":[{"user":"a b"},{"turns":[{"user":"c d"}],"why":"x"}]}`))
	if len(got) != 2 {
		t.Fatalf("user dizeleri: %v", got)
	}
}

func TestDecodeToolExampleHide(t *testing.T) {
	for _, tc := range []struct {
		body    string
		want    bool
		wantErr bool
	}{
		{"", true, false},
		{`{}`, true, false},
		{`{"hidden":true}`, true, false},
		{`{"hidden":false}`, false, false},
		{`{"hidden":"x"}`, false, true},
	} {
		got, err := decodeToolExampleHide(strings.NewReader(tc.body))
		if got != tc.want || (err != nil) != tc.wantErr {
			t.Errorf("%q → %v %v", tc.body, got, err)
		}
	}
}

type memToolExampleStore struct{ rows map[string]chstore.SavedView }

func (m *memToolExampleStore) ListCosreToolExampleRows(context.Context) ([]chstore.SavedView, error) {
	var out []chstore.SavedView
	for _, v := range m.rows {
		out = append(out, v)
	}
	return out, nil
}
func (m *memToolExampleStore) GetSavedView(_ context.Context, id string) (*chstore.SavedView, error) {
	if v, ok := m.rows[id]; ok {
		return &v, nil
	}
	return nil, nil
}
func (m *memToolExampleStore) UpsertCosreToolExampleRows(_ context.Context, rows []chstore.SavedView) error {
	for _, v := range rows {
		m.rows[v.ID] = v
	}
	return nil
}

func TestToolExampleRoutes(t *testing.T) {
	st := &memToolExampleStore{rows: map[string]chstore.SavedView{}}
	prev := toolExampleAdminStoreOf
	toolExampleAdminStoreOf = func(*Server) toolExampleAdminStore { return st }
	t.Cleanup(func() { toolExampleAdminStoreOf = prev })
	ex := toolEx(cosrelearn.ToolExampleRowID("e1"), "team-a", "<servis> neden yavaş", time.Now().UnixMilli(), step("resolve_entity"))
	row, err := cosrelearn.ToolExampleRow(ex)
	if err != nil {
		t.Fatal(err)
	}
	st.rows[row.ID] = row
	h := newEvalHarness(t, false, evalTestCases())
	h.s.registerToolExampleRoutes(h.mux)

	if w := h.do(t, http.MethodGet, "/api/ai/tool-examples", "", auth.RoleEditor); w.Code != http.StatusForbidden {
		t.Fatalf("editor liste: %d", w.Code)
	}
	w := h.do(t, http.MethodGet, "/api/ai/tool-examples", "", auth.RoleAdmin)
	var list toolExampleList
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || w.Code != 200 || len(list.Examples) != 1 || list.PoolMax != 500 {
		t.Fatalf("liste %d: %s", w.Code, w.Body.String())
	}
	if w := h.do(t, http.MethodPost, "/api/ai/tool-examples/"+row.ID+"/hide", "", auth.RoleEditor); w.Code != http.StatusForbidden {
		t.Fatalf("editor gizleme: %d", w.Code)
	}
	if w := h.do(t, http.MethodPost, "/api/ai/tool-examples/toolex-nope/hide", "", auth.RoleAdmin); w.Code != http.StatusNotFound {
		t.Fatalf("olmayan örnek: %d", w.Code)
	}
	if w := h.do(t, http.MethodPost, "/api/ai/tool-examples/"+row.ID+"/hide", "", auth.RoleAdmin); w.Code != http.StatusOK {
		t.Fatalf("gizleme %d: %s", w.Code, w.Body.String())
	}
	got, ok := cosrelearn.DecodeToolExample(st.rows[row.ID])
	if !ok || !got.Hidden {
		t.Fatalf("satır gizli yazılmalı: %+v", got)
	}
	select {
	case e := <-h.s.auditQ:
		if e.Action != "ai.tool_example.hide" || e.TargetID != row.ID {
			t.Fatalf("audit: %+v", e)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("gizleme audit yazmadı")
	}
	if w := h.do(t, http.MethodPost, "/api/ai/tool-examples/"+row.ID+"/hide", `{"hidden":false}`, auth.RoleAdmin); w.Code != http.StatusOK {
		t.Fatalf("geri açma: %d", w.Code)
	}
	if got, _ := cosrelearn.DecodeToolExample(st.rows[row.ID]); got.Hidden {
		t.Fatal("geri açılmalı")
	}
}
