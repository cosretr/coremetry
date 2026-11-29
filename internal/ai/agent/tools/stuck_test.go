package tools

// stuck_test.go — v0.10.2493 (yakınsama audit'i C4) sözleşmesi: yakın kopya
// (aynı araç, farklı argüman, aynı sonuç imzası) ve art arda iki boş sonuç
// modele ipucu doğurur; her neden alışverişte bir kez; boşluk yapısal.

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestIsEmptyToolResult(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want bool
	}{
		{"boş dizi", `[]`, true},
		{"boş nesne", `{}`, true},
		{"null", `null`, true},
		{"boş metin", ``, false},
		{"JSON değil", `bulunamadı`, false},
		{"dolu dizi", `[{"a":1}]`, false},
		{"source empty", `{"source":{"source":"logs","state":"empty","returned":0},"items":[]}`, true},
		{"source ok yetkili", `{"source":{"source":"logs","state":"ok","returned":3},"items":[]}`, false},
		{"source unreachable boş değil", `{"source":{"source":"logs","state":"unreachable"},"items":[]}`, false},
		{"sources hepsi empty", `{"sources":[{"source":"traces","state":"empty"},{"source":"logs","state":"empty"}]}`, true},
		{"sources karışık", `{"sources":[{"source":"traces","state":"empty"},{"source":"logs","state":"ok"}]}`, false},
		{"total 0", `{"total":0,"service":"checkout"}`, true},
		{"count 0", `{"count":0,"rows":[]}`, true},
		{"count 0 ama dolu dizi", `{"count":0,"rows":[1]}`, false},
		{"total 5", `{"total":5,"rows":[]}`, false},
		{"tüm diziler boş + parametre yankısı", `{"traces":[],"service":"checkout","range_s":3600,"limit":20}`, true},
		{"boş dizi ama ölçü var", `{"errors":[],"p99_ms":120}`, false},
		{"boş dizi ama dolu nesne", `{"errors":[],"summary":{"rate":1}}`, false},
		{"dizisiz nesne", `{"service":"checkout","p99_ms":120}`, false},
		{"dizisiz metin nesnesi", `{"service":"checkout"}`, false},
	}
	for _, c := range cases {
		if got := IsEmptyToolResult(c.in); got != c.want {
			t.Errorf("%s: IsEmptyToolResult(%s) = %v, want %v", c.name, c.in, got, c.want)
		}
	}
}

func TestStuckDetector(t *testing.T) {
	type call struct {
		tool, args, out string
		isErr           bool
		want            []string
	}
	cases := []struct {
		name  string
		calls []call
		fired []string
	}{
		{"ilerleyen çağrılar ipucu yok", []call{
			{"search_logs", `{"q":"a"}`, `{"items":[1]}`, false, nil},
			{"search_logs", `{"q":"b"}`, `{"items":[2]}`, false, nil},
			{"get_service", `{"s":"x"}`, `{"p99_ms":3}`, false, nil},
		}, nil},
		{"aynı araç farklı argüman birebir aynı çıktı", []call{
			{"search_logs", `{"q":"a"}`, `{"items":[1]}`, false, nil},
			{"search_logs", `{"q":"b"}`, `{"items":[1]}`, false, []string{StuckSameResult}},
		}, []string{StuckSameResult}},
		{"farklı araç aynı çıktı yakın kopya değil", []call{
			{"search_logs", `{"q":"a"}`, `{"items":[1]}`, false, nil},
			{"search_traces", `{"q":"a"}`, `{"items":[1]}`, false, nil},
		}, nil},
		{"art arda iki boş (farklı araç)", []call{
			{"search_logs", `{"q":"a"}`, `{"items":[]}`, false, nil},
			{"search_traces", `{"q":"a"}`, `{"total":0}`, false, []string{StuckEmptyStreak}},
		}, []string{StuckEmptyStreak}},
		{"aynı araç iki boş: iki neden birlikte", []call{
			{"search_logs", `{"q":"a"}`, `[]`, false, nil},
			{"search_logs", `{"q":"b"}`, `{"items":[]}`, false, []string{StuckSameResult, StuckEmptyStreak}},
		}, []string{StuckSameResult, StuckEmptyStreak}},
		{"araya dolu sonuç girerse seri kesilir", []call{
			{"a", `{}`, `[]`, false, nil},
			{"b", `{}`, `{"x":[1]}`, false, nil},
			{"c", `{}`, `[]`, false, nil},
		}, nil},
		{"hata boş sayılmaz, seriyi keser", []call{
			{"a", `{}`, `[]`, false, nil},
			{"b", `{}`, `{"error":"timeout"}`, true, nil},
			{"c", `{}`, `[]`, false, nil},
		}, nil},
		{"neden başına bir kez", []call{
			{"a", `{"i":1}`, `[]`, false, nil},
			{"b", `{"i":1}`, `[]`, false, []string{StuckEmptyStreak}},
			{"c", `{"i":1}`, `[]`, false, nil},
			{"a", `{"i":2}`, `[]`, false, []string{StuckSameResult}},
			{"a", `{"i":3}`, `[]`, false, nil},
		}, []string{StuckEmptyStreak, StuckSameResult}},
	}
	for _, c := range cases {
		d := NewStuckDetector()
		for i, k := range c.calls {
			got := d.Observe(k.tool, json.RawMessage(k.args), k.out, k.isErr)
			if !reflect.DeepEqual(got, k.want) {
				t.Errorf("%s: çağrı %d Observe = %v, want %v", c.name, i, got, k.want)
			}
		}
		if got := d.Fired(); !reflect.DeepEqual(got, c.fired) {
			t.Errorf("%s: Fired = %v, want %v", c.name, got, c.fired)
		}
	}
}

