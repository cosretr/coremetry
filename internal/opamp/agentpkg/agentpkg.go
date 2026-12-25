// Package agentpkg — Windows ajanının kurulum paketi (Settings → Agents →
// Sunucu ekle, v0.10.2708): ajan dosyası + adresler + sertifika + paket
// token'ı tek ZIP'te; sunucuda tek komut (`coremetry-agent.exe install`).
//
// Sözleşme hostagent/internal/setup/testdata/coremetry-package.yaml: burası
// yazar, ajan okur (iki taraf da test eder). Ajanın yerel ayar kuralları
// (hostagent/internal/config) burada Validate ile aynalanır: geçersiz adres
// sunucuda değil ekranda reddedilir.
package agentpkg

import (
	"archive/zip"
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// SettingsKey — system_settings anahtarı.
const SettingsKey = "opamp_install"

// Exe — paketteki ajan dosyası.
const Exe = "coremetry-agent.exe"

// Settings — "Paketlere yazılan adresler". Yalnız yeni paketleri etkiler.
type Settings struct {
	CollectorEndpoint string   `json:"collectorEndpoint"` // grpc: host:port · http: https://host[:port]
	CollectorProtocol string   `json:"collectorProtocol"` // grpc | http
	AllowedDomains    []string `json:"allowedDomains"`
	CoremetryEndpoint string   `json:"coremetryEndpoint"` // https://host[:port][/v1/opamp]
	CAPEM             string   `json:"caPem"`
	Proxy             string   `json:"proxy"`
	NoProxy           string   `json:"noProxy"`
}

// Ready — paket hazırlanabilir mi.
func (s Settings) Ready() bool { return s.CollectorEndpoint != "" && s.CoremetryEndpoint != "" }

var (
	domainRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9.\-]{0,251}[a-z0-9])?$`)
	envRE    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._\-]{0,62}$`)
	fleetRE  = regexp.MustCompile(`^[a-z0-9-]{1,63}$`)
)

// Normalize — kırpar, protokolü adresten çıkarır, izinli ad boşsa Collector'ın
// adını yazar ve doğrular. Hata metni ekranda görünür.
func (s Settings) Normalize() (Settings, error) {
	for _, p := range []*string{&s.CollectorEndpoint, &s.CoremetryEndpoint, &s.CAPEM, &s.Proxy, &s.NoProxy} {
		*p = strings.TrimSpace(*p)
	}
	host := ""
	switch e := s.CollectorEndpoint; {
	case e == "":
		return s, errors.New("merkezi Collector adresi zorunlu")
	case strings.Contains(e, "://"):
		u, err := url.Parse(e)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return s, errors.New("merkezi Collector adresi https://sunucu[:port] ya da sunucu:port olmalı")
		}
		if !validPort(u.Port()) {
			return s, errors.New("merkezi Collector adresindeki port " + portRange)
		}
		s.CollectorEndpoint = strings.TrimRight(e, "/")
		s.CollectorProtocol, host = "http", u.Hostname()
	default:
		h, port, err := net.SplitHostPort(e)
		if err != nil || h == "" || port == "" || strings.ContainsAny(e, "/ @") {
			return s, errors.New("merkezi Collector adresi https://sunucu[:port] ya da sunucu:port olmalı")
		}
		if !validPort(port) {
			return s, errors.New("merkezi Collector adresindeki port " + portRange)
		}
		s.CollectorProtocol, host = "grpc", h
	}
	u, err := url.Parse(s.CoremetryEndpoint)
	if err != nil || (u.Scheme != "https" && u.Scheme != "wss") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return s, errors.New("sunucuların bağlanacağı Coremetry adresi https://sunucu[:port] olmalı")
	}
	if !validPort(u.Port()) {
		return s, errors.New("sunucuların bağlanacağı Coremetry adresindeki port " + portRange)
	}
	if u.Path != "" && u.Path != "/" && u.Path != "/v1/opamp" {
		return s, fmt.Errorf("sunucuların bağlanacağı Coremetry adresinde sayfa yolu olamaz (%s); yalnız https://sunucu[:port] yazın", u.Path)
	}
	doms := []string{}
	for _, d := range s.AllowedDomains {
		d = strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(d), "*"), "."))
		if d == "" || slices.Contains(doms, d) {
			continue
		}
		if !domainRE.MatchString(d) || len(doms) == 20 {
			return s, fmt.Errorf("izinli alan adı geçersiz: %q (ör. example.internal, en çok 20)", d)
		}
		doms = append(doms, d)
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if len(doms) == 0 {
		if !domainRE.MatchString(host) {
			return s, errors.New("merkezi Collector adresindeki ad geçersiz")
		}
		doms = []string{host}
	}
	if !slices.ContainsFunc(doms, func(d string) bool { return host == d || strings.HasSuffix(host, "."+d) }) {
		return s, fmt.Errorf("merkezi Collector adresi (%s) izinli alan adlarının altında değil", host)
	}
	s.AllowedDomains = doms
	if s.Proxy != "" {
		p, err := url.Parse(s.Proxy)
		if err != nil || (p.Scheme != "http" && p.Scheme != "https") || p.Host == "" {
			return s, errors.New("vekil sunucu http://sunucu:port olmalı")
		}
		if !validPort(p.Port()) {
			return s, errors.New("vekil sunucu adresindeki port " + portRange)
		}
		if p.User != nil {
			return s, errors.New("vekil sunucu adresinde kullanıcı adı ve parola desteklenmiyor")
		}
	}
	if s.CAPEM != "" {
		if len(s.CAPEM) > 256<<10 {
			return s, errors.New("sertifika dosyası çok büyük (en çok 256 KB)")
		}
		if _, err := Certificates(s.CAPEM); err != nil {
			return s, err
		}
		s.CAPEM += "\n"
	}
	return s, nil
}

