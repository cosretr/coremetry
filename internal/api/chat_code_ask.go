package api

// chat_code_ask.go — v2 sohbetinde kod turunun sunucu tarafı kararları:
//
//   - açık söz onaydır: "kodu incele" / "koda da bak" yazan kullanıcı hapı
//     unutmuştur; söz YALNIZ o turun onayı sayılır (codeAskConsent). Kapılar
//     değişmez: karar yine decideCodeTurn'den geçer (oturum kullanıcısı, yerel
//     işaretli profil, toolset, DevOps, copilot.code_turn denetim satırı).
//   - kısa katalog: döngü-önce tablosu + kod araçları (codeTurnCatalog); hap
//     açılınca küçük modele seksene yakın araç gidiyordu.
//   - kod sembolü sorusu operasyon adına eşlenmez (codeSymbolAsk).
//   - soruda dosya:satır verildiyse kodu sunucu önden okur (runCodeRefPrefetch).
//   - kullanım yeri sorusu (codeUsageAsk): öteki depolar + telemetrideki
//     çağıranlar arama sonucuna eklenir (chat_code_usage.go).

import (
	"cmp"
	"context"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	agenttools "github.com/cilcenk/coremetry/internal/ai/agent/tools"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/devops"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcptools"
	"github.com/cilcenk/coremetry/internal/stackparse"
)

// codeAskConsent — SAF: hap kapalıyken açık kod isteği bu turun onayıdır.
func codeAskConsent(v2, pill bool, question string) bool {
	return v2 && !pill && isExplicitCodeAsk(question)
}

type codeQuestionKey struct{}

// withCodeQuestion — açık kod turunun sorusu (yalnız v2); okuyan kancalar
// işaret yoksa hiçbir şeyi değiştirmez.
func withCodeQuestion(ctx context.Context, on bool, question string) context.Context {
	if !on || !cosreV2Marked(ctx) {
		return ctx
	}
	return context.WithValue(ctx, codeQuestionKey{}, question)
}

func codeQuestionFrom(ctx context.Context) (string, bool) {
	q, ok := ctx.Value(codeQuestionKey{}).(string)
	return q, ok
}

// codeTurnCatalog — SAF: kod turunun kısa listesi: döngü-önce tablosu, sonra
// sohbet listesinden kod ve wiki araçları (adıyla; sunulmayan eklenmez).
func codeTurnCatalog(loopFirst, chat []mcp.Tool) []mcp.Tool {
	out := append([]mcp.Tool(nil), loopFirst...)
	for _, n := range []string{"resolve_business_code", mcptools.SearchCodeToolName, mcptools.SourceCodeToolName,
		mcptools.RepoOverviewToolName, mcptools.WikiSearchToolName, mcptools.WikiReadToolName} {
		for _, t := range chat {
			if t.Name == n && !hasTool(out, n) {
				out = append(out, t)
			}
		}
	}
	return out
}

// codeSymbolRe — Sınıf.metot ya da Dosya.uzantı.
var codeSymbolRe = regexp.MustCompile(`\b[A-Z]\w*\.[a-z_]\w*\b`)

// codeSymbolAsk — SAF: soru bir sınıfı / metodu / dosyayı anıyor.
func codeSymbolAsk(q string) bool {
	return codeSymbolRe.MatchString(q) ||
		tokenHasPrefix(guidedTokens(normalizeGuidedMsg(q)), "metod", "metot", "method", "sınıf", "class")
}

// codeUsageRe — "kimler kullanıyor", "hangi kodlar çağırıyor", "nerelerde
// kullanılıyor", "who calls", "callers of". "hangi kütüphaneyi kullanıyor"
// (nesne) kullanım yeri sorusu değildir.
var codeUsageRe = regexp.MustCompile(
	`(^|\s)(kim|kimler|nerede|nerelerde|nereden|nerelerden|hangi (servis|kod|yer|sınıf|metot|metod|modül|depo|repo|proje)(ler|lar)?)\s(.{0,40}\s)?(çağır|kullan[ıi])` +
		`|kullanım yer|kullanıldığı yer|(^|\s)çağıran` +
		`|\b(who|what) (calls|uses)\b|\bwhere\b.{0,60}\b(used|called)\b|\b(callers|usages?) of\b`)

// codeUsageAsk — SAF, tablo-testli.
func codeUsageAsk(q string) bool { return codeUsageRe.MatchString(normalizeGuidedMsg(q)) }

// ── dosya:satır ────────────────────────────────────────────────────────────

