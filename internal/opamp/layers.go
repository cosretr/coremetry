package opamp

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"unicode"

	"github.com/open-telemetry/opamp-go/protobufs"
)

// layers.go — K6 / S4: konfig katmanlarının saf çekirdeği (dilim 2a). Sunucu
// katmanları BİRLEŞTİRMEZ; seçicisi eşleşenleri anahtar adıyla AgentConfigMap'e
// koyar, birleştirme ajandadır.
//
// Hedef küme (operatör kararı 1): yalnız coremetry.agent.kind=windows-agent.
// Collector'ların konfigi GitOps'ta kalır.

// LayerScope — katmanın kapsamı; anahtar adındaki sıra numarasını belirler.
type LayerScope string

const (
	ScopeBase  LayerScope = "base"
	ScopeEnv   LayerScope = "env"
	ScopeFleet LayerScope = "fleet"
	ScopeHost  LayerScope = "host"
)

// DefaultIntentKey — son katman kalkınca giden açık varsayılan niyetin anahtarı.
const DefaultIntentKey = "00-base-default.yaml"

// WindowsAgentKind — Coremetry ajanı sınıfı (S2, S3).
const WindowsAgentKind = "windows-agent"

// Selector — katmanın hangi ajanlara gittiği. Boş alan "hepsi" demektir.
type Selector struct {
	Env   string `json:"env,omitempty"`
	Fleet string `json:"fleet,omitempty"`
	UID   string `json:"uid,omitempty"`
}

// Layer — çözümlemeye giren katman.
type Layer struct {
	ID       string
	Name     string
	Scope    LayerScope
	Selector Selector
	FileKey  string
	Body     string
}

// Target — ajanın seçicilere karşı kimliği. Env token kapsamıyla denetlenmiş
// değerdir (CheckScope), ajan başka ortamın katmanını alamaz.
type Target struct{ Env, Fleet, UID string }

var (
	layerNameRe  = regexp.MustCompile(`^[a-z0-9-]{1,63}$`)
	layerSlugBad = regexp.MustCompile(`[^a-z0-9-]+`)
)

// NewLayer — girdileri doğrular, dosya anahtarını ve kimliği türetir. Kimlik
// kapsam + ad + seçiciden gelir: aynı katman iki pod'da aynı anda
// oluşturulursa tek satıra iner.
func NewLayer(scope LayerScope, name string, sel Selector) (Layer, error) {
	sel = Selector{Env: strings.TrimSpace(sel.Env), Fleet: strings.TrimSpace(sel.Fleet), UID: strings.TrimSpace(sel.UID)}
	name = strings.TrimSpace(name)
	l := Layer{Scope: scope}
	if len(sel.Env) > 128 || strings.IndexFunc(sel.Env, unicode.IsControl) >= 0 {
		return l, errors.New("ortam geçersiz (en çok 128 karakter)")
	}
	if sel.Fleet != "" && !layerNameRe.MatchString(sel.Fleet) {
		return l, errors.New("fleet [a-z0-9-]{1,63} olmalı")
	}
	switch scope {
	case ScopeBase:
		if !layerNameRe.MatchString(name) {
			return l, errors.New("ad [a-z0-9-]{1,63} olmalı")
		}
		sel.Fleet, sel.UID = "", ""
		l.FileKey = "10-base-" + name + ".yaml"
	case ScopeEnv:
		if sel.Env == "" {
			return l, errors.New("ortam zorunlu")
		}
		name = sel.Env
		sel.Fleet, sel.UID = "", ""
		l.FileKey = "20-env-" + envSlug(sel.Env) + ".yaml"
	case ScopeFleet:
		if sel.Fleet == "" {
			return l, errors.New("fleet zorunlu")
		}
		name = sel.Fleet
		sel.UID = ""
		l.FileKey = "40-fleet-" + sel.Fleet + ".yaml"
	case ScopeHost:
		uid, err := ParseInstanceUIDText(sel.UID)
		if err != nil {
			return l, errors.New("ajan kimliği geçersiz")
		}
		// Ortam ajanın satırından gelir: host katmanı da tek ortama bağlıdır.
		if sel.Env == "" {
			return l, errors.New("ajanın ortamı bilinmiyor")
		}
		sel.UID, sel.Fleet = uid.String(), ""
		if name == "" || len(name) > 255 {
			name = sel.UID
		}
		l.FileKey = "80-host-" + sel.UID + ".yaml"
	default:
		return l, errors.New("kapsam base | env | fleet | host olmalı")
	}
	l.Name, l.Selector = name, sel
	id := name
	if scope == ScopeHost {
		id = "" // host adı değişebilir; kimlik UID'dedir
	}
	h := sha256.Sum256([]byte(strings.Join([]string{string(scope), id, sel.Env, sel.Fleet, sel.UID}, "\x00")))
	l.ID = hex.EncodeToString(h[:12])
	return l, nil
}

