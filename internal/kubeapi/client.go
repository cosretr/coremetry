// Package kubeapi — Kubernetes/OpenShift API sunucusuna salt okunur, dar istemci:
// olayları listeler ve izler. Yalnız stdlib
// (client-go yok). Token hiçbir hata metnine girmez ve yönlendirmeyi izlemez.
package kubeapi

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"
)

const (
	listPageLimit = 500
	maxListBytes  = 64 << 20 // tek liste sayfası
	maxCheckBytes = 8 << 20  // limit=1 yanıtı
	maxLineBytes  = 1 << 20  // tek izleme satırı
	maxMessage    = 4 << 10  // olay mesajı

	listTimeout  = 60 * time.Second // sayfa başına
	checkTimeout = 10 * time.Second
	// watchSlack — sunucu süresinde kapatmazsa (ölü bağlantı) bizim kestiğimiz pay.
	watchSlack = 30 * time.Second
)

// WatchFor — sunucudan istenen izleme süresi; sunucu izlemeyi en geç o zaman kapatır.
const WatchFor = 300 * time.Second

// Çağıranın errors.Is ile ayırdığı durumlar.
var (
	ErrGone         = errors.New("sürüm artık sunucuda yok, yeniden listelenmeli (410)")
	ErrUnauthorized = errors.New("token kabul edilmedi; geçersiz ya da süresi dolmuş (401)")
	ErrForbidden    = errors.New("token'ın bu kaynağı okuma yetkisi yok (403)")
)

// Hata kodları: arayüz cümleyi kendi dilinde bunlardan kurar.
const (
	CodeNoPermission = "no_permission" // 403 ya da token hiç yok
	CodeTokenExpired = "token_expired" // 401
	CodeUnknownCA    = "unknown_ca"
	CodeRedirect     = "redirect"
	CodeAPIError     = "api_error"    // sunucu yanıt verdi, ama hatayla
	CodeCertHost     = "cert_host"    // sertifika bu host adını kapsamıyor
	CodeCertExpired  = "cert_expired" // süresi dolmuş ya da henüz başlamamış
	CodeNotTLS       = "not_tls"      // port yanıt veriyor ama TLS konuşmuyor
	CodeDNS          = "dns"
	CodeTimeout      = "timeout"
	CodeRefused      = "refused"
	CodeUnreachable  = "unreachable" // yukarıdakilerin dışında kalan bağlantı hatası
	CodeNoAddress    = "no_address"  // adres yok ya da geçersiz
	CodeTokenRef     = "token_ref"   // token (referansı) kullanılabilir bir değer vermedi
	CodeBadToken     = "bad_token"   // token boşluk ya da geçersiz karakter taşıyor
	CodeBadCA        = "bad_ca"      // girilen CA metni sertifika değil
)

// Error — düz cümle + kod; Status yalnız hatayı bir HTTP yanıtı söylediyse > 0.
type Error struct {
	Code   string
	Status int
	err    error
}

func (e *Error) Error() string { return e.err.Error() }
func (e *Error) Unwrap() error { return e.err }

// CodeOf — err'in kodu ve HTTP durumu; kodsuz hatada "", 0.
func CodeOf(err error) (code string, status int) {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Code, e.Status
	}
	return "", 0
}

// Target — bağlanılacak cluster. ClusterID kayıttaki değişmez kimliktir.
type Target struct {
	ClusterID, Name, URL, Token, CACert string
	Insecure                            bool
}

// Client — tek cluster'ın istemcisi; eşzamanlı kullanılabilir.
type Client struct {
	name  string // hata metinlerindeki ad
	base  string // sondaki "/" olmadan
	token string
	http  *http.Client

	// watchLimit — bir izlemenin en uzun süresi; yalnız testler kısaltır.
	watchLimit time.Duration
}

