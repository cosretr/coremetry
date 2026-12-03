package chstore

// cosre_defaults_rev_test.go — v0.10.2497 (operatör kararı 2026-11-29):
// döngü ayarları varsayılanlarının tek seferlik kuşağı (defaultsRev).
//
// v0.10.2493–2496 herhangi bir ayar PUT'unda bütün alanları açık değeriyle
// yazdı; o blobdaki "v1" / false / "off" operatörün seçimi sayılamaz. Kuşağı
// eski blob yeni varsayılanları BİR KEZ alır; ilk yazımda kuşak damgalanır ve
// sonraki yönetici seçimleri (kapalı dahil) saklanır.

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// cosreLoopDefaultsOn — on bir alanın hepsi yeni varsayılanda mı.
func cosreLoopDefaultsOn(c CosreConversation) bool {
	return c.ToolDescriptions == CosreToolDescV2 && c.EvidenceRules && c.StuckHint && c.StoredResults && c.ParallelTools &&
		c.ToolResultFence && c.ErrorSignalHint &&
		c.ToolTransport == CosreToolTransportV2 && c.LoopFirst == CosreLoopFirstAll && c.LoopPrompt == CosreLoopPromptV2
}

// cosreLoopAllOff — on bir alanın hepsi açıkça kapalı (v0.10.2492 davranışı).
func cosreLoopAllOff(c CosreConversation) CosreConversation {
	c.ToolDescriptions = CosreToolDescV1
	c.EvidenceRules, c.StuckHint, c.StoredResults, c.ParallelTools = false, false, false, false
	c.ToolResultFence, c.ErrorSignalHint = false, false
	c.ToolTransport, c.LoopFirst, c.LoopPrompt = CosreToolTransportV1, CosreLoopFirstOff, CosreLoopPromptV1
	return c
}

func TestCosreDefaultsRev(t *testing.T) {
	d := DefaultCosreConversation()
	if !cosreLoopDefaultsOn(d) || d.ExternalToolApproval || d.DefaultsRev != cosreDefaultsRev {
		t.Fatalf("varsayılan: on bir alan açık, externalToolApproval kapalı, kuşak damgalı olmalı: %+v", d)
	}

	// v0.10.2496'nın yazdığı blob: her alan AÇIKÇA kapalı, kuşak yok; dış araç
	// onayı ve kuşak dışı alanlar operatörün yazdığı gibi. v0.10.2535 — blobdaki
	// kaldırılmış "skillShadow" alanı hata vermez, yok sayılır.
	old := `{"state":false,"style":true,"verification":"off","verificationRev":1,"statusLine":false,` +
		`"toolDescriptions":"v1","evidenceRules":false,"stuckHint":false,"storedResults":false,"parallelTools":false,` +
		`"toolResultFence":false,"skillShadow":false,"errorSignalHint":false,"toolTransport":"v1","loopFirst":"off","loopPrompt":"v1",` +
		`"externalToolApproval":true,"loopFirstTeams":["platform"],"errorSignalThreshold":0.25}`
	got, ok := parseCosreConversation([]byte(old))
	if !ok || !cosreLoopDefaultsOn(got) {
		t.Fatalf("eski kuşak blob yeni varsayılanları almalı: %+v", got)
	}
	if got.State || !got.Style || got.Verification != CosreVerifyOff || got.StatusLine || !got.ExternalToolApproval ||
		len(got.LoopFirstTeams) != 1 || got.ErrorSignalThreshold != 0.25 {
		t.Fatalf("kuşak dışı alanlar saklı değerini korumalı: %+v", got)
	}

	// Aynı blob, kuşak damgalı: yazılı değerler operatörün seçimidir.
	stamped := strings.Replace(old, `{"state":false`, `{"defaultsRev":2,"state":false`, 1)
	if got, ok := parseCosreConversation([]byte(stamped)); !ok || !cosreLoopIsAllOff(got) {
		t.Fatalf("damgalı blobda yazılı kapalı değerler okunmalı: %+v", got)
	}
}

// cosreLoopIsAllOff — on bir alanın hepsi kapalı mı.
func cosreLoopIsAllOff(c CosreConversation) bool {
	return c.ToolDescriptions == CosreToolDescV1 && !c.EvidenceRules && !c.StuckHint && !c.StoredResults && !c.ParallelTools &&
		!c.ToolResultFence && !c.ErrorSignalHint &&
		c.ToolTransport == CosreToolTransportV1 && c.LoopFirst == CosreLoopFirstOff && c.LoopPrompt == CosreLoopPromptV1
}

