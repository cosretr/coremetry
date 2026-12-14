package chstore

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// TestCosreConversationDefaultsOnThreeState — v0.10.2494 (operatör kararı
// 2026-11-29): yeni döngü ayarları varsayılan AÇIK. Üç durum: alan yok =
// varsayılan (açık / v2); yazılı false / "v1" saklanır ve kapalı okunur;
// v0.10.2493'ün yazdığı true açık kalır. externalToolApproval kapalı kalır.
func TestCosreConversationDefaultsOnThreeState(t *testing.T) {
	d := DefaultCosreConversation()
	if !d.EvidenceRules || !d.StuckHint || !d.StoredResults || !d.ParallelTools || !d.ToolResultFence || !d.ErrorSignalHint || d.ToolDescriptions != CosreToolDescV2 {
		t.Fatalf("varsayılan açık değil: %+v", d)
	}
	if d.ExternalToolApproval {
		t.Fatal("externalToolApproval varsayılan KAPALI kalmalı")
	}
	// v0.10.2492 biçimi: yeni alanların hiçbiri yok → hepsi varsayılan.
	old, ok := parseCosreConversation([]byte(`{"state":true,"style":false,"verification":"enforce","interaction":"off","evidence":"off","statusLine":true,"traceExplainStyle":"anlatim","flow":"inline","verificationRev":1}`))
	if !ok || !old.EvidenceRules || !old.StuckHint || !old.StoredResults || !old.ParallelTools || !old.ToolResultFence || !old.ErrorSignalHint || old.ToolDescriptions != CosreToolDescV2 || old.ExternalToolApproval {
		t.Fatalf("alan yok → varsayılan: %+v", old)
	}
	// v0.10.2493'ün yazdığı açık değerler açık kalır.
	on, _ := parseCosreConversation([]byte(`{"state":true,"evidenceRules":true,"toolDescriptions":"v2","stuckHint":true,"storedResults":true,"parallelTools":true,"verificationRev":1}`))
	if !on.EvidenceRules || !on.StuckHint || !on.StoredResults || !on.ParallelTools || on.ToolDescriptions != CosreToolDescV2 {
		t.Fatalf("v0.10.2493 true: %+v", on)
	}
	// Açık kapalı: yazım → okuma turunda kapalı kalır (alanlar omitempty değil).
	off := d
	off.EvidenceRules, off.StuckHint, off.StoredResults, off.ParallelTools = false, false, false, false
	off.ToolResultFence, off.ErrorSignalHint = false, false
	off.ToolDescriptions = CosreToolDescV1
	b, _ := json.Marshal(off)
	for _, f := range []string{`"evidenceRules":false`, `"stuckHint":false`, `"storedResults":false`, `"parallelTools":false`, `"toolResultFence":false`, `"errorSignalHint":false`, `"toolDescriptions":"v1"`} {
		if !strings.Contains(string(b), f) {
			t.Fatalf("yazılan blobda %s yok: %s", f, b)
		}
	}
	if strings.Contains(string(b), "skillShadow") { // v0.10.2535 — kaldırıldı (operatör kararı 7)
		t.Fatalf("kaldırılan skillShadow alanı yazıldı: %s", b)
	}
	r, _ := parseCosreConversation(b)
	if r.EvidenceRules || r.StuckHint || r.StoredResults || r.ParallelTools || r.ToolResultFence || r.ErrorSignalHint || r.ToolDescriptions != CosreToolDescV1 {
		t.Fatalf("açık kapalı geri okunamadı: %+v", r)
	}
}

// TestCosreConversationStuckHint — v0.10.2493 (C4); v0.10.2494: blob yok /
// alan yok = AÇIK (varsayılan); yazılı false kapalı kalır; true korunur.
func TestCosreConversationStuckHint(t *testing.T) {
	for raw, want := range map[string]bool{``: true, `{"state":true}`: true, `{"stuckHint":true}`: true, `{"defaultsRev":2,"stuckHint":false}`: false} {
		c, ok := parseCosreConversation([]byte(raw))
		if !ok || c.StuckHint != want {
			t.Errorf("%q → %v (ok=%v), want %v", raw, c.StuckHint, ok, want)
		}
	}
	if !DefaultCosreConversation().StuckHint {
		t.Fatal("v0.10.2494: varsayılan açık olmalı")
	}
	b, _ := json.Marshal(CosreConversation{StuckHint: true})
	if c, _ := parseCosreConversation(b); !c.StuckHint {
		t.Fatalf("yazım-okuma turunda düştü: %s", b)
	}
}

