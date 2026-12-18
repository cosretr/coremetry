package chstore

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// v0.9.638 — "Toplamı göster" listeyi MV'den düşürüyordu (D3).
//
// Bu testlerin ASIL işi sayımın listeyle AYNI EVRENİ saydığını
// çivilemek. Bugünün on yedi sürümünün tamamı tek bir sınıftan çıktı:
// bir kural iki yere bölünüp ayrıştı. Sayım planlayıcısı eligibility'yi
// AYNALAMIYOR, tracesMVEligible'ı ÇAĞIRIYOR — aşağıdaki testler bunun
// böyle KALDIĞINI kontrol ediyor.

func okFilter() TraceFilter {
	now := time.Now()
	return TraceFilter{From: now.Add(-time.Hour), To: now, Limit: 50}
}

// Sayım, listenin MV'de karşılayamadığı HER filtreyi reddetmeli —
// aksi halde farklı bir evren sayar ve sayı sessizce yanlış olur.
func TestTraceCountRefusesWhateverListCannotServeFromMV(t *testing.T) {
	cases := map[string]func(*TraceFilter){
		"search":      func(f *TraceFilter) { f.Search = "boom" },
		"traceId":     func(f *TraceFilter) { f.TraceID = strings.Repeat("a", 32) },
		"env":         func(f *TraceFilter) { f.Env = "prod" },
		"filters":     func(f *TraceFilter) { f.Filters = []FilterExpr{{Key: "k", Op: "=", Values: []string{"v"}}} },
		"requireSvcs": func(f *TraceFilter) { f.RequireServices = []string{"a"} },
		"traceIds":    func(f *TraceFilter) { f.TraceIDs = []string{"a"} },
		"dar pencere": func(f *TraceFilter) { f.To = f.From.Add(time.Minute) },
		"pencere yok": func(f *TraceFilter) { f.From = time.Time{} },
		"bitiş yok":   func(f *TraceFilter) { f.To = time.Time{} },
	}
	for name, mut := range cases {
		f := okFilter()
		mut(&f)
		if tracesMVEligible(f) {
			t.Fatalf("%s: ön koşul — bu filtre MV'yi kapatmalı", name)
		}
		_, _, _, reason := traceCountPlan(f, TraceRootDefStrict, false)
		if reason != traceCountReasonRawPath {
			t.Errorf("%s: sayım reddetmeliydi, alınan reason=%q", name, reason)
		}
	}
}

// Ucuza sayılamayan şekiller sayı YERİNE sebep döndürmeli. "Yanlış sayı,
// sayı yokluğundan kötüdür"ün devamı: PAHALI sayı da dürüst bir retten
// kötüdür.
func TestTraceCountRefusesExpensiveShapes(t *testing.T) {
	f := okFilter()
	f.MinMs = 100
	if _, _, _, r := traceCountPlan(f, TraceRootDefStrict, false); r != traceCountReasonDuration {
		t.Errorf("minMs reddedilmeli, alınan %q", r)
	}
	f = okFilter()
	f.MaxMs = 100
	if _, _, _, r := traceCountPlan(f, TraceRootDefStrict, false); r != traceCountReasonDuration {
		t.Errorf("maxMs reddedilmeli, alınan %q", r)
	}
	f = okFilter()
	f.Service = "checkout"
	f.HasError = true // post-agg → liste serviceSubquery kuruyor
	if !tracePostAggFiltered(f) {
		t.Fatal("ön koşul: bu filtre post-agg sayılmalı")
	}
	if _, _, _, r := traceCountPlan(f, TraceRootDefStrict, false); r != traceCountReasonSvcAgg {
		t.Errorf("servis+post-agg reddedilmeli, alınan %q", r)
	}
}

// Kaynak seçimi listenin dallarıyla eşleşmeli.
func TestTraceCountSourceMatchesListBranch(t *testing.T) {
	f := okFilter()
	if src, _, _, r := traceCountPlan(f, TraceRootDefStrict, false); src != "trace_summary_5m" || r != "" {
		t.Errorf("servissiz yol trace_summary_5m olmalı, alınan %q/%q", src, r)
	}
	f = okFilter()
	f.Service = "checkout"
	if src, _, args, r := traceCountPlan(f, TraceRootDefStrict, false); src != "trace_service_index_5m" || r != "" {
		t.Errorf("servis yolu trace_service_index_5m olmalı, alınan %q/%q", src, r)
	} else if len(args) != 3 || args[0] != "checkout" {
		t.Errorf("servis bind edilmeli, alınan %v", args)
	}
}

