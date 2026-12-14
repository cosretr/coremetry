package api

// spa_cache.go — gömülü SPA dosyalarının Cache-Control kuralı (spaHandler).
//
// v0.10.2633 — operator-reported: sürüm geçişinden sonra Trace sayfası
// "Failed to fetch dynamically imported module: …/assets/Trace-….js" ile
// hata ekranında kaldı; "Reload page" de kurtarmadı.
//
// Kök neden: başlık dosyanın VARLIĞINA bakılmadan yola göre yazılıyordu;
// olmayan bir assets/ dosyasının 404'ü de "public, max-age=31536000,
// immutable" taşıyordu. Kademeli geçişte yeni index.html'in istediği chunk
// eski sürümü taşıyan bir kopyaya düşerse 404 bir yıl önbelleğe giriyor;
// dosya sonradan her kopyada var olsa bile tarayıcı saklanan 404'ü
// kullanıyor ve yenileme (immutable: yeniden doğrulama yok) işe yaramıyor.
//
// Kural: içerik hash'li ad yalnız GERÇEKTEN servis edilen dosyada değişmez
// sayılır. Olmayan assets/ dosyası → no-store. Diğer her şey (index.html,
// kök dosyalar, SPA geri düşüşü) → no-cache (v0.7.85'teki gibi).

import (
	"io/fs"
	"strings"
)

const (
	spaCacheImmutable  = "public, max-age=31536000, immutable"
	spaCacheRevalidate = "no-cache"
	spaCacheNever      = "no-store"
)

// spaCacheControl — SAF: p = köke göre yol, isFile = o yolda düz dosya var mı.
func spaCacheControl(p string, isFile bool) string {
	switch {
	case !strings.HasPrefix(p, "assets/"):
		return spaCacheRevalidate
	case isFile:
		return spaCacheImmutable
	default:
		return spaCacheNever
	}
}

// spaIsFile — p kökte düz dosya mı (dizin ya da yok → false).
func spaIsFile(root fs.FS, p string) bool {
	info, err := fs.Stat(root, p)
	return err == nil && !info.IsDir()
}
