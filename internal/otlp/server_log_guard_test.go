package otlp

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	logscollpb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	logspb "go.opentelemetry.io/proto/otlp/logs/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/consumer"
)

func srvLogReq(kind string, ts time.Time, n int) *logscollpb.ExportLogsServiceRequest {
	str := func(k, v string) *commonpb.KeyValue {
		return &commonpb.KeyValue{Key: k, Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: v}}}
	}
	attrs := []*commonpb.KeyValue{str("service.name", "app-01"), str("host.name", "SRV-01")}
	if kind != "" {
		attrs = append(attrs, str(AgentKindAttr, kind))
	}
	recs := make([]*logspb.LogRecord, n)
	for i := range recs {
		recs[i] = &logspb.LogRecord{TimeUnixNano: uint64(ts.UnixNano()), SeverityNumber: 17}
	}
	return &logscollpb.ExportLogsServiceRequest{ResourceLogs: []*logspb.ResourceLogs{{
		Resource: &resourcepb.Resource{Attributes: attrs}, ScopeLogs: []*logspb.ScopeLogs{{LogRecords: recs}},
	}}}
}

func srvLogIngester(buf int) *Ingester {
	ing := NewIngester(
		consumer.New[*chstore.Span]("spans", consumer.Options{BufferSize: 100}, nil),
		consumer.New[*chstore.Log]("logs", consumer.Options{BufferSize: 100}, nil),
		consumer.New[*chstore.MetricPoint]("metrics", consumer.Options{BufferSize: 100}, nil),
	)
	ing.SetServerLogs(consumer.New[*chstore.Log](chstore.ServerLogsTable, consumer.Options{BufferSize: buf}, nil))
	return ing
}

func setServerLogs(t *testing.T, enabled, ready bool) {
	t.Helper()
	prev := chstore.CurrentServerLogs()
	chstore.SetServerLogs(chstore.ServerLogsState{Settings: chstore.ServerLogsSettings{Enabled: enabled}, TableReady: ready})
	t.Cleanup(func() { chstore.SetServerLogs(prev) })
}

func TestConvertLogsServerLogMark(t *testing.T) {
	for kind, want := range map[string]bool{"windows-agent": true, "": false, "collector": false, "collector-gateway": false, "Windows-Agent": false} {
		l := ConvertLogs(srvLogReq(kind, time.Now(), 1))[0]
		if l.ServerLog != want {
			t.Errorf("kind %q: ServerLog = %v", kind, l.ServerLog)
		}
		found := ""
		for i, k := range l.ResKeys {
			if k == AgentKindAttr {
				found = l.ResValues[i]
			}
		}
		if found != kind { // OTel kaynağı: öznitelik verbatim kalır
			t.Errorf("kind %q: res_values %q", kind, found)
		}
	}
}

func TestRouteLog(t *testing.T) {
	now := time.Now()
	const day = 24 * time.Hour
	for _, c := range []struct {
		name                string
		kind                string
		enabled, ready      bool
		ts                  time.Time
		wantLogs, wantTable int64
		tooOld, future      uint64
	}{
		{"kapalı, işaretli → bugünkü çağrı", ServerAgentKind, false, true, now, 1, 0, 0, 0},
		{"kapalı, eski kayıt sayılmaz", ServerAgentKind, false, true, now.Add(-90 * day), 1, 0, 0, 0},
		{"açık, işaretsiz → bugünkü çağrı", "", true, true, now, 1, 0, 0, 0},
		{"açık, başka tür → bugünkü çağrı", "collector", true, true, now, 1, 0, 0, 0},
		{"açık, tablo yok → bugünkü çağrı", ServerAgentKind, true, false, now, 1, 0, 0, 0},
		{"açık, işaretli → server_logs, çift yazım yok", ServerAgentKind, true, true, now, 0, 1, 0, 0},
		{"saklamadan eski → logs + sayaç", ServerAgentKind, true, true, now.Add(-15 * day), 1, 0, 1, 0},
		{"1 günden ileri → logs + sayaç", ServerAgentKind, true, true, now.Add(25 * time.Hour), 1, 0, 0, 1},
		{"damgasız → logs + sayaç", ServerAgentKind, true, true, time.Unix(0, 0), 1, 0, 1, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			setServerLogs(t, c.enabled, c.ready)
			ing := srvLogIngester(10)
			for _, l := range ConvertLogs(srvLogReq(c.kind, c.ts, 1)) {
				if !ing.addLog(l) {
					t.Fatal("kayıt reddedildi")
				}
			}
			st := ing.ServerLogStats()
			if ing.Logs.Accepted() != c.wantLogs || st.Accepted != c.wantTable {
				t.Errorf("logs=%d server_logs=%d, want %d/%d", ing.Logs.Accepted(), st.Accepted, c.wantLogs, c.wantTable)
			}
			if st.TooOld != c.tooOld || st.Future != c.future {
				t.Errorf("tooOld=%d future=%d", st.TooOld, st.Future)
			}
			if !c.enabled && st.Used() {
				t.Error("kapalıyken hiçbir sayaç oynamamalı")
			}
		})
	}

	// Tüketici bağlı değilse (eski kablolama) anahtar açık olsa da bugünkü yol.
	setServerLogs(t, true, true)
	ing := srvLogIngester(10)
	ing.ServerLogs = nil
	if !ing.addLog(ConvertLogs(srvLogReq(ServerAgentKind, now, 1))[0]) || ing.Logs.Accepted() != 1 {
		t.Error("tüketici yokken logs'a gitmeli")
	}
	if st := ing.ServerLogStats(); st.Used() || st.TopHosts == nil {
		t.Errorf("%+v", st)
	}
}

