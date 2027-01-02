package api

import (
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/tracechain"
)

// Modelsiz özet ile "Ne oldu" çizgisi aynı ekranda iki ayrı kaynak gösteriyordu.
func TestTraceFallbackNamesTheSourceShownInFlow(t *testing.T) {
	hop := func(svc string) tracechain.Hop { return tracechain.Hop{Span: chstore.SpanRow{ServiceName: svc}} }
	c := tracechain.Chain{OK: true, Origin: hop("web-bff"), Hops: []tracechain.Hop{hop("web-bff"), hop("mobile-app")}}
	text := "Hata kaynağı: web-bff · POST /submit — 503. Hata mobile-app · POST /x isteğine yansıdı."
	flow := []traceEvFlow{{To: "api-gateway", Result: "HTTP 503"}, {From: "web-bff", To: "core-api", Op: "POST /submit", Result: "HTTP 503", ErrOrigin: true}}
	if got, want := traceFallbackAtSource(text, c, flow), "Hata kaynağı: core-api · POST /submit — HTTP 503. Hata mobile-app · POST /x isteğine yansıdı."; got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
	for name, f := range map[string][]traceEvFlow{"çizgi yok": nil, "kendi iç adımı": {{From: "web-bff", Op: "run", ErrOrigin: true}}} {
		if got := traceFallbackAtSource(text, c, f); got != text {
			t.Errorf("%s: %q", name, got)
		}
	}
}
