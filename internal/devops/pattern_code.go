package devops

// pattern_code.go — v0.10.2683: yığın deseninden (pattern_sites.go) servisin
// deposunda OLASI yer. Ağ yarısı; FetchOperationCode'un emsali (aynı zincir,
// aynı süre tavanı, aynı 10 dk önbellek). Yalnız servisin deposu: organizasyon
// araması ve internet yok. En çok 2 arama, 4 dosya, 2 pencere.

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

const (
	patternFetchMax  = 4
	patternWindowMax = 2
	patternPathsMax  = 3
)

// PatternSearchOffNote — desen tanındı ama Code Search kapalı.
const PatternSearchOffNote = "yığın deseni tanındı; Code Search kapalı olduğu için depoda aranmadı (Ayarlar → Kod entegrasyonu)"

// PatternCodeRequest — FetchPatternCode girdisi (Repo/Hint: ResolveRepo).
type PatternCodeRequest struct {
	Repo    string
	Hint    ProjectHint
	Service string // ham servis adı (sürüm→ref deseni için)
	Version string
	Pattern StackPattern
}

// patternHitPaths — SAF: isabetlerden okunacak yollar (tekil, sunucu sırası);
// test, kaynak dışı ve yasak listedeki yollar elenir.
func patternHitPaths(hits []ServiceCodeHit) []string {
	var out []string
	seen := map[string]bool{}
	for _, h := range hits {
		low := strings.ToLower(h.Path)
		if !strings.HasSuffix(low, ".java") || isTestPath(low) || seen[low] {
			continue
		}
		if ok, _ := ClassifySourcePath(h.Path); !ok {
			continue
		}
		seen[low] = true
		out = append(out, h.Path)
	}
	return out
}

