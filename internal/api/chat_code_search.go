package api

// chat_code_search.go — v0.10.1208: search_code okuyucusu. Depo YALNIZ
// servisten (read_source_code ile aynı karar: service_metadata pini fail-
// closed, yoksa adlandırma kuralı — devops.ResolveRepo). Code Search kapalı
// ya da DevOps yoksa araç sohbete hiç sunulmaz (codeSearcherOrNil).

import (
	"context"
	"strings"

	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/devops"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// chatCodeResolvePromptTR — SAF: iş kodu / kod arama eki; resolve_business_code
// sunulmuyorsa "" (rol süzgeci), search_code satırları yalnız o sunuluyorsa.
func chatCodeResolvePromptTR(tools []mcp.Tool) string {
	if !hasTool(tools, "resolve_business_code") {
		return ""
	}
	return copilot.CodeResolveChatAddendum(hasTool(tools, mcptools.SearchCodeToolName)) + "\n\n"
}

func (s *Server) codeSearcherOrNil() mcptools.CodeSearcher {
	if s.devops == nil || !s.devops.CodeSearchEnabled() {
		return nil
	}
	return s.searchServiceCode
}

func (s *Server) searchServiceCode(ctx context.Context, service, query string, limit int) (mcptools.CodeSearchResult, error) {
	out, err := s.searchServiceRepo(ctx, service, query, limit)
	if err != nil || (out.Outcome != "no_repo" && out.Outcome != "no_hits") {
		return out, err
	}
	// 2026-12-29 (operatör: "gerekirse tfs global arasın sorulan metni") —
	// ikinci arama da kullanıcının git çağrı sınırından düşer.
	if ok, retry := s.sourceRateAllow(ctx, sourceRateSearch); !ok {
		out.Hint += " · bütün depolarda aranmadı: " + sourceRateReason(sourceRateSearch, retry)
		return out, nil
	}
	hits, gerr := s.devops.SearchCollection(ctx, query, limit)
	switch {
	case gerr != nil:
		out.Hint += " · bütün depolarda arama başarısız: " + gerr.Error()
	case len(hits) == 0:
		out.Hint += " · bütün depolarda arandı, eşleşme yok"
	default:
		out.Elsewhere = hits
		out.Hint += " · bütün depolarda arandı: elsewhere listesindeki isabetler BAŞKA depolardan olabilir, depo adıyla alıntıla"
	}
	return out, nil
}

// searchServiceRepo — yalnız servisin deposunda arama.
func (s *Server) searchServiceRepo(ctx context.Context, service, query string, limit int) (mcptools.CodeSearchResult, error) {
	out := mcptools.CodeSearchResult{Hits: []devops.ServiceCodeHit{}}
	pin := ""
	if s.store != nil {
		md, err := s.store.GetServiceMetadataStrict(ctx, service)
		mdRepo := ""
		if md != nil {
			mdRepo = md.Repository
		}
		p, abort := pinReadDecision(mdRepo, md != nil, err)
		if abort != "" {
			out.Outcome, out.Hint = "error", abort
			return out, nil
		}
		pin = p
	}
	res := devops.ResolveRepo(service, pin, s.devops.ResolveConfig())
	if t := codeTargetFor(ctx, service); t != nil { // v0.10.2542 — kod turunun sunucu-çözümlü hedefi
		res = codeTargetResolution(t, res)
	}
	if t := refTargetFor(ctx, service); t != nil { // 2026-12-19 — açılmış referans depo
		res = refResolution(t)
	}
	out.Repo, out.RepoSource = res.Repo, res.Source
	if res.Repo == "" {
		out.Outcome, out.Hint = "no_repo", strings.TrimSpace("servisin deposu çözülemedi: "+res.Reason)
		return out, nil
	}
	// v0.10.1563 — kullanıcı başına git çağrı sınırı (chat_source_rate.go).
	if ok, retry := s.sourceRateAllow(ctx, sourceRateSearch); !ok {
		out.Outcome, out.Hint = "rate_limited", sourceRateReason(sourceRateSearch, retry)
		return out, nil
	}
	// v0.10.2684 — proje ve depo adı read_source_code ile aynı kuralla çözülür
	// (ortam eki, yazım farkı; v0.10.1885 proje süzgeci kuralı içeride).
	found, err := s.devops.SearchRepo(ctx, res.Project, res.Repo, query, limit)
	out.Repo = found.Repo
	switch {
	case len(found.Near) > 0:
		out.Outcome = "no_repo"
		out.Hint = "sunucuda " + found.Repo + " adlı depo yok; en yakın adlar: " + strings.Join(found.Near, ", ") + ". Kesin depo servis kataloğundaki Repository alanından gelir"
	case err != nil:
		out.Outcome, out.Hint = "error", err.Error()
	case found.Unresolved != "":
		out.Outcome = "no_repo"
		out.Hint = "depo doğrulanamadı, bu sonuç 'kodda yok' demek değildir: " + found.Unresolved
	case len(found.Hits) == 0:
		out.Outcome, out.Hint = "no_hits", "depoda eşleşme yok — daha kısa ya da tam bir tanımlayıcıyla dene"
	default:
		out.Hits = found.Hits
		out.Outcome, out.Hint = "ok", "kodu okumak için read_source_code(service, file, line)"
	}
	if found.Note != "" {
		out.Hint = found.Note + " · " + out.Hint
	}
	return out, nil
}
