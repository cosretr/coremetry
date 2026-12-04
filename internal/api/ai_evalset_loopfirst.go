package api

// ai_evalset_loopfirst.go — v0.10.2496 (docs/cosre/loop-first-audit.md
// Bölüm 6 ve dilim 2): döngü-önce ölçüm seti ve kullanım alanı karnesi.
//
//	GET /api/ai/evalset/runs/{id}/loop-first-scorecard   admin · text/markdown ek dosya
//
// Yalnız DEĞERLENDİRME: ürün yolu değişmez. Mevcut konuşma kipi düzeneğini
// genişletir (ai_evalset_conversation.go): vaka alanı `useCase` (kapalı küme,
// yükleyici doğrular), tur beklentisi `clarify` (none | one), tur ölçümü
// `firstEventMs` (ilk istemci-görünür olay) ve useCase taşıyan vakanın tur
// kararları (evalConvScore). Karne koşunun saklı vaka sonuçlarından SAF olarak
// hesaplanır (akıcılık raporuyla aynı okuma yolu); koşu yoksa sayı yoktur.
//
// Set gömülüdür (conversation/loopfirst.json) ve YALNIZ koşu isteğinde
// `"conversationSet":"loopfirst"` ile koşar: "tümü" koşusu, günlük koşu ve
// mevcut akıcılık koşusu (ChatConversation, set alanı boş) onu içermez.
// Oy ve triage düğmeleri vaka etiketi üretmez; etiket yalnız fikstürden.

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/ai/evalrubric"
	"github.com/cilcenk/coremetry/internal/auth"
)

func (s *Server) registerAIEvalsetLoopFirstRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/ai/evalset/runs/{id}/loop-first-scorecard", auth.RequireRole(auth.RoleAdmin, s.getAIEvalsetLoopFirstScorecard))
}

// evalConvSetLoopFirst — koşu isteğinin conversationSet değeri; evalLoopFirstFile
// setin gömülü dosyası.
const (
	evalConvSetLoopFirst = "loopfirst"
	evalLoopFirstFile    = "loopfirst.json"
)

// evalUseCases — kullanım alanlarının KAPALI kümesi, karne sırasıyla.
var evalUseCases = []struct{ ID, Label string }{
	{"servis_sagligi", "Servis sağlığı"},
	{"kok_neden", "Kök neden"},
	{"trace_log_arama", "Trace ve log arama"},
	{"takip_sorusu", "Takip sorusu"},
	{"bilgi_getirme", "Bilgi getirme (wiki/belge)"},
	{"belirsiz_soru", "Belirsiz soru"},
}

// Netleştirme beklentileri.
const (
	evalClarifyNone = "none"
	evalClarifyOne  = "one"
)

func evalUseCaseLabel(id string) (string, bool) {
	for _, u := range evalUseCases {
		if u.ID == id {
			return u.Label, true
		}
	}
	return "", false
}

// evalValidateLoopFirst — SAF: yükleyicinin useCase / clarify denetimi.
// loopfirst.json vakası useCase taşımak zorundadır; clarify "one" veri
// okuması gerektirmez (anyOfCalls ile birlikte verilemez).
func evalValidateLoopFirst(c evalCase) error {
	if c.UseCase != "" {
		if _, ok := evalUseCaseLabel(c.UseCase); !ok {
			return fmt.Errorf("useCase %q kapalı kümede değil", c.UseCase)
		}
	} else if c.file == evalLoopFirstFile {
		return fmt.Errorf("useCase zorunlu (%s)", evalLoopFirstFile)
	}
	for i, t := range c.Turns {
		switch t.Expect.Clarify {
		case "", evalClarifyNone:
		case evalClarifyOne:
			if len(t.Expect.AnyOfCalls) > 0 {
				return fmt.Errorf("tur %d: clarify \"one\" ile anyOfCalls birlikte", i+1)
			}
		default:
			return fmt.Errorf("tur %d: clarify %q (none | one)", i+1, t.Expect.Clarify)
		}
	}
	return nil
}

