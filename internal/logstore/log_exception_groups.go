package logstore

// log_exception_groups.go — v0.10.2666 (operatör onayı 2026-12-20; spec
// docs/logs/log-exception-groups.md). Exception grupları yalnız span'lerden
// kuruluyordu; bazı Java uygulamaları exception'ı LOGA yazar (`throwable`
// metin alanı, isteğe bağlı `error_code`, seviye alanı yok). Bu dosya iki
// backend'in ortak sözleşmesi + SAF son işlemi:
//
//   - kapsam ZORUNLU (servis / servis kümesi / takım değerleri) — kapsamsız
//     filo taraması yok; pencere varsayılan 15 dk, tavan 1 sa; ≤ 50 grup;
//   - sınıf = ilk satırın ilk `:` ya da boşluk öncesi; mesaj = sınıftan sonraki
//     kısım, uuid / hex / sayı maskeli, ≤ 80 karakter. ES ≥ 8.12 bunu ES|QL'de
//     yapar; Go aynı kuralı TEKRAR uygular (idempotent) — eski sürümün ham
//     başlığı ve CH satırı aynı anahtara düşsün;
//   - kind: coded == 0 ya da coded/count < 0.2 → technical, aksi coded
//     (ölçüm: error_code yok ≈ teknik exception, var ≈ iş akışı hatası).
//
// İsteğe bağlı yetenek: Switchable İLETMEZ (switchable.go ilkesi) — çağıran
// logstore.Unwrap ile sorar; uygulamayan backend "desteklenmiyor" demektir.

import (
	"context"
	"errors"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	// LogExceptionsDefaultWindow — pencere verilmezse son 15 dk.
	LogExceptionsDefaultWindow = 15 * time.Minute
	// LogExceptionsMaxWindow — pencere tavanı.
	LogExceptionsMaxWindow = time.Hour
	// LogExceptionsTimeout — tek okumanın istek tavanı.
	LogExceptionsTimeout = 10 * time.Second
	// LogExceptionsMaxGroups — dönen grup tavanı (sorgu LIMIT'i).
	LogExceptionsMaxGroups = 50
	// LogExceptionsCodedShare — coded/count bu payın altındaysa grup teknik.
	LogExceptionsCodedShare = 0.2

	// logExcErrorCodeField — iş akışı kod alanı (belge kökünde; yoksa coded 0).
	logExcErrorCodeField = "error_code"
	logExcHeadLen        = 160
	logExcMsgLen         = 80
	logExcClassLen       = 160
	logExcServicesMax    = 5
	logExcSampleLen      = 240

	// LogExceptionKindTechnical / LogExceptionKindCoded — grup türü.
	LogExceptionKindTechnical = "technical"
	LogExceptionKindCoded     = "coded"
)

var (
	// ErrLogExceptionsUnsupported — backend (ya da sürümü) desteklemiyor.
	ErrLogExceptionsUnsupported = errors.New("log exception groups unsupported on this logs backend")
	// ErrLogExceptionsScope — kapsam yok (servis / takım zorunlu).
	ErrLogExceptionsScope = errors.New("log exception groups: service or team scope required")
	// ErrLogExceptionsTeamDisabled — takım istendi ama takım alanı ayarlı değil
	// (yan tümcesiz sorgu filo taraması olurdu; istek GİTMEZ).
	ErrLogExceptionsTeamDisabled = errors.New("log exception groups: team log field not configured")
)

// LogExceptionGrouper — isteğe bağlı backend yeteneği.
type LogExceptionGrouper interface {
	LogExceptionGroups(ctx context.Context, q LogExceptionQuery) (*LogExceptionResult, error)
}

// LogExceptionQuery — kapsam + pencere. TeamValues takım etiketinin ham
// yazımları (copilot_team_logs.go çözer); Team yalnız teşhis.
type LogExceptionQuery struct {
	Service    string
	Services   []string
	Team       string
	TeamValues []string
	Env        string
	From, To   time.Time
	// MaxWindow — pencere tavanı (0 = LogExceptionsMaxWindow). Yalnız CoSRE
	// sorusu büyütür; en çok LogExceptionsAskWindow.
	MaxWindow time.Duration
}

