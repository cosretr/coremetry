package api

// chat_clock_periods_test.go — iki dönemli sorular: her saat aralığı kendi
// gününü ve gün dilimini taşır. Hepsi SAF; cümleye değil kurala pin.

import (
	"testing"
	"time"
)

func clockWinOf(w stateWindow, now time.Time) string {
	if w.RangeS == 0 {
		return ""
	}
	return r4Win(ChatContext{RangeS: w.RangeS, WinToMs: w.ToMs}, now)
}

func TestTurnClockTwoPeriods(t *testing.T) {
	now := r4At("2027-01-02 17:20")
	abs := func(from, to, base string) *ChatContext {
		a, b := r4At(from), r4At(to)
		return &ChatContext{Service: "checkout", RangeS: int64(b.Sub(a) / time.Second), WinToMs: b.UnixMilli(), RangeExplicit: true, CompareBase: base, UpdatedAt: now.UnixNano()}
	}
	dun2022 := abs("2027-01-01 20:00", "2027-01-01 22:00", "")
	sabah := abs("2027-01-02 09:00", "2027-01-02 11:00", "shift_1440m")
	oglen := abs("2027-01-02 12:00", "2027-01-02 14:00", "shift_180m")
	rel := &ChatContext{Service: "checkout", CompareBase: "yesterday", UpdatedAt: now.UnixNano()}
	for _, c := range []struct {
		q               string
		prev            *ChatContext
		want, base, win string // pencere, kıyas tabanı, tabanın tam penceresi
	}{
		// gün yalnız kendi aralığınındır
		{"16-17:30 arası ile dün 20-22yi kıyasla", dun2022, "01-02 16:00→01-02 17:20", "shift_1200m", "01-01 20:00→01-01 22:00"},
		{"dün 20-22 ile bugün 16-17:30 kıyasla", nil, "01-02 16:00→01-02 17:20", "shift_1200m", "01-01 20:00→01-01 22:00"},
		{"16-17 bugün, 20-22 dün, hangisi kötü", nil, "01-02 16:00→01-02 17:00", "shift_1200m", "01-01 20:00→01-01 22:00"},
		{"dün sabah 9-11 e göre bugün sabah 9-11 nasıldı", nil, "01-02 09:00→01-02 11:00", "shift_1440m", "01-01 09:00→01-01 11:00"},
		{"dün akşam 8-10 ile bu sabah 8-10 arasını kıyasla", nil, "01-02 08:00→01-02 10:00", "shift_720m", "01-01 20:00→01-01 22:00"},
		{"dün 10-11 ile 11-12 kıyasla", nil, "01-01 11:00→01-01 12:00", "shift_60m", "01-01 10:00→01-01 11:00"},
		// "göre" geçmeyen kıyas
		{"dün akşam 20-22 arasına bakınca bu akşamüstü nasıl, yavaşladı mı burası", nil, "01-02 16:00→01-02 17:20", "shift_1200m", "01-01 20:00→01-01 22:00"},
		{"dün 20-22 arası kötüydü, bu sabah düzeldi mi", nil, "01-02 06:00→01-02 12:00", "shift_840m_120m", "01-01 20:00→01-01 22:00"},
		// gece aşan aralık
		{"dün akşam 11 ile sabah 6 arası neler patlamış", nil, "01-01 23:00→01-02 06:00", "", ""},
		{"dün akşam 11'den bu sabah 6'ya kadar ne oldu", nil, "01-01 23:00→01-02 06:00", "", ""},
		{"akşam 11 ile sabah 6 arası", nil, "01-01 23:00→01-02 06:00", "", ""},
		{"dün 23:00 ile bugün 06:00 arası", nil, "01-01 23:00→01-02 06:00", "", ""},
		{"dün sabah 9 ile akşam 6 arası", nil, "01-01 09:00→01-01 18:00", "", ""},
		// öğlen
		{"e hangi operasyon bozmuş peki öğlen", oglen, "01-02 12:00→01-02 14:00", "", ""},
		{"öğlen nasıldı", nil, "01-02 12:00→01-02 14:00", "", ""},
		{"peki öğlen", abs("2027-01-02 12:30", "2027-01-02 13:30", ""), "01-02 12:30→01-02 13:30", "", ""},
		{"peki öğleden sonra", oglen, "01-02 12:00→01-02 14:00", "", ""},
		{"peki bütün sabah nasıldı", sabah, "01-02 06:00→01-02 12:00", "", ""},
		{"öğleden sonra nasıldı", nil, "01-02 12:00→01-02 17:20", "", ""},
		{"öğlen 12-2 arası", nil, "01-02 12:00→01-02 14:00", "", ""},
		{"öğlen 1-2 arası", nil, "01-02 13:00→01-02 14:00", "", ""},
		// reddedilen zaman
		{"öğlen değil, 10-12 arası", nil, "01-02 10:00→01-02 12:00", "", ""},
		{"bugün değil dün 10-11 arası", nil, "01-01 10:00→01-01 11:00", "", ""},
		// yalnız tabanı düzelten söz
		{"dün akşam demiştim öğlen değil, 18 22 arası ile bak", rel, "01-02 13:20→01-02 17:20", "shift_1160m", "01-01 18:00→01-01 22:00"},
		{"dün akşam demiştim, 18-22 arası ile bak", sabah, "01-02 09:00→01-02 11:00", "shift_900m", "01-01 18:00→01-01 22:00"},
		{"peki dün 18-22 arası", sabah, "01-01 18:00→01-01 22:00", "", ""},
		// tarihli iki gün: önceki turun saatleri ikisine de uygulanır
		{"ben 1 ocak ile 2 ocağı sordum, bugün 2 ocak. tekrar söyle", sabah, "01-02 09:00→01-02 11:00", "shift_1440m", "01-01 09:00→01-01 11:00"},
		{"1 ocak ile 2 ocağı karşılaştır", nil, "01-02 00:00→01-02 17:20", "shift_1440m", "01-01 00:00→01-01 17:20"},
		{"31 aralık ile 1 ocak arasında ne oldu", nil, "12-31 00:00→01-02 00:00", "", ""},
	} {
		in := stateResolveIn{Question: c.q, Now: now, Loc: r4Loc, Services: []string{"checkout"}, ArgFill: true}
		if c.prev != nil {
			in.Prev, in.HasPrior = *c.prev, true
		}
		r := resolveChatState(in)
		if got := r4Win(r.Next, now); !r.WindowSet || got != c.want || r.CompareBaseline != c.base || clockWinOf(r.BaseWin, now) != c.win {
			t.Errorf("%q → %s taban=%q %s (set=%v gelecek=%q)\n   beklenen %s %q %s", c.q, got, r.CompareBaseline, clockWinOf(r.BaseWin, now), r.WindowSet, r.FutureWindow, c.want, c.base, c.win)
		}
	}
}

