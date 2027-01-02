package api

import (
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/tracechain"
)

// Modelsiz özet ile "Ne oldu" çizgisi aynı ekranda iki ayrı kaynak gösteriyordu.
func TestTraceFallbackNamesTheSourceShownInFlow(t *testing.T) {
	hop := func(svc string) tracechain.Hop { return tracechain.Hop{Span: chstore.SpanRow{ServiceName: svc}} }
	c := tracechain.Chain{OK: true, Origin: hop("web-bff"), Hops: []tracechain.Hop{hop("web-bff"), hop("mobile-app")}}
	text := "Hata kaynağı: web-bff · POST /submit — 503. Hata mobile-app · POST /x isteğine yansıdı."
	flow := []traceEvFlow{{To: "api-gateway", Result: "HTTP 503", Failed: true}, {From: "web-bff", To: "core-api", Op: "POST /submit", Result: "HTTP 503", ErrOrigin: true}}
	if got, want := traceFallbackAtSource(text, c, flow), "Hata kaynağı: core-api · POST /submit — HTTP 503. Hata mobile-app · POST /x isteğine yansıdı."; got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
	for name, f := range map[string][]traceEvFlow{"çizgi yok": nil, "kendi iç adımı": {{From: "web-bff", Op: "run", ErrOrigin: true, Failed: true}}} {
		if got := traceFallbackAtSource(text, c, f); got != text {
			t.Errorf("%s: %q", name, got)
		}
	}
	ok := []traceEvFlow{{To: "api-gateway", Result: "HTTP 200"}, {From: "web-bff", To: "core-api", Op: "Check", Result: "hata", ErrOrigin: true}}
	if got, want := traceFallbackAtSource(text, c, ok), "Hata kaynağı: core-api · Check — hata. İstek yine de başarılı bitti (HTTP 200)."; got != want {
		t.Errorf("başarılı istek: got %q\nwant %q", got, want)
	}
}

func TestTraceWideErrorLineIsRead(t *testing.T) {
	line := strings.TrimPrefix(tracePrevalenceLine(&traceEvPrevalence{Kind: tracePrevError, Service: "a", Op: "POST b", Errors: 84, Calls: 836, Wide: true, EndsAtTrace: true}), "\n\n")
	if got := finishTraceChainAnswer(line, "Bağımlılık hatası\nKARAR: a. Hata tekil.\nSonraki adım:\n- x"); !strings.Contains(got, "Hata yaygın: son bir saatte 84 hatalı çağrı / 836 çağrı.") {
		t.Errorf("%q", got)
	}
}

// Kutuda "mobile · 503" yerine çağrılanın kendi mesajı.
func TestTraceIdentityTakesCalleeMessage(t *testing.T) {
	flow := []traceEvFlow{{From: "web-bff", To: "core-api", ErrOrigin: true}}
	sp := func(svc, msg string) chstore.SpanRow {
		return chstore.SpanRow{ServiceName: svc, StatusCode: "error", StatusMessage: msg}
	}
	for _, c := range []struct {
		name, had string
		spans     []chstore.SpanRow
		want      string
	}{
		{"çıplak kod", "503", []chstore.SpanRow{sp("web-bff", "503"), sp("core-api", "mainframe link down")}, "mainframe link down"},
		{"mesaj var", "timeout", []chstore.SpanRow{sp("core-api", "x")}, "timeout"},
		{"çelişen iki mesaj", "503", []chstore.SpanRow{sp("core-api", "a"), sp("core-api", "b")}, "503"},
		{"çağrılan sessiz", "503", []chstore.SpanRow{sp("web-bff", "x")}, "503"},
	} {
		id := &traceIdentity{ErrorMsg: c.had}
		traceIdentityCalleeMsg(id, flow, c.spans)
		if id.ErrorMsg != c.want {
			t.Errorf("%s: %q", c.name, id.ErrorMsg)
		}
	}
}
