package api

// chat_explain_logs.go — 2026-12-19 (AI girişleri denetimi S16, D9 a; onaylı
// mockup docs/frontend/mockups/logs-ai-explain.html). Dört log AI girişi
// (Logs "Bu logları açıkla", Desenler "Desenleri anlat", Servis → Logs "Log
// özeti", Sinyaller içgörü kartının "Sohbette sor"u) TEK "✨ Logları açıkla"
// denetimine indi; cevap ayrı panel değil, CoSRE sohbet turu.
//
// Niyet: context.explainAsk {kind: "logs", id: <kapsam>, logs: <yük>}. Kapsam
// başına kanıt katmanı ESKİ girişin kurucusudur (yeni istem yok):
//
//   rows / query → buildLogsQueryEvidence (copilot_explain_logs.go) +
//                  SystemPromptExplainLogs — "Seçili satırlar" seçili satırları,
//                  "Bu sorgunun sonucu" temsili satırları taşır;
//   pattern      → buildLogPatternsEvidence (log_patterns_explain.go) +
//                  SystemPromptLogPatterns — seçili desen varsa ("Bu desen")
//                  kapsam örneklemesi ona daraltılır (arama AND'i ya da dedektör
//                  yüklemi) + odak satırı; yoksa ("Bu kapsamdaki desenler",
//                  eski A11) odaksız paket HTTP ucuyla bayt aynı. Filo geneli
//                  anomali + şablon bölümleri her iki hâlde aynen;
//   service      → buildLogDigest + renderServiceLogSummaryTR
//                  (copilot_explain_service_logs.go) + SystemPromptServiceLogSummary.
//                  Arama / seviye süzgeci BİLEREK gitmez (serviceLogsSummaryQuery);
//                  arayüz bunu kapsam seçiminin yanında yazar.
//
// Süzgeç doğrulaması /api/logs/patterns ile aynı fonksiyondan
// (logsPatternsFilter: sorgu sözdizimi, pattern / team / scope=mine);
// kullanıcı kimliği sohbet isteğinin bağlamından. Eski üç HTTP ucu
// (explain-logs / explain-log-patterns / explain-service-logs) operatör
// kararıyla kaldırıldı (2026-12-19); kurucular ve istemler burada yaşıyor.
//
// Yük `?ai=` kodeğinde YOK (metric_panel'in panel yükü emsali): niyet yalnız
// istekte yaşar; yüksüz niyet (arşiv künyesi) normalize olur ama kurucu
// dürüst "yeniden gönderilemez" der.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/logstore"
)

const (
	explainAskLogs = "logs"

	logsExplainScopeRows    = "rows"
	logsExplainScopePattern = "pattern"
	logsExplainScopeQuery   = "query"
	logsExplainScopeService = "service"

	// logsExplainAskMaxBytes — yükün tavanı (HTTP ucunun gövde tavanıyla aynı).
	logsExplainAskMaxBytes = explainLogsBodyLimit
	logsExplainFieldMax    = 200
	logsExplainSearchMax   = 4 << 10
	// logsExplainRowsMax — istemci ≤12 gönderir; fazlası "+N daha" sayımı için
	// tutulur ama tavanlı.
	logsExplainRowsMax = 50
	// logsExplainPatternWindow — "Bu desen" kapsamında pencere yoksa (içgörü
	// kartı dedektörün 5 dk penceresini gönderir; bu yalnız savunma).
	logsExplainPatternWindow = 30 * time.Minute
)

// logsExplainAsk — context.explainAsk.logs (FE lib/types.ts LogsExplainAsk).
// Alan adları Logs sayfasının LogsParams'ıyla aynı; `scope` açıklama kapsamı,
// `mine` = LogsParams.scope "mine".
type logsExplainAsk struct {
	Scope        string           `json:"scope"` // rows | pattern | query | service
	Service      string           `json:"service,omitempty"`
	Cluster      string           `json:"cluster,omitempty"`
	Env          string           `json:"env,omitempty"`
	Search       string           `json:"search,omitempty"`
	Lang         string           `json:"lang,omitempty"`
	Team         string           `json:"team,omitempty"`
	Mine         bool             `json:"mine,omitempty"`
	TraceID      string           `json:"traceId,omitempty"`
	SpanID       string           `json:"spanId,omitempty"`
	Pattern      string           `json:"pattern,omitempty"`      // dedektör deseni adı
	PatternLabel string           `json:"patternLabel,omitempty"` // Desenler satırının şablonu (görünen)
	Severity     int              `json:"severity,omitempty"`
	FromNs       int64            `json:"fromNs,omitempty"`
	ToNs         int64            `json:"toNs,omitempty"`
	Rows         []explainLogsRow `json:"rows,omitempty"`
}

