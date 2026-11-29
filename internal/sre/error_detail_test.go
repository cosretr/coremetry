package sre

// error_detail_test.go — v0.10.2493 (sre-investigation-audit R2): hata
// ayrıntısı okuması (errors adımı) kendi ayarında —
// system_settings["sre_agent"].errorDetailRead, VARSAYILAN KAPALI.
//
// SÖZLEŞME:
//   - plan: paket kapalı + ayar açık → YALNIZ errors adımı (aynı istek, aynı
//     tavan; baseline / anomaliler yok). Paket açık → bugünkü gibi (errors
//     zaten var, tekrar yok). İkisi kapalı → plan bugünkü.
//   - ayar: nil ve false aynı (kapalı); false blobda yazılmaz (bayt bayt eski).
//   - ikisi kapalı → kayıt ve anlatım girdisi bayt bayt bugünkü; açık → errors
//     adımı okunur, Score / bant değişmez.

import (
	"context"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func planNames(ss []StepSpec) string {
	var out []string
	for _, s := range ss {
		out = append(out, s.Name)
	}
	return strings.Join(out, ",")
}

// TestPlanStepsErrorDetailMatrix — paket kapalı/açık × ayar kapalı/açık.
func TestPlanStepsErrorDetailMatrix(t *testing.T) {
	p := chstore.Problem{ID: "p1", Service: "checkout", Metric: "error_rate", StartedAt: start.UnixNano()}
	base := planInput{Anchor: anchorFor(start.UnixNano(), t0), StartNs: start.UnixNano(), Now: t0}
	today := planNames(planSteps(p, nil, base))
	pk := packOn()
	for _, tc := range []struct {
		name      string
		pack, det bool
		want      string
	}{
		{"paket kapalı, ayar kapalı", false, false, today},
		{"paket kapalı, ayar açık", false, true, today + "," + stepErrors},
		{"paket açık, ayar kapalı", true, false, today + "," + stepErrors + "," + stepBaseline + "," + stepAnomalies},
		{"paket açık, ayar açık", true, true, today + "," + stepErrors + "," + stepBaseline + "," + stepAnomalies},
	} {
		in := base
		if tc.pack {
			in.Pack = &pk
		}
		in.ErrorDetail = tc.det
		got := planSteps(p, nil, in)
		if planNames(got) != tc.want {
			t.Errorf("%s: plan %s, istenen %s", tc.name, planNames(got), tc.want)
		}
		for _, s := range got {
			if s.Name != stepErrors {
				continue
			}
			from, to := time.Unix(0, in.Anchor.From).UTC(), time.Unix(0, in.Anchor.To).UTC()
			if s.Wave != 1 || s.Cap != capErrors || s.Errors == nil || *s.Errors != (errorsRequest{Service: "checkout", From: from, To: to}) {
				t.Errorf("%s: errors adımı paketteki ile aynı olmalı: %+v", tc.name, s)
			}
		}
	}
	// Servissiz problem: ayar açık olsa da adım yok (paket kuralıyla aynı).
	in := base
	in.ErrorDetail = true
	if got := planNames(planSteps(chstore.Problem{ID: "p2"}, nil, in)); strings.Contains(got, stepErrors) {
		t.Fatalf("servissiz problemde errors planlanmamalı: %s", got)
	}
}

// TestErrorDetailSettings — ayrıştırma / normalleştirme / kayıt.
func TestErrorDetailSettings(t *testing.T) {
	on, off := true, false
	if !NormalizeSettings(DefaultSettings()).ErrorDetailReadOn() {
		t.Fatal("v0.10.2494: varsayılan açık olmalı")
	}
	if n := NormalizeSettings(Settings{ErrorDetailRead: &off}); n.ErrorDetailRead == nil || n.ErrorDetailReadOn() {
		t.Fatalf("yazılı false saklanır ve kapalı: %+v", n.ErrorDetailRead)
	}
	if !NormalizeSettings(Settings{ErrorDetailRead: &on}).ErrorDetailReadOn() {
		t.Fatal("true açık olmalı")
	}
	// v0.10.2494 — alan yok = açık; bozuk tür blobu bozuk sayar → varsayılan (açık).
	for raw, want := range map[string]bool{``: true, `{}`: true, `{"errorDetailRead":false}`: false, `{"errorDetailRead":true}`: true, `{"errorDetailRead":"x"}`: true} {
		c, _ := parseSettings([]byte(raw))
		if c.ErrorDetailReadOn() != want {
			t.Errorf("parse %q: %v, istenen %v", raw, c.ErrorDetailReadOn(), want)
		}
	}
	// v0.10.2494 — varsayılan blob alanı taşımaz (açık); kapalı blob false'u açıkça yazar
	// ve geri okununca kapalı kalır.
	a, _ := json.Marshal(NormalizeSettings(DefaultSettings()))
	b, _ := json.Marshal(NormalizeSettings(Settings{ErrorDetailRead: &off}))
	if strings.Contains(string(a), "errorDetailRead") || !strings.Contains(string(b), `"errorDetailRead":false`) {
		t.Fatalf("varsayılan alan yok, kapalı açıkça false:\n%s\n%s", a, b)
	}
	if c, ok := parseSettings(b); !ok || c.ErrorDetailReadOn() {
		t.Fatalf("yazılı false geri okununca kapalı: %s", b)
	}
	st := &memSettings{m: map[string][]byte{}}
	saved, err := SaveSettings(context.Background(), st, Settings{ErrorDetailRead: &on})
	if err != nil || !saved.ErrorDetailReadOn() || !strings.Contains(string(st.m[SettingsKey]), `"errorDetailRead":true`) {
		t.Fatalf("kayıt: %v %+v %s", err, saved, st.m[SettingsKey])
	}
	got, _ := GetSettings(context.Background(), st)
	if !got.ErrorDetailReadOn() || !CurrentSettings().ErrorDetailReadOn() {
		t.Fatal("geri okuma / yayın açık olmalı")
	}
	SetSettings(DefaultSettings())
}

// TestCarryErrorDetailRead — eski form (alanı göndermeyen PUT) saklı değeri
// SİLMEZ; açık false kapatır.
func TestCarryErrorDetailRead(t *testing.T) {
	on, off := true, false
	stored := Settings{ErrorDetailRead: &on}
	if c := CarryErrorDetailRead(Settings{}, stored); !c.ErrorDetailReadOn() {
		t.Fatal("alan yoksa saklı değer korunur")
	}
	if c := CarryErrorDetailRead(Settings{ErrorDetailRead: &off}, stored); c.ErrorDetailReadOn() {
		t.Fatal("açık false kapatır")
	}
	if c := CarryErrorDetailRead(Settings{ErrorDetailRead: &on}, Settings{}); !c.ErrorDetailReadOn() {
		t.Fatal("açık true açar")
	}
}

type memSettings struct{ m map[string][]byte }

func (s *memSettings) GetSetting(_ context.Context, k string) ([]byte, error) { return s.m[k], nil }
func (s *memSettings) PutSetting(_ context.Context, k string, v []byte) error {
	s.m[k] = v
	return nil
}

func errDetailSettings(on bool) func() Settings {
	return func() Settings {
		c := NormalizeSettings(DefaultSettings())
		v := on // v0.10.2494 — varsayılan açık: kapalı da açıkça yazılır
		c.ErrorDetailRead = &v
		return c
	}
}

// TestErrorDetailOffRecordByteIdentical — ayar kapalı (paket kapalı): hata
// okuyucuları bağlı olsa da çağrılmaz, kayıt ve anlatım girdisi okuyucusuz
// koşuyla bayt bayt aynı. Açık: errors okunur, hipotez skorları aynı,
// anlatıma yalnız adım satırı girer (HATA ÖZETİ bölümü paketle gelir).
func TestErrorDetailOffRecordByteIdentical(t *testing.T) {
	run := func(rd readers) (*Investigation, *fakeNarrator) {
		n := &fakeNarrator{active: true, auto: true, answer: "Ne oldu: x"}
		rd.narrator = n
		inv := newInv()
		runInvestigation(context.Background(), rd, inv, func(*Investigation) {}, func() time.Time { return t0 })
		sort.Slice(inv.Steps, func(i, j int) bool { return inv.Steps[i].Name < inv.Steps[j].Name })
		return inv, n
	}
	off := NormalizeContextPackSettings(DefaultContextPackSettings())
	plain, pn := run(okReaders(&calls{}, nil))
	c := &calls{}
	rdOff := packReaders(c, nil, off)
	rdOff.settings = errDetailSettings(false)
	withOff, wn := run(rdOff)
	if c.get("errorOps")+c.get("exceptions") != 0 {
		t.Fatalf("kapalıyken hata okuyucusu çağrılmamalı: %v", c.n)
	}
	a, _ := Encode(*plain)
	b, _ := Encode(*withOff)
	if stripVolatile(a, plain) != stripVolatile(b, withOff) {
		t.Fatalf("kapalı ayar kaydı değiştirmemeli:\n%s\n%s", a, b)
	}
	// Anlatım girdisi: adımlar dalga içinde tamamlanma sırasıyla yazılır →
	// satır kümesi karşılaştırılır; sıralı kayıttan üretilen girdi bayt bayt.
	lines := func(s string) string {
		ls := strings.Split(s, "\n")
		sort.Strings(ls)
		return strings.Join(ls, "\n")
	}
	p := chstore.Problem{ID: "p1", Service: "checkout"}
	if strings.Contains(b, `"errorDetail"`) || lines(pn.user) != lines(wn.user) ||
		renderInvestigationTR(*plain, p, nil) != renderInvestigationTR(*withOff, p, nil) {
		t.Fatalf("kapalı: künye yok, anlatım girdisi aynı:\n%s\n%s", pn.user, wn.user)
	}

	c2 := &calls{}
	rdOn := packReaders(c2, nil, off)
	rdOn.settings = errDetailSettings(true)
	withOn, on := run(rdOn)
	if c2.get("errorOps") != 1 || c2.get("exceptions") != 1 || c2.get("red") != 0 || c2.get("anomalies:checkout") != 0 {
		t.Fatalf("açık: yalnız hata okuyucuları birer kez: %v", c2.n)
	}
	if !withOn.ErrorDetail || withOn.Pack || withOn.ContextPack != nil || withOn.step(stepErrors) == nil || withOn.Facts.Errors == nil {
		t.Fatalf("açık: errors adımı + künye, paket yok: %+v", withOn.Steps)
	}
	if withOn.step(stepBaseline) != nil || withOn.step(stepAnomalies) != nil {
		t.Fatal("açık: paketin diğer adımları yok")
	}
	if len(withOn.Hypotheses) != len(plain.Hypotheses) {
		t.Fatal("hipotez sayısı değişmemeli")
	}
	for i := range plain.Hypotheses {
		if withOn.Hypotheses[i].Kind != plain.Hypotheses[i].Kind || withOn.Hypotheses[i].Score != plain.Hypotheses[i].Score || withOn.Hypotheses[i].Band != plain.Hypotheses[i].Band {
			t.Fatalf("skor değişmemeli: %+v ↔ %+v", withOn.Hypotheses[i], plain.Hypotheses[i])
		}
	}
	if !strings.Contains(on.user, "- hata özeti:") || strings.Contains(on.user, "HATA ÖZETİ") || strings.Contains(on.user, "Read timed out") {
		t.Fatalf("açık: anlatıma yalnız adım satırı (mesaj metni değil):\n%s", on.user)
	}
}

// TestErrorDetailReplayIgnoresLiveSetting — tekrar canlı ayarı OKUMAZ
// (Context Pack / known deseni); varyant kayıttaki ErrorDetail'den.
func TestErrorDetailReplayIgnoresLiveSetting(t *testing.T) {
	inv := &Investigation{Kind: KindReplay}
	if errorDetailFor(readers{settings: errDetailSettings(true)}, inv) {
		t.Fatal("tekrar canlı ayarı okumamalı")
	}
	inv.ErrorDetail = true
	if !errorDetailFor(readers{settings: errDetailSettings(false)}, inv) {
		t.Fatal("tekrar varyantı kayıttan")
	}
	live := &Investigation{ErrorDetail: true}
	if errorDetailFor(readers{settings: errDetailSettings(false)}, live) {
		t.Fatal("canlı koşu kayıttaki eski değeri değil ayarı okur")
	}
}

// stripVolatile — duvar saati süreleri ve rastgele çağrı kimlikleri
// karşılaştırma dışında (TestContextPackFlagOffRecordByteIdentical ile aynı).
func stripVolatile(s string, inv *Investigation) string {
	s = regexp.MustCompile(`"(durationMs|wallMs)":-?[0-9.eE+-]+`).ReplaceAllString(s, `"$1":0`)
	s = regexp.MustCompile(`"(callId|exchangeId)":"[^"]*"`).ReplaceAllString(s, `"$1":""`)
	if inv.Summary != nil {
		s = strings.NewReplacer(inv.Summary.CallID, "", inv.Summary.ExchangeID, "").Replace(s)
	}
	return s
}