// TestCosreConversationFlow — v0.10.2491: blob yok / alan yok / bilinmeyen
// değer = inline; block korunur; SetCosreConversation geçersizi düzeltir.
func TestCosreConversationFlow(t *testing.T) {
	for raw, want := range map[string]string{
		``:                 CosreFlowInline,
		`{"state":true}`:   CosreFlowInline,
		`{"flow":"block"}`: CosreFlowBlock,
		`{"flow":"x"}`:     CosreFlowInline,
	} {
		c, ok := parseCosreConversation([]byte(raw))
		if !ok || c.Flow != want {
			t.Errorf("%q → %q (ok=%v), want %q", raw, c.Flow, ok, want)
		}
	}
	prev := CurrentCosreConversation()
	t.Cleanup(func() { SetCosreConversation(prev) })
	SetCosreConversation(CosreConversation{Flow: "?"})
	if CurrentCosreConversation().Flow != CosreFlowInline {
		t.Fatal("geçersiz flow inline'a düşmeli")
	}
}

// TestCosreConversationEvidenceRules — v0.10.2493 (C8): blob yok / alan yok =
// kapalı; açık değer korunur ve yazımda geri okunur.
func TestCosreConversationEvidenceRules(t *testing.T) {
	for raw, want := range map[string]bool{
		``:                       true, // v0.10.2494 — varsayılan açık
		`{"state":true}`:         true,
		`{"evidenceRules":true}`: true,
		`{"defaultsRev":2,"evidenceRules":false}`: false, // v0.10.2497 — kuşağı damgalı blobda yazılı değer kazanır
	} {
		c, ok := parseCosreConversation([]byte(raw))
		if !ok || c.EvidenceRules != want {
			t.Errorf("%q → %v (ok=%v), want %v", raw, c.EvidenceRules, ok, want)
		}
	}
	b, _ := json.Marshal(CosreConversation{EvidenceRules: true})
	if c, _ := parseCosreConversation(b); !c.EvidenceRules || !strings.Contains(string(b), `"evidenceRules":true`) {
		t.Fatalf("gidiş-dönüş: %s", b)
	}
}

// TestCosreConversationToolDescriptions — v0.10.2493 (audit C3): blob yok /
// alan yok / bilinmeyen değer = varsayılan (v0.10.2494: v2); yazılı v1 ve v2
// korunur ve yazımda geri okunur.
func TestCosreConversationToolDescriptions(t *testing.T) {
	for raw, want := range map[string]string{
		``:                          CosreToolDescV2,
		`{"state":true}`:            CosreToolDescV2,
		`{"toolDescriptions":"v2"}`: CosreToolDescV2,
		`{"defaultsRev":2,"toolDescriptions":"v1"}`: CosreToolDescV1, // v0.10.2497 — kuşağı damgalı
		`{"toolDescriptions":"v3"}`:                 CosreToolDescV2,
		`{"toolDescriptions":""}`:                   CosreToolDescV2,
		`{"toolDescriptions":"V2"}`:                 CosreToolDescV2,
	} {
		c, ok := parseCosreConversation([]byte(raw))
		if !ok || c.ToolDescriptions != want {
			t.Errorf("%q → %q (ok=%v), want %q", raw, c.ToolDescriptions, ok, want)
		}
	}
	b, _ := json.Marshal(CosreConversation{ToolDescriptions: CosreToolDescV2})
	if c, ok := parseCosreConversation(b); !ok || c.ToolDescriptions != CosreToolDescV2 {
		t.Fatalf("v2 yazım/okuma turu: %s → %+v", b, c)
	}
	prev := CurrentCosreConversation()
	t.Cleanup(func() { SetCosreConversation(prev) })
	SetCosreConversation(CosreConversation{ToolDescriptions: "?"})
	if CurrentCosreConversation().ToolDescriptions != CosreToolDescV2 {
		t.Fatal("geçersiz toolDescriptions varsayılana (v2) düşmeli")
	}
}

