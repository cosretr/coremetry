package api

// cosre_failed_turn_replay.go — replay dilim 1 (operatör onayı 2026-12-05),
// adım 3: başarısız tur kuyruğundaki bir turu BUGÜNÜN yapısı ve modeliyle
// yeniden koşar; araçlar canlı arka uca değil o gün kaydedilen sonuca gider.
//
//	POST /api/ai/failed-turns/replay   admin + requireCopilot, audit ai.failed_turns.replay
//	     {"exchangeIds": [...≤50], "repeats": 1..3 (varsayılan 3),
//	      "noise": bool, "seed": ≥0 (0 = sabit varsayılan)}   // replay dilim 2 (v0.10.2581)
//
// noise=true: her tur gürültüsüz koluna ek olarak gürültülü kolda da aynı
// sayıda koşar (cosre_failed_turn_noise.go); özet iki kolun geçme sayısını ve
// ayrışmasını ayrı verir, tohum özete ve audit'e yazılır.
//
// Koşu mevcut değerlendirme koşusudur (ai_eval_runs, defter evalJobs, 409
// kapısı, arka plan goroutine'i, ilerleme yazımı) — yüzey listesi ["replay"]:
// Değerlendirme ekranı onu diğer koşularla listeler, sonuç ayrı tabloya
// gitmez. Neden yeni koşucu değil: tek koşu yuvası (yerel model iki koşuyu
// aynı anda taşımaz), aynı kayıt ve aynı iptal ucu.
//
// Vaka: konuşma kipinin tek turu (runEvalConvTurn — gerçek v2 handler'ı)
// + kayıt modu (ai_evalset_replay_stubs.go). Geçmiş = aynı konuşmanın önceki
// turlarının soru + cevabı; kapsam = turun servis / trace / sayfa / problem /
// ortam / aralık alanları. Her tur her yapılandırılmış profilde (varsayılan
// önce) `repeats` kez koşar.
//
// Yerel kural: kayıtlı araç sonuçları üretim verisidir — profillerden biri
// "Yerel (self-hosted)" değilse koşu açılmaz (gece koşusunun kapısı,
// evalDailyNonLocalProfiles; burada BÜTÜN profiller ulaşılır sayılır).
//
// Geçme kuralı yalnız sabit kurallar (model hakemi yok): turun kayıtlı,
// makinece denetlenebilir gerekçesi (replayGradable) yeniden koşuda
// gözlenmezse GEÇER, gözlenirse KALIR. Gözlem canlı dedektörün aynı saf
// fonksiyonlarıyla (cosrelearn.TurnFailReasons + LoopStopReasons +
// doğrulayıcı uyuşmazlığı). Yalnız reask / complaint_followup taşıyan tur
// "derecelendirilemez" (ayrı sayaç). Kullanıcı oyları hiçbir yerde okunmaz.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	agentctx "github.com/cilcenk/coremetry/internal/ai/agent/context"
	"github.com/cilcenk/coremetry/internal/ai/evalrubric"
	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/cosrelearn"
)

const (
	// replayTurnsMax — istek başına tur tavanı (koşu ≤ 50 × 3 × profil).
	replayTurnsMax = 50
	// replayRepeatsMax / replayRepeatsDefault — tur başına tekrar.
	replayRepeatsMax     = 3
	replayRepeatsDefault = 3
	// replaySurface — koşunun yüzey listesindeki set adı (Değerlendirme ekranı).
	replaySurface = "replay"
	// replayLookback — turun aranacağı pencere (tablo TTL'i).
	replayLookback = 180 * 24 * time.Hour
	// replayHistoryMax — geçmişin en çok mesajı (son N).
	replayHistoryMax = 20
	// replayConvLookback — konuşmanın önceki turlarının aranacağı geri pay.
	replayConvLookback = 7 * 24 * time.Hour
)

// Tur kararları.
const (
	replayPass        = "pass"
	replayFail        = "fail"
	replayNotGradable = "not_gradable"
)

// replayStore — G/Ç dikişi (sunucuda *chstore.Store).
type replayStore interface {
	CosreReplayTurns(ctx context.Context, ids []string, from, to time.Time) ([]chstore.CosreInteraction, error)
	CosreReplayConversations(ctx context.Context, convIDs []string, from, to time.Time) ([]chstore.CosreInteraction, error)
	// CosreReplayNoisePool — replay dilim 2: gürültü havuzu (yalnız noise=true).
	CosreReplayNoisePool(ctx context.Context, from, to time.Time, limit int) ([]chstore.CosreInteraction, error)
	ListCosreSignals(ctx context.Context, from, to time.Time) ([]chstore.CosreSignal, error)
}