const (
	codeRefsMax = 3
	// codeRefSmallContext — araç metni tavanı 2 KB olan modelde hedef satır
	// kırpılan kuyrukta kalmasın.
	codeRefSmallContext = 10
)

type codeFileRef struct {
	File string
	Line int
}

var (
	codeFilePat   = `([A-Za-z_][\w$./-]*\.(?:java|kts?|scala|groovy|cs|go|py|tsx?|jsx?|rb|php|sql))`
	codeRefColon  = regexp.MustCompile(codeFilePat + `:(\d{1,6})\b`)
	codeRefWorded = regexp.MustCompile(`(?i)` + codeFilePat + `[^\d\n]{0,24}?(?:(\d{1,6})\s*\.?\s*(?:satır|satir)|(?:line|satır|satir)\s+(\d{1,6}))`)
)

// codeRefsIn — SAF, tablo-testli: sorudaki dosya:satır referansları (tekil, en
// çok codeRefsMax). Stack trace'te uygulama çerçeveleri, kütüphaneninki değil.
func codeRefsIn(q string) []codeFileRef {
	var out []codeFileRef
	add := func(file, line string) {
		n, err := strconv.Atoi(line)
		if err != nil || n <= 0 || len(out) >= codeRefsMax {
			return
		}
		for _, r := range out {
			if r.File == file && r.Line == n {
				return
			}
		}
		out = append(out, codeFileRef{File: file, Line: n})
	}
	if frames := stackparse.ParseAny(q); len(frames) > 0 {
		for _, f := range stackparse.AppFrames(frames, codeRefsMax) {
			if f.File != "" {
				add(f.File, strconv.Itoa(f.Line))
			}
		}
		return out
	}
	for _, m := range codeRefColon.FindAllStringSubmatch(q, -1) {
		add(m[1], m[2])
	}
	for _, m := range codeRefWorded.FindAllStringSubmatch(q, -1) {
		add(m[1], cmp.Or(m[2], m[3]))
	}
	return out
}

// codeRefService — dosyanın servisi: soruda tam adı yazılan > turun kod hedefi
// > ekran > sorudaki kısa ad > konuşmanın servisi. "" → önden okuma yapılmaz.
func (s *Server) codeRefService(ctx context.Context, question string, tgt *codeTarget, screen string, stt *chatStateTurn) string {
	names := s.guidedServiceNames(ctx)
	if svc := extractServiceFullName(question, names); svc != "" {
		return svc
	}
	if svc := cmp.Or(codeTargetKeyOf(tgt), strings.TrimSpace(screen)); svc != "" {
		return svc
	}
	return cmp.Or(serviceWordName(question, names), stt.toolService())
}

// runCodeRefPrefetch — soruda dosya:satır varsa read_source_code döngüden önce
// koşar; ilk okunan dosyada durur. Okunamayan deneme çipte görünür, konuşmaya
// girmez (model aracı kendisi çağırabilir). Servis kullanıcının sözünden ya da
// ekrandan SUNUCUNUN çözdüğü addır; kapsama o eklenir.
func (s *Server) runCodeRefPrefetch(ctx context.Context, emit func(string, any), exec *agenttools.Executor, offered bool, question, svc string, conv []copilot.ChatMessage) pastedIDRun {
	rs := resolvedCodeScopeFrom(ctx)
	if !offered || rs == nil || svc == "" {
		return pastedIDRun{}
	}
	sum := pastedIDRun{conv: conv}
	window := 0 // aracın varsayılan penceresi
	if toolEvidenceScale(v2LoopPlanFrom(ctx), s.evidenceScale(ctx)) <= 1 {
		window = codeRefSmallContext
	}
	for _, ref := range codeRefsIn(question) {
		rs.add(svc)
		in := map[string]any{"service": svc, "file": ref.File, "line": ref.Line}
		if window > 0 {
			in["context_lines"] = window
		}
		args, _ := json.Marshal(in)
		r := s.runSeededLoopCall(ctx, emit, exec, mcptools.SourceCodeToolName, "code-ref-prefetch", args, sum.conv, codeReadOK)
		sum.ran, sum.conv, sum.tools = true, r.conv, append(sum.tools, r.tools...)
		sum.executed, sum.skipped = sum.executed+r.executed, sum.skipped+r.skipped
		if len(r.tools) > 0 {
			break
		}
	}
	return sum
}

// codeReadOK — SAF: read_source_code sonucu kod taşıyor mu.
func codeReadOK(content string) bool {
	var v struct {
		Outcome devops.SourceOutcome `json:"outcome"`
	}
	return json.Unmarshal([]byte(content), &v) == nil && v.Outcome == devops.SourceOK
}
