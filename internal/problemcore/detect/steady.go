package detect

// steady.go — az trafikli serviste süren hata (§2.2b). Dakikada 12 istekte %5
// hata 5 dakikada 3 başarısız istektir: 5 dakikalık pencere bunu rastlantıdan
// ayıramaz, ama saatlerce sürüyorsa arızadır. Karar son 30 dakikanın toplamıyla
// verilir; kapanış da aynı nedenle daha uzun sessizlik ister.

import "math"

const (
	LongRing = 60 // dk; başlangıcı aramak için pencerenin iki katı

	steadyWin   = 30
	steadyThird = 10 // üç parçanın her biri bozuk olmalı: tek patlama yetmez
	steadySeen  = 8  // parçada asgari ölçülmüş dakika
	steadyBad   = 6  // başarısız istekli asgari dakika
	steadyMin   = 10 // asgari başarısız istek

	// patience — kapanış için, arıza sürseydi bu kadar başarısız istek beklenirdi.
	patience = 15
)

// Steady — Decide ve Quick'in ateşlemediği hata oranını 30 dakikada yargılar.
// long son LongRing dakikadır, önceki bölümün dakikaları olmadan (Since); rate
// olağan hata oranı. spread yalnız öteki şartlar sağlanınca sorulur.
func Steady(measure string, long []Sample, v Verdict, rate float64, spread func() float64) Verdict {
	r, ok := RuleOf(measure)
	if v.Fire || !ok || !r.Tail || len(long) < steadyWin {
		return v
	}
	w := long[len(long)-steadyWin:]
	if _, f, _, _ := sum(w[steadyWin-window:]); !w[steadyWin-1].OK || !(f > 0) {
		return v // arıza bitmiş olabilir
	}
	calls, failed, bad := 0.0, 0.0, 0
	for i := 0; i < steadyWin; i += steadyThird {
		c, f, n, seen := sum(w[i : i+steadyThird])
		if seen < steadySeen || f < v.Threshold*c || c < r.MinLoad*float64(seen) {
			return v
		}
		calls, failed, bad = calls+c, failed+f, bad+n
	}
	if failed < steadyMin || bad < steadyBad ||
		TailNB(failed, rate*calls, math.Min(maxSpread, spread()*window/steadyWin)) >= maxTailP {
		return v
	}
	from := len(long) - steadyWin
	for from >= steadyThird {
		if c, f, _, _ := sum(long[from-steadyThird : from]); !(c > 0) || f < v.Threshold*c {
			break
		}
		from -= steadyThird
	}
	for !(long[from].Failed > 0) {
		from++
	}
	v.Fire, v.Slow, v.Reason, v.Onset, v.CleanRun, v.Clear = true, true, "", from, 0, false
	v.Observed = failed / calls
	v.Peak = math.Max(v.Peak, v.Observed)
	return v
}

// Since — uzun halkanın son n dakikası.
func Since(long []Sample, n int64) []Sample {
	return long[max(0, len(long)-int(max(0, min(n, LongRing)))):]
}

// Patient — açık hata olayının temiz sayımı. Dakikada birkaç başarısız istekli
// arızada 5 sessiz dakika rastlantıdır; sessizlik, arıza sürseydi patience kadar
// hata görülecek süreyi doldurana dek olay kapanmaz. long olayın başından
// beridir (Since); slow: olayı Steady açtı.
func Patient(long []Sample, v Verdict, base, rate float64, slow bool) Verdict {
	first, last, total := -1, -1, 0.0
	for i, s := range long {
		if s.OK && s.Failed > 0 {
			if first < 0 {
				first = i
			}
			last, total = i, total+s.Failed
		}
	}
	if first < 0 {
		return v
	}
	// Kapanış sınırı olağan ile eşiğin ortasıdır; eşiğin hemen altında salınan
	// arıza kapanıp açılmasın.
	limit := base + (v.Threshold-base)/2
	need := int(math.Ceil(patience * float64(last-first+1) / total))
	// Görülen hatalar olağan düzeydeyse (devralınan, çoktan bitmiş olay) beklenecek
	// bir arıza yoktur.
	if c, _, _, _ := sum(long[first : last+1]); need <= window || total < limit*c {
		return v
	}
	need = min(need, steadyWin)
	n, run, calls, failed := 0, 0, 0.0, 0.0
	for i := len(long) - 1; i >= 0; i-- {
		if !long[i].OK { // ölçülmemiş ya da isteksiz dakika ne temiz ne bozuk
			continue
		}
		run++
		calls, failed = calls+long[i].Load, failed+long[i].Failed
		if run >= need && (failed < limit*calls || TailP(failed, rate*calls) >= chanceP) {
			n = run
		}
	}
	switch {
	case n > 0:
		v.CleanRun = max(v.CleanRun, n)
	case slow:
		v.CleanRun, v.Clear = 0, false
	default:
		v.CleanRun, v.Clear = min(v.CleanRun, window-1), false
	}
	return v
}

// Recent — son 30 dakikanın hata oranı: Steady'nin açtığı olayda "şimdi" budur,
// 5 dakikalık değer 0 ile %20 arasında oynar.
func Recent(long []Sample) float64 {
	c, f, _, _ := sum(long[max(0, len(long)-steadyWin):])
	if !(c > 0) {
		return 0
	}
	return f / c
}

func sum(w []Sample) (calls, failed float64, bad, seen int) {
	for _, s := range w {
		if !s.OK {
			continue
		}
		seen++
		calls, failed = calls+s.Load, failed+s.Failed
		if s.Failed > 0 {
			bad++
		}
	}
	return calls, failed, bad, seen
}