// TestCosreConversationStoredResults — v0.10.2493 (C5): blob yok / alan yok =
// kapalı; açık değer korunur ve yazım turunda kaybolmaz.
func TestCosreConversationStoredResults(t *testing.T) {
	for raw, want := range map[string]bool{
		``:                       true, // v0.10.2494 — varsayılan açık
		`{"state":true}`:         true,
		`{"storedResults":true}`: true,
		`{"defaultsRev":2,"storedResults":false}`: false, // v0.10.2497 — kuşağı damgalı
	} {
		c, ok := parseCosreConversation([]byte(raw))
		if !ok || c.StoredResults != want {
			t.Errorf("%q → %v (ok=%v), want %v", raw, c.StoredResults, ok, want)
		}
	}
	if !DefaultCosreConversation().StoredResults {
		t.Fatal("v0.10.2494: varsayılan açık olmalı")
	}
	b, _ := json.Marshal(CosreConversation{StoredResults: true})
	if c, _ := parseCosreConversation(b); !c.StoredResults {
		t.Fatal("yazılan blob geri okununca açık kalmalı")
	}
}

// TestCosreConversationParallelTools — v0.10.2493 (C6): blob yok / alan yok =
// kapalı; açık değer korunur ve yazılan blob geri okunur.
func TestCosreConversationParallelTools(t *testing.T) {
	for raw, want := range map[string]bool{``: true, `{"state":true}`: true, `{"parallelTools":true}`: true, `{"defaultsRev":2,"parallelTools":false}`: false} {
		c, ok := parseCosreConversation([]byte(raw))
		if !ok || c.ParallelTools != want {
			t.Errorf("%q → %v (ok=%v), want %v", raw, c.ParallelTools, ok, want)
		}
	}
	b, _ := json.Marshal(CosreConversation{ParallelTools: true})
	if c, _ := parseCosreConversation(b); !c.ParallelTools {
		t.Fatal("yazılan blob geri okunmalı")
	}
}

// TestCosreConversationToolResultFence — v0.10.2494 (C7): blob yok / alan yok =
// kapalı; açık değer korunur ve yazılan blob geri okunur.
func TestCosreConversationToolResultFence(t *testing.T) {
	for raw, want := range map[string]bool{``: true, `{"state":true}`: true, `{"toolResultFence":true}`: true, `{"defaultsRev":2,"toolResultFence":false}`: false} {
		c, ok := parseCosreConversation([]byte(raw))
		if !ok || c.ToolResultFence != want {
			t.Errorf("%q → %v (ok=%v), want %v", raw, c.ToolResultFence, ok, want)
		}
	}
	b, _ := json.Marshal(CosreConversation{ToolResultFence: true})
	if c, _ := parseCosreConversation(b); !c.ToolResultFence {
		t.Fatal("yazılan blob geri okunmalı")
	}
}

// TestCosreConversationExternalApproval — v0.10.2494 (C7, K5 a): alan yok =
// kapalı / boş liste; okuma yolunda geçersiz ad atılır, liste korunur.
func TestCosreConversationExternalApproval(t *testing.T) {
	if c, ok := parseCosreConversation([]byte(`{"state":true}`)); !ok || c.ExternalToolApproval || c.ExternalReadOnlyTools != nil {
		t.Fatalf("varsayılan: %+v", c)
	}
	c, ok := parseCosreConversation([]byte(`{"externalToolApproval":true,"externalReadOnlyTools":["trk__search","bozuk","trk__search","trk__list"]}`))
	if !ok || !c.ExternalToolApproval || strings.Join(c.ExternalReadOnlyTools, ",") != "trk__search,trk__list" {
		t.Fatalf("okuma: %+v", c)
	}
	b, _ := json.Marshal(c)
	if r, _ := parseCosreConversation(b); !r.ExternalToolApproval || len(r.ExternalReadOnlyTools) != 2 {
		t.Fatal("yazılan blob geri okunmalı")
	}
}

