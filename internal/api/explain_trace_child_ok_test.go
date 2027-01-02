package api

import (
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/logstore"
	"github.com/cilcenk/coremetry/internal/tracechain"
)

// explain_trace_child_ok_test.go — v0.10.2519 (operatör-bildirimli, prod'un
// ilk gerçek model cevapları). Şekil: mobil BFF POST …/updateTransfer/execute
// isteğine 1.92 s sonra HTTP 422 döner; tek yavaş çocuğu çekirdek servise
// giden CLIENT çağrısı HTTP 200 ile 1.82 s'de döner ama yanıt bir hata kodu
// taşır (BFF'nin ERROR logu ve Oracle hata satırı). Hatalı çocuk span yok.
// Yalnız uydurma adlar ve kodlar.

const (
	coPath    = "/mobile/v2/transfer/updateTransfer/execute"
	coCoreURL = "https://core-host.example.net/CORE/rest/transfer/updateTransferExecute"
	coBody    = `{ "@timestamp" : "2026-11-30T09:11:21.100+03:00", "@version":"1", "message":"Error Code: TRX-2207 – Error Message: posting engine rejected the transfer update", "logger_name":"com.example.TransferClient", "level":"ERROR" }`
)

// coSpans — BFF SERVER (422, durum ayarsız) → CLIENT (200, 1.82 s).
func coSpans() []chstore.SpanRow {
	root := czSpan("r1", "", "transfer-bff", "POST "+coPath, "server", 0, 1920, nil)
	root.HTTPMethod, root.HTTPRoute, root.HTTPStatus = "POST", coPath, 422
	root.ResourceAttributes = map[string]string{"deployment.environment": "prod"}
	cli := czSpan("r2", "r1", "transfer-bff", "POST", "client", 50, 1820, map[string]string{
		"url.full": coCoreURL, "server.address": "core-host.example.net", "http.request.method": "POST", "http.response.status_code": "200",
	})
	return []chstore.SpanRow{root, cli}
}

func coOracle() []chstore.OracleErrorRow {
	return []chstore.OracleErrorRow{{TraceID: "t1", Time: time.Unix(0, czT0+1800e6), ChannelCode: "0417",
		OperationCode: "TRANSFER_UPDATE_EXECUTE", ErrorCode: "TRX-2207", Body: "posting engine rejected the transfer update"}}
}

func coLogs() []*logstore.LogRecord {
	return []*logstore.LogRecord{{TraceID: "t1", SpanID: "r1", Timestamp: czT0 + 1880e6, Severity: 17, SeverityText: "ERROR",
		ServiceName: "transfer-bff", Body: coBody, Attributes: map[string]string{"function_code": "FN7310"}}}
}