// FetchPatternCode — FAIL-OPEN: hata dönmez; pencere yoksa Reason dolu.
func (s *Service) FetchPatternCode(ctx context.Context, req PatternCodeRequest) (out CodeContext) {
	out = CodeContext{Repo: strings.TrimSpace(req.Repo), Outcome: CodeNoStack}
	if !s.CodeSearchEnabled() {
		out.Reason = PatternSearchOffNote
		return out
	}
	cfg := s.CurrentSettings()
	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, s.operationDeadline())
	defer cancel()
	project, _, dead := s.resolveProject(ctx, s.clientFor(cfg.InsecureSkipVerify), cfg, req.Hint, out.Repo)
	if dead != "" {
		out.Outcome, out.Reason = CodeProjectDeadEnd, dead
		return out
	}
	cfg.Project = project
	version := strings.TrimSpace(req.Version)
	if version != "" && !SourceVersionUsable(version) {
		version = ""
	}
	sc := s.sourceChain(ctx, parent, cfg, out.Repo, req.Service, version)
	ch := sc.chain
	out.Repo, out.Branch = ch.repo, ch.branch
	fail := func(class CodeOutcome, reason string) CodeContext {
		out.Outcome, out.Reason = class, reason
		switch {
		case deadlineHit(parent, ctx):
			out.Outcome, out.Reason = CodeDeadline, deadlineReason(s.operationDeadline())
		case parent.Err() != nil:
			out.Outcome, out.Reason = CodeCancelled, "istek iptal edildi — kod bağlamı toplanamadı"
		}
		return out
	}
	if ch.class != "" {
		return fail(ch.class, ch.reason)
	}
	out.BrowseURL = BrowseURL(cfg, ch.repo, ch.branch)
	note := ch.note
	if rev := sc.rev; rev != nil {
		out.Revision = rev
		if !rev.Verified {
			note = withNote(note, revisionFallbackNote(rev, ch.branch))
		}
	}
	out.Budget = min(cfg.codeBudget(), operationBudgetCap)
	key := operationCacheKey(cfg, ch.repo, sc.src, "pattern:"+req.Pattern.ID, out.Budget)
	if e, ok := s.opCache().get(key); ok {
		out.Windows, out.Trimmed, out.Outcome, out.PatternInfo = e.windows, e.trimmed, e.outcome, e.patternInfo
		out.Reason = withNote(note, e.reason)
		out.Stats = FetchStats{Resolved: len(e.windows)}
		return out
	}

	type found struct {
		site PatternSite
		path string
		body string
	}
	var sites []found
	var read []string // okunan ama koşulu tutmayan dosyalar
	fetched, candidates, unread := 0, 0, 0
	for _, q := range req.Pattern.Searches {
		hits, err := s.SearchServiceCode(ctx, cfg.Project, ch.repo, q.query(), operationSearchTop)
		if err != nil {
			return fail(CodeBackendError, "desen araması başarısız: "+sanitize(firstLine(err.Error()), cfg))
		}
		paths := patternHitPaths(hits)
		candidates += len(paths)
		for _, hp := range paths {
			if fetched >= patternFetchMax {
				unread++
				continue
			}
			p := treePathFor(sc.paths, hp)
			if p == "" {
				if !sc.capped {
					continue // çalışan sürümde bu dosya yok
				}
				p = "/" + strings.TrimPrefix(hp, "/")
			}
			body, ferr := sc.fetch(ctx, p)
			fetched++
			if ferr != nil {
				if ctx.Err() != nil {
					return fail(CodeBackendError, "")
				}
				continue
			}
			body, _ = trimTruncatedBody(body, fileBodyCap)
			got := FindPatternSites(body, q)
			if len(got) == 0 {
				read = append(read, strings.TrimPrefix(p, "/"))
			}
			for _, st := range got {
				sites = append(sites, found{st, p, body})
			}
		}
		if len(sites) > 0 {
			out.PatternInfo = req.Pattern.infoFor(q)
			break
		}
	}
	out.Stats = FetchStats{Fetched: fetched, Candidates: candidates, Untried: unread}
	if len(sites) == 0 {
		why := "yığında uygulama çerçevesi yok; desen depoda arandı, eşleşen kaynak dosya bulunamadı"
		if len(read) > 0 {
			shown := read[:min(len(read), patternPathsMax)]
			why = fmt.Sprintf("yığında uygulama çerçevesi yok; desen depoda arandı, %d dosya okundu ama paylaşılan bir alana istek başına ekleme görülmedi (%s)", len(read), strings.Join(shown, ", "))
		}
		if unread > 0 {
			why += fmt.Sprintf("; %d dosya daha okunmadı", unread)
		}
		return fail(CodeTreeMiss, withNote(note, why))
	}
	sort.SliceStable(sites, func(a, b int) bool { return sites[a].site.Score > sites[b].site.Score })
	var windows []CodeWindow
	more := 0
	for _, f := range sites {
		dup := false
		for _, w := range windows {
			dup = dup || (w.Path == f.path && f.site.Line >= w.FromLine && f.site.Line <= w.ToLine)
		}
		if dup {
			continue
		}
		if len(windows) >= patternWindowMax {
			more++
			continue
		}
		w, ok := PatternWindow(f.body, f.site)
		if !ok {
			continue
		}
		w.Path = f.path
		windows = append(windows, w)
	}
	clamped, cut := ClampCodeWindows(windows, out.Budget)
	if len(clamped) == 0 {
		return fail(CodeWindowFailed, withNote(note, "desen penceresi kurulamadı"))
	}
	stampWindowLinksAt(cfg, ch.repo, ch.branch, sc.src, clamped)
	for i := range clamped {
		w := &clamped[i]
		w.WebURL = FileURLAt(cfg, w.Project, w.Repo, operationLinkRef(sc.src, ch.branch), w.Path, w.CallLine)
	}
	out.Windows, out.Outcome = clamped, CodeOK
	reason := ""
	if more > 0 {
		reason = fmt.Sprintf("+%d olası yer daha gösterilmedi", more)
	}
	if cut {
		out.Trimmed = fmt.Sprintf("kod bütçesi (%d karakter) doldu — pencereler kısaltıldı", out.Budget)
		out.Outcome = CodePartial
		reason = withNote(reason, out.Trimmed)
	}
	out.Stats.Resolved = len(windows)
	s.opCache().put(key, opCacheEntry{windows: clamped, reason: reason, trimmed: out.Trimmed, outcome: out.Outcome, patternInfo: out.PatternInfo})
	out.Reason = withNote(note, reason)
	return out
}

// allPatternWindows — bağlamdaki her pencere desen aramasından mı?
func (c CodeContext) allPatternWindows() bool {
	for _, w := range c.Windows {
		if !w.Pattern {
			return false
		}
	}
	return len(c.Windows) > 0
}

// writePatternWindow — PromptBlock'un desen dalı: ">>>" YOK, "olası yer" dili.
func writePatternWindow(b *strings.Builder, w CodeWindow, i, n int) {
	fmt.Fprintf(b, "\n\nolası yer %d/%d — %s, aranan çağrı satır %d (desen aramasıyla bulundu, kesin değil)\n%s (satır %d-%d)",
		i, n, w.Frame, w.CallLine, w.Path, w.FromLine, w.ToLine)
	if w.Signature != "" {
		fmt.Fprintf(b, "\nalan bildirimi (satır %d, pencere dışı): %s", w.SignatureLine, w.Signature)
	}
	fmt.Fprintf(b, "\n```%s\n%s\n```", fenceLang(w.Path), w.Content)
}

const patternPromptClosing = "\n\nBu yer yığından değil DESEN ARAMASINDAN geldi: \"kesin\" deme, \"olası yer\" de. Çağrıyı pencerede GÖRÜNEN satır numarasıyla göster ve neden birikebileceğini açıkla. " +
	"Düzeltmeyi DESEN BİLGİSİ seçeneklerinden pencerede görünen koda uyanla ver: değişecek satırları yeniden yaz ve \"derlenmedi, denenmedi\" de. " +
	"Alanın paylaşıldığı ya da metodun istek başına çağrıldığı pencerede görünmüyorsa bunu söyle; görmediğin kodu UYDURMA."
