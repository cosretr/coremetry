package api

import (
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/logstore"
	"github.com/cilcenk/coremetry/internal/tracechain"
)

// relTrace — app (kök) → edge-gateway → bff → host-adapter; neden en derindeki
// çağrının öteki ucunda açıkça yazılı.
func relTrace(cause string) []chstore.SpanRow {
	return []chstore.SpanRow{
		czFail(czSpan("r", "", "shop-app", "POST /api/transfer", "client", 0, 1150, nil), 503, "503 Service Unavailable"),
		czFail(czSpan("g", "r", "edge-gateway", "POST /api/transfer", "server", 5, 1138, nil), 503, "503: host unavailable"),
		czFail(czSpan("b", "g", "shop-bff", "POST /transfer", "server", 10, 1122, nil), 503, "host-adapter returned 503"),
		czFail(czSpan("c", "b", "shop-bff", "POST host-adapter /submit", "client", 15, 1106, nil), 503, "503"),
		czFail(czSpan("s", "b", "host-adapter", "POST /submit", "server", 16, 1102, nil), 503, cause),
		czSpan("d", "s", "host-adapter", "INSERT ORDERS", "client", 20, 20, nil),
	}
}

func relLog(span, svc, body string) *logstore.LogRecord {
	return &logstore.LogRecord{Severity: 17, SeverityText: "ERROR", ServiceName: svc, SpanID: span, Body: body}
}

func relLines(src traceVerdictSrc) string {
	src.Chain = tracechain.Of(src.Spans)
	return traceVerdictLines(src)
}

const relTLS = "shop-app: tls: handshake failure with card-network gateway: unsupported cipher suite"

// Hatanın nedeni derinde açık; üstteki servis adı trace'te geçmeyen bir hedefle
// ilgili ayrı bir hata yazmış: bağı görünmüyor.
func TestTraceLogRelationUnrelated(t *testing.T) {
	src := traceVerdictSrc{Spans: relTrace("CICS ECI rc=-3 ECI_ERR_NO_CICS"), Logs: []*logstore.LogRecord{relLog("r", "shop-app", relTLS)}}
	lines := relLines(src)
	want := `shop-app kaydının ("tls: handshake failure with card-network gateway: unsupported cipher suite") hatayla bağı görünmüyor; karar span'lere dayanıyor.`
	if !strings.Contains(lines, want) {
		t.Fatalf("%q", lines)
	}
	evidence := lines + "Trace x with 6 spans\n\nLOGLAR (trace_id ile 1 kayıt)\n- [L1] 10:00:00.000 ERROR shop-app | x"
	got := finishTraceChainAnswer(evidence, "Bağımlılık hatası\nKARAR: a.\nLOGLAR: uzun TLS anlatımı.\nBelirleyici satır: L1\nSonraki adım:\n- z.")
	if got != "Bağımlılık hatası\nKARAR: a.\nLOGLAR: "+want+"\nBelirleyici satır: yok\nSonraki adım:\n- z." {
		t.Fatalf("%q", got)
	}
	// Başka kayıt da varsa LOGLAR bölümü modelindir; yalnız o kayıt dışarıda kalır.
	src.Logs = append(src.Logs, relLog("s", "host-adapter", "program SUBMIT1 abended"))
	lines = relLines(src)
	if !strings.Contains(lines, "hatayla bağı görünmüyor") || traceChainGuardFrom(lines+"Trace x with 6 spans").NoLogs != "" {
		t.Fatalf("karışık loglar: %q", lines)
	}
}

