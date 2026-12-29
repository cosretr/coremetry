package problemengine

import (
	"encoding/json"
	"math"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
)

// Kanıt ölçüleri. Çekirdek olayı (varlık, ölçü) ile tekilleştirir: aynı servisi
// daha dar bir açıdan ölçen kanıt, açan olayın adını taşırsa onu ezerdi.
const (
	mBreadth      = "slow_breadth"
	mOpLatency    = "op_latency"
	mOpErr        = "op_error_rate"
	mTail         = "endpoint_tail"
	mErrCount     = "trace_error_count"
	mHTTPClient   = "http_client"
	mDownstream   = "downstream_error"
	mPodMetric    = "pod_metric"
	mFetchThrottl = "kafka_fetch_throttle"
	mMemLeak      = "mem_leak"
	mLogErr       = "log_error_rate"
	mPodOutlier   = "pod_outlier"
)

type mlRule struct {
	measure string
	class   pc.Class
	opens   bool
}

// mlRules — varlığı servisin kendisi (ya da rotası) olan dedektörler. Hedefli,
// kuyruklu ve pod'lu aileler FromMLEvent'te ayrıca ele alınır.
var mlRules = map[string]mlRule{
	"svc_error_rate":       {pc.MErr, pc.ClsError, true},
	"svc_breadth":          {mBreadth, pc.ClsSlow, false},
	"op_latency":           {mOpLatency, pc.ClsSlow, false},
	"op_error_rate":        {mOpErr, pc.ClsError, false},
	"trace_error_count":    {mErrCount, pc.ClsError, false},
	"svc_downstream_error": {mDownstream, pc.ClsError, false},
	"metric_http_client":   {mHTTPClient, pc.ClsSlow, false},
	"metric_pool":          {pc.MPool, pc.ClsResource, false},
	"metric_k8s":           {mPodMetric, pc.ClsResource, false},

	"throughput_drop":    {pc.MLoad, pc.ClsInfo, false},
	"error_rate":         {mLogErr, pc.ClsInfo, false}, // LOG hata oranı; servis hata oranı değil
	"log_volume":         {"log_volume", pc.ClsInfo, false},
	"service_silent":     {"log_silent", pc.ClsInfo, false},
	"template_spike":     {"log_template_spike", pc.ClsInfo, false},
	"rare_template":      {"log_template_rare", pc.ClsInfo, false},
	"new_template":       {"log_template_new", pc.ClsInfo, false},
	"rare_error_code":    {"log_error_code", pc.ClsInfo, false},
	"pod_outlier":        {mPodOutlier, pc.ClsInfo, false},
	"trace_pod_outlier":  {mPodOutlier, pc.ClsInfo, false},
	"change_point":       {"log_change_point", pc.ClsInfo, false},
	"trace_change_point": {"trace_change_point", pc.ClsInfo, false},
}

var jvmMeasures = map[string]string{"heap_used": pc.MHeap, "gc_time": pc.MGC, "threads": pc.MThreads}

type evidence map[string]any

func parseEvidence(raw string) evidence {
	var m map[string]any
	if raw == "" || json.Unmarshal([]byte(raw), &m) != nil {
		return evidence{}
	}
	return m
}

func (e evidence) str(k string) string { s, _ := e[k].(string); return s }

func (e evidence) num(k string) float64 {
	f, _ := e[k].(float64)
	return f
}

// nums — sayı dizisi; ölçülmemiş (null) dakika NaN.
func (e evidence) nums(k string) []float64 {
	a, _ := e[k].([]any)
	out := make([]float64, len(a))
	for i, v := range a {
		f, ok := v.(float64)
		if !ok {
			f = math.NaN()
		}
		out[i] = f
	}
	return out
}

// sourceOf — kaynağın kapsam adı: kör kapsam (Scope) bununla eşleşir.
func sourceOf(s, signal string) string {
	switch {
	case strings.Contains(s, "kube-state-metrics") || s == "cadvisor" || s == "thanos":
		return srcThanos
	case s == "vm" || s == "op_latency":
		return srcVM
	case s == "spanmetrics":
		return srcCH
	case s != "" && signal != chstore.MLSignalLog:
		return s
	case signal == chstore.MLSignalLog:
		return srcES
	}
	return srcVM
}

const (
	srcVM     = "vm"
	srcThanos = "thanos"
	srcCH     = "ch"
	srcES     = "es"
)

// endpointID — rota "/" ile başlamıyorsa araya boşluk girer; yoksa servis adı
// ile rota ayrılamazdı.
func endpointID(svc, route string) string {
	if !strings.HasPrefix(route, "/") {
		route = " " + route
	}
	return "endpoint:" + svc + route
}

