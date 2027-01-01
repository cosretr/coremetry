package chstore

// k8s_events_settings.go — Kubernetes olayları anahtarı.
//
// system_settings `ingest.k8s_events`: {"enabled":true}. Blob yoksa AÇIK: hiçbir
// cluster'da API erişimi açılmadan okunacak bir şey yoktur. KAPALI iken API
// sunucularına bağlanılmaz (internal/k8sevents): anahtar, olay seli ClickHouse'u
// yorduğunda okumanın tamamını kesmek içindir.
//
// Boot'ta yükleme + 30 sn'lik cfgRefresh, pod-yerel atomik (server_logs_settings.go
// ile aynı kalıp).

import (
	"context"
	"encoding/json"
	"log"
	"sync/atomic"
	"time"
)

const (
	// K8sEventsKey — system_settings anahtarı.
	K8sEventsKey = "ingest.k8s_events"
	// K8sEventsRetentionKey — tablonun kendi saklama anahtarı.
	K8sEventsRetentionKey = "retention.k8s_events"
)

// K8sEventsSettings — blob.
type K8sEventsSettings struct {
	Enabled   bool      `json:"enabled"`
	UpdatedBy string    `json:"updatedBy,omitempty"`
	UpdatedAt time.Time `json:"updatedAt,omitzero"`
}

// K8sEventsState — bu podun çalışma anı görüntüsü.
type K8sEventsState struct {
	Settings K8sEventsSettings
	// TableReady — yoklama tabloyu her replikada gördü; cevap vermeyen replika
	// varsa k8sEventsReadyDespite.
	TableReady bool
	// Retention — saklama ufku; daha eski olay yazılmaz.
	Retention time.Duration
}

const k8sEventsDefaultRetention = K8sEventsDefaultDays * 24 * time.Hour

var k8sEventsCur atomic.Pointer[K8sEventsState]

// CurrentK8sEvents — son yüklenen durum (CH okuması yok). Hiç yüklenmediyse
// açık ama tablo hazır değil: hiçbir cluster okunmaz.
func CurrentK8sEvents() K8sEventsState {
	if c := k8sEventsCur.Load(); c != nil {
		return *c
	}
	return K8sEventsState{Settings: K8sEventsSettings{Enabled: true}, Retention: k8sEventsDefaultRetention}
}

// SetK8sEvents — durumu bu poda yayımlar.
func SetK8sEvents(c K8sEventsState) {
	if c.Retention <= 0 {
		c.Retention = k8sEventsDefaultRetention
	}
	k8sEventsCur.Store(&c)
}

// parseK8sEvents — SAF: boş blob = açık, bozuk blob = ok false.
func parseK8sEvents(raw []byte) (K8sEventsSettings, bool) {
	c := K8sEventsSettings{Enabled: true}
	if len(raw) == 0 {
		return c, true
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		return K8sEventsSettings{}, false
	}
	return c, true
}

// k8sEventsReadyDespite — tam yoklama hata verdi (çoğu kez tek replika kapalı).
// "Hazır değil" ancak cevap veren bir replikada tablo YOKSA söylenir; yoksa normal
// bağlantıdan okunup yazılabilmesi yeter. Böylece yeni açılan pod, bir replika
// bakımdayken okumayı kapalı tutmaz.
func k8sEventsReadyDespite(reachable func() (ServerLogsTableStatus, error), readWrite func() error) bool {
	if st, err := reachable(); err == nil && !st.Ready {
		return false
	}
	return readWrite() == nil
}

// k8sEventsNext — SAF: yoklama HATASI "tablo yok" değildir; son bilinen değer
// kalır, o da yoksa despite belirler. Kapalıyken tablo yoklanmaz.
func k8sEventsNext(prev K8sEventsState, c K8sEventsSettings, retention string, st ServerLogsTableStatus, probeErr error, despite bool) K8sEventsState {
	next := K8sEventsState{Settings: c, Retention: parseRetentionOr(retention, k8sEventsDefaultRetention)}
	switch {
	case !c.Enabled:
	case probeErr != nil:
		next.TableReady = prev.TableReady || despite
	default:
		next.TableReady = st.Ready
	}
	return next
}

// LoadK8sEvents — boot + 30 sn'lik yenileme. Okuma hatasında ve bozuk blobda
// son değer kalır.
func (s *Store) LoadK8sEvents(ctx context.Context) error {
	raw, err := s.GetSetting(ctx, K8sEventsKey)
	if err != nil {
		return err
	}
	c, ok := parseK8sEvents(raw)
	if !ok {
		log.Printf("[k8s-events] %s ayarı bozuk — son değer korunuyor", K8sEventsKey)
		return nil
	}
	return s.applyK8sEvents(ctx, c)
}

func (s *Store) applyK8sEvents(ctx context.Context, c K8sEventsSettings) error {
	var (
		st       ServerLogsTableStatus
		probeErr error
		despite  bool
	)
	// Kapalıyken de okunur: pod sayfası eski kayıtların aralığını buna göre kısaltır.
	ret, err := s.GetSetting(ctx, K8sEventsRetentionKey)
	if err != nil {
		return err
	}
	prev := CurrentK8sEvents()
	if c.Enabled {
		if st, probeErr = s.K8sEventsTableStatus(ctx); probeErr != nil && !prev.TableReady {
			despite = k8sEventsReadyDespite(func() (ServerLogsTableStatus, error) {
				return s.optionalTableStatus(ctx, K8sEventsTable, true)
			}, func() error { return s.k8sEventsReadWrite(ctx) })
		}
	}
	next := k8sEventsNext(prev, c, string(ret), st, probeErr, despite)
	SetK8sEvents(next)
	if next.Settings.Enabled != prev.Settings.Enabled || next.TableReady != prev.TableReady {
		log.Printf("[k8s-events] açık: %v, tablo hazır: %v (%d/%d replikada, yoklama hatası: %v)",
			c.Enabled, next.TableReady, st.WithTable, st.Replicas, probeErr)
	}
	return probeErr
}

// SaveK8sEvents — ayarı yazar ve bu poda yayımlar. prev KAYITLI ayardır
// (audit'in "önce" değeri).
func (s *Store) SaveK8sEvents(ctx context.Context, c K8sEventsSettings) (prev K8sEventsSettings, err error) {
	raw, err := s.GetSetting(WithoutSettingsSnapshot(ctx), K8sEventsKey)
	if err != nil {
		return prev, err
	}
	prev, _ = parseK8sEvents(raw)
	if raw, err = json.Marshal(c); err != nil {
		return prev, err
	}
	if err := s.PutSetting(ctx, K8sEventsKey, raw); err != nil {
		return prev, err
	}
	if err := s.applyK8sEvents(WithoutSettingsSnapshot(ctx), c); err != nil {
		log.Printf("[k8s-events] ayar kaydedildi, tablo yoklaması: %v", err)
	}
	return prev, nil
}
