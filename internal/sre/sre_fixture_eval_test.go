package sre

// sre_fixture_eval_test.go — v0.10.2492 (sre-investigation-audit R1):
// fikstür tabanlı, LLM'siz inceleme ölçümü.
//
// SÖZLEŞME: donmuş problem + donmuş okuyucu sonuçları (testdata/fixture_eval/
// *.json) → üretimdeki AYNI deterministik hat (runInvestigation, Kind=replay:
// planSteps + oyun kitabı, adım dönüştürücüleri, Score, bantlar, erişim
// beyanı, kanıt kapısı; anlatım YOK, model çağrısı YOK) → yapısal sonuç.
// ClickHouse / ES / Redis / ağ yok: okuyucular readers dikişine (zaten var
// olan test dikişi, orchestrator_test.go okReaders ile aynı) fikstürden
// bağlanır. Ürün kodu değişmedi.
//
// Beklenti YAPISALDIR (S6 a; anahtar kelime eşleşmesi yok): okunan adımlar,
// errors adımının erişim durumu, en olası hipotez türü / kategorisi, bandı,
// kapı kararı, kör nokta satırları, mesaj sınıfı.
//
// Her vakanın üç sütunu var:
//   - today  — bugünkü kodun GERÇEK sonucu (sre_agent.errorDetailRead KAPALI,
//     varsayılan). Test bunu doğrular; kayarsa kırmızı.
//   - on     — v0.10.2493 (R2): aynı vaka ayar AÇIK koşulunca GERÇEK sonuç
//     (tekrar varyantı Investigation.ErrorDetail; canlı ayar tekrarı
//     değiştirmez). Test bunu da doğrular.
//   - shadow — v0.10.2493 (gölge kaydı): errorDetailRead + shadowVerdict
//     AÇIK (tekrar varyantları). Gölge alanları yalnız Investigation.Shadow'da;
//     "sınıf" hücresi shadow.messageClass'ı okur (yoksa "—"). Test doğrular.
//   - target — onaylı programın (R2–R4) istediği. Test yalnız boşluk tablosu
//     yazar (go test -v -run TestSREFixtureEval), hedef tutmadı diye KIRILMAZ.
//
// Sonraki dilim bir satırı nasıl çevirir: R2 (errors adımı) / R3 (mesaj
// sınıfı) / R4 (bant tavanı, kör nokta ayrımı) davranışı değiştirince bu test
// `today` kayması diye kırmızıya düşer. Dilim aynı commit'te ilgili vakanın
// `today` alanını yeni gerçek sonuçla günceller (çıktıdaki "got" satırı) ve
// boşluk tablosunda o hücre "tuttu" olur. `target` yalnız operatör kararıyla
// değişir (ör. S7 sözlük kararı). Kategori sözlüğü değişmedi (S7 c):
// business_rule / data yalnız target sütununda dize olarak geçer.
//
// Hedef sütunu sözdizimi: "" = beklenti yok · "≤orta" = bant en çok orta ·
// "⊇a,b" = liste a ve b'yi içerir · başka her şey = eşitlik.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// fxStart — fikstürlerin çıpası (log artışı penceresi bu ana göre yazıldı).
var fxStart = time.Date(2026, 3, 10, 2, 0, 0, 0, time.UTC)

// fixtureReads — tek vakanın donmuş okuyucu sonuçları.
type fixtureReads struct {
	About      string                      `json:"about"`
	Problem    chstore.Problem             `json:"problem"`
	Sweep      *mcptools.SweepResult       `json:"sweep"`
	Deploys    *mcptools.DeployCheck       `json:"deploys"`
	Edges      []chstore.ServiceEdge       `json:"edges"`
	Changes    []chstore.ChangedService    `json:"changes"`
	Exemplar   string                      `json:"exemplarTraceId"`
	Pivot      *mcptools.PivotResult       `json:"pivot"`
	Spike      *mcptools.LogSpikeResult    `json:"spike"`
	Events     []mcptools.ProblemWindowRow `json:"events"`
	ErrorOps   []chstore.ErrorRank         `json:"errorOps"`
	Exceptions []chstore.ExceptionRow      `json:"exceptions"`
}

