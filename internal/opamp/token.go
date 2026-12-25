package opamp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"
)

// token.go — `cma_` kapsamlı kayıt token'ı (K4; operatör kararı 2,
// 2026-12-15: kapsamlı token + kenarda TLS, mTLS yok).
//
// `api_tokens` desenini kopyalar ama internal/auth'a dokunmaz: `cmk_` bir
// UI/API rolü taşır, ajan token'ı hiçbir rol açmaz. Düz token saklanmaz,
// yalnız sha256 hex'i (chstore.HashAgentToken ile bit-uyumlu; parite testi).
//
// Kapsam {env, fleet?}. Operatör kararı 4 (2026-12-15): her Coremetry
// kurulumu yalnız kendi ortamının ajanlarını yönetir; token kapsamı `env`
// ile zorlanır — ajanın deployment.environment.name değeri token'ın
// scope_env'ine eşit değilse bağlantı kapatılır.

// AgentTokenPrefix — Bearer değerinde ajan token'ını ayırt eden önek.
const AgentTokenPrefix = "cma_"

// PackageTokenPrefix — kurulum paketinin taşıdığı token'ın kayıt kimliği öneki
// (Settings → Agents → Sunucu ekle; ayrı sütun açılmadı). Paket SUNUCU EKLEME
// yetkisidir: süresi dolunca ya da iptal edilince yeni sunucu eklenemez, o
// paketle eklenmiş sunucular bağlı kalır (operatör onayı 2026-12-25).
const PackageTokenPrefix = "pkg_"

// PackageToken — token kaydı bir kurulum paketine mi ait.
func PackageToken(id string) bool { return strings.HasPrefix(id, PackageTokenPrefix) }

var (
	ErrNoToken        = errors.New("opamp: Authorization Bearer token yok")
	ErrWrongTokenKind = errors.New("opamp: ajan ucu yalnız cma_ token kabul eder")
	ErrUnknownToken   = errors.New("opamp: bilinmeyen ya da iptal edilmiş token")
	ErrTokenExpired   = errors.New("opamp: token süresi dolmuş")
	ErrTokenScope     = errors.New("opamp: token kaydında ortam kapsamı yok")
	ErrScopeEnv       = errors.New("opamp: ajan ortamı token kapsamıyla uyuşmuyor")
	ErrScopeFleet     = errors.New("opamp: ajan fleet'i token kapsamıyla uyuşmuyor")
)

// HashAgentToken — düz token → saklanan hash (sha256 hex).
func HashAgentToken(plain string) string {
	h := sha256.Sum256([]byte(plain))
	return hex.EncodeToString(h[:])
}

// NewAgentTokenPlaintext — cma_ + 32 bayt rastgele hex.
func NewAgentTokenPlaintext() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return AgentTokenPrefix + hex.EncodeToString(b), nil
}

// TokenRecord — opamp_agent_tokens satırının doğrulayıcı dilimi.
type TokenRecord struct {
	ID         string
	Name       string
	Hash       string
	ScopeEnv   string
	ScopeFleet string
	ExpiresAt  time.Time // sıfır = süresiz
	Revoked    bool
}

// TokenInfo — doğrulanmış token'ın kimliği ve kapsamı (sırrın hiçbir
// parçasını taşımaz; denetim ve ajan satırı token_id için).
type TokenInfo struct {
	ID         string
	Name       string
	ScopeEnv   string
	ScopeFleet string
	// Closed — doğrulama anında kapanmış paket: yalnız bu paketle daha önce
	// eklenmiş sunucu kabul edilir (opampsrv/conn.go kayıtlı satırın token_id'sine
	// bakar). Açık bağlantıda eskir; orada Verifier.Closed sorulur.
	Closed bool
}

// TokenSource — kayıtların kaynağı (1b'de chstore).
type TokenSource interface {
	ActiveAgentTokens(ctx context.Context) ([]TokenRecord, error)
}

// Verifier — bellek içi token kümesi; istek yolunda CH yok. 30 sn tazeleme
// döngüsü ve iptalde pub/sub invalidate 1b'de bağlanır.
type Verifier struct {
	mu   sync.RWMutex
	recs []TokenRecord
}

func NewVerifier() *Verifier { return &Verifier{} }

// Load — kümeyi değiştirir. İptal edilmiş kayıtlar hiç tutulmaz (paketler hariç).
func (v *Verifier) Load(recs []TokenRecord) {
	keep := make([]TokenRecord, 0, len(recs))
	for _, r := range recs {
		if (!r.Revoked || PackageToken(r.ID)) && r.Hash != "" {
			keep = append(keep, r)
		}
	}
	v.mu.Lock()
	v.recs = keep
	v.mu.Unlock()
}

