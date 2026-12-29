package chstore

// sade_shell_settings.go — sade tema geçişi (docs/frontend/sade-tema-audit.md,
// karar 14b): yeni temaların kurulum bayrağı — system_settings `ui.sadeShell`:
//
//	{"enabled":true,"updatedBy":"…","updatedAt":"…"}
//
// Varsayılan AÇIK (operatör 2026-12-29, varsayılan tema Legacy): blob yok, alan
// yok ya da hiç yüklenmemişken yeni görünüm. Yalnız kayıtlı `enabled:false`
// klasik görünüme döndürür. Tarayıcı başına deneme istemcidedir (localStorage). Şablon entity_view_settings.go: boot'ta yükle + 30 s cfgRefresh,
// süreç-içi atomic. Yazma yolu api/sade_shell_settings.go (admin PUT + audit);
// istemciye oturum gövdesinin `features.sadeShell` alanıyla gider.
//
// Geri alma: Ayarlar › Branding'deki kutuyu kapat; revert'te blob okuyansız
// kalır, zararsız.

import (
	"context"
	"encoding/json"
	"log"
	"strings"
	"sync/atomic"
	"time"
)

// SadeShellKey — system_settings anahtarı.
const SadeShellKey = "ui.sadeShell"

// SadeShellSettings — blob. Varsayılan defaultSadeShell'dir, sıfır değer DEĞİL.
type SadeShellSettings struct {
	Enabled   bool      `json:"enabled"`
	UpdatedBy string    `json:"updatedBy,omitempty"`
	UpdatedAt time.Time `json:"updatedAt,omitzero"`
}

func defaultSadeShell() SadeShellSettings { return SadeShellSettings{Enabled: true} }

var sadeShellCur atomic.Pointer[SadeShellSettings]

// CurrentSadeShell — süreç-içi son yüklenen ayar (CH okuması değil).
func CurrentSadeShell() SadeShellSettings {
	if a := sadeShellCur.Load(); a != nil {
		return *a
	}
	return defaultSadeShell()
}

// SetSadeShell — yazımdan sonra bu pod'u hemen günceller.
func SetSadeShell(a SadeShellSettings) {
	a.UpdatedBy = strings.TrimSpace(a.UpdatedBy)
	sadeShellCur.Store(&a)
}

// parseSadeShell — SAF: boş blob ya da eksik alan varsayılan (açık); bozuk blob ok=false.
func parseSadeShell(raw []byte) (SadeShellSettings, bool) {
	out := defaultSadeShell()
	if len(raw) == 0 {
		return out, true
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return SadeShellSettings{}, false
	}
	return out, true
}

// SaveSadeShell — yazar ve bu pod'a yayınlar.
func (s *Store) SaveSadeShell(ctx context.Context, a SadeShellSettings) (SadeShellSettings, error) {
	a.UpdatedBy = strings.TrimSpace(a.UpdatedBy)
	raw, err := json.Marshal(a)
	if err != nil {
		return SadeShellSettings{}, err
	}
	if err := s.PutSetting(ctx, SadeShellKey, raw); err != nil {
		return SadeShellSettings{}, err
	}
	SetSadeShell(a)
	return a, nil
}

// LoadSadeShell — boot + 30 s yenileme. Bozuk blob son değeri korur.
func (s *Store) LoadSadeShell(ctx context.Context) error {
	raw, err := s.GetSetting(ctx, SadeShellKey)
	if err != nil {
		return err
	}
	a, ok := parseSadeShell(raw)
	if !ok {
		log.Printf("[sade-shell] ui.sadeShell ayarı bozuk — son değer korunuyor")
		return nil
	}
	SetSadeShell(a)
	return nil
}