// 1 — kanal / fonksiyon kodunun yedek kaynakları.
func TestTraceIdentityCodeFallbacks(t *testing.T) {
	spans := coSpans()
	id := buildTraceIdentity(traceIdentitySrc{Spans: spans, Chain: tracechain.Of(spans), MainOp: "TRANSFER_UPDATE_EXECUTE",
		Oracle: coOracle(), Logs: coLogs()})
	if strings.Join(id.Channels, ",") != "0417" || id.ChannelSrc != traceCodeSrcOracle {
		t.Fatalf("kanal Oracle satırından: %v %q", id.Channels, id.ChannelSrc)
	}
	if strings.Join(id.Functions, ",") != "FN7310" || id.FunctionSrc != traceCodeSrcLog {
		t.Fatalf("fonksiyon log attribute'undan: %v %q", id.Functions, id.FunctionSrc)
	}
	b := id.Block()
	for _, want := range []string{"- Fonksiyon kodu: FN7310\n", "- Kanal kodu: 0417\n", "- Hata kodu: TRX-2207 · posting engine rejected the transfer update\n"} {
		if !strings.Contains(b, want) {
			t.Errorf("blok %q taşımalı:\n%s", want, b)
		}
	}

	root := chstore.SpanRow{TraceID: "t1", SpanID: "x1", Attributes: map[string]string{"CHANNEL_CODE": "MOB"}}
	ordered := []chstore.SpanRow{root}
	cases := []struct {
		name    string
		root    chstore.SpanRow
		col     string
		rows    []chstore.OracleErrorRow
		logs    []*logstore.LogRecord
		want    string
		wantSrc string
	}{
		{"span önce (Oracle ve log yok sayılır)", root, chstore.BusinessChannelCol,
			[]chstore.OracleErrorRow{{TraceID: "t1", ChannelCode: "ORA"}}, []*logstore.LogRecord{{TraceID: "t1", Attributes: map[string]string{"channel_code": "LOG"}}},
			"MOB", traceCodeSrcSpan},
		{"Oracle: en sık önce, en çok 3", chstore.SpanRow{TraceID: "t1"}, chstore.BusinessChannelCol,
			[]chstore.OracleErrorRow{
				{TraceID: "t1", ChannelCode: "C1", Time: time.Unix(0, 1)}, {TraceID: "t1", ChannelCode: "C2", Time: time.Unix(0, 2)},
				{TraceID: "t1", ChannelCode: "C2", Time: time.Unix(0, 3)}, {TraceID: "t1", ChannelCode: "C3", Time: time.Unix(0, 4)},
				{TraceID: "t1", ChannelCode: "C4", Time: time.Unix(0, 5)}, {TraceID: "other", ChannelCode: "XX", Time: time.Unix(0, 0)},
			}, nil, "C2,C1,C3", traceCodeSrcOracle},
		{"Oracle fonksiyon kodu satır attribute'unda", chstore.SpanRow{TraceID: "t1"}, chstore.BusinessFunctionCol,
			[]chstore.OracleErrorRow{{TraceID: "t1", AttrKeys: []string{"function.code"}, AttrValues: []string{"FN1"}}}, nil, "FN1", traceCodeSrcOracle},
		{"log: terfi yazımı ve noktalı yazım; çıplak channel yok, başka trace yok", chstore.SpanRow{TraceID: "t1"}, chstore.BusinessChannelCol, nil,
			[]*logstore.LogRecord{
				{TraceID: "t1", Timestamp: 1, Attributes: map[string]string{"channel.code": "L1"}},
				{TraceID: "t1", Timestamp: 2, Attributes: map[string]string{"CHANNEL_CODE": "L2"}},
				{TraceID: "t1", Timestamp: 3, Attributes: map[string]string{"channel_code": "L2"}},
				{TraceID: "t1", Timestamp: 4, Attributes: map[string]string{"channel": "BARE"}},
				{TraceID: "t2", Timestamp: 0, Attributes: map[string]string{"channel_code": "OTHER"}},
			}, "L2,L1", traceCodeSrcLog},
		{"hiçbiri", chstore.SpanRow{TraceID: "t1"}, chstore.BusinessFunctionCol, nil, nil, "", ""},
	}
	for _, c := range cases {
		o := ordered
		if c.root.SpanID == "" {
			o = []chstore.SpanRow{c.root}
		}
		got, src := traceIdentityCodesFrom(c.root, o, nil, c.col, c.rows, c.logs)
		if strings.Join(got, ",") != c.want || src != c.wantSrc {
			t.Errorf("%s: %v %q, beklenen %q %q", c.name, got, src, c.want, c.wantSrc)
		}
	}
}

// 2 — satır metni: çağrılan bir kez, metot + tam yol, kesim yalnız ≥160'ta ve ortadan.
func TestTraceFlowRowText(t *testing.T) {
	spans := coSpans()
	rows, slow, _ := buildTraceFlow(spans, tracechain.Of(spans), traceCriticalPathOf(spans))
	if len(rows) != 2 {
		t.Fatalf("%+v", rows)
	}
	if r := rows[0]; r.From != "" || r.To != "transfer-bff" || r.Op != "POST "+coPath || r.Result != "HTTP 422" {
		t.Fatalf("giriş satırı %+v", r)
	}
	if r := rows[1]; r.From != "transfer-bff" || r.To != "core-host.example.net" || r.Op != "POST /CORE/rest/transfer/updateTransferExecute" || r.Result != "HTTP 200" {
		t.Fatalf("CLIENT satırı %+v", r)
	}
	for _, r := range rows {
		if strings.Contains(r.Op, "…") || strings.Contains(r.Op, "→") || strings.Contains(r.Op, "core-host") {
			t.Errorf("satır metni %q", r.Op)
		}
	}
	if slow == nil || slow.To != "core-host.example.net" || slow.Op != rows[1].Op {
		t.Fatalf("en yavaş adım %+v", slow)
	}
	// çağrılan servis çözülmüşse (birleşik CLIENT→SERVER) servis adı; yol çağrılandan.
	srv := czSpan("r3", "r2", "core-api", "POST /CORE/rest/x", "server", 60, 1800, map[string]string{"url.path": "/CORE/rest/transfer/updateTransferExecute"})
	srv.HTTPMethod, srv.HTTPStatus = "POST", 200
	merged := append(coSpans(), srv)
	rows, _, _ = buildTraceFlow(merged, tracechain.Of(merged), traceCriticalPathOf(merged))
	if r := rows[len(rows)-1]; r.To != "core-api" || r.Op != "POST /CORE/rest/transfer/updateTransferExecute" {
		t.Fatalf("birleşik satır %+v", r)
	}
	// uzun yol: ≥160 rune'da ortadan kesilir, son kısım kalır.
	long := "/a" + strings.Repeat("/segment", 30) + "/finalStep"
	if got := traceFlowMid("POST "+long, traceFlowOpRunes); len([]rune(got)) != traceFlowOpRunes || !strings.HasSuffix(got, "/finalStep") || !strings.HasPrefix(got, "POST /a") || !strings.Contains(got, "…") {
		t.Fatalf("orta kesim %q", got)
	}
	if got := traceFlowMid("POST /x", traceFlowOpRunes); got != "POST /x" {
		t.Fatal(got)
	}
	// host adı span adından soyulur (yol yoksa).
	if got := traceFlowOp(chstore.SpanRow{Name: "GET cache-host.example.net"}, "cache-host.example.net"); got != "GET" {
		t.Fatalf("ad soyma %q", got)
	}
}

