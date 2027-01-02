package api

// log_exception_groups.go — v0.10.2666 (operatör onayı 2026-12-20; spec
// docs/logs/log-exception-groups.md). Log kaynaklı exception grupları:
//
//   GET /api/logs/exception-groups?service=|team=&env=&range=   (ya da from/to ns)
//
// api.go BÜYÜMEZ (TestApiGoDoesNotGrow): rota bu dosyada, kayıt init()'te
// registerRoutesExtra ile. Rol kapısı YOK — salt okunur; viewer görür.
// Kapsam ZORUNLU (servis ya da takım): kapsamsız filo taraması 400, ES'e hiç
// gitmez. serveCached 60 sn; anahtar TÜM girdileri özetler (backend
// yapılandırma özeti, servis, takım + çözülen etiket değerleri SIRALI, env,
// pencere boyu + bitiş dakikası). Desteklemeyen backend / sürüm ve zaman
// aşımı 200 + bayrak (ekran "okunamadı" der, "yok" demez); beklenmeyen hata
// önbelleğe girmez.
//
// Okuyucu (readLogExceptions) CoSRE ile ORTAK: copilot_log_exceptions.go
// aynı durum sınıflandırmasını ve kendi 60 sn önbelleğini kullanır.

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/logstore"
)

func init() { registerRoutesExtra("log-exception-groups", (*Server).registerLogExceptionRoutes) }

func (s *Server) registerLogExceptionRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/logs/exception-groups", s.getLogExceptionGroups)
}

const logExcTTL = 60 * time.Second

// Okuma durumları.
const (
	logExcOK          = "ok"
	logExcUnsupported = "unsupported"
	logExcTimedOut    = "timeout"
	logExcFailed      = "failed"
)

// logExcScope — okumanın kapsamı + penceresi (anahtarın girdileri).
type logExcScope struct {
	Service    string
	Services   []string // takım alanı ayarsız takım kapsamı: çözülen servisler
	Team       string
	TeamLabel  string // adım metninde gösterilen ad; okumayı değiştirmez
	TeamValues []string
	Env        string
	From, To   time.Time
	MaxWindow  time.Duration // 0 = 1 saat (logstore)
}

// logExcOutcome — okumanın sonucu (CoSRE önbelleğine yalnız ok / unsupported girer).
type logExcOutcome struct {
	State  string                       `json:"state"`
	Res    *logstore.LogExceptionResult `json:"res,omitempty"`
	Reason string                       `json:"reason,omitempty"`
	FromMs int64                        `json:"fromMs"`
	ToMs   int64                        `json:"toMs"`
	// AskedFromMs — sorulan pencerenin başı; 0 = okunan pencere sorulanla aynı.
	AskedFromMs int64 `json:"askedFromMs,omitempty"`
	// clockLoc — v2 sohbeti: geçmişte biten pencere bu dilimin saatleriyle yazılır.
	clockLoc *time.Location
}

// logExcKey — SAF (hash-all-inputs): ayrı alanlar fnvStr ayırıcılı; takım
// değerleri sıralı (aynı küme aynı anahtar); pencere boyu + bitiş dakikası.
func logExcKey(prefix, cfg string, sc logExcScope) string {
	tv := append([]string(nil), sc.TeamValues...)
	sort.Strings(tv)
	sv := append([]string(nil), sc.Services...)
	sort.Strings(sv)
	parts := []string{cfg, sc.Service, sc.Team, sc.Env,
		strconv.FormatInt(int64(sc.To.Sub(sc.From)/time.Second), 10),
		strconv.FormatInt(sc.To.Unix()/60, 10),
		strconv.Itoa(len(tv))}
	parts = append(parts, tv...)
	parts = append(parts, strconv.Itoa(len(sv)))
	parts = append(parts, sv...)
	return prefix + fnvStr(parts...)
}

// logExcWindow — SAF: ?from=&to= (ns) varsa o, yoksa ?range= süresi (varsayılan
// 15 dk) bitişi dakikaya oturtulmuş şimdi; sonra logstore tavanı (≤ 1 sa).
func logExcWindow(r *http.Request, now time.Time) (time.Time, time.Time) {
	if f, t, ok := absRangeWindow(r); ok {
		return logstore.LogExceptionWindow(f, t, now)
	}
	d := parseDuration(r.URL.Query().Get("range"), logstore.LogExceptionsDefaultWindow)
	if d <= 0 {
		d = logstore.LogExceptionsDefaultWindow
	}
	to := now.Truncate(time.Minute)
	return logstore.LogExceptionWindow(to.Add(-d), to, now)
}

// logExceptionGrouper — canlı backend'in yeteneği (Switchable iletmez; Unwrap).
func (s *Server) logExceptionGrouper() logstore.LogExceptionGrouper {
	if s == nil || s.logs == nil {
		return nil
	}
	g, _ := logstore.Unwrap(s.logs).(logstore.LogExceptionGrouper)
	return g
}

// logsBackendName — yanıtın backend etiketi.
func (s *Server) logsBackendName() string {
	if s == nil || s.logs == nil {
		return ""
	}
	if b, ok := logstore.Unwrap(s.logs).(interface{ Backend() string }); ok {
		return b.Backend()
	}
	return ""
}