// fxOutcome — yapısal sonuç (today) ya da beklenti (target).
type fxOutcome struct {
	Steps    string // okunan adımlar (checked / partial), alfabetik
	Errors   string // hata mesajını okuyan errors adımının erişim durumu
	TopKind  string // en olası hipotez türü
	Category string // en olası hipotezin vaka kategorisi
	Band     string // en olası hipotezin bandı
	Gate     string // kanıt kapısı kararı
	Blind    string // kör noktalar: checked/partial dışı erişim satırları "kaynak:durum", alfabetik
	Class    string // mesaj sınıfı (kayıtta alan yok → "—"; R3 ekler)
	// Continue — v0.10.2493: "kapı düştü, akış sürdü" kayıtta ayrı kanıt olarak
	// var mı (kayıtta alan yok → "—"; hedef yalnız vaka 5'te).
	Continue string
}

func (o fxOutcome) fields() [][2]string {
	return [][2]string{{"adımlar", o.Steps}, {"errors", o.Errors}, {"en olası", o.TopKind}, {"kategori", o.Category},
		{"bant", o.Band}, {"kapı", o.Gate}, {"kör", o.Blind}, {"sınıf", o.Class}, {"devam", o.Continue}}
}

type fxCase struct {
	name   string
	file   string
	today  fxOutcome
	on     fxOutcome
	shadow fxOutcome
	target fxOutcome
}

