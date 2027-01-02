package api

// qwen_round10_test.go — gerçek küçük model denemesinin (2027-01-02) kalan
// bulguları: ölçülmeden söylenen sözler, ters anlatılan dakika, uzun özetler.

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/logstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

func r10Check(t *testing.T, name, got string, want, gone []string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("%s: %q yok:\n%s", name, w, got)
		}
	}
	for _, w := range gone {
		if strings.Contains(got, w) {
			t.Errorf("%s: %q olmamalı:\n%s", name, w, got)
		}
	}
}

// r10Series — 30 saniyelik noktalar, 10:00:00'dan başlar.
func r10Series(name string, vals ...float64) mcptools.EvChartSeries {
	s := mcptools.EvChartSeries{Name: name}
	for i, v := range vals {
		s.Points = append(s.Points, [2]float64{float64(mpT0.Add(time.Duration(i) * 30 * time.Second).UnixMilli()), v})
	}
	return s
}

// Aynı dakikada çıkıp inen seri tek satırdır; iki satır aynı saatle yazılınca
// model sırayı ters anlattı.
func TestPanelSameMinuteReturnIsOneLine(t *testing.T) {
	in := metricPanelStatsInput{Loc: time.UTC, Series: []mcptools.EvChartSeries{r10Series("svc-a", 0, 0, 0, 0, 100, 0, 0, 0, 0, 0)}}
	top := metricPanelTopChangesOf(in)
	r10Check(t, "liste", top, []string{"\n1. saat 10:02, svc-a: 0 → 100 → 0 (aynı dakikada kısa süre yükseldi, geri düştü; tek olay)\n"}, []string{"\n2. "})
	stats, _ := metricPanelStatsTR(in)
	r10Check(t, "ölçüm", stats, []string{"değişim noktaları: 10:02 0 → 100 → 0 ("}, []string{"100 → 0 (", "10:02 0 → 100 ("}[1:])

	in.Series = []mcptools.EvChartSeries{r10Series("svc-a", 100, 100, 100, 100, 0, 100, 100, 100)}
	r10Check(t, "iniş", metricPanelTopChangesOf(in), []string{"100 → 0 → 100 (aynı dakikada kısa süre düştü, geri yükseldi; tek olay)"}, nil)

	// Aynı yönde iki adım birleşmez; saatleri saniyeyle ayrılır.
	in.Series = []mcptools.EvChartSeries{r10Series("svc-a", 0, 0, 0, 0, 40, 100, 100, 100)}
	r10Check(t, "aynı yön", metricPanelTopChangesOf(in), []string{"saat 10:02:30, svc-a: 40 → 100", "saat 10:02:00, svc-a: 0 → 40"}, []string{"tek olay"})

	// Dönüş sonraki dakikadaysa iki ayrı andır.
	in.Series = []mcptools.EvChartSeries{r10Series("svc-a", 0, 0, 0, 100, 0, 0, 0, 0)}
	r10Check(t, "ayrı dakika", metricPanelTopChangesOf(in), []string{"saat 10:01, svc-a: 0 → 100 (yükseldi)", "saat 10:02, svc-a: 100 → 0 (düştü)"}, []string{"tek olay"})
}

func TestPanelPromptHasNoCause(t *testing.T) {
	u := metricPanelUserTR(metricPanelResolved{Title: "x"}, metricPanelLoc{}, metricPanelExec{}, aiSubject{From: mpT0, To: mpT0.Add(time.Hour)}, time.UTC, nil, "")
	r10Check(t, "neden", u, []string{"bu panelde neden kanıtı yok", "istek sayısı çizilmediyse trafiğin tamamı hatalıydı deme"}, nil)
}

func TestAnomalyTaskFollowsEvidence(t *testing.T) {
	none := anomalyTaskTR(false)
	r10Check(t, "komşusuz", none, []string{"bu pencere için komşu servis kanıtı yok"}, []string{"upstream", "downstream", "ÇAĞIRAN", "etkisi"})
	r10Check(t, "komşulu", anomalyTaskTR(true), []string{"ÇAĞIRAN (bu servise istek atan)", "ÇAĞRILAN (bu servisin istek attığı)"}, []string{"upstream", "downstream"})
	r10Check(t, "gecikme", anomalyUnmeasuredTR("trace_op_latency"), []string{"hata oranı, kullanıcı etkisi", "sonuç ya da risk yazma"}, nil)
	r10Check(t, "diğer", anomalyUnmeasuredTR("log_pattern"), []string{"kullanıcı etkisi"}, []string{"hata oranı"})

	s := xrServer(t, newDefProvider(t, "x"))
	an, err := s.buildAnomalyExplain(context.Background(), xrAnomalyID)
	if err != nil {
		t.Fatal(err)
	}
	r10Check(t, "kurucu", an.User, []string{"ÖLÇÜLMEYENLER (sunucu)"}, []string{"upstream / downstream"})
}

