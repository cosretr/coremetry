package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/servertiming"
)

// bigTraceFixture — jenerik ama gerçekçi 5.000 span: 4 pod, pod başına ~40
// kaynak özniteliği (k8s / process / host / telemetry.sdk), span başına ~15
// öznitelik, %30'unda uzun db.statement, %10'unda exception olayı + yığın.
func bigTraceFixture(n int) []chstore.SpanRow {
	pods := make([]map[string]string, 4)
	for p := range pods {
		m := map[string]string{
			"service.name": "batch-job", "service.namespace": "jobs", "service.version": "1.42.7",
			"deployment.environment": "prod", "telemetry.sdk.name": "opentelemetry", "telemetry.sdk.language": "java",
			"telemetry.sdk.version": "1.38.0", "telemetry.distro.name": "opentelemetry-java-instrumentation",
			"telemetry.distro.version": "2.6.0", "host.name": fmt.Sprintf("batch-job-7d9f8c6b5-%05d", p),
			"host.arch": "amd64", "os.type": "linux", "os.description": "Linux 5.14.0-427.el9.x86_64",
			"process.pid": "1", "process.executable.path": "/usr/lib/jvm/java-17/bin/java",
			"process.command_line": "/usr/lib/jvm/java-17/bin/java -Xms2g -Xmx4g -XX:+UseG1GC -Dotel.service.name=batch-job -javaagent:/otel/opentelemetry-javaagent.jar -jar /app/batch-job.jar --spring.profiles.active=prod",
			"process.runtime.name": "OpenJDK Runtime Environment", "process.runtime.version": "17.0.11+9-LTS",
			"process.runtime.description": "Eclipse Adoptium OpenJDK 64-Bit Server VM 17.0.11+9-LTS",
			"k8s.cluster.name":            "cluster-a", "k8s.namespace.name": "jobs", "k8s.node.name": fmt.Sprintf("worker-node-%02d.example.internal", p),
			"k8s.pod.name": fmt.Sprintf("batch-job-7d9f8c6b5-%05d", p), "k8s.pod.uid": fmt.Sprintf("0f9c2d4e-1a2b-4c3d-8e9f-%012d", p),
			"k8s.deployment.name": "batch-job", "k8s.replicaset.name": "batch-job-7d9f8c6b5",
			"k8s.container.name": "batch-job", "container.id": strings.Repeat(fmt.Sprint(p), 64),
			"container.image.name": "registry.example.internal/jobs/batch-job", "container.image.tag": "1.42.7",
			"cloud.provider": "onprem", "cloud.region": "region-1", "cloud.availability_zone": "zone-b",
			"os.name": "Red Hat Enterprise Linux", "os.version": "9.4", "host.id": strings.Repeat("ab", 16),
			"k8s.node.uid": strings.Repeat("cd", 16), "service.instance.id": fmt.Sprintf("instance-%05d", p),
			"app.team": "platform-batch", "app.tier": "backend",
		}
		pods[p] = m
	}
	stack := strings.Repeat("\tat com.example.batch.step.ItemProcessor.process(ItemProcessor.java:118)\n", 30)
	out := make([]chstore.SpanRow, n)
	for i := range out {
		st := int64(1_700_000_000_000_000_000) + int64(i)*1_000_000
		sp := chstore.SpanRow{
			TraceID: strings.Repeat("a", 32), SpanID: fmt.Sprintf("%016x", i+1), ParentSpanID: fmt.Sprintf("%016x", i/10+1),
			Name: "ItemProcessor.process", Kind: "internal", ServiceName: "batch-job", HostName: pods[i%4]["host.name"],
			StartTime: st, EndTime: st + 900_000, DurationMs: 0.9, StatusCode: "ok", ScopeName: "io.opentelemetry.spring-batch-3.0",
			ResourceAttributes: pods[i%4],
			Attributes: map[string]string{
				"thread.name": fmt.Sprintf("batch-worker-%d", i%16), "thread.id": fmt.Sprint(100 + i%16),
				"job.name": "nightly-settlement", "job.execution.id": "88231", "step.name": "settle-items",
				"item.index": fmt.Sprint(i), "chunk.size": "100", "code.namespace": "com.example.batch.step.ItemProcessor",
				"code.function": "process", "otel.status_code": "OK", "span.kind": "internal",
				"retry.count": "0", "partition": fmt.Sprint(i % 8), "tenant": "tenant-1", "region": "region-1",
			},
			Events: []any{},
		}
		if i == 0 {
			sp.ParentSpanID = ""
		}
		if i%10 < 3 {
			sp.Kind, sp.DBSystem = "client", "oracle"
			sp.DBStatement = "SELECT t.ITEM_ID, t.ACCOUNT_NO, t.AMOUNT, t.CURRENCY, t.VALUE_DATE, t.STATUS, t.CHANNEL, t.BRANCH_CODE FROM SETTLEMENT_ITEMS t WHERE t.BATCH_ID = :1 AND t.STATUS IN ('NEW','RETRY') AND t.VALUE_DATE <= :2 ORDER BY t.ITEM_ID FETCH FIRST 100 ROWS ONLY /* settle-items chunk reader, partition :3 */"
			sp.Attributes["db.statement"] = sp.DBStatement
			sp.Attributes["db.system"] = "oracle"
		}
		if i%10 == 9 {
			sp.StatusCode = "error"
			sp.Events = []any{map[string]any{"name": "exception", "timeNs": st + 500_000, "attributes": map[string]string{
				"exception.type": "com.example.batch.SettlementException", "exception.message": "item rejected: limit exceeded",
				"exception.stacktrace": "com.example.batch.SettlementException: item rejected\n" + stack}}}
		}
		out[i] = sp
	}
	return out
}