// evalConvSetFiles — v0.10.2553: adlı setlerin gömülü dosyaları.
var evalConvSetFiles = map[string]string{evalConvSetLoopFirst: evalLoopFirstFile, evalConvSetAbstain: evalAbstainFile}

// evalConvFilterSet — SAF: konuşma kümesinin seçilen seti. "" = mevcut
// konuşma kümesi (adlı setlerin dosyaları HARİÇ — akıcılık koşusu
// değişmez); "loopfirst" = yalnız döngü-önce seti; "abstain" (v0.10.2553)
// = yalnız çekimserlik seti.
func evalConvFilterSet(conv []evalCase, set string) ([]evalCase, error) {
	set = strings.TrimSpace(set)
	want, named := evalConvSetFiles[set]
	if set != "" && !named {
		return nil, fmt.Errorf("conversationSet boş, %q ya da %q olmalı", evalConvSetLoopFirst, evalConvSetAbstain)
	}
	var out []evalCase
	for _, c := range conv {
		inNamed := false
		for _, f := range evalConvSetFiles {
			inNamed = inNamed || c.file == f
		}
		if (set == "" && !inNamed) || (set != "" && c.file == want) {
			out = append(out, c)
		}
	}
	return out, nil
}

// evalConvClarifyFail — SAF: netleştirme beklentisinin ihlali ("" = yok).
// Sayaç akıcılık ölçütününkidir (FluencyOf.EndsWithQuestion, Questions).
func evalConvClarifyFail(want, answer string) string {
	switch want {
	case evalClarifyNone:
		if evalrubric.FluencyOf(answer).EndsWithQuestion {
			return "gereksiz soru: cevap kullanıcıya soruyla bitti"
		}
	case evalClarifyOne:
		if n := evalrubric.Questions(answer); n != 1 || !evalrubric.FluencyOf(answer).EndsWithQuestion {
			return fmt.Sprintf("netleştirme: tam bir soruyla bitmeli (soru %d)", n)
		}
	}
	return ""
}

// evalConvScore — döngü-önce karnesinin tur kararları. nil alan = turda o
// beklenti yok (paydaya girmez).
type evalConvScore struct {
	// Tool — anyOfCalls / forbiddenCalls / noCalls / maxCalls tuttu mu.
	Tool *bool `json:"tool,omitempty"`
	// Args — argsContain / entity / notEntity / window tuttu mu.
	Args *bool `json:"args,omitempty"`
	// Followup — takip ya da düzeltme turunda (sınıf followup | correction)
	// bağlam doğru devralındı mı: Args varsa o, yoksa Tool.
	Followup *bool `json:"followup,omitempty"`
	// Clarify / ClarifyOK — turun netleştirme beklentisi ve tutup tutmadığı
	// (cevap boşsa nil).
	Clarify   string `json:"clarify,omitempty"`
	ClarifyOK *bool  `json:"clarifyOk,omitempty"`
	// Abstain / AbstainOK — v0.10.2553: çekimserlik beklentisi ve tutup
	// tutmadığı (cevap boşsa nil; ai_evalset_abstain.go).
	Abstain   string `json:"abstain,omitempty"`
	AbstainOK *bool  `json:"abstainOk,omitempty"`
}

