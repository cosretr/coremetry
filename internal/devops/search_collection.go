package devops

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// search_collection.go — 2026-12-29, operatör: "gerekirse tfs global arasın
// sorulan metni". Servisin deposunda isabet yoksa (ya da depo bulunamadıysa)
// aynı metin süzgeçsiz, bütün koleksiyonda aranır. Her isabet kendi proje ve
// depo adını taşır: başka depodaki satır servisin kodu gibi gösterilemez.

// CollectionCodeHit — koleksiyon aramasının isabeti.
type CollectionCodeHit struct {
	Project string `json:"project"`
	Repo    string `json:"repo"`
	ServiceCodeHit
}

// SearchCollection — süzgeçsiz Code Search, en çok top isabet (tek istek).
func (s *Service) SearchCollection(ctx context.Context, text string, top int) ([]CollectionCodeHit, error) {
	if strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("arama metni gerekli")
	}
	raw, err := s.codeSearchRaw(ctx, searchCodeBody{SearchText: strings.TrimSpace(text), Top: top})
	if err != nil {
		return nil, err
	}
	return parseCollectionHits(raw, top)
}

// parseCollectionHits — SAF: yanıt → isabetler. Dal başına yinelenen aynı dosya
// tek satır; TFVC ve adsız depo elenir.
func parseCollectionHits(raw []byte, top int) ([]CollectionCodeHit, error) {
	var res searchCodeResponse
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, fmt.Errorf("kod arama yanıtı çözümlenemedi: %w", err)
	}
	seen := map[[3]string]bool{}
	out := []CollectionCodeHit{}
	for _, r := range res.Results {
		k := [3]string{r.Project.Name, r.Repository.Name, r.Path}
		if r.Repository.Name == "" || strings.EqualFold(r.Repository.Type, "tfvc") || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, CollectionCodeHit{Project: r.Project.Name, Repo: r.Repository.Name, ServiceCodeHit: r.hit()})
		if len(out) == top {
			break
		}
	}
	return out, nil
}