var replayStoreFor = func(s *Server) replayStore {
	if s == nil || s.store == nil {
		return nil
	}
	return s.store
}

// evalReplayMeta — replay vakasının girdisi (evalCase.replay; fikstürden gelmez).
type evalReplayMeta struct {
	ExchangeID string
	Repeat     int
	History    []copilot.ChatMessage
	Reasons    []string // turun kayıtlı bütün gerekçeleri
	Gradable   []string // makinece denetlenebilir olanlar
	Lossy      bool
	// Kapsam — turun isteğindeki alanlar (yoksa boş).
	Service, Trace, Env string
	RangeS, ToMs        int64
	Page                *agentctx.PageContext
	// Gürültü — replay dilim 2: gürültülü kol mu, tohum, planlanan parça.
	Noisy     bool
	NoiseSeed int64
	NoisePlan int
}

// evalReplayCase — vakanın replay sonucu (ai_eval_runs.cases).
type evalReplayCase struct {
	ExchangeID  string   `json:"exchangeId"`
	Repeat      int      `json:"repeat"`
	Verdict     string   `json:"verdict"`
	Reasons     []string `json:"reasons"`
	Gradable    []string `json:"gradable"`
	Observed    []string `json:"observed"`
	Recurred    []string `json:"recurred,omitempty"`
	Lossy       bool     `json:"lossy,omitempty"`
	Calls       int      `json:"calls"`
	Divergences int      `json:"divergences"`
	// replay dilim 2 — gürültülü kol: tohum ve modele giden gürültü parçası.
	Noisy bool  `json:"noisy,omitempty"`
	Seed  int64 `json:"seed,omitempty"`
	Noise int   `json:"noise,omitempty"`
}

// evalReplayArm — replay dilim 2: tur × profil satırının gürültülü kolu.
type evalReplayArm struct {
	Verdict     string `json:"verdict"`
	Runs        int    `json:"runs"`
	Pass        int    `json:"pass"`
	Fail        int    `json:"fail"`
	NotGradable int    `json:"notGradable"`
	Calls       int    `json:"calls"`
	Divergences int    `json:"divergences"`
	Noise       int    `json:"noise"`
}

// evalReplayNoiseSummary — replay dilim 2: koşunun gürültülü kolu (sayaçlar
// koşu düzeyinde; Seed koşunun tohumu; Noise modele giden parça toplamı).
type evalReplayNoiseSummary struct {
	Seed           int64   `json:"seed"`
	Pass           int     `json:"pass"`
	Fail           int     `json:"fail"`
	NotGradable    int     `json:"notGradable"`
	Calls          int     `json:"calls"`
	Divergences    int     `json:"divergences"`
	DivergenceRate float64 `json:"divergenceRate"`
	Noise          int     `json:"noise"`
}

// evalReplayTurn — tur × profil satırı (tekrarların toplamı).
type evalReplayTurn struct {
	ExchangeID  string `json:"exchangeId"`
	Profile     string `json:"profile"`
	Verdict     string `json:"verdict"`
	Runs        int    `json:"runs"`
	Pass        int    `json:"pass"`
	Fail        int    `json:"fail"`
	NotGradable int    `json:"notGradable"`
	Lossy       bool   `json:"lossy,omitempty"`
	Calls       int    `json:"calls"`
	Divergences int    `json:"divergences"`
	// Noise — replay dilim 2: aynı tur × profilin gürültülü kolu (nil = gürültüsüz koşu).
	Noise *evalReplayArm `json:"noise,omitempty"`
}

// evalReplaySummary — koşunun replay özeti (ai_eval_runs.summary blob'u).
// Sayaçlar KOŞU (tur × profil × tekrar) düzeyinde; Lossy farklı tur sayısı.
// replay dilim 2: üst sayaçlar yalnız GÜRÜLTÜSÜZ kol; gürültülü kol Noise'ta.
type evalReplaySummary struct {
	Pass           int              `json:"pass"`
	Fail           int              `json:"fail"`
	NotGradable    int              `json:"notGradable"`
	Lossy          int              `json:"lossy"`
	Calls          int              `json:"calls"`
	Divergences    int              `json:"divergences"`
	DivergenceRate float64          `json:"divergenceRate"`
	Turns          []evalReplayTurn `json:"turns"`
	// Noise — replay dilim 2: gürültülü kol (nil = gürültü istenmedi).
	Noise *evalReplayNoiseSummary `json:"noise,omitempty"`
}