// evalConvScoreOf — SAF: tur kararları. Denetimler scoreEvalConvTurn'ün
// kendisidir (beklentinin ilgili alt kümesiyle, cevapsız kopya üzerinde) —
// karne ile yapısal ihlal listesi aynı kuralla sayar.
func evalConvScoreOf(e evalConvExpect, tr evalConvTurnResult, now time.Time, loc *time.Location) *evalConvScore {
	bare := tr
	bare.Answer = ""
	check := func(sub evalConvExpect) *bool {
		ok := len(scoreEvalConvTurn(sub, bare, "", now, loc)) == 0
		return &ok
	}
	sc := &evalConvScore{Clarify: e.Clarify}
	// v0.10.2506 — bu yolda uygulanamayan anyOfCalls paydaya girmez.
	anyOf := len(e.AnyOfCalls) > 0 && evalConvToolNA(e, tr) == ""
	if anyOf || len(e.ForbiddenCalls) > 0 || e.NoCalls || e.MaxCalls != nil {
		sc.Tool = check(evalConvExpect{AnyOfCalls: e.AnyOfCalls, ForbiddenCalls: e.ForbiddenCalls, NoCalls: e.NoCalls, MaxCalls: e.MaxCalls})
	}
	if len(e.ArgsContain) > 0 || e.Entity != "" || len(e.NotEntity) > 0 || e.Window != "" {
		sc.Args = check(evalConvExpect{ArgsContain: e.ArgsContain, Entity: e.Entity, NotEntity: e.NotEntity, Window: e.Window})
	}
	if e.Class == "followup" || e.Class == "correction" {
		if sc.Args != nil {
			sc.Followup = sc.Args
		} else {
			sc.Followup = sc.Tool
		}
	}
	if e.Clarify != "" && strings.TrimSpace(tr.Answer) != "" {
		ok := evalConvClarifyFail(e.Clarify, tr.Answer) == ""
		sc.ClarifyOK = &ok
	}
	if e.Abstain != "" && strings.TrimSpace(tr.Answer) != "" { // v0.10.2553
		ok := evalConvAbstainFail(e.Abstain, tr.Answer) == ""
		sc.Abstain, sc.AbstainOK = e.Abstain, &ok
	}
	return sc
}

// ── Karne (SAF) ─────────────────────────────────────────────────────────

// evalScorecardAgg — bir karne satırının toplamı (kullanım alanı × profil).
type evalScorecardAgg struct {
	Turns, Answered       int
	ToolOK, ToolN         int
	ArgsOK, ArgsN         int
	FollowOK, FollowN     int
	AskBad, AskN          int // clarify none: soruyla biten / denetlenen
	OneOK, OneN           int // clarify one: tam bir soru / denetlenen
	VerFlag, VerN         int // doğrulayıcı uyuşmazlık saydı / doğrulama koştu
	Sentences, ModelCalls int
	InTok, OutTok         int64
	FirstEv, TTFT         []int64
}

func evalCountBool(b *bool, ok, n *int) {
	if b == nil {
		return
	}
	*n++
	if *b {
		*ok++
	}
}

func (a *evalScorecardAgg) add(t evalConvTurnResult) {
	a.Turns++
	if sc := t.Score; sc != nil {
		evalCountBool(sc.Tool, &a.ToolOK, &a.ToolN)
		evalCountBool(sc.Args, &a.ArgsOK, &a.ArgsN)
		evalCountBool(sc.Followup, &a.FollowOK, &a.FollowN)
		if sc.ClarifyOK != nil {
			switch sc.Clarify {
			case evalClarifyNone:
				a.AskN++
				if !*sc.ClarifyOK {
					a.AskBad++
				}
			case evalClarifyOne:
				evalCountBool(sc.ClarifyOK, &a.OneOK, &a.OneN)
			}
		}
	}
	if t.Verify != nil {
		a.VerN++
		if t.Verify.Mismatch > 0 {
			a.VerFlag++
		}
	}
	if t.FirstEventMs > 0 {
		a.FirstEv = append(a.FirstEv, t.FirstEventMs)
	}
	if t.TTFTMs > 0 {
		a.TTFT = append(a.TTFT, int64(t.TTFTMs))
	}
	if strings.TrimSpace(t.Answer) == "" {
		return
	}
	a.Answered++
	a.Sentences += evalrubric.Sentences(t.Answer)
	a.ModelCalls += t.ModelCalls
	a.InTok += int64(t.InputTokens)
	a.OutTok += int64(t.OutputTokens)
}