func TestTurnClockAfterMidnightAndFuture(t *testing.T) {
	night := r4At("2027-01-03 01:20")
	for q, want := range map[string]string{
		"dün akşam 11 ile sabah 6 arası": "01-02 23:00→01-03 01:20",
		"bu akşam 8-10 arası":            "01-02 20:00→01-02 22:00",
	} {
		r := resolveChatState(stateResolveIn{Question: q, Now: night, Loc: r4Loc, ArgFill: true})
		if got := r4Win(r.Next, night); !r.WindowSet || got != want {
			t.Errorf("%q → %s (%q), beklenen %s", q, got, r.FutureWindow, want)
		}
	}
	noon := r4At("2027-01-02 15:00")
	r := resolveChatState(stateResolveIn{Question: "dün 20-22 arasına bakınca bu akşamüstü nasıl", Now: noon, Loc: r4Loc, ArgFill: true})
	if r.FutureWindow == "" || r.WindowSet {
		t.Errorf("gelmemiş dönem okundu: %+v", r)
	}
}

// Adet, eşik ve itiraz pencere kurmaz; konuşmanın penceresi kalır.
func TestTurnClockNotATime(t *testing.T) {
	now := r4At("2027-01-02 17:20")
	prev := ChatContext{Service: "checkout", RangeS: 3600, UpdatedAt: now.UnixNano()}
	for _, q := range []string{
		"10.000 ile 20.000 arası mesaj biriken kuyruk var mı", "1000 ile 2000 arası çağrı alan servisler", "10-15 servis göster",
		"27 aralık nerden çıktı, kart işlemleri probleminin başlangıç saatini nereden aldın?", "27 aralık 10-11 arası nereden çıktı",
		"o saati nereden aldın, 27 aralık yazmışsın nerden buldun",
	} {
		r := resolveChatState(stateResolveIn{Question: q, Prev: prev, HasPrior: true, Now: now, Loc: r4Loc, ArgFill: true})
		if r.WindowSet || r.FutureWindow != "" {
			t.Errorf("%q pencere kurdu: %s", q, r4Win(r.Next, now))
		}
	}
	for q, want := range map[string]string{
		"bu hata dün nereden çıktı":              "01-01 00:00→01-02 00:00",
		"dün değil mi bu":                        "01-01 00:00→01-02 00:00",
		"27 aralıkta hata nereden çıktı":         "12-27 00:00→12-28 00:00",
		"eşik 10.000, dün 10-11 arası aşıldı mı": "01-01 10:00→01-01 11:00",
		"dün normal değildi 10-11 arası ne oldu": "01-01 10:00→01-01 11:00",
		"10 ile 12 aralığında ne oldu":           "01-02 10:00→01-02 12:00",
	} {
		r := resolveChatState(stateResolveIn{Question: q, Now: now, Loc: r4Loc, ArgFill: true})
		if got := r4Win(r.Next, now); !r.WindowSet || got != want {
			t.Errorf("%q → %s (set=%v), beklenen %s", q, got, r.WindowSet, want)
		}
	}
}

