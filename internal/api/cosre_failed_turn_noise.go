package api

// cosre_failed_turn_noise.go — replay dilim 2 (v0.10.2581; spec operatör
// onayı 2026-12-05, karar 3): gürültü üreteci.
//
// Gürültülü yeniden koşu, turun kayıtlı araç sonuçlarının yanına BAŞKA
// turların gerçek kayıtlı sonuçlarını koyar (elle yazılmış satır yok):
//
//   - havuz: penceredeki (turdan önceki 7 gün) araçlı turların başarılı,
//     boş olmayan kayıtlı sonuçları (CosreReplayNoisePool, ≤ 200 satır);
//   - seçim: hedef turun kendisi ve aynı konuşmanın turları DIŞLANIR (orası
//     ilgili veridir, gürültü değil); önce aynı araç, sonra diğerleri; sıra
//     sabit tohum + tur kimliği + tekrar no'dan türeyen PCG ile karılır —
//     aynı tohum aynı gürültüyü verir; tohum koşuya yazılır;
//   - sınır: çağrı başına ≤ 2, tur başına ≤ 6 parça; gürültülü sonucun
//     tamamı modelin bir araç sonucunda gördüğü tavanı (chatToolResultMaxRunes)
//     aşmaz — sığmayan parça atlanır, kırpılmaz; tavana dayanmış kayıtlı
//     sonuç gürültüsüz döner;
//   - biçim: [kayıtlı sonuç, gürültü 1, gürültü 2] JSON dizisi; kayıtlı sonuç
//     hep ilk eleman (döngü tavanı onu asla kesmez); JSON olmayan parça dize;
//   - hatalı kayıtlı çağrı ve kaydı olmayan çağrı gürültü taşımaz.
//
// Yalnız elle koşu (karar 4): gece ölçüm planı bu dosyayı çağırmaz.

import (
	"encoding/json"
	"hash/fnv"
	"math/rand/v2"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	// replayNoiseSeedDefault — istek tohum vermezse kullanılan sabit tohum.
	replayNoiseSeedDefault int64 = 20261205
	// replayNoisePerCall / replayNoisePerTurn — parça tavanları.
	replayNoisePerCall = 2
	replayNoisePerTurn = 6
	// replayNoisePoolRows — havuz okumasının satır tavanı.
	replayNoisePoolRows = 200
	// replayNoiseLookback — havuz penceresi: en eski hedef turdan bu kadar önce.
	replayNoiseLookback = 7 * 24 * time.Hour
	// replayNoiseBudgetRunes — gürültülü sonucun tavanı: modelin bir araç
	// sonucunda gördüğü en çok rune (ölçek 1).
	replayNoiseBudgetRunes = chatToolResultMaxRunes
)

// replayNoiseItem — havuzun bir parçası: başka bir turun kayıtlı sonucu.
type replayNoiseItem struct {
	ExchangeID     string
	ConversationID string
	Name           string
	Result         string
	idx            int // turdaki araç sırası (deterministik sıralama)
	runes          int
}

// replayNoisePoolOf — SAF: havuz satırları → parçalar. Yalnız başarılı ve
// boş olmayan sonuçlar; aynı satır iki kez gelirse bir kez; sıra (tur
// kimliği, araç sırası) — okuma sırası değişse de havuz aynı.
func replayNoisePoolOf(rows []chstore.CosreInteraction) []replayNoiseItem {
	seen := map[string]bool{}
	var out []replayNoiseItem
	for _, r := range rows {
		if r.ExchangeID == "" || seen[r.ExchangeID] {
			continue
		}
		seen[r.ExchangeID] = true
		for i, t := range r.Tools {
			if !t.OK || strings.TrimSpace(t.Output) == "" {
				continue
			}
			out = append(out, replayNoiseItem{ExchangeID: r.ExchangeID, ConversationID: r.ConversationID, Name: t.Name,
				Result: t.Output, idx: i, runes: utf8.RuneCountInString(t.Output)})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].ExchangeID != out[j].ExchangeID {
			return out[i].ExchangeID < out[j].ExchangeID
		}
		return out[i].idx < out[j].idx
	})
	return out
}

// replayNoiseRand — SAF: tohum + tur + tekrar → deterministik üreteç.
func replayNoiseRand(seed int64, exchangeID string, repeat int) *rand.Rand {
	h := fnv.New64a()
	_, _ = h.Write([]byte(exchangeID))
	return rand.New(rand.NewPCG(uint64(seed), h.Sum64()^uint64(repeat)))
}

// replayNoiseCompose — SAF: kayıtlı sonuç + gürültü → modele dönen JSON
// dizisi (geçerli JSON parça aynen, diğeri dize).
func replayNoiseCompose(result string, noise []string) json.RawMessage {
	parts := make([]any, 0, 1+len(noise))
	for _, p := range append([]string{result}, noise...) {
		if json.Valid([]byte(p)) {
			parts = append(parts, json.RawMessage(p))
		} else {
			parts = append(parts, p)
		}
	}
	b, err := json.Marshal(parts)
	if err != nil { // geçerli parçalarla olmaz; olursa gürültüsüz sonucun dize hâli
		b, _ = json.Marshal([]string{result})
	}
	return b
}

// replayNoiseFits — SAF: gürültülü sonuç modelin araç sonucu tavanına sığar mı.
func replayNoiseFits(result string, noise []string) bool {
	return utf8.RuneCount(replayNoiseCompose(result, noise)) <= replayNoiseBudgetRunes
}

// replayNoiseFor — SAF: hedef turun kayıtlı çağrılarına havuzdan gürültü
// ekler (kopya döner; girdi değişmez). İkinci dönüş eklenen parça sayısı.
func replayNoiseFor(target chstore.CosreInteraction, calls []evalRecordedCall, pool []replayNoiseItem, seed int64, repeat int) ([]evalRecordedCall, int) {
	out := make([]evalRecordedCall, len(calls))
	copy(out, calls)
	rng := replayNoiseRand(seed, target.ExchangeID, repeat)
	used := map[int]bool{}
	total := 0
	for i := range out {
		c := &out[i]
		c.Noise = nil
		if total >= replayNoisePerTurn {
			break
		}
		if c.Err != "" || !replayNoiseFits(c.Result, nil) {
			continue
		}
		base := utf8.RuneCountInString(c.Result)
		var same, other []int
		for j, it := range pool {
			if used[j] || it.ExchangeID == target.ExchangeID || it.Result == c.Result ||
				(target.ConversationID != "" && it.ConversationID == target.ConversationID) {
				continue
			}
			if it.Name == c.Name {
				same = append(same, j)
			} else {
				other = append(other, j)
			}
		}
		rng.Shuffle(len(same), func(a, b int) { same[a], same[b] = same[b], same[a] })
		rng.Shuffle(len(other), func(a, b int) { other[a], other[b] = other[b], other[a] })
		have := base
		for _, j := range append(same, other...) {
			if len(c.Noise) >= replayNoisePerCall || total >= replayNoisePerTurn {
				break
			}
			if have+pool[j].runes+3 > replayNoiseBudgetRunes { // ucuz alt sınır: kaçış yalnız büyütür
				continue
			}
			cand := append(append([]string{}, c.Noise...), pool[j].Result)
			if !replayNoiseFits(c.Result, cand) {
				continue
			}
			c.Noise = cand
			have += pool[j].runes
			used[j] = true
			total++
		}
	}
	return out, total
}