// 3 — hatalı çocuk yokken kaynak işareti, alt çağrı notu ve kanıt satırı.
func TestTraceFlowOriginWithoutFailedChild(t *testing.T) {
	spans := coSpans()
	rows, _, _ := buildTraceFlow(spans, tracechain.Of(spans), traceCriticalPathOf(spans))
	if !rows[0].ErrOrigin || !rows[0].Failed || rows[0].OkUnderFail {
		t.Fatalf("kök kaynak olmalı: %+v", rows[0])
	}
	if rows[1].ErrOrigin || !rows[1].OkUnderFail || rows[1].Failed {
		t.Fatalf("alt çağrı notu: %+v", rows[1])
	}
	want := "ALT ÇAĞRI BAŞARILI, ÜST İSTEK HATALI: core-host.example.net POST /CORE/rest/transfer/updateTransferExecute HTTP 200 · transfer-bff POST " + coPath + " HTTP 422\n\n"
	if got := traceOkUnderFailLine(rows); got != want {
		t.Fatalf("kanıt satırı\n%q\n%q", got, want)
	}
	// kanıt montajı: satır zincir bloğunun altında, kritik yoldan önce.
	p := traceEvidenceParts{Identity: "ID\n\n", ChainBlock: "CH\n\n", OkUnderFail: want, CritHead: "CRIT\n\n"}
	if u := traceEvidenceUser(p, 0, "[]", ""); !strings.HasPrefix(u, "ID\n\nCH\n\n"+want+"CRIT\n\n") {
		t.Fatalf("montaj %q", u[:80])
	}
	// hatalı çocuk varsa bugünkü davranış: zincir kaynağı, not yok.
	bad := coSpans()
	bad[1] = czFail(bad[1], 503, "")
	rows, _, _ = buildTraceFlow(bad, tracechain.Of(bad), traceCriticalPathOf(bad))
	if !rows[len(rows)-1].ErrOrigin || rows[0].ErrOrigin || traceOkUnderFailLine(rows) != "" {
		t.Fatalf("hatalı çocuk: %+v", rows)
	}
	// istek başarılıysa işaret yok.
	ok := coSpans()
	ok[0].HTTPStatus = 200
	rows, _, _ = buildTraceFlow(ok, tracechain.Of(ok), traceCriticalPathOf(ok))
	for _, r := range rows {
		if r.ErrOrigin || r.OkUnderFail {
			t.Fatalf("başarılı istek: %+v", rows)
		}
	}
	// baskın değil (çocuk kökün yarısından kısa): kaynak var, not yok.
	short := coSpans()
	short[1].EndTime = short[1].StartTime + 300e6
	rows, _, _ = buildTraceFlow(short, tracechain.Of(short), traceCriticalPathOf(short))
	if !rows[0].ErrOrigin || traceOkUnderFailLine(rows) != "" {
		t.Fatalf("baskın olmayan çocuk: %+v", rows)
	}
}

