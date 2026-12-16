package api

// chat_tool_examples.go — CoSRE araç dizisi örnekleri dilim 1: bellek havuzu,
// getirim ve gölge künyesi (docs/cosre/tool-sequence-examples-spec.md
// "Getirim"; operatör onayı 2026-12-16).
//
// Ayar cosre_conversation.toolExamples: off | shadow | on (varsayılan off).
//   - off: hiçbir şey okunmaz, künye ve istek bayt aynı.
//   - shadow: döngü-önce turunda getirim koşar; sonuç YALNIZ loop_stop
//     künyesine (ex / exsim / exfirst) yazılır. İstem DEĞİŞMEZ — off ile
//     istek baytı aynı (TestToolExamplesShadowSameRequestBytes pinler).
//   - on: dilim 2'ye (istem bloğu + A/B) kadar shadow ile aynı davranır.
//
// Tur yolunda CH sorgusu, embedding ya da LLM çağrısı YOK: havuz her pod'da
// 10 dk'da bir belleğe okunur (cfgRefresh; ayar off iken hiç okunmaz).
// Süzgeç sırası: (a) takım = kullanıcının takımı (takımsız → örnek yok; filo
// araması yok kuralı), (b) her adımın aracı bu turun kataloğunda ve argüman
// anahtarları güncel şemada (bayat örnek düşer), (c) gizli değil. Benzerlik:
// cosrelearn.QuestionTokens + Jaccard (yeniden sorma tespitinin aynı saf
// işlevleri), iki şablonlanmış soru üzerinde; aynı cevap sınıfı ve aynı skill
// kümesi +0,1. Eşik 0,35, en çok 2 örnek, aynı araç dizisi tekilleşir.
// Hiçbir yol modele özgü değildir (Qwen / gemma aynı kodu görür).
//
// Oylar (ai_feedback) okunmaz: votes_weak_test runtimeDirs ../api'yi tarar.

import (
	"context"
	"encoding/json"
	"io/fs"
	"log"
	"math"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot/evalset"
	"github.com/cilcenk/coremetry/internal/cosrelearn"
	"github.com/cilcenk/coremetry/internal/mcp"
)

const (
	// toolExampleRefresh — havuzun belleğe yeniden okunma aralığı.
	toolExampleRefresh = 10 * time.Minute
	// toolExampleThreshold — kabul edilen en düşük benzerlik puanı.
	toolExampleThreshold = 0.35
	// toolExampleBonus — aynı cevap sınıfı / aynı skill kümesi eki.
	toolExampleBonus = 0.1
	// toolExampleMax — tur başına en çok örnek (operatör kararı 4).
	toolExampleMax = 2
)

// toolExamplePool — bellek kopyası: takım → görünür örnekler (gizliler yok).
type toolExamplePool struct {
	byTeam map[string][]cosrelearn.ToolExample
}

var (
	toolExamplePoolCur  atomic.Pointer[toolExamplePool]
	toolExampleLastLoad atomic.Int64 // unix ns; 0 = hiç
)

// setToolExamplePool — SAF olmayan tek yazıcı: örnekleri takıma göre dizer.
func setToolExamplePool(exs []cosrelearn.ToolExample) {
	p := &toolExamplePool{byTeam: map[string][]cosrelearn.ToolExample{}}
	for _, e := range exs {
		t := strings.TrimSpace(e.Team)
		if e.Hidden || t == "" {
			continue
		}
		p.byTeam[t] = append(p.byTeam[t], e)
	}
	toolExamplePoolCur.Store(p)
}

func currentToolExamples(team string) []cosrelearn.ToolExample {
	p := toolExamplePoolCur.Load()
	if p == nil {
		return nil
	}
	return p.byTeam[strings.TrimSpace(team)]
}

// toolExamplesMode — ayarın geçerli değeri (bilinmeyen = off).
func toolExamplesMode() string {
	v := chstore.CurrentCosreConversation().ToolExamples
	if chstore.ValidCosreToolExamples(v) {
		return v
	}
	return chstore.CosreToolExamplesOff
}

type toolExampleRowsReader interface {
	ListCosreToolExampleRows(ctx context.Context) ([]chstore.SavedView, error)
}

