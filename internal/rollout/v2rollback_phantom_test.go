package rollout

import (
	"testing"
)

// v2rollback_phantom_test.go — Operator-reported (2026-12-18, Deploys sayfası):
// aylık toplu yayın gecesi sıradan ileri deploy'lar (A → B) "rollout A>B" ve
// bir-üç tik sonra "rollback → A" olarak yazıldı; gerçek rollout rolled_back
// oldu. Kök: açık olay varken "etkin küme olayın eski revizyonuna yakınsadı"
// kanıtı YOKLUKTAN kuruluyordu (yeni RS spec 0 ya da etkin örneği eksik) ve
// olaya binen bir nesil artışı (HPA, pipeline'ın ikinci API çağrısı, replicas)
// bunu R3 teyidinden geçirip ROLLBACK START'a çeviriyordu.
//
// Sentetik adlar: content-api / orders-api, rs-a / rs-b.

// phantomDep — Deployment gözlemi: reps = spec, status, updated, available.
func phantomDep(name string, at int, gen, og uint64, reps [4]uint32, a, b uint32) V2Observation {
	return detDep(name, at, gen).og(og).reps(reps[0], reps[1], reps[2], reps[3]).rs("rs-a", a).rs("rs-b", b).V()
}

// İleri deploy'un rollback'e dönüştüğü tik dizileri. Her dizide yeni RS (rs-b)
// bir süre etkin görünmez, eski RS (rs-a) tek etkin RS'dir ve açık olaya bir
// nesil artışı binmiştir; iki ardışık örnek R3 teyidini geçirirdi. Hepsinde
// Deployment'ın kendi sayaçları eski şablonlu pod gösterir (status > updated):
// iş yükü rs-a'ya YERLEŞMEMİŞTİR.
func TestDetectV2_ForwardDeployIsNeverPhantomRollback(t *testing.T) {
	const D = V2KindDeployment
	type step struct {
		at       int
		o        V2Observation
		failover bool // bu tikten önce lider değişti (bellek boş)
	}
	for _, tc := range []struct {
		name  string
		steps []step
		want  []string
	}{
		{
			// (a) maxSurge 0: yeni RS spec 0 ile kurulur, denetleyici yavaş
			// (toplu yayında yüzlerce Deployment kuyrukta); Helm replicas'ı HPA
			// geri çevirir → ikinci nesil artışı açık olaya biner.
			name: "a: maxSurge 0, yeni RS iki örnek spec 0, HPA artışı",
			steps: []step{
				{at: 0, o: detDep("content-api", 0, 1).rs("rs-a", 3).V()},
				{at: 30, o: phantomDep("content-api", 30, 2, 2, [4]uint32{3, 3, 0, 3}, 3, 0)},
				{at: 60, o: phantomDep("content-api", 60, 3, 3, [4]uint32{4, 3, 0, 3}, 3, 0)},
				{at: 90, o: phantomDep("content-api", 90, 3, 3, [4]uint32{4, 3, 0, 3}, 3, 0)},
				{at: 120, o: phantomDep("content-api", 120, 3, 3, [4]uint32{4, 4, 1, 3}, 3, 1)},
				{at: 150, o: phantomDep("content-api", 150, 3, 3, [4]uint32{4, 4, 4, 4}, 0, 4)},
			},
			want: []string{"g2 rollout succeeded rs-a>rs-b"},
		},
		{
			// (a) + pipeline: pause → set image → resume → scale. pause ve
			// resume şablonu değiştirmeyen nesil artışlarıdır.
			name: "a: pause / set image / resume / scale pipeline",
			steps: []step{
				{at: 0, o: detDep("content-api", 0, 1).rs("rs-a", 3).V()},
				{at: 30, o: detDep("content-api", 30, 2).paused().rs("rs-a", 3).V()},
				{at: 60, o: detDep("content-api", 60, 3).paused().rs("rs-a", 3).V()},
				{at: 90, o: phantomDep("content-api", 90, 4, 4, [4]uint32{3, 3, 0, 3}, 3, 0)},
				{at: 120, o: phantomDep("content-api", 120, 5, 5, [4]uint32{4, 3, 0, 3}, 3, 0)},
				{at: 150, o: phantomDep("content-api", 150, 5, 5, [4]uint32{4, 3, 0, 3}, 3, 0)},
				{at: 180, o: phantomDep("content-api", 180, 5, 5, [4]uint32{4, 5, 2, 4}, 3, 2)},
				{at: 210, o: phantomDep("content-api", 210, 5, 5, [4]uint32{4, 4, 4, 4}, 0, 4)},
			},
			want: []string{"g4 rollout succeeded rs-a>rs-b"},
		},
		{
			// (b) yeni RS'nin etkin (spec > 0) örneği iki ardışık örnekte eksik:
			// owner listesinde var, spec listesinde yok → SpecReplicas 0.
			name: "b: yeni RS etkin örneği iki örnek eksik, HPA artışı",
			steps: []step{
				{at: 0, o: detDep("orders-api", 0, 1).rs("rs-a", 3).V()},
				{at: 30, o: phantomDep("orders-api", 30, 2, 2, [4]uint32{3, 4, 2, 3}, 2, 2)},
				{at: 60, o: phantomDep("orders-api", 60, 3, 3, [4]uint32{4, 5, 3, 4}, 2, 0)},
				{at: 90, o: phantomDep("orders-api", 90, 3, 3, [4]uint32{4, 5, 3, 4}, 2, 0)},
				{at: 120, o: phantomDep("orders-api", 120, 3, 3, [4]uint32{4, 4, 4, 4}, 0, 4)},
			},
			want: []string{"g2 rollout succeeded rs-a>rs-b"},
		},
		{
			// (b) + lider değişimi bekletme ile teyit arasında: kural bellekte
			// iz tutmaz, failover onu ne gevşetir ne kilitler.
			name: "b: failover bekletme ile teyit arasında",
			steps: []step{
				{at: 0, o: detDep("orders-api", 0, 1).rs("rs-a", 3).V()},
				{at: 30, o: phantomDep("orders-api", 30, 2, 2, [4]uint32{3, 4, 2, 3}, 2, 2)},
				{at: 60, o: phantomDep("orders-api", 60, 3, 3, [4]uint32{4, 5, 3, 4}, 2, 0)},
				{at: 90, o: phantomDep("orders-api", 90, 3, 3, [4]uint32{4, 5, 3, 4}, 2, 0), failover: true},
				{at: 120, o: phantomDep("orders-api", 120, 3, 3, [4]uint32{4, 5, 3, 4}, 2, 0)},
				{at: 150, o: phantomDep("orders-api", 150, 3, 3, [4]uint32{4, 4, 4, 4}, 0, 4)},
			},
			want: []string{"g2 rollout succeeded rs-a>rs-b"},
		},
		{
			// (c) şablonu değiştirmeyen artış (replicas) START tikinden hemen
			// sonra gelir ve denetleyici onu henüz görmemiştir (observed geride).
			name: "c: replicas artışı, observed geride",
			steps: []step{
				{at: 0, o: detDep("content-api", 0, 1).rs("rs-a", 3).V()},
				{at: 30, o: phantomDep("content-api", 30, 2, 2, [4]uint32{3, 3, 0, 3}, 3, 0)},
				{at: 60, o: phantomDep("content-api", 60, 3, 2, [4]uint32{5, 3, 0, 3}, 3, 0)},
				{at: 90, o: phantomDep("content-api", 90, 3, 2, [4]uint32{5, 3, 0, 3}, 3, 0)},
				{at: 120, o: phantomDep("content-api", 120, 3, 3, [4]uint32{5, 5, 5, 5}, 0, 5)},
			},
			want: []string{"g2 rollout succeeded rs-a>rs-b"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newDetSim(t)
			s.autoImg = true
			name := tc.steps[0].o.Name
			for _, st := range tc.steps {
				if st.failover {
					s.failover()
				}
				s.tick(st.at, st.o)
			}
			rfWant(t, s, D, name, tc.want...)
			if st := s.st(D, name); st.CurrentRevision != "rs-b" || st.PendingGeneration != 0 {
				t.Fatalf("durum: %+v", st)
			}
			for _, c := range []string{"rollback_start_open", "rollback_start_idle", "known_debounce"} {
				if s.counts[c] != 0 {
					t.Fatalf("%s sayılmamalı: %v", c, s.counts)
				}
			}
			if s.counts["known_unsettled"] == 0 {
				t.Fatalf("yerleşmemiş kanıt teşhiste görünmeli: %v", s.counts)
			}
		})
	}
}

