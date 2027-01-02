package api

// chat_names_subject.go — soru öznesini ADIYLA veriyor mu. Veriyorsa takım
// kapsamı gerekmez: ne "hangi takımdasın" sorulur ne de cevabın altına
// "Takımını seç" kartı konur.

import (
	"context"
	"regexp"
	"strings"
	"time"
)

// errorCodeRe — filoda aranabilecek kadar özgül hata kodları (veritabanı ve
// sürücü aileleri). Genel sözcükler (timeout) ve HTTP kodları bilerek yok.
var errorCodeRe = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])((?:ORA|TNS|PLS|UCP|DPI|DPY|SP2)-\d{4,5})(?:$|[^\p{N}])`)

// specificErrorCode — SAF: metindeki ilk hata kodu (büyük harfle; "" = yok).
func specificErrorCode(text string) string {
	if m := errorCodeRe.FindStringSubmatch(text); m != nil {
		return strings.ToUpper(m[1])
	}
	return ""
}

// namedDBRe — "SHOPDB veritabanı", "SHOPDB'ye bağlanan".
var (
	namedDBRe   = regexp.MustCompile(`(?i)([A-Za-z][A-Za-z0-9_$#-]{2,})(?:['’]\p{L}+)?\s+(?:veritaban|database|db(?:\s|$|['’]))`)
	namedDBStop = setOf("hangi", "which", "the", "tüm", "bir", "her", "all", "oracle", "postgres", "mysql", "mongo", "redis", "bizim", "our", "slow", "yavas", "prod", "test", "uat", "sql", "nosql", "db")
	// namedDBShape — ad biçimi: iki büyük harf, rakam, ayraç ya da "db" soneki.
	// Sıradan sözcük ("sorunlu veritabanı", "ekibimin veritabanları") ad değildir;
	// düz yazılmış ad ("orders veritabanı") katalogdan tanınır (chatNamesSubject).
	namedDBShape = regexp.MustCompile(`[A-Z].*[A-Z]|[0-9_$#-]|(?i:db)$`)
)

// namesSubject — SAF.
func namesSubject(q string, services, envs []string) bool {
	if specificErrorCode(q) != "" || len(explicitStateServices(q, services)) > 0 || serviceWordName(q, services) != "" || extractServiceEntity(normalizeGuidedMsg(q), services, envs) != "" {
		return true
	}
	if m := namedDBRe.FindStringSubmatch(q); m != nil && !namedDBStop[strings.ToLower(m[1])] && namedDBShape.MatchString(m[1]) {
		return true
	}
	user, ok := dbUserAsk(q)
	return ok && user != ""
}

func (s *Server) chatNamesSubject(ctx context.Context, q string) bool {
	if namesSubject(q, s.guidedServiceNames(ctx), s.guidedEnvNames(ctx)) {
		return true
	}
	if m := namedDBRe.FindStringSubmatch(q); m == nil || namedDBStop[strings.ToLower(m[1])] || teamShapedQuestion(q) {
		return false
	}
	to := chatClockNow(ctx, chatStateNow)
	rows, err := s.dbTargetRows(ctx, to.Add(-time.Hour), to)
	return err == nil && dbHealthTextTarget(q, rows) != ""
}
