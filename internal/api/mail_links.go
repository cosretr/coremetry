package api

// mail_links.go — postaya giren bağlantılar ve kimliksiz aboneliğin sınırı.
//
// Postadaki adres isteğin başlıklarından KURULMAZ: Host / X-Forwarded-* istemcinin
// elindedir. Kaynak operatörün genel adresidir (COREMETRY_PUBLIC_URL).

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var errNoPublicURL = errors.New("public URL not configured")

// subscribeHostRate — bağlanan adres başına tavan. allowSubscribeRate'in anahtarı
// X-Forwarded-For olabildiği için tek başına sınır sayılmaz. Ingress arkasında
// bütün istekler aynı adresten gelir: pay ortaktır, bu yüzden geniş ve yalnız geçerli
// istekten düşülür.
var subscribeHostRate = newIPWindowLimiter(60, time.Minute, nil)

// statusConfirmLink — SAF: abonelik onay bağlantısı; genel adres yoksa "".
func statusConfirmLink(publicURL, token string) string {
	base := strings.TrimRight(strings.TrimSpace(publicURL), "/")
	if base == "" {
		return ""
	}
	return base + "/api/public-status/confirm?token=" + url.QueryEscape(token)
}

// canMailStatusLink — onay postası kurulabilir mi; değilse kayıt "gönderildi" damgası almaz.
func (s *Server) canMailStatusLink() bool {
	return s.notify != nil && statusConfirmLink(s.notify.PublicURL(), "x") != ""
}

// sendStatusConfirmation — onay postası. Genel adres yoksa gönderilmez; çağıran bunu
// "posta kurulu değil" yanıtıyla söyler, kayıt durur.
func (s *Server) sendStatusConfirmation(r *http.Request, email, token string) error {
	if s.notify == nil {
		return errors.New("notifier not configured")
	}
	link := statusConfirmLink(s.notify.PublicURL(), token)
	if link == "" {
		return errNoPublicURL
	}
	body := "Click the link below to confirm your subscription to status page updates.\n\n" +
		link + "\n\n" +
		"If you didn't request this, you can ignore this message — your address won't receive further mail."
	return s.notify.SendMail(r.Context(), []string{email}, "Confirm your status page subscription", body)
}

// problemLink — atama postasındaki Problem bağlantısı: genel adres; tanımlı değilse
// isteğin adresi (bu ucu yalnız oturumlu editör çağırır).
func (s *Server) problemLink(r *http.Request, id string) string {
	path := "/problems?problem=" + url.QueryEscape(id)
	if s.notify != nil {
		if base := strings.TrimRight(s.notify.PublicURL(), "/"); base != "" {
			return base + path
		}
	}
	scheme := "http"
	if v := r.Header.Get("X-Forwarded-Proto"); v != "" {
		scheme = v
	} else if r.TLS != nil {
		scheme = "https"
	}
	host := r.Host
	if v := r.Header.Get("X-Forwarded-Host"); v != "" {
		host = v
	}
	if host == "" {
		return ""
	}
	return fmt.Sprintf("%s://%s%s", scheme, host, path)
}

// photoContentType — SAF: dizinden gelen fotoğraf yalnız resimse sunulur; değilse "".
func photoContentType(b []byte) string {
	switch ct := http.DetectContentType(b); ct {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		return ct
	}
	return ""
}
