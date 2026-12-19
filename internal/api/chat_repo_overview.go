package api

// chat_repo_overview.go — v0.10.2540 (operatör onayı 2026-12-04, kod
// inceleme teklifi): repo_overview aracının api yarısı.
//
// Kapılar read_source_code'unkilerin AYNISI (chat_source_code.go başlığı),
// tek tek:
//   - Sunulma: sourceCodeToolsFor iki aracı birlikte düşürür ya da tutar
//     (açık kod turu / panel trace takibi + oturum kullanıcısı); DevOps yoksa
//     Deps.RepoOverview nil → katalogda yok. Dış MCP'de kayıtlı değil.
//   - Kapsam: sourceScopeFor (read_source_code ile aynı karar: kod turunda
//     ekrandaki ya da araç sonucuyla çözülen servis, trace takibinde trace'in
//     servisleri). Model metnindeki servis adı kapsam DEĞİLDİR.
//   - Depo YALNIZ servisten: sourceRepoFor (katalog pini fail-closed →
//     ad konvansiyonu).
//   - Hız: kullanıcı başına read_source_code kovası (sourceRateRead); özetin
//     kendisi bir hak, her bağımlılık dosyası isteği bir hak daha tüketir.
//   - Hassas araç: localOnly (isSensitiveChatTool) ve yapışkan kod kilidi
//     (isCodeReadTool) read_source_code gibi.

import (
	"context"
	"errors"

	"github.com/cilcenk/coremetry/internal/devops"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// repoOverviewReaderOrNil — Deps.RepoOverview: DevOps bağlı değilse nil.
func (s *Server) repoOverviewReaderOrNil() mcptools.RepoOverviewReader {
	if s.devops == nil || !s.devops.Configured() {
		return nil
	}
	return s.readRepoOverview
}

// readRepoOverview — mcptools.RepoOverviewReader. error yalnız argüman
// sınıfı (kapsam dışı servis); anlatılabilir her arıza Outcome'da.
func (s *Server) readRepoOverview(ctx context.Context, svc string) (mcptools.RepoOverviewRead, error) {
	var out mcptools.RepoOverviewRead
	if s.devops == nil || !s.devops.Configured() {
		out.Outcome, out.Reason = devops.SourceUnconfigured, "kod entegrasyonu yapılandırılmamış"
		return out, nil
	}
	if !mcptools.ValidSourceService(svc) {
		return out, errors.New("service geçersiz (harf/rakamla başlar; yalnız harf, rakam, . _ -)")
	}
	v := s.sourceScopeFor(ctx, svc)
	if v.err != nil {
		return out, v.err
	}
	if v.miss != "" {
		out.Outcome, out.Reason = v.miss, v.reason
		return out, nil
	}
	res, miss, why := s.sourceRepoFor(ctx, svc)
	out.RepoSource = res.Source
	if miss != "" {
		out.Outcome, out.Reason = miss, why
		return out, nil
	}
	if ok, retry := s.sourceRateAllow(ctx, sourceRateRead); !ok {
		out.Outcome, out.Reason = devops.SourceRateLimited, sourceRateReason(sourceRateRead, retry)
		return out, nil
	}
	allow := func() bool {
		ok, _ := s.sourceRateAllow(ctx, sourceRateRead)
		return ok
	}
	out.RepoOverview = s.devops.RepoOverview(ctx, devops.OverviewRequest{Repo: res.Repo, Hint: res.Project, Service: svc}, allow)
	out.Referenced = s.registerOverviewRefs(ctx, svc, out.RepoOverview) // 2026-12-19 — yalnız açık referans isteğinde dolu
	return out, nil
}
