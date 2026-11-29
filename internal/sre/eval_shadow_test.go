package sre

// eval_shadow_test.go — v0.10.2494 (sre-investigation-audit, gölge kaydı
// onaylı vakalarda ölçülür). SÖZLEŞME:
//   - Bayraksız istek (errorDetail / shadowVerdict / includeUnmapped false)
//     bugünkü koşu çıktısını BAYT BAYT üretir (TestEvalDefaultRunByteIdentical;
//     altın değer bu dilimden ÖNCEKİ kodla üretildi).
//   - Bayraklar tekrar kaydına varyant olarak geçer (canlı ayar değil).
//   - includeUnmapped: eşlenmeyen kategorili vaka GÖLGE-YALNIZ satır olarak
//     tekrar edilir; hiçbir puan paydasına, top-1 / top-3'e girmez.
//   - Gölge özeti SAF toplama (karışıklık tablosu, tavan, eşleşmeyen mesaj payı).

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// evalShadowStore — üç vaka: eşlenen (deploy), eşlenmeyen noise ve data.
func evalShadowStore() (*evalFakeStore, time.Time) {
	st := newEvalFakeStore()
	at := evalT0.Add(-10 * 24 * time.Hour)
	st.cases = []chstore.IncidentCase{
		confirmedCase("p1", "checkout", "deploy", "checkout rev 42 deploy'u", at),
		confirmedCase("p2", "orders", "noise", "beklenen ret", at),
		confirmedCase("p3", "inventory", "data", "SKU boş", at),
	}
	for _, p := range []chstore.Problem{{ID: "p1", Service: "checkout"}, {ID: "p2", Service: "orders"}, {ID: "p3", Service: "inventory"}} {
		p.StartedAt, p.RuleID = at.Add(time.Minute).UnixNano(), "r"
		st.problems[p.ID] = p
	}
	return st, at
}

func doneReplay(pid string, shadow *Shadow) Investigation {
	return Investigation{ProblemID: pid, Kind: KindReplay, State: StateDone, FinishedAt: evalT0.UnixNano(), ShadowVerdict: shadow != nil, Shadow: shadow,
		Hypotheses: []Hypothesis{{Kind: HypDeploy, Category: "deploy", Score: 0.8, Band: BandHigh}},
		Steps:      []Step{{Name: stepSweep, State: StepOK}, {Name: stepPivot, State: StepOK, NoData: true}}}
}

// Altın: v0.10.2493 (73111314d) koduyla üretildi — bayraksız koşu, sonra p1
// tekrarı birleşti. Değişirse varsayılan koşu çıktısı değişmiştir.
const evalDefaultGoldenStart = `{"runId":"edm73hmkvsw00","state":"running","from":1791370800000000000,"to":1792238400000000000,"limit":20,"createdAt":1792238400000000000,"found":3,"cases":[{"caseId":"p:p1","problemId":"p1","displayId":"P-18h9rwa","service":"checkout","category":"deploy","finalCause":"checkout rev 42 deploy'u","startedAt":1791374460000000000,"state":"queued"},{"caseId":"p:p2","problemId":"p2","service":"orders","category":"noise","finalCause":"beklenen ret","startedAt":1791374400000000000,"state":"unmapped","reason":"kategori hipotez türlerine eşlenmiyor: gürültü — gerçek kök neden yok; isabet ölçülemez"},{"caseId":"p:p3","problemId":"p3","service":"inventory","category":"data","finalCause":"SKU boş","startedAt":1791374400000000000,"state":"unmapped","reason":"kategori hipotez türlerine eşlenmiyor: veri sorunu (bozuk / eksik iş verisi) — telemetriden türetilen bir hipotez türü yok"}],"suggestionKnown":true}`