// classifyLogExcErr — SAF: hata → durum + kısa gerekçe.
func classifyLogExcErr(ctx context.Context, err error) (string, string) {
	switch {
	case errors.Is(err, logstore.ErrLogExceptionsUnsupported):
		return logExcUnsupported, "backend desteklemiyor"
	case errors.Is(err, logstore.ErrLogExceptionsTeamDisabled):
		return logExcUnsupported, "takım log alanı ayarlı değil"
	case logstore.IsLogExceptionsTimeout(err) || (ctx != nil && ctx.Err() != nil):
		return logExcTimedOut, "zaman aşımı"
	}
	return logExcFailed, truncate(err.Error(), 160)
}

// readLogExceptions — önbelleksiz tek okuma + durum sınıflandırması.
func (s *Server) readLogExceptions(ctx context.Context, sc logExcScope) logExcOutcome {
	o := logExcOutcome{FromMs: sc.From.UnixMilli(), ToMs: sc.To.UnixMilli()}
	g := s.logExceptionGrouper()
	if g == nil {
		o.State, o.Reason = logExcUnsupported, "backend desteklemiyor"
		return o
	}
	res, err := g.LogExceptionGroups(ctx, logstore.LogExceptionQuery{
		Service: sc.Service, Services: sc.Services, Team: sc.Team, TeamValues: sc.TeamValues, Env: sc.Env, From: sc.From, To: sc.To, MaxWindow: sc.MaxWindow,
	})
	switch {
	case err != nil:
		o.State, o.Reason = classifyLogExcErr(ctx, err)
	case res == nil:
		o.State, o.Reason = logExcFailed, "boş cevap"
	default:
		o.State, o.Res = logExcOK, res
	}
	return o
}

// logExcGroupJSON / logExcResponse — uç sözleşmesi (zamanlar ms).
type logExcGroupJSON struct {
	Class        string   `json:"class"`
	Message      string   `json:"message"`
	Count        int64    `json:"count"`
	Coded        int64    `json:"coded"`
	Kind         string   `json:"kind"`
	Services     []string `json:"services"`
	ServiceCount int64    `json:"serviceCount"`
	FirstSeen    int64    `json:"firstSeen"`
	LastSeen     int64    `json:"lastSeen"`
	Sample       string   `json:"sample,omitempty"`
}

type logExcWindowJSON struct {
	From    int64 `json:"from"`
	To      int64 `json:"to"`
	Seconds int64 `json:"seconds"`
}

type logExcResponse struct {
	Groups       []logExcGroupJSON `json:"groups"`
	Total        int64             `json:"total"`
	Window       logExcWindowJSON  `json:"window"`
	Backend      string            `json:"backend"`
	Partial      bool              `json:"partial"`
	Timeout      bool              `json:"timeout"`
	Unsupported  bool              `json:"unsupported"`
	Reason       string            `json:"reason,omitempty"`
	Masked       bool              `json:"masked"`
	EnvUnapplied bool              `json:"envUnapplied,omitempty"`
}

// logExcResponseOf — SAF: okuma sonucu → uç cevabı.
func logExcResponseOf(o logExcOutcome, backend string) logExcResponse {
	out := logExcResponse{
		Groups:  []logExcGroupJSON{},
		Window:  logExcWindowJSON{From: o.FromMs, To: o.ToMs, Seconds: (o.ToMs - o.FromMs) / 1000},
		Backend: backend, Timeout: o.State == logExcTimedOut, Unsupported: o.State == logExcUnsupported,
		Reason: o.Reason,
	}
	if o.Res == nil {
		return out
	}
	r := o.Res
	if r.Backend != "" {
		out.Backend = r.Backend
	}
	out.Total, out.Partial, out.Masked, out.EnvUnapplied = r.Total, r.Partial, r.Masked, r.EnvUnapplied
	for _, g := range r.Groups {
		svcs := g.Services
		if svcs == nil {
			svcs = []string{}
		}
		out.Groups = append(out.Groups, logExcGroupJSON{
			Class: g.Class, Message: g.Message, Count: g.Count, Coded: g.Coded, Kind: g.Kind,
			Services: svcs, ServiceCount: g.ServiceCount,
			FirstSeen: g.FirstSeenNs / int64(time.Millisecond), LastSeen: g.LastSeenNs / int64(time.Millisecond),
			Sample: g.Sample,
		})
	}
	return out
}

// errLogExcFailed — beklenmeyen okuma hatası (serveCached önbelleğe yazmaz).
var errLogExcFailed = errors.New("log exception groups okunamadı")

func (s *Server) getLogExceptionGroups(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	service := strings.TrimSpace(q.Get("service"))
	team := strings.TrimSpace(q.Get("team"))
	if service == "" && team == "" {
		writeJSONError(w, http.StatusBadRequest, "service ya da team parametresi zorunlu (kapsamsız filo taraması yok)")
		return
	}
	from, to := logExcWindow(r, time.Now())
	sc := logExcScope{Service: service, Team: team, Env: strings.TrimSpace(q.Get("env")), From: from, To: to}
	if team != "" {
		sc.TeamValues = s.resolveTeamLogValues(r.Context(), team)
	}
	key := logExcKey("api:logexc:v1:", s.teamLogsCfgDigest(), sc)
	backend := s.logsBackendName()
	s.serveCached(w, r, key, logExcTTL, func(ctx context.Context) (any, error) {
		o := s.readLogExceptions(ctx, sc)
		if o.State == logExcFailed {
			return nil, errors.Join(errLogExcFailed, errors.New(o.Reason))
		}
		return logExcResponseOf(o, backend), nil
	})
}
