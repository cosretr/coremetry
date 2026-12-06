package api

// ai_evalset_daily_cover.go — v0.10.2533 (docs/cosre/chat-improvement-audit.md
// dilim 2, operatör kararı 2: her gece): günlük koşu bugünün varsayılan
// yolunu da kapsar. Gömülü küme artık detay sorularını taşır (detail/slots.json,
// ChatDetail yüzeyi, 64 ajan vakası: chat_slots_test.go yuva tablosunun 33
// araç sorusu + dilim 8 bağlam satırlarının 22'si (detail-c-; v0.10.2582'ten
// beri saate bağlı 7 tarih satırı sabit saatle, evalCase.Clock) + v0.10.2531
// argümanlarının 9 vakası; "Tümü"de ve tek başına seçilebilir). Gömülü kümenin ve kabul edilmiş adayların ARDINA iki küme:
//
//   - döngü-önce ölçüm seti (conversation/loopfirst.json, 30 konuşma);
//   - v0.10.2553: çekimserlik seti (conversation/abstain.json;
//     ai_evalset_abstain.go);
//   - gerçek soruların tohumu (real/seed.json, 27 vaka; terfi edilen turlar
//     yine yalnız açık koşuda).
//
// Yol zorlanmaz: vakalar canlı cosre_conversation.loopFirst ayarıyla koşar
// ve araç beklentileri ai_evalset_lfmap.go eşlemesinden geçer.
//
// Çıktı: koşu özetinde pathScore — döngü-önce yoldan cevaplanan vakaların
// geçme oranı ve "doğru araç" / "argüman" sayımı (ajan vakası = bir tur,
// konuşma turu = bir tur). Sonuç mevcut depoya (ai_eval_runs.summary
// JSON'u) yazılır; yeni tablo ya da kolon yok.

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// evalArgExpect — beklenen argüman satırı: Tools'tan biri Args'ın HER
// anahtarını o değerle taşıyarak çağrılmalı.
type evalArgExpect struct {
	Tools []string          `json:"tools"`
	Args  map[string]string `json:"args"`
}

// evalDetailCases — SAF: gömülü kümenin detay soruları (ChatDetail yüzeyi).
func evalDetailCases(all []evalCase) []evalCase {
	var out []evalCase
	for _, c := range all {
		if c.Surface == evalDetailSurface {
			out = append(out, c)
		}
	}
	return out
}

// evalDailyCoverCases — günlük koşunun gömülü küme dışındaki varsayılan yol
// kümeleri (sıra: döngü-önce konuşmaları, v0.10.2553 çekimserlik
// konuşmaları, gerçek tohum). Yükleme hatası
// koşucu hatasıdır (gömülü küme testle doğrulanır).
func evalDailyCoverCases() ([]evalCase, error) {
	conv, err := evalConversationLoader()
	if err != nil {
		return nil, fmt.Errorf("konuşma kümesi: %w", err)
	}
	lf, err := evalConvFilterSet(conv, evalConvSetLoopFirst)
	if err != nil {
		return nil, err
	}
	ab, err := evalConvFilterSet(conv, evalConvSetAbstain) // v0.10.2553 — çekimserlik seti
	if err != nil {
		return nil, err
	}
	seed, err := evalRealSeedLoader()
	if err != nil {
		return nil, fmt.Errorf("gerçek sorular: %w", err)
	}
	out := make([]evalCase, 0, len(lf)+len(ab)+len(seed))
	out = append(out, lf...)
	out = append(out, ab...)
	for _, c := range seed {
		c.real = true
		out = append(out, c)
	}
	return out, nil
}

// evalArgValue — SAF: argüman değerinin karşılaştırma biçimi (sayı da
// gelebilir: http_status 500).
func evalArgValue(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(x)
	case float64: // v0.10.2582 — JSON sayısı: milisaniye zaman damgası üstel yazılmaz
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		return strings.TrimSpace(fmt.Sprint(x))
	}
}

// evalArgCandidates — SAF: satırın araçları; döngü-önce turda tablodaki
// karşılıkları da (argüman adı aynıysa tutar, değilse tutmaz).
func evalArgCandidates(tools []string, lf bool) map[string]bool {
	out := make(map[string]bool, len(tools))
	for _, t := range tools {
		out[t] = true
		if !lf {
			continue
		}
		if r, ok := evalLFRow(t); ok {
			for _, a := range r.Alts {
				out[a.Tool] = true
			}
		}
	}
	return out
}

// evalArgCallMatches — SAF: çağrı satırın her argümanını taşıyor mu (harf
// duyarsız, boşluk kırpılmış). Okunamayan argüman = verilmemiş.
func evalArgCallMatches(want map[string]string, call evalLFCall) bool {
	var m map[string]any
	_ = json.Unmarshal([]byte(call.Args), &m)
	for k, v := range want {
		if !strings.EqualFold(evalArgValue(m[k]), strings.TrimSpace(v)) {
			return false
		}
	}
	return true
}

// evalLFArgCallMatches — SAF: döngü-önce çağrısı satırın her argümanını
// karşılığıyla taşıyor mu (ai_evalset_lfmap.go evalLFArgMatches).
func evalLFArgCallMatches(want map[string]string, call evalLFCall) bool {
	var m map[string]any
	_ = json.Unmarshal([]byte(call.Args), &m)
	// v0.10.2591 — mutlak pencere (from_ms / to_ms) döngü-önce çağrıda range_s
	// süresiyle karşılanır; çıpa bağlamda taşınır, burada ölçülmez (vaka notu).
	if f, t := want["from_ms"], want["to_ms"]; f != "" && t != "" && evalArgValue(m["from_ms"]) == "" {
		fi, e1 := strconv.ParseInt(f, 10, 64)
		ti, e2 := strconv.ParseInt(t, 10, 64)
		if e1 != nil || e2 != nil || evalArgValue(m["range_s"]) != strconv.FormatInt((ti-fi)/1000, 10) {
			return false
		}
		rest := make(map[string]string, len(want))
		for k, v := range want {
			if k != "from_ms" && k != "to_ms" {
				rest[k] = v
			}
		}
		want = rest
	}
	for k, v := range want {
		if !evalLFArgMatches(call.Name, k, v, m) {
			return false
		}
	}
	return true
}