// logsExplainScopeLabelTR — künye etiketi ve adım çipi.
var logsExplainScopeLabelTR = map[string]string{
	logsExplainScopeRows:    "seçili satırlar",
	logsExplainScopePattern: "bu desen",
	logsExplainScopeQuery:   "bu sorgunun sonucu",
	logsExplainScopeService: "servis logları",
}

// logsExplainScopeOK — SAF: kapsam beyaz listesi.
func logsExplainScopeOK(scope string) bool {
	_, ok := logsExplainScopeLabelTR[scope]
	return ok
}

// logsExplainTextOK — SAF: tek satırlık alan (≤max rune, kontrol karakteri yok).
func logsExplainTextOK(s string, max int) bool {
	if utf8.RuneCountInString(s) > max {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// normalizeLogsExplainAsk — SAF: yükün sınırları. ok=false → niyet reddi
// (kademe düşer, kullanıcı metni olağan yoldan cevaplanır). Kapsam kuralları:
// rows ≥1 satır, service servis ister; pattern desensiz de geçer (kapsamdaki
// desenler).
// Pencere ya iki ucu da pozitif ve artan ya da yok (sunucu son 1 saati alır).
func normalizeLogsExplainAsk(p *logsExplainAsk) (*logsExplainAsk, bool) {
	if p == nil {
		return nil, false
	}
	if b, err := json.Marshal(p); err != nil || len(b) > logsExplainAskMaxBytes {
		return nil, false
	}
	out := *p
	out.Scope = strings.TrimSpace(out.Scope)
	if !logsExplainScopeOK(out.Scope) {
		return nil, false
	}
	for _, f := range []*string{&out.Service, &out.Cluster, &out.Env, &out.Lang, &out.Team, &out.TraceID, &out.SpanID, &out.Pattern, &out.PatternLabel} {
		*f = strings.TrimSpace(*f)
		if !logsExplainTextOK(*f, logsExplainFieldMax) {
			return nil, false
		}
	}
	out.Search = strings.TrimSpace(out.Search)
	if utf8.RuneCountInString(out.Search) > logsExplainSearchMax {
		return nil, false
	}
	if out.Severity < 0 || out.Severity > 24 {
		return nil, false
	}
	if out.FromNs <= 0 || out.ToNs <= out.FromNs {
		out.FromNs, out.ToNs = 0, 0
	}
	if len(out.Rows) > logsExplainRowsMax {
		out.Rows = out.Rows[:logsExplainRowsMax]
	}
	switch out.Scope {
	case logsExplainScopeRows:
		if len(out.Rows) == 0 {
			return nil, false
		}
	case logsExplainScopePattern:
		// Desen yoksa "Bu kapsamdaki desenler" (eski "Desenleri anlat", A11):
		// odaksız paket, HTTP ucuyla bayt aynı.
		out.Rows = nil
	case logsExplainScopeService:
		out.Rows = nil
		if out.Service == "" {
			return nil, false
		}
	default: // query — satır taşımaz (temsili satırlar sunucuda)
		out.Rows = nil
	}
	return &out, true
}

// logsExplainValues — SAF: yük → HTTP uçlarının sorgu parametreleri
// (logsPatternsFilter'ın okuduğu adlar).
func logsExplainValues(p *logsExplainAsk) url.Values {
	q := url.Values{}
	set := func(k, v string) {
		if v != "" {
			q.Set(k, v)
		}
	}
	set("service", p.Service)
	set("cluster", p.Cluster)
	set("env", p.Env)
	set("search", p.Search)
	set("lang", p.Lang)
	set("team", p.Team)
	set("traceId", p.TraceID)
	set("spanId", p.SpanID)
	set("pattern", p.Pattern)
	if p.Mine {
		q.Set("scope", "mine")
	}
	if p.Severity > 0 {
		q.Set("severity", strconv.Itoa(p.Severity))
	}
	if p.FromNs > 0 && p.ToNs > p.FromNs {
		q.Set("from", strconv.FormatInt(p.FromNs, 10))
		q.Set("to", strconv.FormatInt(p.ToNs, 10))
	}
	return q
}

// logsExplainFilter — HTTP uçlarının süzgeç doğrulaması (logsPatternsFilter)
// sohbet bağlamında: yanıt yazıcısı yakalanır, 400 gövdesinin `error`u
// dürüst "kurulamadı" cevabına döner. Kimlik (team / scope=mine) ctx'ten.
func (s *Server) logsExplainFilter(ctx context.Context, q url.Values) (logstore.Filter, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, "/logs-explain?"+q.Encode(), nil)
	if err != nil {
		return logstore.Filter{}, err
	}
	var w pageWarmWriter
	f, ok := s.logsPatternsFilter(&w, r, q)
	if ok {
		return f, nil
	}
	var body struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(w.buf.Bytes(), &body)
	msg := strings.TrimSpace(body.Error)
	if msg == "" {
		msg = "log süzgeci geçersiz"
	}
	return f, explainBadArgs(msg)
}

// mergeLogsQueryAND — SAF: FE lib/logFilters mergePatternQuery'nin (exclude
// yok) ikizi: mevcut sorguya `(desen)` AND'lenir, zaten içeriyorsa aynen.
func mergeLogsQueryAND(existing, pattern string) string {
	q := strings.TrimSpace(pattern)
	if q == "" {
		return existing
	}
	piece := "(" + q + ")"
	base := strings.TrimSpace(existing)
	if base == "" {
		return piece
	}
	if strings.Contains(base, piece) {
		return base
	}
	left := base
	if containsWordOR(base) && !(strings.HasPrefix(base, "(") && strings.HasSuffix(base, ")")) {
		left = "(" + base + ")"
	}
	return left + " AND " + piece
}

// containsWordOR — SAF: sorguda bağımsız OR sözcüğü (büyük/küçük harf) var mı.
func containsWordOR(s string) bool {
	f := strings.FieldsFunc(strings.ToUpper(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' })
	for _, w := range f {
		if w == "OR" {
			return true
		}
	}
	return false
}

// logsExplainPatternHrefs — SAF: eski kartların "Süzgece ekle (AND)" desen
// düğmelerinin sohbet karşılığı: /logs bağlantısı, kapsamın süzgeci + desenin
// arama dizesi (AND) + mutlak pencere.
func logsExplainPatternHrefs(p *logsExplainAsk, links []logsExplainPatternLink) []guidedAnswerLink {
	out := []guidedAnswerLink{}
	for _, l := range links {
		q := url.Values{}
		if p.Service != "" {
			q.Set("service", p.Service)
		}
		if p.Cluster != "" {
			q.Set("cluster", p.Cluster)
		}
		search := l.Query
		if p.Scope != logsExplainScopeService { // servis özeti aramasız: desen tek başına
			search = mergeLogsQueryAND(p.Search, l.Query)
			if p.Severity > 0 {
				q.Set("severity", strconv.Itoa(p.Severity))
			}
		}
		q.Set("q", search)
		if p.FromNs > 0 && p.ToNs > p.FromNs {
			q.Set("range", fmt.Sprintf("custom:%d-%d", p.FromNs/1e6, p.ToNs/1e6))
		}
		kind := "Artan"
		if l.Kind == "new" {
			kind = "Yeni"
		}
		out = append(out, guidedAnswerLink{Label: kind + ": " + oneLineSample(l.Label, 60), Href: "/logs?" + q.Encode()})
	}
	return out
}

// buildLogsScopeExplain — kayıt kurucusu: kapsam → eski girişin kanıt katmanı.
func (s *Server) buildLogsScopeExplain(ctx context.Context, subj aiSubject) (explainBuilt, error) {
	p := subj.Logs
	if p == nil {
		return explainBuilt{}, explainBadArgs("log kapsamı bu turda yok (eski tur yeniden gönderilemez; Logs ekranından yeniden açıklatın)")
	}
	if s.logs == nil {
		return explainBuilt{}, explainBadArgs(errExplainLogsUnconfigured.Error())
	}
	// ES sayacı (Admin → Elasticsearch) ve CH log_comment bu turu kapsamıyla
	// görsün (eski HTTP uçlarının rota etiketinin yerine).
	ctx = chstore.WithQueryTag(ctx, logsExplainQueryTag(p.Scope))
	switch p.Scope {
	case logsExplainScopePattern:
		return s.buildLogsPatternScope(ctx, p)
	case logsExplainScopeService:
		return s.buildLogsServiceScope(ctx, p)
	default:
		return s.buildLogsQueryScope(ctx, p, subj.Loc)
	}
}

// logsExplainQueryTag — SAF: sohbet turunun sorgu etiketi.
func logsExplainQueryTag(scope string) string { return "chat:logs-explain:" + scope }

// buildLogsQueryScope — "Seçili satırlar" / "Bu sorgunun sonucu": explain-logs kanıtı.
func (s *Server) buildLogsQueryScope(ctx context.Context, p *logsExplainAsk, loc *time.Location) (explainBuilt, error) {
	f, err := s.logsExplainFilter(ctx, logsExplainValues(p))
	if err != nil {
		return explainBuilt{}, err
	}
	d := s.buildLogDigest(ctx, f)
	if d.unavailable() && !d.slow() {
		return explainBuilt{}, logsQueryErr(d.CurErr, f.Search)
	}
	var rows []explainLogsRow
	if p.Scope == logsExplainScopeRows {
		rows = p.Rows
	}
	ev := buildLogsQueryEvidence(f, d, rows, loc)
	if ev.NoEvidence {
		return explainBuilt{Label: logsExplainScopeLabelTR[p.Scope], Unexplained: "Log arka ucu yavaş ya da erişilemez — desen özeti okunamadı; anlatılacak kanıt yok."}, nil
	}
	b := newExplainBuilt(copilot.SystemPromptExplainLogs(), ev.User)
	b.Label, b.Service = logsExplainScopeLabelTR[p.Scope], f.Service
	b.Links = append(explainLogsTraceLinks(ev.Rows, explainLogsTraceMax), logsExplainPatternHrefs(p, digestPatternLinks(d, explainLogsPatLinks))...)
	if d.slow() {
		b.Note = "Log arka ucu yavaş — desen özeti okunamadı; cevap yalnız seçili satırlara dayanıyor."
	}
	return b, nil
}

// buildLogsPatternScope — "Bu desen": explain-log-patterns kanıtı, desene daraltılmış.
func (s *Server) buildLogsPatternScope(ctx context.Context, p *logsExplainAsk) (explainBuilt, error) {
	scope := logPatternsScope{Service: p.Service, Cluster: p.Cluster, Env: p.Env, Search: p.Search,
		Severity: p.Severity, Pattern: p.Pattern}
	window := logsExplainPatternWindow
	if p.FromNs > 0 && p.ToNs > p.FromNs {
		scope.From, scope.To = time.Unix(0, p.FromNs), time.Unix(0, p.ToNs)
		window = max(time.Minute, scope.To.Sub(scope.From)) // eski istemcinin winSec kuralı (≥60 sn)
	}
	focus := p.PatternLabel
	if focus == "" {
		focus = p.Pattern
	}
	evidence, _, err := s.buildLogPatternsEvidence(ctx, snapAnomalyWindow(window), scope, focus)
	if err != nil {
		return explainBuilt{}, err
	}
	b := newExplainBuilt(copilot.SystemPromptLogPatterns(), evidence)
	b.Label, b.Service = logsPatternScopeLabelTR(focus), p.Service
	return b, nil
}

// logsPatternScopeLabelTR — SAF: desen kapsamının künye etiketi (odaksız =
// "bu kapsamdaki desenler", eski "Desenleri anlat").
func logsPatternScopeLabelTR(focus string) string {
	if focus = oneLineSample(focus, 60); focus == "" {
		return "bu kapsamdaki desenler"
	}
	return logsExplainScopeLabelTR[logsExplainScopePattern] + " · " + focus
}

// buildLogsServiceScope — "Servis logları": explain-service-logs kanıtı
// (arama / seviye süzgeci serviceLogsSummaryQuery'de düşer).
func (s *Server) buildLogsServiceScope(ctx context.Context, p *logsExplainAsk) (explainBuilt, error) {
	q, ok := serviceLogsSummaryQuery(logsExplainValues(p))
	if !ok {
		return explainBuilt{}, explainBadArgs("servis gerekli")
	}
	f, err := s.logsExplainFilter(ctx, q)
	if err != nil {
		return explainBuilt{}, err
	}
	label := logsExplainScopeLabelTR[logsExplainScopeService] + " · " + oneLineSample(f.Service, 60)
	d := s.buildLogDigest(ctx, f)
	if d.unavailable() {
		if !d.slow() {
			return explainBuilt{}, d.CurErr
		}
		return explainBuilt{Label: label, Unexplained: "Log arka ucu yavaş ya da erişilemez — özet çıkarılamadı."}, nil
	}
	if len(d.Cur.Groups) == 0 {
		return explainBuilt{Label: label, Unexplained: "Bu pencerede servisin logu yok."}, nil
	}
	b := newExplainBuilt(copilot.SystemPromptServiceLogSummary(), renderServiceLogSummaryTR(f.Service, d))
	b.Label, b.Service = label, f.Service
	b.Links = logsExplainPatternHrefs(p, digestPatternLinks(d, serviceLogsPatLinks))
	return b, nil
}