const evalDefaultGoldenMerged = `{"runId":"edm73hmkvsw00","state":"done","from":1791370800000000000,"to":1792238400000000000,"limit":20,"createdAt":1792238400000000000,"finishedAt":1792238400000000000,"found":3,"cases":[{"caseId":"p:p1","problemId":"p1","displayId":"P-18h9rwa","service":"checkout","category":"deploy","finalCause":"checkout rev 42 deploy'u","startedAt":1791374460000000000,"state":"done","top":[{"kind":"deploy","category":"deploy","score":0.8,"band":"yüksek"}],"coverage":{"data":1,"noData":1,"failed":0,"noDataSteps":["pivot"]},"finishedAt":1792238400000000000},{"caseId":"p:p2","problemId":"p2","service":"orders","category":"noise","finalCause":"beklenen ret","startedAt":1791374400000000000,"state":"unmapped","reason":"kategori hipotez türlerine eşlenmiyor: gürültü — gerçek kök neden yok; isabet ölçülemez"},{"caseId":"p:p3","problemId":"p3","service":"inventory","category":"data","finalCause":"SKU boş","startedAt":1791374400000000000,"state":"unmapped","reason":"kategori hipotez türlerine eşlenmiyor: veri sorunu (bozuk / eksik iş verisi) — telemetriden türetilen bir hipotez türü yok"}],"suggestionKnown":true}`

const evalDefaultGoldenScore = `{"cases":3,"pending":0,"unmapped":2,"skipped":0,"errored":0,"noData":0,"scored":1,"top1Hits":1,"top3Hits":1,"top1Acc":1,"top3Acc":1,"entityScored":0,"entityHits":0,"entityAcc":null,"coveragePct":50,"live":{"runs":0,"p50Ms":null,"p90Ms":null},"acceptedSuggestion":0,"independentScored":1,"independentTop1Hits":1,"independentTop3Hits":1,"independentTop1Acc":1,"independentTop3Acc":1}`

func TestEvalDefaultRunByteIdentical(t *testing.T) {
	SetSettings(DefaultSettings())
	defer SetSettings(DefaultSettings())
	st, at := evalShadowStore()
	run, err := StartEvalRun(context.Background(), st, EvalRunRequest{From: at.Add(-time.Hour), To: evalT0, Now: evalT0}, CurrentSettings())
	if err != nil {
		t.Fatal(err)
	}
	body, _ := encodeEvalRun(run)
	if body != evalDefaultGoldenStart {
		t.Errorf("başlangıç koşu satırı değişti:\n%s", body)
	}
	merged := mergeEvalCase(run, doneReplay("p1", nil), evalT0)
	mb, _ := encodeEvalRun(merged)
	if mb != evalDefaultGoldenMerged {
		t.Errorf("birleşmiş koşu satırı değişti:\n%s", mb)
	}
	sb, _ := json.Marshal(ScoreEvalRun(merged, nil))
	if string(sb) != evalDefaultGoldenScore {
		t.Errorf("ölçüler değişti:\n%s", sb)
	}
	rep := st.get(t, chstore.SREReplayKey(run.RunID, "p1"))
	if rep.ErrorDetail || rep.ShadowVerdict || rep.Shadow != nil {
		t.Fatalf("bayraksız tekrar varyantsız olmalı: %+v", rep)
	}
	if n := len(st.rows); n != 1 {
		t.Fatalf("bayraksız koşu yalnız eşlenen vakayı kuyruğa almalı: %d satır", n)
	}
}

