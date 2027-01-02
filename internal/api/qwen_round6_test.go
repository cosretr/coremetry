package api

// qwen_round6_test.go — dal incelemesinin (2027-01-02) regresyonları.

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/trword"
)

func TestTurnClockMidnight(t *testing.T) {
	for _, c := range []struct{ now, q, want string }{
		// 23:30 — az önce geçen saat bu gecedir, bir önceki gece değil
		{"2027-01-02 23:30", "gece 22-23 arası ne oldu", "01-02 22:00→01-02 23:00"},
		{"2027-01-02 23:30", "bu gece 22-23 nasıldı", "01-02 22:00→01-02 23:00"},
		{"2027-01-02 23:30", "dün gece 22-23 arası", "01-01 22:00→01-01 23:00"},
		{"2027-01-02 23:30", "gece 2-3 arası", "01-02 02:00→01-02 03:00"},
		{"2027-01-02 23:30", "22-23 arası", "01-02 22:00→01-02 23:00"},
		{"2027-01-02 23:30", "gece 23 ile 1 arası", "01-02 23:00→01-02 23:30"}, // sürüyor: şimdiye kadar
		// 00:30 — gün döndü, geçen gece dünün akşamında başladı
		{"2027-01-03 00:30", "gece 22-23 arası ne oldu", "01-02 22:00→01-02 23:00"},
		{"2027-01-03 00:30", "bu gece 22-23 nasıldı", "01-02 22:00→01-02 23:00"},
		{"2027-01-03 00:30", "dün gece 22-23 arası", "01-02 22:00→01-02 23:00"},
		{"2027-01-03 00:30", "22-23 arası nasıldı", "01-02 22:00→01-02 23:00"},
		{"2027-01-03 00:30", "gece 23 ile 1 arası", "01-02 23:00→01-03 00:30"},
		{"2027-01-03 00:30", "gece 2-3 arası", "01-02 02:00→01-02 03:00"},
		{"2027-01-03 00:30", "bu akşam 20-21 arası nasıldı", "01-02 20:00→01-02 21:00"},
		// gündüz — son gece
		{"2027-01-02 14:00", "gece 22-23 arası ne oldu", "01-01 22:00→01-01 23:00"},
		{"2027-01-02 14:00", "bu gece 3 te ne oldu", "01-02 02:30→01-02 03:30"},
		{"2027-01-02 14:00", "gece 11 ile 1 arası", "01-01 23:00→01-02 01:00"},
	} {
		now := r4At(c.now)
		r := resolveChatState(stateResolveIn{Question: c.q, Now: now, Loc: r4Loc, Services: []string{"checkout"}, ArgFill: true})
		if got := r4Win(r.Next, now); !r.WindowSet || got != c.want {
			t.Errorf("%s %q → %s (set=%v gelecek=%q), beklenen %s", c.now, c.q, got, r.WindowSet, r.FutureWindow, c.want)
		}
	}
}

func TestTurnClockTomorrow(t *testing.T) {
	for _, c := range []struct{ now, q, future, back, again string }{
		{"2027-01-02 17:20", "yarın 10-11 arası nasıl olur", "03/01 pazar 10:00–11:00", "01-02 10:00→01-02 11:00", "bugün 10-11 arası nasıl olur"},
		{"2027-01-02 01:20", "yarın 10-11 arası", "03/01 pazar 10:00–11:00", "01-01 10:00→01-01 11:00", "dün 10-11 arası"},
		{"2027-01-02 17:20", "yarın gece 22-23 arası", "03/01 pazar 22:00–23:00", "01-01 22:00→01-01 23:00", "dün gece 22-23 arası"},
		{"2027-01-02 17:20", "bugün 20-21 arası", "02/01 cumartesi 20:00–21:00", "01-01 20:00→01-01 21:00", "dün 20-21 arası"},
	} {
		now := r4At(c.now)
		r := resolveChatState(stateResolveIn{Question: c.q, Now: now, Loc: r4Loc, ArgFill: true})
		if r.WindowSet || r.FutureWindow != c.future {
			t.Errorf("%s %q: pencere kuruldu ya da etiket yanlış: set=%v %q", c.now, c.q, r.WindowSet, r.FutureWindow)
			continue
		}
		if got := r4Win(ChatContext{RangeS: r.FutureBack.RangeS, WinToMs: r.FutureBack.ToMs}, now); got != c.back {
			t.Errorf("%s %q geri → %s, beklenen %s", c.now, c.q, got, c.back)
		}
		if got := pastQuestion(c.q, r.FutureBack.ToMs, now, r4Loc); got != c.again {
			t.Errorf("%q kabul sorusu %q, beklenen %q", c.q, got, c.again)
		}
		if a := futureWindowAnswerTR(r.FutureWindow, r.FutureBack.Label); !strings.Contains(a, "henüz gelmedi") {
			t.Error(a)
		}
	}
	// Soru yarını değil şimdiyi soruyor.
	now := r4At("2027-01-02 17:20")
	if r := resolveChatState(stateResolveIn{Question: "yarın 10'da deploy var, checkout hazır mı", Now: now, Loc: r4Loc, ArgFill: true}); r.FutureWindow != "" || r.WindowSet {
		t.Errorf("yarınki plan pencere sanıldı: %+v", r)
	}
}