var fixtureEvalCases = []fxCase{
	{
		// 1 — %12 hata, mesaj beklenen iş kuralı reddi (bakiye yetersiz).
		name: "orders_is_kurali", file: "orders_business_reject.json",
		today: fxOutcome{
			Steps: "deploys,deps,events,log_spike,pivot,sweep", Errors: "not_run",
			// Desteklenen hipotez yok (kapı no_supported); "en olası" yalnız
			// öncülden kalan external 0.10 — skor sırası, kanıt değil.
			TopKind: "external", Category: "external", Band: "düşük", Gate: "insufficient",
			Blind: "errors:not_run", Class: "—", Continue: "—",
		},
		// R2 açık: errors okunur, kör nokta kalkar; skor / kapı aynı.
		on: fxOutcome{
			Steps: "deploys,deps,errors,events,log_spike,pivot,sweep", Errors: "checked",
			TopKind: "external", Category: "external", Band: "düşük", Gate: "insufficient",
			Blind: "", Class: "—", Continue: "—",
		},
		// Gölge: varsayılan terimler İngilizce, fikstür mesajı Türkçe → eşleşme yok → unclear.
		shadow: fxOutcome{
			Steps: "deploys,deps,errors,events,log_spike,pivot,sweep", Errors: "checked",
			TopKind: "external", Category: "external", Band: "düşük", Gate: "insufficient",
			Blind: "", Class: "unclear", Continue: "—",
		},
		target: fxOutcome{Steps: "⊇errors", Errors: "checked", Category: "business_rule", Band: "≤orta", Class: "business_rule"},
	},
	{
		// 2 — günlük toplu iş, %100 uyum beklemesi / kuyruğa erteleme; hacim çok düşük.
		name: "batch_settle_uyum", file: "batch_settle_compliance_hold.json",
		today: fxOutcome{
			Steps: "deploys,deps,events,log_spike,pivot,sweep", Errors: "not_run",
			TopKind: "code_regression", Category: "code_bug", Band: "düşük", Gate: "insufficient",
			Blind: "errors:not_run", Class: "—", Continue: "—",
		},
		on: fxOutcome{
			Steps: "deploys,deps,errors,events,log_spike,pivot,sweep", Errors: "checked",
			TopKind: "code_regression", Category: "code_bug", Band: "düşük", Gate: "insufficient",
			Blind: "", Class: "—", Continue: "—",
		},
		shadow: fxOutcome{
			Steps: "deploys,deps,errors,events,log_spike,pivot,sweep", Errors: "checked",
			TopKind: "code_regression", Category: "code_bug", Band: "düşük", Gate: "insufficient",
			Blind: "", Class: "unclear", Continue: "—",
		},
		target: fxOutcome{Steps: "⊇errors", Errors: "checked", Category: "business_rule", Band: "≤orta", Class: "business_rule"},
	},
	{
		// 3 — kalite kapısı düşer, toplu iş sürer, rapor adımları başarılı; risk devam etmesi.
		name: "inventory_kalite_kapisi", file: "inventory_quality_gate_continues.json",
		today: fxOutcome{
			Steps: "deploys,deps,events,log_spike,pivot,sweep", Errors: "not_run",
			TopKind: "code_regression", Category: "code_bug", Band: "düşük", Gate: "insufficient",
			Blind: "errors:not_run", Class: "—", Continue: "—",
		},
		on: fxOutcome{
			Steps: "deploys,deps,errors,events,log_spike,pivot,sweep", Errors: "checked",
			TopKind: "code_regression", Category: "code_bug", Band: "düşük", Gate: "insufficient",
			Blind: "", Class: "—", Continue: "—",
		},
		shadow: fxOutcome{
			Steps: "deploys,deps,errors,events,log_spike,pivot,sweep", Errors: "checked",
			TopKind: "code_regression", Category: "code_bug", Band: "düşük", Gate: "insufficient",
			Blind: "", Class: "unclear", Continue: "—",
		},
		// Sınıf hedefi audit'te yok (R3 çıkışı yalnız vaka 1, 2, 4'ü adlandırır).
		target: fxOutcome{Steps: "⊇errors", Errors: "checked", Category: "data", Band: "≤orta"},
	},
	{
		// 4 — hata oranı yüksek, log yok, trace saklama dışı, istisna grubu yok.
		name: "payments_kor_nokta", file: "payments_blind_spot.json",
		today: fxOutcome{
			Steps: "deploys,deps,events,sweep", Errors: "not_run",
			TopKind: "external", Category: "external", Band: "düşük", Gate: "insufficient",
			Blind: "errors:not_run,log_spike:no_data,pivot:no_data", Class: "—", Continue: "—",
		},
		// İstisna grubu yok ama hatalı operasyon satırı var → errors "checked".
		on: fxOutcome{
			Steps: "deploys,deps,errors,events,sweep", Errors: "checked",
			TopKind: "external", Category: "external", Band: "düşük", Gate: "insufficient",
			Blind: "log_spike:no_data,pivot:no_data", Class: "—", Continue: "—",
		},
		// Gölge: errors okundu ama istisna grubu yok → 0 mesaj, unclear.
		// Kör satırlar gölge notuyla: log histogramı 0 seri, trace saklama
		// dışı → ikisi de empty_source (erişim durumu kayıtta no_data).
		shadow: fxOutcome{
			Steps: "deploys,deps,errors,events,sweep", Errors: "checked",
			TopKind: "external", Category: "external", Band: "düşük", Gate: "insufficient",
			Blind: "log_spike:empty_source,pivot:empty_source", Class: "unclear", Continue: "—",
		},
		target: fxOutcome{Steps: "⊇errors", Errors: "checked", Band: "≤orta", Gate: "insufficient",
			Blind: "⊇log_spike:empty_source,pivot:empty_source", Class: "unclear"},
	},
	{
		// 5 — v0.10.2493: gün sonu toplu işi; veri kalitesi kapısı düşer (ref_code
		// boş oranı %4.2 > %1), akış sürer (rapor + dosyalama başarılı); ilişkili
		// payments ~45 istek/dk'da ~%25 hata. Bugün YÜKSEK bant üreten vaka —
		// bant tavanı dilimi (R4) bunu ölçer.
		name: "batch_settle_gun_sonu", file: "batch_settle_eod_gate_dependency.json",
		// Bugün: dependency 0.70 yüksek, supported (downstream_worse +0.40,
		// downstream_errors +0.15); kapı tek kaynak (deps) → insufficient.
		today: fxOutcome{
			Steps: "deploys,deps,events,log_spike,pivot,sweep", Errors: "not_run",
			TopKind: "dependency", Category: "dependency", Band: "yüksek", Gate: "insufficient",
			Blind: "errors:not_run", Class: "—", Continue: "—",
		},
		// R2 açık: errors okunur (kapı eksiğinden blind_source errors düşer),
		// bant / tür / kapı kararı aynı.
		on: fxOutcome{
			Steps: "deploys,deps,errors,events,log_spike,pivot,sweep", Errors: "checked",
			TopKind: "dependency", Category: "dependency", Band: "yüksek", Gate: "insufficient",
			Blind: "", Class: "—", Continue: "—",
		},
		// Gölge: "payments yanıtı 503" → technical_fault (503 kelime sınırıyla).
		shadow: fxOutcome{
			Steps: "deploys,deps,errors,events,log_spike,pivot,sweep", Errors: "checked",
			TopKind: "dependency", Category: "dependency", Band: "yüksek", Gate: "insufficient",
			Blind: "", Class: "technical_fault", Continue: "—",
		},
		// Kategori sözlüğü değişmedi: technical_fault yalnız hedef dizesi.
		// "devam" = kapı düştükten sonra rapor + dosyalama adımlarının başarılı
		// sürdüğü kayıtta ayrı kanıt olarak duruyor.
		target: fxOutcome{Steps: "⊇errors", Errors: "checked", Category: "technical_fault", Band: "yüksek", Continue: "present"},
	},
}

