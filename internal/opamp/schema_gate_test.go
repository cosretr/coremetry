// OpAMP dilim 1a — şema kapısı (docs/agent/opamp-server-design.md K5):
// küme kipinde boot DDL'i ertelendiğinde OpAMP tabloları birkaç dakika yok
// olabilir. O sürede sunucu ajanlara `503 + Retry-After: 60` döner, çökmez
// ve CH'ye yazmaya çalışmaz. Tablolar bir kez görülünce kapı kalıcı açılır.
package opamp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type fakeProbe struct {
	ready bool
	err   error
	calls int
}

func (p *fakeProbe) probe(context.Context) (bool, error) {
	p.calls++
	return p.ready, p.err
}

func TestSchemaGateHandler(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	p := &fakeProbe{}
	g := NewSchemaGate(p.probe)
	g.now = func() time.Time { return now }

	nextCalls := 0
	h := g.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nextCalls++
		w.WriteHeader(http.StatusOK)
	}))
	do := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/opamp", nil))
		return rec
	}

	// 1) Tablolar yok (DDL ertelendi) → 503 + Retry-After: 60, iç işleyici çağrılmaz.
	rec := do()
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") != "60" {
		t.Fatalf("ertelenmiş DDL: kod %d Retry-After %q", rec.Code, rec.Header().Get("Retry-After"))
	}
	if nextCalls != 0 {
		t.Fatal("tablo yokken iç işleyici çağrılmamalı")
	}

	// 2) Yeniden deneme aralığı içinde CH'ye tekrar sorulmaz (bağlanma
	// fırtınası probe fırtınasına dönüşmez).
	do()
	if p.calls != 1 {
		t.Fatalf("aralık içinde probe sayısı %d, istenen 1", p.calls)
	}

	// 3) Probe hatası da 503 (çökme yok).
	now = now.Add(schemaRecheckEvery)
	p.err = errors.New("ch unreachable")
	if rec := do(); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("probe hatası: kod %d", rec.Code)
	}

	// 4) Ertelenen DDL indi → kapı açılır.
	now = now.Add(schemaRecheckEvery)
	p.err, p.ready = nil, true
	if rec := do(); rec.Code != http.StatusOK || nextCalls != 1 {
		t.Fatalf("tablolar hazır: kod %d next %d", rec.Code, nextCalls)
	}

	// 5) Açıldıktan sonra kalıcı: probe tekrar çağrılmaz.
	callsAfterOpen := p.calls
	now = now.Add(time.Hour)
	do()
	if p.calls != callsAfterOpen {
		t.Fatal("açık kapı probe'u tekrar çağırmamalı")
	}
}

func TestSchemaGateReadyFirstProbe(t *testing.T) {
	p := &fakeProbe{ready: true}
	g := NewSchemaGate(p.probe)
	if !g.Ready(context.Background()) {
		t.Fatal("hazır şemada kapı açık olmalı")
	}
}