// ── Saf parçalar ────────────────────────────────────────────────────────

// replayNormRequest — SAF: kimlikler (kırpılmış, tekil, sıralı) ve tekrar.
func replayNormRequest(ids []string, repeats int) ([]string, int, error) {
	if repeats == 0 {
		repeats = replayRepeatsDefault
	}
	if repeats < 1 || repeats > replayRepeatsMax {
		return nil, 0, fmt.Errorf("repeats 1..%d olmalı", replayRepeatsMax)
	}
	seen := map[string]bool{}
	var out []string
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		if len(id) > aiFeedbackMaxIDLen {
			return nil, 0, errors.New("exchangeId çok uzun")
		}
		seen[id] = true
		out = append(out, id)
	}
	if len(out) == 0 {
		return nil, 0, errors.New("exchangeIds gerekli")
	}
	if len(out) > replayTurnsMax {
		return nil, 0, fmt.Errorf("en çok %d tur", replayTurnsMax)
	}
	return out, repeats, nil
}

// replayNoiseSeedOf — SAF (replay dilim 2): istek tohumu; 0 / yok = sabit
// varsayılan, negatif reddedilir (tohum koşuya ve audit'e yazılır).
func replayNoiseSeedOf(seed int64) (int64, error) {
	if seed < 0 {
		return 0, errors.New("seed ≥ 0 olmalı")
	}
	if seed == 0 {
		return replayNoiseSeedDefault, nil
	}
	return seed, nil
}

// replayProfileOrder — SAF: bütün profiller, varsayılan önce, sonra
// yapılandırma sırası.
func replayProfileOrder(profiles []copilot.ModelProfile, defaultID string) []string {
	var out []string
	for _, p := range profiles {
		if p.ID == defaultID {
			out = append(out, p.ID)
		}
	}
	for _, p := range profiles {
		if p.ID != defaultID {
			out = append(out, p.ID)
		}
	}
	return out
}

// replayNonLocalProfiles — SAF: yerel olmayan profiller (boş = koşabilir).
// Gece koşusunun kapısı (evalDailyNonLocalProfiles), bütün profiller
// ulaşılır sayılarak: replay her profili koşar.
func replayNonLocalProfiles(profiles []copilot.ModelProfile, defaultID string) []string {
	all := make(map[string]string, len(profiles))
	for _, p := range profiles {
		all[p.ID] = p.ID
	}
	return evalDailyNonLocalProfiles(profiles, defaultID, all, true)
}

// replayNotGradableReasons — yeniden koşuda gözlenemeyen gerekçeler: sonraki
// KULLANICI mesajından doğarlar (yeniden sorma / şikâyet).
var replayNotGradableReasons = map[string]bool{cosrelearn.FailReask: true, cosrelearn.FailComplaint: true}

// replayGradable — SAF: makinece denetlenebilir gerekçeler (FailReasons sırası).
func replayGradable(reasons []string) []string {
	set := map[string]bool{}
	for _, r := range reasons {
		set[r] = true
	}
	var out []string
	for _, r := range cosrelearn.FailReasons {
		if set[r] && !replayNotGradableReasons[r] {
			out = append(out, r)
		}
	}
	return out
}

// replayObservedReasons — SAF: yeniden koşunun gözlenen gerekçeleri — canlı
// dedektörün aynı kuralları: tur satırı (TurnFailReasons: durum, hata metni,
// boş cevap, araç hatası / zaman aşımı, netleştirme kademesi) + loop_stop
// künyesi (tur / çağrı / token tavanı, bağlam taşması, kesik, metinsiz, süre
// tavanı) + doğrulayıcı uyuşmazlığı.
func replayObservedReasons(o evalAgentOutcome, verifyMismatch int) []string {
	row := chstore.CosreInteraction{Tier: o.Tier, Status: o.Status, ErrorMsg: o.ErrMsg, Tools: o.Tools,
		EmptyAnswer: strings.TrimSpace(o.Answer) == ""}
	if row.Status == "" {
		row.Status = "ok"
	}
	set := map[string]bool{}
	for _, r := range cosrelearn.TurnFailReasons(row) {
		set[r] = true
	}
	for _, r := range cosrelearn.LoopStopReasons(o.LoopStop) {
		set[r] = true
	}
	if verifyMismatch > 0 {
		set[cosrelearn.FailVerifyMismatch] = true
	}
	var out []string
	for _, r := range cosrelearn.FailReasons {
		if set[r] {
			out = append(out, r)
		}
	}
	return out
}