// New — hedefi doğrular ve kendi Transport'unu kurar; ağa çıkmaz.
func New(t Target) (*Client, error) {
	name := strings.TrimSpace(t.Name)
	if name == "" {
		name = t.ClusterID
	}
	fail := func(code, msg string) (*Client, error) {
		return nil, &Error{Code: code, err: fmt.Errorf("cluster %s: %s", name, msg)}
	}

	// Ayrıştırma hatası URL'i (ve içine yazılmış kimliği) taşır: metni yazılmaz.
	u, err := url.Parse(strings.TrimSpace(t.URL))
	switch {
	case err != nil:
		return fail(CodeNoAddress, "API server URL ayrıştırılamadı (biçim: https://<host>[:port])")
	case (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "":
		return fail(CodeNoAddress, "API server URL http(s)://<host>[:port] biçiminde olmalı")
	case u.User != nil:
		return fail(CodeNoAddress, "API server URL kullanıcı bilgisi (user@) taşıyamaz")
	case u.RawQuery != "" || u.Fragment != "":
		return fail(CodeNoAddress, "API server URL sorgu ya da fragment taşıyamaz")
	}
	token := strings.TrimSpace(t.Token)
	if token == "" {
		return fail(CodeNoPermission, "token boş")
	}
	if strings.ContainsFunc(token, func(r rune) bool { return r <= ' ' || r >= 0x7f }) {
		return fail(CodeBadToken, "token geçersiz karakter içeriyor (boşluk ya da satır sonu)")
	}

	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if t.Insecure {
		tlsCfg.InsecureSkipVerify = true // operatörün cluster başına açık seçimi
	} else if ca := strings.TrimSpace(t.CACert); ca != "" {
		pool, err := x509.SystemCertPool()
		if err != nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM([]byte(ca)) {
			return fail(CodeBadCA, "CA sertifikası okunamadı (PEM bekleniyor)")
		}
		tlsCfg.RootCAs = pool
	}
	return &Client{
		name:       name,
		base:       strings.TrimRight(u.String(), "/"),
		token:      token,
		watchLimit: WatchFor + watchSlack,
		http: &http.Client{
			Transport: &http.Transport{
				Proxy:                 http.ProxyFromEnvironment,
				DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
				TLSClientConfig:       tlsCfg,
				TLSHandshakeTimeout:   10 * time.Second,
				ResponseHeaderTimeout: 60 * time.Second,
				IdleConnTimeout:       90 * time.Second,
				ForceAttemptHTTP2:     true,
				// Sessiz izlemede ölü bağlantı ping ile anlaşılır.
				HTTP2: &http.HTTP2Config{SendPingTimeout: 30 * time.Second, PingTimeout: 15 * time.Second},
			},
			// Hiçbir yönlendirme izlenmez (aynı host dahil): API sunucusu
			// yönlendirmez, yönlendiren adres yanlış adrestir.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// Close — boşta bekleyen bağlantıları bırakır (ayar değişince eski istemci için).
func (c *Client) Close() { c.http.CloseIdleConnections() }

// get — 200 dışındaki her yanıt hatadır.
func (c *Client) get(ctx context.Context, path string, q url.Values) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path+"?"+q.Encode(), nil)
	if err != nil {
		return nil, c.errf(CodeNoAddress, "istek kurulamadı")
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "coremetry")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, c.netErr(ctx, err)
	}
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		_ = resp.Body.Close()
		return nil, c.statusErr(resp.StatusCode)
	}
	return resp, nil
}

// getBody — gövdeyi sınırla okur.
func (c *Client) getBody(ctx context.Context, path string, q url.Values, limit int64) ([]byte, error) {
	resp, err := c.get(ctx, path, q)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, c.netErr(ctx, err)
	}
	if int64(len(body)) > limit {
		return nil, c.errf(CodeAPIError, "yanıt çok büyük (sınır %d MiB)", limit>>20)
	}
	return body, nil
}

func (c *Client) errf(code, format string, a ...any) error {
	return &Error{Code: code, err: fmt.Errorf("cluster %s: %s", c.name, fmt.Sprintf(format, a...))}
}