func TestHealthWordsSplitLeadAndRest(t *testing.T) {
	p99 := append(hwSeries("a", 100, 900, 300), hwSeries("b", 10, 10, 10)...)
	p99 = append(p99, hwSeries("c", 20, 400, 20)...)
	errs := append(hwSeries("a", 0, 40, 10), hwSeries("b", 0, 0, 0)...)
	got := healthSeriesWordsTR(hwSeries("a", 1, 1, 1), errs, p99, hwFrame(3))
	lead, rest, ok := strings.Cut(got, "DİĞER SERİLER")
	if !ok {
		t.Fatalf("bölüm yok:\n%s", got)
	}
	r10Check(t, "öne çıkan", lead, []string{"ÖNE ÇIKAN", "- a p99: ", "- a hata oranı: "}, []string{"- b ", "- c ", "istek: "})
	r10Check(t, "kalan", rest, []string{"- b p99: ", "- c p99: ", "- b hata oranı: pencere boyunca %0", "- a istek: "}, nil)
	// Hepsi düzse öne çıkan yoktur; sürekli hata düz de olsa öne çıkar.
	r10Check(t, "düz", healthSeriesWordsTR(nil, hwSeries("a", 0, 0, 0), hwSeries("a", 10, 10, 10), hwFrame(3)), []string{"DİĞER SERİLER"}, []string{"ÖNE ÇIKAN"})
	r10Check(t, "sürekli hata", healthSeriesWordsTR(nil, hwSeries("a", 30, 30, 30), nil, hwFrame(3)), []string{"ÖNE ÇIKAN"}, []string{"DİĞER SERİLER"})
}

func TestShiftHandover(t *testing.T) {
	to := time.Unix(100_000, 0)
	row := func(pr, svc, st string, ago int64) mcptools.ProblemWindowRow {
		return mcptools.ProblemWindowRow{Priority: pr, Service: svc, RuleName: "r", Status: st, StartedAtNs: to.Add(-time.Duration(ago) * time.Minute).UnixNano()}
	}
	open := []mcptools.ProblemWindowRow{row("P1", "a", "open", 10), row("P1", "b", "acknowledged", 20), row("P2", "c", "open", 5), row("P2", "d", "open", 9), row("P3", "e", "open", 1), row("", "f", "open", 2)}
	got := shiftHandoverTR(open, to, nil)
	r10Check(t, "devir", got, []string{"1. [P1] a · r (açılış: 10dk önce)\n2. [P1] b · r · üstlenildi (", "3. [P2] c", "Kalan açık: 3 (1 P2, 1 P3, 1 önceliği okunamayan)."}, []string{"4. ", "] d ", "] e "})
	r10Check(t, "az", shiftHandoverTR(open[:2], to, nil), []string{"2. [P1] b"}, []string{"Kalan açık"})
	if shiftHandoverTR(nil, to, nil) != "" {
		t.Error("açık problem yokken başlık basılmamalı")
	}
}

func TestLogDigestLeadError(t *testing.T) {
	at := time.Date(2027, 1, 1, 21, 33, 16, 0, time.UTC).UnixNano()
	d := logDigest{PrevOK: true, Cur: &logstore.PatternsResult{Sampled: 176, Distinct: 44, Groups: []logstore.SignatureGroup{
		{Hash: "i", Template: "ok <n>", Count: 90, Severity: 9, FirstSeen: at},
		{Hash: "e", Template: "order rejected", Count: 10, Severity: 17, FirstSeen: at}}}}
	r10Check(t, "önceden var", renderLogDigestTR(d), []string{`BASKIN HATA (sunucu): "order rejected" — 10 satır (örneklemin %5,7 kadarı), ilk 21:33:16 UTC; önceki pencerenin örnekleminde de vardı; kalan 166 satır 43 ayrı desen.`}, nil)
	d.New = []patternsCompareRow{{Hash: "e", CountA: 10}}
	r10Check(t, "yeni", digestLeadErrorTR(d), []string{"örnekleminde yok"}, []string{"de vardı"})
	// Yeni listesi tavanda ve bu desen listenin altında kalmış olabilir: söz yok.
	d.New = make([]patternsCompareRow, logDigestNew)
	for i := range d.New {
		d.New[i] = patternsCompareRow{Hash: "x", CountA: 20}
	}
	r10Check(t, "bilinmez", digestLeadErrorTR(d), nil, []string{"örnekleminde"})
	d.PrevOK = false
	r10Check(t, "okunamadı", digestLeadErrorTR(d), []string{"önceki pencere okunamadı"}, nil)
	d.Cur.Groups = d.Cur.Groups[:1]
	r10Check(t, "hata yok", digestLeadErrorTR(d), []string{"hata deseni yok"}, nil)
}