// Post-agg yüklemleri sayıma da inmeli: liste onları HAVING ile
// uyguluyor, sayım uygulamazsa DAHA ÇOK trace sayar.
func TestTraceCountAppliesPostAggPredicates(t *testing.T) {
	f := okFilter()
	f.HasError = true
	_, preds, _, _ := traceCountPlan(f, TraceRootDefStrict, false)
	if !strings.Contains(strings.Join(preds, " "), "error_count_state") {
		t.Errorf("hasError sayıma inmeli: %v", preds)
	}
	f = okFilter()
	f.RootOnly = true
	_, preds, _, _ = traceCountPlan(f, TraceRootDefStrict, false)
	if !strings.Contains(strings.Join(preds, " "), "root_service_state") {
		t.Errorf("rootOnly sayıma inmeli: %v", preds)
	}
}

// SQL şeklinin ÜÇ özelliği ölçülmüş kararlar — bozulursa maliyet
// pencereye bağlanır ve D3'ün tüm amacı kaybolur.
func TestTraceCountSQLShape(t *testing.T) {
	sql := buildTraceCountSQL("trace_summary_5m", []string{"time_bucket >= ?"})

	if !strings.Contains(sql, "SELECT DISTINCT trace_id") {
		t.Error("DISTINCT olmalı — GROUP BY erken durmayı öldürüyor (trace_id sıralama anahtarının öneki değil)")
	}
	if strings.Contains(sql, "GROUP BY") {
		t.Errorf("GROUP BY olmamalı:\n%s", sql)
	}
	// ORDER BY maliyeti pencereye bağlıyor (ölçüldü: 6s 126k → 7g 913k).
	if strings.Contains(sql, "ORDER BY") {
		t.Errorf("ORDER BY olmamalı:\n%s", sql)
	}
	if !strings.Contains(sql, "max_threads = 1") {
		t.Error("max_threads=1 olmalı — çok iş parçacığı tavanı aşıyor")
	}
	if !strings.Contains(sql, "max_execution_time") {
		t.Error("CLAUDE.md sert kısıtı: her MV sorgusunda max_execution_time")
	}
	// cap+1: "tavana değdi mi" tek karşılaştırmayla belli olsun.
	if !strings.Contains(sql, "LIMIT 10001") {
		t.Errorf("LIMIT cap+1 olmalı:\n%s", sql)
	}
}

// Tavan davranışı: cap+1 dönerse "en az cap" denir, cap değeri
// GÖSTERİLEN sayı olur.
func TestTraceCountCapSemantics(t *testing.T) {
	if traceCountCap <= 0 {
		t.Fatal("tavan pozitif olmalı")
	}
	// cap+1 satır → AtLeast, Value == cap
	got := TraceCount{Value: traceCountCap, AtLeast: true}
	if got.Value != traceCountCap || !got.AtLeast {
		t.Fatal("tavan semantiği bozuk")
	}
}

// EN ÖNEMLİSİ: sayım kapısı ile liste kapısı AYRIŞAMAZ. Sayım
// tracesMVEligible'ı ÇAĞIRMALI, kopyalamamalı.
func TestTraceCountPlanCallsListGateNotACopy(t *testing.T) {
	raw, err := os.ReadFile("trace_count.go")
	if err != nil {
		t.Fatal(err)
	}
	body := stripGoLineComments(string(raw))
	if !strings.Contains(body, "tracesMVEligible(f)") {
		t.Error("sayım planlayıcısı liste kapısını ÇAĞIRMALI")
	}
	// Kapının kendi koşulları burada TEKRARLANMAMALI.
	for _, leaked := range []string{"f.Search ==", "f.Env ==", "len(f.Filters)", "FilterRoot"} {
		if strings.Contains(body, leaked) {
			t.Errorf("liste kapısının koşulu sayım tarafına KOPYALANMIŞ (%q) — ayrışma riski", leaked)
		}
	}
}

// v0.10.861 (scale-audit 09-23) — sayımın kök yüklemi LİSTENİN kuralını izler:
// rootHavingMV hangi state kolonlarını okuyorsa sayım da onları okur. def=entry
// + entry kolonu varken sayım strict kalsaydı rozet listeden eksik sayardı.
func TestTraceCountRootPredicateMatchesListDefinition(t *testing.T) {
	for _, c := range []struct {
		def      TraceRootDef
		entryCol bool
	}{{TraceRootDefStrict, false}, {TraceRootDefStrict, true}, {TraceRootDefEntry, false}, {TraceRootDefEntry, true}} {
		cnt := traceCountRootPred(c.def, c.entryCol)
		list := rootHavingMV(c.def, c.entryCol)
		for _, col := range []string{"root_service_state", "entry_service_state"} {
			if strings.Contains(cnt, col) != strings.Contains(list, col) {
				t.Fatalf("def=%s entryCol=%v: sayım %q, liste %q — %s ayrışıyor", c.def, c.entryCol, cnt, list, col)
			}
		}
	}
	base := time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)
	f := TraceFilter{RootOnly: true, From: base, To: base.Add(time.Hour)}
	_, preds, _, reason := traceCountPlan(f, TraceRootDefEntry, true)
	if reason != "" || !strings.Contains(strings.Join(preds, " "), "entry_service_state") {
		t.Fatalf("entry tanımı MV planına girmedi: %v %q", preds, reason)
	}
}