// FromMLEvent — SAF: ML satırı → olay. false: aile v2'ye verilmiyor (çağıran
// sayar). callees: olayın servisinin çağırdıkları; bağımlılık hedefi bunlar
// arasında aranır, tek eşleşme yoksa yalnız TargetRaw dolar.
func FromMLEvent(e chstore.MLEvent, callees []string) (pc.Event, bool) {
	ev := parseEvidence(e.Evidence)
	out := pc.Event{ID: e.ID, Kind: "service", Service: e.Service, Source: sourceOf(ev.str("source"), e.Signal),
		StartNs: e.StartedAt, LastNs: e.LastSeen, Base: e.Baseline, Observed: e.Observed,
		Threshold: ev.num("threshold"), Peak: ev.num("peak"), EndReason: ev.str("endReason"),
		Chronic: e.Stage == chstore.MLStageChronic, Cluster: ev.str("cluster")}
	if e.Service != "" {
		out.Entity = entity.ServiceID(e.Service)
	}
	switch {
	case e.Stage == chstore.MLStageClosed:
		out.State, out.EndNs = pc.StClosed, e.LastSeen
	case ev.num("noDataSince") > 0:
		out.State = pc.StBlind
	}

	r, ok := mlRules[e.Detector]
	switch e.Detector {
	case "svc_response_time", "endpoint_impact", "endpoint_tail":
		r, ok = latencyRule(e.Detector, ev.str("measure")), true
	case "dependency_latency", "dependency_error_rate":
		_, target, _ := strings.Cut(e.Code, "|")
		if target == "" {
			return pc.Event{}, false
		}
		out.TargetRaw = target
		out.Target, _ = ResolveTarget(target, callees)
		r, ok = mlRule{pc.MDepLat, pc.ClsSlow, true}, true
		if e.Detector == "dependency_error_rate" {
			r = mlRule{pc.MDepErr, pc.ClsError, true}
		}
	case "metric_kafka", "metric_jvm":
		r, ok = metricRule(e, &out)
	case "metric_pool", "metric_k8s", "metric_http_client":
		_, _, out.Cluster = splitMetricCode(e.Code)
	case "pod_oom", "pod_cpu_throttle", "pod_mem_leak":
		r, ok = podRule(e.Detector, ev, &out), true
	}
	if !ok || out.Entity == "" {
		return pc.Event{}, false
	}
	switch e.Detector {
	case "endpoint_impact", "endpoint_tail", "op_latency", "op_error_rate":
		if e.Code != "" {
			out.Entity, out.Kind = endpointID(e.Service, e.Code), "endpoint"
		}
	}
	out.Measure, out.Class, out.Opens = r.measure, r.class, r.opens
	impact(&out, ev)
	return out, true
}

// latencyRule — kanıttaki öncü ölçü: hata oranı, medyan ya da en yavaş %10.
func latencyRule(det, measure string) mlRule {
	r := mlRule{pc.MErr, pc.ClsError, true}
	switch {
	case det == "endpoint_tail":
		if measure == "slow_share" {
			return mlRule{mTail + "_slow", pc.ClsSlow, false}
		}
		return mlRule{mTail + "_4xx", pc.ClsError, false}
	case strings.HasSuffix(measure, "_p90"):
		r = mlRule{pc.MP90, pc.ClsSlow, true}
	case strings.HasSuffix(measure, "_p50") || det == "svc_response_time":
		r = mlRule{pc.MMedian, pc.ClsSlow, true}
	}
	return r
}

// splitMetricCode — "aile|ifade[#topic][@cluster]".
func splitMetricCode(code string) (expr, topic, cluster string) {
	_, rest, _ := strings.Cut(code, "|")
	rest, cluster, _ = strings.Cut(rest, "@")
	expr, topic, _ = strings.Cut(rest, "#")
	return expr, topic, cluster
}

func metricRule(e chstore.MLEvent, out *pc.Event) (mlRule, bool) {
	expr, topic, cluster := splitMetricCode(e.Code)
	out.Cluster = cluster
	if e.Detector == "metric_jvm" {
		m := jvmMeasures[expr]
		if m == "" {
			m = "jvm_" + expr
		}
		return mlRule{m, pc.ClsResource, false}, true
	}
	if expr != "consumer_lag" {
		return mlRule{mFetchThrottl, pc.ClsSlow, false}, true
	}
	if e.Service == "" {
		return mlRule{}, false
	}
	// Olay tüketicinin o topic'teki birikmesidir; topic'in kendisi değil.
	out.Entity, out.Kind = "queue:"+e.Service, "queue"
	if topic != "" {
		out.Entity += "/" + topic
	}
	return mlRule{pc.MLag, pc.ClsSlow, true}, true
}

// podRule — iş yükü düzeyindeki pod aileleri.
func podRule(det string, ev evidence, out *pc.Event) mlRule {
	if wl := ev.str("workload"); wl != "" {
		out.Entity, out.Kind = entity.CanonicalID(wl), "workload"
	}
	out.Namespace = ev.str("namespace")
	switch det {
	case "pod_oom":
		killed, total := ev.num("killedPods"), ev.num("totalPods")
		// Döngü: 30 dakikada ≥ 3 ölüm ya da pod'ların en az yarısı.
		if ev.num("kills30") >= 3 || (killed > 1 && total > 0 && killed/total >= 0.5) {
			return mlRule{pc.MOOM, pc.ClsError, true}
		}
		return mlRule{pc.MOOM, pc.ClsResource, true}
	case "pod_cpu_throttle":
		return mlRule{pc.MThrottle, pc.ClsResource, false}
	}
	return mlRule{mMemLeak, pc.ClsResource, false}
}

// impact — son 5 dakikanın etkisi: başarısız ve etkilenen istek, yük (istek/dk).
func impact(out *pc.Event, ev evidence) {
	ratios, loads := ev.nums("ratios"), ev.nums("loads")
	n, sum := 0, 0.0
	for i := max(0, len(loads)-5); i < len(loads); i++ {
		if math.IsNaN(loads[i]) {
			continue
		}
		n++
		sum += loads[i]
		if out.Measure == pc.MErr && len(ratios) == len(loads) && !math.IsNaN(ratios[i]) {
			out.Failed += ratios[i] * loads[i]
		}
	}
	if n > 0 {
		out.Load = sum / float64(n)
	}
	switch {
	case out.Measure == pc.MDepErr:
		out.Failed = ev.num("errors")
	case out.Class == pc.ClsError:
	case ev.num("affected5m") > 0:
		out.Affected = ev.num("affected5m")
	case out.Class == pc.ClsSlow:
		out.Affected = ev.num("calls5m")
	}
}
