package cosrelearn

// tool_examples.go — CoSRE araç dizisi örnekleri dilim 1: havuz kurucusu
// (docs/cosre/tool-sequence-examples-spec.md; operatör onayı 2026-12-16).
//
// Son 30 günün objektif olarak başarılı döngü-önce turlarının ARAÇ SIRASI
// (araç adı + şablonlanmış argüman şekli; veri değil) saved_views
// (page='cosre_tool_example') havuzuna yazılır. Havuza giriş otomatiktir,
// admin satır gizler (operatör kararı 1). Hakem kararı zorunlu değildir;
// ungrounded / judge_error düşer (karar 2). Model çağrısı yok.
//
// Uygunluk yalnız mevcut objektif sinyallerden: DetectFailedTurns gerekçesi
// yok (hata, boş, zaman aşımı, araç hatası, yalnız-netleştirme, yeniden sorma,
// şikâyet, doğrulama uyuşmazlığı, loop_stop round_cap/truncated/empty/
// deadline), no_evidence = 0, answer_chars > 0, ≥ 1 araç ve hepsi ok,
// loop_stop arg_bad = 0, şikâyet penceresi (10 dk) dolmuş, aday vaka kaynağı
// ya da gömülü değerlendirme sorusuna benzer (Jaccard ≥ 0,8) değil.
//
// Oylar (ai_feedback, 👍/👎) bu dosyaya GİRMEZ: kurucunun deposu
// (ToolExampleStore) oy okuyucusu taşımaz; tool_examples_test.go kaynağı
// tarayarak pinler (votes_weak_test emsali).
//
// Şablonlama: araç argümanlarındaki değerler (servis, pod, namespace, trace /
// span kimliği, sayı, zaman, serbest metin) yer tutucuya çevrilir ve AYNI
// değerler sorudan da aynı yer tutucuyla çıkar; range_s / limit gibi kapalı
// değerler ve kısa kapalı küme sözcükleri (sort=slowest) kalır. Araç çıktısı
// ve cevap metni saklanmaz.

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	// ToolExampleVersion — query_string JSON'unun sürümü.
	ToolExampleVersion = 1
	// ToolExampleWindow — kaynak tur penceresi ve satır ömrü.
	ToolExampleWindow = 30 * 24 * time.Hour
	// ToolExamplePoolMax — havuz tavanı (satır).
	ToolExamplePoolMax = 500
	// ToolExampleRowMaxBytes — tek satırın JSON tavanı.
	ToolExampleRowMaxBytes = 1024
	// ToolExampleStepsMax — örnek başına en çok adım.
	ToolExampleStepsMax = 6
	// ToolExampleIDPrefix — satır kimliği öneki.
	ToolExampleIDPrefix = "toolex-"
	// LoopFirstSurfaceRoute — döngü-önce turun yüzey rotası (api loopFirstRoute aynası; api testi pinler).
	LoopFirstSurfaceRoute = "loop_first"
	// toolExampleEvalSim — gömülü değerlendirme sorusuna bu benzerlikte soru havuza girmez.
	toolExampleEvalSim = 0.8
	// toolExampleQuestionMax — şablonlanmış sorunun rün tavanı.
	toolExampleQuestionMax = 200
	// toolExampleArgMax — şablonlanmış argüman değerinin bayt tavanı.
	toolExampleArgMax = 40
)

// ToolExampleStep — örneğin bir adımı: araç adı + şablonlanmış argümanlar.
type ToolExampleStep struct {
	Tool string            `json:"tool"`
	Args map[string]string `json:"args,omitempty"`
}

// ToolExample — havuz satırının gövdesi (saved_views.query_string).
type ToolExample struct {
	V           int               `json:"v"`
	ID          string            `json:"id"`
	Team        string            `json:"team"`
	QuestionTpl string            `json:"questionTpl"`
	Tokens      []string          `json:"tokens"`
	AnswerClass string            `json:"answerClass,omitempty"`
	Skills      []string          `json:"skills,omitempty"`
	Steps       []ToolExampleStep `json:"steps"`
	Model       string            `json:"model,omitempty"`
	CatalogVer  string            `json:"catalogVer,omitempty"`
	// At — kaynak turun anı (unix ms); BuiltAt — satırın yazıldığı an.
	At      int64 `json:"at"`
	BuiltAt int64 `json:"builtAt"`
	Hidden  bool  `json:"hidden,omitempty"`
	// FromEx — kaynak turda örnek getirimi bir şey buldu (loop_stop ex > 0);
	// kendini besleme tavanı (havuzun ≤ %50'si) bunu sayar.
	FromEx bool `json:"fromEx,omitempty"`
	// Grounded — hakem satırı vardı ve grounded dedi (A/B'de hakemli /
	// hakemsiz katkı ayrı raporlanır).
	Grounded bool `json:"grounded,omitempty"`
}

