package api

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/healthverdict"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

func wantAll(t *testing.T, got string, want []string, not []string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("%q yok:\n%s", w, got)
		}
	}
	for _, n := range not {
		if strings.Contains(got, n) {
			t.Errorf("%q olmamalı:\n%s", n, got)
		}
	}
}

func TestTurnCompareWindow(t *testing.T) {
	from, to := r4At("2027-01-02 09:00"), r4At("2027-01-02 11:00")
	for _, c := range []struct{ base, want string }{
		{"yesterday", "01-01 09:00→01-01 11:00"},
		{"last_week", "12-26 09:00→12-26 11:00"},
		{"previous", "01-02 07:00→01-02 09:00"},
		{"shift_60m", "01-02 08:00→01-02 09:00"}, // dönemler üst üste binmez
	} {
		bf, bt, label, ok := turnCompare{Baseline: c.base}.window(from, to, r4Loc)
		if got := bf.In(r4Loc).Format("01-02 15:04") + "→" + bt.In(r4Loc).Format("01-02 15:04"); !ok || got != c.want || label == "" {
			t.Errorf("%s → %s %q %v", c.base, got, label, ok)
		}
	}
	w := stateWindow{RangeS: 4 * 3600, ToMs: r4At("2027-01-01 22:00").UnixMilli(), Label: "01/01 18:00–22:00"}
	if bf, _, _, ok := (turnCompare{Baseline: "shift_1140m", BaseWin: w}).window(from, to, r4Loc); !ok || !bf.Equal(r4At("2027-01-01 18:00")) {
		t.Errorf("yazılan taban penceresi okunmadı: %v", bf)
	}
	for _, b := range []string{"", "deploy"} {
		if _, _, _, ok := (turnCompare{Baseline: b}).window(from, to, r4Loc); ok {
			t.Errorf("%q zaman kayması sayıldı", b)
		}
	}
}

func TestRedCompareLineStates(t *testing.T) {
	cur := chstore.OpRED{Calls: 7417, Errors: 82, P95Ms: 39.1, Measured: true}
	line := func(read bool, base, cur chstore.OpRED) string {
		return redCompareLineTR("mongodb", "dün 18–22", read, base, cur)
	}
	wantAll(t, line(true, chstore.OpRED{Calls: 7601, Errors: 44, P95Ms: 25.9}, cur), []string{"(arttı)", "p95", "7.601 → 7.417"}, []string{"hüküm verilemez"})
	wantAll(t, line(true, chstore.OpRED{Calls: 131, P95Ms: 14.2}, cur), []string{"yalnız 131 çağrı", "hüküm verilemez"}, []string{"arttı", "14,2"})
	wantAll(t, line(true, chstore.OpRED{}, cur), []string{"hiç çağrı yok", "verilemez"}, []string{"arttı", "→"})
	wantAll(t, line(false, chstore.OpRED{}, cur), []string{"okunamadı"}, []string{"çağrı yok", "→"})
	wantAll(t, line(true, chstore.OpRED{Calls: 900}, chstore.OpRED{}), []string{"bu pencerede çağrı yok"}, []string{"%0", "azaldı"})
}

func TestOpPrefetchBaseNotes(t *testing.T) {
	at := time.Date(2027, 1, 2, 9, 0, 0, 0, r4Loc)
	p := &opPrefetch{Operation: "POST /apply", loc: r4Loc, prevLabel: "dün aynı saatler", baseNotes: true, prevSpanS: 7200, RangeS: 7200, From: at, To: at.Add(2 * time.Hour),
		Current: chstore.OpRED{Calls: 2000, Errors: 312, P99Ms: 4500, P95Ms: 4000, Measured: true}, Previous: chstore.OpRED{Calls: 1900, Errors: 384, P99Ms: 5977, P95Ms: 5000, Measured: true}}
	wantAll(t, p.summary(), []string{"KISACA:", "azaldı", "%20,2 → %15,6"}, []string{"hüküm verilemez"})
	p.Previous = chstore.OpRED{}
	wantAll(t, p.summary(), []string{"okunamadı"}, []string{"önce %0", "KISACA"})
	p.Previous.Measured = true
	wantAll(t, p.summary(), []string{"hiç çağrı yok"}, []string{"önce %0", "okunamadı"})
	p.Previous.Calls = 12
	wantAll(t, p.summary(), []string{"yalnız 12 çağrı"}, []string{"KISACA"})
	p.baseNotes = false // v1 aynen
	p.Previous = chstore.OpRED{}
	wantAll(t, p.summary(), nil, []string{"NOT: ", "KISACA"})
}