func TestCheckServerLogTimeBounds(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	ret := 14 * 24 * time.Hour
	for _, c := range []struct {
		ts   time.Time
		want serverLogTime
	}{
		{now, serverLogTimeOK},
		{now.Add(-ret), serverLogTimeOK},
		{now.Add(-ret - time.Nanosecond), serverLogTimeTooOld},
		{now.Add(24 * time.Hour), serverLogTimeOK},
		{now.Add(24*time.Hour + time.Nanosecond), serverLogTimeFuture},
	} {
		if got := checkServerLogTime(c.ts, now, ret); got != c.want {
			t.Errorf("%s → %d, want %d", c.ts, got, c.want)
		}
	}
}

// Dolu server_logs tamponu yalnız kendi kayıtlarını reddeder; span, metrik ve
// işaretsiz log alımı sürer. Bütün parti reddedilince toplayıcı yavaşlatılır.
func TestServerLogQueueFullIsIsolated(t *testing.T) {
	setServerLogs(t, true, true)
	ing := srvLogIngester(1)
	g := &logsGRPC{ing: ing}
	resp, err := g.Export(context.Background(), srvLogReq(ServerAgentKind, time.Now(), 3))
	if err != nil || resp.GetPartialSuccess().GetRejectedLogRecords() != 2 {
		t.Fatalf("kısmi kabul bekleniyordu: %v, %v", resp, err)
	}
	if _, err := g.Export(context.Background(), srvLogReq(ServerAgentKind, time.Now(), 3)); status.Code(err) != codes.ResourceExhausted && status.Code(err) != codes.Unavailable {
		t.Errorf("tamamı reddedilen parti yavaşlatma hatası dönmeli: %v", err)
	}
	if st := ing.ServerLogStats(); st.QueueFull != 5 || st.Accepted != 1 {
		t.Errorf("sayaçlar %+v", st)
	}
	if !ing.addSpan(&chstore.Span{}) || !ing.addMetric(&chstore.MetricPoint{}) || !ing.addLog(&chstore.Log{}) {
		t.Error("dolu server_logs tamponu başka sinyali durdurdu")
	}
	if ing.Spans.Dropped()+ing.Metrics.Dropped()+ing.Logs.Dropped() != 0 {
		t.Error("başka sinyalde düşen kayıt var")
	}
}

// Kapanış: tampondaki son parti yazılır.
func TestServerLogConsumerFlushesOnShutdown(t *testing.T) {
	var mu sync.Mutex
	got := 0
	c := NewServerLogConsumer(time.Hour, 2, func(_ context.Context, b []*chstore.Log) error {
		mu.Lock()
		defer mu.Unlock()
		got += len(b)
		return nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	c.Start(ctx)
	for range 250 {
		if !c.Add(&chstore.Log{Body: "x"}) {
			t.Fatal("reddedildi")
		}
	}
	cancel()
	c.Stop()
	if got != 250 {
		t.Errorf("kapanışta %d/250 yazıldı", got)
	}
	if c.Capacity() != 100_000 {
		t.Errorf("tampon %d", c.Capacity())
	}
}

func TestServerLogHostTally(t *testing.T) {
	setServerLogs(t, true, true)
	ing := srvLogIngester(5000)
	for h := range 12 {
		for range h + 1 {
			ing.addLog(&chstore.Log{ServerLog: true, Time: time.Now(), HostName: fmt.Sprintf("SRV-%02d", h)})
		}
	}
	top := ing.ServerLogStats().TopHosts
	if len(top) != 10 || top[0] != (ServerLogHostCount{"SRV-11", 12}) || top[9] != (ServerLogHostCount{"SRV-02", 3}) {
		t.Errorf("ilk 10: %v", top)
	}
	var r serverLogRouter
	for i := range serverLogHostCap + 5 {
		r.tally(fmt.Sprint(i))
	}
	r.tally("0")
	if len(r.hosts) != serverLogHostCap || r.overflow != 5 || r.hosts["0"] != 2 {
		t.Errorf("host haritası sınırsız: %d, taşan %d", len(r.hosts), r.overflow)
	}
}