// ToolExampleRowID — SAF: kaynak exchange_id → satır kimliği (deterministik).
func ToolExampleRowID(exchangeID string) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(exchangeID))
	return fmt.Sprintf("%s%016x", ToolExampleIDPrefix, h.Sum64())
}

// ToolExampleRow — SAF: örnek → saved_views satırı (tavan aşımı hata).
func ToolExampleRow(ex ToolExample) (chstore.SavedView, error) {
	raw, err := json.Marshal(ex)
	if err != nil {
		return chstore.SavedView{}, err
	}
	if len(raw) > ToolExampleRowMaxBytes {
		return chstore.SavedView{}, fmt.Errorf("tool example: %d B > %d B", len(raw), ToolExampleRowMaxBytes)
	}
	return chstore.SavedView{ID: ex.ID, Name: chstore.CosreToolExampleRowName, Page: chstore.CosreToolExamplePage,
		QueryString: string(raw), CreatedAt: ex.At * int64(time.Millisecond)}, nil
}

// DecodeToolExample — SAF: satır → örnek (başka sayfa / tombstone / bozuk / sürüm dışı → ok=false).
func DecodeToolExample(v chstore.SavedView) (ToolExample, bool) {
	if v.Page != chstore.CosreToolExamplePage || v.OwnerID != "" || v.Name == "" {
		return ToolExample{}, false
	}
	var ex ToolExample
	if err := json.Unmarshal([]byte(v.QueryString), &ex); err != nil || ex.V != ToolExampleVersion || ex.ID != v.ID || len(ex.Steps) == 0 {
		return ToolExample{}, false
	}
	return ex, true
}

// ── Şablonlama ─────────────────────────────────────────────────────────

// toolExampleMetaTools — örneğe girmeyen araçlar: yükleme / geri okuma
// yardımcıları adım değildir (örnek load_skill turunu öğretmesin).
var toolExampleMetaTools = map[string]bool{"load_skill": true, "read_stored_result": true}

// toolExamplePlaceholders — anahtar → yer tutucu (anahtar küçük harfle).
var toolExamplePlaceholders = map[string]string{
	"service": "<servis>", "service_name": "<servis>", "services": "<servis>", "svc": "<servis>",
	"name": "<servis>", "entity": "<servis>", "target": "<servis>", "from_service": "<servis>",
	"to_service": "<servis>", "caller": "<servis>", "callee": "<servis>", "peer": "<servis>",
	"pod": "<pod>", "pod_name": "<pod>", "pods": "<pod>",
	"namespace": "<namespace>", "ns": "<namespace>",
	"trace_id": "<trace_id>", "traceid": "<trace_id>", "trace": "<trace_id>",
	"span_id": "<span_id>",
	"env":     "<ortam>", "environment": "<ortam>",
	"team": "<takım>",
	"host": "<host>", "host_name": "<host>", "node": "<host>",
	"cluster":   "<cluster>",
	"operation": "<operasyon>", "endpoint": "<operasyon>", "route": "<operasyon>", "op": "<operasyon>", "http_route": "<operasyon>",
	"query": "<metin>", "q": "<metin>", "text": "<metin>", "pattern": "<metin>", "search": "<metin>",
	"message": "<metin>", "filter": "<metin>", "keyword": "<metin>", "contains": "<metin>",
	"metric": "<metrik>", "metric_name": "<metrik>",
	"from": "<zaman>", "to": "<zaman>", "start": "<zaman>", "end": "<zaman>", "since": "<zaman>",
	"until": "<zaman>", "at": "<zaman>", "time": "<zaman>", "from_ms": "<zaman>", "to_ms": "<zaman>",
	"start_ms": "<zaman>", "end_ms": "<zaman>", "anchor": "<zaman>",
}

// toolExampleKeepNum — değeri olduğu gibi kalan sayısal anahtarlar (kapalı pencere / tavan).
var toolExampleKeepNum = map[string]bool{"range_s": true, "limit": true, "top": true, "top_n": true,
	"window_s": true, "step_s": true, "minutes": true, "hours": true, "days": true, "k": true}

