package api

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// QA 2026-12-19 q11 — "hata veren operasyonları sırala, en kötüsünü açıkla"
// sıralamanın yanında en kötü operasyonun hata sınıfı / mesaj / örnek trace
// kanıtını taşır; düz sıralama çipi tek okumada kalır.
func TestTopErrorsExplainAsk(t *testing.T) {
	cases := map[string]bool{
		"payment-service'in hata veren operasyonlarını sırala, en kötüsünü açıkla": true,
		"payment-service en hatalı operasyonları neden hata veriyor":               true,
		"explain the worst failing operation of payment-service":                   true,
		"payment-service en hatalı operasyonları?":                                 false,
		"payment-service en kötü operasyonları":                                    false,
		"payment-service worst operations":                                         false,
		"payment-service hata veren operasyonları detaylı listele":                 false,
		"describe the worst failing operation of payment-service":                  true,
	}
	for q, want := range cases {
		if got := topErrorsExplainAsk(q); got != want {
			t.Errorf("%q → %v, want %v", q, got, want)
		}
	}
}

func TestRenderWorstOpErrorsTR(t *testing.T) {
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	p := chstore.ErrorProfile{From: now.Add(-time.Hour), To: now, Rows: []chstore.ErrorProfileRow{
		{Operation: "Ledger.Post", ErrorType: "timeout", Errors: 40, Traces: 30, Sample: "aaaa", Message: "deadline"},
		{Operation: "Payment.Create", HTTPStatus: 502, Errors: 15, Traces: 12, Sample: "bbbb", Message: "bad   gateway\nupstream"},
		{Operation: "Payment.Create", ErrorType: "java.lang.IllegalStateException", Errors: 6, Traces: 6, Sample: "cccc"},
	}}
	got := renderWorstOpErrorsTR("Payment.Create", p, nil, 3600)
	for _, want := range []string{"EN KÖTÜ OPERASYON — Payment.Create", "http=502: 15 hata / 12 trace", `örnek mesaj: "bad gateway upstream"`,
		"örnek hatalı trace: bbbb", "error.type=java.lang.IllegalStateException", "uydurma"} {
		if !strings.Contains(got, want) {
			t.Errorf("eksik %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Ledger.Post") || strings.Contains(got, "aaaa") {
		t.Errorf("başka operasyonun satırı sızdı:\n%s", got)
	}
	if got := renderWorstOpErrorsTR("Missing.Op", p, nil, 3600); !strings.Contains(got, "YOKLUK KANITI DEĞİL") || strings.Contains(got, "satırı yok") {
		t.Errorf("satırsız operasyon 'yok' dedi: %s", got)
	}
	tp := p
	tp.Truncated, tp.Clamped, tp.From = true, true, now.Add(-time.Hour)
	if got := renderWorstOpErrorsTR("Payment.Create", tp, nil, 6*3600); !strings.Contains(got, "KESİK") || !strings.Contains(got, "ham okuma en çok 1 sa") {
		t.Errorf("kesik / kırpık profil söylenmedi: %s", got)
	}
	if got := renderWorstOpErrorsTR("Payment.Create", chstore.ErrorProfile{}, errors.New("boom"), 3600); !strings.Contains(got, "OKUNAMADI") {
		t.Errorf("okuma hatası 'yok' sanıldı: %s", got)
	}
}

func TestTopErrorWorstOpDetailSeam(t *testing.T) {
	prev := topErrWorstProfileSeam
	t.Cleanup(func() { topErrWorstProfileSeam = prev })
	var gotSvc, gotOp string
	topErrWorstProfileSeam = func(_ context.Context, service, op string, from, to time.Time) (chstore.ErrorProfile, error) {
		gotSvc, gotOp = service, op
		return chstore.ErrorProfile{From: from, To: to, Rows: []chstore.ErrorProfileRow{{Operation: "Payment.Create", HTTPStatus: 500, Errors: 3, Traces: 3, Sample: "dddd"}}}, nil
	}
	var steps []string
	emit := func(ev string, _ any) { steps = append(steps, ev) }
	to := time.Now()
	ev := (&Server{}).topErrorWorstOpDetail(context.Background(), emit, "payment-service", "Payment.Create", to.Add(-time.Hour), to)
	if gotSvc != "payment-service" || gotOp != "Payment.Create" || !strings.Contains(ev, "dddd") || len(steps) == 0 {
		t.Fatalf("svc=%q steps=%v ev=%s", gotSvc, steps, ev)
	}
}

func TestWorstOpCacheKeyHashesAllInputs(t *testing.T) {
	from := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	to := from.Add(time.Hour)
	base := worstOpCacheKey("payment-service", "Payment.Create", "", from, to)
	if worstOpCacheKey("payment-service", "Payment.Create", "", from.Add(20*time.Second), to.Add(20*time.Second)) != base {
		t.Error("dakika içi kayma aynı anahtar olmalı")
	}
	for name, k := range map[string]string{
		"servis":    worstOpCacheKey("ledger-service", "Payment.Create", "", from, to),
		"operasyon": worstOpCacheKey("payment-service", "Payment.Refund", "", from, to),
		"ortam":     worstOpCacheKey("payment-service", "Payment.Create", "uat", from, to),
		"from":      worstOpCacheKey("payment-service", "Payment.Create", "", from.Add(-time.Hour), to),
		"to":        worstOpCacheKey("payment-service", "Payment.Create", "", from, to.Add(time.Minute)),
	} {
		if k == base {
			t.Errorf("%s anahtara girmiyor", name)
		}
	}
}
