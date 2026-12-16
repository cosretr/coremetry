package cosrelearn

// loop_health.go — v0.10.2532 (chat-improvement audit dilim 1): loop_stop
// künyesinin OKUYUCUSU. Künye her döngü turunda yazılıyordu ama başarısız tur
// dedektörü yalnız stop ve overflow alanlarını okuyordu; tur / çağrı
// dağılımı, şema baytı, skill ıskaları, doldurmalar, takılma, kesik / metin /
// çağrısız tur sayaçları hiçbir yerde görünmüyordu.
//
// SAF: kayıtlar → pencere özeti (api/ai_loop_health.go → /ai "Döngü sağlığı").
// Künyenin HER alanı burada bir sayaca düşer; TestLoopHealthReadsEveryField
// (ratchet) yeni bir LoopShape alanı yazılıp burada okunmazsa kırılır.
// Kardinalite sınırlı: anahtarlar kapalı kümeler, misses araç adı (en çok
// loopHealthTopMisses satır).

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

// loopHealthTopMisses — misses sayacında tutulan en çok araç adı.
const loopHealthTopMisses = 20

// loopHealthBucketMax — tur / çağrı dağılımında tek tek sayılan en büyük değer.
const loopHealthBucketMax = 14

// LoopHealthCount — anahtar → tur sayısı.
type LoopHealthCount struct {
	Key   string `json:"key"`
	Count int    `json:"count"`
}

// LoopHealthSize — sıfırdan büyük değer taşıyan turların ortalaması ve tepesi.
type LoopHealthSize struct {
	Turns int     `json:"turns"`
	Avg   float64 `json:"avg"`
	Max   int     `json:"max"`
}

// LoopHealthDay — UTC gün başına tur, tavan, kesik ve boş tur.
type LoopHealthDay struct {
	Day       string `json:"day"` // YYYY-MM-DD
	Turns     int    `json:"turns"`
	Cap       int    `json:"cap"`
	Truncated int    `json:"truncated"`
	Empty     int    `json:"empty"`
}

// LoopHealth — penceredeki loop_stop künyelerinin özeti.
type LoopHealth struct {
	Turns int `json:"turns"`
	// Clipped — ayrıntısı kırpma tavanına değen künye (son liste öğesi atılır).
	Clipped int `json:"clipped"`
	// LengthTurns — en az bir model turu finish_reason=length ile kesildi.
	LengthTurns int `json:"lengthTurns"`
	// NoCallTurns — hiç araç çağrısı harcanmadan biten tur (calls=0).
	NoCallTurns int               `json:"noCallTurns"`
	Rounds      []LoopHealthCount `json:"rounds"`
	Calls       []LoopHealthCount `json:"calls"`
	// Cats — kapalı küme alanları: stop, overflow, tier, cue_fallback, stuck,
	// skill_mode, sel, skills, misses, fills, fast_thinking, loop_first,
	// arg_bad_tools (v0.10.2553; şema uyarısı alan araç → tur sayısı), ex ve
	// exfirst (araç dizisi örnekleri gölgesi: bulunan örnek sayısı, ilk araç).
	Cats map[string][]LoopHealthCount `json:"cats"`
	// Sums — sayaç toplamları: free, struct_rounds, text_rounds,
	// nocall_rounds, length_rounds, loads, load_rounds, load_err, widen,
	// arg_checked, arg_bad (v0.10.2553; doğrulanan / şema uyarısı alan çağrı).
	Sums map[string]int `json:"sums"`
	// Sizes — boy ölçüleri: tools, schema_bytes, peak_tools, peak_bytes,
	// doc_bytes, exsim (örnek benzerliği, yüzde).
	Sizes map[string]LoopHealthSize `json:"sizes"`
	Daily []LoopHealthDay           `json:"daily"`
}

// LoopStopRecord — bir loop_stop satırı (zaman + ayrıntı).
type LoopStopRecord struct {
	At     time.Time
	Detail string
}

// loopHealthBucket — SAF: dağılım kovası ("0".."14", "15+").
func loopHealthBucket(n int) string {
	if n > loopHealthBucketMax {
		return strconv.Itoa(loopHealthBucketMax+1) + "+"
	}
	return strconv.Itoa(max(n, 0))
}

