package devops

// search_service_code.go — v0.10.1208: CoSRE search_code aracı. Servisin
// deposu (ResolveRepo — adlandırma kuralı / service_metadata) içinde Code
// Search; dosya + (sunucu verirse) satır + kısa parça. Ardından
// read_source_code o dosyayı okur. Settings.CodeSearch kapalıysa çağrılmaz.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// ServiceCodeHit — depo-içi bir arama isabeti.
type ServiceCodeHit struct {
	Path    string `json:"file"`
	Branch  string `json:"branch,omitempty"`
	Line    int    `json:"line,omitempty"`
	Snippet string `json:"snippet,omitempty"`
	// Lines — birden çok satır eşleştiyse hepsi; sunucu satır vermediğinde dosyadan (FillHitLines).
	Lines []CodeHitLine `json:"lines,omitempty"`
}

// CodeSearchEnabled — ayar + yapılandırma birlikte.
func (s *Service) CodeSearchEnabled() bool {
	return s != nil && s.Configured() && s.CurrentSettings().CodeSearch
}

// serviceSearchWideTop — proje bilinmiyorken (süzgeçsiz arama) istenen isabet
// sayısı: sonuçlar koleksiyon genelinden gelir, depo elemesi yanıtta yapılır.
const serviceSearchWideTop = 200

// serviceSearchFilters — SAF: depo-içi aramanın `filters` gövdesi.
//
// v0.10.1885 (operatör-raporlu): Azure DevOps Code Search, "Repository"
// süzgecini YALNIZ "Project" süzgeciyle birlikte kabul eder; tek başına
// gönderilince HTTP 400 "Filter [Repository] is found but filter [Project] is
// not." döner ve Endpoint / operasyon kod kartı "rota araması başarısız" ile
// düşerdi. Proje biliniyorsa ikisi birlikte; bilinmiyorsa süzgeç HİÇ
// gönderilmez (arama koleksiyon geneli, depo elemesi parseServiceCodeHits'te).
func serviceSearchFilters(project, repo string) map[string]any {
	if strings.TrimSpace(project) == "" {
		return nil
	}
	return map[string]any{"Project": []string{strings.TrimSpace(project)}, "Repository": []string{repo}}
}

// serviceSearchTop — SAF: süzgeçsiz aramada depo elemesine malzeme kalsın.
func serviceSearchTop(project string, top int) int {
	if strings.TrimSpace(project) == "" && top < serviceSearchWideTop {
		return serviceSearchWideTop
	}
	return top
}

// RepoSearch — SearchRepo sonucu.
type RepoSearch struct {
	Repo string // aranan depo; sunucudan düzeltildiyse kanonik ad
	// Project — deponun çözülen projesi ("" = çözülemedi).
	Project string
	Hits    []ServiceCodeHit
	Note    string // düzeltme izi ("" = düzeltme yok)
	// Near — depo sunucuda YOK; en yakın adlar. Boşsa: depo var ya da
	// listeden doğrulanamadı (liste okunamadı, proje çözülemedi).
	Near []string
	// Unresolved — proje/depo doğrulanamadı ve isabet yok: neden. Boş sonuç
	// "kodda yok" anlamına GELMEZ (2026-12-29, operatör-raporlu).
	Unresolved string
}

