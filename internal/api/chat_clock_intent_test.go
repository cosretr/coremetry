package api

// chat_clock_intent_test.go — cümlenin niyeti: ikinci gün dilimi, düzeltme sözü,
// süreklilik sorusu, dilim tabanı ve saat olmayan sayı çiftleri.

import (
	"context"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/mcptools"
)

type intentCase struct{ q, want, base, win string }

func runIntent(t *testing.T, now time.Time, prev *ChatContext, cases []intentCase) {
	t.Helper()
	for _, c := range cases {
		in := stateResolveIn{Question: c.q, Now: now, Loc: r4Loc, Services: []string{"checkout", "payment"}, ArgFill: true}
		if prev != nil {
			in.Prev, in.HasPrior = *prev, true
		}
		r := resolveChatState(in)
		if got := r4Win(r.Next, now); got != c.want || r.CompareBaseline != c.base || clockWinOf(r.BaseWin, now) != c.win {
			t.Errorf("%q → %s taban=%q %s (set=%v gelecek=%q)\n   beklenen %s %q %s", c.q, got, r.CompareBaseline, clockWinOf(r.BaseWin, now), r.WindowSet, r.FutureWindow, c.want, c.base, c.win)
		}
	}
}

// Aralıktan sonra geçen "bu sabah" ancak kıyaslandığında ikinci dönemdir.
func TestClockSecondPartNeedsComparison(t *testing.T) {
	dun := "01-01 20:00→01-01 22:00"
	sabah := "01-02 06:00→01-02 12:00"
	runIntent(t, r4At("2027-01-02 17:20"), nil, []intentCase{
		{"dün 20-22 arası ne olmuş, bu sabah müşteri aradı", dun, "", ""},
		{"dün 20-22 arası yaşanan sorunun nedeni bu sabahki deploy mu", dun, "", ""},
		{"dün 20-22 arası bu sabah deploy edilen sürümle ilgili mi", dun, "", ""},
		{"dün akşam 20-22 arası hata aldık bu öğlen müşteri aradı", dun, "", ""},
		{"bu sabah müşteri aradı, dün 20-22 arası ne olmuş", dun, "", ""},
		{"dün 20-22 arası kötüydü, bu sabah nasıl", sabah, "shift_840m_120m", dun},
		{"dün 20-22 arası kötüydü bu sabah hata arttı mı", sabah, "shift_840m_120m", dun},
		{"dün 20-22 arasını bu sabahla karşılaştır", sabah, "shift_840m_120m", dun},
	})
}

// Kendi sorusu olan cümle önceki kıyasın tabanını düzeltmez.
func TestClockFixNeedsBareCorrection(t *testing.T) {
	now := r4At("2027-01-02 17:20")
	a, b := r4At("2027-01-02 09:00"), r4At("2027-01-02 11:00")
	prev := &ChatContext{Service: "checkout", RangeS: int64(b.Sub(a) / time.Second), WinToMs: b.UnixMilli(), RangeExplicit: true, CompareBase: "yesterday", UpdatedAt: now.UnixNano()}
	dun := "01-01 20:00→01-01 22:00"
	runIntent(t, now, prev, []intentCase{
		{"dün 20-22 arası hangi hatalar var, timeout değil", dun, "", ""},
		{"dün 20-22 arası normal değil mi", dun, "", ""},
		{"yanlış anladın, dün 20-22 arasındaki hataları listele", dun, "", ""},
		{"hayır dün 20-22 arası payment nasıldı", dun, "", ""},
		{"hayır dün 20-22 arası nasıldı", dun, "", ""},
		{"dün 20-22 arası nasıldı", dun, "", ""},
		{"hayır, dün 20-22 dedim", "01-02 09:00→01-02 11:00", "shift_780m", dun},
		{"dün 20-22 arası ile kıyasla", "01-02 09:00→01-02 11:00", "shift_780m", dun},
	})
}

