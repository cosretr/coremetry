package mcptools

// evalset_stub_shape_test.go — v0.10.2525: döngü-önce konuşma kümesinin
// (copilot/evalset/conversation/loopfirst.json) map gövdeli döngü araçları için
// sahteleri GERÇEK gövdenin biçimini taşır: üst düzey alan adları aracın
// yazdığı anahtarlardan, satır alanları gerçek satır yapısının json
// etiketlerinden (yansıma). Sahte gerçek gövdenin ALT kümesi olabilir; gerçekte
// olmayan alan, liste yerine nesne ya da nesne yerine metin kırılır. lfResult
// gövdeli yedi araç api paketinde sınanır (ai_evalset_lfstubs_test.go).

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/copilot/evalset"
)

// evalStubShape — bir aracın gerçek gövdesi: üst düzey anahtarlar ve liste
// (ya da nesne) alanlarının satır yapısı.
type evalStubShape struct {
	top  []string                // aracın yazdığı anahtarlar (kaynak işlev yanında)
	rows map[string]reflect.Type // alan → satır yapısı (liste ya da tek nesne)
}

var evalStubShapes = map[string]evalStubShape{
	// resolveEntityTool: res := {"text","candidates","count","entity_layer"} + resolved / neighbours / hint.
	"resolve_entity": {
		top:  []string{"text", "candidates", "count", "entity_layer", "resolved", "neighbours", "hint"},
		rows: map[string]reflect.Type{"candidates": reflect.TypeOf(EntityCandidate{}), "resolved": reflect.TypeOf(EntityCandidate{})},
	},
	// findTracesPayloadScaled + v2FitWithin.
	FindTracesName: {
		top: []string{"window_s", "has_more", "query", "source", "page_url", "scope_services", "page_url_scoped", "narrowed",
			"window", "entity", "applied", "reasons", "traces", "count", "truncated"},
		rows: map[string]reflect.Type{"traces": reflect.TypeOf(ftRow{})},
	},
	// searchLogsPayloadScaled + v2FitWithin.
	SearchLogsV2Name: {
		top: []string{"window_s", "total", "has_more", "query", "source", "page_url", "scope_services", "histogram", "unapplied",
			"window", "applied", "entity", "partial", "reasons", "rows", "count", "truncated"},
		rows: map[string]reflect.Type{"rows": reflect.TypeOf(slRow{})},
	},
	// explainTracePayload (bulunamadı dalı: trace_id, found, page_url, reasons).
	ExplainTraceName: {
		top: []string{"trace_id", "found", "wall_ms", "extent_ms", "root", "span_count", "error_span_count", "top_external_wait",
			"source", "page_url", "start_ms", "scope_services_in_trace", "scope_service_names", "critical_path", "error_spans",
			"reasons", "truncated"},
		rows: map[string]reflect.Type{"critical_path": reflect.TypeOf(etStep{}), "error_spans": reflect.TypeOf(etErr{})},
	},
	// searchKnowledgeTool: {"query","terms","rows","count","total","notes","note"}.
	"search_knowledge": {
		top:  []string{"query", "terms", "rows", "count", "total", "notes", "note"},
		rows: map[string]reflect.Type{"rows": reflect.TypeOf(knowledgeRow{})},
	},
}

// evalStubSingle — satır yapısı tek NESNE olan alanlar (diğerleri liste).
var evalStubSingle = map[string]bool{"resolved": true}

// evalStubJSONTags — SAF: yapının json etiket adları.
func evalStubJSONTags(rt reflect.Type) map[string]bool {
	out := map[string]bool{}
	for i := 0; i < rt.NumField(); i++ {
		if n := strings.Split(rt.Field(i).Tag.Get("json"), ",")[0]; n != "" && n != "-" {
			out[n] = true
		}
	}
	return out
}

// evalStubLeaves — $byService / $byArg sarmalını açar.
func evalStubLeaves(raw json.RawMessage) []json.RawMessage {
	var wrap map[string]map[string]json.RawMessage
	if json.Unmarshal(raw, &wrap) == nil && len(wrap) == 1 {
		for _, k := range []string{"$byService", "$byArg"} {
			if by, ok := wrap[k]; ok {
				var out []json.RawMessage
				for _, v := range by {
					out = append(out, v)
				}
				return out
			}
		}
	}
	return []json.RawMessage{raw}
}

