package api

// chat_loop_first_prompt_test.go — v0.10.2497 (loop-first audit dilim 4):
// döngü-önce istem varyantı (cosre_conversation.loopPrompt = v1 | v2).

import (
	"encoding/json"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/copilot/styledialogs"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

func setLoopPrompt(t *testing.T, v string) {
	t.Helper()
	prev := chstore.CurrentCosreConversation()
	c := prev
	c.LoopPrompt = v
	chstore.SetCosreConversation(c)
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
}

var lfRuleLine = regexp.MustCompile(`(?m)^\d+\. `)

// Audit Bölüm 4 tavanları: statik istem (kurallar + dört örnek) ≤ 3.072 B ve
// en çok 10 kural; katalog ≤ 12 araç ve ≤ 12.288 B (iki açıklama değerinde).
func TestLoopFirstPromptBudget(t *testing.T) {
	p := loopFirstStaticPrompt()
	rules := len(lfRuleLine.FindAllString(copilot.SystemPromptLoopFirst(), -1))
	t.Logf("döngü-önce statik istem %d B (kural gövdesi %d B, örnek bloğu %d B), %d kural",
		len(p), len(copilot.SystemPromptLoopFirst()), len(p)-len(copilot.SystemPromptLoopFirst()), rules)
	if len(p) > copilot.LoopFirstPromptMaxBytes {
		t.Errorf("statik istem %d B > tavan %d B", len(p), copilot.LoopFirstPromptMaxBytes)
	}
	if rules == 0 || rules > copilot.LoopFirstPromptMaxRules {
		t.Errorf("%d kural; en çok %d", rules, copilot.LoopFirstPromptMaxRules)
	}
	tools := loopFirstTestCatalog(t)
	for _, guided := range []bool{false, true} {
		size := specCatalogSize(loopFirstSpecs(tools, guided))
		if size.Tools > mcptools.LoopFirstMaxTools || size.Bytes() > mcptools.LoopFirstMaxBytes {
			t.Errorf("katalog (toolDescriptions v2=%v) %d araç, %d B; tavan %d araç, %d B", guided, size.Tools, size.Bytes(), mcptools.LoopFirstMaxTools, mcptools.LoopFirstMaxBytes)
		}
	}
}

// İstem yalnız 12 döngü-önce aracından ad anar; biçim zorunluluğu ("Özet:",
// tablo, numaralı liste) ve kodun zorladığı kurallar (bağlam aracı) yoktur;
// operatör taslağının iki kuralı ve gerçek bütçeye çevrilen tavan cümlesi vardır.
func TestLoopFirstPromptContent(t *testing.T) {
	p := loopFirstStaticPrompt()
	s, _ := newLoopTestServer(t, noLLM(t), "u-lf")
	d := s.mcpDeps()
	for _, list := range [][]mcp.Tool{mcptools.ToolList(d), mcptools.V2ToolList(d, "full"), mcptools.V2OnlyTools(d), loopFirstTestCatalog(t)} {
		for _, tl := range list {
			if !mcptools.IsLoopFirstTool(tl.Name) && regexp.MustCompile(`\b`+regexp.QuoteMeta(tl.Name)+`\b`).MatchString(p) {
				t.Errorf("istem tablo dışı araç adı anıyor: %s", tl.Name)
			}
		}
	}
	for _, banned := range []string{"Özet:", "**Özet", "tablo", "numaralı", "set_context", "render_chart", "uyarı kutusu"} {
		if strings.Contains(p, banned) {
			t.Errorf("istemde %q olmamalı", banned)
		}
	}
	for _, want := range []string{
		"Bir adımda ya araç çağrısı ya nihai cevap",
		"Bu çağrıyı, araç sonucu düz bilgi olarak sunulsaydı da yapar mıydım?",
		"İlk cümle doğrudan cevaptır", "bakamadım", "telemetri yok", "resolve_entity",
		// v0.10.2501 — iş arkadaşı üslubu: "sen", sade ve kısa, rapor dili yok, son cümlede doğal öneri.
		"Bir iş arkadaşı gibi konuşur", `"sen" de`, "sade sözcükler, kısa cümleler", "Başlık, rapor dili ve resmî yazışma kalıbı yok",
		"övgü, özür ve emoji de yok", "doğal bir öneri ya da soruyla bitir", "en fazla bir tane, cevabın son cümlesinde",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("istemde %q yok", want)
		}
	}
	if got := copilot.WithLoopBudget(p, 14, 8); got == p || !strings.Contains(got, copilot.LoopCallCapSentence(14, 8)) {
		t.Error("tavan cümlesi mevcut gerçek bütçe cümlesi olmalı (WithLoopBudget çevirir)")
	}
	// Dört örnek, spec'in sırasıyla; her biri metniyle istemde.
	var ids []string
	for _, d := range styledialogs.LoopFirst() {
		ids = append(ids, d.ID)
		if !strings.Contains(p, d.Text) {
			t.Errorf("%s örneği istemde yok", d.ID)
		}
	}
	if !reflect.DeepEqual(ids, []string{"lf-takip", "lf-belirsiz", "lf-sonuc-yok", "lf-konu-degisimi"}) {
		t.Errorf("örnek sırası: %v", ids)
	}
	// Üslup setinin seçimi döngü-önce örneklerini görmez (üslup açıkken bugünkü istem baytı değişmez).
	for _, mode := range []styledialogs.Mode{styledialogs.ModeLoop, styledialogs.ModeGuided, styledialogs.ModeGeneral} {
		for _, c := range append([]string{""}, styledialogs.Classes...) {
			for _, id := range styledialogs.Select(c, "", mode) {
				if strings.HasPrefix(id, styledialogs.LoopFirstPrefix) {
					t.Errorf("üslup seçimi döngü-önce örneğini aldı: %s", id)
				}
			}
		}
	}
	// Değişken bloklar statik kısmın ARKASINDA.
	if got := loopFirstPromptV2("Kullanıcı: u1", "\nDURUM"); !strings.HasPrefix(got, p) || !strings.HasSuffix(got, "\n\nKullanıcı: u1\nDURUM") {
		t.Errorf("değişken bloklar sonda olmalı: %q", got[len(p):])
	}
}