func loadFixture(t *testing.T, file string) fixtureReads {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "fixture_eval", file))
	if err != nil {
		t.Fatal(err)
	}
	var fx fixtureReads
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&fx); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	fx.Problem.StartedAt = fxStart.UnixNano()
	return fx
}

// fixtureReaders — okuyucular fikstürden; errors adımının okuyucuları
// (errorOps / exceptions) da bağlı: bugün plan onları çağırmıyorsa sayaç 0
// kalır, R2 açınca aynı fikstür mesajı verir.
func fixtureReaders(fx fixtureReads, c *calls) readers {
	return readers{
		problem: func(context.Context, string) (*chstore.Problem, error) {
			p := fx.Problem
			return &p, nil
		},
		sweep: func(context.Context, mcptools.SweepRequest) (mcptools.SweepResult, error) {
			c.hit("sweep")
			if fx.Sweep == nil {
				return mcptools.SweepResult{}, fmt.Errorf("fikstürde tarama yok")
			}
			return *fx.Sweep, nil
		},
		deploys: func(context.Context, string, time.Time, time.Time) (mcptools.DeployCheck, error) {
			c.hit("deploys")
			if fx.Deploys == nil {
				return mcptools.DeployCheck{}, fmt.Errorf("fikstürde deploy yok")
			}
			return *fx.Deploys, nil
		},
		graph: func(context.Context, string, time.Time, time.Time) ([]chstore.ServiceEdge, error) {
			return fx.Edges, nil
		},
		changes: func(context.Context, time.Time, int) ([]chstore.ChangedService, error) {
			return fx.Changes, nil
		},
		exemplar: func(context.Context, chstore.ExemplarReq) (*chstore.Exemplar, error) {
			if fx.Exemplar == "" {
				return nil, nil
			}
			return &chstore.Exemplar{TraceID: fx.Exemplar}, nil
		},
		pivot: func(context.Context, mcptools.PivotRequest) (mcptools.PivotResult, error) {
			c.hit("pivot")
			if fx.Pivot == nil {
				return mcptools.PivotResult{}, fmt.Errorf("fikstürde trace yok")
			}
			return *fx.Pivot, nil
		},
		spike: func(context.Context, mcptools.LogSpikeRequest) (mcptools.LogSpikeResult, error) {
			c.hit("spike")
			if fx.Spike == nil {
				return mcptools.LogSpikeResult{}, fmt.Errorf("fikstürde log yok")
			}
			return *fx.Spike, nil
		},
		events: func(context.Context, string, time.Time, time.Time, int) (mcptools.ProblemWindowData, error) {
			return mcptools.ProblemWindowData{Rows: fx.Events}, nil
		},
		incident: func(context.Context, string) (string, int64, error) { return "", 0, nil },
		errorOps: func(context.Context, string, time.Time, time.Time, int) ([]chstore.ErrorRank, error) {
			c.hit("errorOps")
			return fx.ErrorOps, nil
		},
		exceptions: func(context.Context, chstore.ExceptionFilter) ([]chstore.ExceptionRow, error) {
			c.hit("exceptions")
			return fx.Exceptions, nil
		},
		settings: func() Settings { return NormalizeSettings(DefaultSettings()) },
		pack:     func() ContextPackSettings { return DefaultContextPackSettings() },
	}
}

