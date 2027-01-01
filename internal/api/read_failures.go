package api

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"slices"
	"sync"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// readFailures — bir cevabın OKUNAMAYAN bölümleri (operatör 2027-01-01:
// "Okunamayan veriyi sorun yok gösteren ekranları düzelt").
//
// Bir uç birkaç okumadan bir gövde kurar; ikincil okumalardan biri düşünce
// gövde yine döner ama bölümün adı `failed` listesine girer. Ekran o bölüme
// "okunamadı" yazar; "yok" / "0" / yeşil nokta yazmaz. Bölümü okunamayan gövde
// önbelleğe yazılmaz (wrap), yoksa kısa bir kesinti TTL boyunca boş liste
// olarak dolaşır. Ana okuma düşerse bu tip kullanılmaz: uç hata döner.
//
// Ham hata yalnız loga gider (iç adres taşıyabilir); gövdeye bölüm adı girer.
type readFailures struct {
	scope string // log öneki, ör. "shift"
	mu    sync.Mutex
	names []string
}

func newReadFailures(scope string) *readFailures { return &readFailures{scope: scope} }

// note — okuma düştüyse bölümü kaydeder ve true döner. nil alıcı: yalnız karar.
func (f *readFailures) note(section string, err error) bool {
	if err == nil {
		return false
	}
	if f == nil {
		return true
	}
	log.Printf("[%s] %s okunamadı: %v", f.scope, section, err)
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.Contains(f.names, section) {
		f.names = append(f.names, section)
	}
	return true
}

// list — okunamayan bölümler, adla sıralı; hepsi okunduysa nil (alan yazılmaz).
func (f *readFailures) list() []string {
	if f == nil {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.names) == 0 {
		return nil
	}
	out := slices.Clone(f.names)
	slices.Sort(out)
	return out
}

// wrap — bölümü okunamayan gövde önbelleğe yazılmaz.
func (f *readFailures) wrap(v any) any {
	if f.list() == nil {
		return v
	}
	return uncacheable(v)
}

// wrapMap — map gövdeli uçlar: okunamayan bölüm varsa `failed` alanı eklenir.
func (f *readFailures) wrapMap(m map[string]any) any {
	if names := f.list(); names != nil {
		m["failed"] = names
	}
	return f.wrap(m)
}

// errLogBackendSlow — gövdesi düz dizi olan log uçları (histogram) için: bayrak
// koyacak yer yok, boş dizi "log yok" demek olurdu. 502 döner; zaman aşımı
// sınıfından sayılır, böylece yavaş arka uç kısa süre yeniden sorulmaz
// (cache_dsf.go). Ham hata çağıranın logunda kalır, cevaba girmez.
func errLogBackendSlow() error {
	return fmt.Errorf("%w: log backend slow/unreachable (%w)", errUpstream, context.DeadlineExceeded)
}

// settingReply — kayıtlı ayarı okuyan GET'lerin cevabı. Okunamayan ayar
// varsayılan değerle dönmez: form onu gösterir, kaydedilince kayıtlının üstüne
// yazılırdı. 503 döner, form Kaydet'i kapatır. Ham hata yalnız logda.
func settingReply(w http.ResponseWriter) func(v any, err error) {
	return func(v any, err error) {
		if err != nil {
			settingUnread(w, err)
			return
		}
		writeJSON(w, v)
	}
}

func settingUnread(w http.ResponseWriter, err error) {
	log.Printf("[settings] kayıtlı ayar okunamadı: %v", err)
	writeJSONError(w, http.StatusServiceUnavailable, "stored setting could not be read")
}

// cardinalityBody — okunamayan tablosu olan rapor 5 dakika saklanmaz.
func cardinalityBody(rep *chstore.CardinalityReport, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return sectionsBody(rep, rep.Failed), nil
}

// sectionsBody — chstore'un kendi okuduğu yanıt: okunamayan bölümü varsa
// (failed) saklanmaz, bir sonraki istek yeniden okur.
func sectionsBody(v any, failed []string) any {
	if len(failed) > 0 {
		return uncacheable(v)
	}
	return v
}

// blastRadiusBody — Problem okuması düşen cevap saklanmaz.
func blastRadiusBody(br chstore.BlastRadius, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	if br.ProblemsFailed {
		return uncacheable(br), nil
	}
	return br, nil
}
