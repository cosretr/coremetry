package mcptools

// skill_mode_test.go — v0.10.2501 (docs/cosre/loop-first-spec.md 1.6): skill
// kaydının döngü-önce sözleşmesi, talimat belgelerinin bütçesi ve load_skill
// tanımının boyu. Tur başına tavan pini api tarafındadır (gerçek spec listesi).

import (
	"regexp"
	"strings"
	"testing"
)

// Her döngü-önce aracı çekirdekte ya da en az bir skill'dedir; ChatTools'ta
// tablo dışı ad yoktur; birleşim çekirdekle birlikte tam 12 araçtır.
func TestSkillChatToolsContract(t *testing.T) {
	seen := map[string]bool{}
	for _, n := range LoopFirstCore {
		if !IsLoopFirstTool(n) {
			t.Errorf("çekirdek %s döngü-önce tablosunda değil", n)
		}
		seen[n] = true
	}
	for _, s := range Skills {
		if len(s.ChatTools) == 0 {
			t.Errorf("%s: ChatTools boş", s.Name)
		}
		for _, n := range s.ChatTools {
			if !IsLoopFirstTool(n) || containsName(LoopFirstCore, n) {
				t.Errorf("%s: ChatTools'ta tablo dışı ya da çekirdek ad: %s", s.Name, n)
			}
			seen[n] = true
		}
	}
	for _, n := range LoopFirstOrder() {
		if !seen[n] {
			t.Errorf("%s hiçbir skill'de ve çekirdekte değil", n)
		}
	}
	if len(seen) != LoopFirstMaxTools {
		t.Errorf("çekirdek + skill birleşimi %d araç, beklenen %d", len(seen), LoopFirstMaxTools)
	}
	for _, n := range SkillDefault {
		if !IsSkillName(n) {
			t.Errorf("varsayılan küme bilinmeyen skill: %s", n)
		}
	}
}