// toolExampleKeepEnum — kısa kapalı küme sözcüğü taşıyan anahtarlar (sort=slowest).
var toolExampleKeepEnum = map[string]bool{"sort": true, "order": true, "kind": true, "status": true,
	"level": true, "severity": true, "mode": true, "type": true, "by": true, "group_by": true,
	"direction": true, "unit": true, "agg": true, "aggregate": true, "stat": true, "signal": true,
	"skill": true, "source": true, "scope": true, "view": true, "format": true}

var (
	toolExampleEnumRe = regexp.MustCompile(`^[a-z0-9_.-]{1,24}$`)
	toolExampleHexRe  = regexp.MustCompile(`(?i)\b[0-9a-f]{16,64}\b`)
)

// toolExamplePlaceholderFor — SAF: anahtar → dize değerinin yer tutucusu.
func toolExamplePlaceholderFor(key string) string {
	k := strings.ToLower(key)
	if p, ok := toolExamplePlaceholders[k]; ok {
		return p
	}
	if k == "id" || strings.HasSuffix(k, "_id") || strings.HasSuffix(k, "_ids") {
		return "<kimlik>"
	}
	return "<değer>"
}

// templateArgs — SAF: argüman JSON'u → şablonlanmış anahtar/değer + sorudan
// çıkarılacak değerler (değer → yer tutucu). Nesne olmayan / bozuk JSON ok=false.
func templateArgs(raw string, seen map[string]string) (map[string]string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, true
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return nil, false
	}
	if len(m) == 0 {
		return nil, true
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = templateArgValue(k, v, seen)
	}
	return out, true
}

func templateArgValue(key string, v any, seen map[string]string) string {
	lk := strings.ToLower(key)
	switch x := v.(type) {
	case nil:
		return "null"
	case bool:
		return strconv.FormatBool(x)
	case float64:
		s := strconv.FormatFloat(x, 'f', -1, 64)
		if toolExampleKeepNum[lk] {
			return s
		}
		p := "<sayı>"
		if toolExamplePlaceholders[lk] == "<zaman>" {
			p = "<zaman>"
		}
		seen[s] = p
		return p
	case string:
		if toolExampleKeepEnum[lk] && toolExampleEnumRe.MatchString(x) {
			return x
		}
		if toolExampleKeepNum[lk] {
			if _, err := strconv.ParseFloat(x, 64); err == nil {
				return x
			}
		}
		p := toolExamplePlaceholderFor(key)
		if strings.TrimSpace(x) != "" {
			seen[x] = p
		}
		return p
	case []any:
		p := toolExamplePlaceholderFor(key)
		for _, e := range x {
			if s, ok := e.(string); ok && strings.TrimSpace(s) != "" {
				seen[s] = p
			}
		}
		return "[" + p + "]"
	default:
		return "<nesne>"
	}
}

// TemplateQuestion — SAF: sorudaki bilinen değerleri (uzundan kısaya,
// harf duyarsız) yer tutucuyla değiştirir; 16+ hane onaltılık kimlik
// <trace_id> olur. Tek satır, rün tavanlı.
func TemplateQuestion(q string, values map[string]string) string {
	keys := make([]string, 0, len(values))
	for v := range values {
		if utf8.RuneCountInString(strings.TrimSpace(v)) >= 2 {
			keys = append(keys, v)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if len(keys[i]) != len(keys[j]) {
			return len(keys[i]) > len(keys[j])
		}
		return keys[i] < keys[j]
	})
	for _, v := range keys {
		re, err := regexp.Compile(`(?i)` + regexp.QuoteMeta(strings.TrimSpace(v)))
		if err != nil {
			continue
		}
		q = re.ReplaceAllLiteralString(q, values[v])
	}
	q = toolExampleHexRe.ReplaceAllString(q, "<trace_id>")
	q = strings.Join(strings.Fields(q), " ")
	if utf8.RuneCountInString(q) > toolExampleQuestionMax {
		q = string([]rune(q)[:toolExampleQuestionMax])
	}
	return q
}