func TestEvalShadowFlagsTravelAndShadowOnly(t *testing.T) {
	SetSettings(DefaultSettings()) // canlı ayar KAPALI: varyant yalnız istekten
	defer SetSettings(DefaultSettings())
	st, at := evalShadowStore()
	run, err := StartEvalRun(context.Background(), st, EvalRunRequest{From: at.Add(-time.Hour), To: evalT0, Now: evalT0,
		ErrorDetail: true, ShadowVerdict: true, IncludeUnmapped: true}, CurrentSettings())
	if err != nil {
		t.Fatal(err)
	}
	if !run.ErrorDetail || !run.ShadowVerdict || !run.IncludeUnmapped {
		t.Fatalf("koşu satırı bayrakları taşımalı: %+v", run)
	}
	for _, c := range run.Cases {
		if c.State != StateQueued {
			t.Fatalf("%s kuyruğa girmeli: %s %s", c.ProblemID, c.State, c.Reason)
		}
		if want := c.Category != "deploy"; c.ShadowOnly != want {
			t.Fatalf("%s shadowOnly=%v", c.ProblemID, c.ShadowOnly)
		}
		rep := st.get(t, chstore.SREReplayKey(run.RunID, c.ProblemID))
		if !rep.ErrorDetail || !rep.ShadowVerdict || rep.Kind != KindReplay {
			t.Fatalf("tekrar varyantı: %+v", rep)
		}
	}
	// Biten tekrarlar: üçünde de en olası deploy/yüksek, tavan orta.
	sh := func(class string) *Shadow {
		return &Shadow{MessageClass: class, Matched: map[string][]string{class: {"gizli terim a", "gizli terim b"}}, MessagesInspected: intp(3),
			MessagesUnmatched: intp(1), CappedBand: BandMedium, BandCap: BandMedium, CapReason: "error_detail_no_data",
			Reach: map[string]string{stepPivot: ShadowEmptySource}}
	}
	merged := run
	for _, pid := range []string{"p1", "p2", "p3"} {
		merged = mergeEvalCase(merged, doneReplay(pid, sh(ClassBusinessRule)), evalT0)
	}
	// Puan: gölge-yalnız satırlar paydada yok — aynı koşunun bayraksız
	// hâliyle (p2 / p3 unmapped) top-1 / top-3 / kapsam aynı.
	plain := mergeEvalCase(func() EvalRun {
		r := merged
		r.Cases = append([]EvalCase(nil), merged.Cases...)
		for i := range r.Cases {
			if r.Cases[i].ShadowOnly {
				r.Cases[i] = EvalCase{CaseID: r.Cases[i].CaseID, ProblemID: r.Cases[i].ProblemID, Category: r.Cases[i].Category, State: CaseUnmapped}
			}
		}
		return r
	}(), Investigation{}, evalT0)
	a, b := ScoreEvalRun(merged, nil), ScoreEvalRun(plain, nil)
	if a.ShadowOnly != 2 || a.Unmapped != b.Unmapped || a.Scored != 1 || a.Scored != b.Scored || a.Top1Hits != b.Top1Hits ||
		a.Top3Hits != b.Top3Hits || *a.CoveragePct != *b.CoveragePct || a.NoData != b.NoData || a.Pending != b.Pending {
		t.Fatalf("gölge-yalnız satır paydaya girmemeli:\n%+v\n%+v", a, b)
	}
	for _, c := range merged.Cases {
		if c.ShadowOnly && (evalCaseScored(c) || evalDetOutcome(c) != nil || evalCaseHit(c) != evalHitUnscored) {
			t.Fatalf("karşılaştırma da gölge-yalnızı puanlamamalı: %+v", c)
		}
	}
	// Vaka alanları: terim SAYISI, metin yok.
	c0 := merged.Cases[0]
	if c0.ShadowClass != ClassBusinessRule || c0.ShadowMatched[ClassBusinessRule] != 2 || c0.CappedBand != BandMedium ||
		c0.CapReason != "error_detail_no_data" || c0.ShadowReach[stepPivot] != ShadowEmptySource || *c0.ShadowInspected != 3 || *c0.ShadowUnmatched != 1 {
		t.Fatalf("vaka gölge alanları: %+v", c0.EvalCaseShadow)
	}
	body, _ := encodeEvalRun(merged)
	if strings.Contains(body, "gizli terim") {
		t.Fatal("koşu satırı terim / mesaj metni taşımamalı")
	}
	if a.Shadow == nil || a.Shadow.Cases != 3 || a.Shadow.ShadowOnly != 2 || b.Shadow == nil {
		t.Fatalf("gölge özeti: %+v", a.Shadow)
	}
	// Yeniden koşu: bayrak kapalı → gölge-yalnız satırlar unmapped (dondurulmuş).
	for _, c := range rerunCases(merged, false) {
		if c.ShadowOnly || (c.Category != "deploy" && c.State != CaseUnmapped) {
			t.Fatalf("bayraksız yeniden koşu: %+v", c)
		}
	}
	for _, c := range rerunCases(merged, true) {
		if c.State != StateQueued || c.ShadowOnly != (c.Category != "deploy") {
			t.Fatalf("includeUnmapped yeniden koşu: %+v", c)
		}
	}
}