// TestCosreConversationTraceExplainStyle — v0.10.2480: blob yok / alan yok /
// bilinmeyen değer = varsayılan (v0.10.2511: zincir). v0.10.2511 — tek seferlik
// kuşak: traceExplainStyleRev'siz (eski) blobdaki anlatim / bolumlu BİR KEZ
// zincire geçer; kuşağı damgalı blobdaki açık seçim (bolumlu dahil) korunur.
func TestCosreConversationTraceExplainStyle(t *testing.T) {
	for raw, want := range map[string]string{
		``:                                TraceExplainChain,
		`{"state":true}`:                  TraceExplainChain,
		`{"traceExplainStyle":"bolumlu"}`: TraceExplainChain, // prod: eski kuşak → bir kez zincir
		`{"traceExplainStyle":"anlatim"}`: TraceExplainChain,
		`{"traceExplainStyle":"bolumlu","traceExplainStyleRev":1}`: TraceExplainSections,
		`{"traceExplainStyle":"anlatim","traceExplainStyleRev":1}`: TraceExplainNarrative,
		`{"traceExplainStyle":"zincir","traceExplainStyleRev":1}`:  TraceExplainChain,
		`{"traceExplainStyle":"x","traceExplainStyleRev":1}`:       TraceExplainChain,
	} {
		c, ok := parseCosreConversation([]byte(raw))
		if !ok || c.TraceExplainStyle != want {
			t.Errorf("%q → %q (ok=%v), want %q", raw, c.TraceExplainStyle, ok, want)
		}
	}
}

// TestCosreConversationTraceStyleRevOnce — v0.10.2511: eski blob bir kez
// zincir okunur; yönetici sonra bolumlu kaydederse (kayıt kuşağı damgalar)
// bolumlu kalır.
func TestCosreConversationTraceStyleRevOnce(t *testing.T) {
	old, ok := parseCosreConversation([]byte(`{"state":true,"traceExplainStyle":"bolumlu","defaultsRev":2}`))
	if !ok || old.TraceExplainStyle != TraceExplainChain {
		t.Fatalf("eski kuşak: %+v", old)
	}
	old.TraceExplainStyle = TraceExplainSections
	old.TraceStyleRev = traceStyleRev // kaydın yazdığı kuşak
	raw, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	again, ok := parseCosreConversation(raw)
	if !ok || again.TraceExplainStyle != TraceExplainSections {
		t.Fatalf("açık seçim korunmalı: %s → %q", raw, again.TraceExplainStyle)
	}
}

func TestParseCosreConversation(t *testing.T) {
	cases := []struct {
		raw       string
		ok, state bool
		verify    string
	}{
		// v0.10.2439 — varsayılan enforce; rev'siz eski "shadow" taşınmış varsayılandır → enforce.
		{"", true, true, CosreVerifyEnforce},
		{`{}`, true, true, CosreVerifyEnforce},
		{`{"state":false}`, true, false, CosreVerifyEnforce},
		{`{"verification":"off"}`, true, true, CosreVerifyOff},
		{`{"state":true,"verification":"shadow"}`, true, true, CosreVerifyEnforce},
		{`{"verification":"shadow","verificationRev":1}`, true, true, CosreVerifyShadow},
		{`{"verification":"off","verificationRev":1}`, true, true, CosreVerifyOff},
		{`{"verification":"enforce"}`, true, true, CosreVerifyEnforce},
		{`{"verification":"loud"}`, true, true, CosreVerifyEnforce},
		{`{bozuk`, false, false, ""},
	}
	for _, c := range cases {
		got, ok := parseCosreConversation([]byte(c.raw))
		if ok != c.ok {
			t.Fatalf("%q ok=%v", c.raw, ok)
		}
		if !ok {
			continue
		}
		if got.State != c.state || got.Verification != c.verify {
			t.Fatalf("%q → %+v", c.raw, got)
		}
	}
}

// v0.10.2353 (I5) — interaction: off | on, varsayılan ve bilinmeyen değer off.
func TestParseCosreConversationInteraction(t *testing.T) {
	for raw, want := range map[string]string{
		"": CosreInteractionOff, `{}`: CosreInteractionOff, `{"interaction":"on"}`: CosreInteractionOn,
		`{"interaction":"off"}`: CosreInteractionOff, `{"interaction":"shadow"}`: CosreInteractionOff,
	} {
		if got, ok := parseCosreConversation([]byte(raw)); !ok || got.Interaction != want {
			t.Fatalf("%q → %+v", raw, got)
		}
	}
	SetCosreConversation(CosreConversation{State: true, Verification: CosreVerifyShadow, Interaction: "x"})
	t.Cleanup(func() { SetCosreConversation(DefaultCosreConversation()) })
	if CurrentCosreConversation().Interaction != CosreInteractionOff {
		t.Fatal("geçersiz interaction off'a düşmeli")
	}
}

