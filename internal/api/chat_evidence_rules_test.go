package api

// v0.10.2493 (C8) — evidenceRules anahtarı: kapalıyken döngü istemi C2
// sonrasıyla bayt bayt aynı; açıkken tek ek, sohbet çekirdeğinin önünde.
// Ayar: varsayılan kapalı, PUT doğrular ve audit önce/sonra taşır.

import (
	"context"
	"crypto/sha256"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
)

// evidenceRulesOnLoopGolden — açık varyantın altın değeri: çekirdek (varsayılan
// bütçe) + ek + sohbet çekirdeği, canlı zincirdeki sırayla.
const evidenceRulesOnLoopGolden = "b7731d10958e860c19ebb0e0da985ccd171a6ef0a5a1db7ede60e61bf6fecadf"

func evidenceRulesLoopSample(on bool) string {
	return chatAgentLoopCore(context.Background(), false) + chatFieldNameRuleTR +
		evidenceRulesLoopPromptTR(on) + copilot.SystemPromptChat()
}

func TestEvidenceRulesOffByteIdentical(t *testing.T) {
	if evidenceRulesLoopPromptTR(false) != "" {
		t.Fatal("kapalıyken ek boş olmalı")
	}
	off := evidenceRulesLoopSample(false)
	if off != chatAgentLoopCore(context.Background(), false)+chatFieldNameRuleTR+copilot.SystemPromptChat() {
		t.Fatal("kapalıyken istem C2 sonrasıyla aynı değil")
	}
	if strings.Contains(off, "KANIT DİSİPLİNİ") {
		t.Fatal("kapalıyken ek sızdı")
	}
	if chstore.DefaultCosreConversation().EvidenceRules {
		t.Fatal("varsayılan kapalı olmalı")
	}
}

func TestEvidenceRulesOnGolden(t *testing.T) {
	on := evidenceRulesLoopSample(true)
	if strings.Count(on, "KANIT DİSİPLİNİ:") != 1 {
		t.Fatal("açıkken ek tam bir kez")
	}
	if !strings.HasSuffix(on, copilot.SystemPromptChat()) {
		t.Fatal("sohbet çekirdeği (SON KONTROL + DataNotInstruction) sonda kalmalı")
	}
	if got := fmt.Sprintf("%x", sha256.Sum256([]byte(on))); got != evidenceRulesOnLoopGolden {
		t.Fatalf("açık varyant değişti (%s) — bilerek değiştiysen altın değeri yenile", got)
	}
}

func TestMergeCosreConversationPutEvidenceRules(t *testing.T) {
	cur := chstore.DefaultCosreConversation()
	on := true
	got, err := mergeCosreConversationPut(cur, cosreConversationPut{EvidenceRules: &on})
	if err != nil || !got.EvidenceRules {
		t.Fatalf("evidenceRules yazılmadı: %+v %v", got, err)
	}
	got.EvidenceRules = false
	if !reflect.DeepEqual(got, cur) {
		t.Fatalf("başka alan değişti: %+v", got)
	}
	if _, err := mergeCosreConversationPut(cur, cosreConversationPut{}); err == nil || !strings.Contains(err.Error(), "evidenceRules") {
		t.Fatalf("boş gövde hatası evidenceRules'ı anmalı: %v", err)
	}
}