// toolExampleRowsOf — test dikişi: depo (nil = yok).
var toolExampleRowsOf = func(s *Server) toolExampleRowsReader {
	if s == nil || s.store == nil {
		return nil
	}
	return s.store
}

// RefreshToolExamplePool — cfgRefresh kancası (30 sn'de bir çağrılır): ayar
// off iken okumaz; aksi halde son okumadan 10 dk geçtiyse havuzu yeniden
// okur. Okuma hatası son kopyayı korur.
func (s *Server) RefreshToolExamplePool(ctx context.Context) error {
	if toolExamplesMode() == chstore.CosreToolExamplesOff {
		return nil
	}
	if last := toolExampleLastLoad.Load(); last != 0 && time.Since(time.Unix(0, last)) < toolExampleRefresh {
		return nil
	}
	return s.loadToolExamplePool(ctx)
}

func (s *Server) loadToolExamplePool(ctx context.Context) error {
	st := toolExampleRowsOf(s)
	if st == nil {
		return nil
	}
	toolExampleLastLoad.Store(time.Now().UnixNano())
	rows, err := st.ListCosreToolExampleRows(ctx)
	if err != nil {
		return err
	}
	setToolExamplePool(cosrelearn.DecodeToolExampleRows(rows))
	return nil
}

// ── Getirim (SAF) ──────────────────────────────────────────────────────

// toolExampleQuery — turun getirim girdisi.
type toolExampleQuery struct {
	Question string // şablonlanmış soru
	Class    string
	Skills   []string
	// Catalog — bu turun araç evreni: ad → argüman anahtarları (nil küme =
	// şema bilinmiyor, anahtar denetlenmez).
	Catalog map[string]map[string]bool
}

type toolExampleHit struct {
	Ex    cosrelearn.ToolExample
	Score float64
}

// toolExampleFits — SAF: örneğin her adımı katalogda ve argüman anahtarları şemada mı.
func toolExampleFits(ex cosrelearn.ToolExample, catalog map[string]map[string]bool) bool {
	for _, st := range ex.Steps {
		props, ok := catalog[st.Tool]
		if !ok {
			return false
		}
		if props == nil {
			continue
		}
		for k := range st.Args {
			if !props[k] {
				return false
			}
		}
	}
	return true
}

func toolExampleSeq(ex cosrelearn.ToolExample) string {
	names := make([]string, len(ex.Steps))
	for i, st := range ex.Steps {
		names[i] = st.Tool
	}
	return strings.Join(names, ">")
}

func sameStringSet(a, b []string) bool {
	if len(a) == 0 || len(a) != len(b) {
		return false
	}
	x := append([]string(nil), a...)
	y := append([]string(nil), b...)
	sort.Strings(x)
	sort.Strings(y)
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

// pickToolExamples — SAF: takımın havuzu (çağıran süzer) + tur → en iyi ≤ 2
// örnek (puan azalan; eşitlikte yeni olan, sonra kimlik).
func pickToolExamples(pool []cosrelearn.ToolExample, q toolExampleQuery) []toolExampleHit {
	qt := cosrelearn.QuestionTokens(q.Question)
	if len(qt) == 0 {
		return nil
	}
	var hits []toolExampleHit
	for _, ex := range pool {
		if ex.Hidden || !toolExampleFits(ex, q.Catalog) {
			continue
		}
		et := make(map[string]bool, len(ex.Tokens))
		for _, w := range ex.Tokens {
			et[w] = true
		}
		sc := cosrelearn.TokenJaccard(qt, et)
		if q.Class != "" && ex.AnswerClass == q.Class {
			sc += toolExampleBonus
		}
		if sameStringSet(q.Skills, ex.Skills) {
			sc += toolExampleBonus
		}
		if sc < toolExampleThreshold {
			continue
		}
		hits = append(hits, toolExampleHit{Ex: ex, Score: sc})
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		if hits[i].Ex.At != hits[j].Ex.At {
			return hits[i].Ex.At > hits[j].Ex.At
		}
		return hits[i].Ex.ID < hits[j].Ex.ID
	})
	var out []toolExampleHit
	seen := map[string]bool{}
	for _, h := range hits {
		k := toolExampleSeq(h.Ex)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, h)
		if len(out) == toolExampleMax {
			break
		}
	}
	return out
}