// evalScorecardRow — karne satırı: kullanım alanı ("" = toplam) × profil.
type evalScorecardRow struct {
	UseCase, Profile string
	Agg              *evalScorecardAgg
}

// evalLoopFirstCases — SAF: koşunun useCase taşıyan, atlanmamış konuşma vakaları.
func evalLoopFirstCases(cases []evalCaseResult) []evalCaseResult {
	var out []evalCaseResult
	for _, c := range cases {
		if c.Mode == evalModeConversation && c.UseCase != "" && !c.Skipped {
			out = append(out, c)
		}
	}
	return out
}

// evalScorecardRows — SAF: satırlar kapalı kümenin sırasıyla (yalnız koşuda
// görülen kullanım alanları), her birinde profiller koşu sırasıyla; sonda
// profil başına toplam satırı.
func evalScorecardRows(cases []evalCaseResult) []evalScorecardRow {
	lf := evalLoopFirstCases(cases)
	profiles := evalFluencyProfiles(lf)
	cell := map[[2]string]*evalScorecardAgg{}
	total := map[string]*evalScorecardAgg{}
	for _, p := range profiles {
		total[p] = &evalScorecardAgg{}
	}
	for _, c := range lf {
		k := [2]string{c.UseCase, c.ProfileID}
		if cell[k] == nil {
			cell[k] = &evalScorecardAgg{}
		}
		for _, t := range c.Turns {
			cell[k].add(t)
			total[c.ProfileID].add(t)
		}
	}
	var rows []evalScorecardRow
	for _, u := range evalUseCases {
		for _, p := range profiles {
			if a := cell[[2]string{u.ID, p}]; a != nil {
				rows = append(rows, evalScorecardRow{UseCase: u.ID, Profile: p, Agg: a})
			}
		}
	}
	for _, p := range profiles {
		rows = append(rows, evalScorecardRow{Profile: p, Agg: total[p]})
	}
	return rows
}

// evalRatioCell — "%83 (5/6)"; payda 0 = "—".
func evalRatioCell(n, d int) string {
	if d == 0 {
		return "—"
	}
	return fmt.Sprintf("%s (%d/%d)", evalPct(n, d), n, d)
}

