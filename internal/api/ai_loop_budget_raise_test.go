package api

// QA 2026-12-19 ayar deneyi — araç metni tavanı admin ayarıyla kod
// varsayılanının ÜSTÜNE çıkabilir; sert tavan min(64 KiB, pencere/4 bayt).
// Ayar yokken (ya da pencere bilinmezken) bütçe bayt bayt bugünkü.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestLoopToolTextRaiseMax(t *testing.T) {
	cases := []struct{ def, window, want int }{
		{16384, 262144, 64 << 10}, // ölçek 8 modeli: 64 KiB
		{2048, 32768, 8192},       // 32k pencere: pencerenin 1/16'sı
		{2048, 0, 2048},           // pencere bilinmiyor: yükseltme yok
		{16384, 8192, 16384},      // tavan varsayılanın altına inmez
		{2048, 1 << 22, 64 << 10}, // mutlak tavan
	}
	for _, c := range cases {
		if got := loopToolTextRaiseMax(c.def, c.window); got != c.want {
			t.Errorf("def=%d window=%d → %d, want %d", c.def, c.window, got, c.want)
		}
	}
}

func TestNarrowLoopBudgetToolTextRaise(t *testing.T) {
	base := v2LoopCeilings(deepMode{loopScale: 8}, time.Minute, 8)
	raised := withToolTextRaise(base, 262144)
	// Ayar yok → bugünkü bütçe (yalnız işaret alanları farklı).
	got := narrowLoopBudget(chstore.AILoopBudget{}, raised)
	if got.ToolTextBytes != base.ToolTextBytes || got.toolTextRaised() {
		t.Fatalf("ayarsız: %+v", got)
	}
	if b := narrowLoopBudget(chstore.AILoopBudget{ToolTextBytes: 32 << 10, ToolTextRaise: true}, raised); b.ToolTextBytes != 32<<10 || !b.toolTextRaised() {
		t.Fatalf("yükseltme: %+v", b)
	}
	if b := narrowLoopBudget(chstore.AILoopBudget{ToolTextBytes: 1 << 20, ToolTextRaise: true}, raised); b.ToolTextBytes != 64<<10 {
		t.Fatalf("sert tavan: %+v", b)
	}
	if b := narrowLoopBudget(chstore.AILoopBudget{ToolTextBytes: 4096, ToolTextRaise: true}, raised); b.ToolTextBytes != 4096 || b.toolTextRaised() {
		t.Fatalf("daraltma: %+v", b)
	}
	// withToolTextRaise'siz tavan (eski çağıran): ayar yine yalnız daraltır.
	if b := narrowLoopBudget(chstore.AILoopBudget{ToolTextBytes: 32 << 10, ToolTextRaise: true}, base); b.ToolTextBytes != base.ToolTextBytes {
		t.Fatalf("yükseltmesiz tavan genişledi: %+v", b)
	}
	// Bu sürümden önce yazılmış (bayraksız) değer yükseltmez: eski anlam, yalnız daraltma.
	if b := narrowLoopBudget(chstore.AILoopBudget{ToolTextBytes: 32 << 10}, raised); b.ToolTextBytes != base.ToolTextBytes {
		t.Fatalf("eski blob yükseltti: %+v", b)
	}
	// PUT alanı taşıyınca bayrak konur; sıfır bayrağı düşürür.
	v := 32 << 10
	if m := mergeLoopBudgetPut(chstore.AILoopBudget{ToolTextBytes: 32 << 10}, aiLoopBudgetPut{ToolTextBytes: &v}); !m.ToolTextRaise {
		t.Fatalf("yeniden kayıt bayraksız: %+v", m)
	}
	z := 0
	if m := mergeLoopBudgetPut(chstore.AILoopBudget{ToolTextBytes: 32 << 10, ToolTextRaise: true}, aiLoopBudgetPut{ToolTextBytes: &z}); m.ToolTextRaise {
		t.Fatalf("sıfırda bayrak kaldı: %+v", m)
	}
	if m := mergeLoopBudgetPut(chstore.AILoopBudget{ToolTextBytes: 32 << 10}, aiLoopBudgetPut{}); m.ToolTextRaise {
		t.Fatalf("alansız PUT bayrak koydu: %+v", m)
	}
	// Pencere bilinmiyor: yükseltme yok.
	if b := narrowLoopBudget(chstore.AILoopBudget{ToolTextBytes: 32 << 10, ToolTextRaise: true}, withToolTextRaise(base, 0)); b.ToolTextBytes != base.ToolTextBytes {
		t.Fatalf("pencere yokken genişledi: %+v", b)
	}
}

