package api

// hosts_problems.go — /hosts "Dikkat" sütununun açık Problem'leri (Host'lar
// planı dilim 4, operatör onayı 2026-12-25).
//
//	GET /api/hosts/problems
//
// Neden /api/problems?status=open değil: o uç her satırı runbook, takım,
// cluster, deploy, öncelik ve kök nedenle zenginleştirir (satır başına 1-2 KB).
// Liste yalnız "hangi servis / pod, hangi kural" ister ve filonun bütün açık
// problemlerini okur: burada tek CH okuması ve ince satır var. Tavan aşılırsa
// `truncated` döner, sayfa bunu yazar.
//
// Yalnız okur: Problem açmaz, bildirim göndermez. Rol kapısı yok (viewer görür).

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func init() { registerRoutesExtra("host-problems", (*Server).registerHostProblemRoutes) }

func (s *Server) registerHostProblemRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/hosts/problems", s.getHostProblems)
}

const (
	hostProblemsKey = "hosts-problems:v2" // girdi yok: bütün filonun açık problemleri
	hostProblemsTTL = 30 * time.Second
	hostProblemsCap = chstore.ProblemScanCeiling
)

// HostProblem — tek açık problem. Pod doluysa problem yalnız o pod'undur.
type HostProblem struct {
	ID       string `json:"id"`
	Service  string `json:"service"`
	Pod      string `json:"pod,omitempty"`
	Rule     string `json:"rule"`
	Severity string `json:"severity"`
	// Description — sayfadaki problem satırının ipucu (liste kullanmaz).
	Description string `json:"description,omitempty"`
}

// HostProblems — GET /api/hosts/problems.
type HostProblems struct {
	Items     []HostProblem `json:"items"`
	Truncated bool          `json:"truncated"`
}

func (s *Server) getHostProblems(w http.ResponseWriter, r *http.Request) {
	s.serveCached(w, r, hostProblemsKey, hostProblemsTTL, s.readHostProblems)
}

func (s *Server) readHostProblems(ctx context.Context) (any, error) {
	rows, err := s.store.ListProblems(ctx, chstore.ProblemFilter{
		Status: "open", SubjectKind: chstore.ProblemKindService, Limit: hostProblemsCap,
	})
	if err != nil {
		return nil, err
	}
	return foldHostProblems(rows, hostProblemsCap), nil
}

// hostProblemsCached — aynı yuva, HTTP'siz (hosts_list.go).
func (s *Server) hostProblemsCached(ctx context.Context) (*HostProblems, error) {
	body, _, err := s.cachedJSON(ctx, hostProblemsKey, hostProblemsTTL, false, s.readHostProblems)
	if err != nil {
		return nil, err
	}
	out := &HostProblems{}
	if err := json.Unmarshal(body, out); err != nil {
		return nil, fmt.Errorf("host problems: %w", err)
	}
	return out, nil
}

// foldHostProblems — SAF: ince satır, sıra korunur.
func foldHostProblems(rows []chstore.Problem, limit int) *HostProblems {
	out := &HostProblems{Items: []HostProblem{}, Truncated: len(rows) >= limit}
	for _, p := range rows {
		h := HostProblem{ID: p.ID, Service: p.Service, Pod: problemPod(p), Rule: p.RuleName, Severity: p.Severity, Description: p.Description}
		if h.Service == "" && h.Pod == "" {
			continue
		}
		if h.Rule == "" {
			h.Rule = p.RuleID
		}
		out.Items = append(out.Items, h)
	}
	return out
}