func TestCosreConversationDefaultStateOn(t *testing.T) {
	if d := DefaultCosreConversation(); !d.State || !d.Style || d.Verification != CosreVerifyEnforce {
		t.Fatalf("varsayılan %+v", d)
	}
}

// v0.10.2473 — ara durum cümlesi style'dan ayrı, varsayılan AÇIK; alanı
// taşımayan eski blob açık, kayıtlı açık değer kazanır.
func TestCosreConversationStatusLine(t *testing.T) {
	if d := DefaultCosreConversation(); !d.StatusLine || !d.Style {
		t.Fatalf("varsayılan %+v", d)
	}
	for _, c := range []struct {
		raw  string
		want bool
	}{
		{``, true},
		{`{"state":true,"style":false}`, true},
		{`{"style":true}`, true},
		{`{"style":true,"statusLine":false}`, false},
		{`{"statusLine":true}`, true},
	} {
		got, ok := parseCosreConversation([]byte(c.raw))
		if !ok || got.StatusLine != c.want {
			t.Errorf("%s → %v (ok=%v), beklenen %v", c.raw, got.StatusLine, ok, c.want)
		}
	}
}

// v0.10.2338 (D) — operatörün kalıp ifadeleri: kırpma, tekilleştirme, tavanlar.
func TestCosreBannedPhrases(t *testing.T) {
	got, err := NormalizeCosreBannedPhrases([]string{"  Sorunuzu   inceledim ", "", "sorunuzu inceledim", "Kolay gelsin"})
	if err != nil || len(got) != 2 || got[0] != "Sorunuzu inceledim" || got[1] != "Kolay gelsin" {
		t.Fatalf("normalize: %q %v", got, err)
	}
	long := strings.Repeat("a", CosreBannedPhraseMaxBytes+1)
	if _, err := NormalizeCosreBannedPhrases([]string{long}); err == nil {
		t.Fatal("80 bayttan uzun ifade kabul edildi")
	}
	many := make([]string, CosreBannedPhrasesMax+1)
	for i := range many {
		many[i] = fmt.Sprintf("ifade %d", i)
	}
	if _, err := NormalizeCosreBannedPhrases(many); err == nil {
		t.Fatal("41 ifade kabul edildi")
	}
	if out, err := NormalizeCosreBannedPhrases(many[:CosreBannedPhrasesMax]); err != nil || len(out) != CosreBannedPhrasesMax {
		t.Fatalf("40 ifade: %d %v", len(out), err)
	}
	// Okuma yolu bozuk listeyi bloğu düşürmeden kırpar.
	raw, _ := json.Marshal(map[string]any{"bannedPhrases": append(append([]string{long}, many...), "x")})
	c, ok := parseCosreConversation(raw)
	if !ok || len(c.BannedPhrases) != CosreBannedPhrasesMax || c.BannedPhrases[0] != "ifade 0" {
		t.Fatalf("okuma kırpması: ok=%v n=%d", ok, len(c.BannedPhrases))
	}
	if d, _ := parseCosreConversation(nil); d.BannedPhrases != nil {
		t.Fatal("varsayılan liste boş olmalı")
	}
}

