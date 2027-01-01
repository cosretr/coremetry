package problemengine

import (
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
)

func TestResolveTarget(t *testing.T) {
	callees := []string{"svc:orders", "db:postgresql@orders-db", "db:oracle@ledger:1521", "ext:pay.example.com:443", "queue:kafka:orders.created"}
	for _, c := range []struct {
		raw, want string
		n         int
	}{
		{"orders", "svc:orders", 1},                               // ad
		{"orders-db", "db:postgresql@orders-db", 1},               // "@" sonrası örnek adı
		{"ledger", "db:oracle@ledger:1521", 1},                    // port'suz host
		{"ledger:1521", "db:oracle@ledger:1521", 1},               // portlu ham hedef
		{"pay.example.com", "ext:pay.example.com:443", 1},         // port'suz dış host
		{"pay.example.com:8443", "ext:pay.example.com:443", 1},    // hedefin portu farklı
		{"db:postgresql@orders-db", "db:postgresql@orders-db", 1}, // kimliğin kendisi
		{"order", "", 0}, // önek eşleşmez
		{"", "", 0},
	} {
		if id, n := ResolveTarget(c.raw, callees); id != c.want || n != c.n {
			t.Errorf("%q → %q, %d; beklenen %q, %d", c.raw, id, n, c.want, c.n)
		}
	}
	// İstemci ölçüsü servisin dış adresini, çağrı kenarı servisin adını taşır.
	ext := []string{"svc:orders-prod", "svc:cart", "svc:web"}
	for raw, want := range map[string]string{
		"orders-prod.ornek.test":                "svc:orders-prod",
		"https://orders-prod.ornek.test:443/v1": "svc:orders-prod",
		"cart.shop.svc.cluster.local":           "svc:cart",
		"cart.ornek.test":                       "", // tek etiketli kısa ad: rastlantı olabilir
		"refunds-prod.ornek.test":               "",
	} {
		if id, n := ResolveTarget(raw, ext); id != want || (n == 1) != (want != "") {
			t.Errorf("%q → %q, %d; beklenen %q", raw, id, n, want)
		}
	}
	two := []string{"db:postgresql@shared", "db:redis@shared", "db:redis@shared"}
	if id, n := ResolveTarget("shared", two); id != "" || n != 2 {
		t.Errorf("iki varlığa uyan ad → %q, %d", id, n)
	}
}

type want struct {
	entity, kind, measure string
	class                 pc.Class
	opens                 bool
}

func check(t *testing.T, name string, got pc.Event, ok bool, w want) {
	t.Helper()
	g := want{got.Entity, got.Kind, got.Measure, got.Class, got.Opens}
	if !ok || g != w {
		t.Errorf("%s:\n  bulunan   %+v (%v)\n  beklenen %+v", name, g, ok, w)
	}
}

