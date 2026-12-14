package api

// v0.10.2494 — cosre_conversation yeni döngü ayarları varsayılan AÇIK
// (operatör kararı 2026-11-29). Bu dosya: (1) "kapalı = bayt aynı" testleri
// için açıkça kapalı taban; (2) üç durum (alan yok / true / false) PUT, GET ve
// boot yüklemesi boyunca.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/chstore"
)

// loopSettingsOff — v0.10.2494 öncesi davranış: varsayılan blob, yeni döngü
// ayarlarının hepsi AÇIKÇA kapalı, araç açıklaması v1. v0.10.2497 — varsayılanı
// açılan üç ayar da: araç taşıma v1, döngü-önce off, döngü-önce istemi v1.
func loopSettingsOff() chstore.CosreConversation {
	c := chstore.DefaultCosreConversation()
	c.ToolDescriptions = chstore.CosreToolDescV1
	c.ToolTransport, c.LoopFirst, c.LoopPrompt = chstore.CosreToolTransportV1, chstore.CosreLoopFirstOff, chstore.CosreLoopPromptV1
	c.EvidenceRules, c.StuckHint, c.StoredResults, c.ParallelTools = false, false, false, false
	c.ToolResultFence, c.ErrorSignalHint, c.ExternalToolApproval = false, false, false
	c.FastThinking = false                                      // v0.10.2499 — basit turda kısa düşünme de kapalı
	c.SkillMode, c.FollowUps = chstore.CosreSkillModeOff, false // v0.10.2501 — skill kipi ve sonraki adım çipleri de kapalı
	c.Style = false                                             // üslup varsayılanı açıldı; "kapalı = bayt aynı" tabanı açıkça kapalı
	c.ArgFill = chstore.CosreArgFillOff                         // chat_slots.go — yuva çıkarma + kapsamdan doldurma da kapalı
	return c
}

// loopFirstOff — v0.10.2497: döngü-önce tur varsayılan olarak herkese açık.
// Sözcük yönlendiricisini, guided demetlerini ya da bugünkü sohbet kataloğunu
// sınayan test kipi AÇIKÇA kapatır (Ayarlar › "Döngü-önce tur" = Kapalı; o
// yol ürünün geri dönüş yoludur). Diğer ayarlar varsayılanda kalır.
func loopFirstOff(t *testing.T) {
	t.Helper()
	setLoopFirst(t, chstore.CosreLoopFirstOff)
}

// toolTransportV1 — v0.10.2497: araç taşıma varsayılan v2. v1 davranışını
// (araç turunda cevap sınıfı tavanı, boş / kesik turun cevap sayılması) sınayan
// test kipi AÇIKÇA v1 yapar.
func toolTransportV1(t *testing.T) {
	t.Helper()
	setToolTransport(t, chstore.CosreToolTransportV1)
}

// withLoopSettingsOff — loopSettingsOff'u süreç ayarı yapar; test sonunda geri alır.
func withLoopSettingsOff(t *testing.T) {
	t.Helper()
	prev := chstore.CurrentCosreConversation()
	chstore.SetCosreConversation(loopSettingsOff())
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
}