// Tek seferlik: eski kuşak blob yüklenir (yeni varsayılanlar), yönetici bir
// alanı kapatır ve kaydeder; yazılan blob kuşağı taşır ve yeniden yüklenince
// kapatılan alan KAPALI, diğerleri yazıldığı gibi kalır.
func TestCosreDefaultsRevAppliesOnceThenAdminChoicesPersist(t *testing.T) {
	prev := CurrentCosreConversation()
	t.Cleanup(func() { SetCosreConversation(prev) })
	load := func(raw []byte) CosreConversation {
		t.Helper()
		ctx := WithSettingsSnapshot(context.Background(), NewSettingsSnapshot(map[string][]byte{CosreConversationKey: raw}))
		if err := (&Store{}).LoadCosreConversation(ctx); err != nil {
			t.Fatal(err)
		}
		return CurrentCosreConversation()
	}
	old := cosreLoopAllOff(DefaultCosreConversation())
	old.DefaultsRev = 0 // v0.10.2496 ve öncesi alanı yazmaz
	oldBlob, _ := json.Marshal(old)
	if strings.Contains(string(oldBlob), "defaultsRev") {
		t.Fatalf("test girdisi kuşaksız olmalı: %s", oldBlob)
	}
	cur := load(oldBlob)
	if !cosreLoopDefaultsOn(cur) {
		t.Fatalf("boot: eski kuşak blob yeni varsayılanları almalı: %+v", cur)
	}
	// v0.10.2503 — kuşak 1 blobu (v0.10.2497–2500 yazdı) da aynı yoldan geçer.
	old.DefaultsRev = 1
	rev1Blob, _ := json.Marshal(old)
	if cur = load(rev1Blob); !cosreLoopDefaultsOn(cur) {
		t.Fatalf("boot: kuşak 1 blobu önerilen değerleri almalı: %+v", cur)
	}
	// Yönetici PUT'u: bellekteki ayar + tek alan (api mergeCosreConversationPut'un yaptığı).
	next := cur
	next.LoopFirst, next.StuckHint = CosreLoopFirstOff, false
	next.DefaultsRev = cosreDefaultsRev // SaveCosreConversation'ın damgası
	saved, _ := json.Marshal(next)
	if !strings.Contains(string(saved), fmt.Sprintf(`"defaultsRev":%d`, cosreDefaultsRev)) || !strings.Contains(string(saved), `"loopFirst":"off"`) || !strings.Contains(string(saved), `"stuckHint":false`) {
		t.Fatalf("yazılan blob kuşağı ve kapalı değerleri taşımalı: %s", saved)
	}
	SetCosreConversation(DefaultCosreConversation())
	again := load(saved)
	if again.LoopFirst != CosreLoopFirstOff || again.StuckHint {
		t.Fatalf("yöneticinin kapattığı alanlar kapalı kalmalı: %+v", again)
	}
	if again.ToolTransport != CosreToolTransportV2 || again.LoopPrompt != CosreLoopPromptV2 || !again.ParallelTools || again.ToolDescriptions != CosreToolDescV2 {
		t.Fatalf("dokunulmayan alanlar yazıldığı gibi (yeni varsayılan) kalmalı: %+v", again)
	}
}

// v0.10.2499 — fastThinking üç durum: alan yok = AÇIK (eski ve yeni kuşak
// blobda; kuşak gerekmez — alanı önceki hiçbir sürüm yazmadı), yazılı false
// saklanır ve kapalı okunur.
func TestCosreFastThinkingThreeState(t *testing.T) {
	if !DefaultCosreConversation().FastThinking {
		t.Fatal("varsayılan açık olmalı")
	}
	for name, raw := range map[string]string{
		"eski kuşak, alan yok":      `{"state":true,"stuckHint":false}`,
		"yeni kuşak, alan yok":      `{"defaultsRev":2,"state":true,"stuckHint":false,"toolTransport":"v2"}`,
		"yeni kuşak, açık true":     `{"defaultsRev":2,"fastThinking":true}`,
		"kuşaksız, yazılı false":    `{"fastThinking":false}`,                 // v0.10.2503 — kuşak 2 listesinde: bir kez açık
		"kuşak 1, yazılı false":     `{"defaultsRev":1,"fastThinking":false}`, // v0.10.2499–2500 blobu
		"kuşak 1, diğer alan kalır": `{"defaultsRev":1,"fastThinking":false,"state":false}`,
	} {
		if got, ok := parseCosreConversation([]byte(raw)); !ok || !got.FastThinking {
			t.Fatalf("%s: açık okunmalı: %+v", name, got)
		}
	}
	off := DefaultCosreConversation()
	off.FastThinking = false
	raw, _ := json.Marshal(off)
	if !strings.Contains(string(raw), `"fastThinking":false`) {
		t.Fatalf("kapalı değer blobda açıkça yazılmalı: %s", raw)
	}
	if got, ok := parseCosreConversation(raw); !ok || got.FastThinking {
		t.Fatalf("yazılı false kapalı okunmalı: %+v", got)
	}
}