func gzipLen(b []byte) int {
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	zw.Write(b)
	zw.Close()
	return buf.Len()
}

// Ölçüm: önce (span başına tam kaynak) / tekilleştirme sonrası / gzip.
// Sayılar raporlanır (t.Logf); kazanç tabanı pinlenir.
func TestTraceWireSizeMeasure(t *testing.T) {
	spans := bigTraceFixture(5000)
	before, _ := json.Marshal(map[string]any{"spans": spans})
	out := map[string]any{}
	setTraceWireSpans(out, spans)
	after, _ := json.Marshal(out)
	// Kalemler: kaynak, öznitelik, olay, db.statement.
	var resB, attrB, evB, stmtB int
	for _, sp := range spans {
		r, _ := json.Marshal(sp.ResourceAttributes)
		a, _ := json.Marshal(sp.Attributes)
		e, _ := json.Marshal(sp.Events)
		resB += len(r)
		attrB += len(a)
		evB += len(e)
		stmtB += len(sp.DBStatement)
	}
	t.Logf("önce=%d B (span başına %d B) | kaynak=%d attrs=%d events=%d dbStatement(alan)=%d",
		len(before), len(before)/len(spans), resB, attrB, evB, stmtB)
	t.Logf("tekil kaynak sonrası=%d B (span başına %d B) | gzip(önce)=%d B | gzip(sonra)=%d B",
		len(after), len(after)/len(spans), gzipLen(before), gzipLen(after))
	if len(after)*10 > len(before)*7 {
		t.Errorf("tekilleştirme en az %%30 küçültmeli: %d → %d", len(before), len(after))
	}
}

// Tekilleştirme: dizinler doğru, değerler kırpılmaz, açınca bayt aynı içerik.
func TestDedupTraceResourcesRoundTrip(t *testing.T) {
	spans := bigTraceFixture(50)
	spans[3].ResourceAttributes = nil
	wire, res := dedupTraceResources(spans)
	if len(res) != 5 { // 4 pod + boş kaynak
		t.Fatalf("resources=%d", len(res))
	}
	b, _ := json.Marshal(map[string]any{"spans": wire, "resources": res})
	if bytes.Contains(b, []byte(`"resourceAttributes"`)) {
		t.Error("telde span.resourceAttributes olmamalı")
	}
	var back struct {
		Spans []struct {
			ResIdx     int               `json:"resIdx"`
			SpanID     string            `json:"spanId"`
			DBStmt     string            `json:"dbStatement"`
			Attributes map[string]string `json:"attributes"`
		} `json:"spans"`
		Resources []map[string]string `json:"resources"`
	}
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	for i, sp := range back.Spans {
		got := back.Resources[sp.ResIdx]
		want := spans[i].ResourceAttributes
		if len(got) != len(want) {
			t.Fatalf("span %d kaynak %d/%d", i, len(got), len(want))
		}
		for k, v := range want {
			if got[k] != v {
				t.Fatalf("span %d %s", i, k)
			}
		}
		if sp.SpanID != spans[i].SpanID || sp.DBStmt != spans[i].DBStatement || len(sp.Attributes) != len(spans[i].Attributes) {
			t.Fatalf("span %d alanları değişti", i)
		}
	}
}

// Gövde şekli: /api/traces/{id} resources + resIdx taşır; cache anahtarları atladı.
func TestTraceDetailPayloadWireShape(t *testing.T) {
	sp := bigTraceFixture(3)
	f := &fakeTraceDetailDeps{primary: sp}
	old := traceDetailDepsSeam
	traceDetailDepsSeam = f.deps
	defer func() { traceDetailDepsSeam = old }()
	out, got, err := (&Server{}).traceDetailPayload(context.Background(), "t1", time.Time{})
	if err != nil || len(got) != 3 || got[0].ResourceAttributes == nil {
		t.Fatalf("Go tarafı tam SpanRow almalı: err=%v", err)
	}
	if _, ok := out["resources"].([]map[string]string); !ok {
		t.Fatalf("resources yok: %T", out["resources"])
	}
	if _, ok := out["spans"].([]traceWireSpan); !ok {
		t.Fatalf("spans tel tipi değil: %T", out["spans"])
	}
	if !strings.HasPrefix(traceBundleKey("x", 1, 1, 0), "trace-bundle:v6:") {
		t.Error("bundle anahtarı v6")
	}
}

// Server-Timing: analiz adımı kaydediciye yazılır; log biçimi.
func TestTraceTimingRecorded(t *testing.T) {
	f := &fakeTraceDetailDeps{primary: bigTraceFixture(3)}
	old := traceDetailDepsSeam
	traceDetailDepsSeam = f.deps
	defer func() { traceDetailDepsSeam = old }()
	ctx, rec := servertiming.With(context.Background())
	if _, _, err := (&Server{}).traceDetailPayload(ctx, "t1", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if _, ok := rec.Durations()[traceTimingAnalysis]; !ok {
		t.Fatal("analysis süresi kaydedilmeli")
	}
	h := rec.Header(5*time.Millisecond, "MISS")
	if !strings.Contains(h, "analysis;dur=") || !strings.Contains(h, "total;dur=") {
		t.Errorf("başlık %q", h)
	}
	if got := servertiming.FormatMs(map[string]time.Duration{"wide": 1500 * time.Millisecond, "narrow": 20 * time.Millisecond}); got != "narrow=20ms wide=1500ms" {
		t.Errorf("FormatMs %q", got)
	}
}