// "Devam ediyor mu" şimdiyi sorar; donuk pencere biten hatayı sürüyor gösterirdi.
func TestContinuityAskIsNotFrozen(t *testing.T) {
	first := r4At("2027-01-02 16:00")
	now := r4At("2027-01-02 16:45")
	one := resolveChatState(stateResolveIn{Question: "checkout son 1 saatte hangi hatalar var", Now: first, Loc: r4Loc, Services: []string{"checkout"}, ArgFill: true}).Next
	one.UpdatedAt = first.UnixNano()
	ask := func(q string) string {
		return r4Win(resolveChatState(stateResolveIn{Question: q, Prev: one, HasPrior: true, Now: now, Loc: r4Loc, Services: []string{"checkout"}, ArgFill: true}).Next, now)
	}
	for _, q := range []string{"bu hata devam ediyor mu", "o hata düzeldi mi", "bu hata tekrarladı mı", "o hata sürüyor mu", "bu hata bitti mi", "bu hata yeniden oldu mu", "bu istekler azaldı mı", "bu hata arttı mı", "o hata geçti mi", "bu hatanın son durumu ne"} {
		if got := ask(q); got != "01-02 15:45→01-02 16:45" {
			t.Errorf("%q → %s", q, got)
		}
	}
	for _, q := range []string{"bu hatayı açıkla", "sonuncusunu tekrar aç", "o istek ne kadar sürdü"} {
		if got := ask(q); got != "01-02 15:00→01-02 16:00" {
			t.Errorf("%q → %s", q, got)
		}
	}
}

// Taban olarak yazılan gün dilimi kendi saatlerinde okunur, şimdiden kaydırılmaz.
func TestDayPartBaseWindow(t *testing.T) {
	now := r4At("2027-01-02 17:20")
	runIntent(t, now, nil, []intentCase{
		{"mongodb bu sabah dün sabaha göre nasıl", "01-02 06:00→01-02 12:00", "shift_1440m", "01-01 06:00→01-01 12:00"},
		{"mongodb bu sabah 9-11 arası dün sabaha göre nasıl", "01-02 09:00→01-02 11:00", "shift_1440m", "01-01 09:00→01-01 11:00"},
		{"bugün 9-11 dün öğlene göre nasıl", "01-02 09:00→01-02 11:00", "shift_1260m", "01-01 12:00→01-01 14:00"},
		{"14-16 arası sabaha göre nasıl", "01-02 14:00→01-02 16:00", "shift_480m", "01-02 06:00→01-02 12:00"},
		{"bugün 9-11 dün akşama göre nasıl", "01-02 09:00→01-02 11:00", "shift_900m", "01-01 18:00→01-02 00:00"},
		{"dün 14-16 sabaha göre nasıldı", "01-01 14:00→01-01 16:00", "shift_480m", "01-01 06:00→01-01 12:00"},
	})
	a, b := r4At("2027-01-02 09:00"), r4At("2027-01-02 11:00")
	prev := ChatContext{Service: "checkout", RangeS: int64(b.Sub(a) / time.Second), WinToMs: b.UnixMilli(), RangeExplicit: true, UpdatedAt: now.UnixNano()}
	r := resolveChatState(stateResolveIn{Question: "peki dün sabaha göre nasıl", Prev: prev, HasPrior: true, Now: now, Loc: r4Loc, ArgFill: true})
	if got := clockWinOf(r.BaseWin, now); r4Win(r.Next, now) != "01-02 09:00→01-02 11:00" || got != "01-01 09:00→01-01 11:00" {
		t.Errorf("devralınan pencere: %s taban %s", r4Win(r.Next, now), got)
	}
}

func TestTwoDayPartsCompared(t *testing.T) {
	runIntent(t, r4At("2027-01-02 17:20"), nil, []intentCase{
		{"mongodb dün sabah ile dün akşamı kıyasla", "01-01 18:00→01-02 00:00", "shift_720m", "01-01 06:00→01-01 12:00"},
		{"dün sabah ile akşamı kıyasla", "01-01 18:00→01-02 00:00", "shift_720m", "01-01 06:00→01-01 12:00"},
		{"dün akşam ile bu akşamüstünü kıyasla", "01-02 16:00→01-02 17:20", "shift_1320m", "01-01 18:00→01-02 00:00"},
		{"dün sabah ile bu sabahı kıyasla", "01-02 06:00→01-02 12:00", "shift_1440m", "01-01 06:00→01-01 12:00"},
	})
}