func TestTurnClockCountsAreNotHours(t *testing.T) {
	now := r4At("2027-01-02 17:20")
	for _, q := range []string{
		"en yavaş 10-15 servis", "en yavaş 10-15 servisi göster", "10-15 yavaş endpoint listele", "en hatalı 10-15 operasyon",
		"10-15 trace göster", "en yavaş 10-12 sorgu hangisi", "10-15 log satırı yeter", "10-20 pod var mı", "en yavaş 10-15",
		"dün en yavaş 10-15 servis", "dün 10-15 endpoint göster", "ilk 10-15 problem", "en yavaş 10-15 arası servis", "10-15 en yavaş sorgu",
		"son deploydan sonra 10-15 exception", "10 ile 15 servis arasında",
	} {
		c := resolveTurnClock(normalizeGuidedMsg(q), ChatContext{}, false, false, now, r4Loc)
		if c.Set || c.Future != "" {
			t.Errorf("%q saat sanıldı: %+v", q, c)
		}
	}
	for q, want := range map[string]string{
		"dün 10-11 servis nasıldı":            "01-01 10:00→01-01 11:00",
		"10-11 arası servis yavaş mıydı":      "01-02 10:00→01-02 11:00",
		"saat 10-12 servis nasıldı":           "01-02 10:00→01-02 12:00",
		"dün 10-11 arası en yavaş servis":     "01-01 10:00→01-01 11:00",
		"10:00-11:30 servis hataları nasıldı": "01-02 10:00→01-02 11:30",
	} {
		r := resolveChatState(stateResolveIn{Question: q, Now: now, Loc: r4Loc, ArgFill: true})
		if got := r4Win(r.Next, now); !r.WindowSet || got != want {
			t.Errorf("%q → %s (set=%v), beklenen %s", q, got, r.WindowSet, want)
		}
	}
}

var r6Slow = []chstore.SlowQueryRow{{DBQueryStat: chstore.DBQueryStat{Statement: "SELECT 1", Count: 5, P95Ms: 10}}}

// Geçmişte biten pencerede "son X" yazılmaz.
func TestSlowEvidenceWindowText(t *testing.T) {
	now := r4At("2027-01-02 17:20")
	if got := slowWindowTR(r4At("2027-01-01 22:00"), r4At("2027-01-01 23:00"), now, r4Loc); got != "01/01 cuma 22:00–23:00" {
		t.Errorf("geçmiş pencere: %q", got)
	}
	if got := slowWindowTR(now.Add(-time.Hour), now.Add(-time.Minute), now, r4Loc); !strings.HasPrefix(got, "son ") {
		t.Errorf("canlı pencere: %q", got)
	}
	if got := slowServiceTextTR("checkout", "01/01 cuma 22:00–23:00", nil, nil, r6Slow, nil); strings.Contains(got, "son ") || !strings.Contains(got, "22:00–23:00") {
		t.Error(got)
	}
}

