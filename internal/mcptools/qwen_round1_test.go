package mcptools

// Sohbet turu 1 (2027-01-01) bulgularının SAF testleri: araç sonuçları.

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
)

func TestCriticalSummaryNamesTheOwner(t *testing.T) {
	path := func(kind, target string) []traceToolPathStep {
		return []traceToolPathStep{{Service: "gateway", Name: "POST /pay", SelfOnPathMs: 5, Kind: "server"},
			{Service: "payments", Name: "settle", SelfOnPathMs: 1609, SharePct: 88, Kind: kind, Target: target, Top: true}}
	}
	for name, c := range map[string]struct {
		an        traceToolAnalysis
		want, not string
	}{
		"kendi içinde": {traceToolAnalysis{CriticalPath: path("server", "")}, "payments servisinin kendi içinde", "dış bekleme"},
		"dış bekleme":  {traceToolAnalysis{CriticalPath: path("client", "psp.example.net"), CriticalPathTopExternalWait: true}, "dış bekleme: payments, psp.example.net", "kendi içinde"},
		"çağrı":        {traceToolAnalysis{CriticalPath: path("client", "ledger")}, "payments, ledger çağrısında", "kendi içinde"},
	} {
		got := criticalSummaryTR(c.an)
		if !strings.Contains(got, c.want) || strings.Contains(got, c.not) || !strings.Contains(got, "ms") {
			t.Errorf("%s: %q", name, got)
		}
	}
	if got := criticalSummaryTR(traceToolAnalysis{}); got != "" {
		t.Errorf("adım yok: %q", got)
	}
}

func TestNoteNotAService(t *testing.T) {
	for name, c := range map[string]struct {
		svc   string
		names []string
		flag  bool
	}{
		"katalogda var":     {"Checkout", []string{"checkout"}, false},
		"katalogda yok":     {"psp.example.net", []string{"checkout"}, true},
		"katalog okunamadı": {"psp.example.net", nil, false},
	} {
		body := map[string]any{"note": "eski"}
		noteNotAService(body, c.svc, c.names)
		if _, ok := body["found"]; ok != c.flag || (body["note"] == "eski") == c.flag {
			t.Errorf("%s: %v", name, body)
		}
	}
}

func TestMergeServiceTwins(t *testing.T) {
	svc := EntityCandidate{Kind: entity.TypeService, Name: "checkout", Match: "exact"}
	wl := EntityCandidate{Kind: entity.TypeWorkload, Name: "checkout", Match: "exact"}
	other := EntityCandidate{Kind: entity.TypeWorkload, Name: "checkout-worker", Match: "prefix"}
	if got := mergeServiceTwins([]EntityCandidate{wl, svc, other}); len(got) != 2 || got[0].Kind != entity.TypeService || got[1].Name != "checkout-worker" {
		t.Errorf("ikiz: %+v", got)
	}
	if got := mergeServiceTwins([]EntityCandidate{wl, other}); len(got) != 2 {
		t.Errorf("servissiz liste değişmemeli: %+v", got)
	}
}

func TestMessagingSummaries(t *testing.T) {
	rows := []MessagingHealthRow{{Destination: "orders", ConsumeCalls: 900, ConsumeP95Ms: 12, Errors: 0},
		{Destination: "ledger", ConsumeCalls: 3, ConsumeP95Ms: 2400, Errors: 7, ErrorRatePct: 2},
		{Destination: "audit", ConsumeCalls: 0, ConsumeP95Ms: 9999}}
	if got := messagingSlowestConsumeTR(rows); !strings.Contains(got, "ledger 2.400 ms, orders 12 ms") || strings.Contains(got, "audit") {
		t.Errorf("en yavaş tüketim: %q", got)
	}
	if got := messagingMostErrorsTR(rows); !strings.Contains(got, "ledger 7 hata") || strings.Contains(got, "orders") {
		t.Errorf("en çok hata: %q", got)
	}
	if got := messagingMostErrorsTR(rows[:1]); !strings.Contains(got, "hiçbirinde hata yok") {
		t.Errorf("hatasız: %q", got)
	}
	if messagingSlowestConsumeTR(nil) != "" || messagingMostErrorsTR(nil) != "" {
		t.Error("satır yokken cümle yok")
	}
}

