package api

// exception_p1_preview.go — eski ve yeni P1 kuralının sayımı yan yana (kural ve
// hafıza: chstore/exception_p1_entry.go, uygulanması: exception_p1_gate.go).
//
//	GET /api/settings/exception-triage/p1-preview   admin
//
// Hangi kural açık olursa olsun iki sayı da görünür. Eski kuralın P1'i merdivenin
// kendisidir (exceptionPriorityAt, giriş kuralı uygulanmadan), ayrı bir formül değil.
// Exceptions ile HTTP hataları ayrı sayılır, çünkü Problems'ın varsayılan
// görünümü HTTP hatalarını göstermez. Oracle grupları dışarıda: kuralları ayrı.
//
// Maliyet: exception_groups'tan tek sınırlı okuma (en çok 3000 satır, 60 sn
// önbellek), yalnız ayar bölümü açılınca. Span okuması yok.

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
)

func init() { registerRoutesExtra("exception-p1-preview", (*Server).registerExceptionP1PreviewRoutes) }

func (s *Server) registerExceptionP1PreviewRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/settings/exception-triage/p1-preview",
		auth.RequireRole(auth.RoleAdmin, s.getExceptionP1Preview))
}

const exceptionP1PreviewCap = 3000 // ListExceptionGroups tavanı

// exceptionP1Counts — Now = eski kuralda P1; nedenler yeni kuralda P1 kalanlar;
// Chronic = kalmayanlar. Now = nedenlerin toplamı + Chronic.
type exceptionP1Counts struct {
	Now      int `json:"now"`
	New      int `json:"new"`
	Returned int `json:"returned"`
	Burst    int `json:"burst"`
	Surge    int `json:"surge"`
	Chronic  int `json:"chronic"`
}

type exceptionP1Preview struct {
	Exceptions exceptionP1Counts `json:"exceptions"`
	HTTPErrors exceptionP1Counts `json:"httpErrors"`
	// Active — yeni kural uygulanıyor (ayar açık ve kolonlar yerinde).
	Active bool `json:"active"`
	// Tracked — P1'e giriş hatırlanıyor (kolonlar yerinde).
	Tracked bool `json:"tracked"`
	// Capped — okuma tavana dayandı, sayılar "en az bu kadar".
	Capped           bool `json:"capped"`
	P1MinOccurrences int  `json:"p1MinOccurrences"`
	EntryDays        int  `json:"entryDays"`
	SurgeFactor      int  `json:"surgeFactor"`
	SurgeMinHour     int  `json:"surgeMinHour"`
}

// countExceptionP1 — SAF. Yeni P1 daima eski P1'in alt kümesidir: kural
// kimseyi yükseltmez.
func countExceptionP1(groups []chstore.ExceptionGroup, cfg chstore.ExceptionTriageConfig, now time.Time) (ex, http exceptionP1Counts) {
	for _, g := range groups {
		if chstore.IsOracleGroup(g.Fingerprint) {
			continue
		}
		if prio, _ := exceptionPriorityAt(g, cfg, now); prio != "P1" {
			continue
		}
		c := &ex
		if isHTTPErrorType(g.Type) {
			c = &http
		}
		c.Now++
		switch chstore.ExceptionP1EntryCause(g, cfg) {
		case chstore.ExP1New:
			c.New++
		case chstore.ExP1Returned:
			c.Returned++
		case chstore.ExP1Burst:
			c.Burst++
		case chstore.ExP1Surge:
			c.Surge++
		default:
			c.Chronic++
		}
	}
	return ex, http
}

func (s *Server) getExceptionP1Preview(w http.ResponseWriter, r *http.Request) {
	cfg := chstore.NormalizeExceptionTriage(currentExceptionTriage())
	tracked := s.store.ExceptionP1Tracked()
	// Sayıyı değiştiren her girdi anahtarda: eşik kaydedilince yeni sayım gelir.
	key := fmt.Sprintf("exc-p1-preview:v2:min=%d:burst=%d/%g:tracked=%t:old=%t",
		cfg.P1MinOccurrences, cfg.BurstMinTotal, cfg.BurstMinRate, tracked, cfg.P1OldRule)
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		groups, err := s.store.ListExceptionGroups(ctx, chstore.ExceptionGroupFilter{
			State: pickExceptionState("open"), Oracle: "exclude", Limit: exceptionP1PreviewCap,
			// P1 olabilmek için gereken en küçük toplam.
			MinOccurrences: uint64(min(cfg.P1MinOccurrences, cfg.BurstMinTotal)),
		})
		if err != nil {
			return nil, err
		}
		out := exceptionP1Preview{
			Active: exceptionP1RuleOn(cfg), Tracked: tracked, Capped: len(groups) >= exceptionP1PreviewCap,
			P1MinOccurrences: cfg.P1MinOccurrences, EntryDays: chstore.ExP1EntryDays,
			SurgeFactor: chstore.ExP1SurgeFactor, SurgeMinHour: chstore.ExP1SurgeMinHour,
		}
		out.Exceptions, out.HTTPErrors = countExceptionP1(groups, cfg, time.Now())
		return out, nil
	})
}
