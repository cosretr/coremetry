package ml

// metric_isolation.go — metrik ML ifadelerinin birbirinden yalıtımı
// (trace_red_isolation.go kuralının metrik karşılığı).
//
// Bir ailenin ifadeleri TEK backoff anahtarını paylaşıyordu: client_p95
// (histogram) düşünce aynı tikteki client_5xx hiç sorulmuyor, ucuz bir
// ifadenin başarısı da pahalı ifadenin sayacını sıfırlıyordu. Anahtar artık
// ifade başına; ölçülemeyen ifadenin açık koşusu tutulur, kardeş ifadelerinki
// normal kapanır.

import (
	"maps"
	"slices"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// metricMiss — bir ailenin son tikte ölçülemeyen ifadeleri.
type metricMiss struct {
	why     map[string]string // ifade kimliği → neden
	partial bool              // ailenin başka ifadesi ölçüldü
}

// note — SAF: tik durumundaki not (Settings › ML).
func (m metricMiss) note() string {
	parts := make([]string, 0, len(m.why))
	for _, id := range slices.Sorted(maps.Keys(m.why)) {
		parts = append(parts, id+": "+m.why[id])
	}
	head := "ölçülemedi: "
	if m.partial {
		head = "kısmen ölçülüyor: "
	}
	return head + strings.Join(parts, "; ")
}

// metricBackoffKey — SAF: ifadenin backoff anahtarı; canlı tik ile geçmiş
// doldurma (baseline_backfill.go) aynı anahtarı kullanır.
func metricBackoffKey(family, id string) string { return "metric:" + family + ":" + id }

// metricExprOf — SAF: olayın Code'undan (part) ifade kimliği: "aile|ifade" ya
// da "aile|ifade#topic".
func metricExprOf(code string) string {
	_, id, _ := strings.Cut(code, "|")
	id, _, _ = strings.Cut(id, kafkaTopicSep)
	return id
}

func (d *MetricML) setMiss(m map[string]metricMiss) {
	d.mu.Lock()
	d.miss = m
	d.mu.Unlock()
}

// runBlind — recorder kancası: açık koşunun İFADESİ son tikte ölçülemedi mi.
// İfadesi bilinmeyen koşu, ailenin herhangi bir ifadesi düştüyse tutulur.
func (d *MetricML) runBlind(ev chstore.MLEvent) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	m, ok := d.miss[ev.Detector]
	if !ok {
		return false
	}
	id := metricExprOf(ev.Code)
	if id == "" {
		return true
	}
	_, ok = m.why[id]
	return ok
}