func containsName(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// Uzman araçlar: her ad tek skill'de, döngü-önce tablosunda değil, v2'de gizli
// değil, konuşma durumu yazmıyor ve kayıt defterinde tanımlı (yazım hatası yok).
func TestSkillExtraContract(t *testing.T) {
	known := map[string]bool{OracleOperationToolName: true} // koşullu araç: yalnız Oracle operasyonları açıkken listede
	for _, tl := range append(ChatToolList(Deps{}), V2OnlyTools(Deps{})...) {
		known[tl.Name] = true
	}
	home := map[string]string{}
	total := 0
	for _, s := range Skills {
		for _, n := range s.Extra {
			total++
			if prev, dup := home[n]; dup {
				t.Errorf("%s iki skill'de: %s ve %s", n, prev, s.Name)
			}
			home[n] = s.Name
			switch {
			case IsLoopFirstTool(n):
				t.Errorf("%s: %s döngü-önce tablosunda (ChatTools'a yazılır)", s.Name, n)
			case V2Hidden(n), ConversationStateTools[n]:
				t.Errorf("%s: %s evrene giremez (v2'de gizli ya da durum yazar)", s.Name, n)
			case !known[n]:
				t.Errorf("%s: %s sohbet kataloğunda yok", s.Name, n)
			case SkillChatHome(n) != s.Name || !IsSkillExtra(n):
				t.Errorf("%s: %s için ev skill'i %q", s.Name, n, SkillChatHome(n))
			}
		}
	}
	for _, n := range LoopFirstCore {
		if SkillChatHome(n) != "" {
			t.Errorf("çekirdek %s bir skill'e ait olmamalı", n)
		}
	}
	if SkillChatHome(ReadStoredResultToolName) != "" || SkillChatHome(LoadSkillToolName) != "" {
		t.Error("yardımcı araçlar kayıt dışıdır")
	}
	t.Logf("uzman araç: %d ad, 8 skill", total)
	for _, tl := range SkillExtras(append(ChatToolList(Deps{}), V2OnlyTools(Deps{})...)) {
		if tl.Approval {
			t.Errorf("%s: onay isteyen araç evrene girmemeli", tl.Name)
		}
	}
}

var skillDocWord = regexp.MustCompile(`[a-z][a-z0-9_]+`)

// Talimat belgesi: dolu, ≤ 600 B, kendi listesi ve çekirdek dışında araç adı
// anmaz (belge araç açamaz; plan yalnız daraltır). Talimat eki en kötü çiftte
// ≤ 1.400 B.
func TestSkillDocBudget(t *testing.T) {
	tools := map[string]bool{LoadSkillToolName: true, ReadStoredResultToolName: true}
	for _, n := range LoopFirstOrder() {
		tools[n] = true
	}
	for _, s := range Skills {
		for _, n := range s.Extra {
			tools[n] = true
		}
	}
	var sizes []int
	for _, s := range Skills {
		doc := SkillDoc(s.Name)
		if doc == "" || len(doc) > SkillDocMaxBytes {
			t.Errorf("%s: belge %d B (1..%d olmalı)", s.Name, len(doc), SkillDocMaxBytes)
		}
		sizes = append(sizes, len("\n\n"+SkillDocHeader(s.Name)+"\n"+doc))
		own := map[string]bool{}
		for _, n := range append(append(append([]string{}, LoopFirstCore...), s.ChatTools...), s.Extra...) {
			own[n] = true
		}
		for _, w := range skillDocWord.FindAllString(doc, -1) {
			if tools[w] && !own[w] {
				t.Errorf("%s: belge kendi listesinde olmayan aracı anıyor: %s", s.Name, w)
			}
		}
		t.Logf("%-9s belge %3d B", s.Name, len(doc))
	}
	worst := 0
	for i := range sizes {
		for j := i + 1; j < len(sizes); j++ {
			worst = max(worst, sizes[i]+sizes[j])
		}
	}
	if worst > SkillAddendumMaxBytes {
		t.Errorf("talimat eki en kötü çiftte %d B > %d B", worst, SkillAddendumMaxBytes)
	}
	if SkillDoc("yok") != "" {
		t.Error("bilinmeyen skill belgesi boş olmalı")
	}
}

// load_skill tanımı: ≤ 1.024 B (açıklama + şema), tetik satırları kayıt
// sırasıyla ve her biri ≤ 100 B; şema enum'u skill adlarıdır.
func TestLoadSkillSpec(t *testing.T) {
	tl := LoadSkillTool(nil)
	var c CatalogSize
	c.Add(tl.ChatDescription(), tl.InputSchema)
	t.Logf("load_skill %d B (açıklama %d + şema %d)", c.Bytes(), c.DescBytes, c.SchemaBytes)
	if c.Bytes() > LoadSkillSpecMaxBytes {
		t.Errorf("load_skill tanımı %d B > %d B", c.Bytes(), LoadSkillSpecMaxBytes)
	}
	if tl.ChatDescriptionGuidedFor(false) != tl.ChatDescription() {
		t.Error("load_skill açıklaması iki görünümde aynı olmalı (ne zaman / ne zaman değil eki yok)")
	}
	at := 0
	for _, s := range Skills {
		line := s.Name + ": " + s.Trigger
		if s.Trigger == "" || len(line) > SkillTriggerMaxBytes {
			t.Errorf("%s: tetik satırı %d B (1..%d)", s.Name, len(line), SkillTriggerMaxBytes)
		}
		i := strings.Index(tl.Description[at:], "\n"+line)
		if i < 0 {
			t.Fatalf("%s: tetik satırı açıklamada kayıt sırasıyla yok", s.Name)
		}
		at += i + 1
	}
	props, _ := tl.InputSchema["properties"].(map[string]any)
	sk, _ := props["skill"].(map[string]any)
	if enum, _ := sk["enum"].([]string); strings.Join(enum, ",") != strings.Join(SkillNames(), ",") {
		t.Errorf("şema enum'u skill adları olmalı: %v", sk["enum"])
	}
}
