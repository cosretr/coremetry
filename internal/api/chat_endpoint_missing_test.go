package api

import (
	"context"
	"errors"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestEndpointMissingNote(t *testing.T) {
	prev := opCatalogSeam
	t.Cleanup(func() { opCatalogSeam = prev })
	installOutboundReader(t, &fakeOutboundReader{})
	s, mc := newLoopTestServer(t, noLLM(t), "u-ep")
	mc.m["copilot:guided:svcnames"] = []byte(`["web"]`)
	mc.m["copilot:guided:envnames"] = []byte(`["prod"]`)
	run := func(v2 bool, q string, rows []chstore.CatalogOperation, err error) string {
		opCatalogSeam = func(context.Context, []string, int) ([]chstore.CatalogOperation, error) { return rows, err }
		ctx := armOutboundSlot(context.Background(), "", "", 3600, r4At("2027-01-02 17:00"))
		if v2 {
			ctx = context.WithValue(ctx, cosreV2LoopKey{}, true)
		}
		s.resolveEndpointMention(ctx, ctx, func(string, any) {}, q)
		return outboundSlotFrom(ctx).missingTR()
	}
	const q = "/mobile/transfer düne göre daha mı yavaş"
	wantAll(t, run(true, q, nil, nil), []string{"/mobile/transfer", "bulunamadı", "servisin geneli"}, []string{"okunamadı"})
	wantAll(t, run(true, q, nil, errors.New("zaman aşımı")), []string{"okunamadı"}, []string{"arasında bulunamadı"})
	wantAll(t, run(true, q, []chstore.CatalogOperation{{Service: "web", Operation: "GET /other", CallCount: 4}}, nil), []string{"arasında bulunamadı"}, nil)
	if got := run(false, q, nil, nil); got != "" {
		t.Errorf("v1 değişti: %s", got)
	}
	if got := run(true, "/var/log/app dosyasındaki loglar", nil, nil); got != "" {
		t.Errorf("log sorusuna uç nokta notu: %s", got)
	}
	for _, q := range []string{"web podunda /tmp doldu neden", "diskte /var/lib dolu mu", "web servisi neden yavaş, /problems sayfasında göremedim"} {
		if got := run(true, q, nil, nil); got != "" {
			t.Errorf("%q uç nokta sayıldı: %s", q, got)
		}
	}
	p := &opPrefetch{Operation: "/mobile/transfer", endpoint: true, searchText: "/mobile/transfer", missing: endpointMissingTR("/mobile/transfer", nil)}
	wantAll(t, p.summary(), []string{"arasında bulunamadı"}, nil)
	p.Traces = []opTraceRow{{TraceID: "a"}}
	wantAll(t, p.summary(), nil, []string{"arasında bulunamadı"})
}