// v0.10.2355 (S1, karar 25) — evidence: off | shadow | on. v0.10.2533
// (chat-improvement dilim 12a, karar 5): varsayılan PİNİ shadow; alan yok /
// bilinmeyen kip okuma yolunda shadow'a düşer (SetCosreConversation'ın yayın
// koruması off'ta kalır; kayıt yolu parse'tan geçer); saklı "off" (operatör
// seçimi ya da eski kaydın yazdığı değer) korunur — geçiş yok.
func TestCosreConversationEvidence(t *testing.T) {
	if d := DefaultCosreConversation(); d.Evidence != CosreEvidenceShadow {
		t.Fatalf("varsayılan kanıt %q (pin: shadow)", d.Evidence)
	}
	for raw, want := range map[string]string{
		"":                                CosreEvidenceShadow,
		`{}`:                              CosreEvidenceShadow,
		`{"evidence":"shadow"}`:           CosreEvidenceShadow,
		`{"evidence":"on"}`:               CosreEvidenceOn,
		`{"evidence":"enforce"}`:          CosreEvidenceShadow,
		`{"evidence":"off"}`:              CosreEvidenceOff,
		`{"state":false,"evidence":"on"}`: CosreEvidenceOn,
		// Eski kuşak blob (defaultsRev yok): evidence kuşak listesinde değil,
		// yazılı off aynen okunur.
		`{"state":true,"evidence":"off","loopFirst":"off"}`:                   CosreEvidenceOff,
		`{"state":true,"evidence":"off","defaultsRev":2,"verificationRev":1}`: CosreEvidenceOff,
	} {
		got, ok := parseCosreConversation([]byte(raw))
		if !ok || got.Evidence != want {
			t.Fatalf("%q → %q (ok=%v), beklenen %q", raw, got.Evidence, ok, want)
		}
	}
	for _, f := range cosreDefaultsRevFields {
		if f == "evidence" {
			t.Fatal("evidence kuşak listesine girmemeli: saklı off ezilir")
		}
	}
	prev := CurrentCosreConversation()
	defer SetCosreConversation(prev)
	SetCosreConversation(CosreConversation{State: true, Verification: CosreVerifyShadow, Evidence: "loud"})
	if c := CurrentCosreConversation(); c.Evidence != CosreEvidenceOff {
		t.Fatalf("geçersiz kip yayınlandı: %q", c.Evidence)
	}
	// Yazım → okuma: yönetici off seçtiyse off kalır.
	c := DefaultCosreConversation()
	c.Evidence = CosreEvidenceOff
	raw, _ := json.Marshal(c)
	if got, ok := parseCosreConversation(raw); !ok || got.Evidence != CosreEvidenceOff {
		t.Fatalf("saklı off okunmadı: %+v", got)
	}
}

// v0.10.2439 — yazılan blob rev taşır: operatörün yeniden seçtiği "shadow"
// bir sonraki okumada enforce'a çevrilmez (geri dönüş anahtarı çalışır).
func TestCosreConversationShadowRoundTrip(t *testing.T) {
	c := DefaultCosreConversation()
	c.Verification = CosreVerifyShadow
	c.VerificationRev = cosreVerifyRev
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := parseCosreConversation(raw)
	if !ok || got.Verification != CosreVerifyShadow {
		t.Fatalf("%s → %+v", raw, got)
	}
	SetCosreConversation(CosreConversation{State: true, Verification: "loud"})
	t.Cleanup(func() { SetCosreConversation(DefaultCosreConversation()) })
	if v := CurrentCosreConversation().Verification; v != CosreVerifyEnforce {
		t.Fatalf("geçersiz kip enforce'a düşmeli, %q", v)
	}
}

// Üslup varsayılanı AÇIK, saklı alan üç durumlu: alan yok = varsayılan (açık),
// yazılı false kapalı okunur (yöneticinin kapattığı kurulum açılmaz), yazılı
// true açık. Eski kuşak blob (defaultsRev yok) için de aynı: style
// cosreDefaultsRevFields'te değil, saklı değeri okunur.
func TestCosreConversationStyleThreeState(t *testing.T) {
	for _, c := range []struct {
		raw  string
		want bool
	}{
		{``, true},
		{`{"state":true}`, true},
		{`{"style":true}`, true},
		{`{"style":false}`, false},
		{`{"state":true,"style":false,"verification":"shadow"}`, false},
	} {
		got, ok := parseCosreConversation([]byte(c.raw))
		if !ok || got.Style != c.want {
			t.Fatalf("%q → style %v (ok %v), beklenen %v", c.raw, got.Style, ok, c.want)
		}
	}
	// Kaydet → oku: açıkça kapatılan değer kapalı döner.
	off := DefaultCosreConversation()
	off.Style = false
	raw, err := json.Marshal(off)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := parseCosreConversation(raw); !ok || got.Style {
		t.Fatalf("kayıtlı kapalı üslup açık okundu: %+v", got)
	}
}