func TestCompareBaseLength(t *testing.T) {
	if d, ok := compareShift("shift_840m_120m"); !ok || d != 14*time.Hour {
		t.Errorf("%v %v", d, ok)
	}
	if got := compareWindowS("shift_840m_120m", 6*3600); got != 7200 {
		t.Errorf("kıyas penceresi tabandan uzun: %d", got)
	}
	if got := compareWindowS("shift_840m", 6*3600); got != 6*3600 {
		t.Errorf("%d", got)
	}
}

// Önceki sonuca dönen tur önceki turun kesin penceresini okur; yeni süre ya da
// "şu an" yeniler, sonraki sıradan tur göreli pencereye döner.
func TestBackReferenceKeepsWindow(t *testing.T) {
	first := r4At("2027-01-02 17:32")
	ask := func(q string, prev ChatContext, now time.Time) stateResolveOut {
		return resolveChatState(stateResolveIn{Question: q, Prev: prev, HasPrior: prev.UpdatedAt > 0, Now: now, Loc: r4Loc, Services: []string{"checkout"}, ArgFill: true})
	}
	one := ask("checkout son 1 saatte hangi hatalar var", ChatContext{}, first).Next
	one.UpdatedAt = first.UnixNano()
	later := first.Add(3 * time.Minute)
	for _, q := range []string{"tamam en sonuncusunun trace ini aç, kullanıcıya yansımış mı", "onlardan biri ödeme akışında mı", "o satırı açıkla", "ikincisini aç"} {
		r := ask(q, one, later)
		if got := r4Win(r.Next, later); got != "01-02 16:32→01-02 17:32" || !r.WindowSet {
			t.Errorf("%q → %s (set=%v)", q, got, r.WindowSet)
		}
		r.Next.UpdatedAt = later.UnixNano()
		n := ask("başka hata var mı", r.Next, later.Add(time.Minute))
		if n.Next.WinToMs != 0 || !n.InheritWindow || n.Next.WinLabel != one.WinLabel {
			t.Errorf("%q sonrası pencere donuk kaldı: %+v", q, n.Next)
		}
	}
	for _, q := range []string{"onlardan biri hala sürüyor mu", "onlar son 30 dakikada da var mı", "şu an nasıl", "peki neden", "ikinci deneme neden başarısız"} {
		if r := ask(q, one, later); r.Next.WinToMs != 0 {
			t.Errorf("%q pencereyi dondurdu: %s", q, r4Win(r.Next, later))
		}
	}
}
