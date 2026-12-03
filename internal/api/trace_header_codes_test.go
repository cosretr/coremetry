package api

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// v0.10.2525 — trace başlığı çipleri sunucuda; durumlar önyüzün eski
// traceEntryCodes / traceFunctionCodes testlerinden taşındı (aynı beklenti).

func hcSpan(parent string, start int64, kind string, attrs map[string]string) chstore.SpanRow {
	return chstore.SpanRow{ParentSpanID: parent, StartTime: start, Kind: kind, Attributes: attrs}
}

func hc(k, c string) *traceHeaderCode { return &traceHeaderCode{Key: k, Code: c} }

func TestBuildTraceHeaderCodes_Entry(t *testing.T) {
	reqID := "0A0B0C0D0E0F101112131415161718191A1B"
	cases := []struct {
		name    string
		spans   []chstore.SpanRow
		fn, chn *traceHeaderCode
	}{
		{"kök span kazanır; kanal kodu ayrı aranır", []chstore.SpanRow{
			hcSpan("r", 2, "producer", map[string]string{"function_code": "CHILD1", "channel_code": "060201"}),
			hcSpan("", 1, "server", map[string]string{"FUNCTION_CODE": "ROOT1"}),
		}, hc("FUNCTION_CODE", "ROOT1"), hc("channel_code", "060201")},
		{"giriş span'i iç span'den önce", []chstore.SpanRow{
			hcSpan("", 1, "server", nil),
			hcSpan("a", 2, "internal", map[string]string{"function_code": "INNER"}),
			hcSpan("a", 3, "consumer", map[string]string{"function_code": "ENTRY", "channel.code": " 0602 "}),
		}, hc("function_code", "ENTRY"), hc("channel.code", "0602")},
		{"kod biçiminde olmayan değer atlanır; sıradaki kaynak", []chstore.SpanRow{
			hcSpan("", 1, "server", map[string]string{"FUNCTION_CODE": reqID, "function_code": "FNX1001", "channel_code": "kanal a b"}),
			hcSpan("a", 2, "server", map[string]string{"channel_code": "CHX"}),
		}, hc("function_code", "FNX1001"), hc("channel_code", "CHX")},
		{"hiçbiri kod biçiminde değil → çip yok", []chstore.SpanRow{
			hcSpan("", 1, "internal", map[string]string{"FUNCTION_CODE": reqID, "CHANNEL_CODE": "a\tb"}),
		}, nil, nil},
		{"ebeveynsiz span yoksa en erken span kök", []chstore.SpanRow{
			hcSpan("x", 5, "server", map[string]string{"FUNCTION_CODE": "LATE"}),
			hcSpan("x", 1, "internal", map[string]string{"FUNCTION_CODE": "EARLY"}),
		}, hc("FUNCTION_CODE", "EARLY"), nil},
		{"boş girdi", nil, nil, nil},
	}
	for _, c := range cases {
		got := buildTraceHeaderCodes(c.spans)
		if !reflect.DeepEqual(got.Function, c.fn) || !reflect.DeepEqual(got.Channel, c.chn) {
			t.Errorf("%s: function=%+v channel=%+v; want %+v %+v", c.name, got.Function, got.Channel, c.fn, c.chn)
		}
	}
}

func TestBuildTraceHeaderCodes_FunctionCodes(t *testing.T) {
	got := buildTraceHeaderCodes([]chstore.SpanRow{
		{Attributes: map[string]string{"http.method": "POST"}},
		{Attributes: map[string]string{"function_code": " CLM0001 "}},
		{Attributes: map[string]string{"FUNCTION_CODE": "INVLD02"}},
		{Attributes: map[string]string{"function_code": "CLM0001"}},
		{Attributes: map[string]string{"FUNCTION_CODE": "0A0B0C0D0E0F101112131415161718191A1B"}},
		{Attributes: map[string]string{"function_code": ""}},
	}).FunctionCodes
	want := []traceHeaderCode{{"function_code", "CLM0001"}, {"FUNCTION_CODE", "INVLD02"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v want %+v", got, want)
	}
	many := make([]chstore.SpanRow, 9)
	for i := range many {
		many[i] = chstore.SpanRow{Attributes: map[string]string{"FUNCTION_CODE": "F" + string(rune('0'+i))}}
	}
	if n := len(buildTraceHeaderCodes(many).FunctionCodes); n != traceHeaderFunctionCodesMax {
		t.Errorf("tavan: %d", n)
	}
	// Boş liste null değil [] — önyüz .length okur.
	b, _ := json.Marshal(buildTraceHeaderCodes(nil))
	if string(b) != `{"functionCodes":[]}` {
		t.Errorf("json: %s", b)
	}
}

// Gövde: iki span yolu (birincil + tüm replikalar) headerCodes taşır.
func TestTraceDetailPayloadCarriesHeaderCodes(t *testing.T) {
	sp := []chstore.SpanRow{{TraceID: "t1", SpanID: "s1", Kind: "server", StartTime: 1, Attributes: map[string]string{"FUNCTION_CODE": "FNX1001"}}}
	for _, f := range []*fakeTraceDetailDeps{{primary: sp}, {stubOK: true, replicas: sp}} {
		old := traceDetailDepsSeam
		traceDetailDepsSeam = f.deps
		out, _, err := (&Server{}).traceDetailPayload(context.Background(), "t1", time.Time{})
		traceDetailDepsSeam = old
		if err != nil {
			t.Fatal(err)
		}
		hc, ok := out["headerCodes"].(traceHeaderCodes)
		if !ok || hc.Function == nil || hc.Function.Code != "FNX1001" || len(hc.FunctionCodes) != 1 {
			t.Errorf("source=%v headerCodes=%+v", out["source"], out["headerCodes"])
		}
	}
}