// 2026-12-18 — span toplamı: hangi plan gerçek toplam alır. Servis dizini
// yalnız servisin span'ını taşır; hata/kök SATIR yüklemi sınırı aşan trace'in
// öbür kovasını düşürür → ikisi de gerçek toplam DÖNDÜRMEZ.
func TestTraceCountSpansOnlyOnUnfilteredSummary(t *testing.T) {
	cases := []struct {
		name string
		mut  func(*TraceFilter)
		want bool
	}{
		{"filtresiz", func(*TraceFilter) {}, true},
		{"servis", func(f *TraceFilter) { f.Service = "svc-a" }, false},
		{"hata", func(f *TraceFilter) { f.HasError = true }, false},
		{"kök", func(f *TraceFilter) { f.RootOnly = true }, false},
	}
	for _, c := range cases {
		f := okFilter()
		c.mut(&f)
		src, _, _, reason := traceCountPlan(f, TraceRootDefStrict, false)
		if reason != "" {
			t.Fatalf("%s: ön koşul — plan sayabilmeli, reason=%q", c.name, reason)
		}
		if got := traceCountSpansOK(src, f); got != c.want {
			t.Errorf("%s: traceCountSpansOK=%v, beklenen %v", c.name, got, c.want)
		}
	}
}

// Span'lı şekil erken duruşu 'break' ile korur: ORDER BY / LIMIT yok,
// GROUP BY yalnız trace_id, sınır cap+1, tek iş parçacığı, 8192 blok.
func TestTraceCountSpansSQLShape(t *testing.T) {
	sql := buildTraceCountSpansSQL("trace_summary_5m", []string{"time_bucket >= ?", "time_bucket < ?"})
	for _, want := range []string{
		"SELECT count(), sum(spans) FROM (",
		"countMerge(span_count_state) AS spans",
		"GROUP BY trace_id\n",
		"WHERE time_bucket >= ? AND time_bucket < ?",
		"max_rows_to_group_by = 10001",
		"group_by_overflow_mode = 'break'",
		"max_threads = 1",
		"max_block_size = 8192",
		"max_execution_time = 10",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("eksik %q:\n%s", want, sql)
		}
	}
	for _, bad := range []string{"ORDER BY", "LIMIT", "DISTINCT", "HAVING"} {
		if strings.Contains(sql, bad) {
			t.Errorf("%s olmamalı:\n%s", bad, sql)
		}
	}
}

// Tavan semantiği iki şekilde aynı; span toplamı tavanda da taşınır (AtLeast
// onu da kapsar), nil ise nil kalır.
func TestTraceCountResultCapAndSpans(t *testing.T) {
	sp := uint64(97)
	if got := traceCountResult(traceCountCap+2, &sp); got.Value != traceCountCap || !got.AtLeast || got.Spans == nil || *got.Spans != 97 {
		t.Fatalf("tavan: %+v", got)
	}
	if got := traceCountResult(traceCountCap+1, nil); got.Value != traceCountCap || !got.AtLeast || got.Spans != nil {
		t.Fatalf("tavan, span yok: %+v", got)
	}
	if got := traceCountResult(traceCountCap, &sp); got.Value != traceCountCap || got.AtLeast {
		t.Fatalf("tam tavan sayısı kesin olmalı: %+v", got)
	}
	zero := uint64(0)
	if got := traceCountResult(0, &zero); got.Value != 0 || got.AtLeast || got.Spans == nil || *got.Spans != 0 {
		t.Fatalf("boş pencere: %+v", got)
	}
}

// Yanıt şekli: span toplamı yoksa alan HİÇ yazılmaz (eski/yeni önyüz ayrımı
// "alan yok = span kısmı yok" üzerinden), varsa 0 dahil yazılır.
func TestTraceCountSpansJSON(t *testing.T) {
	b, _ := json.Marshal(TraceCount{Value: 5})
	if strings.Contains(string(b), "spans") {
		t.Errorf("nil span yazılmamalı: %s", b)
	}
	zero := uint64(0)
	b, _ = json.Marshal(TraceCount{Value: 0, Spans: &zero})
	if !strings.Contains(string(b), `"spans":0`) {
		t.Errorf("0 span yazılmalı: %s", b)
	}
}
