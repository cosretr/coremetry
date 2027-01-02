package api

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcp"
)

// Bağımsız inceleme (2027-01-02): yanlış pencere, yanlış özne, sessiz okunamadı.

func TestTurnClockNoonAndOngoing(t *testing.T) {
	now := r4At("2027-01-02 16:20")
	for q, want := range map[string]string{
		"12-1 arası nasıldı":                        "01-02 12:00→01-02 13:00",
		"öğlen 12 ile 1 arası hata var mıydı":       "01-02 12:00→01-02 13:00",
		"sabah 10-2 arası":                          "01-02 10:00→01-02 14:00",
		"dün 9-5 arası nasıldı":                     "01-01 09:00→01-01 17:00",
		"gece 11-1 arası":                           "01-01 23:00→01-02 01:00",
		"dün 22-2 arası":                            "01-01 22:00→01-02 02:00",
		"dün 11:00-01:00 arası":                     "01-01 11:00→01-02 01:00", // 24 saatlik yazım
		"2 saat önce başlayan hata hala sürüyor mu": "01-02 13:50→01-02 16:20",
		"2 saat önce ne oldu":                       "01-02 13:50→01-02 14:50",
		"akşama doğru yavaşladı mı":                 "01-01 18:00→01-02 00:00",
	} {
		r := resolveChatState(stateResolveIn{Question: q, Now: now, Loc: r4Loc, Services: []string{"checkout"}, ArgFill: true})
		if got := r4Win(r.Next, now); !r.WindowSet || got != want {
			t.Errorf("%q → %s (set=%v), beklenen %s", q, got, r.WindowSet, want)
		}
	}
	for _, q := range []string{"aksama var mı", "serviste aksamalar sürüyor mu"} { // arıza, akşam değil
		if r := resolveChatState(stateResolveIn{Question: q, Now: now, Loc: r4Loc, ArgFill: true}); r.WindowSet {
			t.Errorf("%q pencere kurdu: %s", q, r4Win(r.Next, now))
		}
	}
	// Yılsız yakın gelecek geçen yıl değildir; uzak tarih en son geçendir.
	if r := resolveChatState(stateResolveIn{Question: "3 ocak 10-11 arası", Now: now, Loc: r4Loc, ArgFill: true}); r.WindowSet || r.FutureWindow == "" {
		t.Errorf("3 ocak: set=%v future=%q", r.WindowSet, r.FutureWindow)
	}
}

func TestPodPageOtherService(t *testing.T) {
	in := subjectPrefetchIn{Pod: "card-service-7d9f-x2x1", PodService: "card-service", RangeS: 3600, Offered: func(string) bool { return true }}
	for _, c := range []struct {
		q, svc string
		want   bool
	}{
		{"bu pod nasıl", "", true}, {"card-service-7d9f-x2x1 restart oldu mu", "card-service", true}, {"card-service nasıl", "card-service", true},
		{"auth-service nasıl", "auth-service", false}, {"auth-service restart oldu mu", "", false}, {"payments nasıl", "payments", false},
	} {
		in.Question, in.Service = c.q, c.svc
		if got := podPageAsk(in); got != c.want {
			t.Errorf("%q: %v", c.q, got)
		}
	}
}

func TestFleetSlowedReadsChange(t *testing.T) {
	in := subjectPrefetchIn{RangeS: 3600, Offered: func(string) bool { return true }}
	for q, want := range map[string]string{"hangi servisler yavaşladı": "get_correlated_changes", "en yavaş servis hangisi": "list_services"} {
		in.Question = q
		if tool, _, ok := subjectPrefetchPlan(in); !ok || tool != want {
			t.Errorf("%q → %s", q, tool)
		}
	}
}

// Saat çifti servis adı sanılınca sayfanın servisi düşüyor, hiçbir şey okunmuyordu.
func TestClockPairIsNotAName(t *testing.T) {
	in := subjectPrefetchIn{Question: "dün 22-23 arası neden yavaştı", PageService: "orders-api", RangeS: 3600, WindowStated: true, Offered: func(string) bool { return true }}
	if tool, args, ok := subjectPrefetchPlan(in); !ok || tool != "problems" || !strings.Contains(string(args), "orders-api") {
		t.Errorf("%s %s %v", tool, args, ok)
	}
	if !namesIdentifier("auth-service nasıl") || namesIdentifier("10.30-11.15 arası nasıl") {
		t.Error("tanımlayıcı ayrımı")
	}
}

func TestUnreadIsSaid(t *testing.T) {
	boom := errors.New("code: 159, message: Timeout exceeded")
	if got := opErrMessagesOrUnreadTR(chstore.ErrorProfile{}, boom, nil, 3600); !strings.Contains(got, "okunamadı") {
		t.Errorf("hata listesi: %q", got)
	}
	if got := slowGapsTR("orders-api", "prod", boom); !strings.Contains(got, "okunamadı") || !strings.Contains(got, "bütün ortamları") {
		t.Errorf("yavaş okuma: %q", got)
	}
	if got := slowGapsTR("orders-api", "", nil); got != "" {
		t.Errorf("eksik yokken yazı: %q", got)
	}
	explainStoreSeam = r8FailStore{}
	t.Cleanup(func() { explainStoreSeam = nil })
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	if got := (&Server{}).latencyProblemContext(context.Background(), "orders-api", now.Add(-time.Hour), now); strings.Count(got, "could not be read") != 2 {
		t.Errorf("problem kanıtı: %q", got)
	}
}

type r8FailStore struct{ explainStore }

func (r8FailStore) ServiceWindowRED(context.Context, string, time.Time, time.Time) (chstore.ServiceWindowRED, error) {
	return chstore.ServiceWindowRED{}, errors.New("timeout")
}

// Sorgunun kendi hatası "bulunamadı" sınıfına düşse de gizlenmez.
func TestStoreExceptionNotCallerError(t *testing.T) {
	if !mcpCallerError(mcp.ToolErrNotFound) || !storeExceptionRe.MatchString("read: code: 47, message: Unknown identifier x") ||
		storeExceptionRe.MatchString("service not found") {
		t.Error("sınıflama")
	}
}

func TestPastSnapshotTitle(t *testing.T) {
	from, to, now := r4At("2027-01-01 22:00"), r4At("2027-01-01 23:00"), r4At("2027-01-02 06:00")
	const snap = "Servis: orders-api (son 60 dakika)\nRED: x\n"
	if got := pastSnapshotTR(snap, true, from, to, now, r4Loc); strings.Contains(got, "son ") || !strings.Contains(got, "22:00–23:00)\nRED: x") {
		t.Errorf("geçmiş: %q", got)
	}
	if pastSnapshotTR(snap, false, from, to, now, r4Loc) != snap || pastSnapshotTR(snap, true, from, to, to, r4Loc) != snap {
		t.Error("v1 ve canlı pencere aynen kalır")
	}
}