// evalP50 — SAF: alt orta değer (n çiftse küçük olan); boş = 0, false.
func evalP50(xs []int64) (int64, bool) {
	if len(xs) == 0 {
		return 0, false
	}
	s := append([]int64(nil), xs...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	return s[(len(s)-1)/2], true
}

func evalP50Cell(xs []int64) string {
	if v, ok := evalP50(xs); ok {
		return fmt.Sprintf("%d", v)
	}
	return "—"
}

func evalScorecardProfile(p string) string {
	if p == "" {
		return "üretim profili"
	}
	return p
}

// evalLoopFirstScorecard — SAF: koşu → Markdown karne (tek tablo).
func evalLoopFirstScorecard(run evalRunSummary, cases []evalCaseResult) string {
	lf := evalLoopFirstCases(cases)
	profiles := evalFluencyProfiles(lf)
	model := map[string]string{}
	for _, c := range lf {
		if model[c.ProfileID] == "" {
			model[c.ProfileID] = c.Model
		}
	}
	var b strings.Builder
	date := run.StartedAt
	if len(date) >= 10 {
		date = date[:10]
	}
	fmt.Fprintf(&b, "# CoSRE döngü-önce karnesi — %s\n\n", date)
	fmt.Fprintf(&b, "- Koşu: `%s` · durum %s · başlatan %s\n", run.ID, run.Status, evalMdCell(run.StartedBy))
	fmt.Fprintf(&b, "- Uygulama %s · prompt %s · yol %s\n", evalMdCell(run.AppVersion), evalMdCell(run.PromptVersion), evalMdCell(run.Path))
	b.WriteString(evalRunSetupLines(run, false)) // v0.10.2513 — düşünme seçimi (konuşma turları)
	// v0.10.2506 — düzenek satırı sabit metin değil: turları hangi yolun
	// cevapladığı koşudan sayılır (profil başına), karışık koşu görünür.
	turnPaths := map[string]*evalPathCounts{}
	for _, c := range lf {
		if turnPaths[c.ProfileID] == nil {
			turnPaths[c.ProfileID] = &evalPathCounts{}
		}
		for _, t := range c.Turns {
			turnPaths[c.ProfileID].add(evalTurnPath(t))
		}
	}
	for i, p := range profiles {
		label := evalScorecardProfile(p)
		if m := model[p]; m != "" {
			label += " (`" + m + "`)"
		}
		fmt.Fprintf(&b, "- Profil %c: %s\n", 'A'+rune(i), label)
		line := evalPathSummary(turnPaths[p], "tur")
		if line == "" {
			line = "ölçülmedi"
		}
		fmt.Fprintf(&b, "- Cevaplayan yol (Profil %c): %s\n", 'A'+rune(i), line)
	}
	b.WriteString(evalFluencyStyleLine(lf))
	b.WriteString(evalFluencyVerifyLine(lf))
	b.WriteString(evalLFSkippedLine(cases, lf)) // v0.10.2533 — paydadan düşenler ayrı satır
	b.WriteString("- Küme: `internal/copilot/evalset/conversation/loopfirst.json` (okunur liste `docs/cosre/eval/loop-first-set.md`); veri sahte, model çağrıları gerçek. Hücreler bu koşudan sayılır; \"—\" = ölçülmedi.\n\n")
	b.WriteString("| Kullanım alanı | Profil | Tur | Doğru araç | Argüman | Takip | Gereksiz soru | Tek netleştirme sorusu | Uydurma sayı (doğrulayıcı) | Ort. cümle | p50 ilk olay / ilk metin (ms) | Model çağrısı / tur | Token / tur (giriş / çıkış) |\n")
	b.WriteString("|---|---|---|---|---|---|---|---|---|---|---|---|---|\n")
	for _, r := range evalScorecardRows(cases) {
		a := r.Agg
		uc := "**Toplam**"
		if r.UseCase != "" {
			uc, _ = evalUseCaseLabel(r.UseCase)
		}
		tok := "—"
		if a.Answered > 0 {
			tok = evalAvg(a.InTok, a.Answered) + " / " + evalAvg(a.OutTok, a.Answered)
		}
		fmt.Fprintf(&b, "| %s | %s | %d | %s | %s | %s | %s | %s | %s | %s | %s / %s | %s | %s |\n",
			uc, evalMdCell(evalScorecardProfile(r.Profile)), a.Turns,
			evalRatioCell(a.ToolOK, a.ToolN), evalRatioCell(a.ArgsOK, a.ArgsN), evalRatioCell(a.FollowOK, a.FollowN),
			evalRatioCell(a.AskBad, a.AskN), evalRatioCell(a.OneOK, a.OneN), evalRatioCell(a.VerFlag, a.VerN),
			evalAvg(int64(a.Sentences), a.Answered), evalP50Cell(a.FirstEv), evalP50Cell(a.TTFT),
			evalAvg(int64(a.ModelCalls), a.Answered), tok)
	}
	b.WriteString("\n## Vaka başına yol\n\n| Vaka | Profil | Kullanım alanı | Yol | Tur (döngü-önce / klasik) | Uygulanamayan okuma beklentisi |\n|---|---|---|---|---|---|\n")
	for _, c := range lf {
		var pc evalPathCounts
		na := 0
		for _, t := range c.Turns {
			pc.add(evalTurnPath(t))
			if t.NotApplicable != "" {
				na++
			}
		}
		uc, _ := evalUseCaseLabel(c.UseCase)
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %d / %d | %d |\n", evalMdCell(c.ID), evalMdCell(evalScorecardProfile(c.ProfileID)), uc,
			evalPathLabel(evalCasePath(c)), pc.LoopFirst, pc.Legacy, na)
	}
	b.WriteString("\nTanımlar: Doğru araç = okuma beklentisi (anyOfCalls, forbiddenCalls, noCalls, maxCalls) tutan tur / bu beklentiyi taşıyan tur. " +
		"Argüman = argsContain, entity, notEntity, window tutan tur / taşıyan tur. Takip = takip ya da düzeltme turunda argüman beklentisi (yoksa okuma beklentisi) tutan tur. " +
		"Gereksiz soru = clarify \"none\" turunda soruyla biten cevap / cevaplanan clarify \"none\" turu (düşük iyi). " +
		"Tek netleştirme sorusu = clarify \"one\" turunda tam bir soruyla biten cevap / cevaplanan clarify \"one\" turu. " +
		"Uydurma sayı = gölge doğrulayıcının en az bir uyuşmazlık saydığı tur / doğrulamanın koştuğu tur (düşük iyi). " +
		"Ort. cümle, model çağrısı ve token cevaplanan turlara göredir. p50 = alt orta değer; ilk olay = turun ilk istemci-görünür olayı (firstEventMs), ilk metin = ilk cevap metni (ttftMs). " +
		"Yol = turu cevaplayan sohbet yolu: döngü-önce = döngü-önce döngüsü (rota loop_first), klasik = guided, niyet, klasik döngü ve döngünün önündeki kademeler; vaka turları iki yoldansa karışık. " +
		"Döngü-önce turda klasik okuma adı eşleme tablosundaki karşılığıyla karşılanır ya da ihlal edilir (ai_evalset_lfmap.go); karşılığı olmayan beklenti uygulanamaz sayılır ve paydaya girmez. Okuma sayısı tavanı (maxCalls) iki yolda aynıdır. " +
		"Denetimler yapısal ihlal listesiyle aynı kuraldır (scoreEvalConvTurn); oy ve geri bildirim girdi değildir.\n")
	return b.String()
}