// Liste okunamadı, servisin kendi örneği okundu: kanıt eksik olduğunu söyler.
func TestSlowEvidencePartialList(t *testing.T) {
	prev := slowReadsSeam
	t.Cleanup(func() { slowReadsSeam = prev })
	own := "t9"
	slowReadsSeam = &slowReads{
		own: func(context.Context, string, time.Time, time.Time) (string, error) { return own, nil },
		list: func(context.Context, chstore.TraceFilter) ([]chstore.TraceRow, error) {
			return nil, errors.New("timeout")
		},
		spans: func(context.Context, string) ([]chstore.SpanRow, error) { return r3Spans(), nil },
		db: func(context.Context, time.Time, time.Time, string) ([]chstore.SlowQueryRow, error) {
			return r6Slow, nil
		},
	}
	to := time.Now()
	got := (&Server{}).slowServiceEvidence(context.Background(), func(string, any) {}, "checkout", "", to.Add(-time.Hour), to)
	if !strings.Contains(got, "Kanıt EKSİK") || !strings.Contains(got, "SELECT orders") {
		t.Errorf("kısmi kanıt söylenmedi:\n%s", got)
	}
	own = ""
	got = (&Server{}).slowServiceEvidence(context.Background(), func(string, any) {}, "checkout", "", to.Add(-time.Hour), to)
	if strings.Contains(got, "EKSİK") || !strings.Contains(got, "En yavaş istekler okunamadı") {
		t.Errorf("örnek de yokken: %s", got)
	}
}

// Pencereden sonra açılan problem kök neden ve operasyon sağlığında da yazılır;
// v2 dışında not haritası yoktur ve kanıt metni eskisidir.
func TestProblemStartNoteEverywhere(t *testing.T) {
	to := time.Date(2027, 1, 1, 22, 0, 0, 0, time.UTC)
	probs := []chstore.Problem{{ID: "b", Service: "s", RuleName: "p99 > 1s sustained 10 min", StartedAt: to.Add(time.Hour).UnixNano()}}
	v2 := withCosreV2Loop(context.Background())
	for name, notes := range map[string]map[string]string{"problemNotes": (&Server{}).problemNotes(v2, probs, to), "problemClockNotes": problemClockNotes(v2, probs, to)} {
		ev := renderProblemsEvidenceTR(probs, "", "", to, problemsTotal{n: 1, known: true}, notes)
		if !strings.Contains(ev, "SONRA açıldı") || !strings.Contains(ev, problemRecordNoteTR) || !strings.Contains(ev, "10 dk boyunca") {
			t.Errorf("%s: %s", name, ev)
		}
	}
	if n := (&Server{}).problemNotes(context.Background(), probs, to); n != nil {
		t.Fatalf("v2 dışında not: %v", n)
	}
	plain := renderProblemsEvidenceTR(probs, "", "", to, problemsTotal{n: 1, known: true}, nil)
	if strings.Contains(plain, problemRecordNoteTR) || strings.Contains(plain, "SONRA") || !strings.Contains(plain, "sustained 10 min") {
		t.Errorf("v2 dışı metin değişti: %s", plain)
	}
	// Notsuz çağrı kalırsa o yüzey sessizce eski yazıma döner.
	for _, f := range []string{"copilot_guided.go", "copilot_service_report.go"} {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, ln := range strings.Split(string(src), "\n") {
			if strings.Contains(ln, "renderProblemsEvidenceTR(probs, ") && !strings.Contains(ln, "Notes") {
				t.Errorf("%s:%d not haritası verilmiyor", f, i+1)
			}
		}
	}
}

// Modelin kendi cevabı kanıt değildir; önceki turda aracın okuduğu değer kanıttır.
func TestAssistantTextIsNotEvidence(t *testing.T) {
	msgs := []copilot.ChatMessage{
		{Role: "user", Text: "checkout nasıl"},
		{Role: "assistant", Text: "p99 812 ms, hata oranı %3,4 ve 5120 istek var."},
		{Role: "user", Text: "emin misin"},
	}
	again := "Evet: p99 812 ms, hata oranı %3,4."
	v := &answerVerifyTurn{}
	v.noteAsked(msgs)
	if got := v.ungroundedValues(again); len(got) != 2 {
		t.Errorf("uydurma sayı yinelenince kanıtlı sayıldı: %q", got)
	}
	// Aynı değerleri önceki turda araç okudu.
	v = &answerVerifyTurn{}
	v.noteAsked(msgs)
	v.noteState(&chatContextState{ctx: ChatContext{Read: readValuesOf(nil, `{"p99_ms":812,"error_rate_pct":3.4}`)}})
	if got := v.ungroundedValues(again); len(got) != 0 {
		t.Errorf("aracın okuduğu değer işaretlendi: %q", got)
	}
	// Kullanıcının yazdığı eşik onun sözüdür.
	v = &answerVerifyTurn{}
	v.noteAsked([]copilot.ChatMessage{{Role: "user", Text: "p99 700 ms üstü ve %5 hata için alarm kurulur mu"}})
	if got := v.ungroundedValues("700 ms ve %5 eşikleri yazılabilir."); len(got) != 0 {
		t.Errorf("kullanıcının değeri işaretlendi: %q", got)
	}
}

