package sim

import (
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/problemcore"
)

func pr(root, conf, prio, status string) problemcore.Problem {
	return problemcore.Problem{OpenNs: 1, Status: status, Priority: prio, Root: problemcore.Root{Entity: root, Confidence: conf}}
}

func TestScore(t *testing.T) {
	with := func(p problemcore.Problem, f func(*problemcore.Problem)) problemcore.Problem { f(&p); return p }
	good := pr("svc:siparis", "weak", "P1", "closed")
	list := func(ps ...problemcore.Problem) []problemcore.Problem { return ps }
	for _, c := range []struct {
		name, key string
		o         Outcome
		fails     []string // her biri bir düşüşün öneki; boş = geçer
	}{
		{"geçer", "2", Outcome{Problems: list(good), Notifications: 1, DetectMin: 10, CloseMin: 20}, nil},
		{"analiz, geçici ve birleşen sayılmaz", "2", Outcome{Problems: list(good, pr("x", "", "P1", "transient"), pr("x", "", "P1", "analysis"), pr("x", "", "P1", "merged")), Notifications: 1, DetectMin: 8, CloseMin: 15}, nil},
		{"geç tespit ve kapanış", "2", Outcome{Problems: list(good), Notifications: 1, DetectMin: 11, CloseMin: 21}, []string{"tespit", "kapanış"}},
		{"kaçan arıza", "2", Outcome{DetectMin: -1, CloseMin: -1}, []string{"Problem sayısı", "bildirim", "tespit", "kapanış"}},
		{"yanlış kök", "2", Outcome{Problems: list(pr("svc:x", "strong", "P1", "open")), Notifications: 1}, []string{FailRootWrong}},
		{"belirsiz kök", "2", Outcome{Problems: list(pr("svc:x", "unclear", "P1", "open")), Notifications: 1}, []string{FailRootUnclear}},
		{"öncelik", "2", Outcome{Problems: list(pr("svc:siparis", "", "P2", "open")), Notifications: 1}, []string{"öncelik"}},
		{"tavan ve bütçe", "2", Outcome{Problems: list(good), Notifications: 1, Dropped: 2, StepMax: time.Second}, []string{"tavan", "adım"}},
		{"zayıf güven şart", "17c", Outcome{Problems: list(pr("svc:c", "strong", "P2", "open")), Notifications: 1}, []string{"kök güveni"}},
		{"iki ayrı kök", "19", Outcome{Problems: list(pr("svc:b", "", "P2", "open"), pr("svc:a", "", "P2", "open")), Notifications: 2}, nil},
		{"aynı kök iki kez", "19", Outcome{Problems: list(pr("svc:b", "", "P2", "open"), pr("svc:b", "", "P2", "open")), Notifications: 2}, []string{FailRootWrong}},
		{"adsız kök", "46", Outcome{Problems: list(pr("thanos", "", "P2", "open"), pr("svc:arama", "", "P2", "open")), Notifications: 2}, nil},
		{"tekrar eden tek kök", "20", Outcome{Problems: list(pr("svc:teklif", "", "P2", "closed"), pr("svc:teklif", "", "P2", "closed")), Notifications: 2}, nil},
		{"gürültü sessiz", "32", Outcome{Problems: list(pr("svc:profil", "", "", "transient")), DetectMin: -1, CloseMin: -1}, nil},
		{"gürültü Problem açtı", "32", Outcome{Problems: list(pr("svc:profil", "", "", "open")), Notifications: 1}, []string{"Problem sayısı", "bildirim"}},
		{"sık tekrar işareti", "23", Outcome{Problems: list(pr("svc:puan", "", "P2", "open"))}, []string{"sık tekrar"}},
		{"bakım işareti", "24", Outcome{Problems: list(with(pr("db:ortak", "", "P1", "open"), func(p *problemcore.Problem) { p.Maint = true }))}, nil},
		{"birleşen yok", "21", Outcome{Problems: list(pr("db:ortak", "", "", "open")), Notifications: 1}, []string{"birleşen"}},
		{"deploy sonrası", "6", Outcome{Problems: list(with(pr("svc:odeme", "", "P2", "open"), func(p *problemcore.Problem) { p.Root.Reason = "Yeni sürüm hata" })), Notifications: 1}, nil},
		{"cluster başlıkta yok", "14", Outcome{Problems: list(pr("svc:arama@cluster-b", "", "", "open")), Notifications: 1}, []string{"başlıkta"}},
		{"ilgili bağı yok", "40", Outcome{Problems: list(pr("svc:stok", "", "", "open"), pr("queue:stok/hareket", "", "", "open")), Notifications: 2}, []string{"ilgili"}},
	} {
		r := Score(scenario(t, c.key), 30, c.o)
		if r.Pass != (len(c.fails) == 0) || len(r.Fails) != len(c.fails) || r.OffsetSec != 30 {
			t.Errorf("%s: %+v", c.name, r)
			continue
		}
		for i, f := range c.fails {
			if !strings.HasPrefix(r.Fails[i], f) {
				t.Errorf("%s: %q, beklenen önek %q", c.name, r.Fails[i], f)
			}
		}
	}
}