func envSlug(env string) string {
	s := layerSlugBad.ReplaceAllString(strings.ToLower(env), "-")
	if len(s) > 63 {
		s = s[:63]
	}
	return s
}

// Matches — seçici ajanı kapsıyor mu (birebir; CheckScope ile aynı kural).
func (s Selector) Matches(t Target) bool {
	return (s.Env == "" || s.Env == t.Env) && (s.Fleet == "" || s.Fleet == t.Fleet) && (s.UID == "" || s.UID == t.UID)
}

// Collides — iki katman aynı ajana aynı anahtarla gidebilir mi. Böyle bir çift
// map'te birbirini ezerdi; oluştururken reddedilir.
func (l Layer) Collides(o Layer) bool {
	return l.ID != o.ID && l.FileKey == o.FileKey &&
		(l.Selector.Env == "" || o.Selector.Env == "" || l.Selector.Env == o.Selector.Env)
}

// ManagedAgent — remote config alabilir mi: Coremetry ajanı + iki yetenek (S3).
func ManagedAgent(kind string, caps uint64) bool {
	const need = uint64(protobufs.AgentCapabilities_AgentCapabilities_AcceptsRemoteConfig |
		protobufs.AgentCapabilities_AgentCapabilities_ReportsRemoteConfig)
	return kind == WindowsAgentKind && caps&need == need
}

// DesiredConfig — ajanın istenen AgentConfigMap'i ve hash'i. Eşleşen katman
// yoksa: daha önce konfig almış ajana açık varsayılan niyet, hiç almamışa
// hiçbir şey ("" hash). Boş map asla dönmez (S4).
func DesiredConfig(layers []Layer, t Target, hadConfig bool) (map[string]ConfigFile, string) {
	files := map[string]ConfigFile{}
	for _, l := range layers {
		if l.Selector.Matches(t) {
			files[l.FileKey] = ConfigFile{ContentType: IntentContentType, Body: []byte(l.Body)}
		}
	}
	if len(files) == 0 {
		if !hadConfig {
			return nil, ""
		}
		files[DefaultIntentKey] = ConfigFile{ContentType: IntentContentType, Body: []byte(DefaultIntentBody)}
	}
	return files, ConfigMapHash(files)
}

// IsProdEnv — ortam adı üretim mi (karar 6 önerisi (b)). Ad parçalarına
// bakılır: "prod-dr" ve "prod01" üretimdir, "preprod" ve "non-prod" değildir.
func IsProdEnv(env string) bool {
	parts := strings.FieldsFunc(strings.ToLower(env), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	for i, p := range parts {
		switch strings.TrimRight(p, "0123456789") {
		case "prod", "production", "prd", "live", "canli", "canlı":
			if i > 0 && (parts[i-1] == "pre" || parts[i-1] == "non") {
				continue
			}
			return true
		}
	}
	return false
}

// NeedsSecondApproval — KARAR 6 AÇIK: yazılı öneri (b) uygulanır, operatör
// değiştirebilir (tek yer burası). Ortam seçmeyen katman prod'a da gidebilir,
// bugün prod ajanı olmasa bile; o yüzden o da ikinci onay bekler.
func NeedsSecondApproval(s Selector) bool { return s.Env == "" || IsProdEnv(s.Env) }

// ConfigState — ajan çekmecesindeki istenen / uygulanan durumu.
type ConfigState string

const (
	ConfigStateNone       ConfigState = "none"        // eşleşen katman yok
	ConfigStatePending    ConfigState = "pending"     // henüz gönderilmedi (çevrimdışı ya da uzlaştırma bekliyor)
	ConfigStateApplying   ConfigState = "applying"    // gönderildi, yanıt bekleniyor
	ConfigStateStalled    ConfigState = "stalled"     // 5 dk'dır yanıt yok
	ConfigStateApplied    ConfigState = "applied"     // istenen = uygulanan
	ConfigStateRolledBack ConfigState = "rolled_back" // S5 "geri döndü"
)

// DeriveConfigState — SAF: want = katmanlardan şimdi çözülen hash, diğerleri
// ajan satırından.
func DeriveConfigState(want string, in HealthInput) ConfigState {
	switch {
	case want == "":
		return ConfigStateNone
	case want != in.DesiredHash:
		return ConfigStatePending
	case in.ConfigStatus == ConfigFailed, RolledBack(in.ConfigStatus, in.DesiredHash, in.AppliedHash):
		return ConfigStateRolledBack
	case in.ConfigStatus == ConfigApplied:
		return ConfigStateApplied
	case in.ConfigStatus == ConfigApplying && in.Now.Sub(in.ConfigStatusSince) >= applyingWindow:
		return ConfigStateStalled
	case in.ConfigStatus == ConfigApplying:
		return ConfigStateApplying
	}
	return ConfigStatePending
}
