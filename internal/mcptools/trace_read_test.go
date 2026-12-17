package mcptools

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/sourcestate"
)

const tempoOnlyTrace = "4bf92f3577b34da6a3ce929d0e0e4736"

// tempoDeps — the trace exists in Tempo only; the zero Store proves that no
// ClickHouse read happens (it would panic on a nil connection).
func tempoDeps(calls *int) Deps {
	return Deps{Store: &chstore.Store{}, ReadTrace: func(_ context.Context, id string) ([]chstore.SpanRow, string, error) {
		*calls++
		root := ttSpan("root", "", "gateway", "POST /pay", 0, 90, "ok")
		root.ResourceAttributes = map[string]string{"k8s.cluster.name": "cluster-a"}
		return []chstore.SpanRow{root, ttSpan("c1", "root", "pay-api", "GET /limit", 10, 60, "ok")}, "tempo", nil
	}}
}

// Prod AI export 2026-12-16: Explain read the trace, chat said "no record".
func TestGetTraceReadsTempoOnlyTrace(t *testing.T) {
	var calls int
	raw, _ := json.Marshal(map[string]string{"trace_id": tempoOnlyTrace})
	out, err := getTraceAnalyzedTool(tempoDeps(&calls)).Handler(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	env := out.(traceToolEnvelope)
	if calls != 1 || env["total_span_count"] != 2 || env["read_path"] != "tempo" {
		t.Fatalf("calls=%d env=%v", calls, env)
	}
	if st := env["source"].(sourcestate.Status); st.Backend != "tempo" || st.State != sourcestate.OK {
		t.Errorf("source: %+v", st)
	}
	body, _ := json.Marshal(env)
	if !strings.Contains(string(body), "cluster-a") {
		t.Error("the cluster the user asked about must reach the model")
	}
}

func TestTraceWhereAndExplainReadTempoOnlyTrace(t *testing.T) {
	var calls int
	d := tempoDeps(&calls)
	out, err := runTraceWhere(context.Background(), traceWhereStore{d}, traceWhereArgs{TraceID: tempoOnlyTrace})
	if err != nil || out["found"] != true {
		t.Fatalf("trace_where: %v %v", out, err)
	}
	body, err := ExplainTraceRead(context.Background(), d, tempoOnlyTrace)
	if err != nil || strings.Contains(body, `"found":false`) {
		t.Fatalf("explain_trace: %s %v", body, err)
	}
}

// A Tempo-only trace has no ClickHouse summary: the log window comes from its spans.
func TestTraceLogsWindowFromTempoSpans(t *testing.T) {
	var calls int
	d := tempoDeps(&calls)
	d.TraceWindow = func(context.Context, string) (time.Time, time.Time, bool) { return time.Time{}, time.Time{}, false }
	spans, _, _ := d.ReadTrace(context.Background(), "")
	from, to, anchored := traceLogsWindow(context.Background(), d, tempoOnlyTrace, 60)
	if anchored != "trace" || from.UnixNano() != spans[0].StartTime-int64(time.Minute) || to.UnixNano() != spans[0].EndTime+int64(time.Minute) {
		t.Fatalf("%s %v %v", anchored, from, to)
	}
}

// Payload read from ClickHouse keeps its bytes.
func TestReadFromClickHouseUnchanged(t *testing.T) {
	env := traceToolPayload(tempoOnlyTrace, []chstore.SpanRow{ttSpan("r", "", "a", "op", 0, 5, "ok")}).readFrom("clickhouse")
	if _, ok := env["read_path"]; ok || env["source"].(sourcestate.Status).Backend != "clickhouse" {
		t.Fatalf("%v", env)
	}
}

// Guard (twin of api TestTraceSurfacesUseSharedResolver): a direct store read
// skips Tempo and brings "chat cannot find the trace on screen" back.
func TestTraceReadsShareOneResolver(t *testing.T) {
	direct := regexp.MustCompile(`\.GetTrace\(`)
	ents, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		n := e.Name()
		if !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") || n == "trace_read.go" {
			continue
		}
		b, err := os.ReadFile(n)
		if err != nil {
			t.Fatal(err)
		}
		for i, l := range strings.Split(string(b), "\n") {
			if direct.MatchString(l) && !strings.Contains(l, "r.GetTrace(ctx, tid)") { // trace_where reader seam
				t.Errorf("%s:%d reads a trace past readTrace: %s", n, i+1, strings.TrimSpace(l))
			}
		}
	}
}