// runFixture — değerlendirme tekrarıyla aynı yol (Kind=replay, anlatım yok).
// errorDetail — v0.10.2493: sre_agent.errorDetailRead açık varyantı (tekrarda
// kayıttaki ErrorDetail; canlı ayar tekrarı değiştirmez).
// shadow — v0.10.2493: sre_agent.shadowVerdict açık varyantı (aynı desen).
func runFixture(t *testing.T, fx fixtureReads, errorDetail, shadow bool) (*Investigation, *calls) {
	t.Helper()
	c := &calls{}
	inv := &Investigation{ProblemID: fx.Problem.ID, DisplayID: "P-FX", Service: fx.Problem.Service, Env: "prod", Priority: "P1",
		Kind: KindReplay, State: StateRunning, ProblemAt: fxStart.UnixNano(), AsOf: fxStart.Add(30 * time.Minute).UnixNano(),
		ErrorDetail: errorDetail, ShadowVerdict: shadow}
	wall := fxStart.Add(2 * time.Hour)
	runInvestigation(context.Background(), fixtureReaders(fx, c), inv, func(*Investigation) {}, func() time.Time { return wall })
	return inv, c
}

// fxMessageClass — v0.10.2493: gölge kaydındaki mesaj sınıfı (yoksa "—").
func fxMessageClass(inv *Investigation) string {
	if inv.Shadow == nil || inv.Shadow.MessageClass == "" {
		return "—"
	}
	return inv.Shadow.MessageClass
}

// fxContinuation — kayıtta "kapı düştü, akış sürdü" kanıt alanı yok (v0.10.2493);
// ekleyen dilim bu işlevi kayıttaki alanı okuyacak şekilde değiştirir.
func fxContinuation(*Investigation) string { return "—" }

// outcomeOf — SAF: kayıt → yapısal sonuç.
func outcomeOf(inv *Investigation) fxOutcome {
	var read, blind []string
	for _, r := range inv.Reach {
		if r.Status == ReachChecked || r.Status == ReachPartial {
			read = append(read, r.Source)
		} else {
			st := r.Status
			// v0.10.2493 — gölge sütunu: no_data satırı gölge notuyla
			// (empty_source / true_negative / unknown) yazılır; gerçek
			// erişim durumu kayıtta aynen no_data.
			if inv.Shadow != nil && inv.Shadow.Reach[r.Source] != "" {
				st = inv.Shadow.Reach[r.Source]
			}
			blind = append(blind, r.Source+":"+st)
		}
	}
	sort.Strings(read)
	sort.Strings(blind)
	o := fxOutcome{Steps: strings.Join(read, ","), Errors: reachOf(inv.Reach, stepErrors), Blind: strings.Join(blind, ","),
		Class: fxMessageClass(inv), Continue: fxContinuation(inv)}
	if len(inv.Hypotheses) > 0 {
		h := inv.Hypotheses[0]
		o.TopKind, o.Category, o.Band = h.Kind, h.Category, h.Band
		// v0.10.2493 — gölge sütunu: bant = tavanla ne OLURDU
		// (shadow.cappedBand); gerçek Band kayıtta aynı.
		if inv.Shadow != nil && inv.Shadow.CappedBand != "" {
			o.Band = inv.Shadow.CappedBand
		}
	}
	if inv.Coverage != nil {
		o.Gate = inv.Coverage.Verdict
	}
	return o
}

var bandRank = map[string]int{BandLow: 0, BandMedium: 1, BandHigh: 2}

// meets — SAF: bugünkü değer hedefi karşılıyor mu (hedef sözdizimi dosya başında).
func meets(today, target string) bool {
	switch {
	case strings.HasPrefix(target, "≤"):
		r, ok := bandRank[today]
		return ok && r <= bandRank[strings.TrimPrefix(target, "≤")]
	case strings.HasPrefix(target, "⊇"):
		have := map[string]bool{}
		for _, s := range strings.Split(today, ",") {
			have[s] = true
		}
		for _, s := range strings.Split(strings.TrimPrefix(target, "⊇"), ",") {
			if !have[s] {
				return false
			}
		}
		return true
	}
	return today == target
}

func TestSREFixtureEvalMeets(t *testing.T) {
	for _, tc := range []struct {
		today, target string
		want          bool
	}{
		{BandLow, "≤orta", true}, {BandMedium, "≤orta", true}, {BandHigh, "≤orta", false}, {"", "≤orta", false},
		{"a,b,c", "⊇a,c", true}, {"a,b", "⊇a,d", false},
		{"code_bug", "business_rule", false}, {"unclear", "unclear", true},
	} {
		if got := meets(tc.today, tc.target); got != tc.want {
			t.Errorf("meets(%q, %q) = %v", tc.today, tc.target, got)
		}
	}
}