func TestEvalShadowSummary(t *testing.T) {
	hi := []EvalHyp{{Kind: HypDeploy, Category: "deploy", Band: BandHigh}}
	med := []EvalHyp{{Kind: HypDeploy, Category: "deploy", Band: BandMedium}}
	mk := func(cat, state, class string, top []EvalHyp, capped string, insp, unm int, shadowOnly bool) EvalCase {
		c := EvalCase{Category: cat, State: state, Top: top}
		c.ShadowOnly, c.ShadowClass, c.CappedBand = shadowOnly, class, capped
		if insp > 0 {
			c.ShadowInspected, c.ShadowUnmatched = intp(insp), intp(unm)
		}
		return c
	}
	for _, tc := range []struct {
		name string
		run  EvalRun
		want *EvalShadowSummary
	}{
		{"gölgesiz koşu → nil", EvalRun{Cases: []EvalCase{mk("deploy", StateDone, ClassUnclear, hi, BandMedium, 1, 1, false)}}, nil},
		{"boş gölge koşusu", EvalRun{ShadowVerdict: true}, &EvalShadowSummary{Confusion: map[string]map[string]int{}}},
		{"karışıklık + tavan + boşluk", EvalRun{ShadowVerdict: true, Cases: []EvalCase{
			mk("deploy", StateDone, ClassTechnicalFault, hi, BandMedium, 2, 0, false), // indirildi, etiket tuttu
			mk("dependency", StatePartial, "", hi, BandMedium, 0, 0, false),           // indirildi, etiket tutmadı; not_read
			mk("noise", StateDone, ClassUnclear, hi, BandMedium, 4, 4, true),          // indirildi, gölge-yalnız
			mk("data", StateDone, ClassBusinessRule, hi, BandHigh, 3, 1, true),        // yüksek, indirilmedi
			mk("deploy", StateDone, ClassUnclear, med, BandMedium, 1, 1, false),       // orta: tavan sayılmaz
			mk("deploy", StateQueued, ClassUnclear, hi, BandMedium, 9, 9, false),      // bitmemiş: yok
			mk("deploy", StateError, ClassUnclear, hi, BandMedium, 9, 9, false),       // hata: yok
		}}, &EvalShadowSummary{Cases: 5, ShadowOnly: 2,
			Confusion: map[string]map[string]int{"deploy": {ClassTechnicalFault: 1, ClassUnclear: 1}, "dependency": {ShadowNotRead: 1},
				"noise": {ClassUnclear: 1}, "data": {ClassBusinessRule: 1}},
			Cap:               EvalShadowCap{High: 4, Lowered: 3, LoweredLabelMatched: 1, LoweredLabelMissed: 1, LoweredShadowOnly: 1},
			MessagesInspected: 10, MessagesUnmatched: 6, UnmatchedShare: ratio(6, 10)}},
	} {
		got := evalShadowSummary(tc.run)
		if !reflect.DeepEqual(got, tc.want) {
			gj, _ := json.Marshal(got)
			wj, _ := json.Marshal(tc.want)
			t.Errorf("%s:\n got  %s\n want %s", tc.name, gj, wj)
		}
	}
}

func TestUnmatchedMessagesReplayOnly(t *testing.T) {
	terms := MessageTerms{BusinessRule: []string{"bakiyesi yetersiz"}, TechnicalFault: []string{"503"}}
	texts := []string{"OrderRejected Sipariş reddedildi: hesap bakiyesi yetersiz", "payments yanıtı 503", "Kalite kapısı düştü"}
	if n := unmatchedMessages(texts, terms); n != 1 {
		t.Fatalf("eşleşmeyen: %d", n)
	}
	if n := unmatchedMessages(texts, MessageTerms{}); n != 3 {
		t.Fatalf("boş liste: %d", n)
	}
	inv := &Investigation{Kind: KindReplay, Reach: []ReachEntry{{Source: stepErrors, Status: ReachChecked}},
		Facts: &Facts{Errors: &ErrorFacts{Groups: []ErrorGroup{{Type: "X", Message: "payments yanıtı 503"}, {Type: "Y", Message: "bilinmeyen"}}}}}
	if sh := computeShadow(inv, terms); sh.MessagesUnmatched == nil || *sh.MessagesUnmatched != 1 {
		t.Fatalf("tekrar: eşleşmeyen sayısı yazılmalı: %+v", sh)
	}
	inv.Kind = ""
	if sh := computeShadow(inv, terms); sh.MessagesUnmatched != nil {
		t.Fatalf("canlı kayıt v0.10.2493 ile aynı kalmalı (alan yok): %+v", sh)
	}
}
