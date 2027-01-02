package api

// chat_code_usage.go — v2 sohbetinde search_code sonucunun tamamlanması:
// isabetin satırı ve metni (sunucu vermediyse dosyadan), kullanım yeri
// sorusunda öteki depolar ve telemetride servisi çağıranlar. Hepsi sınırlı ve
// kullanıcının git çağrı sınırından düşer; hiçbiri aramanın sonucunu düşürmez.

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/devops"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

const (
	codeHitLineFiles    = 3 // bir aramada satırı için okunan en çok dosya
	codeUsageCallersMax = 10
	codeUsageWindow     = 24 * time.Hour
)

// codeCallersSeam — test dikişi (üretimde nil → GetServiceBlastRadius).
var codeCallersSeam func(ctx context.Context, service string) ([]chstore.BlastRadiusCaller, error)

// codeUsageSearch — arama kullanım yeri arıyor mu: kod turu açık ve kullanıcı
// öyle sordu ya da model çağrı yeri (ref:) aradı.
func codeUsageSearch(ctx context.Context, query string) bool {
	q, on := codeQuestionFrom(ctx)
	return on && (codeUsageAsk(q) || strings.HasPrefix(query, string(devops.CodeQueryRef)+":"))
}

// addOtherRepos — servisin deposunda isabet varken öteki depoları da arar.
// (Isabet yokken searchServiceCode zaten bütün depolarda arar.)
func (s *Server) addOtherRepos(ctx context.Context, out *mcptools.CodeSearchResult, query string, limit int) {
	if ok, retry := s.sourceRateAllow(ctx, sourceRateSearch); !ok {
		out.Hint += " · öteki depolarda aranmadı: " + sourceRateReason(sourceRateSearch, retry)
		return
	}
	// Kendi deposunun isabetleri listeyi doldurmasın diye iki kat istenir.
	hits, err := s.devops.SearchCollection(ctx, query, 2*limit)
	if err != nil {
		out.Hint += " · öteki depolarda arama başarısız: " + err.Error()
		return
	}
	for _, h := range hits {
		if !strings.EqualFold(h.Repo, out.Repo) && len(out.Elsewhere) < limit {
			out.Elsewhere = append(out.Elsewhere, h)
		}
	}
	if len(out.Elsewhere) == 0 {
		out.Hint += " · öteki depolarda arandı, eşleşme yok"
		return
	}
	out.Hint += " · elsewhere: öteki depolardaki isabetler, depo adıyla alıntıla; eşleşme ada göredir, aynı adlı başka bir metot olabilir"
}

// addCallerServices — servisi son 24 saatte çağıranlar. Okunamadı / görülmedi /
// okunmadı ayrı yazılır.
func (s *Server) addCallerServices(ctx context.Context, out *mcptools.CodeSearchResult, service string) {
	read := codeCallersSeam
	if read == nil && s.store != nil {
		read = func(ctx context.Context, service string) ([]chstore.BlastRadiusCaller, error) {
			now := time.Now()
			br, err := s.store.GetServiceBlastRadius(ctx, service, now.Add(-codeUsageWindow), now)
			return br.Callers, err
		}
	}
	if read == nil {
		return
	}
	callers, err := read(ctx, service)
	switch {
	case err != nil:
		out.CallersNote = "servisi çağıranlar telemetriden okunamadı"
	case len(callers) == 0:
		out.CallersNote = "son 24 saatte telemetride bu servisi çağıran servis görülmedi"
	default:
		for _, c := range callers[:min(len(callers), codeUsageCallersMax)] {
			out.CallerServices = append(out.CallerServices, mcptools.CodeCallerService{Service: c.Service, Calls: c.Calls})
		}
		out.CallersNote = fmt.Sprintf("son 24 saatte servisi çağıran %d servis; servisi çağırırlar, sorulan metoda ulaştıkları ölçülmedi", len(callers))
	}
}

// fillHitLines — satırsız isabetlerin satırını dosyadan okur; kendi deposu
// önce, öteki depoya en az bir dosya kalır.
func (s *Server) fillHitLines(ctx context.Context, out *mcptools.CodeSearchResult, project, query string) {
	if s.devops == nil {
		return
	}
	var own, other []devops.HitLineTarget
	for i := range out.Hits {
		own = append(own, devops.HitLineTarget{Project: project, Repo: out.Repo, Hit: &out.Hits[i]})
	}
	for i := range out.Elsewhere {
		h := &out.Elsewhere[i]
		other = append(other, devops.HitLineTarget{Project: h.Project, Repo: h.Repo, Hit: &h.ServiceCodeHit})
	}
	targets := append(own, other...)
	if len(own) >= codeHitLineFiles && len(other) > 0 {
		n := codeHitLineFiles - 1
		targets = append(append(append([]devops.HitLineTarget{}, own[:n]...), other[0]), append(append([]devops.HitLineTarget{}, own[n:]...), other[1:]...)...)
	}
	unread := s.devops.FillHitLines(ctx, devops.ProjectHint{}, targets, query, codeHitLineFiles, func() bool {
		ok, _ := s.sourceRateAllow(ctx, sourceRateRead)
		return ok
	})
	if unread > 0 {
		out.Hint += fmt.Sprintf(" · %d isabetin satırı okunmadı (line yok): satır numarası uydurma, read_source_code ile aç", unread)
	}
}