func evalStubShapeErrs(tool string, raw json.RawMessage) []string {
	sh := evalStubShapes[tool]
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil {
		return []string{"gövde nesne değil"}
	}
	var errs []string
	for k, v := range obj {
		if !containsStr(sh.top, k) {
			errs = append(errs, "gerçek gövdede olmayan alan "+k)
			continue
		}
		rt, ok := sh.rows[k]
		if !ok {
			continue
		}
		tags := evalStubJSONTags(rt)
		var list []map[string]json.RawMessage
		var one map[string]json.RawMessage
		switch {
		case evalStubSingle[k] && json.Unmarshal(v, &one) == nil:
			list = []map[string]json.RawMessage{one}
		case !evalStubSingle[k] && json.Unmarshal(v, &list) == nil:
		default:
			errs = append(errs, k+": gerçek gövdedeki biçimde (liste / nesne) değil")
			continue
		}
		for _, row := range list {
			for f := range row {
				if !tags[f] {
					errs = append(errs, k+"."+f+": "+rt.Name()+" yapısında yok")
				}
			}
		}
	}
	if w, ok := obj["window"]; ok {
		var win map[string]int64
		if json.Unmarshal(w, &win) != nil {
			errs = append(errs, "window {from_ms,to_ms} nesnesi değil")
		}
	}
	sort.Strings(errs)
	return errs
}

func TestLoopFirstEvalStubsMatchRealShape(t *testing.T) {
	b, err := evalset.ConversationFS.ReadFile("conversation/loopfirst.json")
	if err != nil {
		t.Fatal(err)
	}
	var set struct {
		Cases []struct {
			ID    string                     `json:"id"`
			Stubs map[string]json.RawMessage `json:"stubs"`
			Turns []struct {
				Stubs map[string]json.RawMessage `json:"stubs"`
			} `json:"turns"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(b, &set); err != nil {
		t.Fatal(err)
	}
	checked := map[string]int{}
	for _, c := range set.Cases {
		all := []map[string]json.RawMessage{c.Stubs}
		for _, tr := range c.Turns {
			all = append(all, tr.Stubs)
		}
		for _, stubs := range all {
			for tool, raw := range stubs {
				if _, ok := evalStubShapes[tool]; !ok {
					continue
				}
				for _, leaf := range evalStubLeaves(raw) {
					checked[tool]++
					for _, e := range evalStubShapeErrs(tool, leaf) {
						t.Errorf("%s / %s: %s", c.ID, tool, e)
					}
				}
			}
		}
	}
	for tool := range evalStubShapes {
		if checked[tool] == 0 {
			t.Errorf("%s: kümede sahtesi yok, biçim tablosu bayat", tool)
		}
	}
}

// Denetimin kendisi: bilinen sapmalar yakalanır.
func TestEvalStubShapeErrsCatchesDrift(t *testing.T) {
	for _, tc := range []struct{ tool, raw string }{
		{"search_knowledge", `{"hits":[]}`},
		{"resolve_entity", `{"matches":[{"kind":"service","name":"x","score":1}]}`},
		{FindTracesName, `{"traces":[{"duration_ms":2400,"longest_span":"db.query"}]}`},
		{SearchLogsV2Name, `{"window":"dün","rows":[]}`},
		{SearchLogsV2Name, `{"rows":{"ts":1}}`},
		{ExplainTraceName, `"metin"`},
	} {
		if len(evalStubShapeErrs(tc.tool, json.RawMessage(tc.raw))) == 0 {
			t.Errorf("%s %s: sapma yakalanmadı", tc.tool, tc.raw)
		}
	}
	if e := evalStubShapeErrs(FindTracesName, json.RawMessage(`{"traces":[{"id":"a","root_op":"GET /","entry_svc":"s","ms":1,"spans":2,"error":false}],"count":1}`)); len(e) != 0 {
		t.Errorf("gerçek biçim reddedildi: %v", e)
	}
}
