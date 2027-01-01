package mcptools

// evalset_stub_shape_test.go — v0.10.2525: döngü-önce konuşma kümesinin
// (copilot/evalset/conversation/loopfirst.json) sahteleri GERÇEK gövdenin
// biçimini taşır. Sahte gerçek gövdenin ALT kümesi olabilir; gerçekte olmayan
// alan, liste yerine nesne, nesne yerine metin, sayı yerine dize kırılır.
// lfResult gövdeli yedi araç api paketinde sınanır (ai_evalset_lfstubs_test.go).
//
// v0.10.2528: uzman araçlar (skill Extra'ları ve çekirdek) eklendi; denetim
// yansımayla İÇ İÇE iner (satırın alanı da gerçek tipine göre denetlenir).
// Üst düzey anahtarlar gövdesi YAPI olan araçta yapının json etiketlerinden
// türetilir (evalStubTopFromStruct); gövdesi map olarak kurulan araçta el
// listesidir (kaynak işlev yanında yazılı) — liste evalStubShapes'te `hand`.

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/anomaly"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot/evalset"
)

// evalStubShape — bir aracın gerçek gövdesi: üst düzey anahtar → değerin
// gerçek tipi (nil = tip denetlenmez, yalnız anahtar).
type evalStubShape struct {
	top  map[string]reflect.Type
	hand bool // gövde map olarak kurulur: anahtarlar el listesi
}

var (
	tStr    = reflect.TypeOf("")
	tInt    = reflect.TypeOf(0)
	tBool   = reflect.TypeOf(false)
	tFloat  = reflect.TypeOf(0.0)
	tStrs   = reflect.TypeOf([]string{})
	tWindow = reflect.TypeOf(map[string]int64{})
)

// evalStubHand — map gövdeli aracın el listesi.
func evalStubHand(top map[string]reflect.Type) evalStubShape {
	return evalStubShape{top: top, hand: true}
}

// evalStubTopFromStruct — gövdesi yapı olan aracın anahtarları json
// etiketlerinden; over yalnız `any` tipli alanın gerçek biçimini verir.
func evalStubTopFromStruct(rt reflect.Type, over map[string]reflect.Type) evalStubShape {
	top := evalStubFields(rt)
	for k, v := range over {
		if _, ok := top[k]; !ok {
			panic("evalStubTopFromStruct: " + rt.Name() + " yapısında " + k + " yok")
		}
		top[k] = v
	}
	return evalStubShape{top: top}
}

// Gövdesi map olarak kurulan döngü dışı alt gövdeler: tipleri işlev içinde
// yerel ya da map olduğu için burada aynası durur (kaynak yanında yazılı).
type (
	// myServicesPayloadScaled içindeki yerel `row`.
	evalStubMyServiceRow struct {
		Service      string  `json:"service"`
		ErrorRatePct float64 `json:"error_rate_pct"`
		ErrorCount   uint64  `json:"error_count"`
		SpanCount    uint64  `json:"span_count"`
		P99Ms        float64 `json:"p99_ms"`
		OpenProblems *int    `json:"open_problems,omitempty"`
	}
	// runQueryLogs: data := {"hasMore","logs","unapplied"}.
	evalStubQueryLogsData struct {
		HasMore   bool     `json:"hasMore"`
		Logs      []qlRow  `json:"logs"`
		Unapplied []string `json:"unapplied"`
	}
	// runQueryTraces: data := {"hasMore","traces","serviceTotals"}.
	evalStubQueryTracesData struct {
		HasMore       bool       `json:"hasMore"`
		Traces        []qtTrace  `json:"traces"`
		ServiceTotals *qtSummary `json:"serviceTotals"`
	}
	// explainTracePayloadScaled: "root" = {service, name, duration_ms}.
	evalStubTraceRoot struct {
		Service    string  `json:"service"`
		Name       string  `json:"name"`
		DurationMs float64 `json:"duration_ms"`
	}
	// get_problem_root_cause: "topException" = {type, message, occurrences}.
	evalStubTopException struct {
		Type        string `json:"type"`
		Message     string `json:"message"`
		Occurrences uint64 `json:"occurrences"`
	}
)