func TestStuckDetectorNilIsOff(t *testing.T) {
	var d *StuckDetector
	if got := d.Observe("a", nil, `[]`, false); got != nil {
		t.Fatalf("nil detector Observe = %v", got)
	}
	if d.Fired() != nil {
		t.Fatal("nil detector Fired != nil")
	}
}

func TestAppendStuckHint(t *testing.T) {
	h := "ipucu"
	cases := []struct{ in, want string }{
		{`{"a":1}`, `{"stuck_hint":"ipucu","a":1}`},
		{`{}`, `{"stuck_hint":"ipucu"}`},
		{`[]`, `{"stuck_hint":"ipucu","result":[]}`},
		{`düz metin`, "düz metin\n\nstuck_hint: ipucu"},
	}
	for _, c := range cases {
		got := AppendStuckHint(c.in, h)
		if got != c.want {
			t.Errorf("AppendStuckHint(%q) = %q, want %q", c.in, got, c.want)
		}
		if strings.HasPrefix(c.in, "{") || strings.HasPrefix(c.in, "[") {
			if !json.Valid([]byte(got)) {
				t.Errorf("AppendStuckHint(%q) geçersiz JSON: %s", c.in, got)
			}
		}
	}
	if got := AppendStuckHint(`{"a":1}`, ""); got != `{"a":1}` {
		t.Errorf("boş ipucu içeriği değiştirdi: %s", got)
	}
}

func TestStuckHintText(t *testing.T) {
	if StuckHintText(nil) != "" {
		t.Fatal("boş nedenler boş metin değil")
	}
	both := StuckHintText([]string{StuckSameResult, StuckEmptyStreak})
	if !strings.Contains(both, StuckSameResultHint) || !strings.Contains(both, StuckEmptyStreakHint) {
		t.Fatalf("iki neden metni eksik: %s", both)
	}
}

// Sahte araçla uçtan uca: Executor yürütür, dedektör sonucu görür (döngünün
// yaptığı sıra). Birebir tekrar yürütülmez → dedektöre hiç gelmez.
func TestStuckDetectorWithFakeTool(t *testing.T) {
	fake := func(_ context.Context, _ json.RawMessage) (any, error) {
		return map[string]any{"traces": []any{}, "range_s": 3600}, nil
	}
	x := NewExecutor(map[string]Handler{"search_traces": fake}, nil, Hooks{})
	d := NewStuckDetector()
	var hints []string
	for _, a := range []string{`{"service":"a"}`, `{"service":"a"}`, `{"service":"b"}`} {
		oc := x.Call(context.Background(), "search_traces", json.RawMessage(a))
		if !oc.Executed {
			continue
		}
		hints = append(hints, d.Observe("search_traces", json.RawMessage(a), oc.Content, oc.IsError)...)
	}
	want := []string{StuckSameResult, StuckEmptyStreak}
	if !reflect.DeepEqual(hints, want) {
		t.Fatalf("hints = %v, want %v", hints, want)
	}
}