// LogExceptionGroup — bir (sınıf, maskeli mesaj) grubu.
type LogExceptionGroup struct {
	Class   string `json:"class"`
	Message string `json:"message"`
	Count   int64  `json:"count"`
	Coded   int64  `json:"coded"`
	Kind    string `json:"kind"`
	// Services — en çok logExcServicesMax ad (sürüm VALUES desteklemiyorsa boş);
	// ServiceCount — ayrık servis sayısı (birleşimde alt sınır).
	Services     []string `json:"services"`
	ServiceCount int64    `json:"serviceCount"`
	FirstSeenNs  int64    `json:"firstSeenNs"`
	LastSeenNs   int64    `json:"lastSeenNs"`
	Sample       string   `json:"sample,omitempty"`
}

// LogExceptionResult — cevap + dürüstlük zarfı.
type LogExceptionResult struct {
	Groups  []LogExceptionGroup `json:"groups"`
	Total   int64               `json:"total"`
	FromNs  int64               `json:"fromNs"`
	ToNs    int64               `json:"toNs"`
	Backend string              `json:"backend"`
	Partial bool                `json:"partial,omitempty"`
	// Masked — mesaj maskesi sorguda uygulandı (ES ≥ 8.12 / CH); false =
	// sorgu ham başlıkla grupladı, maske yalnız Go birleşiminde.
	Masked bool `json:"masked"`
	// EnvUnapplied — env istendi ama env alanı çözülemedi (süzülmedi).
	EnvUnapplied bool `json:"envUnapplied,omitempty"`
	// Dropped — haritada bulunmayıp sorgudan düşen isteğe bağlı sütunlar.
	Dropped []string `json:"dropped,omitempty"`
}

// LogExceptionWindow — SAF: to sıfır → now; from sıfır / sonra → to − 15 dk;
// genişlik tavanı aşarsa from = to − 1 sa.
func LogExceptionWindow(from, to, now time.Time) (time.Time, time.Time) {
	return LogExceptionWindowMax(from, to, now, 0)
}

// LogExceptionsAskWindow — sorulan pencerenin tavanı (uç noktaların tavanı 1 saat kalır).
const LogExceptionsAskWindow = 24 * time.Hour

// LogExceptionWindowMax — SAF: LogExceptionWindow, verilen tavanla (0 = 1 saat).
func LogExceptionWindowMax(from, to, now time.Time, ceiling time.Duration) (time.Time, time.Time) {
	if ceiling <= 0 {
		ceiling = LogExceptionsMaxWindow
	}
	ceiling = min(ceiling, LogExceptionsAskWindow)
	if to.IsZero() {
		to = now
	}
	if from.IsZero() || !from.Before(to) {
		from = to.Add(-LogExceptionsDefaultWindow)
	}
	if to.Sub(from) > ceiling {
		from = to.Add(-ceiling)
	}
	return from, to
}

// normalizeLogExcQuery — SAF: kapsam doğrulaması + pencere kıstırması.
// Servis kümesi tekil/sıralı (logServicesSet), takım değerleri teamLogValues.
func normalizeLogExcQuery(q LogExceptionQuery, now time.Time) (LogExceptionQuery, error) {
	q.Service = strings.TrimSpace(q.Service)
	q.Services = logServicesSet(Filter{Service: q.Service, Services: q.Services})
	if q.Service != "" {
		q.Services = nil
	}
	q.TeamValues = teamLogValues(q.TeamValues)
	if q.Service == "" && len(q.Services) == 0 && len(q.TeamValues) == 0 {
		return q, ErrLogExceptionsScope
	}
	q.Env = strings.TrimSpace(q.Env)
	q.From, q.To = LogExceptionWindowMax(q.From, q.To, now, q.MaxWindow)
	return q, nil
}

// LogExceptionKind — SAF: kind kuralı.
func LogExceptionKind(count, coded int64) string {
	if coded <= 0 || count <= 0 || float64(coded)/float64(count) < LogExceptionsCodedShare {
		return LogExceptionKindTechnical
	}
	return LogExceptionKindCoded
}

var (
	logExcUUIDRE  = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)
	logExcHexRE   = regexp.MustCompile(`0[xX][0-9a-fA-F]+|\b[0-9a-fA-F]{16,}\b`)
	logExcDigitRE = regexp.MustCompile(`[0-9]+`)
	logExcClassRE = regexp.MustCompile(`^\s*([^:\s]+)`)
	logExcRestRE  = regexp.MustCompile(`^\s*[^:\s]+:?\s*`)
)

