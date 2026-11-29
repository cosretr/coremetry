package api

// chat_round_source_test.go — v0.10.2495 (loop-first audit dilim 1, A):
// loop_stop künyesinin model turu sayaçları gerçek handler'dan. Sözleşme:
// yapılandırılmış / metinden / çağrısız turlar ve finish_reason=length
// tamponlu (JSON) ve akan (SSE) uçta aynı sayılır; sayaçlar künyenin SONUNA
// eklenir, S4'ün okuduğu anahtarlar yerinde kalır.

import (
	"fmt"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/cosrelearn"
)

func TestLoopStopRoundSources(t *testing.T) {
	toolTransportV1(t)         // v0.10.2497 — araç taşıma varsayılan v2; bu test v1 davranışını sınar
	loopFirstOff(t)            // v0.10.2497 — döngü-önce varsayılan açık; bu test yönlendiriciyi / bugünkü kataloğu sınar
	want := map[string][4]int{ // struct, text, nocall, length
		"structured":   {1, 0, 1, 0},
		"length_args":  {1, 0, 1, 1},
		"length_final": {1, 0, 1, 1},
		"empty_final":  {1, 0, 1, 0},
		"text_call":    {0, 1, 1, 0},
	}
	for _, sc := range transportScenarios() {
		w, ok := want[sc.name]
		if !ok {
			continue // object_args: tamponlu yolda v1 hatası, akışta yapılandırılmış — ayrı
		}
		for _, sse := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s_sse=%v", sc.name, sse), func(t *testing.T) {
				var d string
				runTransportScenarioSink(t, sc, sse, false, func(o evalAgentOutcome) { d = o.LoopStop })
				l := cosrelearn.ParseLoopStopDetail(d)
				if got := [4]int{l.StructRounds, l.TextRounds, l.NocallRounds, l.LengthRounds}; got != w {
					t.Fatalf("sayaçlar %v, beklenen %v (%q)", got, w, d)
				}
				if !strings.HasPrefix(d, "stop=") || !strings.Contains(d, " calls=") ||
					strings.Index(d, " schema_bytes=") > strings.Index(d, " struct_rounds=") {
					t.Fatalf("anahtar sırası bozuk: %q", d)
				}
			})
		}
	}
}
