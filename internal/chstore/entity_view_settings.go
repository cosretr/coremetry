package chstore

// entity_view_settings.go — v0.10.2498: servis / endpoint / pod sayfalarının
// "yeni görünümü" (frontend features/entityTrio) için kurulum anahtarı —
// system_settings `ui.entityView` blobu:
//
//	{"newView":true,"defaultsRev":1,"updatedBy":"…","updatedAt":"…"}
//
// v0.10.2503 (operatör 2026-11-29: "Aç") — varsayılan newView=TRUE: blob yok,
// alan yok ya da hiç yüklenmemişken üç rota (/service, /endpoint, /pod) yeni
// sayfaları çizer. Mevcut kurulum BİR KEZ açık okunur: kuşağı
// (defaultsRev < entityViewDefaultsRev) eski blobun saklı newView değeri
// okunmaz (v0.10.2498–2500 varsayılanı kapalıydı; o blobdaki false seçim mi
// varsayılan mı ayırt edilemez). İlk yazım kuşağı damgalar; sonraki yönetici
// seçimi (kapalı dahil) saklanır ve okunur. Anahtar durur: false = klasik
// sayfalar. Tarayıcı başına "Klasik görünüm" tercihi istemcide
// (localStorage), sunucu onu bilmez. Emsal: cosreDefaultsRev.
//
// Neden derleme bayrağı değil (prototip VITE_ENTITY_TRIO idi): derleme
// bayrağı release imajına hiç girmedi — operatör prod'da yeni görünüme
// geçemedi. Çalışma zamanı anahtarı tek imajla açılıp kapanır, geri alma
// yeniden derleme istemez.
//
// Şablon ai_general_questions.go: boot'ta yükle + 30 s cfgRefresh, süreç-içi
// atomic (her pod en geç 30 sn'de aynı değeri görür). Yazma yolu
// api/entity_view_settings.go (admin PUT + audit). İstemciye oturum gövdesinin
// `features.entityTrio` alanıyla gider (api.shellFeatures) — ek istek yok.
//
// Geri alma: Ayarlar › Branding'deki kutuyu kapat (PUT kuşağı damgalar) ya
// da revert — blob okuyansız kalırsa zararsız.

import (
	"context"
	"encoding/json"
	"log"
	"strings"
	"sync/atomic"
	"time"
)

// EntityViewKey — system_settings anahtarı.
const EntityViewKey = "ui.entityView"

// entityViewDefaultsRev — varsayılan kuşağı: 0 = v0.10.2498–2500 (kapalı),
// 1 = v0.10.2503 (açık).
const entityViewDefaultsRev = 1

// EntityViewSettings — blob.
type EntityViewSettings struct {
	NewView bool `json:"newView"`
	// DefaultsRev — değerin yazıldığı varsayılan kuşağı; SaveEntityView her
	// yazımda entityViewDefaultsRev yazar.
	DefaultsRev int       `json:"defaultsRev,omitempty"`
	UpdatedBy   string    `json:"updatedBy,omitempty"`
	UpdatedAt   time.Time `json:"updatedAt,omitzero"`
}

// DefaultEntityView — blob yokken geçerli ayar: yeni görünüm AÇIK (v0.10.2503).
func DefaultEntityView() EntityViewSettings {
	return EntityViewSettings{NewView: true, DefaultsRev: entityViewDefaultsRev}
}

var entityViewCur atomic.Pointer[EntityViewSettings]

// CurrentEntityView — süreç-içi son yüklenen ayar (CH okuması değil). Hiç
// yüklenmediyse varsayılan: yeni görünüm AÇIK.
func CurrentEntityView() EntityViewSettings {
	if a := entityViewCur.Load(); a != nil {
		return *a
	}
	return DefaultEntityView()
}

// SetEntityView — yazımdan sonra bu pod'u hemen günceller.
func SetEntityView(a EntityViewSettings) {
	a.UpdatedBy = strings.TrimSpace(a.UpdatedBy)
	entityViewCur.Store(&a)
}

// parseEntityView — SAF: boş blob ve alanı taşımayan blob varsayılan (açık).
// Kuşağı eski blobun saklı değeri okunmaz (bir kez açık; o yazımın "son
// değiştiren" bilgisi de taşınmaz — yürürlükteki değer o yazımın değil).
// Kuşağı damgalı blobda yazılı değer kazanır. Bozuk blob ok=false (çağıran
// son değeri korur).
func parseEntityView(raw []byte) (EntityViewSettings, bool) {
	if len(raw) == 0 {
		return DefaultEntityView(), true
	}
	var in struct {
		NewView     *bool     `json:"newView"`
		DefaultsRev int       `json:"defaultsRev"`
		UpdatedBy   string    `json:"updatedBy"`
		UpdatedAt   time.Time `json:"updatedAt"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return EntityViewSettings{}, false
	}
	out := DefaultEntityView()
	if in.DefaultsRev < entityViewDefaultsRev {
		return out, true
	}
	if in.NewView != nil {
		out.NewView = *in.NewView
	}
	out.UpdatedBy, out.UpdatedAt = strings.TrimSpace(in.UpdatedBy), in.UpdatedAt
	return out, true
}

// SaveEntityView — yazar ve bu pod'a yayınlar. newView omitempty değildir:
// kapalı değer blobda açıkça false kalır.
func (s *Store) SaveEntityView(ctx context.Context, a EntityViewSettings) (EntityViewSettings, error) {
	a.UpdatedBy = strings.TrimSpace(a.UpdatedBy)
	a.DefaultsRev = entityViewDefaultsRev // v0.10.2503 — bundan sonra saklı değer operatörün seçimi
	raw, err := json.Marshal(a)
	if err != nil {
		return EntityViewSettings{}, err
	}
	if err := s.PutSetting(ctx, EntityViewKey, raw); err != nil {
		return EntityViewSettings{}, err
	}
	SetEntityView(a)
	return a, nil
}

// LoadEntityView — boot + 30 s yenileme. Bozuk blob son değeri korur.
func (s *Store) LoadEntityView(ctx context.Context) error {
	raw, err := s.GetSetting(ctx, EntityViewKey)
	if err != nil {
		return err
	}
	a, ok := parseEntityView(raw)
	if !ok {
		log.Printf("[entity-view] ui.entityView ayarı bozuk — son değer korunuyor")
		return nil
	}
	SetEntityView(a)
	return nil
}