const portRange = "1 ile 65535 arasında bir sayı olmalı"

// validPort — boş = şemanın varsayılanı.
func validPort(p string) bool {
	n, err := strconv.Atoi(p)
	return p == "" || (err == nil && n >= 1 && n <= 65535)
}

// CertInfo — ekrandaki "kurum sertifikası" satırı.
type CertInfo struct {
	Subject  string    `json:"subject"`
	NotAfter time.Time `json:"notAfter"`
}

// Certificates — PEM'deki sertifikalar. Özel anahtar içeren dosya reddedilir:
// her sunucuya giderdi.
func Certificates(pemText string) ([]CertInfo, error) {
	var out []CertInfo
	for rest := []byte(pemText); ; {
		var b *pem.Block
		if b, rest = pem.Decode(rest); b == nil {
			break
		}
		if strings.Contains(b.Type, "PRIVATE KEY") {
			return nil, errors.New("dosyada özel anahtar var; yalnız sertifikayı (CERTIFICATE) yükleyin")
		}
		if b.Type != "CERTIFICATE" {
			continue
		}
		c, err := x509.ParseCertificate(b.Bytes)
		if err != nil {
			return nil, errors.New("sertifika okunamadı")
		}
		name := c.Subject.CommonName
		if name == "" {
			name = c.Subject.String()
		}
		out = append(out, CertInfo{Subject: name, NotAfter: c.NotAfter})
	}
	if len(out) == 0 {
		return nil, errors.New("dosyada PEM biçiminde sertifika yok (-----BEGIN CERTIFICATE----- ile başlamalı)")
	}
	return out, nil
}

// Target — paketin kime olduğu.
type Target struct {
	Env     string
	Fleet   string
	Expires time.Time
}

// Validate — ortam ve grup, ajanın ve token kapsamının kabul ettiği biçimde mi.
func (t Target) Validate() error {
	if !envRE.MatchString(t.Env) {
		return errors.New("ortam zorunlu; harf, rakam, nokta, alt çizgi ve tire, en çok 63 karakter")
	}
	if t.Fleet != "" && !fleetRE.MatchString(t.Fleet) {
		return errors.New("grup yalnız küçük harf, rakam ve tire içerebilir, en çok 63 karakter")
	}
	return nil
}