func TestToolTextRaiseScaleConsistency(t *testing.T) {
	// Ölçek 1 modelinde (32k pencere) 8 KiB yükseltme: araç çarpanı 4, döngü kırpması 8 KiB.
	p1 := &v2LoopPlan{Budget: narrowLoopBudget(chstore.AILoopBudget{ToolTextBytes: 8192, ToolTextRaise: true}, withToolTextRaise(v2LoopCeilings(deepMode{}, time.Minute, 1), 32768))}
	if got := toolEvidenceScale(p1, 1); got != 4 {
		t.Fatalf("ölçek 1 yükseltme araç çarpanı %d", got)
	}
	if got := loopToolBytesAt(p1, 1); got != 8192 {
		t.Fatalf("ölçek 1 yükseltme döngü tavanı %d", got)
	}
	// Ölçek 8, 32 KiB: araç çarpanı ≥ ölçek (mcptools 8'de keser); plan ölçeğinde yükseltme korunur, taban inişi 2 KiB.
	p8 := &v2LoopPlan{Budget: narrowLoopBudget(chstore.AILoopBudget{ToolTextBytes: 32 << 10, ToolTextRaise: true}, withToolTextRaise(v2LoopCeilings(deepMode{}, time.Minute, 8), 262144))}
	if got := toolEvidenceScale(p8, 8); got != 16 {
		t.Fatalf("ölçek 8 yükseltme araç çarpanı %d", got)
	}
	if got := loopToolBytesAt(p8, 8); got != 32<<10 {
		t.Fatalf("plan ölçeğinde %d", got)
	}
	if got := loopToolBytesAt(p8, 1); got != chatV2ToolTextMaxBytes {
		t.Fatalf("taban inişi %d", got)
	}
	big := strings.Repeat("a", 40<<10)
	if out, cut := clampToolResultForLoopScaled(p8, big, 8); !cut || len(out) < 32<<10 {
		t.Fatalf("yükseltilmiş kırpma: cut=%v len=%d", cut, len(out))
	}
	// Yükseltmesiz plan: bugünkü davranış.
	p0 := &v2LoopPlan{Budget: narrowLoopBudget(chstore.AILoopBudget{}, withToolTextRaise(v2LoopCeilings(deepMode{}, time.Minute, 8), 262144))}
	if toolEvidenceScale(p0, 8) != 8 || loopToolBytesAt(p0, 8) != 16384 || toolEvidenceScale(p0, 1) != 1 {
		t.Fatal("yükseltmesiz plan değişti")
	}
}

func TestLoopBudgetCeilingsView(t *testing.T) {
	c := withToolTextRaise(v2LoopCeilings(deepMode{loopScale: 8}, time.Minute, 8), 262144)
	v := loopBudgetCeilingsView(chstore.AILoopBudget{}, c, 8)
	if v.ToolTextBytes != 16384 || v.ToolTextBytesMax != 64<<10 || v.ToolTextBytesEffective != 16384 || v.ToolScale != 8 {
		t.Fatalf("ayarsız görünüm: %+v", v)
	}
	v = loopBudgetCeilingsView(chstore.AILoopBudget{ToolTextBytes: 48 << 10, ToolTextRaise: true}, c, 8)
	if v.ToolTextBytesEffective != 48<<10 || v.ToolScale != 8 {
		t.Fatalf("yükseltilmiş görünüm: %+v", v)
	}
}

func TestPutLoopBudgetRejectsAboveAbsMax(t *testing.T) {
	prev := aiLoopBudgetStoreOf
	t.Cleanup(func() { aiLoopBudgetStoreOf = prev })
	aiLoopBudgetStoreOf = func(*Server) aiLoopBudgetStore { return nil }
	s := &Server{}
	// Depo yokken bile gövde doğrulaması önce değil: depo kontrolü önce gelir → 503.
	w := httptest.NewRecorder()
	s.putAILoopBudget(w, httptest.NewRequest(http.MethodPut, "/api/ai/loop-budget", strings.NewReader(`{"toolTextBytes":70000}`)))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("depo yok: %d", w.Code)
	}
	aiLoopBudgetStoreOf = func(*Server) aiLoopBudgetStore { return fakeLoopBudgetSaver{} }
	w = httptest.NewRecorder()
	s.putAILoopBudget(w, httptest.NewRequest(http.MethodPut, "/api/ai/loop-budget", strings.NewReader(`{"toolTextBytes":70000}`)))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("64 KiB üstü kabul edildi: %d %s", w.Code, w.Body)
	}
}

type fakeLoopBudgetSaver struct{}

func (fakeLoopBudgetSaver) SaveAILoopBudget(_ context.Context, b chstore.AILoopBudget) (chstore.AILoopBudget, error) {
	return b, nil
}
