package logstore

// es_retry.go — Log Search v2 S1 (docs/logs/log-search-v2-audit.md §3 ve
// karar 3, operatör 2026-12-16): ES istemcisinin yeniden deneme politikası ve
// X-Opaque-Id.
//
// Bugüne dek istemci elastic-transport-go varsayılanıyla çalışıyordu: her
// taşıma hatasında ve 502/503/504'te beklemeden 3 kez daha. Bunun iki bedeli
// vardı: 15 sn'de yanıt başlığı gelmeyen arama 30 sn'lik bütçede ES'e ikinci
// kez gidiyordu, iptal edilen istek de sayaçta 4 kez sayılıyordu. Yeni politika:
//   - çağıranın bağlamı bitmişse (iptal ya da bütçe) yeniden denenmez (karar 3a);
//   - yanıt başlığı zaman aşımı yeniden denenmez (karar 3a);
//   - 502/503/504'te en çok 1 yeniden deneme (karar 3b);
//   - bağlantı kurulamaması (dial) ve öteki taşıma hataları: belgede karar
//     yok, bugünkü gibi 3 yeniden deneme ve düğüm dönüşü taşımada kalır.
//
// Hata yeniden denemesi taşımada (RetryOnError) kalır, böylece çok adresli
// kurulumda dial hatası bugünkü gibi sıradaki düğüme gider. Taşımanın durum
// kodu denemesi kapatılır, çünkü MaxRetries hata ve durum için ortaktır;
// 502/503/504'ün tek denemesini esPolicyRT aynı düğüme yapar.
//
// Kapatma: COREMETRY_ES_LEGACY_RETRY=1 (ya da true) açılışta bir kez okunur ve
// taşımanın eski varsayılanlarını geri getirir. X-Opaque-Id bayraktan
// bağımsızdır: yalnız gözlem başlığıdır, deneme sayısını değiştirmez.

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"

	"github.com/elastic/go-elasticsearch/v8"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	esLegacyRetryEnv = "COREMETRY_ES_LEGACY_RETRY"
	// esLegacyMaxRetries — elastic-transport-go varsayılanı (elastictransport.go:46).
	esLegacyMaxRetries = 3
	// esStatusMaxRetries — 502/503/504'te yeniden deneme tavanı (karar 3b).
	esStatusMaxRetries = 1
	// esNoTransportStatusRetry — HTTP yanıtında olamayacak kod. Taşımaya boş
	// liste verilirse varsayılan 502/503/504 geri gelir; bu kodla taşımanın
	// durum denemesi kapanır.
	esNoTransportStatusRetry = -1

	esOpaqueIDHeader = "X-Opaque-Id"
	// esOpaqueIDDefault — etiketsiz istek (PIT kapama, açılış ping'i …).
	// Sayaçtaki "diğer" ASCII değil; başlık sabit ASCII bir değer taşır.
	esOpaqueIDDefault = "coremetry"
)

// esAttemptClass — tek gönderimin sonucu.
type esAttemptClass int

const (
	esAttemptResponse         esAttemptClass = iota // yanıt geldi, kod yeniden denenmez (2xx, 4xx, 500 …)
	esAttemptCanceled                               // çağıranın bağlamı bitti: iptal ya da bütçe
	esAttemptHeaderTimeout                          // bağlantı kuruldu, yanıt başlığı süresinde gelmedi (es.go ResponseHeaderTimeout)
	esAttemptDial                                   // bağlantı kurulamadı (ret, DNS, dial zaman aşımı)
	esAttemptNetOther                               // öteki taşıma hatası (bağlantı sıfırlama, EOF, TLS …)
	esAttemptStatusRetryable                        // 502 / 503 / 504
	esAttemptStatusRetrySpent                       // 502/503/504'ün tek denemesi taşıma hatasıyla bitti
)

// esStatusRetryFailedErr — 502/503/504'ün tek yeniden denemesi taşıma
// hatasıyla biterse taşıma bu hatayı yeniden denemesin: aksi hâlde sonraki
// taşıma turunda gelen 503 yeniden denenir ve tavan (karar 3b) aşılırdı.
// Unwrap ile özgün hata errors.Is / errors.As'e açık kalır (MapBackendSlow).
type esStatusRetryFailedErr struct{ err error }

func (e *esStatusRetryFailedErr) Error() string { return e.err.Error() }
func (e *esStatusRetryFailedErr) Unwrap() error { return e.err }

// classifyESAttempt — SAF: bağlam hatası, taşıma hatası ve durum kodu →
// sınıf. Sıra önemli: net/http'nin başlık zaman aşımı ve dial zaman aşımı
// errors.Is(err, context.DeadlineExceeded) ile de eşleşir, bu yüzden bağlam
// çağıranın ctx.Err()'inden okunur ve dial, zaman aşımından önce ayrılır.
func classifyESAttempt(ctxErr, err error, status int) esAttemptClass {
	if ctxErr != nil || errors.Is(err, context.Canceled) {
		return esAttemptCanceled
	}
	if err != nil {
		var spent *esStatusRetryFailedErr
		if errors.As(err, &spent) {
			return esAttemptStatusRetrySpent
		}
		var op *net.OpError
		if errors.As(err, &op) && op.Op == "dial" {
			return esAttemptDial
		}
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			return esAttemptHeaderTimeout
		}
		return esAttemptNetOther
	}
	switch status {
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return esAttemptStatusRetryable
	}
	return esAttemptResponse
}

