package thanos

// kube_api.go — cluster kaydının Kubernetes / OpenShift API erişimi: olaylar her
// cluster'ın API sunucusundan SALT OKUNUR bir ServiceAccount belirteciyle okunur.
// Adres, apiServerUrls listesinin İLK elemanıdır ve https olmalıdır: token
// şifresiz gönderilmez.
//
// Secret sözleşmesi Thanos token'ıyla aynı (boş girdi saklıyı korur, yanıtta ve
// audit'te yalnız var/yok bilgisi), iki ekle:
//   - silmek açıkça istenir (kubeApiClearToken; istek-yalnız, blob'a yazılmaz);
//   - saklı token yalnız girildiği adrese gider: ilk adres değişirse taşınmaz,
//     erişim açıksa yeniden girilmesi istenir.

import (
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode"

	"github.com/cilcenk/coremetry/internal/kubeapi"
	"github.com/cilcenk/coremetry/internal/secretref"
)

const kubeCACertMax = 64 << 10 // bayt; blob her pod'a 30 s'de bir yüklenir

// KubeTarget — API sunucusu okuyucusunun bir cluster için bağlantı bilgisi.
// Token çözülmüş değerdir: yanıta, log'a ya da audit'e yazılmaz.
type KubeTarget struct {
	ClusterID string // EffectiveID; k8s_events.cluster bunu taşır
	Name      string
	URL       string
	Token     string
	CACert    string
	Insecure  bool
}

// KubeAPIOn — erişim açık mı (nil = alan hiç yazılmadı = kapalı).
func (c ClusterConfig) KubeAPIOn() bool { return c.KubeAPIEnabled != nil && *c.KubeAPIEnabled }

// KubeAPIURL — API sunucusu adresi: apiServerUrls'ün ilk elemanı, kanonik.
func (c ClusterConfig) KubeAPIURL() string {
	if len(c.APIServerURLs) == 0 {
		return ""
	}
	if n, err := NormalizeAPIServerURL(c.APIServerURLs[0]); err == nil {
		return n
	}
	return strings.TrimSpace(c.APIServerURLs[0])
}

// RequireHTTPS — API sunucusu adresi https değilse hata.
func RequireHTTPS(apiURL string) error {
	if !strings.HasPrefix(strings.ToLower(apiURL), "https://") {
		return errors.New("API sunucusu adresi https:// ile başlamalı; token şifresiz bağlantıyla gönderilmez")
	}
	return nil
}

// KubeAPIAccess — kaydın API erişimi: etkinlikten bağımsız arar (ClusterByID
// kapalı kaydı atlar; kapalı kayıt ile kurulmamış erişim ayrı cevaplardır).
func (s *Service) KubeAPIAccess(id string) (found, enabled, on bool) {
	if s == nil || id == "" {
		return false, false, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, c := range s.cfg.Clusters {
		if c.EffectiveID() == id {
			return true, c.Enabled, c.KubeAPIOn()
		}
	}
	return false, false, false
}

// KubeTargets — okunacak cluster'lar: kayıt etkin, erişim açık, https adres
// ve çözülmüş token var. Çözülemeyen referansta saklı token'a DÜŞÜLMEZ.
func (s *Service) KubeTargets() []KubeTarget {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]KubeTarget, 0, len(s.cfg.Clusters))
	for _, c := range s.cfg.Clusters {
		if !c.Enabled || !c.KubeAPIOn() {
			continue
		}
		id, u := c.EffectiveID(), c.KubeAPIURL()
		tok := c.KubeAPIToken
		if c.KubeAPITokenRef != "" {
			tok = s.kubeTokens[id]
		}
		if RequireHTTPS(u) != nil || tok == "" {
			continue
		}
		out = append(out, KubeTarget{ClusterID: id, Name: c.Name, URL: u, Token: tok, CACert: c.KubeAPICACert, Insecure: c.KubeAPIInsecure})
	}
	return out
}

// KubePending — erişimi açık ama bağlanılamayacak kayıt; Code kubeapi hata kodu,
// Reason düz cümle.
type KubePending struct{ ClusterID, Name, Code, Reason string }

// KubePendings — KubeTargets'ın atladığı açık kayıtlar: sessizce düşmesinler.
func (s *Service) KubePendings() []KubePending {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []KubePending
	for _, c := range s.cfg.Clusters {
		if !c.Enabled || !c.KubeAPIOn() {
			continue
		}
		id, code, reason := c.EffectiveID(), "", ""
		switch {
		case c.KubeAPIURL() == "":
			code, reason = kubeapi.CodeNoAddress, "API sunucusu adresi yok"
		case RequireHTTPS(c.KubeAPIURL()) != nil:
			code, reason = kubeapi.CodeNoAddress, "API sunucusu adresi https değil"
		case c.KubeAPITokenRef != "" && s.kubeTokens[id] == "":
			code, reason = kubeapi.CodeTokenRef, "token referansı bu işçide çözülemedi"
		case c.KubeAPITokenRef == "" && c.KubeAPIToken == "":
			code, reason = kubeapi.CodeNoPermission, "token yok"
		default:
			continue
		}
		out = append(out, KubePending{ClusterID: id, Name: c.Name, Code: code, Reason: reason})
	}
	return out
}

// ResolveKubeTokenRef — kaydedilmemiş bir referansı çözer (Ayarlar "Dene").
func (s *Service) ResolveKubeTokenRef(ref string) (string, error) {
	getenv, readFile := os.Getenv, os.ReadFile
	if s != nil && s.getenv != nil {
		getenv = s.getenv
	}
	if s != nil && s.readFile != nil {
		readFile = s.readFile
	}
	return resolveKubeTokenRef(ref, getenv, readFile)
}