// Maske desenleri — ES|QL ve CH kurucuları AYNI metni kullanır (Go ile tek
// kaynak; üç yerde ayrışan maske aynı grubu ikiye bölerdi).
const (
	logExcUUIDPattern  = `[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`
	logExcHexPattern   = `0[xX][0-9a-fA-F]+|\b[0-9a-fA-F]{16,}\b`
	logExcDigitPattern = `[0-9]+`
	logExcClassPattern = `^\s*([^:\s]+)[\s\S]*$`
	logExcRestPattern  = `^\s*[^:\s]+:?\s*`
	logExcLinePattern  = `[\r\n][\s\S]*`
)

// excFirstLine — SAF: ilk satır (CR/LF öncesi).
func excFirstLine(s string) string {
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		return s[:i]
	}
	return s
}

func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// MaskLogExceptionMessage — SAF: uuid → <uuid>, hex → <hex>, sayı → <n>,
// kırpma. Maskeli metne yeniden uygulanınca değişmez (idempotent).
func MaskLogExceptionMessage(s string) string {
	s = logExcUUIDRE.ReplaceAllString(s, "<uuid>")
	s = logExcHexRE.ReplaceAllString(s, "<hex>")
	s = logExcDigitRE.ReplaceAllString(s, "<n>")
	return clipRunes(strings.TrimSpace(s), logExcMsgLen)
}

// SplitLogException — SAF: ham metin (throwable başı) → sınıf + maskeli mesaj.
func SplitLogException(head string) (class, msg string) {
	line := excFirstLine(head)
	m := logExcClassRE.FindStringSubmatch(line)
	if m == nil {
		return "", ""
	}
	class = clipRunes(m[1], logExcClassLen)
	rest := logExcRestRE.ReplaceAllString(line, "")
	if rest == line { // ön ek yok (olamaz; savunma)
		rest = ""
	}
	return class, MaskLogExceptionMessage(rest)
}

// logExcRow — backend'in ham grup satırı (Class boşsa Head'den çözülür).
type logExcRow struct {
	Class, Message, Head string
	Count, Coded, SvcN   int64
	Services             []string
	First, Last          int64
	Sample               string
}

// mergeLogExcRows — SAF: satırları (sınıf, maskeli mesaj) anahtarında
// birleştirir, kind atar, sayı azalan (eşitlikte sınıf, mesaj) sıralar,
// tavanlar. Toplam = tüm satırların sayısı.
func mergeLogExcRows(rows []logExcRow, limit int) ([]LogExceptionGroup, int64) {
	type key struct{ c, m string }
	idx := map[key]int{}
	var out []LogExceptionGroup
	var total int64
	for _, r := range rows {
		cls, msg := strings.TrimSpace(r.Class), r.Message
		if cls == "" {
			cls, msg = SplitLogException(r.Head)
		} else {
			cls = clipRunes(excFirstLine(cls), logExcClassLen)
			msg = MaskLogExceptionMessage(excFirstLine(msg))
		}
		if cls == "" {
			cls = "?"
		}
		total += r.Count
		k := key{cls, msg}
		i, ok := idx[k]
		if !ok {
			idx[k] = len(out)
			out = append(out, LogExceptionGroup{Class: cls, Message: msg, Services: []string{}})
			i = len(out) - 1
		}
		g := &out[i]
		g.Count += r.Count
		g.Coded += r.Coded
		if r.SvcN > g.ServiceCount {
			g.ServiceCount = r.SvcN
		}
		for _, sv := range r.Services {
			sv = strings.TrimSpace(sv)
			if sv == "" || containsStr(g.Services, sv) || len(g.Services) >= logExcServicesMax {
				continue
			}
			g.Services = append(g.Services, sv)
		}
		if r.First > 0 && (g.FirstSeenNs == 0 || r.First < g.FirstSeenNs) {
			g.FirstSeenNs = r.First
		}
		if r.Last > g.LastSeenNs {
			g.LastSeenNs = r.Last
		}
		if g.Sample == "" {
			g.Sample = clipRunes(strings.TrimSpace(excFirstLine(r.Sample)), logExcSampleLen)
		}
	}
	for i := range out {
		sort.Strings(out[i].Services)
		if int64(len(out[i].Services)) > out[i].ServiceCount {
			out[i].ServiceCount = int64(len(out[i].Services))
		}
		out[i].Kind = LogExceptionKind(out[i].Count, out[i].Coded)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		if out[i].Class != out[j].Class {
			return out[i].Class < out[j].Class
		}
		return out[i].Message < out[j].Message
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, total
}

func containsStr(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}
