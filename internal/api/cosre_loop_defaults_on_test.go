package api

// cosre_loop_defaults_on_test.go — v0.10.2497 (operatör kararı 2026-11-29):
// araç taşıma v2, döngü-önce tur herkese ve döngü-önce istemi v2 VARSAYILAN.
// Geri dönüş Ayarlar'daki üç denetimdir: yönetici kapatınca değer saklanır.

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// Varsayılan ayarla (hiçbir blob yok) v2 sohbetinde izleyici rolündeki
// kullanıcının sorusu döngü-önce turdur: katalog 12 araçlık tablo, istem
// döngü-önce varyantı, rota loop_first.
func TestLoopSettingsDefaultOnEndToEnd(t *testing.T) {
	prev := chstore.CurrentCosreConversation()
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
	d := chstore.DefaultCosreConversation()
	if d.ToolTransport != chstore.CosreToolTransportV2 || d.LoopFirst != chstore.CosreLoopFirstAll || d.LoopPrompt != chstore.CosreLoopPromptV2 || d.ExternalToolApproval {
		t.Fatalf("varsayılan: toolTransport v2, loopFirst all, loopPrompt v2, externalToolApproval kapalı olmalı: %+v", d)
	}
	chstore.SetCosreConversation(d)
	run := lfV2Exchange(t, auth.RoleViewer, "checkout sağlığı nasıl?", &[2]string{mcptools.LFServiceHealthName, `{"service":"checkout"}`})
	if len(run.bodies) != 2 {
		t.Fatalf("araç turu + cevap turu bekleniyordu: %d model çağrısı", len(run.bodies))
	}
	offered := lfOfferedTools(t, run.bodies[0])
	// v0.10.2503 — varsayılan skill kipi server: çekirdek + seçili skill + load_skill, en çok 16 araç.
	if d.SkillMode != chstore.CosreSkillModeServer {
		t.Fatalf("varsayılan skillMode server olmalı: %q", d.SkillMode)
	}
	if len(offered) == 0 || len(offered) > mcptools.SkillMaxTools || !containsString(offered, mcptools.LFServiceHealthName) || !containsString(offered, mcptools.LoadSkillToolName) {
		t.Fatalf("varsayılanla döngü-önce kataloğu (skill kipi) sunulmalı: %v", offered)
	}
	head := copilot.SystemPromptLoopFirst()
	if sys := lfSystemPrompt(t, run.bodies[0]); !strings.HasPrefix(sys, head[:strings.Index(head, "\n1. ")]) {
		t.Fatalf("varsayılanla döngü-önce istemi gitmeli: %q", sys[:min(len(sys), 100)])
	}
	if calls := lfCallsOf(run.tools, mcptools.LFServiceHealthName); len(calls) != 1 {
		t.Errorf("service_health bir kez yürümeliydi: %+v", run.tools.snapshot())
	}
	if toolTransportOf(withToolTransport(context.Background())) == nil {
		t.Error("varsayılanla araç taşıma v2 etkin olmalı")
	}
}