func TestTwoPeriods(t *testing.T) {
	ist, err := time.LoadLocation("Europe/Istanbul")
	if err != nil {
		t.Skip(err)
	}
	now := time.Date(2027, 1, 2, 8, 42, 0, 0, ist)
	for _, c := range []struct {
		q    string
		now  time.Time
		want string
	}{
		{"dün gece iyiydi sabah bozuldu diyolar doğru mu", now, "01 22:00-02 06:00 | 02 06:00-02 08:42"},
		{"dun aksam iyiydi gece bozuldu", now, "01 18:00-02 00:00 | 02 00:00-02 06:00"},
		{"dün sabah iyiydi akşam bozuldu", now.Add(12 * time.Hour), "01 06:00-01 12:00 | 01 18:00-02 00:00"},
		{"sabahtan akşama kadar nasıldı", now, ""},
		{"sabahtan beri alarm yağıyor gece de vardı", now, ""},
		{"dün gece ne oldu", now, ""},
		{"gece 3'te ne oldu sabah düzeldi mi", now, ""},
		{"ödeme servisinde aksama var mı", now, ""},
	} {
		got := ""
		for i, p := range twoPeriodsOf(c.q, c.now, ist) {
			if i > 0 {
				got += " | "
			}
			got += p.From.Format("02 15:04") + "-" + p.To.Format("02 15:04")
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.q, got, c.want)
		}
	}
	ps := twoPeriodsOf("dün gece iyiydi sabah bozuldu mu", now, ist)
	r10Check(t, "ek", twoPeriodsPromptTR(ps, ist), []string{"compare_periods reference=custom, ref_from_iso=2027-01-01T22:00:00+03:00, ref_to_iso=2027-01-02T06:00:00+03:00, from_iso=2027-01-02T06:00:00+03:00, to_iso=2027-01-02T08:42:00+03:00"}, nil)
	// Yalnız geceyi okuyan sonuç sabahın okunmadığını söyler; ikisini de okuyan söylemez.
	r10Check(t, "gece okundu", unreadPeriodTR(ps, ps[0].From, ps[0].To), []string{"bu sabah", "OKUNMADI"}, nil)
	if got := unreadPeriodTR(ps, ps[0].From, now); got != "" {
		t.Errorf("iki dönem de okundu: %q", got)
	}
	// Not, araç sonucunun pencere etiketine gerçekten yazılır.
	ctx := withViewerLoc(withCosreV2Loop(mcptools.WithAnchor(context.Background(), ps[0].To)), ist)
	raw := `{"window_s":28800,"error_rate_pct":1.3}`
	r10Check(t, "araç sonucu", localizeToolResultForModel(withV2LoopPlan(ctx, &v2LoopPlan{Periods: ps}), raw, raw, false), []string{"bu sonuçta OKUNMADI"}, nil)
	r10Check(t, "tek dönem", localizeToolResultForModel(withV2LoopPlan(ctx, &v2LoopPlan{}), raw, raw, false), []string{"window_local"}, []string{"OKUNMADI"})
}

// Servis verilmişken "services" kırılımı filoyu değil o servisi okur.
func TestTopErrorsServicesKeepsService(t *testing.T) {
	c, err := lfPlanTopErrors(mcptools.LFTopErrorsArgs{Service: "orders-api", Breakdown: "services"})
	if err != nil || c.View != "operations" || c.Route.Service != "orders-api" {
		t.Errorf("%+v %v", c, err)
	}
	if c, err = lfPlanTopErrors(mcptools.LFTopErrorsArgs{Breakdown: "services"}); err != nil || c.View != "services" {
		t.Errorf("filo sıralaması: %+v %v", c, err)
	}
}