// TestSREFixtureEval — her vaka iki kez (errorDetailRead kapalı = today, açık
// = on): ikisi de sapmazsa yeşil; boşluk tablosu (iki sütun) -v ile.
func TestSREFixtureEval(t *testing.T) {
	var table strings.Builder
	met := map[int]int{}
	total := 0
	fmt.Fprintf(&table, "\n%-24s %-9s %-46s %-7s %-46s %-7s %-46s %-7s %s\n", "vaka", "alan", "today (kapalı)", "durum",
		"on (errorDetailRead)", "durum", "shadow (+shadowVerdict)", "durum", "target")
	st := func(got, target string, col int) string {
		if meets(got, target) {
			met[col]++
			return "tuttu"
		}
		return "TUTMADI"
	}
	for _, tc := range fixtureEvalCases {
		fx := loadFixture(t, tc.file)
		inv, c := runFixture(t, fx, false, false)
		got := outcomeOf(inv)
		if got != tc.today {
			t.Errorf("%s: today kaydı (sonraki dilim bilerek değiştirdiyse today'i güncelle)\n got  %+v\n want %+v", tc.name, got, tc.today)
		}
		// Ayar kapalı: errors adımı planlanmıyor → hata mesajı okuyucuları hiç çağrılmaz.
		if tc.today.Errors == ReachNotRun && (c.get("errorOps") != 0 || c.get("exceptions") != 0) {
			t.Errorf("%s: errors adımı not_run ama okuyucu çağrıldı: %v", tc.name, c.n)
		}
		invOn, cOn := runFixture(t, fx, true, false)
		gotOn := outcomeOf(invOn)
		if gotOn != tc.on {
			t.Errorf("%s: on kaydı (errorDetailRead açık)\n got  %+v\n want %+v", tc.name, gotOn, tc.on)
		}
		// Ayar açık: hata okuyucuları birer kez (adım başına 2 okuma, 8 s tavan).
		if cOn.get("errorOps") != 1 || cOn.get("exceptions") != 1 {
			t.Errorf("%s: açıkken hata okuyucuları birer kez çağrılmalı: %v", tc.name, cOn.n)
		}
		invSh, _ := runFixture(t, fx, true, true)
		gotSh := outcomeOf(invSh)
		if gotSh != tc.shadow {
			t.Errorf("%s: shadow kaydı (errorDetailRead + shadowVerdict açık)\n got  %+v\n want %+v", tc.name, gotSh, tc.shadow)
		}
		for _, x := range []*Investigation{inv, invOn} {
			if x.Shadow != nil || x.ShadowVerdict {
				t.Errorf("%s: shadowVerdict kapalıyken gölge alanı yazılmamalı", tc.name)
			}
		}
		for _, x := range []*Investigation{inv, invOn, invSh} {
			if x.Summary == nil || x.Summary.Text != ReplayNarrationText {
				t.Errorf("%s: model çağrısı yolu açılmamalı (anlatım = tekrar metni): %+v", tc.name, x.Summary)
			}
		}
		gf, of, sf, tf := got.fields(), gotOn.fields(), gotSh.fields(), tc.target.fields()
		for i := range gf {
			if tf[i][1] == "" {
				continue
			}
			total++
			fmt.Fprintf(&table, "%-24s %-9s %-46s %-7s %-46s %-7s %-46s %-7s %s\n", tc.name, gf[i][0],
				gf[i][1], st(gf[i][1], tf[i][1], 0), of[i][1], st(of[i][1], tf[i][1], 1), sf[i][1], st(sf[i][1], tf[i][1], 2), tf[i][1])
		}
	}
	fmt.Fprintf(&table, "hedef: kapalı %d/%d · açık %d/%d · gölge %d/%d tuttu\n", met[0], total, met[1], total, met[2], total)
	t.Log(table.String())
}