var evalStubShapes = map[string]evalStubShape{
	// resolveEntityTool: res := {"text","candidates","count","entity_layer"} + resolved / neighbours / hint.
	"resolve_entity": evalStubHand(map[string]reflect.Type{"text": tStr, "candidates": reflect.TypeOf([]EntityCandidate{}), "count": tInt,
		"entity_layer": nil, "resolved": reflect.TypeOf(EntityCandidate{}), "neighbours": nil, "hint": tStr}),
	// findTracesPayloadScaled + v2FitWithin.
	FindTracesName: evalStubHand(map[string]reflect.Type{"window_s": tInt, "has_more": tBool, "query": tStr, "source": nil, "page_url": tStr,
		"scope_services": tStrs, "page_url_scoped": tStr, "narrowed": nil, "window": tWindow, "entity": nil, "applied": nil, "reasons": tStrs,
		"traces": reflect.TypeOf([]ftRow{}), "count": tInt, "truncated": tBool}),
	// searchLogsPayloadScaled + v2FitWithin.
	SearchLogsV2Name: evalStubHand(map[string]reflect.Type{"window_s": tInt, "total": tInt, "has_more": tBool, "query": tStr, "source": nil,
		"page_url": tStr, "scope_services": tStrs, "histogram": nil, "unapplied": tStrs, "window": tWindow, "applied": nil, "entity": nil,
		"partial": tBool, "reasons": tStrs, "rows": reflect.TypeOf([]slRow{}), "count": tInt, "truncated": tBool}),
	// explainTracePayload (bulunamadı dalı: trace_id, found, page_url, reasons).
	ExplainTraceName: evalStubHand(map[string]reflect.Type{"trace_id": tStr, "found": tBool, "wall_ms": tFloat, "extent_ms": tFloat,
		"root": reflect.TypeOf(evalStubTraceRoot{}), "span_count": tInt, "error_span_count": tInt, "top_external_wait": tBool, "source": nil,
		"page_url": tStr, "start_ms": tInt, "scope_services_in_trace": nil, "scope_service_names": tStrs,
		"critical_path": reflect.TypeOf([]etStep{}), "error_spans": reflect.TypeOf([]etErr{}), "reasons": tStrs, "truncated": tBool}),
	// searchKnowledgeTool: {"query","terms","rows","count","total","notes","note"}.
	"search_knowledge": evalStubHand(map[string]reflect.Type{"query": tStr, "terms": tStrs, "rows": reflect.TypeOf([]knowledgeRow{}),
		"count": tInt, "total": tInt, "notes": nil, "note": tStr}),

	// ── v0.10.2528: uzman araçlar ───────────────────────────────────────
	// getRunbookTool: found/external/via/url/note/ruleId/service/runbookId +
	// runbookViewScaled (adımlar RunbookStep'in alt kümesi).
	"get_runbook": evalStubHand(map[string]reflect.Type{"found": tBool, "external": tBool, "via": tStr, "url": tStr, "note": tStr,
		"ruleId": tStr, "service": tStr, "runbookId": tStr, "id": tStr, "title": tStr, "enabled": tBool, "labels": nil,
		"description": tStr, "steps": reflect.TypeOf([]chstore.RunbookStep{}), "stepCount": tInt, "href": tStr, "updatedAt": tInt}),
	// getProblemTool: problemViewScaled + found / hypothesis / impact / investigation.
	"get_problem": evalStubHand(map[string]reflect.Type{"problemId": tStr, "found": tBool, "note": tStr, "id": tStr, "displayId": tStr,
		"category": tStr, "ruleId": tStr, "ruleName": tStr, "severity": tStr, "service": tStr, "kind": tStr, "metric": tStr,
		"value": tFloat, "threshold": tFloat, "status": tStr, "startedAt": tInt, "description": tStr, "comparator": tStr, "pod": tStr,
		"assignee": tStr, "resolvedAt": tInt, "durationS": tInt, "runbookUrl": tStr, "clusters": tStrs, "ownerTeam": tStr,
		"sreTeam": tStr, "recentDeploy": nil, "eventCount": tInt, "hypothesisComputed": tBool, "topSuspect": tStr,
		"confidence": tFloat, "impact": nil, "investigation": nil}),
	// listProblemsTool: {"problems","count","has_more","env"}.
	"list_problems": evalStubHand(map[string]reflect.Type{"problems": reflect.TypeOf([]chstore.Problem{}), "count": tInt,
		"has_more": tBool, "env": tStr}),
	// getProblemRootCauseTool: hipotez dalı + computed=false dalı.
	"get_problem_root_cause": evalStubHand(map[string]reflect.Type{"problemId": tStr, "computed": tBool, "note": tStr, "playbook": nil,
		"service": tStr, "topSuspect": tStr, "topScore": tFloat, "confidence": tFloat,
		"candidates": reflect.TypeOf([]chstore.ScoredCause{}), "recentDeploy": nil, "computedAt": tInt, "exemplarTraceId": tStr,
		"checked": nil, "business": nil, "businessCodeMeaning": nil, "topException": reflect.TypeOf(evalStubTopException{})}),
	// getServiceHealthTool: bulundu / bulunamadı / aday / yalnız metrik dalları.
	"get_service_health": evalStubHand(map[string]reflect.Type{"found": tBool, "service": tStr, "candidates": nil,
		"summary": reflect.TypeOf(chstore.ServiceSummary{}), "open_problems": tInt, "matched_name": tStr, "env": tStr,
		"report": reflect.TypeOf(ServiceHealthReport{}), "report_error": tStr}),
	// listServicesTool: {"services","count","source","has_more"} + bulanık eşleşme / yalnız metrik / env.
	"list_services": evalStubHand(map[string]reflect.Type{"services": reflect.TypeOf([]chstore.ServiceSummary{}), "count": tInt,
		"source": tStr, "has_more": tBool, "matched_by": tStr, "matched_names": tStrs, "candidates": nil, "hint": tStr,
		"metric_only": nil, "metric_only_note": tStr, "env": tStr}),
	// myServicesPayloadScaled.
	ListMyServicesName: evalStubHand(map[string]reflect.Type{"window_s": tInt, "matched_services": tInt, "trimmed_services": tInt,
		"silent_services": tInt, "has_more": tBool, "order": tStr, "source": tStr, "page_url": tStr, "team": tStr, "env": tStr,
		"env_applied": tBool, "env_note": tStr, "open_problems_total": tInt, "silent_service_names": tStrs, "reasons": tStrs,
		"services": reflect.TypeOf([]evalStubMyServiceRow{}), "count": tInt, "truncated": tBool}),
	// openProblemsPayloadScaled.
	OpenProblemsName: evalStubHand(map[string]reflect.Type{"scoped_services": tInt, "trimmed_services": tInt, "total_open": tInt,
		"scan_capped": tBool, "truncated_source": tBool, "order": tStr, "source": tStr, "page_url": tStr, "unread_services": tInt,
		"team": tStr, "env": tStr, "reasons": tStrs, "items": reflect.TypeOf([]InboxRow{}), "count": tInt,
		"slo_burn_problems": tInt, "open_signals": tInt, "has_more": tBool, "truncated": tBool}),
	// getCorrelatedChangesTool.
	"get_correlated_changes": evalStubHand(map[string]reflect.Type{"changes": reflect.TypeOf([]chstore.ChangedService{}), "count": tInt,
		"window_s": tInt, "baseline_s": tInt, "at_iso": tStr}),
	// dbHealthPayload (filo geneli; servis alanı yok) + DBTargetHealth (tek veritabanı).
	"get_db_health": evalStubHand(map[string]reflect.Type{"window_s": tInt, "window_bucket_s": tInt, "scope": tStr,
		"databases": reflect.TypeOf([]DBHealthRow{}), "count": tInt, "total": tInt, "truncated": tBool,
		"slowest_by_p95": reflect.TypeOf([]DBHealthRow{}), "reasons": tStrs, "note": tStr, "store_capped": tBool,
		"store_row_limit": tInt, "callers": tStr, "next": tStr, "from_iso": tStr, "to_iso": tStr,
		"database": tStr, "calls": tInt, "errors": tInt, "error_rate_pct": reflect.TypeOf(float64(0)), "p95_ms": reflect.TypeOf(float64(0)),
		"verdict": tStr, "evidence": tStr, "found": tBool, "candidates": nil}),
	// getLogsForTraceTool: yapı (degraded dalı reason ekler).
	"get_logs_for_trace": func() evalStubShape {
		s := evalStubTopFromStruct(reflect.TypeOf(getLogsForTraceResult{}), nil)
		s.top["reason"] = tStr
		return s
	}(),
	// getOperationHealthTool.
	"get_operation_health": evalStubHand(map[string]reflect.Type{"service": tStr, "window_s": tInt, "sort": tStr,
		"rows": reflect.TypeOf([]OperationHealthRow{}), "count": tInt, "truncated": tBool, "reasons": tStrs}),
	// topologyPayload (servis odaklı ve filo dalı).
	"get_topology": evalStubHand(map[string]reflect.Type{"window_s": tInt, "window_bucket_s": tInt, "count": tInt, "has_more": tBool,
		"truncated": tBool, "scope": tStr, "edges": reflect.TypeOf([]topologyEdgeRow{}), "service": tStr, "hops": tInt,
		"upstream": reflect.TypeOf([]topologyEdgeRow{}), "downstream": reflect.TypeOf([]topologyEdgeRow{}), "upstream_count": tInt,
		"downstream_count": tInt, "unrelated_edges": reflect.TypeOf([]topologyEdgeRow{}), "unrelated_note": tStr, "reasons": tStrs,
		"note": tStr}),
	// traceBodyPayload + traceToolPayloadScaled (analysis, source).
	"get_trace": evalStubHand(map[string]reflect.Type{"trace_id": tStr, "spans": nil, "span_count": tInt, "total_span_count": tInt,
		"truncated": tBool, "source": nil, "analysis": reflect.TypeOf(traceToolAnalysis{}), "stub_reason": tStr, "stub": nil,
		"read_path": tStr, "replica_read_state": nil}),
	// listDeploymentsPayload.
	"list_deployments": evalStubHand(map[string]reflect.Type{"rows": reflect.TypeOf([]ChangeRow{}), "count": tInt, "limit": tInt,
		"from_iso": tStr, "to_iso": tStr, "window_s": tInt, "scope": nil, "sources": nil, "notes": tStrs}),
	// listDeploysPayload.
	"list_deploys": evalStubHand(map[string]reflect.Type{"deploys": reflect.TypeOf([]deployRow{}), "count": tInt, "window_s": tInt,
		"impact_window_s": tInt, "has_more": tBool}),
	// listExceptionGroupsTool (+ withFieldLabels).
	"list_exception_groups": evalStubHand(map[string]reflect.Type{"groups": reflect.TypeOf([]chstore.ExceptionGroup{}), "count": tInt,
		"window_s": tInt, "has_more": tBool, "labels": nil}),
	// logPatternsTool.
	"log_patterns": evalStubHand(map[string]reflect.Type{"disabled": tBool, "hint": tStr, "windowS": tInt, "service": tStr,
		"kind": tStr, "rows": reflect.TypeOf([]anomaly.LogPatternAnomaly{}), "count": tInt, "total": tInt, "note": tStr}),
	// runQueryLogs / runQueryTraces: cosreResult yapısı, data map.
	queryLogsName:   evalStubTopFromStruct(reflect.TypeOf(cosreResult{}), map[string]reflect.Type{"data": reflect.TypeOf(evalStubQueryLogsData{})}),
	queryTracesName: evalStubTopFromStruct(reflect.TypeOf(cosreResult{}), map[string]reflect.Type{"data": reflect.TypeOf(evalStubQueryTracesData{})}),
	// service_health_sweep: SweepResult yapısı.
	ServiceHealthSweepName: evalStubTopFromStruct(reflect.TypeOf(SweepResult{}), nil),
}