// esMaxSends — SAF karar tablosu: bu sınıftaki bir istek en çok kaç kez
// gönderilir (ilk gönderim dahil). legacy = taşımanın eski varsayılanı: her
// hatada ve 502/503/504'te 1 + 3. Eski iptalde 4 taşıma çağrısının yalnız
// ilki sunucuya ulaşır, kalanı bitmiş bağlamla hemen düşer; sayaç dördünü de
// sayar.
func esMaxSends(c esAttemptClass, legacy bool) int {
	if c == esAttemptResponse || c == esAttemptStatusRetrySpent {
		return 1 // spent yalnız yeni politikada oluşur: deneme zaten kullanıldı
	}
	if legacy {
		return 1 + esLegacyMaxRetries
	}
	switch c {
	case esAttemptCanceled, esAttemptHeaderTimeout:
		return 1
	case esAttemptStatusRetryable:
		return 1 + esStatusMaxRetries
	}
	return 1 + esLegacyMaxRetries // dial ve öteki taşıma hataları: bugünkü gibi
}

// esRetryOnError — taşımanın hata denemesi kararı (yeni politika).
func esRetryOnError(req *http.Request, err error) bool {
	return esMaxSends(classifyESAttempt(req.Context().Err(), err, 0), false) > 1
}

// esLegacyRetry — kapatma bayrağı; süreç başına bir kez okunur. Testler
// değiştirebilsin diye değişken.
var esLegacyRetry = sync.OnceValue(func() bool {
	v := strings.TrimSpace(os.Getenv(esLegacyRetryEnv))
	on := v == "1" || strings.EqualFold(v, "true")
	if on {
		log.Printf("[logstore-es] %s=%s — ES retry policy is the legacy transport default "+
			"(3 retries on every error and on 502/503/504)", esLegacyRetryEnv, v)
	}
	return on
})

// withESRequestPolicy — istemci yapılandırmasına deneme politikasını ve
// X-Opaque-Id sarmalayıcısını uygular. cfg.Transport, sayacı da içeren taban
// zincirdir; sarmalayıcı onun dışına konur, böylece her gönderim sayılır.
func withESRequestPolicy(cfg *elasticsearch.Config, legacy bool) {
	cfg.Transport = &esPolicyRT{base: cfg.Transport, legacy: legacy}
	if legacy {
		return
	}
	cfg.MaxRetries = esLegacyMaxRetries
	cfg.RetryOnError = esRetryOnError
	cfg.RetryOnStatus = []int{esNoTransportStatusRetry}
}

// esOpaqueID — SAF: sorgu etiketi → X-Opaque-Id değeri. Etiket sayacın yüzey
// adıyla aynıdır (es_meter.go esSurfaceLabel); başlıkta yalnız yazdırılabilir
// ASCII kalır.
func esOpaqueID(tag string) string {
	if strings.TrimSpace(tag) == "" {
		return esOpaqueIDDefault
	}
	label := esSurfaceLabel(tag)
	var b strings.Builder
	for i := 0; i < len(label); i++ {
		if c := label[i]; c >= 0x20 && c < 0x7f {
			b.WriteByte(c)
		}
	}
	if s := strings.TrimSpace(b.String()); s != "" {
		return s
	}
	return esOpaqueIDDefault
}

// esPolicyRT — X-Opaque-Id ekler ve 502/503/504'ün tek yeniden denemesini
// yapar (legacy'de denemeyi taşımaya bırakır).
type esPolicyRT struct {
	base   http.RoundTripper
	legacy bool
}

func (t *esPolicyRT) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	ctx := req.Context()
	res, err := base.RoundTrip(esOutgoing(req, nil))
	if t.legacy {
		return res, err
	}
	for sent := 1; err == nil && sent < esMaxSends(classifyESAttempt(ctx.Err(), nil, res.StatusCode), false); sent++ {
		body, ok := esRewindBody(req)
		if !ok {
			break
		}
		if res.Body != nil {
			_, _ = io.Copy(io.Discard, res.Body)
			_ = res.Body.Close()
		}
		res, err = base.RoundTrip(esOutgoing(req, body))
		if err != nil {
			return nil, &esStatusRetryFailedErr{err: err}
		}
	}
	return res, err
}

// esRewindBody — yeniden gönderim için gövde. Gövdesiz istekte (nil, true);
// geri sarılamıyorsa ok=false (deneme yapılmaz). Taşıma, deneme açıkken
// GetBody'yi kendisi doldurur (elastictransport.go:384-398).
func esRewindBody(req *http.Request) (io.ReadCloser, bool) {
	if req.Body == nil || req.Body == http.NoBody {
		return nil, true
	}
	if req.GetBody == nil {
		return nil, false
	}
	b, err := req.GetBody()
	if err != nil {
		return nil, false
	}
	return b, true
}

// esOutgoing — gönderilecek kopya: özgün istek değişmez (RoundTripper
// sözleşmesi). body nil değilse kopyanın gövdesi o olur. X-Opaque-Id
// çağıran koymadıysa eklenir.
func esOutgoing(req *http.Request, body io.ReadCloser) *http.Request {
	r := req.Clone(req.Context())
	if body != nil {
		r.Body = body
	}
	if r.Header == nil {
		r.Header = http.Header{}
	}
	if r.Header.Get(esOpaqueIDHeader) == "" {
		r.Header.Set(esOpaqueIDHeader, esOpaqueID(chstore.QueryTag(req.Context())))
	}
	return r
}