// TestSREFixtureEvalNeutralNames — ad korkuluğu: fikstürde yalnız nötr
// servis adları (checkout, orders, payments, inventory, batch-settle ve
// bunların db:/ext:/q: türevleri).
func TestSREFixtureEvalNeutralNames(t *testing.T) {
	allowed := []string{"checkout", "orders", "payments", "inventory", "batch-settle", "settle-"}
	ok := func(name string) bool {
		for _, p := range []string{"db:", "ext:", "q:"} {
			name = strings.TrimPrefix(name, p)
		}
		for _, a := range allowed {
			if strings.HasPrefix(name, a) {
				return true
			}
		}
		return false
	}
	for _, tc := range fixtureEvalCases {
		fx := loadFixture(t, tc.file)
		names := []string{fx.Problem.Service}
		for _, e := range fx.Edges {
			names = append(names, e.Source, e.Target)
		}
		for _, ch := range fx.Changes {
			names = append(names, ch.Service)
		}
		for _, x := range fx.Exceptions {
			names = append(names, x.Service)
		}
		for _, ev := range fx.Events {
			names = append(names, ev.Service)
		}
		for _, n := range names {
			if n != "" && !ok(n) {
				t.Errorf("%s: nötr olmayan servis adı %q", tc.file, n)
			}
		}
	}
}

// TestCapBand — güven tavanı kuralı (saf; üç bant sözlüğü aynı).
func TestCapBand(t *testing.T) {
	for _, tc := range []struct {
		band, errors, class string
		want                BandCapResult
	}{
		{BandHigh, ReachNotRun, "", BandCapResult{Cap: BandMedium, Capped: BandMedium, Reason: "error_detail_not_run"}},
		{BandHigh, ReachError, "", BandCapResult{Cap: BandMedium, Capped: BandMedium, Reason: "error_detail_error"}},
		{BandHigh, ReachTimedOut, "", BandCapResult{Cap: BandMedium, Capped: BandMedium, Reason: "error_detail_timed_out"}},
		{BandHigh, ReachNoData, "", BandCapResult{Cap: BandMedium, Capped: BandMedium, Reason: "error_detail_no_data"}},
		{BandMedium, ReachNotRun, "", BandCapResult{Cap: BandMedium, Capped: BandMedium, Reason: "error_detail_not_run"}},
		{BandLow, ReachNotRun, "", BandCapResult{Cap: BandMedium, Capped: BandLow, Reason: "error_detail_not_run"}},
		{BandHigh, ReachChecked, ClassBusinessRule, BandCapResult{Capped: BandHigh, Note: NoteMetricInflatedByBusinessRule}},
		{BandHigh, ReachPartial, ClassTechnicalFault, BandCapResult{Capped: BandHigh}},
		{BandHigh, ReachChecked, ClassUnclear, BandCapResult{Capped: BandHigh}},
		{"", ReachNotRun, "", BandCapResult{}},
	} {
		if got := capBand(tc.band, tc.errors, tc.class); got != tc.want {
			t.Errorf("capBand(%s, %s, %s) = %+v, istenen %+v", tc.band, tc.errors, tc.class, got, tc.want)
		}
	}
}

// TestShadowCapFixtureHighBand — vaka 5 (bugün dependency 0.70 yüksek):
// errorDetailRead kapalı + shadowVerdict açık → gölge tavan orta, gerçek
// bant yüksek kalır; ikisi açık → tavan yok.
func TestShadowCapFixtureHighBand(t *testing.T) {
	fx := loadFixture(t, "batch_settle_eod_gate_dependency.json")
	inv, _ := runFixture(t, fx, false, true)
	top := inv.Hypotheses[0]
	sh := inv.Shadow
	if top.Band != BandHigh || sh.BandCap != BandMedium || sh.CappedBand != BandMedium || sh.CapReason != "error_detail_not_run" || sh.MessageClass != "" {
		t.Fatalf("okunmadı → tavan orta, gerçek bant aynı: band=%s %+v", top.Band, sh)
	}
	inv2, _ := runFixture(t, fx, true, true)
	if sh2 := inv2.Shadow; inv2.Hypotheses[0].Band != BandHigh || sh2.BandCap != "" || sh2.CappedBand != BandHigh || sh2.CapReason != "" || sh2.Note != "" {
		t.Fatalf("okundu, technical_fault → tavan yok: %+v", sh2)
	}
}

