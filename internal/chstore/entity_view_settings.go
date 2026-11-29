package chstore

// entity_view_settings.go — v0.10.2498: servis / endpoint / pod sayfalarının
// "yeni görünümü" (frontend features/entityTrio) için kurulum anahtarı —
// system_settings `ui.entityView` blobu:
//
//	{"newView":true,"updatedBy":"…","updatedAt":"…"}
//
// Varsayılan (blob yok, alan yok, bozuk blob ilk okumada): newView=FALSE —
// üç rota klasik sayfaları çizer, bugünkü davranış bayt bayt. true = aynı üç
// rota (/service, /endpoint, /pod) yeni sayfaları çizer; tarayıcı başına
// "Klasik görünüm" tercihi istemcide (localStorage), sunucu onu bilmez.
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
// Geri alma: `{"newView":false}` yaz ya da revert — blob okuyansız kalırsa
// zararsız.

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

// EntityViewSettings — blob.
type EntityViewSettings struct {
	NewView   bool      `json:"newView"`
	UpdatedBy string    `json:"updatedBy,omitempty"`
	UpdatedAt time.Time `json:"updatedAt,omitzero"`
}

var entityViewCur atomic.Pointer[EntityViewSettings]

// CurrentEntityView — süreç-içi son yüklenen ayar (CH okuması değil). Hiç
// yüklenmediyse sıfır değer: yeni görünüm KAPALI.
func CurrentEntityView() EntityViewSettings {
	if a := entityViewCur.Load(); a != nil {
		return *a
	}
	return EntityViewSettings{}
}

// SetEntityView — yazımdan sonra bu pod'u hemen günceller.
func SetEntityView(a EntityViewSettings) {
	a.UpdatedBy = strings.TrimSpace(a.UpdatedBy)
	entityViewCur.Store(&a)
}

// parseEntityView — SAF: boş blob varsayılan (kapalı); yalnız açık `true`
// açar. Bozuk blob ok=false (çağıran son değeri korur).
func parseEntityView(raw []byte) (EntityViewSettings, bool) {
	if len(raw) == 0 {
		return EntityViewSettings{}, true
	}
	var in EntityViewSettings
	if err := json.Unmarshal(raw, &in); err != nil {
		return EntityViewSettings{}, false
	}
	in.UpdatedBy = strings.TrimSpace(in.UpdatedBy)
	return in, true
}

// SaveEntityView — yazar ve bu pod'a yayınlar.
func (s *Store) SaveEntityView(ctx context.Context, a EntityViewSettings) (EntityViewSettings, error) {
	a.UpdatedBy = strings.TrimSpace(a.UpdatedBy)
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