func lfSystemPrompt(t *testing.T, body []byte) string {
	t.Helper()
	var b struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(body, &b); err != nil || len(b.Messages) == 0 || b.Messages[0].Role != "system" {
		t.Fatalf("sistem mesajı okunamadı: %v", err)
	}
	return b.Messages[0].Content
}

// Tel üstünde: v2 yalnız döngü-önce turda geçerlidir. loopPrompt v1 iken
// döngü-önce tur bugünkü istemi gönderir (bayt aynı); v2 iken sistem mesajı
// kural gövdesiyle başlar ve bugünkü çekirdeği taşımaz; döngü-önce kapalıyken
// v2 değeri hiçbir isteği değiştirmez.
func TestLoopFirstPromptVariantOnTheWire(t *testing.T) {
	call := &[2]string{mcptools.LFServiceHealthName, `{"service":"checkout"}`}
	const q = "checkout sağlığı nasıl?"
	head := copilot.SystemPromptLoopFirst()
	head = head[:strings.Index(head, "\n1. ")] // kimlik cümlesi + KURALLAR başlığı

	setLoopFirst(t, chstore.CosreLoopFirstAll)
	setLoopPrompt(t, chstore.CosreLoopPromptV1)
	v1 := lfV2Exchange(t, auth.RoleViewer, q, call)
	if len(v1.bodies) != 2 {
		t.Fatalf("v1: %d model çağrısı", len(v1.bodies))
	}
	if sys := lfSystemPrompt(t, v1.bodies[0]); strings.Contains(sys, head) {
		t.Fatal("loopPrompt v1 iken döngü-önce istem varyantı gitmemeli")
	}

	setLoopPrompt(t, chstore.CosreLoopPromptV2)
	v2 := lfV2Exchange(t, auth.RoleViewer, q, call)
	setLoopPrompt(t, "") // alan boş = varsayılan (v0.10.2497: v2)
	if again := lfV2Exchange(t, auth.RoleViewer, q, call); chstore.DefaultCosreConversation().LoopPrompt != chstore.CosreLoopPromptV2 || !reflect.DeepEqual(lfDigests(again.bodies), lfDigests(v2.bodies)) {
		t.Error("boş değer varsayılanla (v2) aynı istek gövdelerini üretmeli")
	}
	setLoopPrompt(t, chstore.CosreLoopPromptV2)
	if len(v2.bodies) != 2 {
		t.Fatalf("v2: %d model çağrısı", len(v2.bodies))
	}
	sys := lfSystemPrompt(t, v2.bodies[0])
	if !strings.HasPrefix(sys, head) {
		t.Fatalf("v2 sistem mesajı kural gövdesiyle başlamalı: %q", sys[:min(len(sys), 120)])
	}
	for _, d := range styledialogs.LoopFirst() {
		if !strings.Contains(sys, d.Text) {
			t.Errorf("v2 sistem mesajında %s örneği yok", d.ID)
		}
	}
	if n := len(lfRuleLine.FindAllString(sys, -1)); n > copilot.LoopFirstPromptMaxRules {
		t.Errorf("v2 sistem mesajında %d numaralı kural; en çok %d", n, copilot.LoopFirstPromptMaxRules)
	}
	for _, old := range []string{"**Özet:**", "set_context", "SON KONTROL"} {
		if strings.Contains(sys, old) {
			t.Errorf("v2 sistem mesajı bugünkü istemin %q parçasını taşıyor", old)
		}
	}
	if !strings.Contains(sys, "tool çağrısı ve") || strings.Contains(sys, "%d") {
		t.Error("v2 sistem mesajı gerçek bütçe cümlesini taşımalı")
	}
	if len(sys) >= len(lfSystemPrompt(t, v1.bodies[0])) {
		t.Errorf("v2 sistem mesajı (%d B) bugünkünden (%d B) kısa olmalı", len(sys), len(lfSystemPrompt(t, v1.bodies[0])))
	}

	// Döngü-önce kapalı: loopPrompt v2 hiçbir isteği değiştirmez.
	old := &[2]string{"compare_periods", `{"service":"checkout"}`}
	setLoopFirst(t, chstore.CosreLoopFirstOff)
	withV2 := lfV2Exchange(t, auth.RoleViewer, lfLoopQuestion, old)
	setLoopPrompt(t, chstore.CosreLoopPromptV1)
	withV1 := lfV2Exchange(t, auth.RoleViewer, lfLoopQuestion, old)
	if len(withV1.bodies) == 0 || !reflect.DeepEqual(lfDigests(withV2.bodies), lfDigests(withV1.bodies)) || withV2.stream != withV1.stream {
		t.Error("döngü-önce kapalıyken loopPrompt değeri istek gövdesini ya da akışı değiştirmemeli")
	}
}

