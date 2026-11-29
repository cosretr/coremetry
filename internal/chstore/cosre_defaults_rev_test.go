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
	"strings"
	"testing"
)

// cosreLoopDefaultsOn — on bir alanın hepsi yeni varsayılanda mı.
func cosreLoopDefaultsOn(c CosreConversation) bool {
	return c.ToolDescriptions == CosreToolDescV2 && c.EvidenceRules && c.StuckHint && c.StoredResults && c.ParallelTools &&
		c.ToolResultFence && c.SkillShadow && c.ErrorSignalHint &&
		c.ToolTransport == CosreToolTransportV2 && c.LoopFirst == CosreLoopFirstAll && c.LoopPrompt == CosreLoopPromptV2
}

// cosreLoopAllOff — on bir alanın hepsi açıkça kapalı (v0.10.2492 davranışı).
func cosreLoopAllOff(c CosreConversation) CosreConversation {
	c.ToolDescriptions = CosreToolDescV1
	c.EvidenceRules, c.StuckHint, c.StoredResults, c.ParallelTools = false, false, false, false
	c.ToolResultFence, c.SkillShadow, c.ErrorSignalHint = false, false, false
	c.ToolTransport, c.LoopFirst, c.LoopPrompt = CosreToolTransportV1, CosreLoopFirstOff, CosreLoopPromptV1
	return c
}

func TestCosreDefaultsRev(t *testing.T) {
	d := DefaultCosreConversation()
	if !cosreLoopDefaultsOn(d) || d.ExternalToolApproval || d.DefaultsRev != cosreDefaultsRev {
		t.Fatalf("varsayılan: on bir alan açık, externalToolApproval kapalı, kuşak damgalı olmalı: %+v", d)
	}

	// v0.10.2496'nın yazdığı blob: her alan AÇIKÇA kapalı, kuşak yok; dış araç
	// onayı ve kuşak dışı alanlar operatörün yazdığı gibi.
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
	stamped := strings.Replace(old, `{"state":false`, `{"defaultsRev":1,"state":false`, 1)
	if got, ok := parseCosreConversation([]byte(stamped)); !ok || !cosreLoopIsAllOff(got) {
		t.Fatalf("damgalı blobda yazılı kapalı değerler okunmalı: %+v", got)
	}
}

// cosreLoopIsAllOff — on bir alanın hepsi kapalı mı.
func cosreLoopIsAllOff(c CosreConversation) bool {
	return c.ToolDescriptions == CosreToolDescV1 && !c.EvidenceRules && !c.StuckHint && !c.StoredResults && !c.ParallelTools &&
		!c.ToolResultFence && !c.SkillShadow && !c.ErrorSignalHint &&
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
	// Yönetici PUT'u: bellekteki ayar + tek alan (api mergeCosreConversationPut'un yaptığı).
	next := cur
	next.LoopFirst, next.StuckHint = CosreLoopFirstOff, false
	next.DefaultsRev = cosreDefaultsRev // SaveCosreConversation'ın damgası
	saved, _ := json.Marshal(next)
	if !strings.Contains(string(saved), `"defaultsRev":1`) || !strings.Contains(string(saved), `"loopFirst":"off"`) || !strings.Contains(string(saved), `"stuckHint":false`) {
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
		"eski kuşak, alan yok":  `{"state":true,"stuckHint":false}`,
		"yeni kuşak, alan yok":  `{"defaultsRev":1,"state":true,"stuckHint":false,"toolTransport":"v2"}`,
		"yeni kuşak, açık true": `{"defaultsRev":1,"fastThinking":true}`,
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
	// Eski kuşak blobda yazılı false da operatörün seçimidir (alan kuşak listesinde değil).
	if got, ok := parseCosreConversation([]byte(`{"fastThinking":false}`)); !ok || got.FastThinking {
		t.Fatalf("kuşaksız blobda yazılı false kapalı okunmalı: %+v", got)
	}
}

// v0.10.2501 — skillMode üç durum: alan yok / bilinmeyen değer = server
// (varsayılan açık); yazılı off / model saklanır; eski kuşak blob varsayılanı
// alır; SetCosreConversation boş değeri varsayılana çeker.
func TestCosreSkillModeParse(t *testing.T) {
	if d := DefaultCosreConversation(); d.SkillMode != CosreSkillModeServer {
		t.Fatalf("varsayılan %q", d.SkillMode)
	}
	for blob, want := range map[string]string{
		`{"defaultsRev":1,"state":true}`:                     CosreSkillModeServer,
		`{"defaultsRev":1,"state":true,"skillMode":"auto"}`:  CosreSkillModeServer,
		`{"defaultsRev":1,"state":true,"skillMode":""}`:      CosreSkillModeServer,
		`{"defaultsRev":1,"state":true,"skillMode":"off"}`:   CosreSkillModeOff,
		`{"defaultsRev":1,"state":true,"skillMode":"model"}`: CosreSkillModeModel,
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

// v0.10.2501 — followUps üç durum: alan yok = açık; yazılı false saklanır ve
// kapalı okunur (kuşak listesinde değil: alanı önceki hiçbir sürüm yazmadı).
func TestCosreFollowUpsParse(t *testing.T) {
	if !DefaultCosreConversation().FollowUps {
		t.Fatal("varsayılan açık olmalı")
	}
	for blob, want := range map[string]bool{
		`{"defaultsRev":1,"state":true}`:                     true,
		`{"defaultsRev":1,"state":true,"followUps":true}`:    true,
		`{"defaultsRev":1,"state":true,"followUps":false}`:   false,
		`{"state":true,"followUps":false,"loopPrompt":"v1"}`: false, // eski kuşak blobda da yazılı false operatörün seçimi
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
