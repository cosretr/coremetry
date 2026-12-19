package api

import (
	"fmt"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/anomaly"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/logstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// svcHealthFixture — canlı QA turlarının (2026-12-19) ŞEKLİNDE kurgusal
// demet: shape "troubled" (giden çağrı bulgulu, 101 hata logu), "db" (DB
// hatası, seviyesiz log yedeği, deploy), "quiet" (24 saat, bulgusuz).
func svcHealthFixture(shape string) svcHealthParts {
	u := func(v uint64) *uint64 { return &v }
	f := func(v float64) *float64 { return &v }
	in := func(v int) *int { return &v }
	svc := "checkout"
	rangeS := int64(3600)
	if shape == "quiet" {
		rangeS = 86400
	}
	cx := &aiServiceContext{Service: svc, RangeS: rangeS,
		Current:   aiRED{Spans: 3417, Rate: 0.9, ErrorRate: 8.66, ErrorCount: 296, P50Ms: 492, P95Ms: 1953, P99Ms: 2920},
		Baseline:  aiRED{Spans: 3509, ErrorRate: 7.24, P50Ms: 480, P99Ms: 3496},
		TopErrors: []aiErrCount{{Type: "Error", Count: 120}, {Type: "TimeoutError", Count: 20}},
		Business: map[string][]chstore.BusinessSlice{
			"CHANNEL_CODE":  {{Value: "010101", Calls: 1629, Errors: 165, ErrPct: 10.1}, {Value: "030101", Calls: 877, Errors: 59, ErrPct: 6.7}, {Value: "020202", Calls: 271, Errors: 22, ErrPct: 8.1}, {Value: "050505", Calls: 119, Errors: 15, ErrPct: 12.6}, {Value: "040404", Calls: 155, Errors: 9, ErrPct: 5.8}},
			"FUNCTION_CODE": {{Value: "F1163", Calls: 15, Errors: 4, ErrPct: 26.7}, {Value: "F1228", Calls: 14, Errors: 4, ErrPct: 28.6}, {Value: "F1133", Calls: 11, Errors: 4, ErrPct: 36.4}, {Value: "F1114", Calls: 10, Errors: 4, ErrPct: 40.0}, {Value: "F1270", Calls: 9, Errors: 4, ErrPct: 44.4}},
		},
		Upstream:   []string{"edge-gateway (240 çağrı, %7.9 hata)", "web-front (120 çağrı)", "batch-a (90 çağrı)", "batch-b (80 çağrı)", "batch-c (70 çağrı)", "batch-d (60 çağrı)"},
		Downstream: []string{"edge-gateway (5707 çağrı, %8.8 hata)", "payments-api (481 çağrı, %7.9 hata)", "orders-db (300 çağrı)"},
		Deploys:    []aiDeploy{{Version: "release.20261219.r1"}},
	}
	cx.upTotal, cx.downTotal = 9, 3
	rep := mcptools.ServiceHealthReport{WindowS: int(rangeS), To: "2026-12-19T20:14:00Z",
		Metrics: mcptools.HRMetrics{Status: mcptools.HRStatusMissing, Source: "VictoriaMetrics (örneklenmemiş metrik RED) · http_server_request_duration_seconds_count",
			Note: "http_server_request_duration_seconds_count bu pencerede seri döndürmedi"},
		TraceErrors: mcptools.HRTraceErrors{Status: "ok", Source: "service_summary_5m (örneklenmiş span)", StoredSpans: 3399, ErrorSpans: 295, ErrorSharePct: 8.68,
			PriorErrorSpans: u(265), PriorErrorSharePct: f(7.44), Trend: "yatay", ErrorTraces: u(259), ErrorTracesWindowS: int(rangeS),
			Note: "örneklenmiş: upstream tüm hataları + %5'ini saklar — bu, saklanan span'ler içindeki hata payıdır, gerçek hata oranı DEĞİL (gerçek oran: metrics)"},
		ErrorOps: mcptools.HROps{Status: "ok", Source: "spans — yalnız hatalı span'ler (hatalar örneklenmez), son 1 sa; hata % = operation_summary_5m saklanan span'leri (örneklenmiş)",
			Rows: []mcptools.HROp{
				{Operation: "POST /transfers", Errors: 50, ErrorPct: f(18.12), Dominant: "status=error (insufficient funds)", DominantPct: 60, SampleTrace: "2b8e5d77dc497191eed4b34d46728aa1"},
				{Operation: "POST /cards/authorize", Errors: 30, ErrorPct: f(16.86), Dominant: "http=402", DominantPct: 80, SampleTrace: "1607540b121480f686cc32f024974281"},
				{Operation: "POST /billpay", Errors: 20, ErrorPct: f(13.99), Dominant: "http=402", DominantPct: 90, SampleTrace: "f41c3916b8da792de11e76270e38f472"}}},
		Technical: mcptools.HRTech{Status: mcptools.HRStatusOK, Source: "spans — yalnız hatalı span'ler (hatalar örneklenmez), son 1 sa",
			HTTPStatus:       []mcptools.HRCount{{Value: "402", Errors: 90, SharePct: 30}, {Value: "401", Errors: 20, SharePct: 7}},
			GRPCStatus:       []mcptools.HRCount{{Value: "UNAVAILABLE", Errors: 7, SharePct: 2}},
			Downstream:       []mcptools.HRDown{{Target: "payments-api", Source: "topology", ErrorPct: 7.9}},
			DownstreamStatus: "vm = örneklenmemiş hata %; topology = saklanan span'ler (örneklenmiş)"},
		Exceptions: mcptools.HRExceptions{Status: mcptools.HRStatusNone, Source: "exception_groups (occurrences = grubun toplamı)", Note: "pencerede etkin exception grubu yok"},
		Messaging: mcptools.HRMessaging{Status: mcptools.HRStatusNone, Source: "messaging_caller_summary_5m (örneklenmiş span) + Kafka istemci metrikleri (VictoriaMetrics)",
			Note: "pencerede bu servisin Kafka/MQ span'i ya da Kafka istemci metriği yok", LagStatus: "ölçülmüyor (tüketici rolü görülmedi)"},
		Context: mcptools.HRContext{OpenProblems: u(0), Anomalies: in(0), DeployStatus: "pencerede deploy yok"},
	}
	if shape == "db" {
		rep.Technical.HTTPStatus, rep.Technical.GRPCStatus = nil, nil
		rep.Technical.DB = []mcptools.HRCount{{Value: "orders-db", Errors: 36, SharePct: 50}}
		rep.Context.LastDeploy = &mcptools.HRDeploy{Version: "release.20261219.r1", At: "2026-12-19T17:57:24Z"}
	}
	verdict := renderServiceHealthVerdictTR("Sorunlu", []string{"hata oranı %8,66 (baseline %7,24)",
		"tarama: aşağı hedef POST /billpay — hata oranı %13,56 (baseline %6,91)",
		"tarama: aşağı hedef POST /cards/authorize — hata oranı %16,67 (baseline %13,71)",
		"tarama: aşağı hedef POST /transfers — hata oranı %18,02 (baseline %14,29)"},
		"Önce \"Hatalı trace'ler\" bağlantısından en yeni hatalı trace'i açın, ardından o trace'in loglarına bakın.") + verdictErrSourceNoteTR
	var recs []*logstore.LogRecord
	bodies := []string{
		"%s: gRPC UNAVAILABLE: connection to model-serving:8500 refused — all subchannels in TRANSIENT_FAILURE",
		"%s: ORA-01555: snapshot too old: rollback segment too small during statement scan",
		"Login failed: 401 Unauthorized for user session %s",
		"LoanApplication failed: loan declined by scoring engine for applicant %s",
		"%s: ECONNREFUSED: connection refused to cache-2:6379 — fraud rule cache circuit breaker open",
		"CardPayment failed: 402 insufficient funds on card ending %s",
		"Transfer failed: transfer blocked by fraud rules for request %s",
		"KYC rejected: document verification failed for customer %s",
		"BillPay failed: insufficient funds for biller %s",
		"Statement render failed: template missing for account %s",
	}
	n := 0
	for i, body := range bodies {
		for k := 0; k < 12-i; k++ {
			n++
			recs = append(recs, &logstore.LogRecord{Timestamp: int64(n) * 30e9, ServiceName: svc,
				Body: fmt.Sprintf(body, svc), TraceID: fmt.Sprintf("%032x", n*7919)})
		}
	}
	logs := guidedLogParts{recs: recs, sampleOK: true, tplOK: true, tsvcs: []string{svc},
		series: []logstore.LogSeries{{Name: "ERROR", Points: []logstore.LogPoint{{V: 101}}}, {Name: "INFO", Points: []logstore.LogPoint{{V: 900}}}}}
	logs.ev = renderLogSampleTR(recs, false, svc) + renderNewLogTemplatesTR(nil, logs.tsvcs, rangeS) + renderLogErrorsEvidenceTR(logs.series, nil, svc, rangeS)
	if shape == "db" {
		logs.fallback = true
		logs.tpls = []anomaly.LogTemplateEvidence{{Service: svc, TotalCount: 4, Template: "PKG_LEDGER raised <*>"}}
	}
	sw := mcptools.SweepResult{OK: true,
		Scanned: mcptools.SweepScanned{Pods: 3, Operations: 13, Functions: 8, FunctionsSource: "spans", Clusters: 1},
		Sections: []mcptools.SweepSection{
			{Name: "red", State: "ok", Summary: "3417 span, hata oranı %8.66, p99 2920 ms (önceki pencere: %7.44, 3509 ms)"},
			{Name: "problems", State: "empty", Summary: "açık konu yok"},
			{Name: "ops", State: "ok", Summary: "13 operasyon tarandı: 5 kritik, 4 uyarı (hacim tabanı > 100 span)"},
			{Name: "functions", State: "ok", Summary: "8 fonksiyon kodu tarandı (spans): 0 kritik, 0 uyarı", Note: "ham span kırılımı (ilk 8 kod, hataya göre); baseline ve p99 yok — yalnız mutlak hata eşiği (≥%5)"},
			{Name: "pods", State: "ok", Summary: "3 pod, 1 cluster: 0 kritik, 0 uyarı"},
			{Name: "jvm", State: "skipped", Summary: "runtime Node.js — JVM metriği bu servis için okunmadı"},
			{Name: "deploys", State: "empty", Summary: "veri yok: başlangıçtan önceki 2 saatte bu serviste deploy / rollout yok"},
			{Name: "k8s", State: "ok", Summary: "3 pod: bekleme sebebi, pencerede OOM ya da Pending/Failed yok"},
			{Name: "logs", State: "ok", Summary: "3 sorunlu bulgunun logları okundu"}}}
	if shape != "quiet" {
		sw.FindingsHasMore = true
		for i, op := range []string{"POST /billpay", "POST /cards/authorize", "POST /transfers"} {
			sw.Findings = append(sw.Findings, mcptools.SweepFinding{Rank: i + 1, Kind: "operation", Name: op, SpanKind: "CLIENT", Level: "crit",
				Reasons: []string{"hata oranı %13,56 (baseline %6,91)"},
				Logs:    &mcptools.SweepLogs{State: "ok", Summary: "hatalı trace f41c3916: 1 log (1 ERROR+); ilki: BillPay failed: insufficient funds"}})
		}
	}
	return svcHealthParts{Service: svc, RangeS: rangeS, Verdict: verdict, Cx: cx,
		SLOText: renderSLOStatusTR(guidedSLOSet{}, svc) + "\n", ProbsRead: true, TracesRead: true,
		Traces: []chstore.TraceRow{{TraceID: "6d1edfa9964c6f0bfbd66b7893709973", RootName: "POST /transfers", DurationMs: 2329},
			{TraceID: "1607540b121480f686cc32f024974281", RootName: "POST /cards/authorize", DurationMs: 734},
			{TraceID: "f41c3916b8da792de11e76270e38f472", RootName: "POST /billpay", DurationMs: 196},
			{TraceID: "7047680f7e5bf1763f17ef616bc39b60", RootName: "POST /transfers", DurationMs: 1775}},
		Logs: &logs, Sweep: &sw, Report: &rep}
}

// TestComposeServiceHealthEvidence — modele giden metin: hüküm aynen başta,
// her olgu kategorisi duruyor, aynı sayı bir kez, boş adımlar tek satır,
// bayt tavanı (aynı fikstürde eski metin 6,8–7,5 KB).
func TestComposeServiceHealthEvidence(t *testing.T) {
	for _, shape := range []string{"troubled", "db", "quiet"} {
		p := svcHealthFixture(shape)
		out := composeServiceHealthEvidenceTR(p)
		if !strings.HasPrefix(out, p.Verdict) {
			t.Fatalf("%s: hüküm aynen başta olmalı", shape)
		}
		if len(out) > 4800 {
			t.Errorf("%s: kanıt %d B (tavan 4800)", shape, len(out))
		}
		for _, want := range []string{
			"RED: rate=0.9 span/s", "Baseline (önceki", mcptools.HealthReportMarker, "1) Metrikler", "2) Trace hataları", "hatalı trace 259",
			"3) En çok hata veren operasyonlar", "POST /transfers: 50 hata", "örnek trace 2b8e5d77dc497191eed4b34d46728aa1",
			"4) Teknik hatalar", "5) Exception'lar: pencerede etkin exception grubu yok", "6) Messaging: pencerede", "Bağlam: açık problem 0",
			"CHANNEL_CODE kırılımı", "Upstream (çağıranlar)", "Son hatalı trace'ler: 6d1edfa9964c6f0bfbd66b7893709973",
			"LOGLAR — severity (son ", "×12 checkout: gRPC UNAVAILABLE", "TARAMA (deterministik eşik, model değil): 3 pod",
			"Boş adımlar (bakıldı, veri yok): SLO tanımlı değil", "açık problem yok", "tarama: JVM atlandı (runtime Node.js), deploy",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("%s: kanıtta yok: %q\n%s", shape, want, out)
			}
		}
		// Her sayı bir kez: span hata payı, p99, span raporu payı (8.68) tekrar etmez.
		for _, once := range []string{"8.66%", "p99=2920ms", "13 operasyon tarandı"} {
			if c := strings.Count(out, once); c != 1 {
				t.Errorf("%s: %q %d kez", shape, once, c)
			}
		}
		for _, no := range []string{"8.68", "Açık problem yok.\n", "SLO DURUMU", "servis RED:", "Servis: checkout (son"} {
			if strings.Contains(out, no) {
				t.Errorf("%s: tekrar / boş blok kaldı: %q", shape, no)
			}
		}
		if shape == "db" {
			for _, want := range []string{"DB: orders-db 36", "son deploy release.20261219.r1", "Pencerede ilk kez görülen log şablonları", "seviyesiz son loglar"} {
				if !strings.Contains(out, want) {
					t.Errorf("db: kanıtta yok: %q", want)
				}
			}
			if strings.Contains(out, "Deploy(lar):") {
				t.Error("db: deploy raporun Bağlam satırında — servis bağlamında tekrar yazılmaz")
			}
		}
		if shape == "quiet" && !strings.Contains(out, "sorunlu bulgu yok") {
			t.Error("quiet: bulgusuz tarama söylenmeli")
		}
	}
}