// toolExampleCatalog — SAF: turun araç evreni → ad → şema özellik anahtarları.
func toolExampleCatalog(tools []mcp.Tool) map[string]map[string]bool {
	out := make(map[string]map[string]bool, len(tools))
	for _, t := range tools {
		var props map[string]bool
		if p, ok := t.InputSchema["properties"].(map[string]any); ok {
			props = make(map[string]bool, len(p))
			for k := range p {
				props[k] = true
			}
		}
		out[t.Name] = props
	}
	return out
}

// toolExampleScopeValues — SAF: kapsamın bilinen adları → yer tutucu
// (sorunun şablonlanması; havuzdaki soru argüman değerleriyle şablonlandı).
func toolExampleScopeValues(us userScope) map[string]string {
	out := map[string]string{}
	for _, svc := range us.Services {
		if svc = strings.TrimSpace(svc); svc != "" {
			out[svc] = "<servis>"
		}
	}
	if t := strings.TrimSpace(us.Team); t != "" {
		out[t] = "<takım>"
	}
	return out
}

// toolExampleNote — turun gölge kaydı (loop_stop künyesine iner).
type toolExampleNote struct {
	Ran   bool
	N     int
	Sim   int // en iyi puan, yüzde
	First string
}

// toolExamplesTeamSeam / toolExamplesObserve — yalnız test.
var (
	toolExamplesTeamSeam func() string
	toolExamplesObserve  func(toolExampleNote)
)

// toolExamplesShadow — döngü-önce turunda getirim (ayar off ya da kip kapalı
// iken boş not, hiçbir şey okunmaz). İsteme hiçbir şey eklemez.
func toolExamplesShadow(lf loopFirstTurn, question string, us userScope, tools []mcp.Tool, sk *skillTurn) toolExampleNote {
	if !lf.On || toolExamplesMode() == chstore.CosreToolExamplesOff {
		return toolExampleNote{}
	}
	team := us.Team
	if toolExamplesTeamSeam != nil {
		team = toolExamplesTeamSeam()
	}
	note := toolExampleNote{Ran: true}
	if pool := currentToolExamples(team); len(pool) > 0 && strings.TrimSpace(team) != "" {
		q := toolExampleQuery{Question: cosrelearn.TemplateQuestion(question, toolExampleScopeValues(us)),
			Class: string(answerClassHint(question, ChatContext{}, false)), Catalog: toolExampleCatalog(tools)}
		if sk != nil {
			q.Skills = append([]string(nil), sk.Active...)
		}
		if hits := pickToolExamples(pool, q); len(hits) > 0 {
			note.N = len(hits)
			note.Sim = int(math.Round(hits[0].Score * 100))
			note.First = hits[0].Ex.Steps[0].Tool
		}
	}
	if toolExamplesObserve != nil {
		toolExamplesObserve(note)
	}
	return note
}

// noteToolExamples — gölge notu loop_stop künyesine (boş not: dokunmaz).
func (x *chatExchange) noteToolExamples(n toolExampleNote) {
	if x == nil || !n.Ran {
		return
	}
	x.mu.Lock()
	x.loopShape.ExRan, x.loopShape.Ex, x.loopShape.ExSim, x.loopShape.ExFirst = true, n.N, n.Sim, n.First
	x.mu.Unlock()
}

// ── Gece kurucusu (api tarafı girdiler) ────────────────────────────────

// toolExampleBuildStore — gece kurucusunun deposu + api'nin okumaları.
type toolExampleBuildStore interface {
	cosrelearn.ToolExampleStore
	ListUsers(ctx context.Context) ([]chstore.User, error)
	ListSavedViews(ctx context.Context, ownerID, page string) ([]chstore.SavedView, error)
}

var toolExampleBuildStoreOf = func(s *Server) toolExampleBuildStore {
	if s == nil || s.store == nil {
		return nil
	}
	return s.store
}

