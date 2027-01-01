package api

// Operatör 2027-01-01: "Okunamayan veriyi sorun yok gösteren ekranları düzelt."
// Ortak kural: okuma düşünce bayrak ya da hata; gerçekten boşken bayrak yok.
// Ham hata (iç adres taşıyabilir) hiçbir gövdeye girmez.

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

var errDown = errors.New("dial tcp 10.1.2.3:9000: connection refused")

func isNoStore(v any) bool { _, ok := v.(noStoreResult); return ok }

func TestReadFailures(t *testing.T) {
	for _, tc := range []struct {
		name string
		errs map[string]error
		want []string
	}{
		{"hepsi okundu (boş olabilir)", map[string]error{"a": nil, "b": nil}, nil},
		{"biri düştü", map[string]error{"a": nil, "b": errDown}, []string{"b"}},
		{"ikisi düştü, ada göre sıralı", map[string]error{"z": errDown, "b": errDown}, []string{"b", "z"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newReadFailures("test")
			for s, err := range tc.errs {
				if got := f.note(s, err); got != (err != nil) {
					t.Errorf("note(%s) = %v", s, got)
				}
				f.note(s, err) // yineleme tek ad kalır
			}
			if !slices.Equal(f.list(), tc.want) {
				t.Errorf("list = %v, want %v", f.list(), tc.want)
			}
			if isNoStore(f.wrap(1)) != (tc.want != nil) {
				t.Error("yalnız okunamayan bölümü olan gövde önbellek dışı kalır")
			}
			m := map[string]any{}
			f.wrapMap(m)
			if _, has := m["failed"]; has != (tc.want != nil) {
				t.Errorf("failed alanı: %v", m)
			}
			if b, _ := json.Marshal(m); strings.Contains(string(b), "10.1.2.3") {
				t.Errorf("gövde iç adres taşıyor: %s", b)
			}
		})
	}
}

func TestSettingReply_UnreadIsNotDefault(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code int
	}{{nil, 200}, {errDown, 503}} {
		w := httptest.NewRecorder()
		settingReply(w)(map[string]any{"enabled": false}, tc.err)
		if w.Code != tc.code {
			t.Errorf("err=%v: code = %d, want %d", tc.err, w.Code, tc.code)
		}
		if tc.err != nil && (strings.Contains(w.Body.String(), "enabled") || strings.Contains(w.Body.String(), "10.1.2.3")) {
			t.Errorf("okunamayan ayar varsayılan değer ya da adres döndü: %s", w.Body)
		}
	}
}

func TestStoreSectionBodies(t *testing.T) {
	if isNoStore(sectionsBody(1, nil)) || !isNoStore(sectionsBody(1, []string{"callers"})) {
		t.Error("sectionsBody: yalnız okunamayan bölüm varken önbellek dışı")
	}
	if _, err := cardinalityBody(nil, errDown); err == nil {
		t.Error("cardinality: hiçbir tablo okunamadı → hata")
	}
	if v, err := cardinalityBody(&chstore.CardinalityReport{Failed: []string{"attrKeys"}}, nil); err != nil || !isNoStore(v) {
		t.Errorf("cardinality kısmi: %v %v", v, err)
	}
	for _, failed := range []bool{false, true} {
		v, err := blastRadiusBody(chstore.BlastRadius{ProblemsFailed: failed}, nil)
		if err != nil || isNoStore(v) != failed {
			t.Errorf("blast radius failed=%v: %v %v", failed, v, err)
		}
	}
}

func TestTopologyHealth_UnreadProblemsIsNotGreen(t *testing.T) {
	for _, tc := range []struct {
		name string
		read bool
		want string
	}{{"okundu, açık Problem yok", true, "green"}, {"okunamadı", false, ""}} {
		nodes := []ServiceTopologyNode{{Name: "checkout", Kind: "service"}}
		enrichTopologyNodes(nodes, map[string]string{"checkout": "shop"}, nil, tc.read)
		if nodes[0].Health != tc.want || nodes[0].Namespace != "shop" {
			t.Errorf("%s: %+v", tc.name, nodes[0])
		}
	}
}