// evalArgExpectFails — SAF: tutmayan argüman satırları (ihlal metni).
// calls modelin denediği çağrılar (tavan yüzünden atlanan dahil: argümanı
// model seçti).
func evalArgExpectFails(exps []evalArgExpect, calls []evalLFCall, lf bool) []string {
	var fails []string
	for _, e := range exps {
		cand := evalArgCandidates(e.Tools, lf)
		hit := false
		for _, c := range calls {
			if cand[c.Name] && (evalArgCallMatches(e.Args, c) || (lf && evalLFArgCallMatches(e.Args, c))) {
				hit = true
				break
			}
		}
		if !hit {
			fails = append(fails, fmt.Sprintf("args: %s %s bekleniyordu", strings.Join(e.Tools, "|"), evalArgText(e.Args))+evalLFPathSuffix(lf))
		}
	}
	return fails
}

// evalArgText — SAF: "k=v k2=v2" (anahtar sıralı).
func evalArgText(args map[string]string) string {
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+args[k])
	}
	return strings.Join(parts, " ")
}

// evalAgentToolScore — SAF: ajan vakasının "doğru araç" ve "argüman"
// kararı; scoreEvalAgentCase'in aynı kuralıyla (expectedTools her biri ve
// anyOfTools en az biri BAŞARIYLA yürüdü, döngü-önce turda karşılıkla da).
// Beklentisi olmayan alan nil; ikisi de yoksa nil.
func evalAgentToolScore(c evalCase, o evalAgentOutcome) *evalConvScore {
	hasTool := len(c.Expect.ExpectedTools) > 0 || len(c.Expect.AnyOfTools) > 0
	if !hasTool && len(c.Expect.ExpectArgs) == 0 {
		return nil
	}
	lf := evalPathOfRoute(o.Route) == evalPathLoopFirst
	okNames := map[string]bool{}
	var okCalls, tried []evalLFCall
	for _, t := range evalAgentSteps(o.Tools) {
		tried = append(tried, evalLFCall{Name: t.Name, Args: t.Args})
		if !evalStepSkipped(t) && t.OK {
			okNames[t.Name] = true
			okCalls = append(okCalls, evalLFCall{Name: t.Name, Args: t.Args})
		}
	}
	ran := func(name string) bool {
		if okNames[name] {
			return true
		}
		_, ok := evalLFSatisfiedBy(name, okCalls)
		return lf && ok
	}
	sc := &evalConvScore{}
	if hasTool {
		ok := true
		for _, n := range c.Expect.ExpectedTools {
			ok = ok && ran(n)
		}
		if len(c.Expect.AnyOfTools) > 0 {
			hit := false
			for _, n := range c.Expect.AnyOfTools {
				hit = hit || ran(n)
			}
			ok = ok && hit
		}
		sc.Tool = &ok
	}
	if len(c.Expect.ExpectArgs) > 0 {
		ok := len(evalArgExpectFails(c.Expect.ExpectArgs, tried, lf)) == 0
		sc.Args = &ok
	}
	return sc
}

// evalPathScore — koşu özetinin döngü-önce ve araç sayımı.
type evalPathScore struct {
	// LoopFirstPass / LoopFirstN — döngü-önce yoldan cevaplanan (atlanmamış)
	// vakaların geçen / toplamı. Karışık konuşma vakası paydaya girmez.
	LoopFirstPass int `json:"loopFirstPass"`
	LoopFirstN    int `json:"loopFirstN"`
	// ToolOK / ToolN — araç beklentisi tutan tur / beklenti taşıyan tur.
	ToolOK int `json:"toolOk"`
	ToolN  int `json:"toolN"`
	// ArgsOK / ArgsN — argüman beklentisi tutan tur / taşıyan tur.
	ArgsOK int `json:"argsOk"`
	ArgsN  int `json:"argsN"`
	// AbstainOK / AbstainN — v0.10.2553: çekimserlik beklentisi tutan tur /
	// taşıyan tur (conversation/abstain.json; ai_evalset_abstain.go).
	AbstainOK int `json:"abstainOk,omitempty"`
	AbstainN  int `json:"abstainN,omitempty"`
}

// evalPathScoreOf — SAF: koşunun vaka sonuçlarından sayım; ölçülen yoksa nil.
func evalPathScoreOf(cases []evalCaseResult) *evalPathScore {
	var ps evalPathScore
	add := func(sc *evalConvScore) {
		if sc == nil {
			return
		}
		evalCountBool(sc.Tool, &ps.ToolOK, &ps.ToolN)
		evalCountBool(sc.Args, &ps.ArgsOK, &ps.ArgsN)
		evalCountBool(sc.AbstainOK, &ps.AbstainOK, &ps.AbstainN) // v0.10.2553
	}
	for _, c := range cases {
		if c.Skipped {
			continue
		}
		if evalCasePath(c) == evalPathLoopFirst {
			ps.LoopFirstN++
			if c.OK {
				ps.LoopFirstPass++
			}
		}
		add(c.ToolScore)
		for _, t := range c.Turns {
			add(t.Score)
		}
	}
	if ps.LoopFirstN+ps.ToolN+ps.ArgsN+ps.AbstainN == 0 {
		return nil
	}
	return &ps
}