// Refresh — kaynaktan yeniden yükler. Kaynak hatasında eldeki küme korunur
// (geçici CH hatası bağlı ajanları düşürmez) ve hata döner.
func (v *Verifier) Refresh(ctx context.Context, src TokenSource) error {
	recs, err := src.ActiveAgentTokens(ctx)
	if err != nil {
		return err
	}
	v.Load(recs)
	return nil
}

// Verify — `Authorization` başlık değerini doğrular. Karşılaştırma sabit
// zamanlı ve erken çıkışsız: her kayıt hash'i subtle.ConstantTimeCompare
// ile karşılaştırılır (token sayısı yüzlerle sınırlı, doğrusal tarama ucuz).
func (v *Verifier) Verify(authorization string, now time.Time) (TokenInfo, error) {
	plain, err := bearer(authorization)
	if err != nil {
		return TokenInfo{}, err
	}
	if !strings.HasPrefix(plain, AgentTokenPrefix) {
		return TokenInfo{}, ErrWrongTokenKind
	}
	h := []byte(HashAgentToken(plain))

	v.mu.RLock()
	match := -1
	for i := range v.recs {
		if subtle.ConstantTimeCompare(h, []byte(v.recs[i].Hash)) == 1 {
			match = i
		}
	}
	var rec TokenRecord
	if match >= 0 {
		rec = v.recs[match]
	}
	v.mu.RUnlock()

	if match < 0 {
		return TokenInfo{}, ErrUnknownToken
	}
	expired := !rec.ExpiresAt.IsZero() && !now.Before(rec.ExpiresAt)
	if expired && !PackageToken(rec.ID) {
		return TokenInfo{}, ErrTokenExpired
	}
	if strings.TrimSpace(rec.ScopeEnv) == "" {
		return TokenInfo{}, ErrTokenScope
	}
	return TokenInfo{ID: rec.ID, Name: rec.Name, ScopeEnv: rec.ScopeEnv, ScopeFleet: rec.ScopeFleet,
		Closed: expired || rec.Revoked}, nil
}

// Active — kimliği id olan token hâlâ geçerli mi (iptal edilmemiş, süresi
// dolmamış). Paket kapansa da kaydı durdukça geçerlidir: eklenmiş sunucular
// bağlı kalır, yenisini Closed durdurur. Dilim 1b: açık bağlantılar her tazelemeden sonra buna karşı
// yeniden denetlenir; iptal edilen token'ın bağlantısı düşürülür (K4).
func (v *Verifier) Active(id string, now time.Time) bool {
	v.mu.RLock()
	defer v.mu.RUnlock()
	for i := range v.recs {
		r := &v.recs[i]
		if r.ID == id {
			return PackageToken(id) || r.ExpiresAt.IsZero() || now.Before(r.ExpiresAt)
		}
	}
	return false
}

// Closed — kurulum paketi şu anda kapalı mı (iptal, süre dolumu ya da kayıt
// yok). Paket olmayan token için hep false; onlara Active bakar.
func (v *Verifier) Closed(id string, now time.Time) bool {
	if !PackageToken(id) {
		return false
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	for i := range v.recs {
		if r := &v.recs[i]; r.ID == id {
			return r.Revoked || (!r.ExpiresAt.IsZero() && !now.Before(r.ExpiresAt))
		}
	}
	return true
}

// CheckScope — ilk AgentToServer'daki ortam ve fleet token kapsamına uyuyor
// mu. Ortam karşılaştırması birebir (büyük/küçük harf dahil): kapsam admin'in
// yazdığı değerdir, sessiz normalleştirme yanlış ortama bağlamayı gizlerdi.
func CheckScope(info TokenInfo, env, fleet string) error {
	if info.ScopeEnv == "" || env != info.ScopeEnv {
		return ErrScopeEnv
	}
	if info.ScopeFleet != "" && fleet != info.ScopeFleet {
		return ErrScopeFleet
	}
	return nil
}

// bearer — "Bearer <token>" (şema büyük/küçük harf duyarsız).
func bearer(h string) (string, error) {
	h = strings.TrimSpace(h)
	const scheme = "bearer "
	if len(h) < len(scheme) || !strings.EqualFold(h[:len(scheme)], scheme) {
		return "", ErrNoToken
	}
	tok := strings.TrimSpace(h[len(scheme):])
	if tok == "" {
		return "", ErrNoToken
	}
	return tok, nil
}