// 4 — JSON gövde → mesaj alanı (kart satırı ve LOGLAR); JSON olmayan aynen.
func TestTraceLogJSONBodyMessage(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{coBody, "Error Code: TRX-2207 – Error Message: posting engine rejected the transfer update"},
		{`{"msg":"short msg","level":"warn"}`, "short msg"},
		{`{"log":"from log field"}`, "from log field"},
		{`{"error.message":"flat error"}`, "flat error"},
		{`{"error":{"message":"nested error","type":"X"}}`, "nested error"},
		{`{"a":1,"b":"no message"}`, `{"a":1,"b":"no message"}`},
		{"plain text body", "plain text body"},
		{`{broken json`, `{broken json`},
	} {
		if got := logBodyMessage(c.in); got != c.want {
			t.Errorf("%q → %q, beklenen %q", c.in, got, c.want)
		}
	}
	lim := traceLogLimits{Entries: 30, BodyBytes: 600, StackFirst: 1500, StackRest: 900, Budget: 24000, IDs: true}
	logs := append(coLogs(), &logstore.LogRecord{Timestamp: czT0, Severity: 9, SeverityText: "INFO", ServiceName: "transfer-bff", Body: "transfer request received"})
	sel := selectTraceLogs(logs, nil, lim, "H")
	if !strings.Contains(sel.Block, "| Error Code: TRX-2207 – Error Message: posting engine rejected the transfer update") ||
		strings.Contains(sel.Block, "@timestamp") || strings.Contains(sel.Block, "@version") {
		t.Fatalf("LOGLAR mesajı taşımalı:\n%s", sel.Block)
	}
	idx := traceEvLogIndex(sel.Refs)
	if idx[0].Key != "Error Code: TRX-2207 – Error Message: posting engine rejected the transfer update" {
		t.Fatalf("kart satırı %q", idx[0].Key)
	}
	if idx[1].Key != "transfer request received" {
		t.Fatalf("düz gövde değişmemeli: %q", idx[1].Key)
	}
}

// v0.10.2522 — operatör-bildirimli (prod): "Fonksiyon" satırında 32 karaktere
// kırpılmış bir istek kimliği çıktı. Kod biçiminde olmayan değer kod sayılmaz,
// kırpılıp basılmaz; sıradaki kaynağa bakılır.
func TestTraceIdentityRejectsNonCodeValues(t *testing.T) {
	long := "060203C573004929155120261129024412345678" // kimlik, kod değil
	if traceBizCode(long) != "" || traceBizCode("FN 1024") != "" || traceBizCode("  FN1024 ") != "FN1024" || traceBizCode("060203") != "060203" {
		t.Fatalf("biçim kuralı: %q %q %q %q", traceBizCode(long), traceBizCode("FN 1024"), traceBizCode("  FN1024 "), traceBizCode("060203"))
	}
	// Kök span kod alanında kimlik taşıyor; gerçek kod log attribute'unda.
	root := chstore.SpanRow{TraceID: "t1", SpanID: "x1", Attributes: map[string]string{"FUNCTION_CODE": long, "CHANNEL_CODE": "060203"}}
	logs := []*logstore.LogRecord{{TraceID: "t1", Attributes: map[string]string{"function_code": "FN1024"}}}
	got, src := traceIdentityCodesFrom(root, []chstore.SpanRow{root}, nil, chstore.BusinessFunctionCol, nil, logs)
	if strings.Join(got, ",") != "FN1024" || src != traceCodeSrcLog {
		t.Errorf("kimlik atlanmalı, kod log'dan gelmeli: %v %q", got, src)
	}
	// Hiçbir kaynakta kod biçiminde değer yoksa satır hiç çıkmaz (kırpılmış kimlik değil).
	got, src = traceIdentityCodesFrom(root, []chstore.SpanRow{root}, nil, chstore.BusinessFunctionCol,
		[]chstore.OracleErrorRow{{TraceID: "t1", AttrKeys: []string{"function_code"}, AttrValues: []string{long}}}, nil)
	if len(got) != 0 || src != "" {
		t.Errorf("kod yokken boş dönmeli: %v %q", got, src)
	}
	// Kanal kodu aynı kökten sağlam okunur.
	if ch, _ := traceIdentityCodesFrom(root, []chstore.SpanRow{root}, nil, chstore.BusinessChannelCol, nil, nil); strings.Join(ch, ",") != "060203" {
		t.Errorf("kanal: %v", ch)
	}
	id := buildTraceIdentity(traceIdentitySrc{Spans: []chstore.SpanRow{root}, Chain: tracechain.Of([]chstore.SpanRow{root}), MainOp: "Unregister"})
	if b := id.Block(); strings.Contains(b, "Fonksiyon kodu") || strings.Contains(b, "…") || !strings.Contains(b, "- Kanal kodu: 060203\n") {
		t.Errorf("blok:\n%s", b)
	}
}