// Üç durum ve tek seferlik kuşak, PUT / GET / boot boyunca: alan yok = açık;
// yönetici kapatınca blobda açık değer yazılır ve boot'ta kapalı okunur;
// v0.10.2496'nın yazdığı kuşaksız blob (her alan açıkça kapalı) boot'ta yeni
// varsayılanları alır, externalToolApproval yazıldığı gibi kalır.
func TestLoopSettingsDefaultOnExplicitOffPersists(t *testing.T) {
	c, _ := cache.NewNoop()
	s := &Server{cache: c, l1: newL1Cache(16), stats: newCacheStats(), auditQ: make(chan chstore.AuditEntry, 16)}
	st := &conversationFakeStore{}
	prevStore := cosreConversationStoreOf
	cosreConversationStoreOf = func(*Server) cosreConversationStore { return st }
	t.Cleanup(func() { cosreConversationStoreOf = prevStore })
	prev := chstore.CurrentCosreConversation()
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
	mux := http.NewServeMux()
	s.registerCosreConversationRoutes(mux)
	boot := func(raw []byte) chstore.CosreConversation {
		t.Helper()
		chstore.SetCosreConversation(chstore.DefaultCosreConversation())
		ctx := chstore.WithSettingsSnapshot(context.Background(), chstore.NewSettingsSnapshot(map[string][]byte{chstore.CosreConversationKey: raw}))
		if err := (&chstore.Store{}).LoadCosreConversation(ctx); err != nil {
			t.Fatal(err)
		}
		return chstore.CurrentCosreConversation()
	}

	// v0.10.2496'nın yazdığı blob: kuşak yok, her alan açıkça kapalı.
	oldOff := loopSettingsOff()
	oldOff.DefaultsRev, oldOff.ExternalToolApproval = 0, true
	oldRaw, _ := json.Marshal(oldOff)
	if strings.Contains(string(oldRaw), "defaultsRev") {
		t.Fatalf("test girdisi kuşaksız olmalı: %s", oldRaw)
	}
	cur := boot(oldRaw)
	if cur.ToolTransport != chstore.CosreToolTransportV2 || cur.LoopFirst != chstore.CosreLoopFirstAll || cur.LoopPrompt != chstore.CosreLoopPromptV2 ||
		!cur.StuckHint || !cur.ToolResultFence || cur.ToolDescriptions != chstore.CosreToolDescV2 || !cur.ExternalToolApproval {
		t.Fatalf("kuşaksız blob yeni varsayılanları almalı (dış araç onayı yazıldığı gibi): %+v", cur)
	}

	// Yönetici üçünü kapatır: PUT bellekteki (taşınmış) ayarın üstüne yazar.
	w := rulesDo(mux, "PUT", "/api/ai/cosre-conversation", `{"toolTransport":"v1","loopFirst":"off","loopPrompt":"v1"}`, auth.RoleAdmin, "")
	if w.Code != http.StatusOK {
		t.Fatalf("PUT %d: %s", w.Code, w.Body)
	}
	saved := st.saved
	saved.VerificationRev, saved.DefaultsRev = 1, 2 // SaveCosreConversation'ın yazdığı biçim (v0.10.2503: kuşak 2)
	raw, _ := json.Marshal(saved)
	for _, f := range []string{`"toolTransport":"v1"`, `"loopFirst":"off"`, `"loopPrompt":"v1"`, `"defaultsRev":2`, `"stuckHint":true`} {
		if !strings.Contains(string(raw), f) {
			t.Fatalf("saklı blobda %s yok: %s", f, raw)
		}
	}
	if got := boot(raw); got.ToolTransport != chstore.CosreToolTransportV1 || got.LoopFirst != chstore.CosreLoopFirstOff || got.LoopPrompt != chstore.CosreLoopPromptV1 || !got.StuckHint {
		t.Fatalf("yöneticinin kapattığı değerler boot'ta kapalı okunmalı: %+v", got)
	}
	var got chstore.CosreConversation
	if err := json.Unmarshal(rulesDo(mux, "GET", "/api/ai/cosre-conversation", "", auth.RoleViewer, "").Body.Bytes(), &got); err != nil || got.LoopFirst != chstore.CosreLoopFirstOff {
		t.Fatalf("GET kapalı değeri döndürmeli: %+v (%v)", got, err)
	}
	// Alanları hiç taşımayan blob → açık.
	if got := boot([]byte(`{"state":true,"verification":"enforce","verificationRev":1}`)); got.ToolTransport != chstore.CosreToolTransportV2 || got.LoopFirst != chstore.CosreLoopFirstAll || got.LoopPrompt != chstore.CosreLoopPromptV2 {
		t.Fatalf("alan yok → varsayılan açık beklenirdi: %+v", got)
	}
}
