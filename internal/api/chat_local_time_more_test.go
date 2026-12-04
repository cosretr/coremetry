package api

// chat_local_time_more_test.go — v0.10.2553: kalan UTC etiketli model
// girdileri sohbetin diliminde. Aynı an iki bağlamda: dilim yoksa (nil) bugünkü
// UTC baytı, Europe/Istanbul bağlamında yerel saat + dilim adı. Log gövdesindeki
// kendi zaman damgası değişmez (birebir alıntı). Adlar sentetik.

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/logstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

func TestRemainingModelInputsLocalTime(t *testing.T) {
	ist := raIst(t)
	at := time.Date(2026, 12, 3, 19, 37, 0, 0, time.UTC)
	from := at.Add(-time.Hour)

	// Uç nokta exception satırı.
	rows := []opEndpointException{{Type: "java.lang.IllegalStateException", Count: 3, LastSeenNs: at.UnixNano()}}
	if got := renderEndpointExceptionsTR(rows, "", nil); !strings.Contains(got, ", son 19:37 UTC") {
		t.Errorf("nil dilim baytı:\n%s", got)
	}
	if got := renderEndpointExceptionsTR(rows, "", ist); !strings.Contains(got, ", son 22:37 (Europe/Istanbul)") || strings.Contains(got, "UTC") {
		t.Errorf("yerel + dilim adı:\n%s", got)
	}

	// Operasyon ön-getirme özeti.
	p := &opPrefetch{Operation: "OP_SYN", MatchKind: "exact", RangeS: 3600, From: from, To: at}
	if got := p.summary(); !strings.Contains(got, "18:37 – 19:37 UTC).") {
		t.Errorf("nil dilim baytı:\n%s", got)
	}
	p.loc = ist
	if got := p.summary(); !strings.Contains(got, "21:37 – 22:37 (Europe/Istanbul)).") {
		t.Errorf("özet yerel değil:\n%s", got)
	}

	// Küme kıyası.
	ev := clusterCompareEvidence{Label: "a / b", Service: "svc-a", RangeS: 3600, From: from, To: at}
	if got := renderClusterCompareTR(ev); !strings.Contains(got, "(18:37 – 19:37 UTC)") {
		t.Errorf("nil dilim baytı:\n%s", got)
	}
	ev.loc = ist
	if got := renderClusterCompareTR(ev); !strings.Contains(got, "(21:37 – 22:37 (Europe/Istanbul))") {
		t.Errorf("küme kıyası yerel değil:\n%s", got)
	}

	// Kaynak keşfi tablosu (kullanıcıya görünen: yerel, etiketsiz).
	ex := exceptionGroupsEvidence{LookbackS: 86400, Groups: []exGroupLine{{Type: "java.net.SocketTimeoutException", Service: "svc-a", LastSeen: at.UnixNano()}}}
	if got := exceptionsSourceMarkdown("timeout", ex); !strings.Contains(got, "Son görülme (UTC)") || !strings.Contains(got, "12-03 19:37") {
		t.Errorf("nil dilim baytı:\n%s", got)
	}
	ex.loc = ist
	if got := exceptionsSourceMarkdown("timeout", ex); strings.Contains(got, "UTC") || !strings.Contains(got, "12-03 22:37") {
		t.Errorf("tablo yerel değil:\n%s", got)
	}

	// Log açıklaması: satır damgası yerel, gövdedeki damga aynen.
	lr := []explainLogsRow{{TsNs: strconv.FormatInt(at.UnixNano(), 10), Service: "svc-a", Severity: "ERROR", Body: "2026-12-03T19:37:00Z timeout"}}
	if got := renderExplainLogsTR(logstore.Filter{Service: "svc-a"}, logDigest{}, lr, true, 0, nil); !strings.Contains(got, "- 19:37:00.000 ERROR") || strings.Contains(got, "Saatler ") {
		t.Errorf("nil dilim baytı:\n%s", got)
	}
	got := renderExplainLogsTR(logstore.Filter{Service: "svc-a"}, logDigest{}, lr, true, 0, ist)
	if !strings.Contains(got, "Saatler Europe/Istanbul diliminde.") || !strings.Contains(got, "- 22:37:00.000 ERROR") || !strings.Contains(got, "2026-12-03T19:37:00Z timeout") {
		t.Errorf("log satırı yerel değil ya da gövde değişti:\n%s", got)
	}

	// Log artışı.
	sp := mcptools.LogSpikeResult{Request: map[string]any{}, Spike: &mcptools.LogSpikeWindow{FromMs: from.UnixMilli(), ToMs: at.UnixMilli(), Source: "given", BaseFromMs: from.Add(-time.Hour).UnixMilli(), BaseToMs: from.UnixMilli()}}
	if got := renderLogSpikeTR(sp, nil); !strings.Contains(got, "ARTIŞ: 18:37–19:37 UTC (") {
		t.Errorf("nil dilim baytı:\n%s", got)
	}
	if got := renderLogSpikeTR(sp, ist); !strings.Contains(got, "ARTIŞ: 21:37–22:37 (Europe/Istanbul) (") || !strings.Contains(got, "taban 20:37–21:37") {
		t.Errorf("artış yerel değil:\n%s", got)
	}

	// Trace drill log satırı.
	lg := &logstore.LogRecord{Timestamp: at.UnixNano(), ServiceName: "svc-a", Body: "at 19:37:00 UTC failed", TraceID: "0af7651916cd43dd8448eb211c80319c"}
	if got := renderTraceLogLineBudgetTR(lg, 200, 200, nil); !strings.Contains(got, "KANIT: log 19:37:00 ") {
		t.Errorf("nil dilim baytı: %s", got)
	}
	if got := renderTraceLogLineBudgetTR(lg, 200, 200, ist); !strings.Contains(got, "KANIT: log 22:37:00 ") || !strings.Contains(got, "at 19:37:00 UTC failed") {
		t.Errorf("drill satırı yerel değil ya da gövde değişti: %s", got)
	}
	page := &logstore.Page{Logs: []*logstore.LogRecord{lg}}
	if got := renderTraceDrillLogsScaledTR(false, page, nil, []string{lg.TraceID}, 200, 0, 1, ist); !strings.Contains(got, "Saatler Europe/Istanbul diliminde.\n") {
		t.Errorf("drill bölümünde dilim notu yok:\n%s", got)
	}
}

// cosre_v2 kapalı yol (v1) ve ✨ Explain uçları: dilim yok → UTC etiketli bugünkü bayt.
func TestV2LocOnlyInV2(t *testing.T) {
	ist := raIst(t)
	ctx := withViewerLoc(context.Background(), ist)
	if v2Loc(ctx) != nil {
		t.Fatal("v1 bağlamında dilim uygulanmamalı (bayt aynı)")
	}
	if v2Loc(withCosreV2Loop(ctx)) != ist {
		t.Fatal("v2 bağlamında turun dilimi")
	}
	if v2Loc(withCosreV2Loop(context.Background())) != nil {
		t.Fatal("dilim yoksa nil")
	}
}