// §5 tablosundaki ML aileleri.
func TestFromMLEventFamilies(t *testing.T) {
	const wl = `"cluster":"c1","namespace":"shop","workload":"wl:c1/shop/Deployment/orders"`
	svc := func(m string, c pc.Class, o bool) want { return want{"svc:orders", "service", m, c, o} }
	for _, c := range []struct {
		det, code, ev string
		w             want
	}{
		{"svc_error_rate", "", `{"measure":"svc_err_ratio"}`, svc(pc.MErr, pc.ClsError, true)},
		{"svc_response_time", "", `{"measure":"svc_p50"}`, svc(pc.MMedian, pc.ClsSlow, true)},
		{"svc_response_time", "", `{"measure":"svc_p90"}`, svc(pc.MP90, pc.ClsSlow, true)},
		{"endpoint_impact", "/pay", `{"measure":"err_ratio"}`, want{"endpoint:orders/pay", "endpoint", pc.MErr, pc.ClsError, true}},
		{"endpoint_impact", "/pay", `{"measure":"ep_p50"}`, want{"endpoint:orders/pay", "endpoint", pc.MMedian, pc.ClsSlow, true}},
		{"endpoint_impact", "GET /pay", `{"measure":"ep_p90"}`, want{"endpoint:orders GET /pay", "endpoint", pc.MP90, pc.ClsSlow, true}},
		{"metric_kafka", "metric_kafka|consumer_lag#orders.created", "", want{"queue:orders/orders.created", "queue", pc.MLag, pc.ClsSlow, true}},
		{"metric_kafka", "metric_kafka|fetch_throttle", "", svc(mFetchThrottl, pc.ClsSlow, false)},

		{"svc_breadth", "", "", svc(mBreadth, pc.ClsSlow, false)},
		{"op_latency", "/pay", "", want{"endpoint:orders/pay", "endpoint", mOpLatency, pc.ClsSlow, false}},
		{"op_error_rate", "/pay", "", want{"endpoint:orders/pay", "endpoint", mOpErr, pc.ClsError, false}},
		{"endpoint_tail", "/pay", `{"measure":"slow_share"}`, want{"endpoint:orders/pay", "endpoint", mTail + "_slow", pc.ClsSlow, false}},
		{"endpoint_tail", "/pay", `{"measure":"ratio_4xx"}`, want{"endpoint:orders/pay", "endpoint", mTail + "_4xx", pc.ClsError, false}},
		{"trace_error_count", "", "", svc(mErrCount, pc.ClsError, false)},
		{"new_template", "", "", svc("log_template_new", pc.ClsInfo, false)},
		{"template_spike", "", "", svc("log_template_spike", pc.ClsInfo, false)},
		{"rare_template", "", "", svc("log_template_rare", pc.ClsInfo, false)},
		{"rare_error_code", "", "", svc("log_error_code", pc.ClsInfo, false)},
		{"error_rate", "", "", svc(mLogErr, pc.ClsInfo, false)}, // log ailesi, servis hata oranı DEĞİL
		{"log_volume", "", "", svc("log_volume", pc.ClsInfo, false)},
		{"service_silent", "", "", svc("log_silent", pc.ClsInfo, false)},
		{"pod_outlier", "", "", svc(mPodOutlier, pc.ClsInfo, false)},
		{"trace_pod_outlier", "", "", svc(mPodOutlier, pc.ClsInfo, false)},
		{"change_point", "", "", svc("log_change_point", pc.ClsInfo, false)},
		{"trace_change_point", "", "", svc("trace_change_point", pc.ClsInfo, false)},
		{"throughput_drop", "", "", svc(pc.MLoad, pc.ClsInfo, false)},

		{"dependency_error_rate", "db|orders-db", "", svc(pc.MDepErr, pc.ClsError, true)},
		{"dependency_latency", "http|pay.example.com", "", svc(pc.MDepLat, pc.ClsSlow, true)},
		{"svc_downstream_error", "", "", svc(mDownstream, pc.ClsError, false)},

		{"pod_oom", "orders", `{"killedPods":1,"totalPods":3,"kills30":1,` + wl + `}`, want{"wl:c1/shop/Deployment/orders", "workload", pc.MOOM, pc.ClsResource, true}},
		{"pod_oom", "orders", `{"killedPods":1,"totalPods":1,"kills30":1,` + wl + `}`, want{"wl:c1/shop/Deployment/orders", "workload", pc.MOOM, pc.ClsResource, true}},
		{"pod_oom", "orders", `{"killedPods":1,"totalPods":9,"kills30":3,` + wl + `}`, want{"wl:c1/shop/Deployment/orders", "workload", pc.MOOM, pc.ClsError, true}},
		{"pod_oom", "orders", `{"killedPods":2,"totalPods":4,"kills30":2,` + wl + `}`, want{"wl:c1/shop/Deployment/orders", "workload", pc.MOOM, pc.ClsError, true}},
		{"pod_cpu_throttle", "orders", `{` + wl + `}`, want{"wl:c1/shop/Deployment/orders", "workload", pc.MThrottle, pc.ClsResource, false}},
		{"pod_mem_leak", "orders", `{` + wl + `}`, want{"wl:c1/shop/Deployment/orders", "workload", mMemLeak, pc.ClsResource, false}},

		{"metric_jvm", "metric_jvm|heap_used", "", svc(pc.MHeap, pc.ClsResource, false)},
		{"metric_jvm", "metric_jvm|gc_time", "", svc(pc.MGC, pc.ClsResource, false)},
		{"metric_jvm", "metric_jvm|threads", "", svc(pc.MThreads, pc.ClsResource, false)},
		{"metric_pool", "metric_pool|used", "", svc(pc.MPool, pc.ClsResource, false)},
		{"metric_http_client", "metric_http_client|p95", "", svc(mHTTPClient, pc.ClsSlow, false)},
		{"metric_k8s", "metric_k8s|cpu@c1", "", svc(mPodMetric, pc.ClsResource, false)},
	} {
		got, ok := FromMLEvent(chstore.MLEvent{ID: "e", Detector: c.det, Service: "orders", Code: c.code, Evidence: c.ev, StartedAt: 1, LastSeen: 2}, nil)
		check(t, c.det+" "+c.code+" "+c.ev, got, ok, c.w)
	}
	for _, det := range []string{"svc_volume_spike", "svc_telemetry_volume", "svc_slowdown", "anomaly_promotion", "yeni_dedektor"} {
		if _, ok := FromMLEvent(chstore.MLEvent{Detector: det, Service: "orders"}, nil); ok {
			t.Errorf("%s eşlenmemeli", det)
		}
	}
	if _, ok := FromMLEvent(chstore.MLEvent{Detector: "svc_error_rate"}, nil); ok {
		t.Error("servissiz olay eşlendi")
	}
}