// replayVerdictOf — SAF: kayıtlı derecelendirilebilir gerekçelerden biri
// gözlendiyse fail (tekrarlayanlarla), hiçbiri gözlenmediyse pass; kayıtlı
// derecelendirilebilir gerekçe yoksa not_gradable.
func replayVerdictOf(gradable, observed []string) (string, []string) {
	if len(gradable) == 0 {
		return replayNotGradable, nil
	}
	seen := map[string]bool{}
	for _, r := range observed {
		seen[r] = true
	}
	var rec []string
	for _, r := range gradable {
		if seen[r] {
			rec = append(rec, r)
		}
	}
	if len(rec) > 0 {
		return replayFail, rec
	}
	return replayPass, nil
}

// replayLossy — SAF: kayıtlı başarılı bir sonuç gerçek boyundan (tool_bytes)
// kısa VE modelin tavanının izin verdiğinden kısa VE modelin kırpma notunu
// taşımıyorsa kayıp: model o gün kayıttan fazlasını gördü (eski 4 KiB
// önizleme satırları). Bytes 0 = bilinmiyor, kayıp sayılmaz.
func replayLossy(tools []chstore.CosreTool) bool {
	for _, t := range tools {
		if !t.OK || t.Bytes == 0 {
			continue
		}
		n := len(t.Output)
		if n < int(t.Bytes) && n < cosreToolOutputMax && !strings.Contains(t.Output, cosreModelTruncMarker) {
			return true
		}
	}
	return false
}

// replayRecordedCalls — SAF: turun araçları → sıralı kayıtlar. Atlanan
// (yürütülmeyen) çağrılar kayıt değildir; hatalı çağrı hata olarak döner.
// Araçsız tur boş (nil değil) liste: kayıt modu açık, her çağrı ayrışır.
func replayRecordedCalls(tools []chstore.CosreTool) []evalRecordedCall {
	out := []evalRecordedCall{}
	for _, t := range tools {
		if !t.OK && t.Error == "skipped" {
			continue
		}
		c := evalRecordedCall{Name: t.Name}
		if a := strings.TrimSpace(t.Args); a != "" {
			c.Args = json.RawMessage(a)
		}
		if t.OK {
			c.Result = t.Output
		} else {
			c.Err = t.Error
		}
		out = append(out, c)
	}
	return out
}

// replayHistoryOf — SAF: aynı konuşmanın turdan ÖNCEKİ turları → istemci
// geçmişi (soru, varsa cevap), son replayHistoryMax mesaj.
func replayHistoryOf(target chstore.CosreInteraction, rows []chstore.CosreInteraction) []copilot.ChatMessage {
	if target.ConversationID == "" {
		return nil
	}
	var prior []chstore.CosreInteraction
	for _, r := range rows {
		if r.ConversationID != target.ConversationID || r.ExchangeID == target.ExchangeID || !r.CreatedAt.Before(target.CreatedAt) {
			continue
		}
		prior = append(prior, r)
	}
	sort.SliceStable(prior, func(i, j int) bool { return prior[i].CreatedAt.Before(prior[j].CreatedAt) })
	var out []copilot.ChatMessage
	for _, r := range prior {
		if q := strings.TrimSpace(r.Question); q != "" {
			out = append(out, copilot.ChatMessage{Role: "user", Text: q})
		}
		if a := strings.TrimSpace(r.Answer); a != "" {
			out = append(out, copilot.ChatMessage{Role: "assistant", Text: a})
		}
	}
	if len(out) > replayHistoryMax {
		out = out[len(out)-replayHistoryMax:]
	}
	return out
}