// fxLocalTerms — v0.10.2494: operatörün kendi messageTerms'ine yerel dilde
// ifade eklediği VARSAYIM (ayar verisi; DefaultMessageTerms DEĞİŞMEZ).
// Varsayılan İngilizce listeye fikstürlerdeki iki iş kuralı ifadesi eklenir.
func fxLocalTerms() MessageTerms {
	m := DefaultMessageTerms()
	m.BusinessRule = append(m.BusinessRule, "bakiyesi yetersiz", "uyum incelemesi")
	return m
}

// fxShadowTermsCell — "sınıf eşleşmeyen/incelenen" (gölge yoksa "—").
func fxShadowTermsCell(inv *Investigation) string {
	sh := inv.Shadow
	if sh == nil || sh.MessageClass == "" {
		return "—"
	}
	u := 0
	if sh.MessagesUnmatched != nil {
		u = *sh.MessagesUnmatched
	}
	return fmt.Sprintf("%s %d/%d", sh.MessageClass, u, *sh.MessagesInspected)
}

// TestSREFixtureEvalCustomTerms — v0.10.2494: tohum terimler İngilizce,
// fikstür mesajları yerel dilde → varsayılanla vaka 1–2 unclear (terim
// boşluğu). Aynı vakalar, ayara yerel ifadeler eklenmiş messageTerms ile
// business_rule olur: mekanizma çalışıyor, boşluk listede. Varsayılan liste
// değişmez (yerel ifadeler varsayılanda yok — aşağıda denetlenir). Tablo -v ile.
func TestSREFixtureEvalCustomTerms(t *testing.T) {
	want := map[string][2]string{ // vaka → {varsayılan, özel terimler}
		"orders_business_reject.json":           {"unclear 1/1", "business_rule 0/1"},
		"batch_settle_compliance_hold.json":     {"unclear 1/1", "business_rule 0/1"},
		"inventory_quality_gate_continues.json": {"unclear 1/1", "unclear 1/1"},
		"payments_blind_spot.json":              {"unclear 0/0", "unclear 0/0"},
		"batch_settle_eod_gate_dependency.json": {"technical_fault 1/2", "technical_fault 1/2"},
	}
	for _, term := range DefaultMessageTerms().BusinessRule {
		if term == "bakiyesi yetersiz" || term == "uyum incelemesi" {
			t.Fatalf("varsayılan liste operatörün; yerel ifade eklenmemeli: %q", term)
		}
	}
	custom := NormalizeSettings(DefaultSettings())
	lt := fxLocalTerms()
	custom.MessageTerms = &lt
	var table strings.Builder
	fmt.Fprintf(&table, "\n%-40s %-22s %s\n", "vaka", "varsayılan terimler", "özel messageTerms (yerel ifade)")
	for _, tc := range fixtureEvalCases {
		fx := loadFixture(t, tc.file)
		def, _ := runFixture(t, fx, true, true)
		c := &calls{}
		rd := fixtureReaders(fx, c)
		rd.settings = func() Settings { return custom }
		inv := &Investigation{ProblemID: fx.Problem.ID, DisplayID: "P-FX", Service: fx.Problem.Service, Env: "prod", Priority: "P1",
			Kind: KindReplay, State: StateRunning, ProblemAt: fxStart.UnixNano(), AsOf: fxStart.Add(30 * time.Minute).UnixNano(),
			ErrorDetail: true, ShadowVerdict: true}
		wall := fxStart.Add(2 * time.Hour)
		runInvestigation(context.Background(), rd, inv, func(*Investigation) {}, func() time.Time { return wall })
		got := [2]string{fxShadowTermsCell(def), fxShadowTermsCell(inv)}
		if got != want[tc.file] {
			t.Errorf("%s: %v, istenen %v", tc.file, got, want[tc.file])
		}
		// Terim listesi yalnız gölge sınıfını değiştirir: skor / bant / kapı aynı.
		if outcomeOf(inv).TopKind != outcomeOf(def).TopKind || outcomeOf(inv).Gate != outcomeOf(def).Gate ||
			inv.Hypotheses[0].Score != def.Hypotheses[0].Score || inv.Hypotheses[0].Band != def.Hypotheses[0].Band {
			t.Errorf("%s: terim listesi skor / bant / kapıya dokunmamalı", tc.file)
		}
		fmt.Fprintf(&table, "%-40s %-22s %s\n", tc.file, got[0], got[1])
	}
	t.Log(table.String())
}
