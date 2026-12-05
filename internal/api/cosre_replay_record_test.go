package api

// replay dilim 1 — kayıt: araç sonucu modelin gördüğü boyda saklanır
// (tavan modelin tavanından türer), tur kapsamı (env + aralık) satıra girer,
// yazıcı kuyruğunun bayt tavanı araç çıktılarını da sayar.

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
)

func TestCosreToolOutputCapDerivedFromModelCap(t *testing.T) {
	if cosreToolOutputMax != chatToolResultMaxRunes*utf8.UTFMax+cosreToolOutputNoteRoom {
		t.Fatalf("tavan modelin tavanından türemeli: %d", cosreToolOutputMax)
	}
	if cosreToolOutputMax <= chatStepPreviewMax {
		t.Fatalf("saklanan tavan tel önizlemesinden büyük olmalı: %d", cosreToolOutputMax)
	}
	if !strings.Contains(sprintfTruncNote(1, 2), cosreModelTruncMarker) {
		t.Fatal("kırpma işareti modelin kırpma notunda geçmeli")
	}
}

func TestChatExchangeModelViewOverridesPreview(t *testing.T) {
	x := newChatExchange("ex1", "q", false, time.Now())
	emit := x.tap(withStepIDs(func(string, any) {}))
	big := strings.Repeat("ş", 5000) // 10 000 bayt: 4 KiB önizlemeyi aşar, modelin 6000 rune tavanının altında
	i := emitStepChip(emit, "get_service_health", `{"service":"checkout"}`)
	emitStepEvidence(emit, i, "get_service_health", big, nil)
	j := emitStepChip(emit, "query_logs", `{}`)
	emitStepEvidence(emit, j, "query_logs", "", fmt.Errorf("timeout"))

	r := buildCosreInteraction(x, "loop", copilot.CallMeta{}, "ok", "", time.Now())
	if got := len(r.Tools[0].Output); got > chatStepPreviewMax {
		t.Fatalf("model görünümü bildirilmeden önizleme: %d", got)
	}
	x.noteToolModelView(i, big)
	x.noteToolModelView(j, "hata gövdesi")                              // hatalı araçta çıktı yazılmaz
	x.noteToolModelView(99, "yok")                                      // bilinmeyen adım: no-op
	x.noteToolModelView(i, strings.Repeat("x", cosreToolOutputMax+500)) // tavana kırpılır
	r = buildCosreInteraction(x, "loop", copilot.CallMeta{}, "ok", "", time.Now())
	if got := len(r.Tools[0].Output); got != cosreToolOutputMax {
		t.Fatalf("model görünümü tavana kırpılmalı: %d", got)
	}
	if r.Tools[0].Bytes != uint32(len(big)) {
		t.Fatalf("bytes gerçek boy kalmalı: %d", r.Tools[0].Bytes)
	}
	if r.Tools[1].Output != "" || r.Tools[1].OK {
		t.Fatalf("hatalı araç: %+v", r.Tools[1])
	}
	x2 := newChatExchange("ex2", "q", false, time.Now())
	emit2 := x2.tap(withStepIDs(func(string, any) {}))
	k := emitStepChip(emit2, "get_service_health", `{}`)
	emitStepEvidence(emit2, k, "get_service_health", big, nil)
	x2.noteToolModelView(k, big)
	if got := buildCosreInteraction(x2, "loop", copilot.CallMeta{}, "ok", "", time.Now()).Tools[0].Output; got != big {
		t.Fatalf("model görünümü aynen saklanmalı: %d bayt", len(got))
	}
}

func TestChatExchangeScopeFields(t *testing.T) {
	cases := []struct {
		env         string
		rangeS, toM int64
		wantEnv     string
		wantR       uint32
		wantTo      int64
	}{
		{" uat ", 3600, 0, "uat", 3600, 0},
		{"", 0, 0, "", 0, 0},
		{"prod", -5, -1, "prod", 0, 0},
		{"prod", 1 << 40, 1700000000000, "prod", 1<<32 - 1, 1700000000000},
		{strings.Repeat("e", 300), 60, 0, strings.Repeat("e", cosreEnvMax), 60, 0},
	}
	for _, c := range cases {
		x := newChatExchange("ex", "q", false, time.Now())
		x.setScope(c.env, c.rangeS, c.toM)
		r := buildCosreInteraction(x, "loop", copilot.CallMeta{}, "ok", "", time.Now())
		if r.Env != c.wantEnv || r.RangeS != c.wantR || r.RangeToMs != c.wantTo {
			t.Errorf("%q/%d/%d → %q/%d/%d", c.env, c.rangeS, c.toM, r.Env, r.RangeS, r.RangeToMs)
		}
	}
	var nilX *chatExchange
	nilX.setScope("x", 1, 1)
	nilX.noteToolModelView(1, "x")
}

// Kuyruğun bayt tavanı araç çıktılarını da sayar: aşımda önce bloklar, sonra
// çıktılar tel önizlemesi boyuna iner; satır yine yazılır, flush iade eder.
func TestCosreWriterByteBudgetCountsToolOutputs(t *testing.T) {
	// Sayılan: blok zarfı + araç çıktısının tel önizlemesini AŞAN kısmı (önizleme
	// boyu eski taban: 2048 satırlık kanal sayısıyla zaten sınırlı).
	if got := cosreRowBytes(chstore.CosreInteraction{Blocks: "abc", Tools: []chstore.CosreTool{{Output: "12345"}, {Output: strings.Repeat("x", chatStepPreviewMax+7)}}}); got != 10 {
		t.Fatalf("satır baytı %d", got)
	}
	sink := &captureCosreSink{}
	w := newCosreInteractionWriter(sink)
	w.bytesCap = 40 << 10
	out := strings.Repeat("o", 20<<10)
	row := func(k int) chstore.CosreInteraction {
		return chstore.CosreInteraction{ExchangeID: fmt.Sprintf("x%d", k), Blocks: strings.Repeat("b", 1<<10),
			Tools: []chstore.CosreTool{{Name: "a", OK: true, Output: out}}}
	}
	for k := 0; k < 4; k++ {
		w.enqueue(row(k))
	}
	if got := w.outputsClipped.Load(); got != 2 {
		t.Fatalf("çıktısı kırpılan satır %d (beklenen 2)", got)
	}
	if got := w.pendingBytes.Load(); got > w.bytesCap {
		t.Fatalf("bekleyen bayt tavanı aştı: %d", got)
	}
	go w.run()
	deadline := time.After(5 * time.Second)
	for sink.count() < 4 {
		select {
		case <-deadline:
			t.Fatalf("flush olmadı (%d)", sink.count())
		case <-time.After(20 * time.Millisecond):
		}
	}
	for k, r := range sink.all() {
		full := k < 2
		if (len(r.Tools[0].Output) == len(out)) != full || r.ExchangeID != fmt.Sprintf("x%d", k) {
			t.Errorf("satır %d: çıktı %d bayt, blok %d", k, len(r.Tools[0].Output), len(r.Blocks))
		}
		if !full && (len(r.Tools[0].Output) > chatStepPreviewMax || r.Blocks != "") {
			t.Errorf("satır %d: kırpılmış satırda blok/çıktı: %d %d", k, len(r.Blocks), len(r.Tools[0].Output))
		}
	}
	for w.pendingBytes.Load() != 0 {
		select {
		case <-deadline:
			t.Fatalf("flush bütçeyi iade etmedi: %d", w.pendingBytes.Load())
		case <-time.After(10 * time.Millisecond):
		}
	}
}
