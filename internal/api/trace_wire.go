package api

// trace_wire.go — v0.10.2546 (operator-reported, prod 2026-12-04): kısmi
// trace yanıtı ~67 MB (5.000 span ≈ span başına ~13 KB). En büyük kalem her
// span'de AYNEN yinelenen kaynak (resource) öznitelikleri: bir pod'un ~40
// k8s / process / host özniteliği o pod'un her span'inde tekrar yazılıyordu.
//
// Tel biçimi: gövdede `resources` (tekil kaynak sözlükleri) + her span'de
// `resIdx` (dizin); span'in `resourceAttributes` alanı telde YOK. Önyüz
// alırken tek noktada geri açar (lib/traceWire.ts expandTraceResources):
// span.resourceAttributes okuyan mevcut kod değişmez, aynı kaynağı taşıyan
// span'ler bellekte AYNI nesneyi paylaşır. Değer kırpılmaz — span ayrıntısı
// tam metni görür.
//
// Her trace'e uygulanır (yalnız kısmi trace'e değil): tek tel şekli, tek
// çözücü; küçük trace'te de pod başına tekrar eder. Go tarafı (bundle'ın log
// penceresi, CoSRE açıklama girdisi) []chstore.SpanRow ile çalışmaya devam
// eder — dönüşüm yalnız JSON gövdesinde.

import (
	"sort"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// traceWireSpan — telde span: SpanRow'un bütün alanları, resourceAttributes
// HARİÇ (dıştaki aynı JSON adlı alan baskın; nil + omitempty → yazılmaz).
type traceWireSpan struct {
	chstore.SpanRow
	ResourceAttributes map[string]string `json:"resourceAttributes,omitempty"`
	ResIdx             int               `json:"resIdx"`
}

// dedupTraceResources — SAF: span'lerin kaynak özniteliklerini tekilleştirir.
// Dizin ilk görülme sırasıyla; boş / nil kaynak da bir girdidir (önyüz {}
// görür, bugünkü nil → {} davranışıyla aynı). Değerler kopyalanmaz, kırpılmaz.
func dedupTraceResources(spans []chstore.SpanRow) ([]traceWireSpan, []map[string]string) {
	out := make([]traceWireSpan, len(spans))
	resources := make([]map[string]string, 0, 8)
	index := make(map[string]int, 8)
	var sb strings.Builder
	keys := make([]string, 0, 64)
	for i := range spans {
		ra := spans[i].ResourceAttributes
		keys = keys[:0]
		for k := range ra {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		sb.Reset()
		for _, k := range keys {
			sb.WriteString(k)
			sb.WriteByte(0)
			sb.WriteString(ra[k])
			sb.WriteByte(0)
		}
		key := sb.String()
		idx, ok := index[key]
		if !ok {
			idx = len(resources)
			index[key] = idx
			m := ra
			if m == nil {
				m = map[string]string{}
			}
			resources = append(resources, m)
		}
		out[i] = traceWireSpan{SpanRow: spans[i], ResIdx: idx}
	}
	return out, resources
}

// setTraceWireSpans — gövdeye tekilleştirilmiş span'leri ve sözlüğü yazar.
func setTraceWireSpans(out map[string]any, spans []chstore.SpanRow) {
	wire, res := dedupTraceResources(spans)
	out["spans"] = wire
	out["resources"] = res
}