// Vardiya özetinin yeni yazımı yalnız v2'de; vardiya sayfası eskisi gibi.
func TestShiftTimeStyle(t *testing.T) {
	to := time.Date(2027, 1, 1, 22, 0, 0, 0, time.UTC)
	at := to.Add(-10 * time.Minute).UnixNano()
	if got := shiftTimeTR(at, to, nil); got != "10dk önce" {
		t.Error(got)
	}
	if got := shiftTimeTR(at, to, time.UTC); got != "01.01 21:50" {
		t.Error(got)
	}
}

// Aynı sayının tek adı var: kanıt, tablo ve modele giden özet "span" der.
func TestRankCountHasOneName(t *testing.T) {
	rows := []chstore.ErrorRank{{Name: "svc-a", Spans: 200, Errors: 5}}
	v := rankTailView{RangeS: 3600, Rows: rankRowsOf(rows, nil)}
	for _, s := range []string{renderTopErrorsTR("x", rows, 3600, "servis"), renderRankTailTR(v), rankTailBriefTR(v), rankTailNoteTR(v)} {
		if l := strings.ToLower(s); strings.Contains(l, "istek") || !strings.Contains(l, "span") {
			t.Error(s)
		}
	}
}

// "Neyse boşver, alarm nasıl kurulur": eski servis ne durumda ne cevapta kalır.
func TestDroppedSubjectHowTo(t *testing.T) {
	now := r4At("2027-01-02 17:20")
	prev := ChatContext{Service: "checkout", Operation: "POST /pay", Trace: "abc", RangeS: 3600, RangeExplicit: true, Address: addressSiz, UpdatedAt: now.UnixNano()}
	ask := func(q string) stateResolveOut {
		return resolveChatState(stateResolveIn{Question: q, Prev: prev, HasPrior: true, Now: now, Loc: r4Loc, Services: []string{"checkout"}, ArgFill: true})
	}
	for _, q := range []string{"Neyse boşver, alarm nasıl kurulur", "neyse bosver, alarm nasil kurulur", "vazgeçtim, panel nereden eklenir"} {
		r := ask(q)
		if r.Next.Service != "" || r.Next.Operation != "" || r.Next.Trace != "" || r.InheritService || r.InheritWindow || r.Next.Address != addressSiz {
			t.Errorf("%q eski özneyi taşıyor: %+v", q, r)
		}
	}
	for _, q := range []string{"boşver, loglara bak", "peki neden yavaş"} {
		if r := ask(q); !r.InheritService {
			t.Errorf("%q servisi düşürdü", q)
		}
	}
	a := &answerSubject{svcs: []string{"checkout"}}
	if got := a.ensureNamed(true, "alarm nasıl kurulur", "Alarmlar sayfasını aç."); got != "Alarmlar sayfasını aç." {
		t.Error(got)
	}
	if got := a.ensureNamed(true, "durum nasıl", "Hata yok."); !strings.HasPrefix(got, "`checkout`") {
		t.Error(got)
	}
}

// v2 kapalı kurulumda sözcük eşleşmesi v1.0.60 ile aynıdır.
func TestChatMatchingFollowsV2Flag(t *testing.T) {
	t.Cleanup(func() { trword.SetEnabled(true) })
	if normalizeGuidedMsg("neden yavas") != "neden yavaş" || !hasHowToShape(guidedTokens("nereden ayarlanır")) {
		t.Fatal("v2 açıkken düzeltme çalışmalı")
	}
	trword.SetEnabled(false)
	if normalizeGuidedMsg("neden yavas") != "neden yavas" || hasHowToShape(guidedTokens("nereden ayarlanır")) {
		t.Error("v2 kapalıyken eski eşleşme korunmalı")
	}
}