// Alan yok → açık; yönetici PUT ile kapatınca blobda açık false yazılır, GET
// ve boot yüklemesi (LoadCosreConversation, saklı blobdan) kapalı okur.
func TestCosreConversationDefaultsOnExplicitOffPersists(t *testing.T) {
	c, _ := cache.NewNoop()
	s := &Server{cache: c, l1: newL1Cache(16), stats: newCacheStats(), auditQ: make(chan chstore.AuditEntry, 16)}
	st := &conversationFakeStore{}
	prevStore := cosreConversationStoreOf
	cosreConversationStoreOf = func(*Server) cosreConversationStore { return st }
	t.Cleanup(func() { cosreConversationStoreOf = prevStore })
	prev := chstore.CurrentCosreConversation()
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
	chstore.SetCosreConversation(chstore.DefaultCosreConversation())
	mux := http.NewServeMux()
	s.registerCosreConversationRoutes(mux)

	read := func(w *httptest.ResponseRecorder) chstore.CosreConversation {
		t.Helper()
		var got chstore.CosreConversation
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
			t.Fatalf("%d: %s", w.Code, w.Body)
		}
		return got
	}
	got := read(rulesDo(mux, "GET", "/api/ai/cosre-conversation", "", auth.RoleViewer, ""))
	if !got.StuckHint || !got.StoredResults || !got.ParallelTools || !got.EvidenceRules || !got.ErrorSignalHint || !got.ToolResultFence || got.ToolDescriptions != chstore.CosreToolDescV2 || got.ExternalToolApproval {
		t.Fatalf("GET varsayılan açık değil: %+v", got)
	}

	body := `{"stuckHint":false,"storedResults":false,"parallelTools":false,"evidenceRules":false,"errorSignalHint":false,"toolResultFence":false,"toolDescriptions":"v1"}`
	read(rulesDo(mux, "PUT", "/api/ai/cosre-conversation", body, auth.RoleAdmin, ""))
	_ = nextAudit(t, s)
	saved := st.saved
	saved.VerificationRev = 1 // SaveCosreConversation'ın yazdığı biçim
	raw, _ := json.Marshal(saved)
	for _, f := range []string{`"stuckHint":false`, `"storedResults":false`, `"parallelTools":false`, `"evidenceRules":false`, `"errorSignalHint":false`, `"toolResultFence":false`, `"toolDescriptions":"v1"`} {
		if !strings.Contains(string(raw), f) {
			t.Fatalf("saklı blobda %s yok: %s", f, raw)
		}
	}
	off := func(c chstore.CosreConversation) bool {
		return !c.StuckHint && !c.StoredResults && !c.ParallelTools && !c.EvidenceRules && !c.ErrorSignalHint && !c.ToolResultFence && c.ToolDescriptions == chstore.CosreToolDescV1
	}
	if got := read(rulesDo(mux, "GET", "/api/ai/cosre-conversation", "", auth.RoleViewer, "")); !off(got) {
		t.Fatalf("GET açık kapalıyı geri vermedi: %+v", got)
	}
	// Boot: süreç ayarı varsayılana dönmüşken saklı blob yüklenir.
	chstore.SetCosreConversation(chstore.DefaultCosreConversation())
	ctx := chstore.WithSettingsSnapshot(context.Background(), chstore.NewSettingsSnapshot(map[string][]byte{chstore.CosreConversationKey: raw}))
	if err := (&chstore.Store{}).LoadCosreConversation(ctx); err != nil {
		t.Fatal(err)
	}
	if cur := chstore.CurrentCosreConversation(); !off(cur) {
		t.Fatalf("boot yüklemesi açık kapalıyı düşürdü: %+v", cur)
	}
	// Alanları hiç taşımayan eski blob (v0.10.2492 biçimi) → açık.
	ctx = chstore.WithSettingsSnapshot(context.Background(), chstore.NewSettingsSnapshot(map[string][]byte{chstore.CosreConversationKey: []byte(`{"state":true,"verification":"enforce","verificationRev":1}`)}))
	if err := (&chstore.Store{}).LoadCosreConversation(ctx); err != nil {
		t.Fatal(err)
	}
	if cur := chstore.CurrentCosreConversation(); !cur.StuckHint || !cur.ToolResultFence || !cur.ErrorSignalHint || cur.ToolDescriptions != chstore.CosreToolDescV2 {
		t.Fatalf("alan yok → açık beklenirdi: %+v", cur)
	}
}

// v0.10.2535 (chat-improvement dilim 10) — Ayarlar'a gelen dört off | on
// anahtarı: her PUT ortak audit satırını VE alanın kendi önce / sonra satırını
// yazar; eski istemcinin gönderdiği kaldırılmış skillShadow alanı yok sayılır.
func TestCosreConversationOnOffSwitchesAudit(t *testing.T) {
	c, _ := cache.NewNoop()
	s := &Server{cache: c, l1: newL1Cache(16), stats: newCacheStats(), auditQ: make(chan chstore.AuditEntry, 16)}
	st := &conversationFakeStore{}
	prevStore := cosreConversationStoreOf
	cosreConversationStoreOf = func(*Server) cosreConversationStore { return st }
	t.Cleanup(func() { cosreConversationStoreOf = prevStore })
	prev := chstore.CurrentCosreConversation()
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
	chstore.SetCosreConversation(chstore.DefaultCosreConversation())
	mux := http.NewServeMux()
	s.registerCosreConversationRoutes(mux)

	for _, tc := range []struct{ body, detail string }{
		{`{"argFill":"off"}`, `{"before":{"argFill":"on"},"after":{"argFill":"off"}}`},
		{`{"toolRetry":"off"}`, `{"before":{"toolRetry":"on","deadlineSummary":"on"},"after":{"toolRetry":"off","deadlineSummary":"on"}}`},
		{`{"deadlineSummary":"off"}`, `{"before":{"toolRetry":"off","deadlineSummary":"on"},"after":{"toolRetry":"off","deadlineSummary":"off"}}`},
		{`{"linkCheck":"off"}`, `{"before":{"linkCheck":"on"},"after":{"linkCheck":"off"}}`},
	} {
		if w := rulesDo(mux, "PUT", "/api/ai/cosre-conversation", tc.body, auth.RoleAdmin, ""); w.Code != http.StatusOK {
			t.Fatalf("%s → %d: %s", tc.body, w.Code, w.Body)
		}
		if a := nextAudit(t, s); a.Action != "settings.cosre_conversation.update" {
			t.Fatalf("%s: ortak audit satırı yok: %+v", tc.body, a)
		}
		if a := nextAudit(t, s); a.Details != tc.detail {
			t.Fatalf("%s: alan audit satırı %q, beklenen %q", tc.body, a.Details, tc.detail)
		}
	}
	if w := rulesDo(mux, "PUT", "/api/ai/cosre-conversation", `{"skillShadow":false}`, auth.RoleAdmin, ""); w.Code != http.StatusBadRequest {
		t.Fatalf("yalnız kaldırılmış alan → %d (alan yok sayılır, istek boş sayılmalı)", w.Code)
	}
	if w := rulesDo(mux, "PUT", "/api/ai/cosre-conversation", `{"linkCheck":"on","skillShadow":false}`, auth.RoleAdmin, ""); w.Code != http.StatusOK {
		t.Fatalf("kaldırılmış alanla gelen geçerli istek → %d: %s", w.Code, w.Body)
	}
}