func dbCompareTurn(t *testing.T, q string, prev *ChatContext, now time.Time) (context.Context, *chatStateTurn) {
	t.Helper()
	in := stateResolveIn{Question: q, Now: now, Loc: r4Loc, ArgFill: true}
	if prev != nil {
		in.Prev, in.HasPrior = *prev, true
	}
	r := resolveChatState(in)
	stt := &chatStateTurn{st: &chatContextState{ctx: r.Next}, res: r, loc: r4Loc}
	end := now // okuma penceresi testin saatinden; duvar saatiyle akşamları düşüyordu
	if r.Next.WinToMs > 0 {
		end = time.UnixMilli(r.Next.WinToMs)
	}
	ctx := mcptools.WithAnchor(context.WithValue(context.Background(), cosreV2LoopKey{}, true), end)
	return withChatStateTurn(withViewerLoc(ctx, r4Loc), stt), stt
}

func TestDBCompareReadsBothPeriods(t *testing.T) {
	now := r4At("2027-01-02 17:53")
	type win struct{ from, to time.Time }
	var reads []win
	row := func(calls, errs uint64, p95 float64) mcptools.DBHealthData {
		return mcptools.DBHealthData{Rows: []mcptools.DBHealthRow{{System: "mongodb", Instance: "docs-01", DBName: "docs", Calls: calls, Errors: errs, P95Ms: p95}}}
	}
	dbCompareReadFn = func(_ context.Context, from, to time.Time) (mcptools.DBHealthData, error) {
		reads = append(reads, win{from, to})
		if len(reads)%2 == 1 {
			return row(7417, 82, 39.1), nil
		}
		return row(7601, 44, 25.9), nil
	}
	defer func() { dbCompareReadFn = nil }()
	offered := func(string) bool { return true }
	s := &Server{}
	run := func(q string, prev *ChatContext, focus *chatFocus) (pastedIDRun, *chatStateTurn) {
		reads = nil
		ctx, stt := dbCompareTurn(t, q, prev, now)
		return s.runDBCompare(ctx, func(string, any) {}, subjectPrefetchIn{Question: q, Baseline: stt.res.CompareBaseline, RangeS: stt.st.ctx.RangeS, Focus: focus, WindowStated: stt.windowStated(), Offered: offered}, nil), stt
	}
	r, stt := run("mongodb yavaşlamış dün akşama göre doğru mu", nil, nil)
	if !r.ran || len(reads) != 2 {
		t.Fatalf("kıyas okunmadı: %+v (taban %q)", r, stt.res.CompareBaseline)
	}
	if f := reads[1].from.In(r4Loc); f.Day() != 1 || f.Hour() < 17 {
		t.Errorf("taban dün akşam değil: %v–%v", reads[1].from.In(r4Loc), reads[1].to.In(r4Loc))
	}
	body := r.conv[1].ToolResults[0].Content
	wantAll(t, body, []string{"mongodb", "arttı", "7.601 → 7.417"}, []string{"verilemez"})
	f := stt.focus()
	if f == nil || f.Kind != focusDatabase {
		t.Fatalf("konuşmanın öznesi veritabanı olmadı: %+v", f)
	}
	prev := stt.st.ctx
	prev.UpdatedAt = now.UnixNano()
	r, stt = run("dün akşam demiştim öğlen değil, 18 22 arası ile bak", &prev, f)
	if !r.ran {
		t.Fatalf("düzeltme turu kıyası bırakmış: taban %q", stt.res.CompareBaseline)
	}
	if b := reads[1]; !b.from.Equal(r4At("2027-01-01 18:00")) || !b.to.Equal(r4At("2027-01-01 22:00")) {
		t.Errorf("taban %v–%v", b.from.In(r4Loc), b.to.In(r4Loc))
	}
}

