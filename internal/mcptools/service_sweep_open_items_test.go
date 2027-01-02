package mcptools

// v0.10.1694 (operator-reported) — service_health_sweep "Açık konular".
// Belirti: servis sayfası şeridi 13 açık konu (exception + httperror grupları)
// gösterirken tarama yalnız problems tablosunu okudu ve "veri yok" dedi. Bölüm
// artık Deps.InboxOpen'ı şeridin sorgusuyla (ServiceAttentionQuery) okur;
// 0 problem satırı + exception/httperror kalemleri raporlanmalı.

import (
	"context"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/healthverdict"
)

func TestSweepOpenItemsReportsInboxExceptions(t *testing.T) {
	r := baseSweepReaders()
	var got InboxOpenQuery
	r.openItems = func(_ context.Context, q InboxOpenQuery) (InboxOpenResult, error) {
		got = q
		return InboxOpenResult{Total: 3, Rows: []InboxRow{
			{Kind: "exception", Priority: "P1", Title: "java.net.SocketTimeoutException", Service: q.Service},
			{Kind: "httperror", Priority: "P2", Title: "HTTP 503 GET /orders", Service: q.Service},
			{Kind: "exception", Priority: "P3", Title: "java.lang.IllegalStateException", Service: q.Service},
		}}, nil
	}
	req := sweepReq()
	req.Service, req.Env = "orders-api", "prod"
	res, err := runServiceSweep(context.Background(), r, req, nil)
	if err != nil {
		t.Fatal(err)
	}
	sec := sectionByName(res, sweepHopProblems)
	if sec.State != hopOK {
		t.Fatalf("state = %q, want ok (%s)", sec.State, sec.Summary)
	}
	for _, want := range []string{"3 açık konu", "P1 exception", "SocketTimeoutException", "/inbox?service=orders-api&prio=P1,P2,P3&env="} {
		if !strings.Contains(sec.Summary, want) {
			t.Errorf("summary %q içermeli: %q", sec.Summary, want)
		}
	}
	// Şerit ortamsız okur (serviceInboxHref env=): tarama da öyle, yoksa env
	// üyeliği şeridin gösterdiği satırı düşürebilir.
	if got != ServiceOpenItemsQuery("orders-api") { // v0.10.2482: şeridin süzgeci, eski tür kümesi (exception satırı)
		t.Errorf("sorgu %+v, want şeridin sorgusu", got)
	}
	if sec.EnvApplied == nil || *sec.EnvApplied {
		t.Errorf("EnvApplied = %v, want false", sec.EnvApplied)
	}
	if len(res.Data.OpenItems) != 3 || res.Data.OpenItems[1].Kind != "httperror" {
		t.Errorf("data.openItems = %+v", res.Data.OpenItems)
	}
	if !strings.Contains(strings.Join(res.Verdict.Reasons, ";"), "3 açık") {
		t.Errorf("verdict açık konu sayısını taşımalı: %v", res.Verdict.Reasons)
	}
}

func TestSweepOpenItemsEmptyAndCapped(t *testing.T) {
	r := baseSweepReaders()
	r.openItems = func(context.Context, InboxOpenQuery) (InboxOpenResult, error) {
		return InboxOpenResult{SLOCount: 1}, nil
	}
	res, _ := runServiceSweep(context.Background(), r, sweepReq(), nil)
	if sec := sectionByName(res, sweepHopProblems); sec.State != hopEmpty || !strings.Contains(sec.Summary, "açık konu yok (SLO burn-rate 1 uyarı)") {
		t.Errorf("boş: %+v", sec)
	}
	r.openItems = func(context.Context, InboxOpenQuery) (InboxOpenResult, error) {
		return InboxOpenResult{Total: 20, Truncated: true, Rows: []InboxRow{{Kind: "problem", Priority: "P2", Title: "x"}}}, nil
	}
	res, _ = runServiceSweep(context.Background(), r, sweepReq(), nil)
	if sec := sectionByName(res, sweepHopProblems); !strings.Contains(sec.Summary, "20+ açık konu") {
		t.Errorf("tavan: %q", sec.Summary)
	}
	r.openItems = nil
	res, _ = runServiceSweep(context.Background(), r, sweepReq(), nil)
	if sec := sectionByName(res, sweepHopProblems); sec.State != hopSkipped {
		t.Errorf("okuyucusuz: %+v", sec)
	}
}

// 2026-12-19 (operatör kararı) — açık P1/P2 PROBLEM satırı servis hükmünü
// Sorunlu yapar; exception / httperror satırının önceliği sayılmaz, yalnız
// P3 problem bugünkü gibi Dikkat.
func TestSweepOpenProblemsPriority(t *testing.T) {
	oi := InboxOpenResult{Total: 5, Rows: []InboxRow{
		{Kind: "problem", Priority: "P1"}, {Kind: "problem", Priority: "P2"},
		{Kind: "exception", Priority: "P1"}, {Kind: "problem", Priority: "P3"}, {Kind: "problem"},
	}}
	if got := sweepOpenProblems(oi, false); got != (healthverdict.OpenProblems{Total: 5, Severe: 2}) {
		t.Fatalf("v2 dışı yüzeyin sayımı değişti: %+v", got)
	}
	if got := sweepOpenProblems(oi, true); got != (healthverdict.OpenProblems{Total: 4, Severe: 2, Exceptions: 1}) {
		t.Fatalf("v2: %+v", got)
	}
	plain, apart := sweepReq(), sweepReq()
	apart.ExceptionsApart = true
	if a := chstore.DefaultRuntimeAlerts(); sweepCacheKey(plain, nil, a) == sweepCacheKey(apart, nil, a) {
		t.Fatal("iki hüküm aynı önbellek girdisini paylaşıyor")
	}
	for _, c := range []struct {
		name  string
		apart bool
		rows  []InboxRow
		want  string // RED hükmünün açık problem gerekçesi (taban okuyucuların bulguları etiketi zaten Sorunlu yapar)
	}{
		{"P1 problem", true, []InboxRow{{Kind: "problem", Priority: "P1", Title: "x"}}, "1 açık P1/P2 problem"},
		{"P3 problem", false, []InboxRow{{Kind: "problem", Priority: "P3", Title: "x"}}, "1 açık problem"},
		{"P1 exception, v2", true, []InboxRow{{Kind: "exception", Priority: "P1", Title: "x"}}, "1 açık exception grubu"},
		{"P1 exception, öbür yüzeyler", false, []InboxRow{{Kind: "exception", Priority: "P1", Title: "x"}}, "1 açık problem"},
	} {
		r := baseSweepReaders()
		rows := c.rows
		r.openItems = func(context.Context, InboxOpenQuery) (InboxOpenResult, error) {
			return InboxOpenResult{Total: len(rows), Rows: rows}, nil
		}
		req := sweepReq()
		req.ExceptionsApart = c.apart
		res, err := runServiceSweep(context.Background(), r, req, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Verdict.Reasons) == 0 || res.Verdict.Reasons[0] != c.want {
			t.Errorf("%s: reasons %v, want first %q", c.name, res.Verdict.Reasons, c.want)
		}
	}
}
