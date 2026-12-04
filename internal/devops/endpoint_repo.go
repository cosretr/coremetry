package devops

// endpoint_repo.go — v0.10.2542 (operatör isteği ve onayı 2026-12-04: "gerekirse
// servis ismi yerine REST endpoint method adresinden de bulsun; birden fazla
// repo çıkarsa da kullanıcıya hangi repoya bakması gerektiğini sorabilir").
//
// İki dar yardımcı, ikisi de MEVCUT ağ yollarını kullanır (yeni uç yok):
//
//  1. EndpointRepoCandidates — telemetri endpoint'i bulamadığında, kullanıcının
//     sorusundaki yolun metni organizasyon kod aramasıyla (searchWithRecency:
//     SearchCode + güncellik damgası) aranır; isabetler (proje, depo) çiftine
//     katlanır. Projesiz (TFVC) isabet elenir: item URL'i projesiz kurulamaz.
//     Sıra: isabet sayısı azalan, sonra son commit yeni önce, sonra ad.
//  2. ProjectChoices — v0.10.2538'in "aynı adlı depo birden çok projede"
//     çıkmazı: pickProject boşsa koleksiyon listesinden depoyu taşıyan
//     projeler. Tek proje / Ayarlar'da proje / çözülen öneri → nil (sorulacak
//     bir şey yok). Seçimi ÇAĞIRAN konuşmada tutar; katalog pini YAZILMAZ.

import (
	"context"
	"sort"
	"strings"
	"time"
)

// RepoCandidate — kod aramasından çıkan aday depo.
type RepoCandidate struct {
	Project    string
	Repo       string
	Hits       int
	LastCommit time.Time
}

// EndpointRepoCandidates — query metnini organizasyonda arar; aday depolar.
// Kod araması kapalıysa (nil, nil).
func (s *Service) EndpointRepoCandidates(ctx context.Context, query string) ([]RepoCandidate, error) {
	if !s.CodeSearchEnabled() || strings.TrimSpace(query) == "" {
		return nil, nil
	}
	cfg := s.CurrentSettings()
	ctx, cancel := context.WithTimeout(ctx, s.fetchDeadline())
	defer cancel()
	hits, err := s.searchWithRecency(s.clientFor(cfg.InsecureSkipVerify), cfg)(ctx, query)
	if err != nil {
		return nil, err
	}
	return FoldRepoCandidates(hits), nil
}

// FoldRepoCandidates — SAF: isabetler → (proje, depo) adayları.
func FoldRepoCandidates(hits []CodeSearchHit) []RepoCandidate {
	idx := map[string]int{}
	var out []RepoCandidate
	for _, h := range hits {
		p, r := strings.TrimSpace(h.Project), strings.TrimSpace(h.Repository)
		if p == "" || r == "" || isTFVCPath(h.Path) {
			continue
		}
		k := RecencyKey(p, r)
		i, ok := idx[k]
		if !ok {
			idx[k] = len(out)
			out = append(out, RepoCandidate{Project: p, Repo: r})
			i = len(out) - 1
		}
		out[i].Hits++
		if h.LastCommit.After(out[i].LastCommit) {
			out[i].LastCommit = h.LastCommit
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Hits != b.Hits {
			return a.Hits > b.Hits
		}
		if !a.LastCommit.Equal(b.LastCommit) {
			return a.LastCommit.After(b.LastCommit)
		}
		return RecencyKey(a.Project, a.Repo) < RecencyKey(b.Project, b.Repo)
	})
	return out
}

// ProjectChoices — depo birden çok projede bulunuyorsa projeler (sıralı);
// sorulacak bir şey yoksa nil. Ağ: yalnız pickProject çıkmazında koleksiyon
// listesi (10 dk cache).
func (s *Service) ProjectChoices(ctx context.Context, repo string, hint ProjectHint) []string {
	if s == nil || !s.Configured() || strings.TrimSpace(repo) == "" {
		return nil
	}
	cfg := s.CurrentSettings()
	if _, _, dead := pickProject(cfg, hint); dead == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, s.fetchDeadline())
	defer cancel()
	e, err := s.collectionRepos(ctx, s.clientFor(cfg.InsecureSkipVerify), cfg)
	if err != nil {
		return nil
	}
	projects, _ := projectsForRepo(repo, e.repos)
	if len(projects) < 2 {
		return nil
	}
	return projects
}
