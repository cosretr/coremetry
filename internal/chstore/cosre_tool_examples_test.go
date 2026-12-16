package chstore

import (
	"strings"
	"testing"
)

// Araç dizisi örnekleri dilim 1 — toolExamples: alan yok / boş / bilinmeyen =
// off (varsayılan); yazılı shadow / on okunur. Havuz sayfası sistem sayfasıdır.
func TestCosreToolExamplesParse(t *testing.T) {
	if d := DefaultCosreConversation(); d.ToolExamples != CosreToolExamplesOff {
		t.Fatalf("varsayılan %q, off beklenir", d.ToolExamples)
	}
	for _, tc := range []struct{ blob, want string }{
		{`{"defaultsRev":2,"state":true}`, CosreToolExamplesOff},
		{`{"defaultsRev":2,"state":true,"toolExamples":""}`, CosreToolExamplesOff},
		{`{"defaultsRev":2,"state":true,"toolExamples":"maybe"}`, CosreToolExamplesOff},
		{`{"defaultsRev":2,"state":true,"toolExamples":"shadow"}`, CosreToolExamplesShadow},
		{`{"state":true,"toolExamples":"on"}`, CosreToolExamplesOn},
		{``, CosreToolExamplesOff},
	} {
		got, ok := parseCosreConversation([]byte(tc.blob))
		if !ok || got.ToolExamples != tc.want {
			t.Errorf("%s → %q, beklenen %q", tc.blob, got.ToolExamples, tc.want)
		}
	}
	prev := CurrentCosreConversation()
	t.Cleanup(func() { SetCosreConversation(prev) })
	c := DefaultCosreConversation()
	c.ToolExamples = "bogus"
	SetCosreConversation(c)
	if got := CurrentCosreConversation().ToolExamples; got != CosreToolExamplesOff {
		t.Errorf("geçersiz değer varsayılana çekilmeli: %q", got)
	}
}

func TestCosreToolExamplePageIsSystem(t *testing.T) {
	if !IsSystemSavedViewPage(CosreToolExamplePage) {
		t.Fatal("havuz sayfası sistem sayfası olmalı (genel /api/views yazamaz)")
	}
}

func TestCosreToolExampleRowsOnly(t *testing.T) {
	got := cosreToolExampleRowsOnly([]SavedView{
		{ID: "toolex-1", Page: CosreToolExamplePage, Name: "example"},
		{ID: "x", Page: "traces", Name: "n"},
		{ID: "", Page: CosreToolExamplePage, Name: "example"},
		{ID: "toolex-2", Page: CosreToolExamplePage, Name: ""}, // tombstone yazılır
	})
	if len(got) != 2 || got[0].ID != "toolex-1" || got[1].ID != "toolex-2" {
		t.Fatalf("yalnız havuz sayfasının kimlikli satırları: %+v", got)
	}
}

// Kaynak okuması: argüman yalnız döngü-önce yüzeyinde, sorgu sınırlı.
func TestListCosreToolExampleSourcesSQL(t *testing.T) {
	for _, want := range []string{"position(surface, '/loop_first') > 0", "LIMIT 200000", "max_execution_time", "created_at >= toDateTime64("} {
		if !strings.Contains(listCosreToolExampleSourcesSQL, want) {
			t.Errorf("sorgu %q içermeli", want)
		}
	}
	for _, bad := range []string{"tool_output", ", answer,", "ai_feedback"} {
		if strings.Contains(listCosreToolExampleSourcesSQL, bad) {
			t.Errorf("sorgu %q okumamalı", bad)
		}
	}
}