func TestDBCompareText(t *testing.T) {
	d := func(rows ...mcptools.DBHealthRow) mcptools.DBHealthData { return mcptools.DBHealthData{Rows: rows} }
	pg := mcptools.DBHealthRow{System: "postgresql", Instance: "pg-1", DBName: "orders", Calls: 5000, Errors: 10, P95Ms: 20}
	cut := d()
	cut.Truncated = true
	_, a := dbCompareText("postgres düne göre nasıl", "", "b", "dün", d(pg), d(), errors.New("zaman aşımı"))
	wantAll(t, a, []string{"okunamadı"}, []string{"çağrı yok"})
	_, a = dbCompareText("postgres düne göre nasıl", "", "b", "dün", d(pg), cut, nil)
	wantAll(t, a, []string{"okunamadı"}, []string{"hiç çağrı yok"})
	_, a = dbCompareText("postgres düne göre nasıl", "", "b", "dün", d(pg), d(), nil)
	wantAll(t, a, []string{"hiç çağrı yok"}, []string{"okunamadı"})
	if _, a = dbCompareText("veritabanı düne göre nasıl", "", "b", "dün", d(pg), d(pg), nil); a != "" {
		t.Errorf("ad yokken seçildi: %s", a)
	}
}

func TestDBCompareTargetShape(t *testing.T) {
	db := &chatFocus{Kind: focusDatabase, Name: "orders", ID: "postgresql://pg-1/orders"}
	for q, want := range map[string]bool{
		"düne göre yavaşladı mı":            true,
		"en yavaş sorgular düne göre nasıl": false,
		"checkout-api düne göre nasıl":      false,
		"tüm veritabanları düne göre nasıl": true, // tür / ad eşleşmezse metin boş kalır
		"hangi veritabanı düne göre yavaş":  false,
		"veritabanı kıyası nasıl yapılır":   false,
		"kuyruklar düne göre nasıl":         false,
		"bu sayfa düne göre neden yavaş":    false,
		"loglar düne göre arttı mı":         false,
		"dünkü grafiği çiz veritabanı için": false,
	} {
		_, ok := dbCompareTarget(subjectPrefetchIn{Question: q, Baseline: "yesterday", Focus: db, Offered: func(string) bool { return true }})
		if ok != want {
			t.Errorf("%q → %v", q, ok)
		}
	}
}

func TestFleetWorseAsk(t *testing.T) {
	for q, want := range map[string]string{
		"dünden beri en çok kötüleşen 3 servis hangisi, hata oranına göre": "err",
		"en çok kötüleşen servisler":                                       "any",
		"hangi servislerin hata oranı arttı":                               "err",
		"hangi servisler bozuldu":                                          "any",
		"kötüleşmeyen servisler hangileri":                                 "",
		"hata oranı artmayan servisler hangileri":                          "",
		"en çok hata veren servisler":                                      "",
		"checkout-api kötüleşti mi":                                        "",
		"takımımın en çok kötüleşen servisleri hangileri":                  "",
		"servisler neden kötüleşti":                                        "",
	} {
		byErr, ok := fleetWorseAsk(q)
		got := ""
		if ok {
			got = "any"
			if byErr {
				got = "err"
			}
		}
		if got != want {
			t.Errorf("%q → %q, beklenen %q", q, got, want)
		}
	}
	tool, raw, ok := subjectPrefetchPlan(subjectPrefetchIn{Question: "en çok kötüleşen 3 servis hangisi", RangeS: 151200, Offered: func(string) bool { return true }})
	var a map[string]int
	if json.Unmarshal(raw, &a); !ok || tool != "get_correlated_changes" || a["window_s"] != 21600 || a["baseline_s"] != 86400 {
		t.Errorf("%s %s %v", tool, raw, ok)
	}
}