func TestNumberPairsThatAreNotPeriods(t *testing.T) {
	now := r4At("2027-01-02 17:20")
	runIntent(t, now, nil, []intentCase{
		{"dün 9-11 arası 2-3 pod restart etmiş", "01-01 09:00→01-01 11:00", "", ""},
		{"dün 14-16 arası 3-4 servis hata vermiş hangileri", "01-01 14:00→01-01 16:00", "", ""},
		{"dün 14-16 arası 5-10 müşteri etkilenmiş", "01-01 14:00→01-01 16:00", "", ""},
		{"2-3 pod restart etmiş dün 9-11 arası", "01-01 09:00→01-01 11:00", "", ""},
		{"geçen hafta 9-11 arası nasıldı", "12-26 09:00→12-26 11:00", "", ""},
		{"geçen haftaki 9-11 arası hatalar", "12-26 09:00→12-26 11:00", "", ""},
		{"geçen hafta 9-11 ile bugün 9-11 kıyasla", "01-02 09:00→01-02 11:00", "shift_10080m", "12-26 09:00→12-26 11:00"},
		{"geçen hafta nasıldı", "12-21 00:00→12-28 00:00", "", ""},
	})
	for _, q := range []string{"10.20 ile 10.30 sürümlerini karşılaştır", "java 17 ile 21 sürümünü karşılaştır", "hata kodu 12 ile 15 olanlar", "http 5xx oranı %10-15 arası mı"} {
		r := resolveChatState(stateResolveIn{Question: q, Now: now, Loc: r4Loc, ArgFill: true})
		if r.WindowSet || r.FutureWindow != "" || r.CompareBaseline != "" {
			t.Errorf("%q pencere kurdu: %s taban %q", q, r4Win(r.Next, now), r.CompareBaseline)
		}
	}
}

func TestDBCompareNotesLengthAndEnv(t *testing.T) {
	now := r4At("2027-01-02 17:20")
	dbCompareReadFn = func(_ context.Context, from, to time.Time) (mcptools.DBHealthData, error) {
		n := uint64(to.Sub(from)/time.Minute) * 10
		return mcptools.DBHealthData{Rows: []mcptools.DBHealthRow{{System: "mongodb", Instance: "docs-01", DBName: "docs", Calls: n, Errors: n / 100, P95Ms: 20}}}, nil
	}
	defer func() { dbCompareReadFn = nil }()
	run := func(q, env string, rangeS int64) string {
		ctx, stt := dbCompareTurn(t, q, nil, now)
		if rangeS == 0 {
			rangeS = stt.st.ctx.RangeS
		}
		r := (&Server{}).runDBCompare(ctx, func(string, any) {}, subjectPrefetchIn{Question: q, Baseline: stt.res.CompareBaseline, RangeS: rangeS, Env: env, WindowStated: stt.windowStated(), Offered: func(string) bool { return true }}, nil)
		if !r.ran {
			t.Fatalf("%q okunmadı", q)
		}
		return r.conv[1].ToolResults[0].Content
	}
	wantAll(t, run("mongodb dün 18-22 ile bugün 9-11 kıyasla", "", 0), []string{"Dönemler farklı uzunlukta"}, []string{"bütün ortamların"})
	wantAll(t, run("mongodb dün 9-11 ile bugün 9-11 kıyasla", "", 0), nil, []string{"Dönemler farklı uzunlukta"})
	wantAll(t, run("mongodb düne göre nasıl", "staging", 3*86400), []string{"Dönemler farklı uzunlukta", "bütün ortamların toplamı", "staging"}, []string{"dün aynı saatler"})
}