// Aynı servisi ölçen açan olay ile kanıt aynı ölçü adını taşımaz: çekirdek
// (varlık, ölçü) başına tek olay tutar.
func TestEvidenceNeverSharesOpenerMeasure(t *testing.T) {
	open := map[string]bool{pc.MErr: true, pc.MMedian: true, pc.MP90: true, pc.MDepErr: true, pc.MDepLat: true, pc.MLag: true, pc.MOOM: true}
	for det, r := range mlRules {
		if !r.opens && open[r.measure] {
			t.Errorf("%s kanıt ama ölçüsü %s", det, r.measure)
		}
	}
}

func TestFromMLEventStates(t *testing.T) {
	base := chstore.MLEvent{ID: "e", Detector: "svc_error_rate", Service: "orders", StartedAt: 10, LastSeen: 20}
	open, _ := FromMLEvent(base, nil)
	blindRow := base
	blindRow.Evidence = `{"noDataSince":123}`
	blind, _ := FromMLEvent(blindRow, nil)
	closedRow := base
	closedRow.Stage, closedRow.Evidence = chstore.MLStageClosed, `{"noDataSince":123,"endReason":"veri gelmedi"}`
	closed, _ := FromMLEvent(closedRow, nil)
	if open.State != pc.StOpen || open.EndNs != 0 || open.StartNs != 10 || open.LastNs != 20 {
		t.Errorf("açık: %+v", open)
	}
	if blind.State != pc.StBlind {
		t.Errorf("kör: %+v", blind)
	}
	if closed.State != pc.StClosed || closed.EndNs != 20 || closed.EndReason != "veri gelmedi" {
		t.Errorf("kapalı: %+v", closed)
	}
}

func TestFromMLEventImpactAndTarget(t *testing.T) {
	e := chstore.MLEvent{ID: "e", Detector: "svc_error_rate", Service: "orders", Baseline: 0.01, Observed: 0.5,
		Evidence: `{"source":"vm","ratios":[1,0.5,null,0.5,0.5,0.5],"loads":[1000,100,null,100,100,100],"threshold":0.02,"peak":0.6}`}
	g, _ := FromMLEvent(e, nil)
	if g.Failed != 200 || g.Load != 100 || g.Threshold != 0.02 || g.Peak != 0.6 || g.Source != srcVM {
		t.Errorf("etki: %+v", g)
	}
	e = chstore.MLEvent{ID: "d", Detector: "dependency_error_rate", Service: "orders", Code: "db|orders-db", Evidence: `{"errors":42,"source":"vm"}`}
	g, _ = FromMLEvent(e, []string{"db:postgresql@orders-db"})
	if g.Target != "db:postgresql@orders-db" || g.TargetRaw != "orders-db" || g.Failed != 42 {
		t.Errorf("hedef: %+v", g)
	}
	g, _ = FromMLEvent(e, []string{"db:postgresql@orders-db", "db:redis@orders-db"})
	if g.Target != "" || g.TargetRaw != "orders-db" {
		t.Errorf("belirsiz hedef: %+v", g)
	}
	for ev, src := range map[string]string{`{"source":"kube-state-metrics"}`: srcThanos, `{"source":"cadvisor"}`: srcThanos,
		`{"source":"cadvisor+kube-state-metrics"}`: srcThanos, `{"source":"spanmetrics"}`: srcCH, `{}`: srcVM} {
		g, _ = FromMLEvent(chstore.MLEvent{Detector: "svc_error_rate", Service: "o", Evidence: ev}, nil)
		if g.Source != src {
			t.Errorf("%s → kaynak %q, beklenen %q", ev, g.Source, src)
		}
	}
	g, _ = FromMLEvent(chstore.MLEvent{Detector: "log_volume", Signal: chstore.MLSignalLog, Service: "o"}, nil)
	if g.Source != srcES {
		t.Errorf("log kaynağı %q", g.Source)
	}
}