// replayCaseOf — SAF: tur + gerekçeler + geçmiş → plan vakası (konuşma kipi,
// tek tur, kayıt modu). Doğrulayıcı uyuşmazlığı gerekçesi varsa tur gölge
// doğrulamayla koşar (gözlenebilsin; canlı ayar kapalı olsa da).
func replayCaseOf(r chstore.CosreInteraction, reasons []string, history []copilot.ChatMessage, repeat int) evalCase {
	meta := &evalReplayMeta{
		ExchangeID: r.ExchangeID, Repeat: repeat, History: history,
		Reasons: append([]string{}, reasons...), Gradable: replayGradable(reasons), Lossy: replayLossy(r.Tools),
		Service: r.Service, Trace: r.TraceID, Env: r.Env, RangeS: int64(r.RangeS), ToMs: r.RangeToMs,
	}
	if r.Page != "" || r.ProblemID != "" || r.ExceptionID != "" {
		meta.Page = &agentctx.PageContext{Page: r.Page, ProblemID: r.ProblemID, ExceptionID: r.ExceptionID, Service: r.Service, TraceID: r.TraceID}
	}
	c := evalCase{
		ID: fmt.Sprintf("%s#%d", r.ExchangeID, repeat), Surface: evalConversationSurface, Mode: evalModeConversation,
		Why:    "replay: " + strings.Join(reasons, ","),
		Turns:  []evalConvFixtureTurn{{User: r.Question, Recorded: replayRecordedCalls(r.Tools)}},
		replay: meta,
	}
	for _, g := range meta.Gradable {
		if g == cosrelearn.FailVerifyMismatch {
			c.Verification = chstore.CosreVerifyShadow
		}
	}
	c.expectRaw, _ = json.Marshal(map[string]any{"replay": map[string]any{"reasons": meta.Reasons, "gradable": meta.Gradable}})
	return c
}

// replayNoisyCaseOf — SAF (replay dilim 2): aynı turun gürültülü kolu —
// kayıtlı çağrılara havuzdan, tohumla seçilmiş başka turların sonuçları.
// Kimlik "<tur>#<tekrar>~noise" (gürültüsüz kolla çakışmaz).
func replayNoisyCaseOf(r chstore.CosreInteraction, reasons []string, history []copilot.ChatMessage, repeat int, pool []replayNoiseItem, seed int64) evalCase {
	c := replayCaseOf(r, reasons, history, repeat)
	calls, n := replayNoiseFor(r, c.Turns[0].Recorded, pool, seed, repeat)
	c.Turns = []evalConvFixtureTurn{{User: c.Turns[0].User, Recorded: calls}}
	meta := *c.replay
	meta.Noisy, meta.NoiseSeed, meta.NoisePlan = true, seed, n
	c.replay = &meta
	c.ID += "~noise"
	c.Why += " (gürültülü)"
	return c
}

// evalReplaySummaryOf — SAF: koşunun replay vakalarından özet (nil = yok).
// Tur satırı: tur × profil, ilk görülme sırasıyla; karar herhangi bir tekrar
// kaldıysa fail, hepsi geçtiyse pass, aksi not_gradable.
func evalReplaySummaryOf(cases []evalCaseResult) *evalReplaySummary {
	var s *evalReplaySummary
	idx := map[string]int{}
	lossy := map[string]bool{}
	for _, c := range cases {
		rp := c.Replay
		if rp == nil {
			continue
		}
		if s == nil {
			s = &evalReplaySummary{Turns: []evalReplayTurn{}}
		}
		key := rp.ExchangeID + "@" + c.ProfileID
		i, ok := idx[key]
		if !ok {
			i = len(s.Turns)
			idx[key] = i
			s.Turns = append(s.Turns, evalReplayTurn{ExchangeID: rp.ExchangeID, Profile: c.ProfileID})
		}
		if rp.Noisy { // replay dilim 2 — gürültülü kol ayrı sayılır
			replayFoldNoisy(s, &s.Turns[i], rp)
			continue
		}
		t := &s.Turns[i]
		t.Runs++
		t.Calls += rp.Calls
		t.Divergences += rp.Divergences
		t.Lossy = t.Lossy || rp.Lossy
		switch rp.Verdict {
		case replayPass:
			s.Pass++
			t.Pass++
		case replayFail:
			s.Fail++
			t.Fail++
		default:
			s.NotGradable++
			t.NotGradable++
		}
		s.Calls += rp.Calls
		s.Divergences += rp.Divergences
		if rp.Lossy {
			lossy[rp.ExchangeID] = true
		}
	}
	if s == nil {
		return nil
	}
	s.Lossy = len(lossy)
	if s.Calls > 0 {
		s.DivergenceRate = float64(s.Divergences) / float64(s.Calls)
	}
	if n := s.Noise; n != nil && n.Calls > 0 {
		n.DivergenceRate = float64(n.Divergences) / float64(n.Calls)
	}
	for i := range s.Turns {
		t := &s.Turns[i]
		t.Verdict = replayArmVerdict(t.Pass, t.Fail)
		if t.Noise != nil {
			t.Noise.Verdict = replayArmVerdict(t.Noise.Pass, t.Noise.Fail)
		}
	}
	return s
}