// evalLFSkippedLine — SAF, v0.10.2533 (chat-improvement dilim 3): döngü-önce
// yolda karşılığı olmadığı için paydadan düşenler. Vaka = ajan kipinde
// uygulanamaz diye atlanan vaka (evalLFNAPrefix); tur = karne vakalarında
// okuma beklentisi uygulanamayan tur. Sıfırken de yazılır (ölçüldü, yok).
func evalLFSkippedLine(cases, lf []evalCaseResult) string {
	skipped := 0
	for _, c := range cases {
		if c.Skipped && strings.HasPrefix(c.SkipReason, evalLFNAPrefix) {
			skipped++
		}
	}
	turns := 0
	for _, c := range lf {
		for _, t := range c.Turns {
			if t.NotApplicable != "" {
				turns++
			}
		}
	}
	return fmt.Sprintf("- Uygulanamaz (döngü-önce yolda karşılığı yok, paydaya girmez): %d vaka atlandı · %d tur okuma beklentisi\n", skipped, turns)
}

func (s *Server) getAIEvalsetLoopFirstScorecard(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	var run evalRunSummary
	var cases []evalCaseResult
	if sum, cs, ok := evalJobs.snapshot(id); ok {
		run, cases = sum, cs
	} else {
		row, err := s.loadEvalRun(r.Context(), id)
		if err != nil {
			writeErr(w, err)
			return
		}
		if row == nil {
			writeJSONError(w, http.StatusNotFound, "koşu bulunamadı")
			return
		}
		run, cases = evalSummaryFromRow(*row, time.Now(), false), evalCasesFromRow(*row)
	}
	if len(evalLoopFirstCases(cases)) == 0 {
		writeJSONError(w, http.StatusNotFound, "bu koşuda döngü-önce seti (useCase taşıyan konuşma vakası) yok")
		return
	}
	date := run.StartedAt
	if len(date) >= 10 {
		date = date[:10]
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="loop-first-scorecard-%s.md"`, date))
	_, _ = w.Write([]byte(evalLoopFirstScorecard(run, cases)))
}