// BuildToolExamplePool — gece kalite işinin günlük kancası (lider kilidi
// altında, aday vakalardan sonra). Ayar off iken havuz KURULMAZ (operatör
// shadow açınca ilk gece dolar). Hata günü yeniden koşturmaz.
func (s *Server) BuildToolExamplePool(ctx context.Context, now time.Time) (added, dropped int, err error) {
	if toolExamplesMode() == chstore.CosreToolExamplesOff {
		return 0, 0, nil
	}
	st := toolExampleBuildStoreOf(s)
	if st == nil {
		return 0, 0, nil
	}
	env, err := s.toolExampleEnv(ctx, st)
	if err != nil {
		return 0, 0, err
	}
	added, dropped, err = cosrelearn.RunToolExamplePool(ctx, st, env, now)
	if err == nil {
		toolExampleLastLoad.Store(0) // bu pod bir sonraki tikte yeniden okur
	}
	return added, dropped, err
}

func (s *Server) toolExampleEnv(ctx context.Context, st toolExampleBuildStore) (cosrelearn.ToolExampleEnv, error) {
	users, err := st.ListUsers(ctx)
	if err != nil {
		return cosrelearn.ToolExampleEnv{}, err
	}
	teams := make(map[string]string, len(users))
	for _, u := range users {
		if t := strings.TrimSpace(u.Team); t != "" {
			teams[u.ID] = t
		}
	}
	cands, err := st.ListSavedViews(ctx, "", chstore.EvalsetCandidatePage)
	if err != nil {
		return cosrelearn.ToolExampleEnv{}, err
	}
	excluded := map[string]bool{}
	for _, v := range cands {
		if c, ok := decodeEvalCandidate(v); ok {
			excluded[c.ExchangeID] = true
		}
	}
	return cosrelearn.ToolExampleEnv{UserTeams: teams, Excluded: excluded, EvalQuestions: embeddedEvalQuestionTokens(),
		Class:      func(q string) string { return string(answerClassHint(q, ChatContext{}, false)) },
		CatalogVer: s.version}, nil
}

var (
	evalQuestionTokensOnce sync.Once
	evalQuestionTokens     []map[string]bool
)

// embeddedEvalQuestionTokens — gömülü değerlendirme kümelerinin (tek tur,
// konuşma, gerçek, detay) bütün "user" soruları → kelime kümeleri (bir kez).
func embeddedEvalQuestionTokens() []map[string]bool {
	evalQuestionTokensOnce.Do(func() {
		var qs []string
		for _, fsys := range []fs.FS{evalset.FS, evalset.ConversationFS, evalset.RealFS, evalset.DetailFS} {
			qs = append(qs, evalUserQuestions(fsys)...)
		}
		for _, q := range qs {
			if t := cosrelearn.QuestionTokens(q); len(t) > 0 {
				evalQuestionTokens = append(evalQuestionTokens, t)
			}
		}
	})
	return evalQuestionTokens
}

// evalUserQuestions — fs içindeki bütün JSON dosyalarından "user" anahtarlı dizeler.
func evalUserQuestions(fsys fs.FS) []string {
	var out []string
	_ = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".json") {
			return nil
		}
		b, rerr := fs.ReadFile(fsys, p)
		if rerr != nil {
			return nil
		}
		out = append(out, jsonUserStrings(b)...)
		return nil
	})
	return out
}

// logToolExamplePool — kurucunun sonucu tek satır (main.go kancası).
func logToolExamplePool(added, dropped int, err error) {
	switch {
	case err != nil:
		log.Printf("[cosre-tool-examples] havuz: %v", err)
	case added > 0 || dropped > 0:
		log.Printf("[cosre-tool-examples] havuz: %d eklendi, %d düştü", added, dropped)
	}
}

// AfterQualityDay — gece kalite işinin gün kancası: aday vakalar, ardından
// araç dizisi örnekleri havuzu (main.go StartQualityJob'a verir).
func (s *Server) AfterQualityDay(ctx context.Context, day time.Time) (int, error) {
	n, err := s.WriteEvalsetCandidates(ctx, day)
	logToolExamplePool(s.BuildToolExamplePool(ctx, time.Now()))
	return n, err
}

// jsonUserStrings — SAF: JSON belgesindeki bütün "user" anahtarlı dize değerleri.
func jsonUserStrings(b []byte) []string {
	var root any
	if err := json.Unmarshal(b, &root); err != nil {
		return nil
	}
	var out []string
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, e := range x {
				if s, ok := e.(string); ok && k == "user" && strings.TrimSpace(s) != "" {
					out = append(out, s)
					continue
				}
				walk(e)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(root)
	return out
}