// SearchRepo — v0.10.2684: SearchServiceCode + read_source_code ile AYNI proje
// ve depo adı çözümü. Önce sohbetin search_code'u türetilen adla arıyor, ad
// sunucuda başka yazılmışsa ya da ortam eki taşıyorsa "eşleşme yok" diyordu;
// read_source_code aynı servisin deposunu buluyordu.
//
// Ad düzeltmesi YALNIZ isabet gelmeyince (ya da arama hatasında) koşar: mutlu
// yolda depo listesi okunmaz. En çok 2 arama. Proje çözülemezse arama eskisi
// gibi süzgeçsizdir ve ad düzeltilmez.
func (s *Service) SearchRepo(ctx context.Context, hint ProjectHint, repo, text string, top int) (RepoSearch, error) {
	out := RepoSearch{Repo: strings.TrimSpace(repo)}
	if !s.CodeSearchEnabled() {
		_, err := s.SearchServiceCode(ctx, "", out.Repo, text, top)
		return out, err
	}
	cfg := s.CurrentSettings()
	cli := s.clientFor(cfg.InsecureSkipVerify)
	var dead string
	cfg.Project, _, dead = s.resolveProject(ctx, cli, cfg, hint, out.Repo)
	out.Project = cfg.Project
	hits, err := s.SearchServiceCode(ctx, cfg.Project, out.Repo, text, top)
	out.Hits = hits
	if len(hits) == 0 && err == nil && cfg.Project == "" {
		out.Unresolved = dead
	}
	if len(hits) > 0 || cfg.Project == "" || ctx.Err() != nil {
		return out, err
	}
	canon, near := s.recoverRepoName(ctx, cli, cfg, out.Repo, err)
	if canon == "" {
		out.Near = near
		return out, err
	}
	out.Note = "depo adı sunucudan düzeltildi: " + out.Repo + " → " + canon
	out.Repo = canon
	out.Hits, err = s.SearchServiceCode(ctx, cfg.Project, canon, text, top)
	return out, err
}

// SearchServiceCode — depo içinde Code Search, ≤top isabet. project: deponun
// DevOps projesi (çağıranın çözdüğü — pickProject); boşsa süzgeçsiz aranır.
func (s *Service) SearchServiceCode(ctx context.Context, project, repo, text string, top int) ([]ServiceCodeHit, error) {
	text, repo = strings.TrimSpace(text), strings.TrimSpace(repo)
	if text == "" || repo == "" {
		return nil, fmt.Errorf("arama metni ve depo gerekli")
	}
	if !s.CodeSearchEnabled() {
		return nil, fmt.Errorf("kod arama kapalı (Ayarlar → Kod entegrasyonu → Code Search)")
	}
	raw, err := s.codeSearchRaw(ctx, searchCodeBody{SearchText: text, Top: serviceSearchTop(project, top), Filters: serviceSearchFilters(project, repo)})
	if err != nil {
		return nil, err
	}
	return parseServiceCodeHits(raw, repo, top)
}

// codeSearchRaw — Code Search isteği; gövdeyi okur, 3xx+ hata.
func (s *Service) codeSearchRaw(ctx context.Context, q searchCodeBody) ([]byte, error) {
	cfg := s.CurrentSettings()
	cli := s.clientFor(cfg.InsecureSkipVerify)
	body, err := json.Marshal(q)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, searchURL(cfg), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "coremetry-devops/1.0")
	if cfg.PAT != "" || cfg.Username != "" {
		req.SetBasicAuth(cfg.Username, cfg.PAT)
	}
	resp, err := cli.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, fileBodyCap))
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("kod arama http %d: %s", resp.StatusCode, firstLine(string(raw)))
	}
	return raw, nil
}

// parseServiceCodeHits — SAF: yanıt → isabetler; başka depo / TFVC elenir,
// parça tek satıra ve 200 karaktere kırpılır.
func parseServiceCodeHits(raw []byte, repo string, top int) ([]ServiceCodeHit, error) {
	var out searchCodeResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("kod arama yanıtı çözümlenemedi: %w", err)
	}
	hits := []ServiceCodeHit{}
	for _, r := range out.Results {
		if !strings.EqualFold(r.Repository.Name, repo) || strings.EqualFold(r.Repository.Type, "tfvc") {
			continue
		}
		hits = append(hits, r.hit())
		if len(hits) == top {
			break
		}
	}
	return hits, nil
}

// hit — SAF: satır → isabet; parça tek satıra ve 200 karaktere kırpılır.
func (r searchCodeRow) hit() ServiceCodeHit {
	h := ServiceCodeHit{Path: strings.TrimPrefix(r.Path, "/")}
	if len(r.Versions) > 0 {
		h.Branch = strings.TrimPrefix(r.Versions[0].BranchName, "refs/heads/")
	}
	for _, m := range r.Matches.Content {
		if m.Line > 0 {
			h.Line = m.Line
			sn := strings.TrimSpace(strings.ReplaceAll(m.CodeSnippet, "\n", " "))
			if len([]rune(sn)) > 200 {
				sn = string([]rune(sn)[:200]) + "…"
			}
			h.Snippet = sn
			break
		}
	}
	return h
}