// TemplateTurn — SAF: soru + turun araçları → şablonlanmış soru ve adımlar.
// Meta araçlar atlanır, ardışık özdeş adım tekilleşir; adım yoksa, argüman
// JSON'u bozuksa ya da tavandan uzunsa ok=false (yarım dizi örnek değildir).
func TemplateTurn(question string, tools []chstore.CosreTool) (string, []ToolExampleStep, bool) {
	seen := map[string]string{}
	var steps []ToolExampleStep
	for _, t := range tools {
		if toolExampleMetaTools[t.Name] || t.Name == "" {
			continue
		}
		args, ok := templateArgs(t.Args, seen)
		if !ok {
			return "", nil, false
		}
		for k, v := range args {
			if len(v) > toolExampleArgMax {
				args[k] = v[:toolExampleArgMax]
			}
		}
		st := ToolExampleStep{Tool: t.Name, Args: args}
		if n := len(steps); n > 0 && sameStep(steps[n-1], st) {
			continue
		}
		steps = append(steps, st)
	}
	if len(steps) == 0 || len(steps) > ToolExampleStepsMax {
		return "", nil, false
	}
	return TemplateQuestion(question, seen), steps, true
}

func sameStep(a, b ToolExampleStep) bool {
	if a.Tool != b.Tool || len(a.Args) != len(b.Args) {
		return false
	}
	for k, v := range a.Args {
		if b.Args[k] != v {
			return false
		}
	}
	return true
}

// ToolExampleTokens — SAF: şablonlanmış soru → sıralı benzerlik kelimeleri
// (QuestionTokens; yeniden sorma tespitinin aynı saf işlevi).
func ToolExampleTokens(q string) []string {
	set := QuestionTokens(q)
	out := make([]string, 0, len(set))
	for w := range set {
		out = append(out, w)
	}
	sort.Strings(out)
	return out
}

// TokenJaccard — SAF: iki kelime kümesinin Jaccard benzerliği.
func TokenJaccard(a, b map[string]bool) float64 { return jaccard(a, b) }

// ── Uygunluk ───────────────────────────────────────────────────────────

// Uygunluk gerekçeleri (tablo testi her birini tek başına sınar).
const (
	ToolExNotLoopFirst = "not_loop_first"
	ToolExSettling     = "settling"
	ToolExFailed       = "failed"
	ToolExNoEvidence   = "no_evidence"
	ToolExEmptyAnswer  = "empty_answer"
	ToolExNoTools      = "no_tools"
	ToolExToolNotOK    = "tool_not_ok"
	ToolExArgBad       = "arg_bad"
	ToolExVerdict      = "verdict"
	ToolExEvalLeak     = "eval_leak"
	ToolExNoTeam       = "no_team"
	ToolExShape        = "shape"
)

// ToolExampleInput — tek turun uygunluk girdisi.
type ToolExampleInput struct {
	Row      chstore.CosreInteraction
	Failed   []string   // DetectFailedTurns gerekçeleri
	Loop     *LoopShape // loop_stop künyesi (yoksa nil)
	Verdict  string     // hakem kararı ("" = hakemsiz)
	Excluded bool       // aday vaka kaynağı
	Team     string     // kullanıcının kayıt anındaki takımı
}

// ToolExampleEnv — kurucunun dış girdileri (api doldurur).
type ToolExampleEnv struct {
	// UserTeams — user_id → users.team.
	UserTeams map[string]string
	// Excluded — aday vaka kaynağı exchange_id'leri (eval sızıntısı).
	Excluded map[string]bool
	// EvalQuestions — gömülü değerlendirme sorularının kelime kümeleri.
	EvalQuestions []map[string]bool
	// Class — soru → cevap sınıfı (api answerClassHint; nil = sınıf yok).
	Class func(q string) string
	// CatalogVer — yazım anının katalog sürümü (bilgi; süzgeç her turda).
	CatalogVer string
}

func isLoopFirstSurface(surface string) bool {
	return strings.Contains(surface, "/"+LoopFirstSurfaceRoute)
}