// Gerçek geri almalar ROLLBACK kalır; yeni sayaçlar yolları ayırır.
func TestDetectV2_RealUndoCountsItsPath(t *testing.T) {
	const D = V2KindDeployment
	full := [4]uint32{3, 3, 3, 3}
	t.Run("rollout ortasında undo (yeni RS'nin pod'u vardı)", func(t *testing.T) {
		s := newDetSim(t)
		s.autoImg = true
		s.tick(0, detDep("content-api", 0, 1).rs("rs-a", 3).V())
		s.tick(30, phantomDep("content-api", 30, 2, 2, [4]uint32{3, 4, 2, 3}, 2, 2))
		s.tick(60, phantomDep("content-api", 60, 3, 3, [4]uint32{3, 4, 2, 3}, 2, 1)) // undo başladı
		s.tick(90, phantomDep("content-api", 90, 3, 3, full, 3, 0))
		s.tick(120, phantomDep("content-api", 120, 3, 3, full, 3, 0))
		rfWant(t, s, D, "content-api", "g2 rollout rolled_back rs-a>rs-b", "g3 rollback succeeded rs-b>rs-a")
		if s.counts["rollback_start_open"] != 1 || s.counts["rollback_start_idle"] != 0 {
			t.Fatalf("sayaçlar: %v", s.counts)
		}
	})
	t.Run("biten rollout'tan sonra undo / GitOps revert", func(t *testing.T) {
		s := newDetSim(t)
		s.autoImg = true
		s.tick(0, detDep("orders-api", 0, 1).rs("rs-a", 3).V())
		s.tick(30, phantomDep("orders-api", 30, 2, 2, [4]uint32{3, 4, 2, 3}, 2, 2))
		s.tick(60, phantomDep("orders-api", 60, 2, 2, full, 0, 3))
		s.tick(90, phantomDep("orders-api", 90, 3, 3, [4]uint32{3, 4, 1, 3}, 1, 3))
		s.tick(120, phantomDep("orders-api", 120, 3, 3, [4]uint32{3, 4, 2, 3}, 2, 2))
		s.tick(150, phantomDep("orders-api", 150, 3, 3, full, 3, 0))
		rfWant(t, s, D, "orders-api", "g2 rollout rolled_back rs-a>rs-b", "g3 rollback succeeded rs-b>rs-a")
		if s.counts["rollback_start_idle"] != 1 || s.counts["rollback_start_open"] != 0 {
			t.Fatalf("sayaçlar: %v", s.counts)
		}
	})
}

