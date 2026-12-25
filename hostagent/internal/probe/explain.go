package probe

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"syscall"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Explain turns a probe's error into the two sentences the person at the
// server needs: why, and what to do. addr is host:port.
func Explain(err error, addr string) (why, next string) {
	port := addr
	if _, p, e := net.SplitHostPort(addr); e == nil {
		port = p
	}
	msg := err.Error()
	var (
		dns  *net.DNSError
		unk  x509.UnknownAuthorityError
		host x509.HostnameError
		inv  x509.CertificateInvalidError
		rec  tls.RecordHeaderError
		ans  StatusError
	)
	code := status.Code(err)
	has := func(s ...string) bool {
		for _, x := range s {
			if strings.Contains(msg, x) {
				return true
			}
		}
		return false
	}
	switch {
	case strings.HasPrefix(msg, "proxy: "):
		return "Vekil sunucu bağlantıyı kurmadı: " + strings.TrimPrefix(msg, "proxy: ") + ".",
			"Vekil sunucu adresini ve bu adrese izin verdiğini denetleyin."
	case errors.As(err, &ans):
		return explainStatus(ans)
	case errors.As(err, &dns):
		return "Bu sunucu adresi çözemiyor (DNS): " + dns.Name + ".",
			"Adresin doğru yazıldığını ve bu sunucunun DNS ayarını denetleyin."
	case errors.As(err, &unk), has("certificate signed by unknown authority", "certificate is not trusted"):
		return "Karşı tarafın sertifikası bu sunucuda tanınmıyor.",
			"Kurum sertifikasını Ayarlar › Agents › Kurulum ekranına ekleyip yeni paket indirin."
	case errors.As(err, &host), has("certificate is valid for", "doesn't contain any IP SANs"):
		return "Sertifika bu adres için düzenlenmemiş.", "Adresin sertifikadaki adla aynı yazıldığını denetleyin."
	case errors.As(err, &inv), has("certificate has expired"):
		return "Karşı tarafın sertifikası geçerli değil (süresi dolmuş olabilir).",
			"Sertifikayı ve bu sunucunun saatini denetleyin."
	case errors.As(err, &rec), has("first record does not look like a TLS handshake"):
		return "Adres şifreli (TLS) bağlantı beklemiyor.", "Adresi ve portu denetleyin."
	case code == codes.Unimplemented:
		return "Adres yanıt veriyor ama bir Collector değil.", "Collector adresini ve portunu denetleyin."
	case code == codes.Unauthenticated || code == codes.PermissionDenied:
		return "Collector kimlik doğrulaması istiyor: " + status.Convert(err).Message() + ".",
			"Collector'ın bu sunuculardan gelen veriyi kabul ettiğini denetleyin."
	case errors.Is(err, syscall.ECONNREFUSED), has("actively refused", "connection refused"):
		return "Bağlantı reddedildi.", fmt.Sprintf("Karşı tarafta %s portunun dinlendiğini denetleyin.", port)
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded), code == codes.DeadlineExceeded, has("i/o timeout", "did not properly respond"):
		return "10 saniyede yanıt gelmedi. Genellikle güvenlik duvarı bu adrese izin vermiyordur.",
			fmt.Sprintf("%s portuna izin verildikten sonra aynı komutu yeniden çalıştırın.", port)
	}
	return msg, "Sorun giderildikten sonra aynı komutu yeniden çalıştırın."
}

func explainStatus(a StatusError) (string, string) {
	switch {
	case a.Page:
		return "Adres bir web sayfası gösteriyor.", "Adresi denetleyin; bağlantıyı bir vekil sunucu da karşılıyor olabilir."
	case a.Code == http.StatusUnauthorized, a.Code == http.StatusForbidden:
		return fmt.Sprintf("Karşı taraf bağlantıyı kabul etmedi (%d).", a.Code), "Erişim iznini denetleyin."
	case a.Code == http.StatusNotFound, a.Code == http.StatusMethodNotAllowed:
		return fmt.Sprintf("Adres yanıt veriyor ama beklenen servis orada değil (%d).", a.Code), "Adresi ve portu denetleyin."
	case a.Code >= 300 && a.Code < 400:
		return fmt.Sprintf("Adres başka bir yere yönlendiriyor (%d).", a.Code), "Yönlendirilen adresi değil, asıl adresi yazın."
	}
	return fmt.Sprintf("Adres yanıt veriyor ama arkasındaki servis çalışmıyor (%d).", a.Code), "Servisin çalıştığını denetleyip aynı komutu yeniden çalıştırın."
}