func TestPodTrafficRowsSlowestFirst(t *testing.T) {
	got := podTrafficRows([]chstore.EntitySeenAgg{{Pod: "a", Spans: 100, Errors: 1, AvgMs: 5}, {Pod: "b", Spans: 50, Errors: 5, AvgMs: 90}, {Pod: "", Spans: 9}, {Pod: "c"}}, 10)
	if len(got) != 2 || got[0].Pod != "b" || got[0].ErrorRatePct != 10 || got[1].Pod != "a" {
		t.Errorf("%+v", got)
	}
}

func TestDBTargetCallersAndSlowQueries(t *testing.T) {
	db := DBTarget{System: "oracle", Instance: "ora-1:1521", DBName: "SEPET"}
	callers := renderDBCallersTR(db, []chstore.DBTargetCaller{{Service: "cart", Calls: 10}, {Service: "checkout", Calls: 1500, Errors: 2, P95Ms: 40}}, nil)
	if !strings.Contains(callers, "checkout 1.500 çağrı") || strings.Index(callers, "checkout") > strings.Index(callers, "cart ") || !strings.Contains(callers, "bütün instance'ları") {
		t.Errorf("çağıranlar: %q", callers)
	}
	slow := renderDBSlowQueriesTR(db, []chstore.SlowQueryRow{{DBQueryStat: chstore.DBQueryStat{Statement: "SELECT  *\n FROM t " + strings.Repeat("x", 400), P95Ms: 900, AvgMs: 300, Count: 12}, Service: "cart"}}, nil)
	if !strings.Contains(slow, "1. SELECT * FROM t") || !strings.Contains(slow, "…") || !strings.Contains(slow, "cart servisinden") {
		t.Errorf("sorgular: %q", slow)
	}
	if got := renderDBSlowQueriesTR(db, nil, errors.New("x")); !strings.Contains(got, "okunamadı") {
		t.Errorf("hata boşluk sanılmamalı: %q", got)
	}
	rd := dbTargetReads{callers: func(context.Context, DBTarget, time.Time, time.Time) ([]chstore.DBTargetCaller, error) {
		return nil, errors.New("zaman aşımı")
	}}
	if h := rd.withExtras(context.Background(), DBTargetHealth{Calls: 1, Evidence: "ana\n"}, db, time.Time{}, time.Time{}); h.Evidence != "ana\nÇağıran servisler okunamadı.\n" {
		t.Errorf("ek okuma ana kanıtı bozmamalı: %q", h.Evidence)
	}
}

func TestGuideIntentPrefersTheGoal(t *testing.T) {
	for q, want := range map[string]string{
		"hata oranına alarm kurmak istiyorum": "alerts", "servis hatalarında bana haber ver": "alerts", "hatalı trace nasıl bulunur": "error_traces",
	} {
		got, ok := GuideFor("", q, "", "")
		if !ok || got.Topic != want {
			t.Errorf("%q: %q (%v), %q bekleniyordu", q, got.Topic, ok, want)
		}
	}
}

func TestCriticalSummaryDurationMatchesShare(t *testing.T) {
	got := criticalSummaryTR(traceToolAnalysis{CriticalPath: []traceToolPathStep{{Service: "ledger", Name: "post", Kind: "server", SelfMs: 309, SelfOnPathMs: 334, SharePct: 69.4, Top: true}}})
	if !strings.Contains(got, "309") || strings.Contains(got, "334") || !strings.Contains(got, "%69 kadarı") {
		t.Errorf("pay ile süre ayrı hesaptan: %q", got)
	}
}

func TestResolveTypoInFirstSegment(t *testing.T) {
	idx := EntityCatalogIndex{Services: []string{"account-service", "account-info-api", "payments-api"}}
	got := ResolveEntities("acount", idx, 5)
	if len(got) != 2 || ResolvedOne(got) != nil {
		t.Errorf("iki aday sorulmalı, seçilmemeli: %+v", got)
	}
}
