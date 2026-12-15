package opamp

import (
	"context"
	"net/http"
	"sync"
	"time"
)

// schema_gate.go — K5: küme kipinde şema yerindeyken boot DDL'i arka plana
// ertelenir (internal/chstore/ddl_defer.go); yükseltmeden sonraki ilk boot'ta
// OpAMP tabloları birkaç dakika yok olabilir. O sürede ajanlar
// `503 + Retry-After: 60` alır (spec UNAVAILABLE + RetryInfo), sunucu çökmez
// ve CH'ye yazmayı denemez. Tablolar bir kez görülünce kapı kalıcı açılır
// (tablo düşürülmez).

// schemaRecheckEvery — kapı kapalıyken probe aralığı. Yeniden bağlanma
// fırtınası CH probe fırtınasına dönüşmesin.
const schemaRecheckEvery = 10 * time.Second

// schemaRetryAfter — 503 yanıtındaki Retry-After (saniye).
const schemaRetryAfter = "60"

// SchemaGate — tablo var-yok probe'una bağlı kapı.
type SchemaGate struct {
	probe func(context.Context) (bool, error)
	now   func() time.Time

	mu        sync.Mutex
	ready     bool
	lastProbe time.Time
}

// NewSchemaGate — probe 1b'de chstore.Store.OpampTablesReady olur.
func NewSchemaGate(probe func(context.Context) (bool, error)) *SchemaGate {
	return &SchemaGate{probe: probe, now: time.Now}
}

// Ready — tablolar hazır mı. Kapalıyken en çok schemaRecheckEvery'de bir
// probe eder; probe hatası "hazır değil" sayılır.
func (g *SchemaGate) Ready(ctx context.Context) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ready {
		return true
	}
	now := g.now()
	if !g.lastProbe.IsZero() && now.Sub(g.lastProbe) < schemaRecheckEvery {
		return false
	}
	g.lastProbe = now
	ok, err := g.probe(ctx)
	if err == nil && ok {
		g.ready = true
	}
	return g.ready
}

// Handler — tablolar yokken 503 + Retry-After döner, varken next'e geçer.
func (g *SchemaGate) Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !g.Ready(r.Context()) {
			w.Header().Set("Retry-After", schemaRetryAfter)
			http.Error(w, "opamp schema not ready", http.StatusServiceUnavailable)
			return
		}
		next.ServeHTTP(w, r)
	})
}