// evalStubSets — biçimi denetlenen konuşma kümeleri. Diğer kümeler
// (fluency, evidence, evidence_rules, investigate, learning, search) henüz
// hizalanmadı (v0.10.2528 raporu); hizalanan küme buraya eklenir.
var evalStubSets = []string{"conversation/loopfirst.json", "conversation/seam.json", "conversation/style.json"}

var jsonMarshalerType = reflect.TypeOf((*json.Marshaler)(nil)).Elem()

// evalStubFields — SAF: yapının json alanları → tipleri (gömülü yapı açılır).
func evalStubFields(rt reflect.Type) map[string]reflect.Type {
	out := map[string]reflect.Type{}
	for i := 0; i < rt.NumField(); i++ {
		f := rt.Field(i)
		name := strings.Split(f.Tag.Get("json"), ",")[0]
		if name == "-" {
			continue
		}
		if f.Anonymous && name == "" {
			ft := f.Type
			if ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct {
				for k, v := range evalStubFields(ft) {
					out[k] = v
				}
				continue
			}
		}
		if !f.IsExported() {
			continue
		}
		if name == "" {
			name = f.Name
		}
		out[name] = f.Type
	}
	return out
}

// evalStubValueErrs — SAF: JSON değeri v gerçek tip rt ile uyumlu mu (iç içe).
func evalStubValueErrs(path string, v any, rt reflect.Type) []string {
	if rt == nil || v == nil {
		return nil
	}
	for rt.Kind() == reflect.Pointer {
		rt = rt.Elem()
	}
	if rt.Implements(jsonMarshalerType) || reflect.PointerTo(rt).Implements(jsonMarshalerType) {
		return nil
	}
	bad := func(want string) []string { return []string{path + ": " + want + " bekleniyor"} }
	switch rt.Kind() {
	case reflect.Interface:
		return nil
	case reflect.String:
		if _, ok := v.(string); !ok {
			return bad("metin")
		}
	case reflect.Bool:
		if _, ok := v.(bool); !ok {
			return bad("bool")
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float32, reflect.Float64:
		if _, ok := v.(float64); !ok {
			return bad("sayı")
		}
	case reflect.Slice, reflect.Array:
		if rt.Elem().Kind() == reflect.Uint8 { // json.RawMessage / []byte
			return nil
		}
		list, ok := v.([]any)
		if !ok {
			return bad("liste")
		}
		var errs []string
		for _, e := range list {
			errs = append(errs, evalStubValueErrs(path+"[]", e, rt.Elem())...)
		}
		return errs
	case reflect.Map:
		m, ok := v.(map[string]any)
		if !ok {
			return bad("nesne")
		}
		var errs []string
		for k, e := range m {
			errs = append(errs, evalStubValueErrs(path+"."+k, e, rt.Elem())...)
		}
		return errs
	case reflect.Struct:
		m, ok := v.(map[string]any)
		if !ok {
			return bad("nesne (" + rt.Name() + ")")
		}
		fields := evalStubFields(rt)
		var errs []string
		for k, e := range m {
			ft, ok := fields[k]
			if !ok {
				errs = append(errs, path+"."+k+": "+rt.Name()+" yapısında yok")
				continue
			}
			errs = append(errs, evalStubValueErrs(path+"."+k, e, ft)...)
		}
		return errs
	}
	return nil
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
	var obj map[string]any
	if json.Unmarshal(raw, &obj) != nil {
		return []string{"gövde nesne değil"}
	}
	var errs []string
	for k, v := range obj {
		rt, ok := sh.top[k]
		if !ok {
			errs = append(errs, "gerçek gövdede olmayan alan "+k)
			continue
		}
		errs = append(errs, evalStubValueErrs(k, v, rt)...)
	}
	sort.Strings(errs)
	return errs
}

func TestLoopFirstEvalStubsMatchRealShape(t *testing.T) {
	checked := map[string]int{}
	for _, name := range evalStubSets {
		b, err := evalset.ConversationFS.ReadFile(name)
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
							t.Errorf("%s / %s / %s: %s", name, c.ID, tool, e)
						}
					}
				}
			}
		}
	}
	for tool := range evalStubShapes {
		if checked[tool] == 0 {
			t.Errorf("%s: kümelerde sahtesi yok, biçim tablosu bayat", tool)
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
		// v0.10.2528 — uzman araçlar: adım metin değil nesne; satır alanı
		// gerçek yapıda; anahtar gerçek gövdede; tip (sayı / metin) doğru.
		{"get_runbook", `{"found":true,"title":"x","steps":["adım"]}`},
		{"get_problem", `{"found":true,"open_minutes":25}`},
		{"list_problems", `{"problems":[{"title":"x","p95_ms":870}]}`},
		{queryTracesName, `{"traces":[{"duration_ms":2400}]}`},
		{queryTracesName, `{"tool":"query_traces","ok":true,"data":{"traces":[{"durationMs":"2400"}]}}`},
		{"get_service_health", `{"found":true,"service":"x","rps":4.2}`},
		{"list_deployments", `{"rollouts":[]}`},
		{"get_topology", `{"service":"x","downstream":["y"]}`},
		{ServiceHealthSweepName, `{"services":[{"service":"x"}]}`},
		{"get_problem_root_cause", `{"computed":true,"confidence":"orta"}`},
	} {
		if len(evalStubShapeErrs(tc.tool, json.RawMessage(tc.raw))) == 0 {
			t.Errorf("%s %s: sapma yakalanmadı", tc.tool, tc.raw)
		}
	}
	for _, tc := range []struct{ tool, raw string }{
		{FindTracesName, `{"traces":[{"id":"a","root_op":"GET /","entry_svc":"s","ms":1,"spans":2,"error":false}],"count":1}`},
		{"get_runbook", `{"found":true,"title":"x","steps":[{"order":1,"kind":"manual","title":"adım"}],"stepCount":1}`},
		{queryTracesName, `{"tool":"query_traces","ok":true,"request":{},"data":{"hasMore":false,"traces":[{"durationMs":2400,"root":"GET /"}]}}`},
		{ServiceHealthSweepName, `{"tool":"service_health_sweep","ok":true,"verdict":{"label":"Sağlıklı","reasons":[],"next":""}}`},
	} {
		if e := evalStubShapeErrs(tc.tool, json.RawMessage(tc.raw)); len(e) != 0 {
			t.Errorf("gerçek biçim reddedildi %s: %v", tc.tool, e)
		}
	}
}

// Yapı gövdeli araçların anahtarları yapıdan türer: yapıya alan eklenince
// liste kendiliğinden genişler (el listesi gerekmez).
func TestEvalStubTopFromStructFollowsType(t *testing.T) {
	sh := evalStubShapes[queryLogsName]
	for _, k := range []string{"tool", "ok", "request", "data", "evidence"} {
		if _, ok := sh.top[k]; !ok || sh.hand {
			t.Errorf("query_logs: %s yapıdan türemedi", k)
		}
	}
	if _, ok := evalStubShapes["get_logs_for_trace"].top["logs"]; !ok {
		t.Error("get_logs_for_trace: logs yapıdan türemedi")
	}
}
