package devops

// referenced_repos.go — 2026-12-19 (operatör onayı, spec
// docs/specs/cosre-code-scope-2026-12-19.md): kullanıcı AÇIKÇA "ortak
// kütüphaneye / referans depoya da bak" dediğinde servisin derleme
// dosyalarının (pom.xml, build.gradle, package.json, go.mod) işaret ettiği
// depoların çözümü.
//
// Kural AÇIK ve test edilebilir; bulanık ad eşleştirmesi YOK:
//
//  1. Koordinat → aday depo adı (RefRepoName, SAF): Maven / Gradle
//     "group:artifact[:…]" → artifact; Go modül yolu → son parça (sondaki
//     /vN atlanır); npm "@scope/ad" → ad, düz ad → ad.
//  2. Aday, koleksiyonun depo listesinde AYNI ADLA (yalnız harf büyüklüğü
//     farkı tolere edilir — Azure DevOps depo adları harf duyarsız) bulunmalı.
//     Ayraç soyma / önek / sonek / benzerlik basamağı UYGULANMAZ
//     (MatchRepoName'in "loose" basamağı burada kullanılmaz).
//  3. Proje: temel deponun projesi biliniyorsa aday YALNIZ o projede aranır;
//     bilinmiyorsa koleksiyonda TEK projede bulunmalı (birden çok projede
//     aynı ad → seçilmez).
//  4. Temel deponun kendisi ve tekrarlar düşer; en çok RefReposMax depo.

import (
	"context"
	"regexp"
	"strings"
)

// RefReposMax — bir temel depo için açılan en çok referans depo.
const RefReposMax = 5

// ReferencedRepo — çözülen referans depo (Coord: onu işaret eden koordinat ya
// da kullanıcının yazdığı ad).
type ReferencedRepo struct {
	Repo    string `json:"repo"`
	Project string `json:"project"`
	Coord   string `json:"coord"`
}

// refRepoNameRe — aday depo adının biçimi (koordinat kapısından geçmiş ad).
var refRepoNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

var goMajorRe = regexp.MustCompile(`^v[0-9]+$`)

// RefRepoName — SAF: bağımlılık koordinatından aday depo adı; "" = aday yok.
func RefRepoName(coord string) string {
	c := strings.TrimSpace(coord)
	if c == "" {
		return ""
	}
	var name string
	switch {
	case strings.HasPrefix(c, "@"): // npm kapsamlı paket
		i := strings.Index(c, "/")
		if i < 0 {
			return ""
		}
		name = c[i+1:]
	case strings.Contains(c, ":"): // Maven / Gradle group:artifact[:…]
		parts := strings.Split(c, ":")
		if len(parts) < 2 {
			return ""
		}
		name = parts[1]
	case strings.Contains(c, "/"): // Go modül yolu
		segs := strings.Split(strings.Trim(c, "/"), "/")
		name = segs[len(segs)-1]
		if goMajorRe.MatchString(name) && len(segs) > 1 {
			name = segs[len(segs)-2]
		}
	default: // npm düz ad
		name = c
	}
	if !refRepoNameRe.MatchString(name) {
		return ""
	}
	return name
}

// RefCandidate — aday depo adı + onu doğuran koordinat.
type RefCandidate struct {
	Name, Coord string
}

// MatchReferencedRepos — SAF: adayları koleksiyon depo listesiyle (repos:
// ad + proje) eşler. project != "" → yalnız o projede; "" → koleksiyonda tek
// projede. exclude: temel depo (kendisi açılmaz). Sıra adayların sırası.
func MatchReferencedRepos(cands []RefCandidate, repos []RepoRef, project, exclude string) []ReferencedRepo {
	var out []ReferencedRepo
	seen := map[string]bool{}
	for _, c := range cands {
		if len(out) >= RefReposMax {
			break
		}
		name := strings.TrimSpace(c.Name)
		if name == "" || strings.EqualFold(name, exclude) || seen[strings.ToLower(name)] {
			continue
		}
		var hits []RepoRef
		for _, r := range repos {
			if !strings.EqualFold(r.Name, name) {
				continue
			}
			if project != "" && !strings.EqualFold(r.Project, project) {
				continue
			}
			hits = append(hits, r)
		}
		if len(hits) != 1 { // yok ya da birden çok projede → seçim yapılmaz
			continue
		}
		seen[strings.ToLower(name)] = true
		out = append(out, ReferencedRepo{Repo: hits[0].Name, Project: hits[0].Project, Coord: c.Coord})
	}
	return out
}

// RepoRef — koleksiyon depo listesinin dışa açık satırı.
type RepoRef struct {
	Name, Project string
}

// RefCandidatesFromOverview — SAF: özetin ayrıştırılmış bağımlılıklarından
// adaylar (dosya sırası, tekil).
func RefCandidatesFromOverview(o RepoOverview) []RefCandidate {
	var out []RefCandidate
	seen := map[string]bool{}
	for _, df := range o.DepFiles {
		for _, d := range df.Deps {
			n := RefRepoName(d.Name)
			if n == "" || seen[strings.ToLower(n)] {
				continue
			}
			seen[strings.ToLower(n)] = true
			out = append(out, RefCandidate{Name: n, Coord: d.Name})
		}
	}
	return out
}

// ReferencedRepos — adayları koleksiyonun depo listesiyle (10 dk cache'li,
// project_lookup.go) eşler. Liste okunamazsa boş + hata. truncated: liste
// collectionRepoMax'ta kesildi (bazı depolar görülmemiş olabilir).
func (s *Service) ReferencedRepos(ctx context.Context, cands []RefCandidate, project, exclude string) (refs []ReferencedRepo, truncated bool, err error) {
	if s == nil || !s.Configured() || len(cands) == 0 {
		return nil, false, nil
	}
	cfg := s.CurrentSettings()
	if project == "" {
		project = strings.TrimSpace(cfg.Project)
	}
	ctx, cancel := context.WithTimeout(ctx, s.fetchDeadline())
	defer cancel()
	e, err := s.collectionRepos(ctx, s.clientFor(cfg.InsecureSkipVerify), cfg)
	if err != nil {
		return nil, false, err
	}
	repos := make([]RepoRef, 0, len(e.repos))
	for _, r := range e.repos {
		repos = append(repos, RepoRef(r))
	}
	return MatchReferencedRepos(cands, repos, project, exclude), e.truncated, nil
}