// v0.10.2503 — skillMode üç durum: alan yok / bilinmeyen değer = server
// (varsayılan açık); yazılı off / model saklanır; eski kuşak blob varsayılanı
// alır; SetCosreConversation boş değeri varsayılana çeker.
func TestCosreSkillModeParse(t *testing.T) {
	if d := DefaultCosreConversation(); d.SkillMode != CosreSkillModeServer {
		t.Fatalf("varsayılan %q", d.SkillMode)
	}
	for blob, want := range map[string]string{
		`{"defaultsRev":2,"state":true}`:                     CosreSkillModeServer,
		`{"defaultsRev":2,"state":true,"skillMode":"auto"}`:  CosreSkillModeServer,
		`{"defaultsRev":2,"state":true,"skillMode":""}`:      CosreSkillModeServer,
		`{"defaultsRev":2,"state":true,"skillMode":"off"}`:   CosreSkillModeOff,
		`{"defaultsRev":2,"state":true,"skillMode":"model"}`: CosreSkillModeModel,
		`{"state":true,"skillMode":"off","loopPrompt":"v1"}`: CosreSkillModeServer, // eski kuşak: saklı değer okunmaz
	} {
		got, ok := parseCosreConversation([]byte(blob))
		if !ok || got.SkillMode != want {
			t.Errorf("%s → %q, beklenen %q", blob, got.SkillMode, want)
		}
	}
	prev := CurrentCosreConversation()
	t.Cleanup(func() { SetCosreConversation(prev) })
	c := DefaultCosreConversation()
	c.SkillMode = ""
	SetCosreConversation(c)
	if got := CurrentCosreConversation().SkillMode; got != CosreSkillModeServer {
		t.Errorf("boş değer varsayılana çekilmeli: %q", got)
	}
	if !ValidCosreSkillMode("off") || !ValidCosreSkillMode("server") || !ValidCosreSkillMode("model") || ValidCosreSkillMode("") {
		t.Error("kapalı küme: off | server | model")
	}
}

// v0.10.2503 — followUps üç durum: alan yok = açık; kuşağı damgalı blobda
// yazılı false saklanır ve kapalı okunur; eski kuşak blobdaki false okunmaz.
func TestCosreFollowUpsParse(t *testing.T) {
	if !DefaultCosreConversation().FollowUps {
		t.Fatal("varsayılan açık olmalı")
	}
	for blob, want := range map[string]bool{
		`{"defaultsRev":2,"state":true}`:                     true,
		`{"defaultsRev":2,"state":true,"followUps":true}`:    true,
		`{"defaultsRev":2,"state":true,"followUps":false}`:   false,
		`{"state":true,"followUps":false,"loopPrompt":"v1"}`: true, // eski kuşak: saklı değer okunmaz (kuşak 2 listesi)
		`{"defaultsRev":1,"state":true,"followUps":false}`:   true, // kuşak 1 blobu da
	} {
		got, ok := parseCosreConversation([]byte(blob))
		if !ok || got.FollowUps != want {
			t.Errorf("%s → %v, beklenen %v", blob, got.FollowUps, want)
		}
	}
	off := DefaultCosreConversation()
	off.FollowUps = false
	if raw, _ := json.Marshal(off); !strings.Contains(string(raw), `"followUps":false`) {
		t.Fatalf("kapalı değer blobda açıkça yazılmalı: %s", raw)
	}
}

// cosreRevFieldsOff — cosreDefaultsRevFields alanlarının hepsi önerilenin
// TERSİ (mevcut kurulumda elle kapatılmış / eski varsayılanda kalmış hâl).
func cosreRevFieldsOff(c CosreConversation) CosreConversation {
	c = cosreLoopAllOff(c)
	c.SkillMode, c.FastThinking, c.FollowUps = CosreSkillModeOff, false, false
	return c
}