func TestLogsScopeHealth_UnreadProblemsIsNotGreen(t *testing.T) {
	rows := []chstore.ServiceSummary{{Name: "checkout", SpanCount: 10}}
	if got := logsScopeHealth([]string{"checkout"}, rows, nil, true)[0].Health; got != "green" {
		t.Errorf("okundu: %q", got)
	}
	if got := logsScopeHealth([]string{"checkout"}, rows, nil, false)[0].Health; got != "" {
		t.Errorf("okunamadı: %q", got)
	}
}

func TestUnansweredProbesAreOutage(t *testing.T) {
	got := unansweredProbes("ClickHouse", "Redis")
	if len(got) != 2 || got[0].Name != "ClickHouse" || got[1].Status != "outage" || got[1].Message == "" {
		t.Errorf("%+v", got)
	}
}

func TestAnnotationsBody_Unread(t *testing.T) {
	if _, has := annotationsBody(nil, false, false, false, nil).(map[string]any)["failed"]; has {
		t.Error("boş liste okunamadı demez")
	}
	if got := annotationsBody(nil, false, false, false, []string{"problems"}).(map[string]any)["failed"]; !slices.Equal(got.([]string), []string{"problems"}) {
		t.Errorf("failed = %v", got)
	}
}

func TestMarkUnreadKafkaScope(t *testing.T) {
	blocks := func() map[string]kafkaMetricBlock {
		return map[string]kafkaMetricBlock{"c": {Error: kafkaEmptyScope("consumer")}, "p": {Error: kafkaEmptyScope("producer")}}
	}
	b := blocks()
	markUnreadKafkaScope(b, kafkaServiceScope{})
	if b["c"].Error != kafkaEmptyScope("consumer") {
		t.Errorf("gerçekten boş kapsam: %q", b["c"].Error)
	}
	markUnreadKafkaScope(b, kafkaServiceScope{Failed: []string{"consumers"}})
	if b["c"].Error != "consumer servisleri okunamadı" || b["p"].Error != kafkaEmptyScope("producer") {
		t.Errorf("%+v", b)
	}
}

func TestServicesInCluster(t *testing.T) {
	cm := map[string][]string{"a": {"c1"}, "b": {"c2"}, "c": {"c1", "c2"}}
	got := servicesInCluster(cm, "c1")
	slices.Sort(got)
	if !slices.Equal(got, []string{"a", "c"}) {
		t.Errorf("%v", got)
	}
	if got := servicesInCluster(cm, "yok"); got == nil || len(got) != 0 {
		t.Errorf("eşleşme yokken boş ama nil olmayan liste: %v", got)
	}
}

func TestExplainLines_UnreadIsNotZero(t *testing.T) {
	if s := sloBurnLine("fast", time.Hour, 0, 0, 14.4, nil); !strings.Contains(s, "rate=0.00") {
		t.Errorf("okundu: %s", s)
	}
	if s := sloBurnLine("fast", time.Hour, 0, 0, 14.4, errDown); !strings.Contains(s, "NOT READ") || strings.Contains(s, "rate=") || strings.Contains(s, "10.1.2.3") {
		t.Errorf("okunamadı: %s", s)
	}
	if a, b := runbookSimilarNote(0, nil), runbookSimilarNote(0, errDown); !strings.Contains(a, "No past resolutions") || !strings.Contains(b, "could not be read") {
		t.Errorf("%q / %q", a, b)
	}
	in := pmEvidenceInput{}
	if s := renderPostmortemEvidence(in); strings.Contains(s, "OKUNAMADI") {
		t.Errorf("boş kayıt okunamadı denmez: %s", s)
	}
	in.EventsErr, in.ProblemsErr = errDown, errDown
	if s := renderPostmortemEvidence(in); strings.Count(s, "OKUNAMADI") != 2 || strings.Contains(s, "10.1.2.3") {
		t.Errorf("iki bölüm de okunamadı denmeli: %s", s)
	}
}

func TestProblemInsight_UnreadSections(t *testing.T) {
	p := chstore.Problem{ID: "p1", Service: "checkout", StartedAt: 1}
	if got := buildProblemInsight(p, nil, nil, nil, nil); strings.Contains(got.Note, "okunamadı") || got.Failed != nil {
		t.Errorf("boş: %+v", got)
	}
	got := buildProblemInsight(p, nil, nil, nil, []string{"hypothesis", "similar"})
	if !strings.Contains(got.Note, "hipotez okunamadı") || strings.Contains(got.Note, "henüz hesaplanmadı") || len(got.Failed) != 2 {
		t.Errorf("okunamadı: %+v", got)
	}
}