// Kuşkuda satır ilgisiz sayılmaz.
func TestTraceLogRelationDoubtKeepsLog(t *testing.T) {
	cics := "CICS ECI rc=-3 ECI_ERR_NO_CICS"
	stack := relLog("r", "shop-app", relTLS)
	stack.Attributes = map[string]string{"exception.type": "javax.net.ssl.SSLHandshakeException"}
	info := relLog("r", "shop-app", relTLS)
	info.Severity, info.SeverityText = 9, "INFO"
	second := append(relTrace(cics), czFail(czSpan("o", "g", "edge-gateway", "POST limits", "client", 1125, 10, nil), 0, "x"))
	known := append(relTrace(cics), czSpan("n", "r", "shop-app", "GET card-network", "client", 1, 2, nil))
	for name, src := range map[string]traceVerdictSrc{
		"hatanın kaynağındaki servis":  {Spans: relTrace(cics), Logs: []*logstore.LogRecord{relLog("c", "shop-bff", relTLS)}},
		"çağrılan servis":              {Spans: relTrace(cics), Logs: []*logstore.LogRecord{relLog("s", "host-adapter", relTLS)}},
		"trace'te olmayan servis":      {Spans: relTrace(cics), Logs: []*logstore.LogRecord{relLog("", "other", relTLS)}},
		"span başka servisin":          {Spans: relTrace(cics), Logs: []*logstore.LogRecord{relLog("s", "shop-app", relTLS)}},
		"neden span'de açık değil":     {Spans: relTrace("503"), Logs: []*logstore.LogRecord{relLog("r", "shop-app", relTLS)}},
		"ortak hedef":                  {Spans: relTrace(cics), Logs: []*logstore.LogRecord{relLog("r", "shop-app", "tls failure with host-adapter")}},
		"ortak kod":                    {Spans: relTrace(cics), Logs: []*logstore.LogRecord{relLog("r", "shop-app", "got 503 from card-network")}},
		"ortak hata sözü":              {Spans: relTrace(cics), Logs: []*logstore.LogRecord{relLog("r", "shop-app", "card-network unavailable, called from card-network")}},
		"hedef söylemiyor":             {Spans: relTrace(cics), Logs: []*logstore.LogRecord{relLog("r", "shop-app", "tls: unsupported cipher suite")}},
		"hedef trace'teki bir çağrı":   {Spans: known, Logs: []*logstore.LogRecord{relLog("r", "shop-app", relTLS)}},
		"nedeni ayrı ikinci hata":      {Spans: second, Logs: []*logstore.LogRecord{relLog("r", "shop-app", relTLS)}},
		"exception taşıyor":            {Spans: relTrace(cics), Logs: []*logstore.LogRecord{stack}},
		"olağan kayıt":                 {Spans: relTrace(cics), Logs: []*logstore.LogRecord{info}},
		"kısmi trace":                  {Spans: relTrace(cics), Partial: true, Logs: []*logstore.LogRecord{relLog("r", "shop-app", relTLS)}},
		"alt çağrı başarılı görünüyor": {Spans: relTrace(cics), OkUnderFail: true, Logs: []*logstore.LogRecord{relLog("r", "shop-app", relTLS)}},
		"log yok":                      {Spans: relTrace(cics)},
	} {
		if l := relLines(src); strings.Contains(l, "LOG BAĞI") {
			t.Errorf("%s: satır beklenmiyordu: %q", name, l)
		}
	}
}

// Kayıt hatalı çağrının kendisinde yazılmış ama başka bir olayı anlatıyor:
// ilgisiz denmez, LOGLAR da sabitlenmez; yalnız "kesin değil" satırı girer.
func TestTraceLogRelationSameSpanIsUncertain(t *testing.T) {
	spans := []chstore.SpanRow{
		czSpan("r", "", "hook-sender", "orders.settled process", "consumer", 0, 109, nil),
		czFail(czSpan("p", "r", "hook-sender", "POST partner-two", "client", 5, 65, nil), 502, "delivery timeout after 10s"),
	}
	body := "hook-sender: fraud decision DECLINE: rule HIGH_VELOCITY tripped, model score 0.93"
	lines := relLines(traceVerdictSrc{Spans: spans, Logs: []*logstore.LogRecord{relLog("p", "hook-sender", body)}})
	if !strings.Contains(lines, "hatayla bağı kesin değil") || strings.Contains(lines, "bağı görünmüyor") {
		t.Fatalf("%q", lines)
	}
	if g := traceChainGuardFrom(lines + "Trace x with 2 spans"); g.NoLogs != "" {
		t.Fatalf("%+v", g)
	}
	// Dolandırıcılık kontrolü trace'te çağrılmışsa ret isteğin parçasıdır.
	spans = append(spans, czSpan("f", "r", "hook-sender", "POST fraud-check", "client", 1, 2, nil))
	if l := relLines(traceVerdictSrc{Spans: spans, Logs: []*logstore.LogRecord{relLog("p", "hook-sender", body)}}); strings.Contains(l, "LOG BAĞI") {
		t.Fatalf("%q", l)
	}
}

