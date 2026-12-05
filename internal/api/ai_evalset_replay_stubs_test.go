package api

// replay dilim 1 — adım 2: konuşma kipinin SIRALI kayıt dikişi. Bir tur
// kayıtlı çağrı listesi (ad + argüman + sonuç) taşıyabilir; replay'de araç
// çağrısı adı ve normalleştirilmiş argümanı eşleşen İLK tüketilmemiş kaydı
// alır, eşleşme yoksa "kayıt yok" sonucu döner ve ayrışma sayılır. Kayıt
// taşımayan tur (mevcut evalset vakaları) ad-anahtarlı sahteyle aynen koşar.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestEvalNormArgs(t *testing.T) {
	cases := []struct {
		name string
		a, b string
		same bool
	}{
		{"anahtar sırası", `{"service":"checkout","range_s":3600}`, `{"range_s":3600, "service":"checkout"}`, true},
		{"mutlak zaman düşer", `{"service":"checkout","from_ms":1,"to_ms":2}`, `{"service":"checkout","from_ms":9,"to_ms":10}`, true},
		{"iç içe zaman düşer", `{"q":{"from":"2026-01-01T00:00:00Z","svc":"a"}}`, `{"q":{"from":"2026-02-01T00:00:00Z","svc":"a"}}`, true},
		{"dize boşluğu", `{"service":" checkout "}`, `{"service":"checkout"}`, true},
		{"farklı servis", `{"service":"checkout"}`, `{"service":"orders"}`, false},
		{"farklı pencere", `{"service":"checkout","range_s":3600}`, `{"service":"checkout","range_s":900}`, false},
		{"boş ve {}", ``, `{}`, true},
		{"bozuk JSON ham karşılaştırılır", `{"service":"chec`, `{"service":"chec`, true},
		{"bozuk ≠ geçerli", `{"service":"chec`, `{"service":"checkout"}`, false},
	}
	for _, c := range cases {
		if got := evalNormArgs(json.RawMessage(c.a)) == evalNormArgs(json.RawMessage(c.b)); got != c.same {
			t.Errorf("%s: %q vs %q → aynı=%v", c.name, evalNormArgs(json.RawMessage(c.a)), evalNormArgs(json.RawMessage(c.b)), got)
		}
	}
}

func TestEvalRecordedSetTakeOrderAndMiss(t *testing.T) {
	set := newEvalRecordedSet([]evalRecordedCall{
		{Name: "get_service_health", Args: json.RawMessage(`{"service":"checkout"}`), Result: `{"n":1}`},
		{Name: "get_service_health", Args: json.RawMessage(`{"service":"checkout"}`), Result: `{"n":2}`},
		{Name: "query_logs", Args: json.RawMessage(`{"service":"checkout"}`), Result: `{"logs":[]}`},
	})
	steps := []struct {
		name, args string
		want       string // "" = kayıt yok
	}{
		{"query_logs", `{"service":"checkout","to_ms":5}`, `{"logs":[]}`}, // sıra dışı ama eşleşen ad+arg
		{"get_service_health", `{"service":"checkout"}`, `{"n":1}`},       // aynı imzanın ilki
		{"get_service_health", `{"service":"orders"}`, ""},                // argüman farklı → ayrışma
		{"get_service_health", `{ "service" : "checkout" }`, `{"n":2}`},   // ikincisi
		{"get_service_health", `{"service":"checkout"}`, ""},              // tükendi → ayrışma
		{"list_services", `{}`, ""},                                       // adı hiç yok
	}
	for i, s := range steps {
		rc, ok := set.take(s.name, json.RawMessage(s.args))
		if ok != (s.want != "") || (ok && rc.Result != s.want) {
			t.Fatalf("adım %d %s: ok=%v sonuç=%q (beklenen %q)", i, s.name, ok, rc.Result, s.want)
		}
	}
	if hit, miss := set.counts(); hit != 3 || miss != 3 {
		t.Fatalf("sayaç hit=%d miss=%d", hit, miss)
	}
	var nilSet *evalRecordedSet
	if _, ok := nilSet.take("x", nil); ok {
		t.Fatal("nil küme eşleşmez")
	}
}

