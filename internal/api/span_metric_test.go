package api

// span_metric_test.go — FAZ 1 (sorgu güvenilirliği) zarf + ayar sözleşmesi.

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestValidateSpanMetricTopN(t *testing.T) {
	for _, c := range []struct {
		in chstore.SpanMetricTopNSettings
		ok bool
	}{
		{chstore.SpanMetricTopNSettings{Exact: true, MinCalls: 20}, true},
		{chstore.SpanMetricTopNSettings{Exact: false, MinCalls: 0}, true},
		{chstore.SpanMetricTopNSettings{Exact: true, MinCalls: chstore.TopNMinCallsMax}, true},
		{chstore.SpanMetricTopNSettings{Exact: true, MinCalls: -1}, false},
		{chstore.SpanMetricTopNSettings{Exact: true, MinCalls: chstore.TopNMinCallsMax + 1}, false},
	} {
		if err := validateSpanMetricTopN(c.in); (err == nil) != c.ok {
			t.Errorf("validate(%+v) err=%v, ok beklenen %v", c.in, err, c.ok)
		}
	}
}

// Ayar kapalıyken zarf bugünküyle bayt bayt aynı (yeni alan yok); açıkken
// Diğer, eşik altı sayısı ve neden alanları gelir.
func TestSpanMetricResponseEnvelope(t *testing.T) {
	legacy := spanMetricResponse{Series: []chstore.SpanMetricSeries{}, TotalSeries: 60001}
	legacy.topNExactFields = topNExactEnvelope(chstore.SpanMetricTopN{Total: 60001})
	b, _ := json.Marshal(legacy)
	if string(b) != `{"series":[],"totalSeries":60001}` {
		t.Errorf("ayar kapalı zarf değişmemeli: %s", b)
	}
	exact := spanMetricResponse{Series: []chstore.SpanMetricSeries{}}
	exact.topNExactFields = topNExactEnvelope(chstore.SpanMetricTopN{
		Exact: true, RankBy: "p95", Others: []chstore.SpanMetricPoint{{Time: 1, Value: 50}},
		OthersGroups: 3, BelowMinCalls: 1, MinCalls: 20,
	})
	b, _ = json.Marshal(exact)
	for _, w := range []string{`"exact":true`, `"rankBy":"p95"`, `"others":[{"time":1,"value":50}]`,
		`"othersGroups":3`, `"belowMinCalls":1`, `"minCalls":20`} {
		if !strings.Contains(string(b), w) {
			t.Errorf("zarf %s taşımalı: %s", w, b)
		}
	}
	reason := topNExactEnvelope(chstore.SpanMetricTopN{Exact: true, OthersGroups: 2, OthersReason: "percentile_no_rows"})
	if reason.OthersReason != "percentile_no_rows" || reason.Others != nil {
		t.Errorf("Diğer boşsa neden yazılır, değer uydurulmaz: %+v", reason)
	}
}

// F2 — PUT gövdesinde eksik alan kayıtlı değeri KORUR (birleştirme); eşik
// sessizce 0'a (eşik kapalı) inmez.
func TestDecodeSpanMetricTopNPutMerges(t *testing.T) {
	cur := chstore.SpanMetricTopNSettings{Exact: true, MinCalls: 35}
	for _, c := range []struct {
		body string
		want chstore.SpanMetricTopNSettings
	}{
		{`{"exact":false}`, chstore.SpanMetricTopNSettings{Exact: false, MinCalls: 35}},
		{`{"minCalls":5}`, chstore.SpanMetricTopNSettings{Exact: true, MinCalls: 5}},
		{`{"minCalls":0}`, chstore.SpanMetricTopNSettings{Exact: true, MinCalls: 0}},
		{`{}`, cur},
		{`{"exact":true,"minCalls":20}`, chstore.SpanMetricTopNSettings{Exact: true, MinCalls: 20}},
	} {
		got, err := decodeSpanMetricTopNPut(cur, strings.NewReader(c.body))
		if err != nil || got != c.want {
			t.Errorf("PUT %s üstüne %+v: %+v err=%v, beklenen %+v", c.body, cur, got, err, c.want)
		}
	}
	if _, err := decodeSpanMetricTopNPut(cur, strings.NewReader(`{"minCalls":`)); err == nil {
		t.Error("bozuk JSON reddedilmeli")
	}
}

func TestSpanMetricTopParam(t *testing.T) {
	for in, want := range map[string]int{"": 50, "8": 8, "1": 1, "50": 50, "51": 50, "0": 50, "-3": 50, "x": 50} {
		if got := spanMetricTopParam(in); got != want {
			t.Errorf("spanMetricTopParam(%q) = %d, want %d", in, got, want)
		}
	}
}

// F3 — anahtar kapalıyken ?top YOK SAYILIR: dashboard paneli top=8 gönderse
// de eski yol (50 + tail) bayt bayt aynı kalır; açıkken ?top uygulanır.
func TestSpanMetricTopForIgnoresTopWhenOff(t *testing.T) {
	off := chstore.SpanMetricTopNSettings{Exact: false, MinCalls: 20}
	on := chstore.SpanMetricTopNSettings{Exact: true, MinCalls: 20}
	for _, v := range []string{"", "8", "1", "50", "x"} {
		if got := spanMetricTopFor(off, v); got != chstore.SpanMetricTopNDefault {
			t.Errorf("kapalıyken top=%q yok sayılmalı: %d, beklenen %d", v, got, chstore.SpanMetricTopNDefault)
		}
		if got, want := spanMetricTopFor(on, v), spanMetricTopParam(v); got != want {
			t.Errorf("açıkken top=%q uygulanmalı: %d, beklenen %d", v, got, want)
		}
	}
}

func TestSpanMetricBatchEnvelopeAndKey(t *testing.T) {
	plain := spanMetricBatchEnvelope(chstore.SpanMetricBatchResult{Series: map[string][]chstore.SpanMetricSeries{}, Step: 30})
	if len(plain) != 2 {
		t.Errorf("kesme yoksa zarf eski {series, stepSeconds}: %v", plain)
	}
	cut := spanMetricBatchEnvelope(chstore.SpanMetricBatchResult{
		Series: map[string][]chstore.SpanMetricSeries{}, Step: 30, Truncated: true, TotalSeries: 60001,
		Others: map[string][]chstore.SpanMetricPoint{"n": {{Time: 1, Value: 9}}}, RankBy: "count",
	})
	if cut["truncated"] != true || cut["totalSeries"] != 60001 || cut["rankBy"] != "count" || cut["others"] == nil {
		t.Errorf("kesme zarfı: %v", cut)
	}
	if spanMetricBatchTopNKeyTag(chstore.SpanMetricTopNSettings{Exact: false}) != "" {
		t.Error("ayar kapalıyken batch anahtarı eskiyle aynı")
	}
	if spanMetricBatchTopNKeyTag(chstore.SpanMetricTopNSettings{Exact: true}) == "" {
		t.Error("ayar açıkken batch anahtarı ayrışmalı")
	}
}
