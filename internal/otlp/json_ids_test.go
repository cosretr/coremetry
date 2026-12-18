package otlp

import (
	"encoding/base64"
	"encoding/hex"
	"net/http/httptest"
	"strings"
	"testing"

	logscollpb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	metricscollpb "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	tracecollpb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
)

// OTLP/JSON kimlikleri: şartname trace_id / span_id alanlarını HEX ister
// (protobuf JSON eşlemesinin base64'ü DEĞİL). protojson.Unmarshal bu alanları
// base64 sayıyordu: 32 karakterlik hex trace kimliği 24 bayta çözülüp 48
// karakter olarak saklanıyor, tarayıcı span'leri arka uç span'leriyle aynı
// trace'e hiç bağlanmıyordu (yerel deneme 2026-12-18; tarayıcı SDK'sı her
// sürümde hex yollar).

const (
	jsonTraceHex  = "5b8aa5a2d2c872e8321cf37308d69df2"
	jsonSpanHex   = "051581bf3cb55c13"
	jsonParentHex = "ab1f9d03cf1ea201"
)

func TestOTLPJSONTraceIDsAreHex(t *testing.T) {
	body := `{"resourceSpans":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"web-frontend"}}]},
	  "scopeSpans":[{"scope":{"name":"fetch"},"spans":[{
	    "traceId":"` + jsonTraceHex + `","spanId":"` + jsonSpanHex + `","parentSpanId":"` + jsonParentHex + `",
	    "name":"GET","kind":3,"startTimeUnixNano":"1765432100000000000","endTimeUnixNano":1765432100250000000,
	    "links":[{"traceId":"` + strings.ToUpper(jsonTraceHex) + `","spanId":"` + jsonParentHex + `"}]}]}]}]}`
	r := httptest.NewRequest("POST", "/v1/traces", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	var req tracecollpb.ExportTraceServiceRequest
	if err := readProto(r, &req); err != nil {
		t.Fatalf("readProto: %v", err)
	}
	spans, links := ConvertTraces(&req)
	if len(spans) != 1 {
		t.Fatalf("span sayısı %d", len(spans))
	}
	sp := spans[0]
	if sp.TraceID != jsonTraceHex || sp.SpanID != jsonSpanHex || sp.ParentID != jsonParentHex {
		t.Errorf("kimlikler hex okunmadı: trace=%q span=%q parent=%q", sp.TraceID, sp.SpanID, sp.ParentID)
	}
	if len(links) != 1 || links[0].LinkedTraceID != jsonTraceHex || links[0].LinkedSpanID != jsonParentHex {
		t.Errorf("bağlantı kimlikleri hex okunmadı (büyük harf dahil): %+v", links)
	}
	// 2^53'ü aşan sayı olarak gelen zaman damgası yuvarlanmaz.
	if got := req.ResourceSpans[0].ScopeSpans[0].Spans[0].EndTimeUnixNano; got != 1765432100250000000 {
		t.Errorf("endTimeUnixNano = %d (hassasiyet kaybı)", got)
	}
}

// Eski davranış korunur: kimliği base64 yollayan gönderici (protobuf JSON
// eşlemesi) aynı kimliği verir. Uzunluk ayırır: 16 bayt = 24 base64 / 32 hex.
func TestOTLPJSONBase64IDsStillAccepted(t *testing.T) {
	tb, _ := hex.DecodeString(jsonTraceHex)
	sb, _ := hex.DecodeString(jsonSpanHex)
	body := `{"resource_spans":[{"scope_spans":[{"spans":[{"trace_id":"` + base64.StdEncoding.EncodeToString(tb) +
		`","span_id":"` + base64.StdEncoding.EncodeToString(sb) + `","name":"x"}]}]}]}`
	r := httptest.NewRequest("POST", "/v1/traces", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	var req tracecollpb.ExportTraceServiceRequest
	if err := readProto(r, &req); err != nil {
		t.Fatalf("readProto: %v", err)
	}
	spans, _ := ConvertTraces(&req)
	if len(spans) != 1 || spans[0].TraceID != jsonTraceHex || spans[0].SpanID != jsonSpanHex {
		t.Fatalf("base64 kimlik bozuldu: %+v", spans)
	}
}

// Şartname: alıcı bilmediği alanı yok sayar (yeni SDK alanı batch'i düşürmez).
func TestOTLPJSONUnknownFieldIgnored(t *testing.T) {
	body := `{"resourceSpans":[{"futureField":{"a":1},"scopeSpans":[{"spans":[{"traceId":"` + jsonTraceHex +
		`","spanId":"` + jsonSpanHex + `","name":"x","alsoNew":true}]}]}]}`
	r := httptest.NewRequest("POST", "/v1/traces", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json; charset=utf-8")
	var req tracecollpb.ExportTraceServiceRequest
	if err := readProto(r, &req); err != nil {
		t.Fatalf("bilinmeyen alan gövdeyi düşürdü: %v", err)
	}
	if spans, _ := ConvertTraces(&req); len(spans) != 1 || spans[0].TraceID != jsonTraceHex {
		t.Fatalf("span okunmadı: %+v", spans)
	}
}

func TestOTLPJSONLogAndExemplarIDsAreHex(t *testing.T) {
	logBody := `{"resourceLogs":[{"scopeLogs":[{"logRecords":[{"timeUnixNano":"1765432100000000000","body":{"stringValue":"m"},
	  "traceId":"` + jsonTraceHex + `","spanId":"` + jsonSpanHex + `"}]}]}]}`
	r := httptest.NewRequest("POST", "/v1/logs", strings.NewReader(logBody))
	r.Header.Set("Content-Type", "application/json")
	var lreq logscollpb.ExportLogsServiceRequest
	if err := readProto(r, &lreq); err != nil {
		t.Fatalf("logs: %v", err)
	}
	lr := lreq.ResourceLogs[0].ScopeLogs[0].LogRecords[0]
	if hex.EncodeToString(lr.TraceId) != jsonTraceHex || hex.EncodeToString(lr.SpanId) != jsonSpanHex {
		t.Errorf("log kimlikleri: %x %x", lr.TraceId, lr.SpanId)
	}

	metBody := `{"resourceMetrics":[{"scopeMetrics":[{"metrics":[{"name":"m","sum":{"dataPoints":[{"asDouble":1,
	  "exemplars":[{"asDouble":1,"traceId":"` + jsonTraceHex + `","spanId":"` + jsonSpanHex + `"}]}]}}]}]}]}`
	var mreq metricscollpb.ExportMetricsServiceRequest
	if err := unmarshalOTLPJSON([]byte(metBody), &mreq); err != nil {
		t.Fatalf("metrics: %v", err)
	}
	ex := mreq.ResourceMetrics[0].ScopeMetrics[0].Metrics[0].GetSum().DataPoints[0].Exemplars[0]
	if hex.EncodeToString(ex.TraceId) != jsonTraceHex || hex.EncodeToString(ex.SpanId) != jsonSpanHex {
		t.Errorf("exemplar kimlikleri: %x %x", ex.TraceId, ex.SpanId)
	}
}

// Bozuk JSON eskisi gibi hata verir (400); sessizce boş gövde sayılmaz.
func TestOTLPJSONInvalidBodyStillFails(t *testing.T) {
	var req tracecollpb.ExportTraceServiceRequest
	if err := unmarshalOTLPJSON([]byte(`{"resourceSpans":[`), &req); err == nil {
		t.Fatal("bozuk JSON hata vermedi")
	}
}