func TestEvalConvStubHandlerReplaysRecording(t *testing.T) {
	turn := &evalConvTurn{Recorded: newEvalRecordedSet([]evalRecordedCall{
		{Name: "get_service_health", Args: json.RawMessage(`{"service":"checkout"}`), Result: `{"rows":[1,2]}`},
		{Name: "query_logs", Args: json.RawMessage(`{}`), Result: "düz metin\n\n[kırpıldı: sonucun ilk 3 karakteri verildi]"},
		{Name: "query_traces", Args: json.RawMessage(`{}`), Err: "timeout: upstream"},
	})}
	ctx := context.Background()
	out, err := evalConvStubHandler(turn, "get_service_health")(ctx, json.RawMessage(`{"service":"checkout","from_ms":1}`))
	if err != nil || string(out.(json.RawMessage)) != `{"rows":[1,2]}` {
		t.Fatalf("JSON kayıt aynen dönmeli: %v %v", out, err)
	}
	out, err = evalConvStubHandler(turn, "query_logs")(ctx, json.RawMessage(`{}`))
	if s, ok := out.(string); err != nil || !ok || !strings.HasPrefix(s, "düz metin") {
		t.Fatalf("JSON olmayan kayıt metin olarak dönmeli: %#v %v", out, err)
	}
	if _, err = evalConvStubHandler(turn, "query_traces")(ctx, json.RawMessage(`{}`)); err == nil || !strings.Contains(err.Error(), "timeout: upstream") {
		t.Fatalf("kayıtlı hata hata olarak dönmeli: %v", err)
	}
	// Kayıt modunda varsayılan döngü-önce sahtesi DEVREYE GİRMEZ: eşleşmeyen
	// çağrı "kayıt yok" sonucunu alır.
	for name := range evalLFDefaultStubs {
		out, err = evalConvStubHandler(turn, name)(ctx, json.RawMessage(`{"service":"zzz"}`))
		if err != nil || string(out.(json.RawMessage)) != evalReplayNoRecording {
			t.Fatalf("%s: kayıt yok sonucu bekleniyordu: %v %v", name, out, err)
		}
		break
	}
	calls := turn.snapshot()
	if len(calls) != 4 || !calls[0].Stub || !calls[1].Stub || !calls[2].Stub || calls[3].Stub {
		t.Fatalf("okuma izi (Stub = kayıt vardı): %+v", calls)
	}
	if hit, miss := turn.Recorded.counts(); hit != 3 || miss != 1 {
		t.Fatalf("hit=%d miss=%d", hit, miss)
	}
}

// Kayıt modunda guided paketi sahteden gelmez; okuma ayrışma olarak izlenir.
func TestEvalGuidedStubBundleReplayDiverges(t *testing.T) {
	turn := &evalConvTurn{Recorded: newEvalRecordedSet(nil), Stubs: map[string]json.RawMessage{"service_health": json.RawMessage(`"x"`)}}
	ctx := withChatEvalMode(context.Background(), &chatEvalMode{Conversation: turn})
	if _, _, err := evalGuidedStubBundle(ctx, func(string, any) {}, guidedRoute{Intent: "service_health", Service: "checkout"}, time.Time{}, time.Time{}); err == nil {
		t.Fatal("kayıt modunda guided paketi sahteden gelmemeli")
	}
	if c := turn.snapshot(); len(c) != 1 || c[0].Stub || c[0].Origin != "guided" {
		t.Fatalf("guided okuma ayrışma olarak izlenmeli: %+v", c)
	}
}

// Fikstür turu: alan yoksa kayıt modu kapalı (eski vakalar aynen), boş liste
// dahil alan varsa açık.
func TestEvalConvRecordedOf(t *testing.T) {
	var absent, empty, full evalConvFixtureTurn
	for raw, dst := range map[string]*evalConvFixtureTurn{
		`{"user":"q","expect":{}}`:                                                       &absent,
		`{"user":"q","recorded":[],"expect":{}}`:                                         &empty,
		`{"user":"q","recorded":[{"name":"a","args":{"x":1},"result":"r"}],"expect":{}}`: &full,
	} {
		if err := json.Unmarshal([]byte(raw), dst); err != nil {
			t.Fatal(err)
		}
	}
	if evalConvRecordedOf(absent) != nil {
		t.Error("alan yokken kayıt modu kapalı olmalı")
	}
	if evalConvRecordedOf(empty) == nil {
		t.Error("boş liste kayıt modudur (her çağrı ayrışır)")
	}
	if rc, ok := evalConvRecordedOf(full).take("a", json.RawMessage(`{"x":1}`)); !ok || rc.Result != "r" {
		t.Errorf("kayıt: %+v %v", rc, ok)
	}
}
