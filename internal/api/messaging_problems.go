package api

// messaging_problems.go — 2026-12-19 (Messaging tur 4, M5) — /messaging
// listesinde satır başına AÇIK problem kolonu; /api/databases/problems'in
// (database_problems.go) kuyruk ikizi.
//
//	GET /api/messaging/problems
//
// PARAMETRESİZ, aynı gerekçe: açık problem "şimdi"dir, pencereye bağlı değil;
// kuyruk öznesi env boyutu taşımaz. Statik anahtar, 15 sn önbellek.
//
// Özne modeli (ad eşleştirmesi yok): kuyruk öznesi Problem'e terfi etmiş
// anomali yoluyla iner (rule_id = PromotedAnomalyRulePrefix + olay kimliği):
//   - span tabanlı özne: Problem.Service zaten QueueSubjectID;
//   - Kafka lag öznesi: Problem.Service tüketici servis, kuyruk kimliği olayın
//     subject_id'sinde → QueueSubjectsOfAnomalyEvents ile tek sınırlı okuma.
//
// Kuyruk kimliği CLUSTER TAŞIMAZ (queue:<system>@<destination>): aynı
// system + destination'lı her satır aynı problemi gösterir; sayfa ipucunda
// bunu söyler, cluster tahmin edilmez.
//
// Okuma: bitmemiş (Problems sekmesiyle aynı tanım, pickExcludedStatuses) +
// terfi öneki, ikisi de SQL'de LIMIT'ten ÖNCE; "problem değil" imzaları
// sayılmaz (database_problems.go ile aynı açık kapı kuralı).

import (
	"context"
	"log"
	"net/http"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func init() { registerRoutesExtra("messaging-problems", (*Server).registerMessagingProblemRoutes) }

func (s *Server) registerMessagingProblemRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/messaging/problems", s.getMessagingProblems)
}

// msgProblemsCacheKey — girdisiz uç, tek anahtar. Yük şekli değişirse v2.
const msgProblemsCacheKey = "msg-problems:v1"

// msgProblemSummary — bir kuyruk öznesinin açık problem özeti.
type msgProblemSummary struct {
	Open        int    `json:"open"`
	TopSeverity string `json:"topSeverity"` // critical | warning | info
	// ProblemID — en ağır (eşitlikte en yeni başlayan) problem; tek problemde
	// hücre doğrudan ona bağlanır.
	ProblemID string `json:"problemId"`
	// SubjectOwned — öznenin bütün problemlerinde Problem.Service = özne
	// kimliği (span tabanlı). true iken Problems listesi özneyle süzülebilir
	// (?service=<özne>); false (lag: sahip tüketici servis) iken süzülemez.
	SubjectOwned bool `json:"subjectOwned"`
}

type msgProblemsResponse struct {
	// Subjects — QueueSubjectID → özet.
	Subjects  map[string]msgProblemSummary `json:"subjects"`
	Truncated bool                         `json:"truncated"`
	// Failed — "lag": gecikme olaylarının öznesi okunamadı, kuyruk satırındaki
	// açık Problem işareti eksik olabilir.
	Failed []string `json:"failed,omitempty"`
}

// queueSubjectOfProblem — SAF: problemin kuyruk öznesi ya da "". Service
// kuyruk kimliğiyse o; değilse terfi önekli rule_id'nin olay kimliği
// eventSubjects'te (olay → özne) aranır.
func queueSubjectOfProblem(p chstore.Problem, eventSubjects map[string]string) string {
	if _, _, ok := chstore.ParseQueueSubjectID(p.Service); ok {
		return p.Service
	}
	if id, ok := strings.CutPrefix(p.RuleID, chstore.PromotedAnomalyRulePrefix); ok {
		if sid := eventSubjects[id]; sid != "" {
			if _, _, ok := chstore.ParseQueueSubjectID(sid); ok {
				return sid
			}
		}
	}
	return ""
}

// lagEventIDs — SAF: Service'i kuyruk kimliği OLMAYAN terfi problemlerinin
// olay kimlikleri (sıralı, tekrarsız) — ikinci okumanın girdisi.
func lagEventIDs(probs []chstore.Problem) []string {
	seen := map[string]struct{}{}
	for _, p := range probs {
		if _, _, ok := chstore.ParseQueueSubjectID(p.Service); ok {
			continue
		}
		if id, ok := strings.CutPrefix(p.RuleID, chstore.PromotedAnomalyRulePrefix); ok && id != "" {
			seen[id] = struct{}{}
		}
	}
	out := make([]string, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// summarizeQueueProblems — SAF: özne başına açık sayı, en ağır önem, temsilci
// problem ve süzülebilirlik. truncated: okuma tavana dayandı.
func summarizeQueueProblems(probs []chstore.Problem, eventSubjects map[string]string, noise map[string]struct{}, limit int) (map[string]msgProblemSummary, bool) {
	out := map[string]msgProblemSummary{}
	bestStart := map[string]int64{}
	for _, p := range probs {
		sid := queueSubjectOfProblem(p, eventSubjects)
		if sid == "" {
			continue
		}
		if _, isNoise := noise[chstore.RuleProblemVerdictSignature(p.RuleID, p.Service)]; isNoise {
			continue
		}
		c, seen := out[sid]
		if !seen {
			c.SubjectOwned = true
		}
		c.Open++
		if p.Service != sid {
			c.SubjectOwned = false
		}
		sev := dbSeverity(p.Severity)
		r, top := dbSeverityRank(sev), dbSeverityRank(c.TopSeverity)
		if !seen || r > top || (r == top && p.StartedAt > bestStart[sid]) {
			c.TopSeverity, c.ProblemID, bestStart[sid] = sev, p.ID, p.StartedAt
		}
		out[sid] = c
	}
	return out, limit > 0 && len(probs) >= limit
}

// msgProblemsEventErrLogged — olay okuması düşerken log seli olmasın.
var msgProblemsEventErrLogged atomic.Bool

func (s *Server) getMessagingProblems(w http.ResponseWriter, r *http.Request) {
	s.serveCached(w, r, msgProblemsCacheKey, 15*time.Second, func(ctx context.Context) (any, error) {
		probs, err := s.store.ListProblems(ctx, chstore.ProblemFilter{
			NotStatuses:  pickExcludedStatuses("open"),
			RuleIDPrefix: chstore.PromotedAnomalyRulePrefix,
			Limit:        chstore.ProblemScanCeiling,
		})
		if err != nil {
			return nil, err
		}
		// Lag öznesi okunamazsa yalnız o biçim eksik kalır (span tabanlılar
		// Service'ten çözülür); hata ölümcül değil.
		events, err := s.store.QueueSubjectsOfAnomalyEvents(ctx, lagEventIDs(probs))
		if err != nil {
			if msgProblemsEventErrLogged.CompareAndSwap(false, true) {
				log.Printf("[messaging] kuyruk özneli anomali olayları okunamadı, lag problemleri işaretlenmiyor: %v", err)
			}
			events = nil
		} else {
			msgProblemsEventErrLogged.Store(false)
		}
		subjects, truncated := summarizeQueueProblems(probs, events, s.dbProblemNoiseSet(ctx), chstore.ProblemScanCeiling)
		resp := msgProblemsResponse{Subjects: subjects, Truncated: truncated}
		if err != nil {
			resp.Failed = []string{"lag"}
			return uncacheable(resp), nil
		}
		return resp, nil
	})
}