// §5 tablosundaki eski üreticiler.
func TestFromLegacyProblemFamilies(t *testing.T) {
	const db = "db:oracle@ledger"
	for _, c := range []struct {
		name string
		p    chstore.Problem
		w    want
	}{
		{"db hata", chstore.Problem{RuleID: "db-health:oracle@ledger/x", Service: db, Kind: "db", Metric: chstore.DBHealthMetricErrorPct, Value: 12}, want{db, "db", pc.MErr, pc.ClsError, true}},
		{"db hata sayısı", chstore.Problem{RuleID: "db-health:oracle@ledger/x", Service: db, Kind: "db", Metric: chstore.DBHealthMetricErrorCount}, want{db, "db", mDBErrCount, pc.ClsError, true}},
		{"db yavaş", chstore.Problem{RuleID: "db-health:oracle@ledger/x", Service: db, Kind: "db", Metric: chstore.DBHealthMetricP99Ms}, want{db, "db", pc.MP90, pc.ClsSlow, true}},
		{"kapasite kritik", chstore.Problem{RuleID: "db-capacity:tablespace", Service: db, Kind: "db", Severity: "critical"}, want{db, "db", mCapacity, pc.ClsResource, true}},
		{"kapasite uyarı", chstore.Problem{RuleID: "db-capacity:tablespace", Service: db, Kind: "db", Severity: "warning"}, want{db, "db", mCapacity, pc.ClsResource, false}},
		{"yavaş SQL", chstore.Problem{RuleID: "db-slow-stmt", Service: "orders"}, want{"svc:orders", "service", mSlowStmt, pc.ClsResource, false}},
		{"jvm gc", chstore.Problem{RuleID: "runtime:jvm-gc", Service: "orders"}, want{"svc:orders", "service", pc.MGC, pc.ClsResource, false}},
		{"jvm gc payı", chstore.Problem{RuleID: "runtime:jvm-gc-share", Service: "orders"}, want{"svc:orders", "service", pc.MGC, pc.ClsResource, false}},
		{"dotnet gc", chstore.Problem{RuleID: "runtime:dotnet-gc-pressure", Service: "orders"}, want{"svc:orders", "service", pc.MGC, pc.ClsResource, false}},
		{"dotnet threadpool", chstore.Problem{RuleID: "runtime:dotnet-threadpool-starvation", Service: "orders"}, want{"svc:orders", "service", pc.MThreads, pc.ClsResource, false}},
		{"monitör", chstore.Problem{RuleID: "monitor:m1", Service: "Ana sayfa", Metric: "uptime"}, want{"monitor:m1", "monitor", pc.MProbe, pc.ClsUnavail, true}},
		{"dış kaynak düştü", chstore.Problem{RuleID: "anomaly:ext-down:src", Service: "ext:src", Kind: "external"}, want{"ext:src", "ext", pc.MProbe, pc.ClsUnavail, true}},
		{"dış seri", chstore.Problem{RuleID: "anomaly:ext:src/a:ext:error_count", Service: "ext:src/a", Kind: "external", Metric: "ext:error_count"}, want{"ext:src/a", "ext", "ext:error_count", pc.ClsError, true}},
		{"dış seri, gerçek servis", chstore.Problem{RuleID: "anomaly:ext:src/a:ext:error_count", Service: "orders", Kind: "service", Metric: "ext:error_count"}, want{"svc:orders", "service", "ext:error_count", pc.ClsError, true}},
		{"dış küme", chstore.Problem{RuleID: "anomaly-cluster:ext:src/a", Service: "ext:src/a", Kind: "external", Metric: "ext:error_count"}, want{"ext:src/a", "ext", "ext:error_count", pc.ClsError, true}},
		{"dış tavan", chstore.Problem{RuleID: "anomaly:ext-cap:src", Service: "ext:src", Kind: "external"}, want{"ext:src", "ext", mExtCap, pc.ClsError, true}},
		{"host diski", chstore.Problem{ID: "host-disk:h1:C", RuleID: chstore.RuleHostDisk, Service: "orders"}, want{"host:h1", "host", pc.MDisk, pc.ClsResource, true}},
		{"host servisi", chstore.Problem{ID: chstore.HostServiceProblemID("h1", "Spooler"), RuleID: chstore.RuleHostService}, want{"host:h1", "host", pc.MHostService, pc.ClsUnavail, true}},
		{"host servisi, filo", chstore.Problem{ID: chstore.HostServiceProblemID("*", "Spooler"), RuleID: chstore.RuleHostService}, want{"fleet:host-service:Spooler", fleetKind, pc.MHostService, pc.ClsUnavail, true}},
		{"IIS havuzu", chstore.Problem{ID: chstore.IISPoolProblemID("h1", "Orders"), RuleID: chstore.RuleIISPool, Service: "orders"}, want{"host:h1", "host", pc.MCrash, pc.ClsError, true}},
		{"exception fırtınası", chstore.Problem{RuleID: "exception-storm"}, want{"fleet:exception-storm", fleetKind, mStorm, pc.ClsError, true}},
		{"ortak bağımlılık", chstore.Problem{RuleID: "exception:shared-dependency"}, want{"fleet:exception:shared-dependency", fleetKind, mSharedDep, pc.ClsError, true}},
		{"olmayan tablo", chstore.Problem{RuleID: chstore.RuleDBMissing, Service: "orders"}, want{"svc:orders", "service", pc.MDBMissing, pc.ClsError, true}},
		{"uygulama belleği", chstore.Problem{RuleID: chstore.RuleAppOOM, Service: "orders"}, want{"svc:orders", "service", pc.MAppOOM, pc.ClsError, true}},
		{"ölümcül exception", chstore.Problem{RuleID: "exception:fatal-infrastructure", Service: "orders"}, want{"svc:orders", "service", pc.MNameErr, pc.ClsError, true}},
		{"kullanıcı kuralı", chstore.Problem{RuleID: "r-1", Service: "orders", Metric: "error_rate"}, want{"svc:orders", "service", "rule:r-1", pc.ClsCustom, true}},
		{"yerleşik kural", chstore.Problem{RuleID: "builtin-error-rate", Service: "orders"}, want{"svc:orders", "service", "rule:builtin-error-rate", pc.ClsCustom, true}},
		{"SLO", chstore.Problem{RuleID: "slo:s1", Service: "orders"}, want{"svc:orders", "service", "rule:slo:s1", pc.ClsCustom, true}},
		{"öz sağlık", chstore.Problem{RuleID: "self-ingest-stall"}, want{"self:ingest-stall", "monitor", pc.MSourceCut, pc.ClsMonitor, true}},
	} {
		if c.p.ID == "" {
			c.p.ID = "p1"
		}
		got, ok := FromLegacyProblem(c.p, false)
		check(t, c.name, got, ok, c.w)
		if got.State != pc.StOpen || got.ID != c.p.ID {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	for _, rule := range []string{"", "anomaly-auto:svc:orders", "anomaly-auto:group:x", "anomaly:orders:error_rate", "anomaly-cluster:db:x", "svc-slowdown:orders", "exception-group:abc", "incident:1"} {
		if _, ok := FromLegacyProblem(chstore.Problem{ID: "p", RuleID: rule, Service: "orders"}, false); ok {
			t.Errorf("%q beslenmemeli", rule)
		}
	}
	at := int64(77)
	got, _ := FromLegacyProblem(chstore.Problem{ID: "p", RuleID: "r-1", Service: "o", ResolvedAt: &at}, true)
	if got.State != pc.StClosed || got.EndNs != at || got.LastNs != at {
		t.Errorf("kapanış: %+v", got)
	}
	got, _ = FromLegacyProblem(chstore.Problem{ID: "p", RuleID: "db-health:x", Service: db, Metric: chstore.DBHealthMetricErrorPct, Value: 12, Threshold: 5}, false)
	if got.Observed != 0.12 || got.Threshold != 0.05 {
		t.Errorf("yüzde orana çevrilmedi: %+v", got)
	}
}

func TestSelfScope(t *testing.T) {
	for rule, src := range map[string]string{"self-ingest-stall": srcCH, "self-spool-depth": srcCH, "self-disk-eta": "self-disk-eta", "self-channel-broken": "self-channel-broken"} {
		if g, _ := FromLegacyProblem(chstore.Problem{ID: "p", RuleID: rule}, false); g.Source != src {
			t.Errorf("%s kapsamı %q, beklenen %q", rule, g.Source, src)
		}
	}
	if f := legacyFamily("anomaly-auto:svc:orders"); f != "anomaly-auto:svc" || strings.Contains(legacyFamily("anomaly:orders:p99"), "orders") {
		t.Errorf("aile adı %q", f)
	}
}