// replayArmVerdict — SAF: herhangi bir tekrar kaldıysa fail, hepsi geçtiyse
// pass, aksi not_gradable.
func replayArmVerdict(pass, fail int) string {
	switch {
	case fail > 0:
		return replayFail
	case pass > 0:
		return replayPass
	}
	return replayNotGradable
}

// replayFoldNoisy — replay dilim 2: gürültülü vakayı özetin ve tur satırının
// gürültülü koluna ekler.
func replayFoldNoisy(s *evalReplaySummary, t *evalReplayTurn, rp *evalReplayCase) {
	if s.Noise == nil {
		s.Noise = &evalReplayNoiseSummary{Seed: rp.Seed}
	}
	if t.Noise == nil {
		t.Noise = &evalReplayArm{}
	}
	n, a := s.Noise, t.Noise
	a.Runs++
	a.Calls += rp.Calls
	a.Divergences += rp.Divergences
	a.Noise += rp.Noise
	n.Calls += rp.Calls
	n.Divergences += rp.Divergences
	n.Noise += rp.Noise
	switch rp.Verdict {
	case replayPass:
		n.Pass++
		a.Pass++
	case replayFail:
		n.Fail++
		a.Fail++
	default:
		n.NotGradable++
		a.NotGradable++
	}
}

// ── Koşucu ──────────────────────────────────────────────────────────────

// runEvalReplayCase — replay vakasının tek turu: kayıt modu, gerçek handler,
// geçme kuralı. Puanlama yapısal beklenti DEĞİL (vaka beklenti taşımaz):
// yalnız gerekçenin tekrarı.
func (s *Server) runEvalReplayCase(ctx context.Context, job *evalJob, c evalCase) evalCaseOutcome {
	out := evalCaseOutcome{User: evalConvTranscriptUsers(c), Mode: evalModeConversation}
	if s == nil || s.copilot == nil || c.replay == nil || len(c.Turns) != 1 {
		out.Skipped, out.SkipReason = true, "CoSRE yapılandırılmamış"
		return out
	}
	t0 := time.Now()
	var state ChatContext
	convID := "replay-" + job.row.ID + "-" + c.ID
	tr, err := s.runEvalConvTurn(ctx, job, c, 0, c.Turns[0], c.replay.History, &state, convID, nil)
	verdict, recurred := replayVerdictOf(c.replay.Gradable, tr.replayObserved)
	rp := &evalReplayCase{
		ExchangeID: c.replay.ExchangeID, Repeat: c.replay.Repeat, Verdict: verdict,
		Reasons: c.replay.Reasons, Gradable: orEmpty(c.replay.Gradable), Observed: orEmpty(tr.replayObserved), Recurred: recurred,
		Lossy: c.replay.Lossy, Calls: tr.replayCalls, Divergences: tr.replayMiss,
	}
	if c.replay.Noisy { // replay dilim 2
		rp.Noisy, rp.Seed, rp.Noise = true, c.replay.NoiseSeed, tr.replayNoise
	}
	tr.Fails = []string{}
	for _, r := range recurred {
		tr.Fails = append(tr.Fails, "gerekçe tekrarladı: "+r)
	}
	tr.OK = verdict == replayPass
	answer := tr.Answer
	tr.Answer, tr.AnswerTruncated = evalTruncate(tr.Answer, evalConvAnswerMax)
	out.Turns = []evalConvTurnResult{tr}
	out.Toolset, out.LoopPath = tr.Toolset, tr.LoopPath
	out.Answer = evalConvTranscript(c, []string{answer})
	out.Err = err
	out.LatencyMs = time.Since(t0).Milliseconds()
	out.Replay = rp
	switch verdict {
	case replayFail:
		out.Fails = append([]string{}, tr.Fails...)
	case replayNotGradable:
		out.Skipped, out.SkipReason = true, "derecelendirilemez: yalnız reask / complaint_followup"
	}
	in := evalrubric.Input{Answer: answer, Err: err, ExpectTurkish: true}
	out.Rubric = evalrubric.Score(in)
	return out
}

