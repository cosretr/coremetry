package chstore

// server_logs_settings.go — sunucu logları anahtarı (spec §4).
//
// system_settings `ingest.server_logs`: {"enabled":false}. Blob yoksa KAPALI.
// Şablon ingest_sampling_settings.go: boot'ta yükleme + 30 sn'lik cfgRefresh,
// pod-yerel atomik; ingest podları admin PUT'unu en geç 30 sn'de öğrenir.
//
// Kapalıyken yükleyici ayarı okur ve biter: tablo yoklanmaz, ek sorgu yoktur.

import (
	"context"
	"encoding/json"
	"log"
	"sync/atomic"
	"time"
)

const (
	// ServerLogsKey — system_settings anahtarı.
	ServerLogsKey = "ingest.server_logs"
	// ServerLogsRetentionKey — tablonun kendi saklama anahtarı.
	ServerLogsRetentionKey = "retention.server_logs"
)

// ServerLogsSettings — blob.
type ServerLogsSettings struct {
	Enabled bool `json:"enabled"`
	// EnabledSince — son kapalı → açık geçişi; öncesindeki satırlar bu
	// tabloda yoktur. Sunucu damgalar, istemciden gelen değer yok sayılır.
	EnabledSince time.Time `json:"enabledSince,omitzero"`
	UpdatedBy    string    `json:"updatedBy,omitempty"`
	UpdatedAt    time.Time `json:"updatedAt,omitzero"`
}

// ServerLogsState — bu podun çalışma anı görüntüsü.
type ServerLogsState struct {
	Settings ServerLogsSettings
	// TableReady — son BAŞARILI yoklama tabloyu her replikada gördü.
	TableReady bool
	// Retention — tablonun saklama ufku.
	Retention time.Duration
}

// Routing — işaretli loglar server_logs'a mı gider? İkisi de şart; değilse
// kayıt bugünkü yolda (`logs`) kalır.
func (c ServerLogsState) Routing() bool { return c.Settings.Enabled && c.TableReady }

var serverLogsCur atomic.Pointer[ServerLogsState]

var serverLogsOff = &ServerLogsState{Retention: ServerLogsDefaultDays * 24 * time.Hour}

// CurrentServerLogs — son yüklenen durum (CH okuması yok; ingest sıcak yolu
// yalnız işaretli kayıtta çağırır). Hiç yüklenmediyse kapalı.
func CurrentServerLogs() ServerLogsState {
	if c := serverLogsCur.Load(); c != nil {
		return *c
	}
	return *serverLogsOff
}

// SetServerLogs — durumu bu poda yayımlar.
func SetServerLogs(c ServerLogsState) {
	if c.Retention <= 0 {
		c.Retention = serverLogsOff.Retention
	}
	serverLogsCur.Store(&c)
}

// markServerLogsTableMissing — yazıcı kod 60 gördü: bir sonraki başarılı
// yoklamaya kadar yönlendirme kapanır.
func markServerLogsTableMissing() {
	for {
		old := serverLogsCur.Load()
		if old == nil || !old.TableReady {
			return
		}
		next := *old
		next.TableReady = false
		if serverLogsCur.CompareAndSwap(old, &next) {
			return
		}
	}
}

// parseServerLogs — SAF: boş blob = kapalı, bozuk blob = ok false.
func parseServerLogs(raw []byte) (ServerLogsSettings, bool) {
	var c ServerLogsSettings
	if len(raw) == 0 {
		return c, true
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		return ServerLogsSettings{}, false
	}
	return c, true
}

// serverLogsRetention — SAF: "<n>d" | "<n>h" → ufuk; boş/bozuk → varsayılan.
func serverLogsRetention(v string) time.Duration {
	if m := retentionRe.FindStringSubmatch(v); m != nil {
		if d, err := time.ParseDuration(m[1] + "h"); err == nil {
			if m[2] == "d" {
				d *= 24
			}
			if d > 0 {
				return d
			}
		}
	}
	return serverLogsOff.Retention
}

// serverLogsEnabledSince — SAF: açık kaldıkça eski damga, kapalı → açık
// geçişinde şimdi, kapalıyken sıfır.
func serverLogsEnabledSince(prev ServerLogsSettings, enabled bool, now time.Time) time.Time {
	if !enabled {
		return time.Time{}
	}
	if prev.Enabled && !prev.EnabledSince.IsZero() {
		return prev.EnabledSince
	}
	return now.UTC().Truncate(time.Second)
}