// Uyum / yaptırım / dolandırıcılık reddi başarılı biten istekte olağan sayılmaz.
func TestTraceVerdictControlReject(t *testing.T) {
	const check = "Kontrol reddetti ama istek başarılı döndü (HTTP 200); bu beklenen mi, doğrulanmalı."
	for _, c := range []struct {
		name, msg string
		want      bool
	}{
		{"screening-v2/Screen", "sanctions screening DECLINE: watchlist match over threshold", true},
		{"fraud-check/Score", "transaction rejected", true},
		{"AmlService/Check", "AML rule blocked", true},
		{"kontrol/Tara", "Yaptırım listesi eşleşmesi: işlem reddedildi", true},
		{"screening-v2/Screen", "sanctions screening timed out", false},
		{"fraud-check/Score", "connection rejected", false},
		{"pricing/Get", "offer declined", false},
		{"screening-v2/Screen", "no watchlist match, sanctions list empty", false},
	} {
		s := vTrace(200, 0, c.msg, nil)
		s[2].Name = c.name
		lines := relLines(traceVerdictSrc{Spans: s})
		if got := strings.Contains(lines, check); got != c.want {
			t.Errorf("%s / %q: %v\n%s", c.name, c.msg, got, lines)
		}
		g := traceChainGuardFrom(lines + "Trace x with 3 spans")
		if g.Label != "Başarılı" || !strings.HasSuffix(g.Lead, "isteği düşürmedi.") {
			t.Errorf("%s: %+v", c.name, g)
		}
		out := finishTraceChainAnswer(lines+"Trace x with 3 spans", "Başarılı\nKARAR: İstek başarıyla bitti.\n\nRet yaygın.\nLOGLAR: y.\nSonraki adım:\n- z.")
		if got := strings.Contains(out, "Ret yaygın. "+check+"\nLOGLAR: y."); got != c.want {
			t.Errorf("%s cevap: %q", c.name, out)
		}
	}
	// Başarı kuşkuluyken de söylenir.
	s := vTrace(200, 0, "fraud check DECLINE", nil)
	if l := relLines(traceVerdictSrc{Spans: s, LogsUnread: true}); !strings.Contains(l, check) {
		t.Errorf("kuşkulu başarı: %q", l)
	}
}

// RPC adı soyulunca "/Screen" kalıyordu; HTTP yolları aynen.
func TestTraceFlowOpRPCName(t *testing.T) {
	for _, c := range []struct{ name, method, strip, want string }{
		{"screening-v2/Screen", "", "screening-v2", "Screen"},
		{"/screening-v2/Screen", "", "screening-v2", "Screen"},
		{"bank.v1.Screening/Screen", "", "Screening", "Screen"},
		{"bank.v1.Screening/Screen", "", "screening-v2", "bank.v1.Screening/Screen"},
		{"bank.v1.Screening/Screen", "", "bank", "bank.v1.Screening/Screen"},
		{"Screening.Screen", "", "screening-v2", "Screening.Screen"},
		{"POST host-adapter /submit", "", "host-adapter", "POST /submit"},
		{"host-adapter/submit", "POST", "host-adapter", "/submit"},
		{"host-adapter/api/submit", "", "host-adapter", "/api/submit"},
		{"SELECT orders", "", "db", "SELECT orders"},
	} {
		sp := czSpan("a", "", "x", c.name, "client", 0, 1, nil)
		sp.HTTPMethod = c.method
		if got := traceFlowOp(sp, c.strip); got != c.want {
			t.Errorf("%q − %q: %q, beklenen %q", c.name, c.strip, got, c.want)
		}
	}
}