func cosreAsMap(t *testing.T, c CosreConversation) map[string]any {
	t.Helper()
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// v0.10.2503 — kuşak 2 (operatör 2026-11-29: mevcut kurulum elle ayar
// gerektirmesin). Listedeki HER alan için: kuşaksız ve kuşak 1 blobundaki
// saklı değer okunmaz (önerilen değer), kuşak 2 blobundaki yazılı değer
// operatörün seçimidir ve aynen okunur. Liste tek kaynak: yeni alan eklenince
// bu test onu da sınar.
func TestCosreDefaultsRev2ResetsListedFieldsOnce(t *testing.T) {
	if cosreDefaultsRev != 2 {
		t.Fatalf("kuşak %d: bu test kuşak 2 sözleşmesini pinler; kuşak değiştiyse listeyi ve testi birlikte güncelle", cosreDefaultsRev)
	}
	def, off := cosreAsMap(t, DefaultCosreConversation()), cosreAsMap(t, cosreRevFieldsOff(DefaultCosreConversation()))
	for _, f := range cosreDefaultsRevFields {
		if _, ok := def[f]; !ok {
			t.Fatalf("%s blobda yok (JSON adı yanlış)", f)
		}
		if reflect.DeepEqual(def[f], off[f]) {
			t.Fatalf("%s: test girdisi önerilen değerle aynı (%v)", f, def[f])
		}
		for rev, want := range map[int]any{0: def[f], 1: def[f], 2: off[f]} {
			blob := map[string]any{f: off[f]}
			if rev > 0 {
				blob["defaultsRev"] = rev
			}
			raw, _ := json.Marshal(blob)
			got, ok := parseCosreConversation(raw)
			if !ok {
				t.Fatalf("%s bozuk sayıldı", raw)
			}
			if v := cosreAsMap(t, got)[f]; !reflect.DeepEqual(v, want) {
				t.Errorf("%s → %s=%v, beklenen %v", raw, f, v, want)
			}
		}
	}
	// Önerilen değerler (tablo commit gövdesinde): hız + kalite, model dalı yok.
	d := DefaultCosreConversation()
	if d.LoopFirst != CosreLoopFirstAll || d.ToolTransport != CosreToolTransportV2 || d.LoopPrompt != CosreLoopPromptV2 ||
		d.SkillMode != CosreSkillModeServer || !d.FollowUps || !d.ParallelTools || !d.StoredResults || !d.FastThinking ||
		d.ExternalToolApproval {
		t.Fatalf("önerilen varsayılanlar: %+v", d)
	}
	// Blob yok → aynı varsayılanlar.
	if got, ok := parseCosreConversation(nil); !ok || !reflect.DeepEqual(cosreAsMap(t, got), def) {
		t.Fatalf("blob yokken varsayılan: %+v", got)
	}
}

// Kuşak 1 blobu (v0.10.2500'ün yazdığı, her alan elle kapalı) önerilen
// değerleri BİR KEZ alır; listede olmayan alanlar ve dış araç onayı yazıldığı
// gibi kalır. Sonraki yönetici yazımı kuşak 2 damgalıdır: kapatılan alan
// kapalı kalır, yeniden sıfırlanmaz.
func TestCosreDefaultsRev2AppliesOnceThenAdminChoicesPersist(t *testing.T) {
	prev := CurrentCosreConversation()
	t.Cleanup(func() { SetCosreConversation(prev) })
	load := func(raw []byte) CosreConversation {
		t.Helper()
		ctx := WithSettingsSnapshot(context.Background(), NewSettingsSnapshot(map[string][]byte{CosreConversationKey: raw}))
		if err := (&Store{}).LoadCosreConversation(ctx); err != nil {
			t.Fatal(err)
		}
		return CurrentCosreConversation()
	}
	old := cosreRevFieldsOff(DefaultCosreConversation())
	old.DefaultsRev, old.State, old.Verification, old.ExternalToolApproval, old.Flow = 1, false, CosreVerifyOff, true, CosreFlowBlock
	oldBlob, _ := json.Marshal(old)
	cur := load(oldBlob)
	want := DefaultCosreConversation()
	want.State, want.Verification, want.ExternalToolApproval, want.Flow = false, CosreVerifyOff, true, CosreFlowBlock
	want.VerificationRev = cosreVerifyRev
	if !reflect.DeepEqual(cosreAsMap(t, cur), cosreAsMap(t, want)) {
		t.Fatalf("kuşak 1 blobu: listedeki alanlar önerilen, diğerleri saklı değer olmalı:\n got %+v\nwant %+v", cur, want)
	}
	// Yönetici PUT'u (api mergeCosreConversationPut: bellekteki ayar + değişen alan).
	next := cur
	next.FastThinking, next.FollowUps, next.SkillMode, next.LoopFirst = false, false, CosreSkillModeModel, CosreLoopFirstAdmin
	next.DefaultsRev = cosreDefaultsRev // SaveCosreConversation'ın damgası
	saved, _ := json.Marshal(next)
	for i := 0; i < 2; i++ { // iki boot: değer her seferinde aynı (yeniden sıfırlanmaz)
		SetCosreConversation(DefaultCosreConversation())
		again := load(saved)
		if again.FastThinking || again.FollowUps || again.SkillMode != CosreSkillModeModel || again.LoopFirst != CosreLoopFirstAdmin {
			t.Fatalf("boot %d: yöneticinin kuşak 2'de yazdığı değerler korunmalı: %+v", i+1, again)
		}
		if !again.ParallelTools || !again.StoredResults || again.ToolTransport != CosreToolTransportV2 || again.LoopPrompt != CosreLoopPromptV2 {
			t.Fatalf("boot %d: dokunulmayan alanlar önerilen değerde kalmalı: %+v", i+1, again)
		}
	}
}
