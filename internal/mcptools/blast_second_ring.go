package mcptools

// blast_second_ring.go — get_blast_radius'un ikinci halkası (yalnız v2 sohbeti):
// doğrudan çağıranları çağıranlar. Bir servis kapanınca kullanıcının gördüğü
// yüzey çoğu zaman bu halkadadır (ağ geçidi → mobil arka uç). Tek ek okuma:
// aynı 5 dakikalık ön-toplam, en çok 25 doğrudan çağıran, aynı pencere.

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const indirectCallerMax = 10

// indirectCallerRow — dolaylı çağıran. Calls servisin via'ya yaptığı çağrıdır;
// hepsinin incelenen servise ulaştığı ölçülmedi.
type indirectCallerRow struct {
	Service string   `json:"service"`
	Via     []string `json:"via"`
	Calls   uint64   `json:"calls_to_via"`
}

type blastBatchReader func(ctx context.Context, services []string, from, to time.Time) (map[string]chstore.BlastRadius, error)

// addSecondRing — gövdeye ikinci halkayı yazar; okunamazsa / boşsa bunu söyler.
func addSecondRing(ctx context.Context, body map[string]any, br chstore.BlastRadius, from, to time.Time, read blastBatchReader) {
	if len(br.Callers) == 0 {
		return
	}
	known := map[string]bool{br.Service: true}
	direct := make([]string, 0, len(br.Callers))
	for _, c := range br.Callers {
		known[c.Service] = true
		direct = append(direct, c.Service)
	}
	body["impact_note"] = "cascading_callers yalnız kendi açık problemi olan çağıranı sayar; 0 olması etkilenen yok demek değildir. Servis kapanırsa callers doğrudan, indirect_callers dolaylı etkilenir; ikisini ayrı yaz."
	rings, err := read(ctx, direct, from, to)
	if err != nil {
		body["indirect_callers_note"] = "çağıranları çağıran servisler okunamadı; dolaylı etki bilinmiyor"
		return
	}
	at := map[string]int{}
	var rows []indirectCallerRow
	for _, via := range direct {
		for _, c := range rings[via].Callers {
			if known[c.Service] {
				continue
			}
			i, ok := at[c.Service]
			if !ok {
				i = len(rows)
				at[c.Service] = i
				rows = append(rows, indirectCallerRow{Service: c.Service})
			}
			rows[i].Via = append(rows[i].Via, via)
			rows[i].Calls += c.Calls
		}
	}
	if len(rows) == 0 {
		body["indirect_callers_note"] = "bu pencerede doğrudan çağıranları çağıran başka servis görülmedi"
		return
	}
	slices.SortStableFunc(rows, func(a, b indirectCallerRow) int {
		return cmp.Or(cmp.Compare(b.Calls, a.Calls), cmp.Compare(a.Service, b.Service))
	})
	body["indirect_callers_total"] = len(rows)
	body["indirect_callers"] = rows[:min(len(rows), indirectCallerMax)]
}