// PUT / GET / audit: bilinmeyen değer 400, admin dışı 403, değişim ayrı audit satırı.
func TestCosreLoopPromptPutGetAudit(t *testing.T) {
	c, _ := cache.NewNoop()
	s := &Server{cache: c, l1: newL1Cache(16), stats: newCacheStats(), auditQ: make(chan chstore.AuditEntry, 16)}
	st := &conversationFakeStore{}
	prevStore := cosreConversationStoreOf
	cosreConversationStoreOf = func(*Server) cosreConversationStore { return st }
	t.Cleanup(func() { cosreConversationStoreOf = prevStore })
	setLoopPrompt(t, chstore.CosreLoopPromptV1)
	mux := http.NewServeMux()
	s.registerCosreConversationRoutes(mux)
	if w := rulesDo(mux, "GET", "/api/ai/cosre-conversation", "", auth.RoleViewer, ""); !strings.Contains(w.Body.String(), `"loopPrompt":"v1"`) {
		t.Fatalf("GET: %s", w.Body)
	}
	if w := rulesDo(mux, "PUT", "/api/ai/cosre-conversation", `{"loopPrompt":"v3"}`, auth.RoleAdmin, ""); w.Code != http.StatusBadRequest {
		t.Fatalf("geçersiz değer %d", w.Code)
	}
	if w := rulesDo(mux, "PUT", "/api/ai/cosre-conversation", `{"loopPrompt":"v2"}`, auth.RoleEditor, ""); w.Code != http.StatusForbidden {
		t.Fatalf("editor %d", w.Code)
	}
	w := rulesDo(mux, "PUT", "/api/ai/cosre-conversation", `{"loopPrompt":"v2"}`, auth.RoleAdmin, "")
	if w.Code != http.StatusOK || chstore.CurrentCosreConversation().LoopPrompt != chstore.CosreLoopPromptV2 || st.saved.LoopPrompt != chstore.CosreLoopPromptV2 {
		t.Fatalf("PUT %d: %s", w.Code, w.Body)
	}
	_ = nextAudit(t, s) // ortak satır
	if a := nextAudit(t, s); a.Details != `{"before":{"loopPrompt":"v1"},"after":{"loopPrompt":"v2"}}` {
		t.Fatalf("loopPrompt audit = %+v", a)
	}
	if w := rulesDo(mux, "PUT", "/api/ai/cosre-conversation", `{"stuckHint":true}`, auth.RoleAdmin, ""); w.Code != http.StatusOK {
		t.Fatalf("PUT %d", w.Code)
	}
	_ = nextAudit(t, s)
	if len(s.auditQ) != 0 || chstore.CurrentCosreConversation().LoopPrompt != chstore.CosreLoopPromptV2 {
		t.Fatal("ilgisiz alan istem varyantını değiştirdi ya da ek audit satırı yazdı")
	}
}

// v0.10.2501 — örnek diyalogların son cümlesindeki öneri, öneri algılayıcısının
// okuduğu biçimdedir (son paragraf, "İstersen …" + tek tür); öneri taşımayan
// örnek öneri üretmez. Böylece "evet" cevabı bir sonraki turda öneriyi yürütür.
func TestLoopFirstDialogueOffersAreDetected(t *testing.T) {
	want := map[string]string{"lf-takip": "traces", "lf-belirsiz": "", "lf-sonuc-yok": "logs", "lf-konu-degisimi": "deploys"}
	for _, d := range styledialogs.LoopFirst() {
		lines := strings.Split(d.Text, "\n")
		last := strings.TrimPrefix(lines[len(lines)-1], "C: ")
		kind := ""
		if o := detectOffer(last, "checkout", time.Now(), false); o != nil {
			kind = o.Kind
		}
		if w, ok := want[d.ID]; !ok || kind != w {
			t.Errorf("%s: son cümleden okunan öneri %q, beklenen %q: %q", d.ID, kind, w, last)
		}
	}
}
