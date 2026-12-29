package devops

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
)

// project_lookup.go — proje adının DÖRDÜNCÜ kaynağı: koleksiyonun depo
// listesi (v0.10.2538, operatör-raporlu).
//
// Sorun: proje adı üç kaynaktan çözülüyordu (Ayarlar'daki Project, katalog
// pininin proje bileşeni, servis önekinden türetim). Bir koleksiyonda
// servisler birden çok DevOps projesine dağılmışsa (ör. bir ekibin bütün
// depoları ayrı bir projede) ve servis adı o projeyi anlatan bir önek
// taşımıyorsa üçü birden ıskalıyor, depo adı doğru türetildiği hâlde zincir
// "proje adı çözülemedi" duvarında duruyordu. Tek çare servis başına elle pin
// ya da Ayarlar'a tek bir Project yazmaktı; ikincisi öbür projelerdeki
// servisleri bozar.
//
// Çözüm: çıkmazda (mutlu yolda ASLA) koleksiyon kapsamlı depo listesi BİR kez
// çekilir ({koleksiyon}/_apis/git/repositories, proje segmenti yok: her
// projenin deposu, sahibi olan projenin adıyla döner), 10 dk cache'lenir ve
// türetilmiş depo adı MatchRepoName basamaklarıyla aranır. Depo TEK projede
// bulunursa proje odur. Birden çok projede aynı adlı depo varsa seçim
// yapılmaz: yanlış projenin deposundan kod göstermek, hiç göstermemekten
// pahalıdır; cümle projeleri sayar ve pini proje bileşeniyle yazdırır.
//
// Sıra: Ayarlar > pin bileşeni > önek türetimi > koleksiyon listesi. Liste
// yalnız öbür üçü boşken okunur, yani bugün çalışan hiçbir kurulumda davranış
// değişmez.

// ProjectSourceCollection — proje, koleksiyonun depo listesinden bulundu.
const ProjectSourceCollection = "collection"

const (
	// collectionRepoBodyCap — koleksiyon kapsamlı liste yanıtı okuma tavanı.
	// Proje kapsamlı listeden (repoListBodyCap) büyük: depo başına ~1 KB
	// metadata ile 32 MB on binlerce depoyu karşılar.
	collectionRepoBodyCap = 32 << 20
	// collectionRepoMax — bellekte tutulan (depo, proje) çifti tavanı.
	collectionRepoMax = 30000
	// collectionProjectsShown — belirsizlik cümlesinde sayılan proje tavanı.
	collectionProjectsShown = 4
)

// collectionRepo — koleksiyon listesinin bir satırı.
type collectionRepo struct {
	Name    string
	Project string
}

// collectionRepoEntry — cache girdisi (repoListTTL ile aynı ömür).
type collectionRepoEntry struct {
	repos     []collectionRepo
	truncated bool
	at        time.Time
}

func (c *codeCache) getCollectionRepos(key string) (collectionRepoEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.collection[key]
	if !ok || time.Since(e.at) > repoListTTL {
		return collectionRepoEntry{}, false
	}
	return e, true
}

func (c *codeCache) putCollectionRepos(key string, e collectionRepoEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// Tek kurulum tek koleksiyon görür; ayar değişince eski girdi atılır.
	c.collection = map[string]collectionRepoEntry{key: e}
}

// collectionRepos — {koleksiyon}/_apis/git/repositories, 10 dk cache.
//
// Proje kapsamlı repoNames ile aynı istemci, aynı ctx, aynı API sürümü
// adayları. Boş liste de cache'lenir (her frame denemesinde yeniden
// sorulmasın); hata cache'lenmez.
func (s *Service) collectionRepos(ctx context.Context, cli *http.Client, cfg Settings) (collectionRepoEntry, error) {
	key := cfg.BaseURL + "|" + cfg.Collection
	if e, ok := s.code.getCollectionRepos(key); ok {
		return e, nil
	}
	scope := cfg
	scope.Project = "" // koleksiyon kökü: proje segmenti yok
	var firstErr error
	for _, ver := range s.apiVersionCandidates(cfg) {
		body, err := doGetCapped(ctx, cli, reposURL(scope)+"?api-version="+ver, cfg, collectionRepoBodyCap)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		var lr struct {
			Value []struct {
				Name    string `json:"name"`
				Project struct {
					Name string `json:"name"`
				} `json:"project"`
			} `json:"value"`
		}
		if err := json.Unmarshal(body, &lr); err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("koleksiyon depo listesi çözümlenemedi")
			}
			continue
		}
		e := collectionRepoEntry{repos: make([]collectionRepo, 0, len(lr.Value)), at: time.Now()}
		for _, r := range lr.Value {
			name, project := strings.TrimSpace(r.Name), strings.TrimSpace(r.Project.Name)
			if name == "" || project == "" {
				continue
			}
			if len(e.repos) >= collectionRepoMax {
				e.truncated = true
				break
			}
			e.repos = append(e.repos, collectionRepo{Name: name, Project: project})
		}
		s.code.putCollectionRepos(key, e)
		return e, nil
	}
	if firstErr == nil {
		firstErr = fmt.Errorf("koleksiyon depo listesi okunamadı")
	}
	return collectionRepoEntry{}, firstErr
}

