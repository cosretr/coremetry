package api

// qwen_round11_test.go — iki bağımsız incelemenin bulguları (2027-01-02):
// sunucunun kesin söylediği ama yanlış olan gün, aralık, dönüş ve hükümler.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

func TestNLPromptWindowDaysAndOpenEnds(t *testing.T) {
	wed := time.Date(2027, 1, 6, 20, 30, 0, 0, round9Loc) // çarşamba
	sat := time.Date(2027, 1, 2, 15, 0, 0, 0, round9Loc)
	for _, c := range []struct {
		q    string
		now  time.Time
		want string
	}{
		{"geçen cuma akşam loan hataları", wed, "01.01 18:00–02.01 00:00"},
		{"gecen cuma aksam loan hatalari", wed, "01.01 18:00–02.01 00:00"},
		{"cuma akşamı loan hataları", wed, "01.01 18:00–02.01 00:00"},
		{"salı akşamı hatalar", sat, "29.12 18:00–30.12 00:00"},
		{"3 gün önce akşam loan hataları", wed, "03.01 18:00–04.01 00:00"},
		{"2 gün önce akşam hataları", sat, "31.12 18:00–01.01 00:00"},
		{"önceki gün loan hataları", wed, "04.01 00:00–05.01 00:00"},
		{"hafta sonu loan hataları", wed, "02.01 00:00–04.01 00:00"},
		{"sabahtan beri loan hataları", wed, "06.01 06:00–06.01 20:30"},
		{"dün akşamdan beri loan hataları", wed, "05.01 18:00–06.01 20:30"},
		{"geçen cuma akşamdan beri hatalar", wed, "01.01 18:00–06.01 20:30"},
		{"geceden beri hatalar", wed, ""},
		{"dünden beri hatalar", wed, "05.01 00:00–06.01 20:30"},
		{"dün akşam 22:30 dan sonra hatalar", wed, "05.01 22:30–06.01 00:00"},
		{"dün 14:00-15:00 arası hatalar", wed, "05.01 14:00–05.01 15:00"},
		{"akşam 10'dan sabah 6'ya kadar hatalar", sat, "01.01 22:00–02.01 06:00"},
		{"sabah-batch servisinde dün akşam hataları", wed, "05.01 18:00–06.01 00:00"},
		// Emin olunmayan biçimde modelin hazır penceresi kalır.
		{"her gece çalışan batch hataları son 7 gün", wed, ""},
		{"her gece çalışan batch hataları", wed, ""},
		{"akşamları yavaşlayan istekler", wed, ""},
		{"son 7 günde gece çalışan batch hataları", sat, ""},
		{"son 3 gün sabah yavaş istekler", sat, ""},
		{"sabah-batch servisinde son 1 saat hataları", sat, ""},
		{"sabah-batch hataları", sat, ""},
		{"süresi 10-20 ms arası istekler", sat, ""},
		{"süresi 10-20 arası istekler", sat, ""},
		{"sabahtan akşama kadar hatalar", wed, ""},
		{"dün akşamdan sonra hatalar", wed, ""},
		{"yarın akşam", wed, ""},
	} {
		w, got := nlPromptWindow(c.q, c.now, round9Loc), ""
		if w.Label != "" {
			got = w.From.In(round9Loc).Format("02.01 15:04") + "–" + w.To.In(round9Loc).Format("02.01 15:04")
		}
		if got != c.want {
			t.Errorf("%q: %q (%s), istenen %q", c.q, got, w.Label, c.want)
		}
	}
	if w := nlPromptWindow("dün akşamdan beri hatalar", wed, round9Loc); !strings.Contains(w.Label, "05/01 salı 18:00 – şimdi") {
		t.Errorf("açık uçlu etiket: %s", w.Label)
	}
}

func TestPanelFoldNeedsRealReturn(t *testing.T) {
	top := func(vals ...float64) string {
		return metricPanelTopChangesOf(metricPanelStatsInput{Loc: time.UTC, Series: []mcptools.EvChartSeries{r10Series("svc-a", vals...)}})
	}
	r10Check(t, "kalıcı sıçrama", top(10, 10, 10, 10, 100, 99, 99, 99, 99, 99), []string{"1. saat 10:02:00, svc-a: 10 → 100 (yükseldi)"}, []string{"tek olay"})
	r10Check(t, "küçük iniş, büyük çıkış", top(100, 100, 100, 100, 99, 500, 500, 500, 500, 500), []string{"1. saat 10:02:30, svc-a: 99 → 500 (yükseldi)"}, []string{"tek olay"})
	r10Check(t, "küçük çıkış, büyük düşüş", top(100, 100, 100, 100, 102, 0, 0, 0, 0, 0, 0, 10, 20, 20, 35, 35), []string{"svc-a: 102 → 0 (düştü)"}, []string{"tek olay"})
	r10Check(t, "tama yakın dönüş", top(10, 10, 10, 10, 100, 12, 12, 12), []string{"10 → 100 → 12 (aynı dakikada kısa süre yükseldi"}, nil)
	// Birleşen kaydın büyüklüğü en büyük adımıdır.
	back := metricPanelSeriesChange{metricPanelChange: metricPanelChange{Before: 20, After: 100, Returned: true, Back: 4}}
	if one := (metricPanelSeriesChange{metricPanelChange: metricPanelChange{Before: 0, After: 90}}); !metricPanelChangeLess(back, one) {
		t.Error("96'lık dönüş 90'lık adımın altında kaldı")
	}
}

