package api

// code_origin.go — 2026-12-30: span ayrıntısındaki "Kod yeri" satırı.
//
//	GET  /api/devops/code-link      → {configured}: "Kodu aç" çizilsin mi (ağ yok)
//	POST /api/devops/code-link      → tek kod yerinin depodaki linki (yalnız tıklanınca)
//	POST /api/devops/stack-origin   → stack izinin ilk uygulama çerçevesi (ağ yok)
//
// NEDEN stack-frames ucu değil: o uç yalnız dosya + satır taşıyan JVM
// frame'lerini bağlar, bağlantı kurulu değilken künye de dönmez. OTel `code.*`
// öznitelikleri çoğu zaman satır taşımaz, .NET izi de orada ayrıştırılmaz.
// Zincir yine tek: devops.ResolveCodeOrigin aynı depo / dal / sürüm çözümünü
// çağırır; çerçeve seçimi stackparse'ta (önyüzde ikinci ayrıştırıcı yok).
//
// stack-frames ile AYNI duruş: rol kapısı yok (salt okuma, viewer görür), audit
// satırı yok (yazma yok), KOD GÖVDESİ DÖNMEZ. Tarayıcıya kod göstermek ayrı bir
// operatör kararıdır (DECISIONS v0.9.1254, 2026-12-17). Sonuç önbelleğe
// alınmaz: depo ağacı devops paketinde 10 dk önbellekli, geçici bir DevOps
// hatası ise saklanmamalı.

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/cilcenk/coremetry/internal/devops"
	"github.com/cilcenk/coremetry/internal/stackparse"
)

func init() { registerRoutesExtra("code_origin", (*Server).registerCodeOriginRoutes) }

func (s *Server) registerCodeOriginRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/devops/code-link", s.getCodeLinkStatus)
	mux.HandleFunc("POST /api/devops/code-link", s.postCodeLink)
	mux.HandleFunc("POST /api/devops/stack-origin", s.postStackOrigin)
}

// codeLinkMaxBody — tek kod yerinin gövde tavanı (sınıf + yol + sürüm).
const codeLinkMaxBody = 16 << 10

type codeLinkInput struct {
	Service string `json:"service"`
	Version string `json:"version"`
	Class   string `json:"class"`
	File    string `json:"file"`
	Line    int    `json:"line"`
}

// codeLinkResponse — künye + link. Kod gövdesi alanı YOK (test pinli).
type codeLinkResponse struct {
	// Outcome — devops.CodeOutcome; cümleyi önyüz izleyicinin dilinde kurar.
	Outcome string `json:"outcome"`
	URL     string `json:"url"`
	Path    string `json:"path"`
	Repo    string `json:"repo"`
	Branch  string `json:"branch"`
	// Version boş = çalışan sürüm bilinmiyor. Commit dolu = link o sürümün
	// commit'ine; boş = dalın son hâline gider.
	Version string `json:"version"`
	Commit  string `json:"commit"`
	// Uncertain — dosyanın tam yolu doğrulanamadı. Capped — depo eksik okundu.
	Uncertain bool   `json:"uncertain"`
	Capped    bool   `json:"capped"`
	Reason    string `json:"reason"`
}

func codeLinkPayload(l devops.CodeOriginLink) codeLinkResponse {
	out := codeLinkResponse{
		Outcome: string(l.Outcome), URL: l.URL, Path: l.Path,
		Repo: l.Repo, Branch: l.Branch, Reason: l.Reason,
		Uncertain: l.Uncertain, Capped: l.Capped,
	}
	if rv := l.Revision; rv != nil {
		out.Version = rv.Version
		if rv.Verified {
			out.Commit = rv.SHA
		}
	}
	return out
}

func (s *Server) getCodeLinkStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]bool{"configured": s.devops != nil && s.devops.Configured()})
}

func (s *Server) postCodeLink(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, codeLinkMaxBody)
	var in codeLinkInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSONError(w, http.StatusBadRequest, "geçersiz gövde: "+err.Error())
		return
	}
	service := strings.TrimSpace(in.Service)
	if service == "" || (strings.TrimSpace(in.Class) == "" && strings.TrimSpace(in.File) == "") {
		writeJSONError(w, http.StatusBadRequest, "service ve class ya da file zorunlu")
		return
	}
	if s.devops == nil || !s.devops.Configured() {
		writeJSON(w, codeLinkResponse{Outcome: string(devops.CodeUnconfigured)})
		return
	}
	writeJSON(w, codeLinkPayload(s.devops.ResolveCodeOrigin(r.Context(), service,
		s.devopsPin(r.Context(), service),
		devops.CodeLocation{Class: in.Class, File: in.File, Line: max(in.Line, 0)},
		strings.TrimSpace(in.Version))))
}

// devopsPin — servis kataloğundaki depo pini; okunamazsa fail-closed (Abort):
// yanlış depoya link vermek, link vermemekten kötü. stack-frames ile ortak.
func (s *Server) devopsPin(ctx context.Context, service string) devops.PinRead {
	var pin devops.PinRead
	if s.store == nil {
		return pin
	}
	md, err := s.store.GetServiceMetadataStrict(ctx, service)
	mdRepo := ""
	if md != nil {
		mdRepo = md.Repository
	}
	pin.Repo, pin.Abort = pinReadDecision(mdRepo, md != nil, err)
	return pin
}

type stackOriginFrame struct {
	Class  string `json:"class"`
	Method string `json:"method"`
	File   string `json:"file"`
	Line   int    `json:"line"`
	// Likely — uygulama öneki ayarlı ama hiçbir çerçeve tutmadı: yer olasıdır.
	Likely bool `json:"likely"`
}

// stackOrigin — SAF: stack izinin ilk uygulama çerçevesi (kök neden bölümü
// önce); yalnız kitaplık çerçevesi varsa ya da iz JavaScript'inse nil.
func stackOrigin(stack string, appPrefixes []string) *stackOriginFrame {
	if stackparse.LooksJavaScript(stack) {
		return nil
	}
	sum := stackparse.SummarizeAppFrames(stack, 1, appPrefixes)
	if len(sum.App) == 0 {
		return nil
	}
	f := sum.App[0]
	prefixed := strings.TrimSpace(strings.Join(appPrefixes, "")) != ""
	return &stackOriginFrame{Class: f.Class, Method: f.Method, File: f.File, Line: f.Line,
		Likely: prefixed && !stackparse.HasAppPrefix(f.Class, appPrefixes)}
}

func (s *Server) postStackOrigin(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, devopsStackMaxBody)
	var in struct {
		Stack string `json:"stack"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSONError(w, http.StatusBadRequest, "geçersiz gövde: "+err.Error())
		return
	}
	var prefixes []string
	if s.devops != nil {
		prefixes = s.devops.Snapshot().AppPrefixes
	}
	writeJSON(w, map[string]*stackOriginFrame{"frame": stackOrigin(in.Stack, prefixes)})
}