func TestRevisionTokenIsNotAnOperation(t *testing.T) {
	cands := []chstore.CatalogOperation{{Operation: "Navigation: /pod/web-prod-3-r2082", CallCount: 9}, {Operation: "r2077", CallCount: 1}, {Operation: "GET /v1.2.3/items", CallCount: 2}}
	for q, want := range map[string]string{
		"checkout dün r2082 çıktıktan sonra ne yapmış": "", "v1.2.3 sonrası nasıl": "", "1.4.0-rc1 kötü mü": "", "r2077 nasıl": "exact"} {
		if m := matchOperationsIn(q, withoutRevisionTokens(opTokens(q)), cands); m.Kind == "fuzzy" {
			t.Errorf("%q → %+v", q, m)
		}
		if m := matchOperationsIn(q, opTokens(q), cands); want == "exact" && m.Kind != want {
			t.Errorf("tam ad kaçtı: %q → %+v", q, m)
		}
	}
	for _, keep := range []string{"/v1/orders", "FN1234", "order_v2", "reserveStock2", "REV_LIST"} {
		if len(withoutRevisionTokens([]string{keep})) != 1 {
			t.Errorf("%q sürüm sayıldı", keep)
		}
	}
}

func TestEmptyWindowNoteStates(t *testing.T) {
	wantAll(t, emptyWindowNoteTR("01/01 14:29–17:29", "checkout", 0, nil), []string{"hiçbir servisten veri yok", "toplama boşluğu"}, []string{"göndermemiş"})
	wantAll(t, emptyWindowNoteTR("x", "checkout", 3600, nil), []string{"başka servislerden veri var"}, []string{"toplama boşluğu"})
	wantAll(t, emptyWindowNoteTR("x", "checkout", 0, errors.New("zaman aşımı")), []string{"okunamadı"}, []string{"toplama boşluğu", "göndermemiş"})
	w := absWindow{From: r4At("2027-01-02 09:00"), To: r4At("2027-01-02 10:00")}
	got := compareSummaryTR("checkout", []absWindow{w, w}, []aiRED{{Spans: 10, P99Ms: 5}, {Spans: 10, ErrorRate: 2, P99Ms: 5}}, r4Loc)
	if strings.Count(got, "veri var, hata yok") != 1 {
		t.Error(got)
	}
}

func TestVerdictWithoutBaseline(t *testing.T) {
	cur := aiRED{Spans: 5000, ErrorRate: 5.44, P99Ms: 800}
	for _, c := range []struct {
		err  error
		want string
	}{{nil, "önceki dönemde veri yok"}, {errors.New("x"), "önceki dönem okunamadı"}} {
		for _, rate := range []float64{5.44, 2, 0.1} {
			cur.ErrorRate = rate
			l, r, _ := serviceHealthVerdictV2(cur, aiRED{}, nil, c.err, healthverdict.OpenProblems{}, 0)
			wantAll(t, strings.Join(r, "; "), []string{c.want}, []string{"%0,00", "baseline", "puan"})
			if old, _, _ := serviceHealthVerdict(cur, aiRED{}, nil, healthverdict.OpenProblems{}, 0); old != l {
				t.Errorf("seviye değişti: %s → %s", old, l)
			}
		}
	}
	cur.ErrorRate = 5.44
	_, old, _ := serviceHealthVerdict(cur, aiRED{}, nil, healthverdict.OpenProblems{}, 0)
	wantAll(t, strings.Join(old, "; "), []string{"(baseline %0,00)"}, nil) // v1 aynen
	base := aiRED{Spans: 4000, ErrorRate: 1, P99Ms: 700}
	_, a, _ := serviceHealthVerdictV2(cur, base, nil, nil, healthverdict.OpenProblems{}, 0)
	_, b, _ := serviceHealthVerdict(cur, base, nil, healthverdict.OpenProblems{}, 0)
	if strings.Join(a, "") != strings.Join(b, "") {
		t.Errorf("tabanı olan hüküm değişti: %v / %v", a, b)
	}
}
