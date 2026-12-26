package opamp

import (
	"strings"
	"time"
)

// HealthState — UI'daki tek ajan durumu (S5).
type HealthState string

const (
	HealthOffline     HealthState = "offline"
	HealthConfigError HealthState = "config_error"
	HealthUnhealthy   HealthState = "unhealthy"
	// HealthNoData — ajan çalışıyor ama merkezi Collector veriyi almıyor.
	HealthNoData   HealthState = "no_data"
	HealthApplying HealthState = "applying"
	HealthHealthy  HealthState = "healthy"
	HealthUnknown  HealthState = "unknown"
)

// ConfigStatus — RemoteConfigStatus.status'un opamp_agents.config_status değeri.
type ConfigStatus string

const (
	ConfigUnset    ConfigStatus = ""
	ConfigApplied  ConfigStatus = "applied"
	ConfigApplying ConfigStatus = "applying"
	ConfigFailed   ConfigStatus = "failed"
)

// DefaultHeartbeat — S3 önerisi (heartbeat_interval_seconds=30).
const DefaultHeartbeat = 30 * time.Second

// applyingWindow — S5: APPLYING yalnız bu süreden kısaysa "Uyguluyor".
// Daha uzun APPLYING sözleşmede ayrı bir durum değil; sıradaki kurala düşer.
const applyingWindow = 5 * time.Minute

// HealthInput — türetmenin ham girdileri (ComponentHealth, RemoteConfigStatus,
// bağlantı).
type HealthInput struct {
	Connected         bool
	LastSeen          time.Time
	Now               time.Time
	Heartbeat         time.Duration // 0 → DefaultHeartbeat
	ReportsHealth     bool          // yetenek bildirildi mi
	Healthy           *bool         // ComponentHealth.healthy; nil = henüz rapor yok
	LastError         string        // ComponentHealth.last_error
	ConfigStatus      ConfigStatus
	ConfigStatusSince time.Time
	DesiredHash       string // sunucunun istediği config_hash (gözlenen ajanda boş)
	AppliedHash       string // RemoteConfigStatus.last_remote_config_hash
}

// DeriveHealth — S5 önceliği: Çevrimdışı > Konfig hatası > Sağlıksız (ya da Veri gitmiyor) >
// Uyguluyor > Sağlıklı > Bilinmiyor.
func DeriveHealth(in HealthInput) HealthState {
	hb := in.Heartbeat
	if hb <= 0 {
		hb = DefaultHeartbeat
	}
	if !in.Connected && in.Now.Sub(in.LastSeen) > 3*hb {
		return HealthOffline
	}
	if in.ConfigStatus == ConfigFailed || RolledBack(in.ConfigStatus, in.DesiredHash, in.AppliedHash) {
		return HealthConfigError
	}
	reported := in.ReportsHealth && in.Healthy != nil
	if reported && !*in.Healthy {
		if strings.HasPrefix(in.LastError, deliveryPrefix) {
			return HealthNoData
		}
		return HealthUnhealthy
	}
	if in.ConfigStatus == ConfigApplying && in.Now.Sub(in.ConfigStatusSince) < applyingWindow {
		return HealthApplying
	}
	if reported {
		return HealthHealthy
	}
	return HealthUnknown
}

// RolledBack — K6: supervisor automatic_config_rollback ile son çalışan
// konfige dönünce APPLIED bildirir ama hash desired'a eşit olmaz.
func RolledBack(status ConfigStatus, desired, applied string) bool {
	return status == ConfigApplied && desired != "" && applied != desired
}

// HealthColumn — opamp_agents.health Int8 değeri: -1 bilinmiyor, 0 sağlıksız, 1 sağlıklı.
func HealthColumn(healthy *bool) int8 {
	switch {
	case healthy == nil:
		return -1
	case *healthy:
		return 1
	default:
		return 0
	}
}