// FileName — indirilen dosyanın adı.
func (t Target) FileName() string {
	n := "coremetry-agent-" + t.Env
	if t.Fleet != "" {
		n += "-" + t.Fleet
	}
	return n + ".zip"
}

type gatewayDoc struct {
	Endpoint       string   `yaml:"endpoint"`
	Protocol       string   `yaml:"protocol"`
	AllowedDomains []string `yaml:"allowed_domains"`
	Proxy          string   `yaml:"proxy,omitempty"`
	NoProxy        string   `yaml:"no_proxy,omitempty"`
}

type packageDoc struct {
	Format      int        `yaml:"format"`
	Expires     time.Time  `yaml:"expires"`
	Environment string     `yaml:"environment"`
	Fleet       string     `yaml:"fleet,omitempty"`
	Gateway     gatewayDoc `yaml:"gateway"`
	Coremetry   struct {
		Endpoint string `yaml:"endpoint"`
	} `yaml:"coremetry"`
}

// Document — coremetry-package.yaml.
func Document(s Settings, t Target) ([]byte, error) {
	d := packageDoc{Format: 1, Expires: t.Expires.UTC().Truncate(time.Second), Environment: t.Env, Fleet: t.Fleet,
		Gateway: gatewayDoc{s.CollectorEndpoint, s.CollectorProtocol, s.AllowedDomains, s.Proxy, s.NoProxy}}
	d.Coremetry.Endpoint = s.CoremetryEndpoint
	b := bytes.NewBufferString("# Coremetry ajan kurulum paketi. Elle değiştirmeyin; yeni ayar için yeni paket indirin.\n")
	e := yaml.NewEncoder(b)
	e.SetIndent(2)
	if err := e.Encode(d); err != nil {
		return nil, err
	}
	return b.Bytes(), e.Close()
}

const readme = "Bu klasörde Yönetici olarak açılmış komut penceresinde çalıştırın:\r\n\r\n" +
	"    .\\coremetry-agent.exe install\r\n\r\n" +
	"Sunucuya başka bir şey kurulmaz. Aynı komut kurulu ajanı yükseltir.\r\n\r\n" +
	"Sunucuda IIS varsa son adımda hangi uygulama havuzlarının izleneceği sorulur.\r\n" +
	"Soru sorulmasın isterseniz komuta ekleyin: -iis-pools all, -iis-pools none ya da\r\n" +
	"-iis-pools \"OrdersPool,Payments Api\". Hiçbir havuz siz istemeden yeniden başlatılmaz.\r\n\r\n" +
	"Paketi yetkisiz kişilerle paylaşmayın: süresi dolana dek bununla sunucu eklenebilir.\r\n"

// Write — paketi yazar. exe, imajdaki hazır sıkıştırılmış girdidir ve yeniden
// sıkıştırılmadan kopyalanır (istek başına ~1 sn işlemci harcanmaz).
func Write(w io.Writer, exe *zip.File, s Settings, t Target, token string, now time.Time) error {
	doc, err := Document(s, t)
	if err != nil {
		return err
	}
	z := zip.NewWriter(w)
	if err := z.Copy(exe); err != nil {
		return err
	}
	files := []struct {
		name string
		body []byte
	}{{"coremetry-package.yaml", doc}, {"opamp-token", []byte(token + "\n")}, {"OKUBENI.txt", []byte("\ufeff" + readme)}}
	if s.CAPEM != "" {
		files = append(files, struct {
			name string
			body []byte
		}{"ca.pem", []byte(s.CAPEM)})
	}
	for _, f := range files {
		fw, err := z.CreateHeader(&zip.FileHeader{Name: f.name, Method: zip.Deflate, Modified: now})
		if err != nil {
			return err
		}
		if _, err := fw.Write(f.body); err != nil {
			return err
		}
	}
	return z.Close()
}

// Find — imajdaki arşivde ajan dosyası.
func Find(r *zip.Reader) (*zip.File, error) {
	for _, f := range r.File {
		if f.Name == Exe {
			return f, nil
		}
	}
	return nil, fmt.Errorf("arşivde %s yok", Exe)
}