// statusErr — durum kodunu düz cümleye çevirir; sunucunun kendi metni yazılmaz.
func (c *Client) statusErr(status int) error {
	code, err := CodeAPIError, error(nil)
	switch {
	case status == http.StatusGone:
		err = ErrGone
	case status == http.StatusUnauthorized:
		code, err = CodeTokenExpired, ErrUnauthorized
	case status == http.StatusForbidden:
		code, err = CodeNoPermission, ErrForbidden
	case status == http.StatusNotFound:
		err = errors.New("adres bulunamadı (404); API sunucusu adresi olduğunu doğrulayın")
	case status >= 300 && status < 400:
		code, err = CodeRedirect, fmt.Errorf("adres başka bir yere yönlendiriyor (HTTP %d); token oraya gönderilmedi, API sunucusunun kendi adresini girin", status)
	case status == http.StatusTooManyRequests:
		err = errors.New("API sunucusu istekleri sınırlıyor (HTTP 429)")
	case status >= 500:
		err = fmt.Errorf("API sunucusu hata verdi (HTTP %d)", status)
	default:
		err = fmt.Errorf("API sunucusu beklenmeyen yanıt verdi (HTTP %d)", status)
	}
	return &Error{Code: code, Status: status, err: fmt.Errorf("cluster %s: %w", c.name, err)}
}

// netErr — ağ/TLS hatasını düz cümleye çevirir; tanınmayan hatanın metni yazılmaz
// (net.OpError IP ve port taşır). Çağıranın iptali olduğu gibi döner
// (errors.Is(err, context.Canceled) çalışır).
func (c *Client) netErr(ctx context.Context, err error) error {
	if ctx.Err() == context.Canceled {
		return fmt.Errorf("cluster %s: %w", c.name, context.Canceled)
	}
	var (
		unknownCA x509.UnknownAuthorityError
		host      x509.HostnameError
		invalid   x509.CertificateInvalidError
		verify    *tls.CertificateVerificationError
		record    tls.RecordHeaderError
		dns       *net.DNSError
		ne        net.Error
		op        *net.OpError
		errno     syscall.Errno
	)
	down := func(msg string) error { return c.errf(CodeUnreachable, "%s", msg) }
	why := ""
	if errors.As(err, &errno) {
		why = " (" + errno.Error() + ")"
	}
	switch {
	// Önce proxy: altındaki DNS ya da "refused" hatası API sunucusunun değil, proxy'nindir.
	case errors.As(err, &op) && op.Op == "proxyconnect":
		return down("proxy'ye bağlanılamadı" + why)
	case errors.As(err, &unknownCA):
		return c.errf(CodeUnknownCA, "sunucu sertifikasını imzalayan CA tanınmıyor; cluster'ın CA sertifikasını ekleyin")
	case errors.As(err, &host):
		return c.errf(CodeCertHost, "sunucu sertifikası bu host adı için düzenlenmemiş")
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
		return c.errf(CodeCertExpired, "sunucu sertifikasının süresi dolmuş ya da henüz başlamamış")
	case errors.As(err, &verify), errors.As(err, &invalid):
		return c.errf(CodeUnknownCA, "sunucu sertifikası doğrulanamadı; cluster'ın CA sertifikasını ekleyin")
	case errors.As(err, &record), errors.Is(err, http.ErrSchemeMismatch):
		return c.errf(CodeNotTLS, "sunucu bu portta TLS konuşmuyor; adresin şemasını ve portunu denetleyin")
	case errors.As(err, &dns):
		if dns.IsNotFound {
			return c.errf(CodeDNS, "host adı çözülemedi")
		}
		return c.errf(CodeDNS, "DNS sunucusu yanıt vermedi")
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return &Error{Code: CodeTimeout, err: fmt.Errorf("cluster %s: sunucu zamanında yanıt vermedi: %w", c.name, context.DeadlineExceeded)}
	case errors.Is(err, syscall.ECONNREFUSED):
		return c.errf(CodeRefused, "sunucu bağlantıyı reddetti%s", why)
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		return down("sunucu bağlantıyı yarıda kesti")
	case errors.As(err, &op) && op.Op == "dial":
		return down("sunucuya bağlanılamadı" + why)
	}
	return down("bağlantı hatası" + why)
}