// Yanlış sabitlenmiş current_revision (ör. eski sürümün yazdığı sahte geri
// alma ya da olaydan yeniden kurulan durum) artışsız, yerleşik tikte sessizce
// onarılır; sonraki HPA artışı ROLLBACK olmaz.
//
// REGRESYON SABİTİ, R7'nin yeni davranışı DEĞİL: onarım R2'de (advance,
// "case d.converged" → adoptKnown) zaten vardı ve bu test değişiklik öncesi
// HEAD'de de geçer. Amacı: R7 kapısının (known_unsettled) yalnız AÇIK olayda
// çalıştığını, olay yokken R2 onarımını kapatmadığını korumak. Onarım İKİ tik
// değil TEK yerleşik tik ister — kanıt yokluk değil Deployment'ın kendi
// sayaçlarıdır (observed ≥ generation, status ≤ updated, tek etkin RS); iki
// tik beklemek, aradaki tikte gelen HPA artışını R3 → rollback_start_idle'a
// açardı. Yerleşmemiş tikte (eski şablonlu pod var) onarım YOKTUR.
func TestDetectV2_WrongPinHealsBeforeNextScale(t *testing.T) {
	const D = V2KindDeployment
	full := [4]uint32{3, 3, 3, 3}
	s := newDetSim(t)
	s.autoImg = true
	s.tick(0, detDep("content-api", 0, 1).rs("rs-a", 3).V())
	s.tick(30, phantomDep("content-api", 30, 2, 2, [4]uint32{3, 4, 2, 3}, 2, 2))
	s.tick(60, phantomDep("content-api", 60, 2, 2, full, 0, 3))
	for i := range s.states {
		if s.states[i].Workload == "content-api" {
			s.states[i].CurrentRevision = "rs-a" // yanlış sabitleme
		}
	}
	// yerleşmemiş tik (status > updated, iki RS etkin): kanıt yok, onarım yok
	s.tick(75, phantomDep("content-api", 75, 2, 2, [4]uint32{3, 4, 3, 3}, 1, 3))
	if st := s.st(D, "content-api"); st.CurrentRevision != "rs-a" || s.counts["adopt_known"] != 0 {
		t.Fatalf("yerleşmemiş tikte onarım: %+v %v", st, s.counts)
	}
	s.tick(90, phantomDep("content-api", 90, 2, 2, full, 0, 3))
	if st := s.st(D, "content-api"); st.CurrentRevision != "rs-b" || s.counts["adopt_known"] != 1 {
		t.Fatalf("onarım: %+v %v", st, s.counts)
	}
	s.tick(120, phantomDep("content-api", 120, 3, 3, [4]uint32{4, 4, 3, 3}, 0, 4)) // HPA 3→4
	s.tick(150, phantomDep("content-api", 150, 3, 3, [4]uint32{4, 4, 4, 4}, 0, 4))
	rfWant(t, s, D, "content-api", "g2 rollout succeeded rs-a>rs-b")
}