func orEmpty(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

// replayTurnReasons — G/Ç: turların kayıtlı gerekçeleri (canlı liste ile
// aynı dedektör: konuşmaların satırları + penceredeki sinyaller).
func replayTurnReasons(ctx context.Context, st replayStore, targets, conv []chstore.CosreInteraction) (map[string][]string, error) {
	if len(targets) == 0 {
		return map[string][]string{}, nil
	}
	from, to := targets[0].CreatedAt, targets[0].CreatedAt
	for _, r := range targets {
		if r.CreatedAt.Before(from) {
			from = r.CreatedAt
		}
		if r.CreatedAt.After(to) {
			to = r.CreatedAt
		}
	}
	sigs, err := st.ListCosreSignals(ctx, from.Add(-time.Minute), to.Add(cosrelearn.ComplaintWindow+cosrelearn.FailedTurnSettle))
	if err != nil {
		return nil, err
	}
	rows := append([]chstore.CosreInteraction{}, conv...)
	have := map[string]bool{}
	for _, r := range conv {
		have[r.ExchangeID] = true
	}
	for _, r := range targets {
		if !have[r.ExchangeID] {
			rows = append(rows, r)
		}
	}
	out := map[string][]string{}
	for _, ft := range cosrelearn.DetectFailedTurns(rows, sigs) {
		out[ft.ExchangeID] = ft.Reasons
	}
	return out, nil
}

// ── Uç ──────────────────────────────────────────────────────────────────

func (s *Server) replayFailedTurns(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ExchangeIDs []string `json:"exchangeIds"`
		Repeats     int      `json:"repeats"`
		// replay dilim 2 — Noise: gürültüsüz koluna ek olarak gürültülü kol;
		// Seed: 0 = sabit varsayılan.
		Noise bool  `json:"noise"`
		Seed  int64 `json:"seed"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		writeJSONError(w, http.StatusBadRequest, "geçersiz JSON: "+err.Error())
		return
	}
	ids, repeats, err := replayNormRequest(in.ExchangeIDs, in.Repeats)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	seed, err := replayNoiseSeedOf(in.Seed)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	profiles, defaultID, _ := s.copilot.ProfilesSnapshot()
	if bad := replayNonLocalProfiles(profiles, defaultID); len(bad) > 0 {
		writeJSONError(w, http.StatusBadRequest, "replay yalnız yerel (self-hosted) modellerle koşar — kayıtlı araç sonuçları üretim verisidir; yerel işaretli olmayan profil: "+strings.Join(bad, ", "))
		return
	}
	uid, email, role := "", "", ""
	if c := auth.FromContext(r.Context()); c != nil {
		uid, email, role = c.UserID, c.Email, c.Role
	}
	order := replayProfileOrder(profiles, defaultID)
	for _, p := range order {
		if err := s.copilot.CheckProfileAccess(p, role); err != nil {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("profil %q kullanılamıyor: %v", p, err))
			return
		}
	}
	st := replayStoreFor(s)
	if st == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "depolama yok")
		return
	}
	now := time.Now()
	ctx := r.Context()
	found, err := st.CosreReplayTurns(ctx, ids, now.Add(-replayLookback), now.Add(time.Minute))
	if err != nil {
		writeErr(w, err)
		return
	}
	byID := map[string]chstore.CosreInteraction{}
	for _, t := range found {
		if _, dup := byID[t.ExchangeID]; !dup {
			byID[t.ExchangeID] = t
		}
	}
	var targets []chstore.CosreInteraction
	var missing []string
	for _, id := range ids {
		if t, ok := byID[id]; ok {
			targets = append(targets, t)
		} else {
			missing = append(missing, id)
		}
	}
	if len(targets) == 0 {
		writeJSONError(w, http.StatusNotFound, "tur bulunamadı")
		return
	}
	convSet := map[string]bool{}
	var convIDs []string
	from, to := targets[0].CreatedAt, targets[0].CreatedAt
	for _, t := range targets {
		if t.ConversationID != "" && !convSet[t.ConversationID] {
			convSet[t.ConversationID] = true
			convIDs = append(convIDs, t.ConversationID)
		}
		if t.CreatedAt.Before(from) {
			from = t.CreatedAt
		}
		if t.CreatedAt.After(to) {
			to = t.CreatedAt
		}
	}
	conv, err := st.CosreReplayConversations(ctx, convIDs, from.Add(-replayConvLookback), to.Add(cosrelearn.ComplaintWindow+time.Minute))
	if err != nil {
		writeErr(w, err)
		return
	}
	reasons, err := replayTurnReasons(ctx, st, targets, conv)
	if err != nil {
		writeErr(w, err)
		return
	}
	var pool []replayNoiseItem
	if in.Noise { // replay dilim 2 — havuz hedef turlardan ÖNCEKİ pencereden (sonradan gelen satır havuzu değiştirmez)
		rows, perr := st.CosreReplayNoisePool(ctx, from.Add(-replayNoiseLookback), to, replayNoisePoolRows)
		if perr != nil {
			writeErr(w, perr)
			return
		}
		pool = replayNoisePoolOf(rows)
	}
	var base []evalCase
	lossy, notGradable, noisePlan := 0, 0, 0
	for _, t := range targets {
		rs := reasons[t.ExchangeID]
		hist := replayHistoryOf(t, conv)
		for k := 1; k <= repeats; k++ {
			base = append(base, replayCaseOf(t, rs, hist, k))
		}
		for k := 1; in.Noise && k <= repeats; k++ {
			nc := replayNoisyCaseOf(t, rs, hist, k, pool, seed)
			noisePlan += nc.replay.NoisePlan
			base = append(base, nc)
		}
		if replayLossy(t.Tools) {
			lossy++
		}
		if len(replayGradable(rs)) == 0 {
			notGradable++
		}
	}
	cases := evalExpandProfiles(base, order) // profil × vaka, varsayılan önce; tek profilde kimlik aynen

	startedBy := email
	if startedBy == "" {
		startedBy = uid
	}
	nowUTC := now.UTC()
	pid, _, _, model, _ := s.evalProfileFor("")
	row := chstore.EvalRun{
		ID: newEvalRunID(nowUTC), StartedAt: nowUTC, UpdatedAt: nowUTC, Status: evalStatusRunning,
		StartedBy: startedBy, AppVersion: s.evalAppVersion(), PromptVersion: copilot.PromptVersion(),
		Model: model, ProfileID: pid, Surfaces: []string{replaySurface}, Total: uint32(len(cases)),
		Path: chstore.EvalRunPathV2,
	}
	if sum := evalJobs.current(); sum != nil {
		writeEvalConflict(w, *sum)
		return
	}
	est := evalRunStoreFor(s)
	if est != nil {
		if latest, lerr := est.ListEvalRuns(ctx, 1); lerr != nil {
			log.Printf("[replay] çapraz-pod kontrolü okunamadı: %v", lerr)
		} else if len(latest) == 1 && evalRunBlocksStart(latest[0], nowUTC) && !evalJobs.isLast(latest[0].ID) {
			writeEvalConflict(w, evalSummaryFromRow(latest[0], nowUTC, false))
			return
		}
	}
	evalJobs.mu.Lock()
	if cur := evalJobs.running; cur != nil {
		sum := cur.summaryLocked()
		evalJobs.mu.Unlock()
		writeEvalConflict(w, sum)
		return
	}
	runCtx, cancel := context.WithCancel(context.Background())
	deadline := evalRunDeadlineFor(cases)
	runCtx, release := context.WithTimeout(runCtx, deadline)
	job := &evalJob{row: row, plan: cases, cancel: cancel, deadline: deadline, userID: uid, userEmail: email, userRole: role,
		toolset: s.evalRunToolset(cases, "")}
	evalJobs.running = job
	sum := job.summaryLocked()
	first := job.rowLocked(false)
	evalJobs.mu.Unlock()

	_ = s.persistEvalRun(est, first)
	noiseNote := "noise=off"
	if in.Noise {
		noiseNote = fmt.Sprintf("noise=on seed=%d pool=%d planned=%d", seed, len(pool), noisePlan)
	}
	s.audit(r, "ai.failed_turns.replay", "ai_evalset", row.ID,
		fmt.Sprintf("turns=%d repeats=%d profiles=%s cases=%d lossy=%d not_gradable=%d missing=%d %s",
			len(targets), repeats, strings.Join(order, ","), len(cases), lossy, notGradable, len(missing), noiseNote))
	go s.runEvalJob(runCtx, func() { release(); cancel() }, job, est)
	if missing == nil {
		missing = []string{}
	}
	resp := map[string]any{"run": sum, "missing": missing, "lossy": lossy, "notGradable": notGradable}
	if in.Noise {
		resp["noise"] = map[string]any{"seed": seed, "pool": len(pool), "planned": noisePlan}
	}
	writeEvalJSONStatus(w, http.StatusAccepted, resp)
}