// ToolExampleIneligible — SAF: turun havuza girmeme gerekçesi ("" = uygun).
// Oy girdisi YOK (imza bunu taşır).
func ToolExampleIneligible(in ToolExampleInput, evalQs []map[string]bool, now time.Time) string {
	r := in.Row
	switch {
	case !isLoopFirstSurface(r.Surface):
		return ToolExNotLoopFirst
	case now.Sub(turnEnd(r)) < ComplaintWindow:
		return ToolExSettling
	case len(in.Failed) > 0:
		return ToolExFailed
	case r.NoEvidence:
		return ToolExNoEvidence
	case r.EmptyAnswer || r.AnswerChars == 0:
		return ToolExEmptyAnswer
	case len(r.Tools) == 0:
		return ToolExNoTools
	}
	for _, t := range r.Tools {
		if !t.OK {
			return ToolExToolNotOK
		}
	}
	if in.Loop != nil && in.Loop.ArgBad > 0 {
		return ToolExArgBad
	}
	if in.Verdict == "ungrounded" || in.Verdict == "judge_error" {
		return ToolExVerdict
	}
	if in.Excluded {
		return ToolExEvalLeak
	}
	q := QuestionTokens(r.Question)
	for _, e := range evalQs {
		if jaccard(q, e) >= toolExampleEvalSim {
			return ToolExEvalLeak
		}
	}
	if strings.TrimSpace(in.Team) == "" {
		return ToolExNoTeam
	}
	return ""
}

// BuildToolExample — SAF: uygun tur → havuz satırı (şablon / tavan dışı ok=false).
func BuildToolExample(in ToolExampleInput, env ToolExampleEnv, now time.Time) (ToolExample, bool) {
	q, steps, ok := TemplateTurn(in.Row.Question, in.Row.Tools)
	if !ok || q == "" {
		return ToolExample{}, false
	}
	ex := ToolExample{V: ToolExampleVersion, ID: ToolExampleRowID(in.Row.ExchangeID), Team: strings.TrimSpace(in.Team),
		QuestionTpl: q, Tokens: ToolExampleTokens(q), Steps: steps, Model: in.Row.Model, CatalogVer: env.CatalogVer,
		At: in.Row.CreatedAt.UnixMilli(), BuiltAt: now.UnixMilli(), Grounded: in.Verdict == "grounded"}
	if len(ex.Tokens) == 0 {
		return ToolExample{}, false
	}
	if env.Class != nil {
		ex.AnswerClass = env.Class(in.Row.Question)
	}
	if in.Loop != nil {
		ex.FromEx = in.Loop.Ex > 0
		ex.Skills = loopJoinKnown(in.Loop.Skills, func(s string) bool { return loopSkillsKnown[s] }, len(loopSkillsKnown))
		sort.Strings(ex.Skills)
	}
	if _, err := ToolExampleRow(ex); err != nil {
		return ToolExample{}, false
	}
	return ex, true
}

// ToolExamplePlan — gece koşusunun yazım planı.
type ToolExamplePlan struct {
	Add  []ToolExample // yeni satırlar
	Drop []ToolExample // tombstone (pencere dışı ya da tavan)
}

// PlanToolExamplePool — SAF: pencerenin turları + sinyaller + hakem + mevcut
// havuz → yazım planı. Mevcut satır (gizli dahil) yeniden yazılmaz; pencere
// dışına düşen ve tavana sığmayan satır düşer. Tavan: en yeni 500; örnekli
// turdan gelen satır (FromEx) örneksizlerden fazla olamaz (≤ %50).
func PlanToolExamplePool(rows []chstore.CosreInteraction, sigs []chstore.CosreSignal, verdicts map[string]string,
	existing []ToolExample, env ToolExampleEnv, now time.Time) ToolExamplePlan {
	failed := map[string][]string{}
	for _, f := range DetectFailedTurns(rows, sigs) {
		failed[f.ExchangeID] = f.Reasons
	}
	loops := map[string]*LoopShape{}
	for _, g := range sigs {
		if g.Kind == SigLoopStop {
			l := ParseLoopStopDetail(g.Detail)
			loops[g.ExchangeID] = &l
		}
	}
	have := map[string]ToolExample{}
	for _, e := range existing {
		have[e.ID] = e
	}
	var fresh []ToolExample
	for _, r := range rows {
		in := ToolExampleInput{Row: r, Failed: failed[r.ExchangeID], Loop: loops[r.ExchangeID],
			Verdict: verdicts[r.ExchangeID], Excluded: env.Excluded[r.ExchangeID], Team: env.UserTeams[r.UserID]}
		if ToolExampleIneligible(in, env.EvalQuestions, now) != "" {
			continue
		}
		if _, ok := have[ToolExampleRowID(r.ExchangeID)]; ok {
			continue
		}
		if ex, ok := BuildToolExample(in, env, now); ok {
			have[ex.ID] = ex
			fresh = append(fresh, ex)
		}
	}
	cut := now.Add(-ToolExampleWindow).UnixMilli()
	var nonEx, withEx []ToolExample
	for _, e := range have {
		if e.At < cut {
			continue
		}
		if e.FromEx {
			withEx = append(withEx, e)
		} else {
			nonEx = append(nonEx, e)
		}
	}
	newestFirst(nonEx)
	newestFirst(withEx)
	nKeep := min(len(nonEx), ToolExamplePoolMax)
	exKeep := min(len(withEx), nKeep, ToolExamplePoolMax-nKeep)
	keep := map[string]bool{}
	for _, e := range nonEx[:nKeep] {
		keep[e.ID] = true
	}
	for _, e := range withEx[:exKeep] {
		keep[e.ID] = true
	}
	var plan ToolExamplePlan
	for _, e := range fresh {
		if keep[e.ID] {
			plan.Add = append(plan.Add, e)
		}
	}
	for _, e := range existing {
		if !keep[e.ID] {
			plan.Drop = append(plan.Drop, e)
		}
	}
	newestFirst(plan.Add)
	newestFirst(plan.Drop)
	return plan
}