// evaluate: RS spec verisi varken Deployment olayı yalnız etkin küme TAM
// olarak olayın yeni revizyonu olduğunda succeeded olur — sayaçlar
// "tamam" dese de eski RS hâlâ etkinse olay açık kalır.
func TestDetectV2_SucceededNeedsOnlyNewRevisionActive(t *testing.T) {
	const D = V2KindDeployment
	full := [4]uint32{3, 3, 3, 3}
	s := newDetSim(t)
	s.autoImg = true
	s.tick(0, detDep("content-api", 0, 1).rs("rs-a", 3).V())
	s.tick(30, phantomDep("content-api", 30, 2, 2, full, 1, 3))
	rfWant(t, s, D, "content-api", "g2 rollout progressing rs-a>rs-b")
	s.tick(60, phantomDep("content-api", 60, 2, 2, full, 0, 3))
	rfWant(t, s, D, "content-api", "g2 rollout succeeded rs-a>rs-b")
	t.Run("sıfır replikalı Deployment etkin RS olmadan da biter", func(t *testing.T) {
		z := [4]uint32{0, 0, 0, 0}
		s := newDetSim(t)
		s.autoImg = true
		s.tick(0, detDep("orders-api", 0, 1).reps(z[0], z[1], z[2], z[3]).rs("rs-a", 0).V())
		s.tick(30, detDep("orders-api", 30, 2).reps(0, 0, 0, 0).rs("rs-a", 0).rs("rs-c", 0).V())
		rfWant(t, s, D, "orders-api", "g2 rollout succeeded rs-a>rs-c")
	})
}