// AggregateLoopHealth — SAF: künyeler → özet. clipAt ayrıntı tavanı (bayt);
// tavana değen künyenin son alanı yarım olabilir, atılır.
func AggregateLoopHealth(recs []LoopStopRecord, clipAt int) LoopHealth {
	cats := map[string]map[string]int{}
	inc := func(cat, key string) {
		if key == "" {
			return
		}
		if cats[cat] == nil {
			cats[cat] = map[string]int{}
		}
		cats[cat][key]++
	}
	incList := func(cat, raw string) {
		for _, k := range strings.Split(raw, "+") {
			inc(cat, k)
		}
	}
	sums := map[string]int{}
	type acc struct{ turns, sum, max int }
	sizes := map[string]*acc{}
	size := func(k string, v int) {
		if v <= 0 {
			return
		}
		a := sizes[k]
		if a == nil {
			a = &acc{}
			sizes[k] = a
		}
		a.turns++
		a.sum += v
		a.max = max(a.max, v)
	}
	rounds, calls := map[string]int{}, map[string]int{}
	days := map[string]*LoopHealthDay{}
	var h LoopHealth
	for _, r := range recs {
		d := r.Detail
		if clipAt > 0 && len(d) >= clipAt {
			h.Clipped++
			if i := strings.LastIndexByte(d, ' '); i > 0 {
				d = d[:i]
			}
		}
		l := ParseLoopStopDetail(d)
		if l.Stop == "" {
			continue // bozuk satır: stop yazılmamış künye yok
		}
		h.Turns++
		rounds[loopHealthBucket(l.Rounds)]++
		calls[loopHealthBucket(l.Calls)]++
		if l.Calls == 0 {
			h.NoCallTurns++
		}
		if l.LengthRounds > 0 {
			h.LengthTurns++
		}
		inc("stop", l.Stop)
		inc("overflow", l.Overflow)
		inc("tier", l.Tier)
		if l.CueFallback {
			inc("cue_fallback", "1")
		}
		incList("stuck", l.Stuck)
		inc("skill_mode", l.SkillMode)
		incList("sel", l.SkillSel)
		incList("skills", l.Skills)
		incList("misses", l.Misses)
		incList("fills", l.Fills)
		if l.ArgBad > 0 { // v0.10.2553 — uyarı alan araç (tur sayısı)
			incList("arg_bad_tools", l.ArgBadTools)
		}
		inc("fast_thinking", l.FastThinking)
		if l.LoopFirst {
			inc("loop_first", "1")
		}
		if l.ExRan { // araç dizisi örnekleri (gölge): ex = bulunan örnek sayısı, exfirst = en iyi örneğin ilk aracı
			inc("ex", strconv.Itoa(l.Ex))
			inc("exfirst", l.ExFirst)
			size("exsim", l.ExSim)
		}
		for k, v := range map[string]int{"free": l.Free, "struct_rounds": l.StructRounds, "text_rounds": l.TextRounds,
			"nocall_rounds": l.NocallRounds, "length_rounds": l.LengthRounds, "loads": l.Loads,
			"load_rounds": l.LoadRounds, "load_err": l.LoadErr, "widen": l.Widen, "hint_tools": l.HintTools,
			"arg_checked": l.ArgChecked, "arg_bad": l.ArgBad} { // v0.10.2553
			if v > 0 {
				sums[k] += v
			}
		}
		size("tools", l.Tools)
		size("schema_bytes", l.SchemaBytes)
		size("peak_tools", l.PeakTools)
		size("peak_bytes", l.PeakBytes)
		size("doc_bytes", l.DocBytes)
		if !r.At.IsZero() {
			k := r.At.UTC().Format("2006-01-02")
			dd := days[k]
			if dd == nil {
				dd = &LoopHealthDay{Day: k}
				days[k] = dd
			}
			dd.Turns++
			switch {
			case loopStopFail[l.Stop] == FailRoundCap:
				dd.Cap++
			case l.Stop == "truncated":
				dd.Truncated++
			case l.Stop == "empty":
				dd.Empty++
			}
		}
	}
	h.Rounds, h.Calls = loopHealthBuckets(rounds), loopHealthBuckets(calls)
	h.Cats = make(map[string][]LoopHealthCount, len(cats))
	for c, m := range cats {
		lim := 0
		if c == "misses" || c == "arg_bad_tools" {
			lim = loopHealthTopMisses
		}
		h.Cats[c] = loopHealthSorted(m, lim)
	}
	h.Sums = sums
	h.Sizes = make(map[string]LoopHealthSize, len(sizes))
	for k, a := range sizes {
		h.Sizes[k] = LoopHealthSize{Turns: a.turns, Avg: float64(a.sum) / float64(a.turns), Max: a.max}
	}
	h.Daily = make([]LoopHealthDay, 0, len(days))
	for _, dd := range days {
		h.Daily = append(h.Daily, *dd)
	}
	sort.Slice(h.Daily, func(i, j int) bool { return h.Daily[i].Day < h.Daily[j].Day })
	return h
}

// SortedLoopHealthCounts — SAF: sayıya göre azalan, eşitlikte anahtar (api verify özeti).
func SortedLoopHealthCounts(m map[string]int) []LoopHealthCount { return loopHealthSorted(m, 0) }

// loopHealthSorted — SAF: sayıya göre azalan, eşitlikte anahtar; lim>0 ise kırp.
func loopHealthSorted(m map[string]int, lim int) []LoopHealthCount {
	out := make([]LoopHealthCount, 0, len(m))
	for k, v := range m {
		out = append(out, LoopHealthCount{Key: k, Count: v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Key < out[j].Key
	})
	if lim > 0 && len(out) > lim {
		out = out[:lim]
	}
	return out
}

// loopHealthBuckets — SAF: kovalar sayısal sırayla ("15+" en sonda).
func loopHealthBuckets(m map[string]int) []LoopHealthCount {
	out := make([]LoopHealthCount, 0, len(m))
	for k, v := range m {
		out = append(out, LoopHealthCount{Key: k, Count: v})
	}
	num := func(k string) int { n, _ := strconv.Atoi(strings.TrimSuffix(k, "+")); return n }
	sort.Slice(out, func(i, j int) bool { return num(out[i].Key) < num(out[j].Key) })
	return out
}
