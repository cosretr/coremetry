package api

import (
	"sort"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// trace_header_codes.go — v0.10.2525: trace başlığının FUNCTION / CHANNEL
// çipleri ve operasyon çipinin fonksiyon kodu listesi SUNUCUDA, trace
// açıklamasıyla aynı kod biçimi kuralıyla (traceBizCode) seçilir. Önyüzdeki
// kural kopyası (oracleFunctionOps bizCode) kalktı: iki tanım ıraksayamaz.
// GET /api/traces/{id} ve bundle gövdesine "headerCodes" olarak eklenir
// (ek alan; ek istek yok).
//
// Sıra önyüzün v0.10.1497 kuralıyla AYNI: span'ler başlangıç zamanına göre
// (kararlı) sıralanır; kök = ebeveynsiz ilk span, yoksa en erken span; sonra
// giriş (server / consumer) span'leri, sonra kalan span'ler. Span başına
// anahtar sırası aşağıdaki listelerdeki gibi; anahtar yazımı span'de
// görüldüğü gibi taşınır (Traces süzgeci harf duyarlı).

// traceHeaderFunctionKeys / traceHeaderChannelKeys — span attribute'unda
// fonksiyon / kanal kodunu taşıyan yazımlar (öncelik sırasıyla).
var (
	traceHeaderFunctionKeys = []string{"FUNCTION_CODE", "function_code"}
	traceHeaderChannelKeys  = []string{"CHANNEL_CODE", "channel_code", "channel.code"}
)

// traceHeaderFunctionCodesMax — operasyon çipinin sözlük adayları için
// toplanan tekil fonksiyon kodu tavanı.
const traceHeaderFunctionCodesMax = 5

// traceHeaderCode — kod + span'de görülen anahtar yazımı.
type traceHeaderCode struct {
	Key  string `json:"key"`
	Code string `json:"code"`
}

// traceHeaderCodes — başlık çiplerinin okuduğu, biçimi denetlenmiş kodlar.
type traceHeaderCodes struct {
	Function *traceHeaderCode `json:"function,omitempty"`
	Channel  *traceHeaderCode `json:"channel,omitempty"`
	// FunctionCodes — span sırasıyla (yanıttaki sıra) tekil fonksiyon kodları, ≤5.
	FunctionCodes []traceHeaderCode `json:"functionCodes"`
}

// buildTraceHeaderCodes — SAF.
func buildTraceHeaderCodes(spans []chstore.SpanRow) traceHeaderCodes {
	out := traceHeaderCodes{FunctionCodes: []traceHeaderCode{}}
	seen := map[string]bool{}
collect:
	for i := range spans {
		for _, k := range traceHeaderFunctionKeys {
			c := traceBizCode(spans[i].Attributes[k])
			if c == "" || seen[c] {
				continue
			}
			seen[c] = true
			out.FunctionCodes = append(out.FunctionCodes, traceHeaderCode{Key: k, Code: c})
			if len(out.FunctionCodes) >= traceHeaderFunctionCodesMax {
				break collect
			}
		}
	}

	if len(spans) == 0 {
		return out
	}
	idx := make([]int, len(spans))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return spans[idx[a]].StartTime < spans[idx[b]].StartTime })
	root := idx[0]
	for _, i := range idx {
		if spans[i].ParentSpanID == "" {
			root = i
			break
		}
	}
	ordered := make([]int, 0, len(idx))
	ordered = append(ordered, root)
	for _, i := range idx {
		if i != root && isEntrySpanKind(spans[i].Kind) {
			ordered = append(ordered, i)
		}
	}
	for _, i := range idx {
		if i != root && !isEntrySpanKind(spans[i].Kind) {
			ordered = append(ordered, i)
		}
	}
	first := func(keys []string) *traceHeaderCode {
		for _, i := range ordered {
			for _, k := range keys {
				if c := traceBizCode(spans[i].Attributes[k]); c != "" {
					return &traceHeaderCode{Key: k, Code: c}
				}
			}
		}
		return nil
	}
	out.Function = first(traceHeaderFunctionKeys)
	out.Channel = first(traceHeaderChannelKeys)
	return out
}