func newestFirst(xs []ToolExample) {
	sort.SliceStable(xs, func(i, j int) bool {
		if xs[i].At != xs[j].At {
			return xs[i].At > xs[j].At
		}
		return xs[i].ID < xs[j].ID
	})
}

// ── G/Ç ────────────────────────────────────────────────────────────────

// ToolExampleStore — kurucunun G/Ç yüzeyi (*chstore.Store karşılar). Oy
// okuyucusu BİLEREK yok.
type ToolExampleStore interface {
	ListCosreToolExampleSources(ctx context.Context, from, to time.Time) ([]chstore.CosreInteraction, error)
	ListCosreSignals(ctx context.Context, from, to time.Time) ([]chstore.CosreSignal, error)
	CosreGroundingVerdicts(ctx context.Context, from, to time.Time) (map[string]string, error)
	ListCosreToolExampleRows(ctx context.Context) ([]chstore.SavedView, error)
	UpsertCosreToolExampleRows(ctx context.Context, rows []chstore.SavedView) error
}

// DecodeToolExampleRows — SAF: satırlar → geçerli örnekler (en yeni önce).
func DecodeToolExampleRows(rows []chstore.SavedView) []ToolExample {
	out := make([]ToolExample, 0, len(rows))
	for _, v := range rows {
		if ex, ok := DecodeToolExample(v); ok {
			out = append(out, ex)
		}
	}
	newestFirst(out)
	return out
}

// RunToolExamplePool — havuzu kurar: 30 günün turları + sinyalleri + hakem
// kararları okunur, plan tek INSERT ile yazılır. Yeniden koşmak güvenli
// (deterministik kimlik, mevcut satır yeniden yazılmaz). Gece kalite işinin
// kancası çağırır (lider kilidi altında).
func RunToolExamplePool(ctx context.Context, st ToolExampleStore, env ToolExampleEnv, now time.Time) (added, dropped int, err error) {
	from := now.Add(-ToolExampleWindow)
	rows, err := st.ListCosreToolExampleSources(ctx, from, now)
	if err != nil {
		return 0, 0, err
	}
	sigs, err := st.ListCosreSignals(ctx, from, now.Add(time.Hour))
	if err != nil {
		return 0, 0, err
	}
	verdicts, err := st.CosreGroundingVerdicts(ctx, from, now.Add(time.Hour))
	if err != nil {
		return 0, 0, err // hakem okunamadı → ungrounded bilinmez; havuz bu gece değişmez
	}
	cur, err := st.ListCosreToolExampleRows(ctx)
	if err != nil {
		return 0, 0, err
	}
	plan := PlanToolExamplePool(rows, sigs, verdicts, DecodeToolExampleRows(cur), env, now)
	var out []chstore.SavedView
	for _, ex := range plan.Add {
		v, err := ToolExampleRow(ex)
		if err != nil {
			continue
		}
		out = append(out, v)
	}
	for _, ex := range plan.Drop {
		v, err := ToolExampleRow(ex)
		if err != nil {
			continue
		}
		v.Name = "" // tombstone
		out = append(out, v)
	}
	if err := st.UpsertCosreToolExampleRows(ctx, out); err != nil {
		return 0, 0, err
	}
	return len(plan.Add), len(plan.Drop), nil
}