// serverLogsNext — SAF: yeni ayar + yoklama → durum. Yoklama HATASI "tablo
// yok" değildir: açık kalan bir anahtarda son bilinen değer korunur (tek bir
// CH takılması yazımı `logs`'a çevirmesin).
func serverLogsNext(prev ServerLogsState, c ServerLogsSettings, retention string, st ServerLogsTableStatus, probeErr error) ServerLogsState {
	next := ServerLogsState{Settings: c, Retention: serverLogsRetention(retention)}
	switch {
	case !c.Enabled:
	case probeErr != nil:
		next.TableReady = prev.Settings.Enabled && prev.TableReady
	default:
		next.TableReady = st.Ready
	}
	return next
}

// LoadServerLogs — boot + 30 sn'lik yenileme. Okuma hatasında ve bozuk blobda
// son değer kalır.
func (s *Store) LoadServerLogs(ctx context.Context) error {
	raw, err := s.GetSetting(ctx, ServerLogsKey)
	if err != nil {
		return err
	}
	c, ok := parseServerLogs(raw)
	if !ok {
		log.Printf("[server-logs] %s ayarı bozuk — son değer korunuyor", ServerLogsKey)
		return nil
	}
	return s.applyServerLogs(ctx, c)
}

func (s *Store) applyServerLogs(ctx context.Context, c ServerLogsSettings) error {
	if !c.Enabled {
		SetServerLogs(serverLogsNext(CurrentServerLogs(), c, "", ServerLogsTableStatus{}, nil))
		return nil
	}
	ret, err := s.GetSetting(ctx, ServerLogsRetentionKey)
	if err != nil {
		return err
	}
	st, probeErr := s.ServerLogsTableStatus(ctx)
	prev := CurrentServerLogs() // yoklamadan SONRA: yazıcının işareti ezilmesin
	next := serverLogsNext(prev, c, string(ret), st, probeErr)
	SetServerLogs(next)
	if next.Routing() != prev.Routing() {
		log.Printf("[server-logs] yönlendirme: %v (tablo %d/%d replikada, yoklama hatası: %v)",
			next.Routing(), st.WithTable, st.Replicas, probeErr)
	}
	return probeErr
}

// SaveServerLogs — ayarı yazar ve bu poda yayımlar.
func (s *Store) SaveServerLogs(ctx context.Context, c ServerLogsSettings) (ServerLogsSettings, error) {
	raw, err := s.GetSetting(WithoutSettingsSnapshot(ctx), ServerLogsKey)
	if err != nil {
		return ServerLogsSettings{}, err
	}
	prev, _ := parseServerLogs(raw)
	c.EnabledSince = serverLogsEnabledSince(prev, c.Enabled, time.Now())
	if raw, err = json.Marshal(c); err != nil {
		return ServerLogsSettings{}, err
	}
	if err := s.PutSetting(ctx, ServerLogsKey, raw); err != nil {
		return ServerLogsSettings{}, err
	}
	// Yayım en iyi çaba: ayar yazıldı, yoklama düşerse yenileyici 30 sn
	// içinde yeniden dener.
	if err := s.applyServerLogs(WithoutSettingsSnapshot(ctx), c); err != nil {
		log.Printf("[server-logs] ayar kaydedildi, tablo yoklaması: %v", err)
	}
	return c, nil
}

// ApplyServerLogsRetention — kayıtlı retention.server_logs'u tabloya uygular
// (TTL zaten güncelse ALTER yok). Tablo saklama değeri kaydedildikten SONRA
// kurulmuş olabilir; açılış anında bir kez hizalanır.
func (s *Store) ApplyServerLogsRetention(ctx context.Context) error {
	sp, err := s.GetRetention(ctx)
	if err != nil || sp.ServerLogs == "" {
		return err
	}
	return s.setRetention(ctx, RetentionSpec{ServerLogs: sp.ServerLogs}, "system:server-logs", true)
}

// serverLogsAltersSkipped — tablo (bütün replikalarda) kurulu değilse TTL
// ALTER'ı gönderilmez: "tablo yok" hatası saklama kaydını düşürürdü. Yoklama
// hatasında ALTER denenir (diğer tablolarla aynı davranış).
func (s *Store) serverLogsAltersSkipped(ctx context.Context) bool {
	st, err := s.ServerLogsTableStatus(ctx)
	if err != nil || st.Ready {
		return false
	}
	log.Printf("[chstore] server_logs %d/%d replikada kurulu — TTL uygulanmadı, saklama değeri kaydedildi", st.WithTable, st.Replicas)
	return true
}