// projectsForRepo — depo adını taşıyan projeler (sıralı, tekil). SAF;
// tablo-testli.
//
// Basamaklar MatchRepoName'inkiyle aynı ve ilk DOLU basamak kazanır: bir
// projede adı birebir tutan depo varken, başka projedeki ayraç-farklı bir
// adaşı aday saymak belirsizlik UYDURMAK olurdu.
func projectsForRepo(repo string, repos []collectionRepo) (projects []string, rung string) {
	want := strings.TrimSpace(repo)
	if want == "" || len(repos) == 0 {
		return nil, ""
	}
	wLower, wNorm := strings.ToLower(want), normalizeRepoName(want)
	byRung := map[string]map[string]bool{}
	add := func(rung, project string) {
		if byRung[rung] == nil {
			byRung[rung] = map[string]bool{}
		}
		byRung[rung][project] = true
	}
	for _, r := range repos {
		switch {
		case r.Name == want:
			add(RepoRungExact, r.Project)
		case strings.ToLower(r.Name) == wLower:
			add(RepoRungFold, r.Project)
		case wNorm != "" && normalizeRepoName(r.Name) == wNorm:
			add(RepoRungLoose, r.Project)
		}
	}
	for _, rg := range []string{RepoRungExact, RepoRungFold, RepoRungLoose} {
		if len(byRung[rg]) == 0 {
			continue
		}
		for p := range byRung[rg] {
			projects = append(projects, p)
		}
		sort.Strings(projects)
		return projects, rg
	}
	return nil, ""
}

// stripProjectPrefix — SAF: "shop-orders-api" + proje "SHOP" → "orders-api".
// Önek projenin adı değilse ya da geriye ad kalmıyorsa "".
func stripProjectPrefix(name, project string) string {
	project = strings.TrimSpace(project)
	n := len(project)
	if n == 0 || len(name) <= n+1 || !strings.EqualFold(name[:n], project) || !strings.ContainsRune("-_.", rune(name[n])) {
		return ""
	}
	return name[n+1:]
}

// projectsByNamePrefix — SAF (2026-12-29, operatör: "Neden service ismi prod
// diye aradı"): servis adı "<proje>-<depo>-<ortam>", sunucudaki depo adı yalnız
// "<depo>". Öneki ayara yazdırmadan bulur ama tahmin etmez: önek, o adı taşıyan
// deponun KENDİ projesinin adı olmalı. Tam ad önce, ortam eki soyulmuş ad sonra.
func projectsByNamePrefix(repo string, repos []collectionRepo) []string {
	repo = strings.TrimSpace(repo)
	for _, name := range []string{repo, stripDeploySuffix(repo)} {
		seen := map[string]bool{}
		var out []string
		for _, r := range repos {
			rest := stripProjectPrefix(name, r.Project)
			if rest == "" || seen[r.Project] || MatchRepoName(rest, []string{r.Name}).Name == "" {
				continue
			}
			seen[r.Project] = true
			out = append(out, r.Project)
		}
		if len(out) > 0 {
			sort.Strings(out)
			return out
		}
	}
	return nil
}

// collectionLookupNote — koleksiyon araması sonuç vermediğinde çıkmaz
// cümlesine eklenen parça. SAF; tablo-testli.
func collectionLookupNote(repo string, projects []string, truncated bool, err error) string {
	switch {
	case err != nil:
		return "koleksiyon depo listesi okunamadı (" + firstLine(err.Error()) + ")"
	case len(projects) > 1:
		shown := projects
		more := ""
		if len(shown) > collectionProjectsShown {
			more = fmt.Sprintf(" ve %d proje daha", len(shown)-collectionProjectsShown)
			shown = shown[:collectionProjectsShown]
		}
		return "koleksiyonda '" + repo + "' adlı depo birden çok projede var (" +
			strings.Join(shown, ", ") + more + "); hangisi olduğu seçilmedi, katalog pinini proje bileşeniyle yazın"
	case truncated:
		return "koleksiyon depo listesinin okunan bölümünde '" + repo + "' adlı depo yok (liste tavanda kesildi)"
	}
	return "koleksiyonun depo listesinde '" + repo + "' adlı depo yok"
}

// resolveProject — yürürlükteki proje + kaynağı; çıkmazda gerekçe.
//
// pickProject'in (Ayarlar > pin bileşeni > önek) ağ erişimli üst katmanı:
// üçü de boşsa ve depo adı biliniyorsa koleksiyonun depo listesine bakar.
// Liste TEK proje gösterirse proje odur (kaynak ProjectSourceCollection);
// aksi hâlde pickProject'in çıkmaz cümlesi, aramanın neden sonuç vermediğiyle
// birlikte döner. Mutlu yolda ağ isteği YOK.
func (s *Service) resolveProject(ctx context.Context, cli *http.Client, cfg Settings, hint ProjectHint, repo string) (project, source, deadEnd string) {
	project, source, deadEnd = pickProject(cfg, hint)
	if deadEnd == "" || s == nil || strings.TrimSpace(repo) == "" {
		return project, source, deadEnd
	}
	e, err := s.collectionRepos(ctx, cli, cfg)
	if err != nil {
		return "", "", deadEnd + ", " + collectionLookupNote(repo, nil, false, err)
	}
	projects, _ := projectsForRepo(repo, e.repos)
	if len(projects) == 0 { // v0.10.2682 — ortam eki soyulmuş ad (zincir depoyu aynı kuralla düzeltir)
		if base := stripDeploySuffix(repo); base != repo {
			projects, _ = projectsForRepo(base, e.repos)
		}
	}
	if len(projects) == 0 {
		projects = projectsByNamePrefix(repo, e.repos)
	}
	if len(projects) == 1 {
		return projects[0], ProjectSourceCollection, ""
	}
	return "", "", deadEnd + ", " + collectionLookupNote(repo, projects, e.truncated, nil)
}