// resolveKubeTokenRef — biçimi bozuk değer hata metninde YANKILANMAZ: referans
// alanına yanlışlıkla düz token yapıştırılmış olabilir.
func resolveKubeTokenRef(ref string, getenv func(string) string, readFile func(string) ([]byte, error)) (string, error) {
	if !secretref.Valid(ref) {
		return "", errors.New(secretref.InvalidMessage)
	}
	return secretref.ResolveWith(ref, getenv, readFile)
}

// NormalizeKubeCACert — boş ya da yalnız CERTIFICATE bloklarından oluşan PEM.
// Yeniden kodlanır: sertifika dışındaki metin saklanmaz. Hata girdiyi
// yankılamaz (yanlışlıkla özel anahtar yapıştırılmış olabilir).
func NormalizeKubeCACert(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if len(raw) > kubeCACertMax {
		return "", fmt.Errorf("CA sertifikası en çok %d KiB olabilir", kubeCACertMax>>10)
	}
	var out strings.Builder
	blocks, rest := 0, []byte(raw)
	for {
		var b *pem.Block
		if b, rest = pem.Decode(rest); b == nil {
			break
		}
		blocks++
		if b.Type != "CERTIFICATE" {
			return "", errors.New("CA alanı yalnız sertifika (CERTIFICATE) taşıyabilir; özel anahtar yapıştırmayın")
		}
		if _, err := x509.ParseCertificate(b.Bytes); err != nil {
			return "", fmt.Errorf("CA sertifikası #%d okunamadı", blocks)
		}
		out.Write(pem.EncodeToMemory(&pem.Block{Type: b.Type, Bytes: b.Bytes}))
	}
	if blocks == 0 || blocks != strings.Count(raw, "-----BEGIN ") {
		return "", errors.New("CA sertifikası PEM biçiminde olmalı (-----BEGIN CERTIFICATE-----)")
	}
	return strings.TrimSpace(out.String()), nil
}

// NormalizeKubeToken — uçtaki boşluk/satır sonu kırpılır; içinde boşluk ya da
// kontrol karakteri olan değer HTTP başlığına yazılamaz, reddedilir.
func NormalizeKubeToken(raw string) (string, error) {
	t := strings.TrimSpace(raw)
	if strings.IndexFunc(t, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return "", errors.New("token boşluk ya da satır sonu içeremez (başına Bearer yazmayın)")
	}
	return t, nil
}

// reconcileKubeAPI — Reconcile'ın parçası; apiServerUrls normalise edildikten
// SONRA çağrılır. prev sıfır değerse kayıt yenidir. İkinci geçiş aynı sonucu
// verir (PUT'un etiket algılama kancası Reconcile'ı yeniden koşar).
//
// `kubeApiEnabled` anahtarının yokluğu (nil) = alanları bilmeyen eski istemci:
// saklı değerler taşınır. Anahtar varsa gövde yetkilidir, boş değer temizler.
func reconcileKubeAPI(c *ClusterConfig, prev ClusterConfig) error {
	fail := func(err error) error { return fmt.Errorf("cluster %q OpenShift API: %w", c.Name, err) }
	c.KubeAPITokenRef = strings.TrimSpace(c.KubeAPITokenRef)
	if c.KubeAPIEnabled == nil {
		c.KubeAPIEnabled = prev.KubeAPIEnabled
		if c.KubeAPITokenRef == "" {
			c.KubeAPITokenRef = prev.KubeAPITokenRef
		}
		if strings.TrimSpace(c.KubeAPICACert) == "" {
			c.KubeAPICACert = prev.KubeAPICACert
		}
		c.KubeAPIInsecure = c.KubeAPIInsecure || prev.KubeAPIInsecure
	}
	if c.KubeAPITokenRef != "" && !secretref.Valid(c.KubeAPITokenRef) {
		return fail(errors.New(secretref.InvalidMessage))
	}
	var err error
	if c.KubeAPIToken, err = NormalizeKubeToken(c.KubeAPIToken); err != nil {
		return fail(err)
	}
	if c.KubeAPICACert, err = NormalizeKubeCACert(c.KubeAPICACert); err != nil {
		return fail(err)
	}
	// Saklı token yalnız girildiği adrese gider.
	moved := false
	if c.KubeAPIToken == "" && !c.KubeAPIClearToken && prev.KubeAPIToken != "" {
		if moved = c.KubeAPIURL() != prev.KubeAPIURL(); !moved {
			c.KubeAPIToken = prev.KubeAPIToken
		}
	}
	if !c.KubeAPIOn() {
		return nil
	}
	switch {
	case c.KubeAPIURL() == "":
		return fail(errors.New("API sunucusu adresi gerekli (apiServerUrls listesinin ilk adresi kullanılır)"))
	case RequireHTTPS(c.KubeAPIURL()) != nil:
		return fail(RequireHTTPS(c.KubeAPIURL()))
	case c.KubeAPIToken == "" && c.KubeAPITokenRef == "" && moved:
		return fail(errors.New("API sunucusu adresi değişti; kayıtlı token yeni adrese gönderilmez, token'ı yeniden girin"))
	case c.KubeAPIToken == "" && c.KubeAPITokenRef == "":
		return fail(errors.New("token ya da token referansı gerekli"))
	}
	return nil
}

// withoutRequestFields — istek-yalnız işaretler blob'a ve belleğe yazılmaz.
func withoutRequestFields(cfg Settings) Settings {
	out := Settings{Clusters: append([]ClusterConfig(nil), cfg.Clusters...)}
	for i := range out.Clusters {
		out.Clusters[i].KubeAPIClearToken = false
	}
	return out
}