func TestUnreadPeriodUsesToolsOwnWindow(t *testing.T) {
	day := dayStart(time.Now(), round9Loc).AddDate(0, 0, -2)
	at := func(h int) time.Time { return day.Add(time.Duration(h) * time.Hour) }
	ps := []askedPeriod{{"önceki sabah", at(6), at(12)}, {"önceki akşam", at(18), at(24)}}
	ctx := withV2LoopPlan(withViewerLoc(withCosreV2Loop(mcptools.WithAnchor(context.Background(), at(12))), round9Loc), &v2LoopPlan{Periods: ps})
	raw := `{"window_s":3600,"at_iso":"` + at(18).UTC().Format(time.RFC3339) + `"}`
	r10Check(t, "at_iso", localizeToolResultForModel(ctx, raw, raw, false), []string{"soruda geçen önceki sabah bu sonuçta OKUNMADI"}, []string{"önceki akşam"})
	r10Check(t, "ikisi de", unreadPeriodTR(ps, at(13), at(14)), []string{"önceki sabah ve önceki akşam bu sonuçta OKUNMADI"}, nil)
}

func TestTwoPeriodsWeekdaysAndHabits(t *testing.T) {
	now := time.Date(2027, 1, 6, 20, 30, 0, 0, round9Loc)
	for _, c := range []struct {
		q    string
		want []string // nil = iki dönem yok
	}{
		{"cuma akşamı iyiydi cumartesi sabahı bozuldu mu", []string{"01/01 cuma 18:00–00:00", "02/01 cumartesi 06:00–12:00"}},
		{"geçen cuma akşam iyiydi cumartesi sabah bozuldu mu", []string{"geçen cuma akşam (01.01 18:00–00:00)", "02/01 cumartesi 06:00–12:00"}},
		{"önceki gün akşam iyiydi gece bozuldu mu", []string{"önceki gün akşam (04.01 18:00–00:00)", "05/01 salı 00:00–06:00"}},
		{"sabah akşam alarm geliyor neden", nil},
		{"her sabah yavaş her akşam hızlı", nil},
		{"sabahları yavaş akşamları hızlı", nil},
		{"bir önceki gün sabah iyiydi akşam bozuldu", nil},
	} {
		var got []string
		for _, p := range twoPeriodsOf(c.q, now, round9Loc) {
			got = append(got, p.Label)
		}
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("%q: %q, istenen %q", c.q, got, c.want)
		}
	}
}

func TestHealthLeadKeepsTheSlowSeries(t *testing.T) {
	got := healthSeriesWordsTR(nil, nil, append(hwSeries("yavas", 3000, 9000, 4000), hwSeries("hizli", 10, 12, 14)...), hwFrame(3))
	lead, rest, _ := strings.Cut(got, "DİĞER SERİLER")
	r10Check(t, "öne çıkan", lead, []string{"- yavas p99: "}, []string{"hizli"})
	r10Check(t, "kalan", rest, []string{"- hizli p99: "}, nil)
}

func TestRunbookMissKeepsRealProblem(t *testing.T) {
	note := func(content string) string {
		turn := &chatStateTurn{st: &chatContextState{}}
		turn.noteTool("get_runbook", json.RawMessage(`{"problem_id":"P-93gn6g"}`), content, false)
		return turn.st.ctx.Problem
	}
	if got := note(`{"found":false,"note":"No runbook attached","ruleId":"r1","service":"orders-api"}`); got != "P-93gn6g" {
		t.Errorf("runbook'u olmayan gerçek Problem unutuldu: %q", got)
	}
	if got := note(`{"found":false,"note":"problem not found","open_problems":[{"problem_id":"P-aaaaaa","service":"orders-api"}]}`); got != "" {
		t.Errorf("bulunamayan Problem saklandı: %q", got)
	}
}

func TestDeploySmallSampleHasNoNewOps(t *testing.T) {
	at := time.Date(2027, 1, 2, 5, 0, 0, 0, time.UTC)
	few, busy := newDeployExplainStats(3, 0, 10, 5, 600), newDeployExplainStats(900, 0, 10, 5, 600)
	ops := deployNewOps([]string{"GET /a"}, few)
	r10Check(t, "küçük örnek", deployImpactPromptTR("a", "", at, 600, few, busy, ops), []string{"KIYAS YAPILAMAZ"}, []string{"New operations"})
	r10Check(t, "yeterli", deployImpactPromptTR("a", "", at, 600, busy, busy, ops), []string{"New operations", "GET /a"}, nil)
	if len(ops) != 1 || chstore.DeployDiffMinCalls <= 3 {
		t.Error("ekrandaki liste küçük örnekte de kalmalı")
	}
}

func TestElasticMLDoesNotDenyItsOwnMeasure(t *testing.T) {
	r10Check(t, "elastic", anomalyUnmeasuredTR(elasticMLKind), []string{"kullanıcı etkisi"}, []string{"CPU", "bellek"})
	r10Check(t, "log", anomalyUnmeasuredTR("log_pattern"), []string{"CPU, bellek"}, nil)
}
