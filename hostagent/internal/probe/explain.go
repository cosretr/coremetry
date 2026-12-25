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
	"regexp"
	"strconv"
	"strings"
	"syscall"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Untrusted — the other side's certificate is signed by nobody this server
// knows: another certificate file may help.
func Untrusted(err error) bool {
	var unk x509.UnknownAuthorityError
	return err != nil && (errors.As(err, &unk) || strings.Contains(err.Error(), "certificate signed by unknown authority") ||
		strings.Contains(err.Error(), "certificate is not trusted"))
}

// Explain turns a probe's error into the two sentences the person at the
// server needs: why, and what to do. addr is host:port.
func Explain(err error, addr string) (why, next string) { return explain(err, addr, false) }

// ExplainRecorded is Explain for the text the built-in Collector noted
// (delivery.Record.Error): the types are gone, and the agent is installed.
func ExplainRecorded(msg, addr string) (why, next string) {
	return explain(errors.New(msg), addr, true)
}

var answered = regexp.MustCompile(`(?:answered|HTTP status code received from server:) (\d{3})\b`)

func explain(err error, addr string, installed bool) (why, next string) {
	port := addr
	if _, p, e := net.SplitHostPort(addr); e == nil {
		port = p
	}
	msg := err.Error()
	var (
		dns  *net.DNSError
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
	if !errors.As(err, &ans) {
		if m := answered.FindStringSubmatch(msg); m != nil {
			ans.Code, _ = strconv.Atoi(m[1])
		}
		ans.Page = ans.Code == 0 && has("web page")
	}
	switch {
	case strings.HasPrefix(msg, "proxy: "):
		return "Vekil sunucu bağlantıyı kurmadı: " + strings.TrimPrefix(msg, "proxy: ") + ".",
			"Vekil sunucu adresini ve bu adrese izin verdiğini denetleyin."
	case ans != StatusError{}:
		return explainStatus(ans, installed)
	case errors.As(err, &dns):
		return "Bu sunucu adresi çözemiyor (DNS): " + dns.Name + ".",
			"Adresin doğru yazıldığını ve bu sunucunun DNS ayarını denetleyin."
	case has("no such host", "zero addresses", "getaddrinfow"):
		return "Bu sunucu adresi çözemiyor (DNS): " + addr + ".",
			"Adresin doğru yazıldığını ve bu sunucunun DNS ayarını denetleyin."
	case Untrusted(err) && installed:
		return "Karşı tarafın sertifikası bu sunucuda tanınmıyor.",
			"Kurum sertifikasını Ayarlar › Agents › Kurulum ekranına ekleyin, yeni paket indirip bu sunucuda aynı komutu çalıştırın."
	case Untrusted(err):
		return "Karşı tarafın sertifikası bu sunucuda tanınmıyor.",
			"Kurum sertifikasını Ayarlar › Agents › Kurulum ekranına ekleyip yeni paket indirin."
	case errors.As(err, &host), has("certificate is valid for", "doesn't contain any IP SANs"):
		return "Sertifika bu adres için düzenlenmemiş.", "Adresin sertifikadaki adla aynı yazıldığını denetleyin."
	case errors.As(err, &inv), has("certificate has expired"):
		return "Karşı tarafın sertifikası geçerli değil (süresi dolmuş olabilir).",
			"Sertifikayı ve bu sunucunun saatini denetleyin."
	case errors.As(err, &rec), has("first record does not look like a TLS handshake"):
		return "Adres şifreli (TLS) bağlantı beklemiyor.", "Adresi ve portu denetleyin."
	case has("forcibly closed", "connection reset by peer", "handshake failed: EOF"):
		// Windows reports a plaintext port this way: the peer closes before the
		// answer is read. A firewall that cuts TLS looks the same.
		if has("handshake") {
			return "Bağlantı, şifreleme (TLS) kurulurken kesildi.",
				"Portun TLS beklediğini ve aradaki güvenlik duvarının ya da vekil sunucunun bağlantıyı kesmediğini denetleyin."
		}
		return "Karşı taraf bağlantıyı kesti.", "Adresi, portu ve aradaki güvenlik duvarını denetleyin."
	case code == codes.Unimplemented, has("unknown service", "unknown method"):
		return "Adres yanıt veriyor ama bir Collector değil.", "Collector adresini ve portunu denetleyin."
	case code == codes.Unauthenticated || code == codes.PermissionDenied:
		return "Collector kimlik doğrulaması istiyor: " + status.Convert(err).Message() + ".",
			"Collector'ın bu sunuculardan gelen veriyi kabul ettiğini denetleyin."
	case code == codes.ResourceExhausted, has("memory usage"):
		return "Collector dolu, yeni veriyi geri çeviriyor.", "Merkezi Collector'ın bellek ve kuyruk durumunu denetleyin."
	case errors.Is(err, syscall.ECONNREFUSED), has("actively refused", "connection refused"):
		return "Bağlantı reddedildi.", fmt.Sprintf("Karşı tarafta %s portunun dinlendiğini denetleyin.", port)
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded), code == codes.DeadlineExceeded,
		has("deadline exceeded", "i/o timeout", "did not properly respond", "Client.Timeout"):
		if installed {
			return "Collector'dan yanıt gelmiyor. Genellikle güvenlik duvarı bu adrese izin vermiyordur.",
				fmt.Sprintf("Bu sunucudan %s portuna izin verildiğini denetleyin.", port)
		}
		return "10 saniyede yanıt gelmedi. Genellikle güvenlik duvarı bu adrese izin vermiyordur.",
			fmt.Sprintf("%s portuna izin verildikten sonra aynı komutu yeniden çalıştırın.", port)
	}
	if installed {
		return "Collector veriyi kabul etmedi: " + msg + ".", "Merkezi Collector'ın çalıştığını ve bu sunucudan ulaşıldığını denetleyin."
	}
	return "Beklenmeyen hata: " + msg + ".", "Sorun giderildikten sonra aynı komutu yeniden çalıştırın."
}

func explainStatus(a StatusError, installed bool) (string, string) {
	switch {
	case a.Page:
		return "Adres bir web sayfası gösteriyor.", "Adresi denetleyin; bağlantıyı bir vekil sunucu da karşılıyor olabilir."
	case a.Code == http.StatusTooManyRequests:
		return "Collector dolu, yeni veriyi geri çeviriyor (429).", "Merkezi Collector'ın bellek ve kuyruk durumunu denetleyin."
	case a.Code == http.StatusUnauthorized, a.Code == http.StatusForbidden:
		return fmt.Sprintf("Karşı taraf bağlantıyı kabul etmedi (%d).", a.Code), "Erişim iznini denetleyin."
	case a.Code == http.StatusNotFound, a.Code == http.StatusMethodNotAllowed:
		return fmt.Sprintf("Adres yanıt veriyor ama beklenen servis orada değil (%d).", a.Code), "Adresi ve portu denetleyin."
	case a.Code >= 300 && a.Code < 400:
		return fmt.Sprintf("Adres başka bir yere yönlendiriyor (%d).", a.Code), "Yönlendirilen adresi değil, asıl adresi yazın."
	}
	if a.Code < 500 {
		return fmt.Sprintf("Karşı taraf isteği kabul etmedi (%d).", a.Code), "Adresi ve portu denetleyin."
	}
	next := "Servisin çalıştığını denetleyip aynı komutu yeniden çalıştırın."
	if installed {
		next = "Merkezi Collector'ın çalıştığını denetleyin."
	}
	return fmt.Sprintf("Adres yanıt veriyor ama arkasındaki servis çalışmıyor (%d).", a.Code), next
}