// TestComposeServiceHealthRedOnly — tek ölçü sorusu: hüküm + RED + baseline
// + metrik satırı, ~1 KB; rapor, log ve tarama yok.
func TestComposeServiceHealthRedOnly(t *testing.T) {
	p := svcHealthFixture("troubled")
	p.RedOnly = true
	out := composeServiceHealthEvidenceTR(p)
	if !strings.HasPrefix(out, p.Verdict) || len(out) > 1500 {
		t.Fatalf("kısa görünüm %d B:\n%s", len(out), out)
	}
	for _, want := range []string{"RED: rate=0.9 span/s", "hatalı span payı (4xx dahil)=8.66%", "Baseline (önceki 60 dk)", "Metrikler [VictoriaMetrics, örneklenmemiş]: ölçülmüyor", "Trace hataları"} {
		if !strings.Contains(out, want) {
			t.Errorf("yok: %q\n%s", want, out)
		}
	}
	for _, no := range []string{mcptools.HealthReportMarker, "LOGLAR", "TARAMA", "CHANNEL_CODE"} {
		if strings.Contains(out, no) {
			t.Errorf("kısa görünümde %q olmamalı", no)
		}
	}
}

func TestSingleMetricAsk(t *testing.T) {
	for q, want := range map[string]bool{
		"hata oranı kaç?": true, "peki p99?": true, "p95 ne": true, "istek hızı kaç": true, "error rate?": true,
		"checkout hata oranı kaç?":     true,
		"checkout son 1 saatte nasıl?": false, "hata oranı neden yüksek?": false, "p99 dün de aynı mıydı?": false,
		"hata oranı arttı mı": false, "loglarda hata var mı": false, "deploy oldu mu?": false, "": false,
		"hata oranı kaç ve hangi operasyonlarda yoğunlaşıyor bunu detaylı anlat": false,
	} {
		if got := singleMetricAsk(normalizeGuidedMsg(q)); got != want {
			t.Errorf("%q: %v, beklenen %v", q, got, want)
		}
	}
}

func TestLFHealthRedOnly(t *testing.T) {
	on := &v2LoopPlan{MetricAsk: true}
	if !lfHealthRedOnly(on, mcptools.LFServiceHealthName, guidedServiceHealth) {
		t.Error("tek ölçü sorusu + service_health genel → kısa görünüm")
	}
	for _, c := range []struct {
		p      *v2LoopPlan
		tool   string
		intent guidedIntent
	}{{nil, mcptools.LFServiceHealthName, guidedServiceHealth}, {&v2LoopPlan{}, mcptools.LFServiceHealthName, guidedServiceHealth},
		{on, mcptools.LFServiceHealthName, guidedPodHealth}, {on, mcptools.LFServiceHealthName, guidedFamilyHealth}, {on, mcptools.LFProblemsName, guidedServiceHealth}} {
		if lfHealthRedOnly(c.p, c.tool, c.intent) {
			t.Errorf("kısa görünüm olmamalı: %+v", c)
		}
	}
}
