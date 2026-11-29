package sre

// shadow_test.go — v0.10.2493 (gölge kaydı): sre_agent.shadowVerdict.
//
// SÖZLEŞME:
//   - kapalı → kayıt, anlatım girdisi ve bildirim girdisi bayt bayt 642970033
//     (alan yok);
//   - açık → YALNIZ Investigation.Shadow eklenir: hipotezler (skor, bant,
//     sıra, kategori), kanıt kapısı, erişim beyanı, anlatım girdisi, bildirim
//     özeti ve sohbet bloğu açık/kapalı aynı;
//   - classifyErrorMessage saf, terimler ayarda veri.

import (
	"context"
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

func TestClassifyErrorMessage(t *testing.T) {
	d := DefaultMessageTerms()
	for _, tc := range []struct {
		name    string
		texts   []string
		class   string
		matched map[string][]string
	}{
		{"iş kuralı", []string{"PaymentRejected: Insufficient Funds for account"}, ClassBusinessRule,
			map[string][]string{ClassBusinessRule: {"insufficient funds"}}},
		{"teknik", []string{"java.net.SocketTimeoutException Read timed out"}, ClassTechnicalFault,
			map[string][]string{ClassTechnicalFault: {"socket", "timeout"}}},
		{"altyapı (oomkilled, oom değil)", []string{"container OOMKilled after restart"}, ClassInfra,
			map[string][]string{ClassInfra: {"oomkilled"}}},
		{"çakışma: iki liste → unclear, hepsi kayıtlı", []string{"unauthorized", "upstream connect error or disconnect"}, ClassUnclear,
			map[string][]string{ClassBusinessRule: {"unauthorized"}, ClassTechnicalFault: {"upstream connect error"}}},
		{"hiç eşleşme → unclear", []string{"something odd happened"}, ClassUnclear, nil},
		{"boş metin → unclear", nil, ClassUnclear, nil},
		// Kısa terimler (≤4 rune) kelime sınırıyla.
		{"oom kelime içinde değil", []string{"room booking zoom"}, ClassUnclear, nil},
		{"eof kelime içinde değil", []string{"geoffrey"}, ClassUnclear, nil},
		{"eof sınırda", []string{"unexpected EOF while reading"}, ClassTechnicalFault, map[string][]string{ClassTechnicalFault: {"eof"}}},
		{"eof alt çizgiyle sınırda", []string{"ERR_EOF"}, ClassTechnicalFault, map[string][]string{ClassTechnicalFault: {"eof"}}},
		{"503 sayı içinde değil", []string{"order 15030 failed"}, ClassUnclear, nil},
		{"503 sınırda", []string{"upstream answered 503: unavailable"}, ClassTechnicalFault, map[string][]string{ClassTechnicalFault: {"503"}}},
		{"dns kelime içinde değil", []string{"dnssec record"}, ClassUnclear, nil},
		{"dns sınırda", []string{"DNS lookup failed"}, ClassTechnicalFault, map[string][]string{ClassTechnicalFault: {"dns"}}},
		// Uzun terimler alt dize: "conflict" / "policy" kelime içinde de eşleşir.
		{"policy alt dize", []string{"retry policy exhausted after timeout"}, ClassUnclear,
			map[string][]string{ClassBusinessRule: {"policy"}, ClassTechnicalFault: {"timeout"}}},
		{"conflict alt dize", []string{"Conflicting update"}, ClassBusinessRule, map[string][]string{ClassBusinessRule: {"conflict"}}},
	} {
		got := classifyErrorMessage(tc.texts, d)
		if got.Class != tc.class || !reflect.DeepEqual(got.Matched, tc.matched) {
			t.Errorf("%s: %+v, istenen %s %v", tc.name, got, tc.class, tc.matched)
		}
	}
	// Terimler veri: ayardaki liste sınıfı belirler (yerel dil terimi).
	custom := MessageTerms{BusinessRule: []string{"Bakiyesi Yetersiz"}}
	if got := classifyErrorMessage([]string{"Sipariş reddedildi: hesap bakiyesi yetersiz"}, custom); got.Class != ClassBusinessRule {
		t.Fatalf("ayardaki terim: %+v", got)
	}
}

func TestMessageTermsSettings(t *testing.T) {
	c, ok := parseSettings([]byte(`{"shadowVerdict":true,"messageTerms":{"businessRule":[" A  B ","a b",""],"technicalFault":["X"]}}`))
	if !ok || !c.ShadowVerdictOn() || !reflect.DeepEqual(c.Terms().BusinessRule, []string{"a b"}) ||
		!reflect.DeepEqual(c.Terms().TechnicalFault, []string{"x"}) || len(c.Terms().Infra) != 0 {
		t.Fatalf("ayrıştırma + normalleştirme: %+v", c.Terms())
	}
	// v0.10.2494 — varsayılan AÇIK (alan yok); yazılı false saklanır ve kapalı okunur.
	if d := NormalizeSettings(DefaultSettings()); !d.ShadowVerdictOn() || !reflect.DeepEqual(d.Terms(), DefaultMessageTerms()) {
		t.Fatal("varsayılan: açık, tohum listesi")
	}
	off := false
	raw, _ := json.Marshal(NormalizeSettings(Settings{ShadowVerdict: &off}))
	if !strings.Contains(string(raw), `"shadowVerdict":false`) || strings.Contains(string(raw), "messageTerms") {
		t.Fatalf("kapalı blobda açıkça yazılır: %s", raw)
	}
	if c, ok := parseSettings(raw); !ok || c.ShadowVerdictOn() {
		t.Fatalf("yazılı false geri okununca kapalı: %s", raw)
	}
	if c, ok := parseSettings([]byte(`{"maxPerTick":2}`)); !ok || !c.ShadowVerdictOn() {
		t.Fatal("alan yok → açık")
	}
	on := true
	stored := Settings{ShadowVerdict: &on, MessageTerms: &MessageTerms{Infra: []string{"disk full"}}}
	if c := CarryShadowSettings(Settings{}, stored); !c.ShadowVerdictOn() || c.MessageTerms == nil || c.MessageTerms.Infra[0] != "disk full" {
		t.Fatal("alan yoksa saklı değer korunur")
	}
	if c := CarryShadowSettings(Settings{ShadowVerdict: &off}, stored); c.ShadowVerdictOn() {
		t.Fatal("açık false kapatır")
	}
	if err := ValidateMessageTerms(DefaultMessageTerms()); err != nil {
		t.Fatalf("tohum liste geçerli: %v", err)
	}
	if ValidateMessageTerms(MessageTerms{Infra: []string{"x"}}) == nil || ValidateMessageTerms(MessageTerms{Infra: []string{strings.Repeat("a", 65)}}) == nil {
		t.Fatal("2–64 karakter sınırı")
	}
	long := make([]string, 65)
	for i := range long {
		long[i] = "term" + string(rune('a'+i%26)) + string(rune('a'+i/26))
	}
	if ValidateMessageTerms(MessageTerms{BusinessRule: long}) == nil {
		t.Fatal("64 terim sınırı")
	}
}

func shadowSettings(errDetail, shadow bool) func() Settings {
	return func() Settings {
		c := errDetailSettings(errDetail)()
		v := shadow // v0.10.2494 — varsayılan açık: kapalı da açıkça yazılır
		c.ShadowVerdict = &v
		return c
	}
}

// shadowRun — paket kapalı, okuyucular sayaçlı; adımlar ada göre sıralı.
func shadowRun(t *testing.T, errDetail, shadow bool) (*Investigation, *fakeNarrator) {
	t.Helper()
	n := &fakeNarrator{active: true, auto: true, answer: "Ne oldu: x"}
	rd := packReaders(&calls{}, n, NormalizeContextPackSettings(DefaultContextPackSettings()))
	rd.settings = shadowSettings(errDetail, shadow)
	inv := newInv()
	runInvestigation(context.Background(), rd, inv, func(*Investigation) {}, func() time.Time { return t0 })
	sort.Slice(inv.Steps, func(i, j int) bool { return inv.Steps[i].Name < inv.Steps[j].Name })
	return inv, n
}

func sortedLines(s string) string {
	ls := strings.Split(s, "\n")
	sort.Strings(ls)
	return strings.Join(ls, "\n")
}

// TestShadowNeverReachesConsumers — açık/kapalı × errorDetailRead açık/kapalı:
// kapalı kayıt alan taşımaz; açıkken yalnız Shadow eklenir, gerisi aynı.
func TestShadowNeverReachesConsumers(t *testing.T) {
	p := chstore.Problem{ID: "p1", Service: "checkout"}
	for _, det := range []bool{false, true} {
		off, on1 := shadowRun(t, det, false)
		on, on2 := shadowRun(t, det, true)
		a, _ := Encode(*off)
		if strings.Contains(a, `"shadow":`) || strings.Contains(a, `"shadowVerdict"`) {
			t.Fatalf("kapalı: alan yok: %s", a)
		}
		if !on.ShadowVerdict || on.Shadow == nil {
			t.Fatalf("açık: gölge kaydı yazılmalı")
		}
		// Açık kaydın gölge alanları çıkarılınca kapalı kayıtla bayt bayt aynı.
		stripped := *on
		stripped.ShadowVerdict, stripped.Shadow = false, nil
		b, _ := Encode(stripped)
		if stripVolatile(a, off) != stripVolatile(b, on) {
			t.Fatalf("det=%v: gölge dışında kayıt değişmemeli:\n%s\n%s", det, a, b)
		}
		if sortedLines(on1.user) != sortedLines(on2.user) || on1.sys != on2.sys {
			t.Fatalf("det=%v: anlatım girdisi aynı olmalı", det)
		}
		if renderInvestigationTR(*off, p, nil) != renderInvestigationTR(*on, p, nil) {
			t.Fatalf("det=%v: sohbet bloğu aynı olmalı", det)
		}
		if !reflect.DeepEqual(Digest(*off), Digest(*on)) {
			t.Fatalf("det=%v: bildirim özeti aynı olmalı", det)
		}
		if !reflect.DeepEqual(off.Hypotheses, on.Hypotheses) || !reflect.DeepEqual(off.Coverage, on.Coverage) || !reflect.DeepEqual(off.Reach, on.Reach) {
			t.Fatalf("det=%v: skor / bant / sıra / kapı / erişim aynı olmalı", det)
		}
	}
}

// TestShadowMessageClassNeedsErrorsRead — sınıf yalnız errors adımı okunduysa.
func TestShadowMessageClassNeedsErrorsRead(t *testing.T) {
	notRead, _ := shadowRun(t, false, true)
	if notRead.Shadow.MessageClass != "" || notRead.Shadow.MessagesInspected != nil {
		t.Fatalf("errors okunmadı → sınıf yok: %+v", notRead.Shadow)
	}
	read, _ := shadowRun(t, true, true)
	sh := read.Shadow
	if sh.MessageClass != ClassTechnicalFault || sh.MessagesInspected == nil || *sh.MessagesInspected != 1 ||
		!reflect.DeepEqual(sh.Matched, map[string][]string{ClassTechnicalFault: {"socket", "timeout"}}) {
		t.Fatalf("errors okundu → sınıf: %+v", sh)
	}
}

// TestShadowReplayIgnoresLiveSetting — tekrar canlı ayarı OKUMAZ.
func TestShadowReplayIgnoresLiveSetting(t *testing.T) {
	inv := &Investigation{Kind: KindReplay}
	if on, _ := shadowFor(readers{settings: shadowSettings(false, true)}, inv); on {
		t.Fatal("tekrar canlı ayarı okumamalı")
	}
	inv.ShadowVerdict = true
	if on, _ := shadowFor(readers{settings: shadowSettings(false, false)}, inv); !on {
		t.Fatal("tekrar varyantı kayıttan")
	}
	live := &Investigation{ShadowVerdict: true, Shadow: &Shadow{MessageClass: ClassInfra}}
	applyShadow(readers{settings: shadowSettings(false, false)}, live)
	if live.ShadowVerdict || live.Shadow != nil {
		t.Fatal("canlı koşu ayarı okur; kapalıysa eski gölge silinir")
	}
}

// TestShadowReachEmptyKind — no_data satırı → gölge notu (yapısal, ek okuma yok).
func TestShadowReachEmptyKind(t *testing.T) {
	series := func(n int) []mcptools.ChatEvidence {
		return []mcptools.ChatEvidence{{Tool: "explain_log_spike", Hop: "histogram", Series: &n}}
	}
	sweepOps := func(ops int) Step {
		raw, _ := json.Marshal(sweepPayload{Scanned: mcptools.SweepScanned{Operations: ops}})
		return Step{Name: stepSweep, State: StepOK, Payload: raw}
	}
	noData := func(name string) Step { return Step{Name: name, State: StepOK, NoData: true} }
	for _, tc := range []struct {
		name  string
		steps []Step
		want  map[string]string
	}{
		{"hepsi okundu → not yok", []Step{sweepOps(3), {Name: stepErrors, State: StepOK}}, nil},
		{"tarama boş → her no_data empty_source", []Step{noData(stepSweep), noData(stepErrors), noData(stepDeps), noData(stepEvents)},
			map[string]string{stepSweep: ShadowEmptySource, stepErrors: ShadowEmptySource, stepDeps: ShadowEmptySource, stepEvents: ShadowEmptySource}},
		{"errors boş, tarama operasyon saydı → true_negative", []Step{sweepOps(4), noData(stepErrors)},
			map[string]string{stepErrors: ShadowTrueNegative}},
		{"errors boş, tarama operasyon saymadı → unknown", []Step{sweepOps(0), noData(stepErrors)},
			map[string]string{stepErrors: ShadowUnknown}},
		{"errors boş, tarama hatalı → unknown", []Step{{Name: stepSweep, State: StepError}, noData(stepErrors)},
			map[string]string{stepErrors: ShadowUnknown}},
		{"pivot boş → empty_source", []Step{sweepOps(4), noData(stepPivot)}, map[string]string{stepPivot: ShadowEmptySource}},
		{"log 0 seri → empty_source", []Step{sweepOps(4), {Name: stepLogSpike, State: StepOK, NoData: true, Evidence: series(0)}},
			map[string]string{stepLogSpike: ShadowEmptySource}},
		{"log var, artış yok → true_negative", []Step{sweepOps(4), {Name: stepLogSpike, State: StepOK, NoData: true, Evidence: series(2)}},
			map[string]string{stepLogSpike: ShadowTrueNegative}},
		{"log künyesi yok → unknown", []Step{sweepOps(4), noData(stepLogSpike)}, map[string]string{stepLogSpike: ShadowUnknown}},
		{"deps / events boş → unknown", []Step{sweepOps(4), noData(stepDeps), noData(stepEvents)},
			map[string]string{stepDeps: ShadowUnknown, stepEvents: ShadowUnknown}},
	} {
		inv := &Investigation{Steps: tc.steps}
		inv.Reach = buildReach(nil, inv.Steps)
		before, _ := json.Marshal(inv.Reach)
		got := shadowReachOf(inv)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %v, istenen %v", tc.name, got, tc.want)
		}
		if after, _ := json.Marshal(inv.Reach); string(after) != string(before) {
			t.Errorf("%s: erişim beyanı değişmemeli", tc.name)
		}
	}
}
