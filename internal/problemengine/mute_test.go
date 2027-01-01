package problemengine

// mute_test.go — bildirim anahtarı (problem_engine.notify): kapalıyken satır
// yazılır, kanala hiçbir şey gitmez; açılınca o an açık Problemler yığılmaz.

import (
	"errors"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func setNotify(t *testing.T, on bool) {
	t.Helper()
	t.Cleanup(chstore.SetProblemEngineForTest(chstore.ProblemEngineSetting{Mode: modeOn, Notify: on}))
}

func TestMutedEngineWritesButNeverSends(t *testing.T) {
	setNotify(t, false)
	s := newShop(many(20))
	e := s.engine(lead())
	run(t, e, s.fake, 0, 10)
	if len(s.openRows()) != 20 || len(s.sent) != 0 || len(s.would) != 20 {
		t.Fatalf("satır %d, giden %d, gönderilirdi %d", len(s.openRows()), len(s.sent), len(s.would))
	}
	rep := s.reports[len(s.reports)-1]
	if rep.Live == nil || rep.Live.NotifySince != 0 || rep.WouldSend != 20 {
		t.Errorf("rapor: %+v, gönderilirdi %d", rep.Live, rep.WouldSend)
	}
	// Yeni lider aynı kayıtları yinelemez.
	e = s.engine(lead())
	run(t, e, s.fake, 11, 16)
	if len(s.sent) != 0 || len(s.would) != 20 {
		t.Fatalf("devirden sonra giden %d, gönderilirdi %d", len(s.sent), len(s.would))
	}

	// Anahtar açılıyor: o an açık 20 Problem için mail yok, sonraki açılış gider.
	setNotify(t, true)
	run(t, e, s.fake, 17, 20)
	run(t, s.engine(lead()), s.fake, 21, 25) // açıldıktan sonra devir de yığmaz
	if len(s.sent) != 0 {
		t.Fatalf("açılınca %d bildirim gitti", len(s.sent))
	}
	e = s.engine(lead())
	s.ml = append(s.ml, errRate("new", "orders", at(26), at(26)))
	run(t, e, s.fake, 26, 36)
	if len(s.sent) != 1 || s.sent[0].refire {
		t.Fatalf("yeni arıza: %+v", s.sent)
	}

	// Yeniden kapanıyor: yeni arıza yalnız kaydedilir, eskisi yeniden sayılmaz.
	setNotify(t, false)
	s.ml = append(s.ml, errRate("late", "billing", at(37), at(37)))
	run(t, e, s.fake, 37, 47)
	if len(s.sent) != 1 || len(s.would) != 21 || len(s.openRows()) != 22 {
		t.Errorf("kapanınca: giden %d, gönderilirdi %d, satır %d", len(s.sent), len(s.would), len(s.openRows()))
	}
}

// Açılışta bildirilmemiş sayılan Problem P1'e yükselirse bir kez gider.
func TestRaiseAfterUnmute(t *testing.T) {
	setNotify(t, false)
	low := errRate("b", "orders", t0, t0)
	low.Evidence = strings.ReplaceAll(low.Evidence, "500", "60")
	s := newShop(&fake{ml: []chstore.MLEvent{low}})
	e := s.engine(lead())
	run(t, e, s.fake, 0, 8)
	setNotify(t, true)
	run(t, e, s.fake, 9, 12)
	if len(s.sent) != 0 {
		t.Fatalf("açılış gitti: %+v", s.sent)
	}
	s.ml[0].Evidence = errRate("b", "orders", t0, t0).Evidence
	run(t, e, s.fake, 13, 16)
	run(t, s.engine(lead()), s.fake, 17, 22)
	if len(s.sent) != 1 || s.sent[0].prio != "P1" || !s.sent[0].refire {
		t.Errorf("yükseliş: %+v", s.sent)
	}
}

// Kimin neyi aldığı okunamıyorsa anahtar değişimi beklenir, karar verilmez.
func TestUnmuteWaitsForFacts(t *testing.T) {
	setNotify(t, false)
	s := newShop(&fake{ml: []chstore.MLEvent{errRate("b", "orders", t0, t0)}})
	e := s.engine(lead())
	run(t, e, s.fake, 0, 8)
	setNotify(t, true)
	s.factsErr = errors.New("yok")
	for m := 9; m < 12; m++ {
		if tick(e, s.fake, m) == nil {
			t.Errorf("dk %d: hata yok", m)
		}
	}
	s.factsErr, s.indexSaveErr = nil, errors.New("yok") // açılış anı dizine yazılamazsa da
	if tick(e, s.fake, 12) == nil || len(s.sent) != 0 {
		t.Errorf("dizinsiz karar verdi: %+v", s.sent)
	}
	s.indexSaveErr = nil
	run(t, e, s.fake, 13, 16)
	if len(s.sent) != 0 || len(s.openRows()) != 1 {
		t.Errorf("giden %+v, satır %d", s.sent, len(s.openRows()))
	}
}

// Bildirim kapanınca eski motorun düşen ve v2'nin bildirmediği açılışı geri verilir.
func TestMuteHandsBackDropped(t *testing.T) {
	setNotify(t, true)
	lonely := chstore.Problem{ID: "o2", RuleID: "anomaly-auto:svc:lonely", RuleName: "lonely", Service: "lonely", Severity: "critical", Status: "open", StartedAt: at(2).UnixNano()}
	s := newShop(&fake{ml: []chstore.MLEvent{errRate("b", "orders", t0, t0)}, open: []chstore.Problem{lonely}})
	s.drops = []chstore.EngineDropped{{ProblemID: "o2", StartedAt: lonely.StartedAt, At: lonely.StartedAt}}
	e := s.engine(lead())
	run(t, e, s.fake, 0, 10)
	setNotify(t, false)
	run(t, e, s.fake, 11, 20)
	n := 0
	for _, m := range s.sent {
		if m.id == "o2" {
			n++
		}
	}
	if n != 1 || len(s.drops) != 0 || len(s.openRows()) == 0 {
		t.Errorf("geri verilen %d, kalan kayıt %d, açık satır %d", n, len(s.drops), len(s.openRows()))
	}
}
