package rollout

import (
	"reflect"
	"strings"
	"testing"
)

// v2rollback_false_test.go — Operator-reported (2026-12-18, Deploys sayfası):
// "Bazen Rollback gösteriyor ama rollback'ler sanki hatalı." Salt-okuma
// incelemesinin doğruladığı yollar (v2detect.go başlığı "ROLLBACK DOĞRULUĞU"):
//
//	R1 hedefsiz genel START "rollback" tahmini taşımaz.
//	R2 yanlış current_revision kendini onarır: açık olay nesil artışı olmadan
//	   hedefi olmayan TEK etkin revizyona yakınsarsa olay o revizyona yeniden
//	   hedeflenir; açık olay yokken aynı yakınsama sessizce benimsenir.
//	   Binen artış: açık olaya nesil artışı binmişken (HPA) olayın KARDEŞ
//	   revizyonuna (aynı tikte ilk görülen) yerleşme de yeniden hedeflemedir;
//	   olayın eski revizyonuna ya da olaydan önce bilinen bir revizyona dönüş
//	   R3 teyidiyle rollback kalır. Stuck (ya da bir kez stuck olmuş) olay
//	   yeniden hedeflenmez; sıra kanıtlamıyorsa (eski revizyon listede yok /
//	   olayın hedefi ondan önce) yine R3. Hiç stuck olmamış olayda kardeşe düz
//	   undo yeniden hedefleme görünür: sabitlenen sınır, operatör kararı bekliyor.
//	R3 bilinen revizyon kanıtı bekletilir: aynı hedef iki ardışık tam okumada,
//	   ikincisi daha yeni bir KSM örneğinde görülmeden ROLLBACK START yazılmaz
//	   (tek örneklik KSM boşluğu). Atlanan tik bekletilen kanıtı düşürür;
//	   kesintisiz bekletme kapı süresiyle sınırlıdır.
//	R4 imaj değişmediyse tür config ("önceki şablona dönüş: imaj aynı").
//	R5 önceki olay yalnız START hâlâ rollback ise VE hedef o olayın eski
//	   revizyonuysa rolled_back olur.
//	R6 DaemonSet: bilinen hash kanıtı yalnız okumadaki TEK hash ise; karışık
//	   küme kapı süresince sürerse (updated > 0) kapı dolunca hedefli ROLLBACK.
//
// Sentetik adlar: checkout / login-api / node-agent, registry.example.test.

const (
	rfImg14 = "registry.example.test/shop/checkout:1.4"
	rfImg15 = "registry.example.test/shop/checkout:1.5"
)

func rfWant(t *testing.T, s *detSim, kind, wl string, want ...string) {
	t.Helper()
	if want == nil {
		want = []string{}
	}
	if got := s.evs(kind, wl); !reflect.DeepEqual(got, want) {
		t.Fatalf("olaylar\n got %q\nwant %q\nsayaçlar %v", got, want, s.counts)
	}
	if s.counts["rejected"] != 0 {
		t.Fatalf("sözleşme satır reddetti: %v", s.counts)
	}
}

// Gerçek `kubectl rollout undo`: nesil artışı, eski RS yeniden ölçeklenir,
// yenisi boşalır, imaj eskiye döner → ROLLBACK, geri alınan olay rolled_back.
// Düzeltmeden ÖNCE de SONRA da geçer (davranış korunur).
func TestDetectV2_GenuineUndoIsRollback(t *testing.T) {
	const D = V2KindDeployment
	s := newDetSim(t)
	s.tick(0, detDep("checkout", 0, 1).rs("checkout-a", 3).img("checkout-a", rfImg14).V())
	s.tick(30, detDep("checkout", 30, 2).reps(3, 4, 2, 3).rs("checkout-a", 2).rs("checkout-b", 2).
		img("checkout-a", rfImg14).img("checkout-b", rfImg15).V())
	s.tick(60, detDep("checkout", 60, 2).rs("checkout-a", 0).rs("checkout-b", 3).img("checkout-b", rfImg15).V())
	// undo: nesil 3, eski RS yukarı, yeni RS aşağı (iki tik sürer).
	s.tick(90, detDep("checkout", 90, 3).reps(3, 4, 1, 3).rs("checkout-a", 1).rs("checkout-b", 3).
		img("checkout-a", rfImg14).img("checkout-b", rfImg15).V())
	s.tick(120, detDep("checkout", 120, 3).reps(3, 4, 2, 3).rs("checkout-a", 2).rs("checkout-b", 2).
		img("checkout-a", rfImg14).img("checkout-b", rfImg15).V())
	s.tick(150, detDep("checkout", 150, 3).rs("checkout-a", 3).rs("checkout-b", 0).img("checkout-a", rfImg14).V())
	rfWant(t, s, D, "checkout", "g2 rollout rolled_back checkout-a>checkout-b", "g3 rollback succeeded checkout-b>checkout-a")
	g2, g3 := s.ev(D, "checkout", 2), s.ev(D, "checkout", 3)
	if !g3.StartedAt.Equal(detAt(90)) {
		t.Fatalf("geri alma, nesil artışının İLK örneğinde başlar (pending_started_at): %v", g3.StartedAt)
	}
	if !reflect.DeepEqual(g3.Images, []string{rfImg14}) || !reflect.DeepEqual(g3.PrevImages, []string{rfImg15}) {
		t.Fatalf("imaj eskiye döndü: %v ← %v", g3.Images, g3.PrevImages)
	}
	if !g2.FinishedAt.Equal(detAt(60)) || !strings.Contains(g2.Note, "geri alındı: nesil 3") {
		t.Fatalf("geri alınan olay: %+v", g2)
	}
	if st := s.st(D, "checkout"); st.CurrentRevision != "checkout-a" || st.PendingGeneration != 0 {
		t.Fatalf("durum: %+v", st)
	}
}

// R1 — minimal KSM profili (RS owner var, RS spec yok): kapı zaman aşımındaki
// genel START'ın hedefi boştur; "rollback" tahmini yazılmaz.
func TestDetectV2_GenericStartIsNeverRollback(t *testing.T) {
	s := newDetSim(t)
	s.pres = V2Presence{RSOwner: true, ProgressingCondition: true}
	s.tick(0, detDep("login-api", 0, 1).rs("login-api-b", 0).rs("login-api-a", 0).V())
	for at := 30; at <= 330; at += 30 {
		s.tick(at, detDep("login-api", at, 2).reps(3, 4, 1, 3).rs("login-api-b", 0).rs("login-api-a", 0).V())
	}
	e := s.ev(V2KindDeployment, "login-api", 2)
	if e.NewRevision != "" || e.ChangeType != V2ChangeRollout {
		t.Fatalf("hedefsiz genel START rollout olmalı: %s > %q", e.ChangeType, e.NewRevision)
	}
	if s.counts["generic_start"] != 1 {
		t.Fatalf("sayaçlar: %v", s.counts)
	}
}

// R2 (istenen senaryo) — tek tikte iki şablon değişimi: nesil +2, rs(A,6),
// rs(B,2), rs(C,0). Dedektör ara RS'yi (B) hedef seçer; rollout C'ye
// yakınsar; sonra HPA nesil artışı gelir. Beklenen: hiç rollback yok, deploy
// olayı new_revision=C ile succeeded, current_revision=C.
func TestDetectV2_TwoTemplateChangesInOneTick(t *testing.T) {
	const D = V2KindDeployment
	s := newDetSim(t)
	s.autoImg = true
	s.tick(0, detDep("checkout", 0, 1).reps(6, 6, 6, 6).rs("checkout-a", 6).V())
	s.tick(30, detDep("checkout", 30, 3).reps(6, 8, 2, 6).rs("checkout-a", 6).rs("checkout-b", 2).rs("checkout-c", 0).V())
	rfWant(t, s, D, "checkout", "g3 rollout progressing checkout-a>checkout-b")
	s.tick(60, detDep("checkout", 60, 3).reps(6, 8, 4, 6).rs("checkout-a", 4).rs("checkout-b", 0).rs("checkout-c", 4).V())
	s.tick(90, detDep("checkout", 90, 3).reps(6, 6, 6, 6).rs("checkout-a", 0).rs("checkout-b", 0).rs("checkout-c", 6).V())
	rfWant(t, s, D, "checkout", "g3 rollout succeeded checkout-a>checkout-c")
	if st := s.st(D, "checkout"); st.CurrentRevision != "checkout-c" {
		t.Fatalf("current_revision yakınsanan RS olmalı: %+v", st)
	}
	// HPA: yalnız C etkin, nesil artar (iki tik: bekletme de sahte rollback üretmemeli).
	s.tick(120, detDep("checkout", 120, 4).reps(8, 8, 8, 8).rs("checkout-a", 0).rs("checkout-b", 0).rs("checkout-c", 8).V())
	s.tick(150, detDep("checkout", 150, 4).reps(8, 8, 8, 8).rs("checkout-a", 0).rs("checkout-b", 0).rs("checkout-c", 8).V())
	rfWant(t, s, D, "checkout", "g3 rollout succeeded checkout-a>checkout-c")
	e := s.ev(D, "checkout", 3)
	if !reflect.DeepEqual(e.Images, []string{"registry.example.test/checkout:checkout-c"}) || !strings.Contains(e.Note, "hedef düzeltildi") {
		t.Fatalf("yeniden hedeflenen olay C'nin imajını ve notu taşır: %+v", e)
	}
	if st := s.st(D, "checkout"); st.CurrentRevision != "checkout-c" || st.Generation != 4 || st.PendingGeneration != 0 {
		t.Fatalf("HPA artışı emilmeli, hedef C kalmalı: %+v", st)
	}
	if s.counts["retarget"] != 1 || s.counts["scale_only"] != 1 {
		t.Fatalf("sayaçlar: %v", s.counts)
	}
}

// R2 (a) kenar — değişiklik ve geri çevrilmesi tek tikte (elle düzenleme +
// GitOps self-heal): olay B'ye açılır, iş yükü nesil artışı olmadan olayın
// ESKİ revizyonuna yakınsar. Olay "A→A succeeded" olmaz: superseded kapanır,
// hedef A'ya döner; sonraki HPA artışı rollback değildir.
func TestDetectV2_ChangeRevertedInsideOneTick(t *testing.T) {
	const D = V2KindDeployment
	s := newDetSim(t)
	s.autoImg = true
	s.tick(0, detSteady("checkout", 0, 1, "checkout-a"))
	s.tick(30, detDep("checkout", 30, 3).reps(3, 4, 3, 3).rs("checkout-a", 3).rs("checkout-b", 1).V())
	s.tick(60, detSteady("checkout", 60, 3, "checkout-a", "checkout-b"))
	s.tick(90, detDep("checkout", 90, 4).reps(5, 5, 5, 5).rs("checkout-a", 5).rs("checkout-b", 0).V())
	s.tick(120, detDep("checkout", 120, 4).reps(5, 5, 5, 5).rs("checkout-a", 5).rs("checkout-b", 0).V())
	rfWant(t, s, D, "checkout", "g3 rollout superseded checkout-a>checkout-b")
	if e := s.ev(D, "checkout", 3); !e.FinishedAt.Equal(detAt(60)) || !strings.Contains(e.Note, "vazgeçildi") {
		t.Fatalf("vazgeçilen olay yakınsama örneğinde kapanır: %+v", e)
	}
	if st := s.st(D, "checkout"); st.CurrentRevision != "checkout-a" || st.Generation != 4 {
		t.Fatalf("durum: %+v", st)
	}
}

// R2 (b) — açık olay yok: emilen artıştan sonra (nesil artışı olmadan) bilinen
// başka bir RS'ye yerleşik yakınsama sessizce benimsenir; sonraki HPA artışı
// rollback üretmez. BİLİNEN SINIR (v2detect.go başlığı R2, operatör kararı
// bekliyor): artışı bir tik önce emilmiş gerçek undo da (Recreate) böyle okunur.
func TestDetectV2_NoBumpConvergenceIsAdoptedSilently(t *testing.T) {
	const D = V2KindDeployment
	s := newDetSim(t)
	s.autoImg = true
	s.tick(0, detSteady("checkout", 0, 2, "checkout-b", "checkout-a"))
	s.tick(30, detSteady("checkout", 30, 3, "checkout-b", "checkout-a")) // artış emilir (tutma yok)
	s.tick(60, detSteady("checkout", 60, 3, "checkout-a", "checkout-b")) // RS görünümü sonradan değişti
	if st := s.st(D, "checkout"); st.CurrentRevision != "checkout-a" {
		t.Fatalf("yerleşik yakınsama benimsenmeli: %+v", st)
	}
	s.tick(90, detDep("checkout", 90, 4).reps(5, 5, 5, 5).rs("checkout-a", 5).rs("checkout-b", 0).V())
	s.tick(120, detDep("checkout", 120, 4).reps(5, 5, 5, 5).rs("checkout-a", 5).rs("checkout-b", 0).V())
	rfWant(t, s, D, "checkout")
	if s.counts["adopt_known"] != 1 || s.counts["start"] != 0 || s.counts["scale_only"] != 2 {
		t.Fatalf("sayaçlar: %v", s.counts)
	}
	// Yerleşik DEĞİLSE (iki etkin RS) benimsenmez: yalnız teşhis.
	s2 := newDetSim(t)
	s2.tick(0, detSteady("checkout", 0, 1, "checkout-b", "checkout-a"))
	s2.tick(30, detDep("checkout", 30, 1).rs("checkout-b", 3).rs("checkout-a", 1).V())
	if st := s2.st(D, "checkout"); st.CurrentRevision != "checkout-b" || s2.counts["reactivation_without_bump"] != 1 || s2.counts["adopt_known"] != 0 {
		t.Fatalf("yerleşmemiş yeniden etkinleşme benimsenmemeli: %+v %v", st, s2.counts)
	}
}

// R3 — rollout ortasında HPA artışı beklerken tek tiklik KSM boşluğu: hedef
// RS'nin etkin (spec>0) örneği o tikte yok → RS "boşalmış" görünür, etkin
// küme eski RS'ye "yakınsar". Tek tik kanıt değildir: rollback yazılmaz,
// bekleyen nesil tüketilmez.
func TestDetectV2_SingleTickGapIsNotRollback(t *testing.T) {
	const D = V2KindDeployment
	t.Run("açık olay + bekleyen HPA artışı", func(t *testing.T) {
		s := newDetSim(t)
		s.autoImg = true
		s.tick(0, detSteady("checkout", 0, 1, "checkout-a"))
		s.tick(30, detRolling("checkout", 30, 2, 2, "checkout-a", "checkout-b"))
		s.tick(60, detDep("checkout", 60, 3).reps(4, 5, 3, 4).rs("checkout-a", 1).rs("checkout-b", 3).V()) // HPA 3→4
		s.tick(90, detDep("checkout", 90, 3).reps(4, 5, 3, 4).rs("checkout-a", 1).rs("checkout-b", 0).V()) // boşluk
		rfWant(t, s, D, "checkout", "g2 rollout progressing checkout-a>checkout-b")
		if st := s.st(D, "checkout"); st.PendingGeneration != 3 || !st.PendingStartedAt.Equal(detAt(60)) || st.CurrentRevision != "checkout-b" {
			t.Fatalf("bekletme tiki bekleyen nesli tüketmez: %+v", st)
		}
		s.tick(120, detDep("checkout", 120, 3).reps(4, 5, 3, 4).rs("checkout-a", 1).rs("checkout-b", 3).V())
		s.tick(150, detDep("checkout", 150, 3).reps(4, 4, 4, 4).rs("checkout-a", 0).rs("checkout-b", 4).V())
		rfWant(t, s, D, "checkout", "g2 rollout succeeded checkout-a>checkout-b")
		if st := s.st(D, "checkout"); st.CurrentRevision != "checkout-b" || st.Generation != 3 || st.PendingGeneration != 0 {
			t.Fatalf("durum: %+v", st)
		}
		// R7: boşluk tikinde eski şablonlu pod var (status > updated) → kanıt
		// hiç kurulmaz (known_unsettled), R3 bekletmesine gerek kalmaz.
		if s.counts["known_unsettled"] != 1 || s.counts["known_debounce"] != 0 || s.counts["start"] != 1 {
			t.Fatalf("sayaçlar: %v", s.counts)
		}
	})
	t.Run("aynı KSM örneği iki tik üst üste okunur (scrape 60 s, tik 30 s): teyit değil", func(t *testing.T) {
		s := newDetSim(t)
		s.autoImg = true
		s.tick(0, detSteady("checkout", 0, 1, "checkout-a"))
		s.tick(30, detRolling("checkout", 30, 2, 2, "checkout-a", "checkout-b"))
		s.tick(60, detDep("checkout", 60, 3).reps(4, 5, 3, 4).rs("checkout-a", 1).rs("checkout-b", 3).V())
		gap := func() V2Observation { // boşluklu örnek: SampleAt 90, iki tikte de aynı
			return detDep("checkout", 90, 3).reps(4, 5, 3, 4).rs("checkout-a", 1).rs("checkout-b", 0).V()
		}
		s.tick(90, gap())
		s.tick(120, gap())
		rfWant(t, s, D, "checkout", "g2 rollout progressing checkout-a>checkout-b")
		if st := s.st(D, "checkout"); st.PendingGeneration != 3 || !st.PendingStartedAt.Equal(detAt(60)) {
			t.Fatalf("bekleyen nesil korunmalı: %+v", st)
		}
		s.tick(150, detDep("checkout", 150, 3).reps(4, 4, 4, 4).rs("checkout-a", 0).rs("checkout-b", 4).V())
		rfWant(t, s, D, "checkout", "g2 rollout succeeded checkout-a>checkout-b")
		if s.counts["known_unsettled"] != 2 || s.counts["known_debounce"] != 0 || s.counts["start"] != 1 { // R7
			t.Fatalf("sayaçlar: %v", s.counts)
		}
	})
	t.Run("açık olay yok + bekleyen artış: bir tiklik bayat etkin RS", func(t *testing.T) {
		s := newDetSim(t)
		s.autoImg = true
		s.tick(0, detSteady("checkout", 0, 1, "checkout-b", "checkout-a"))
		s.tick(30, detDep("checkout", 30, 2).og(1).rs("checkout-b", 3).rs("checkout-a", 1).V())
		rfWant(t, s, D, "checkout")
		s.tick(60, detDep("checkout", 60, 2).reps(4, 4, 4, 4).rs("checkout-b", 4).rs("checkout-a", 0).V())
		rfWant(t, s, D, "checkout")
		if st := s.st(D, "checkout"); st.CurrentRevision != "checkout-b" || st.Generation != 2 || st.PendingGeneration != 0 {
			t.Fatalf("durum: %+v", st)
		}
		if s.counts["known_debounce"] != 1 || s.counts["scale_only"] != 1 || s.counts["start"] != 0 {
			t.Fatalf("sayaçlar: %v", s.counts)
		}
	})
	t.Run("bekletme tiki bekleyen nesli zaman aşımına uğratmaz ve emmez", func(t *testing.T) {
		// Yerleşik görünen tek tik (tutma yok, observed yetişmiş): bekletme
		// olmasa artış scale_only emilirdi ve ikinci tikteki teyit görülemezdi.
		s := newDetSim(t)
		s.autoImg = true
		s.tick(0, detSteady("checkout", 0, 1, "checkout-a"))
		s.tick(30, detRolling("checkout", 30, 2, 2, "checkout-a", "checkout-b"))
		s.tick(60, detSteady("checkout", 60, 2, "checkout-b", "checkout-a"))
		s.tick(90, detSteady("checkout", 90, 3, "checkout-a", "checkout-b")) // hızlı undo: ilk görülme
		if st := s.st(D, "checkout"); st.PendingGeneration != 3 || st.Generation != 2 {
			t.Fatalf("bekleyen nesil korunmalı: %+v", st)
		}
		s.tick(120, detSteady("checkout", 120, 3, "checkout-a", "checkout-b"))
		rfWant(t, s, D, "checkout", "g2 rollout rolled_back checkout-a>checkout-b", "g3 rollback succeeded checkout-b>checkout-a")
	})
}

// R3 — gerçek undo: bilinen hedef iki ardışık tikte kararlı → ROLLBACK START
// İKİNCİ tikte yazılır; started_at = pending_started_at (nesil artışının ilk
// KSM örneği), teyit tikinin zamanı DEĞİL.
func TestDetectV2_RollbackStartsOnSecondSighting(t *testing.T) {
	const D = V2KindDeployment
	s := newDetSim(t)
	s.autoImg = true
	s.tick(0, detSteady("checkout", 0, 1, "checkout-a"))
	s.tick(30, detRolling("checkout", 30, 2, 2, "checkout-a", "checkout-b"))
	s.tick(60, detSteady("checkout", 60, 2, "checkout-b", "checkout-a"))
	s.tick(90, detDep("checkout", 90, 3).reps(3, 4, 1, 3).rs("checkout-a", 1).rs("checkout-b", 3).V())
	rfWant(t, s, D, "checkout", "g2 rollout succeeded checkout-a>checkout-b")
	if st := s.st(D, "checkout"); st.PendingGeneration != 3 || !st.PendingStartedAt.Equal(detAt(90)) || st.CurrentRevision != "checkout-b" {
		t.Fatalf("ilk görülme: bekleyen nesil durur, hedef değişmez: %+v", st)
	}
	s.tick(120, detDep("checkout", 120, 3).reps(3, 4, 2, 3).rs("checkout-a", 2).rs("checkout-b", 2).V())
	rfWant(t, s, D, "checkout", "g2 rollout rolled_back checkout-a>checkout-b", "g3 rollback progressing checkout-b>checkout-a")
	if e := s.ev(D, "checkout", 3); !e.StartedAt.Equal(detAt(90)) {
		t.Fatalf("started_at = pending_started_at (90), teyit tiki (120) değil: %v", e.StartedAt)
	}
	if s.counts["known_debounce"] != 1 {
		t.Fatalf("sayaçlar: %v", s.counts)
	}
	// Failover (bellek boş) teyidi bir tik geciktirir, started_at değişmez.
	f := newDetSim(t)
	f.autoImg = true
	f.tick(0, detSteady("checkout", 0, 1, "checkout-a"))
	f.tick(30, detRolling("checkout", 30, 2, 2, "checkout-a", "checkout-b"))
	f.tick(60, detSteady("checkout", 60, 2, "checkout-b", "checkout-a"))
	f.tick(90, detDep("checkout", 90, 3).reps(3, 4, 1, 3).rs("checkout-a", 1).rs("checkout-b", 3).V())
	f.failover()
	f.tick(120, detDep("checkout", 120, 3).reps(3, 4, 2, 3).rs("checkout-a", 2).rs("checkout-b", 2).V())
	rfWant(t, f, D, "checkout", "g2 rollout succeeded checkout-a>checkout-b")
	f.tick(150, detDep("checkout", 150, 3).reps(3, 4, 2, 3).rs("checkout-a", 2).rs("checkout-b", 2).V())
	if e := f.ev(D, "checkout", 3); e.ChangeType != V2ChangeRollback || !e.StartedAt.Equal(detAt(90)) {
		t.Fatalf("failover sonrası: %+v", e)
	}
}

// R3 — ROLLBACK START'ın olayı yazıldı, durumu yazılamadı (ve bellek düştü):
// sonraki tik aynı anahtarı bekletmeden yeniden türetir (start_reused).
func TestDetectV2_RollbackStartLostStateIsReusedWithoutDebounce(t *testing.T) {
	const D = V2KindDeployment
	s := newDetSim(t)
	s.autoImg = true
	s.tick(0, detSteady("checkout", 0, 1, "checkout-a"))
	s.tick(30, detRolling("checkout", 30, 2, 2, "checkout-a", "checkout-b"))
	s.tick(60, detSteady("checkout", 60, 2, "checkout-b", "checkout-a"))
	s.tick(90, detRolling("checkout", 90, 3, 3, "checkout-b", "checkout-a"))
	before := s.saveStates()
	s.tick(120, detRolling("checkout", 120, 3, 3, "checkout-b", "checkout-a"))
	s.loseState(before, D, "checkout")
	s.failover()
	// Açık olay varken kanıt yalnız yakınsamadır: eski RS'ye yakınsayan ilk
	// tik, bellek boş olsa da (bu neslin olayı aynı hedefle yazılmış) teyitlidir.
	s.tick(150, detSteady("checkout", 150, 3, "checkout-a", "checkout-b"))
	if st := s.st(D, "checkout"); st.CurrentRevision != "checkout-a" || st.PendingGeneration != 0 || s.counts["start_reused"] != 1 {
		t.Fatalf("durum hedefe ilerlemeli: %+v %v", st, s.counts)
	}
	rfWant(t, s, D, "checkout", "g2 rollout rolled_back checkout-a>checkout-b", "g3 rollback succeeded checkout-b>checkout-a")
	if e := s.ev(D, "checkout", 3); !e.StartedAt.Equal(detAt(90)) {
		t.Fatalf("started_at korunur: %v", e.StartedAt)
	}
}

// R4 — imaj aynıyken önceki şablona dönüş (env değeri geri çevrildi, GitOps
// elle değişikliği geri aldı) rollback DEĞİL config'tir; önceki olay
// rolled_back olmaz (R5).
func TestDetectV2_SameImageReturnIsConfig(t *testing.T) {
	const D = V2KindDeployment
	both := func(b *detB) *detB { return b.img("checkout-a", rfImg14).img("checkout-b", rfImg14) }
	run := func(s *detSim) {
		s.tick(0, both(detDep("checkout", 0, 1).rs("checkout-a", 3)).V())
		s.tick(30, both(detDep("checkout", 30, 2).reps(3, 4, 2, 3).rs("checkout-a", 2).rs("checkout-b", 2)).V())
		s.tick(60, both(detDep("checkout", 60, 2).rs("checkout-a", 0).rs("checkout-b", 3)).V())
	}
	t.Run("START'ta iki imaj da biliniyor ve eşit", func(t *testing.T) {
		s := newDetSim(t)
		run(s)
		s.tick(90, both(detDep("checkout", 90, 3).reps(3, 4, 2, 3).rs("checkout-a", 2).rs("checkout-b", 2)).V())
		s.tick(120, both(detDep("checkout", 120, 3).reps(3, 4, 2, 3).rs("checkout-a", 2).rs("checkout-b", 2)).V())
		s.tick(150, both(detDep("checkout", 150, 3).rs("checkout-a", 3).rs("checkout-b", 0)).V())
		rfWant(t, s, D, "checkout", "g2 config succeeded checkout-a>checkout-b", "g3 config succeeded checkout-b>checkout-a")
		if e := s.ev(D, "checkout", 3); !strings.Contains(e.Note, "önceki şablona dönüş: imaj aynı") {
			t.Fatalf("not: %q", e.Note)
		}
		if e := s.ev(D, "checkout", 2); e.Note != "" {
			t.Fatalf("önceki olaya dokunulmaz: %+v", e)
		}
		if s.counts["rollback_unproven"] != 0 {
			t.Fatalf("sayaçlar: %v", s.counts)
		}
	})
	t.Run("hedef imajı START'ta bilinmiyor: rollback kalır; açık olayda sonradan okunup eşit çıkınca config", func(t *testing.T) {
		s := newDetSim(t)
		run(s)
		noA := func(at int) V2Observation {
			return detDep("checkout", at, 3).reps(3, 4, 2, 3).rs("checkout-a", 2).rs("checkout-b", 2).img("checkout-b", rfImg14).V()
		}
		s.tick(90, noA(90))
		s.tick(120, noA(120))
		rfWant(t, s, D, "checkout", "g2 config succeeded checkout-a>checkout-b", "g3 rollback progressing checkout-b>checkout-a")
		s.tick(150, both(detDep("checkout", 150, 3).reps(3, 4, 2, 3).rs("checkout-a", 2).rs("checkout-b", 2)).V())
		rfWant(t, s, D, "checkout", "g2 config succeeded checkout-a>checkout-b", "g3 config progressing checkout-b>checkout-a")
		if e := s.ev(D, "checkout", 3); !strings.Contains(e.Note, "önceki şablona dönüş: imaj aynı") {
			t.Fatalf("not: %q", e.Note)
		}
	})
	t.Run("kapanmış olayda imaj doldurma: rollback → config", func(t *testing.T) {
		s := newDetSim(t)
		run(s)
		bare := func(at int) V2Observation {
			return detDep("checkout", at, 3).rs("checkout-a", 3).rs("checkout-b", 0).V()
		}
		s.tick(90, bare(90))
		s.tick(120, bare(120)) // START + aynı tikte succeeded; hedef imajı okunmadı
		rfWant(t, s, D, "checkout", "g2 config succeeded checkout-a>checkout-b", "g3 rollback succeeded checkout-b>checkout-a")
		s.tick(150, detDep("checkout", 150, 3).rs("checkout-a", 3).rs("checkout-b", 0).img("checkout-a", rfImg14).V())
		rfWant(t, s, D, "checkout", "g2 config succeeded checkout-a>checkout-b", "g3 config succeeded checkout-b>checkout-a")
		if s.counts["images_backfill"] != 1 {
			t.Fatalf("sayaçlar: %v", s.counts)
		}
	})
	t.Run("sonradan okunan imaj farklıysa rollback kalır", func(t *testing.T) {
		s := newDetSim(t)
		s.tick(0, detDep("checkout", 0, 1).rs("checkout-a", 3).img("checkout-a", rfImg14).V())
		s.tick(30, detDep("checkout", 30, 2).reps(3, 4, 2, 3).rs("checkout-a", 2).rs("checkout-b", 2).
			img("checkout-a", rfImg14).img("checkout-b", rfImg15).V())
		s.tick(60, detDep("checkout", 60, 2).rs("checkout-a", 0).rs("checkout-b", 3).img("checkout-b", rfImg15).V())
		s.tick(90, detDep("checkout", 90, 3).rs("checkout-a", 3).rs("checkout-b", 0).V())
		s.tick(120, detDep("checkout", 120, 3).rs("checkout-a", 3).rs("checkout-b", 0).V())
		s.tick(150, detDep("checkout", 150, 3).rs("checkout-a", 3).rs("checkout-b", 0).img("checkout-a", rfImg14).V())
		if e := s.ev(D, "checkout", 3); e.ChangeType != V2ChangeRollback || !reflect.DeepEqual(e.Images, []string{rfImg14}) {
			t.Fatalf("imaj değişti: rollback kalmalı: %+v", e)
		}
		// BİLİNEN SINIR (başlık R5, bilerek sabitlenir): hedef imajı START
		// tikinde okunamadıysa geri alınan deploy rolled_back OLMAZ ve imaj
		// sonradan farklı çıksa da düzeltilmez (yalnız en yeni olay yeniden
		// değerlendirilir).
		if e := s.ev(D, "checkout", 2); e.Status != V2StatusSucceeded || !strings.Contains(e.Note, "nesil 3 geri alma sayılmadı: hedef imajı bilinmiyor") {
			t.Fatalf("önceki olay succeeded + gerekçe notu: %+v", e)
		}
	})
}

// R5 — rollback START'ı önceki olayın DEĞİŞTİRDİĞİ revizyona dönmüyorsa
// (a→b, b→c, sonra a'ya undo) önceki olay (b→c) rolled_back olmaz.
func TestDetectV2_RolledBackOnlyWhenReturningToReplacedRevision(t *testing.T) {
	const D = V2KindDeployment
	s := newDetSim(t)
	s.autoImg = true
	s.tick(0, detSteady("checkout", 0, 1, "checkout-a"))
	s.tick(30, detRolling("checkout", 30, 2, 2, "checkout-a", "checkout-b"))
	s.tick(60, detSteady("checkout", 60, 2, "checkout-b", "checkout-a"))
	s.tick(90, detDep("checkout", 90, 3).reps(3, 4, 2, 3).rs("checkout-a", 0).rs("checkout-b", 2).rs("checkout-c", 2).V())
	s.tick(120, detSteady("checkout", 120, 3, "checkout-c", "checkout-a", "checkout-b"))
	s.tick(150, detDep("checkout", 150, 4).reps(3, 4, 2, 3).rs("checkout-a", 2).rs("checkout-b", 0).rs("checkout-c", 2).V())
	s.tick(180, detDep("checkout", 180, 4).reps(3, 4, 2, 3).rs("checkout-a", 2).rs("checkout-b", 0).rs("checkout-c", 2).V())
	s.tick(210, detSteady("checkout", 210, 4, "checkout-a", "checkout-b", "checkout-c"))
	rfWant(t, s, D, "checkout", "g2 rollout succeeded checkout-a>checkout-b", "g3 rollout succeeded checkout-b>checkout-c",
		"g4 rollback succeeded checkout-c>checkout-a")
	if e := s.ev(D, "checkout", 3); !strings.Contains(e.Note, "nesil 4 geri alma sayılmadı: hedef bu olayın eski revizyonu değil") {
		t.Fatalf("gerekçe notta: %q", e.Note)
	}
	if s.counts["rollback_unproven"] != 1 {
		t.Fatalf("sayaçlar: %v", s.counts)
	}
}

// R6 — DaemonSet: bilinen hash kanıtı yalnız okumadaki TEK hash ise.
func TestDetectV2_DaemonSetKnownHashOnlyWhenSole(t *testing.T) {
	const DS = V2KindDaemonSet
	t.Run("sonraki şablon değişiminde oyalanan eski hash'li pod rollback değil", func(t *testing.T) {
		s := newDetSim(t)
		s.autoImg = true
		s.tick(0, detDs("node-agent", 0, 1, "h1").V())
		s.tick(30, detDs("node-agent", 30, 2, "h1", "h2").reps(3, 0, 1, 2).V())
		// Rollout bitti (updated == desired) ama eski hash'li bir pod serisi
		// hâlâ okunuyor (sonlanan / tahliye edilmiş pod: hash sorgusunda faz
		// süzgeci yok).
		s.tick(60, detDs("node-agent", 60, 2, "h1", "h2").V())
		// yeni şablon: nesil 3; yeni hash'li ilk pod iki tik sonra görünür.
		s.tick(90, detDs("node-agent", 90, 3, "h1", "h2").reps(3, 0, 0, 3).V())
		s.tick(120, detDs("node-agent", 120, 3, "h1", "h2").reps(3, 0, 0, 3).V())
		s.tick(150, detDs("node-agent", 150, 3, "h1", "h2", "h3").reps(3, 0, 1, 2).V())
		s.tick(180, detDs("node-agent", 180, 3, "h1", "h3").V())
		rfWant(t, s, DS, "node-agent", "g2 rollout succeeded h1>h2", "g3 rollout succeeded h2>h3")
		if e := s.ev(DS, "node-agent", 3); !e.StartedAt.Equal(detAt(90)) {
			t.Fatalf("START nesil artışının ilk örneğinde: %v", e.StartedAt)
		}
	})
	t.Run("nesil artışıyla eski hash'e tam yakınsama rollback (R3: ikinci görülmede)", func(t *testing.T) {
		s := newDetSim(t)
		s.autoImg = true
		s.tick(0, detDs("node-agent", 0, 1, "h1").V())
		s.tick(30, detDs("node-agent", 30, 2, "h1", "h2").reps(3, 0, 1, 2).V())
		s.tick(60, detDs("node-agent", 60, 2, "h2").V())
		s.tick(90, detDs("node-agent", 90, 3, "h2", "h1").reps(3, 0, 1, 2).V())
		s.tick(120, detDs("node-agent", 120, 3, "h1").V())
		s.tick(150, detDs("node-agent", 150, 3, "h1").V())
		rfWant(t, s, DS, "node-agent", "g2 rollout rolled_back h1>h2", "g3 rollback succeeded h2>h1")
		if e := s.ev(DS, "node-agent", 3); !e.StartedAt.Equal(detAt(90)) {
			t.Fatalf("started_at = pending_started_at: %v", e.StartedAt)
		}
	})
}

// R6 tamamlayıcısı — çok düğümlü DaemonSet undo'su kapı süresinden (10 tik)
// uzun sürer: hash kümesi o süre boyunca {hedef, dönülen bilinen hash}
// karışık kalır, R6 bunu kanıt saymaz. Kapı dolunca hedefsiz genel START
// (rollout) DEĞİL, dönülen hash'e hedefli ROLLBACK yazılır; geri alınan deploy
// rolled_back olur.
func TestDetectV2_DaemonSetSlowReturnIsRollback(t *testing.T) {
	const DS = V2KindDaemonSet
	t.Run("karışık faz kapıdan uzun: kapı dolunca hedefli ROLLBACK", func(t *testing.T) {
		s := newDetSim(t)
		s.autoImg = true
		s.tick(0, detDs("node-agent", 0, 1, "h1").V())
		s.tick(30, detDs("node-agent", 30, 2, "h1", "h2").reps(3, 0, 1, 2).V())
		s.tick(60, detDs("node-agent", 60, 2, "h2").V())
		for at := 90; at <= 360; at += 30 { // undo: nesil 3, düğümler tek tek döner
			s.tick(at, detDs("node-agent", at, 3, "h2", "h1").reps(3, 0, 1, 2).V())
		}
		rfWant(t, s, DS, "node-agent", "g2 rollout succeeded h1>h2")
		if s.counts["waiting"] != 10 {
			t.Fatalf("kapı dolmadan START yok: %v", s.counts)
		}
		s.tick(390, detDs("node-agent", 390, 3, "h2", "h1").reps(3, 0, 2, 2).V())
		rfWant(t, s, DS, "node-agent", "g2 rollout rolled_back h1>h2", "g3 rollback progressing h2>h1")
		s.tick(420, detDs("node-agent", 420, 3, "h2", "h1").reps(3, 0, 2, 2).V())
		s.tick(450, detDs("node-agent", 450, 3, "h1").V())
		rfWant(t, s, DS, "node-agent", "g2 rollout rolled_back h1>h2", "g3 rollback succeeded h2>h1")
		if e := s.ev(DS, "node-agent", 3); !e.StartedAt.Equal(detAt(90)) || !strings.Contains(e.Note, "kapı süresince") {
			t.Fatalf("started_at = pending_started_at, notlu: %+v", e)
		}
		if st := s.st(DS, "node-agent"); st.CurrentRevision != "h1" || st.PendingGeneration != 0 {
			t.Fatalf("durum: %+v", st)
		}
		if s.counts["known_gate_start"] != 1 || s.counts["generic_start"] != 0 {
			t.Fatalf("sayaçlar: %v", s.counts)
		}
	})
	t.Run("oyalanan eski hash + pod'ları kurulamayan yeni şablon (updated 0): genel START rollout kalır", func(t *testing.T) {
		s := newDetSim(t)
		s.autoImg = true
		s.tick(0, detDs("node-agent", 0, 1, "h1").V())
		s.tick(30, detDs("node-agent", 30, 2, "h1", "h2").reps(3, 0, 1, 2).V())
		s.tick(60, detDs("node-agent", 60, 2, "h1", "h2").V()) // bitti; eski hash'li pod serisi oyalanıyor
		for at := 90; at <= 420; at += 30 {
			s.tick(at, detDs("node-agent", at, 3, "h1", "h2").reps(3, 0, 0, 3).V())
		}
		rfWant(t, s, DS, "node-agent", "g2 rollout succeeded h1>h2", "g3 rollout progressing h2>")
		if s.counts["known_gate_start"] != 0 || s.counts["generic_start"] != 1 {
			t.Fatalf("sayaçlar: %v", s.counts)
		}
	})
}

// R3 üst sınır — bilinen hedef her okumada değişirse (iki yazar şablonu iki
// bilinen revizyon arasında çeviriyor) teyit hiç gelmez. Hedefi değişen
// görülme teyit DEĞİLDİR (bekletme sürer); kesintisiz bekletme kapı süresini
// doldurunca o tikin hedefiyle START yazılır — bekleyen nesil sonsuza dek
// askıda kalmaz.
func TestDetectV2_KnownHoldIsCapped(t *testing.T) {
	const S = V2KindStatefulSet
	s := newDetSim(t)
	s.autoImg = true
	s.tick(0, detSts("ledger", 0, 1, "r1", "r1").V())
	s.tick(30, detSts("ledger", 30, 2, "r1", "r2").V())
	s.tick(60, detSts("ledger", 60, 2, "r2", "r2").V())
	s.tick(90, detSts("ledger", 90, 3, "r2", "r3").V())
	s.tick(120, detSts("ledger", 120, 3, "r3", "r3").V())
	alt := func(at int) V2Observation {
		i := (at - 150) / 30
		return detSts("ledger", at, uint64(4+i), "r3", []string{"r1", "r2"}[i%2]).V()
	}
	for at := 150; at <= 420; at += 30 {
		s.tick(at, alt(at))
	}
	rfWant(t, s, S, "ledger", "g2 rollout succeeded r1>r2", "g3 rollout succeeded r2>r3")
	if st := s.st(S, "ledger"); s.counts["known_debounce"] != 10 || s.counts["known_hold_cap"] != 0 || st.PendingGeneration != 13 || st.CurrentRevision != "r3" {
		t.Fatalf("hedefi değişen görülme teyit değildir, bekletme sürer: %+v %v", st, s.counts)
	}
	s.tick(450, alt(450)) // 450 − 150 = kapı süresi (10 × 30 s)
	rfWant(t, s, S, "ledger", "g2 rollout succeeded r1>r2", "g3 rollout succeeded r2>r3", "g14 rollback progressing r3>r1")
	if st := s.st(S, "ledger"); s.counts["known_hold_cap"] != 1 || st.PendingGeneration != 0 || st.CurrentRevision != "r1" {
		t.Fatalf("üst sınırda START: %+v %v", st, s.counts)
	}
	if len(s.mem.KnownSeen) != 0 {
		t.Fatalf("START sonrası bekletme belleği boşalır: %v", s.mem.KnownSeen)
	}
}

// R3 — teyit ARDIŞIK iki tam okuma ister: bekletilen kanıt atlanan tikte
// (kısmi okuma) düşer. Araya kısmi okuma giren iki tek örneklik KSM boşluğu
// birbirini teyit etmez (kısmi okuma ile boşluk aynı nedenden doğar).
func TestDetectV2_SkippedTickDropsHeldEvidence(t *testing.T) {
	const D = V2KindDeployment
	s := newDetSim(t)
	s.autoImg = true
	gap := func(at int) V2Observation { // R7: sayaçlar yerleşik görünür (yoksa kanıt hiç kurulmaz)
		return detDep("checkout", at, 3).reps(4, 4, 4, 4).rs("checkout-a", 1).rs("checkout-b", 0).V()
	}
	s.tick(0, detSteady("checkout", 0, 1, "checkout-a"))
	s.tick(30, detRolling("checkout", 30, 2, 2, "checkout-a", "checkout-b"))
	s.tick(60, detDep("checkout", 60, 3).reps(4, 5, 3, 4).rs("checkout-a", 1).rs("checkout-b", 3).V()) // HPA 3→4
	s.tick(90, gap(90))
	if s.mem.KnownSeen[V2Key{"cluster-a", "pay", D, "checkout"}].Target != "checkout-a" {
		t.Fatalf("ilk boşluk bekletilir: %v", s.mem.KnownSeen)
	}
	s.mem.Absent = map[V2Key]int{{"cluster-a", "pay", D, "gone-api"}: 2}
	s.snap(120, V2Snapshot{Complete: false, Presence: s.pres})
	if len(s.mem.KnownSeen) != 0 || s.mem.Absent[V2Key{"cluster-a", "pay", D, "gone-api"}] != 2 {
		t.Fatalf("atlanan tik: bekletilen kanıt düşer, yokluk sayaçları kalır: %+v", s.mem)
	}
	s.mem.Absent = nil
	s.tick(150, gap(150)) // ikinci boşluk, daha yeni örnek: teyit DEĞİL
	rfWant(t, s, D, "checkout", "g2 rollout progressing checkout-a>checkout-b")
	s.tick(180, detDep("checkout", 180, 3).reps(4, 4, 4, 4).rs("checkout-a", 0).rs("checkout-b", 4).V())
	rfWant(t, s, D, "checkout", "g2 rollout succeeded checkout-a>checkout-b")
	if s.counts["known_debounce"] != 2 || s.counts["skipped_partial"] != 1 || s.counts["start"] != 1 {
		t.Fatalf("sayaçlar: %v", s.counts)
	}
}

// R3 — start_reused kısayolu yalnız bu neslin olayı AYNI hedefle yazılmışsa:
// durum kaybından sonra kanıt başka bir bilinen revizyonu gösteriyorsa
// (olay a'ya açıldı, etkin küme z) bekletme atlanmaz.
func TestDetectV2_LostStateDifferentTargetIsStillHeld(t *testing.T) {
	const D = V2KindDeployment
	s := newDetSim(t)
	s.autoImg = true
	s.tick(0, detSteady("checkout", 0, 1, "checkout-a", "checkout-z"))
	s.tick(30, detDep("checkout", 30, 2).reps(3, 4, 2, 3).rs("checkout-a", 2).rs("checkout-b", 2).rs("checkout-z", 0).V())
	s.tick(60, detSteady("checkout", 60, 2, "checkout-b", "checkout-a", "checkout-z"))
	back := func(at int) V2Observation {
		return detDep("checkout", at, 3).reps(3, 4, 2, 3).rs("checkout-b", 2).rs("checkout-a", 2).rs("checkout-z", 0).V()
	}
	s.tick(90, back(90))
	before := s.saveStates()
	s.tick(120, back(120))
	rfWant(t, s, D, "checkout", "g2 rollout rolled_back checkout-a>checkout-b", "g3 rollback progressing checkout-b>checkout-a")
	s.loseState(before, D, "checkout")
	s.failover()
	s.tick(150, detSteady("checkout", 150, 3, "checkout-z", "checkout-a", "checkout-b"))
	if st := s.st(D, "checkout"); st.PendingGeneration != 3 || st.CurrentRevision != "checkout-b" || s.counts["start_reused"] != 0 || s.counts["known_debounce"] != 2 {
		t.Fatalf("başka hedef: bekletilmeli, start_reused yok: %+v %v", st, s.counts)
	}
}

// R2 — StatefulSet: nesil artışı olmadan bilinen revizyona dönüş yalnız
// YERLEŞİKSE benimsenir (observed ≥ generation VE bütün pod'lar update
// revizyonunda: current == update). settledTarget StatefulSet'te yalnız
// update_revision'dır; yerleşikliği converged denetler.
func TestDetectV2_StatefulSetNoBumpAdoptOnlyWhenSettled(t *testing.T) {
	const S = V2KindStatefulSet
	s := newDetSim(t)
	s.autoImg = true
	s.tick(0, detSts("ledger", 0, 1, "r1", "r1").V())
	s.tick(30, detSts("ledger", 30, 2, "r1", "r2").V())
	s.tick(60, detSts("ledger", 60, 2, "r2", "r2").V())
	s.tick(90, detSts("ledger", 90, 2, "r2", "r1").V()) // pod'lar hâlâ r2'de
	if st := s.st(S, "ledger"); st.CurrentRevision != "r2" || s.counts["adopt_known"] != 0 || s.counts["reactivation_without_bump"] != 1 {
		t.Fatalf("rollout ortası (current ≠ update) benimsenmez: %+v %v", st, s.counts)
	}
	s.tick(120, detSts("ledger", 120, 2, "r1", "r1").og(1).V()) // observed geride
	if st := s.st(S, "ledger"); st.CurrentRevision != "r2" || s.counts["adopt_known"] != 0 {
		t.Fatalf("observed < generation benimsenmez: %+v %v", st, s.counts)
	}
	s.tick(150, detSts("ledger", 150, 2, "r1", "r1").V())
	if st := s.st(S, "ledger"); st.CurrentRevision != "r1" || s.counts["adopt_known"] != 1 {
		t.Fatalf("yerleşik yakınsama benimsenir: %+v %v", st, s.counts)
	}
	rfWant(t, s, S, "ledger", "g2 rollout succeeded r1>r2")
}

// rfSibling — R2 (binen artış) senaryosunun gözlemi: checkout-a (eski) +
// tek tikte kurulan iki RS (pick: dedektörün seçtiği ara RS; final: rollout'un
// gerçek hedefi). Dedektör RS'leri ADA göre sıralar (v2NormObs); hash sonekleri
// rastgele olduğundan gerçek hedef, seçilenden önce de sonra da sıralanabilir.
func rfSibling(at int, gen uint64, reps [4]uint32, a uint32, pick string, pickSpec uint32, final string, finalSpec uint32) *detB {
	return detDep("checkout", at, gen).reps(reps[0], reps[1], reps[2], reps[3]).rs("checkout-a", a).rs(pick, pickSpec).rs(final, finalSpec)
}

// R2 (binen artış) — Operator-reported (2026-12-18): tek tikte iki şablon
// değişimi (apply + rollout restart: nesil 1→3; RS a:6 b:2 c:0) → dedektör ara
// RS'yi (b) seçer; rollout sürerken HPA nesli artırır (6→8) ve iş yükü gerçek
// hedefe (c) yakınsar. Düzeltmeden ÖNCE: "g3 rollout superseded a>b" +
// "g4 rollback succeeded b>c" — gerçek deploy superseded, EN YENİ revizyona
// HPA saatinde Rollback. Beklenen: tek satır "g3 rollout succeeded a>c", HPA
// artışı ölçek olarak emilir.
func TestDetectV2_RidingBumpConvergesOnSiblingRevision(t *testing.T) {
	const D = V2KindDeployment
	for _, tc := range []struct{ name, pick, final string }{
		{"ad sırasında seçilen RS önce", "checkout-b", "checkout-c"},
		{"ad sırasında gerçek hedef önce (known_revisions'ta seçilen yine önce)", "checkout-y", "checkout-x"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newDetSim(t)
			s.autoImg = true
			s.tick(0, detDep("checkout", 0, 1).reps(6, 6, 6, 6).rs("checkout-a", 6).V())
			s.tick(30, rfSibling(30, 3, [4]uint32{6, 8, 2, 6}, 6, tc.pick, 2, tc.final, 0).V())
			rfWant(t, s, D, "checkout", "g3 rollout progressing checkout-a>"+tc.pick)
			if k := s.st(D, "checkout").KnownRevisions; !reflect.DeepEqual(k, []string{"checkout-a", tc.pick, tc.final}) {
				t.Fatalf("known_revisions: START hedefi, aynı tikte ilk görülen kardeşlerinden ÖNCE yazılır: %v", k)
			}
			s.tick(60, rfSibling(60, 4, [4]uint32{8, 10, 4, 6}, 6, tc.pick, 0, tc.final, 4).V()) // HPA 6→8
			rfWant(t, s, D, "checkout", "g3 rollout progressing checkout-a>"+tc.pick)
			if st := s.st(D, "checkout"); st.PendingGeneration != 4 || s.counts["ride_along"] != 1 {
				t.Fatalf("HPA artışı açık olayla bekler: %+v %v", st, s.counts)
			}
			for at := 90; at <= 150; at += 30 { // yalnız gerçek hedef etkin; sonraki örnekler de rollback üretmemeli
				s.tick(at, rfSibling(at, 4, [4]uint32{8, 8, 8, 8}, 0, tc.pick, 0, tc.final, 8).V())
				rfWant(t, s, D, "checkout", "g3 rollout succeeded checkout-a>"+tc.final)
			}
			e := s.ev(D, "checkout", 3)
			if !reflect.DeepEqual(e.Images, []string{"registry.example.test/checkout:" + tc.final}) || !strings.Contains(e.Note, "hedef düzeltildi") ||
				!e.SucceededAt.Equal(detAt(90)) || !e.StartedAt.Equal(detAt(30)) {
				t.Fatalf("yeniden hedeflenen olay gerçek hedefin imajını ve notu taşır, yakınsama örneğinde biter: %+v", e)
			}
			if st := s.st(D, "checkout"); st.CurrentRevision != tc.final || st.Generation != 4 || st.PendingGeneration != 0 || st.OpenGeneration != 0 {
				t.Fatalf("hedef gerçek RS, HPA artışı emilmiş olmalı: %+v", st)
			}
			if s.counts["start"] != 1 || s.counts["retarget"] != 1 || s.counts["scale_only"] != 1 || s.counts["known_debounce"] != 0 {
				t.Fatalf("sayaçlar: %v", s.counts)
			}
		})
	}
	t.Run("yakınsama tikinde eski pod hâlâ sayılıyor: bir örnek bekletilir, sonra yeniden hedeflenir", func(t *testing.T) {
		s := newDetSim(t)
		s.autoImg = true
		s.tick(0, detDep("checkout", 0, 1).reps(6, 6, 6, 6).rs("checkout-a", 6).V())
		s.tick(30, rfSibling(30, 3, [4]uint32{6, 8, 2, 6}, 6, "checkout-b", 2, "checkout-c", 0).V())
		s.tick(60, rfSibling(60, 4, [4]uint32{8, 10, 4, 6}, 6, "checkout-b", 0, "checkout-c", 4).V())
		s.tick(90, rfSibling(90, 4, [4]uint32{8, 9, 8, 8}, 0, "checkout-b", 0, "checkout-c", 8).V()) // status > updated: yerleşik değil
		rfWant(t, s, D, "checkout", "g3 rollout progressing checkout-a>checkout-b")
		if st := s.st(D, "checkout"); st.PendingGeneration != 4 || st.CurrentRevision != "checkout-b" || s.counts["known_unsettled"] != 1 {
			t.Fatalf("yerleşmeden yeniden hedeflenmez (R7: kanıt kurulmaz): %+v %v", st, s.counts)
		}
		s.tick(120, rfSibling(120, 4, [4]uint32{8, 8, 8, 8}, 0, "checkout-b", 0, "checkout-c", 8).V())
		s.tick(150, rfSibling(150, 4, [4]uint32{8, 8, 8, 8}, 0, "checkout-b", 0, "checkout-c", 8).V())
		rfWant(t, s, D, "checkout", "g3 rollout succeeded checkout-a>checkout-c")
		if st := s.st(D, "checkout"); st.CurrentRevision != "checkout-c" || st.Generation != 4 || st.PendingGeneration != 0 {
			t.Fatalf("durum: %+v", st)
		}
	})
	t.Run("yakınsadı ama pod'lar henüz hazır değil: olay yeni hedefte açık kalır, artış onunla bekler", func(t *testing.T) {
		s := newDetSim(t)
		s.autoImg = true
		s.tick(0, detDep("checkout", 0, 1).reps(6, 6, 6, 6).rs("checkout-a", 6).V())
		s.tick(30, rfSibling(30, 3, [4]uint32{6, 8, 2, 6}, 6, "checkout-b", 2, "checkout-c", 0).V())
		s.tick(60, rfSibling(60, 4, [4]uint32{8, 10, 4, 6}, 6, "checkout-b", 0, "checkout-c", 4).V())
		s.tick(90, rfSibling(90, 4, [4]uint32{8, 8, 8, 6}, 0, "checkout-b", 0, "checkout-c", 8).V()) // available < updated
		rfWant(t, s, D, "checkout", "g3 rollout progressing checkout-a>checkout-c")
		if st := s.st(D, "checkout"); st.CurrentRevision != "checkout-c" || st.PendingGeneration != 4 || st.OpenGeneration != 3 {
			t.Fatalf("durum: %+v", st)
		}
		s.tick(120, rfSibling(120, 4, [4]uint32{8, 8, 8, 8}, 0, "checkout-b", 0, "checkout-c", 8).V())
		rfWant(t, s, D, "checkout", "g3 rollout succeeded checkout-a>checkout-c")
		if st := s.st(D, "checkout"); st.Generation != 4 || st.PendingGeneration != 0 || s.counts["scale_only"] != 1 || s.counts["start"] != 1 {
			t.Fatalf("artış olay kapanınca emilir: %+v %v", st, s.counts)
		}
	})
	t.Run("DaemonSet: aynı tikte iki yeni hash, binen artışla öbürüne yakınsama", func(t *testing.T) {
		const DS = V2KindDaemonSet
		s := newDetSim(t)
		s.autoImg = true
		s.tick(0, detDs("node-agent", 0, 1, "h1").V())
		s.tick(30, detDs("node-agent", 30, 3, "h1", "h2", "h3").reps(3, 0, 1, 2).V()) // seçilen: h3 (ad sırası)
		rfWant(t, s, DS, "node-agent", "g3 rollout progressing h1>h3")
		s.tick(60, detDs("node-agent", 60, 4, "h1", "h2").reps(3, 0, 2, 2).V()) // nesil artışı (şablon dışı)
		s.tick(90, detDs("node-agent", 90, 4, "h2").V())
		s.tick(120, detDs("node-agent", 120, 4, "h2").V())
		rfWant(t, s, DS, "node-agent", "g3 rollout succeeded h1>h2")
		if st := s.st(DS, "node-agent"); st.CurrentRevision != "h2" || st.Generation != 4 || st.PendingGeneration != 0 {
			t.Fatalf("durum: %+v", st)
		}
	})
}

// R2 (binen artış) + R4 — aynı senaryo, ara RS (b) ile gerçek hedef (c) AYNI
// imajda (rollout restart). Düzeltmeden ÖNCE ikinci satır "önceki şablona
// dönüş: imaj aynı" notlu config'ti; beklenen yine tek satır a>c rollout.
func TestDetectV2_RidingBumpSiblingWithSameImage(t *testing.T) {
	const D = V2KindDeployment
	img := func(b *detB) V2Observation {
		return b.img("checkout-a", rfImg14).img("checkout-b", rfImg15).img("checkout-c", rfImg15).V()
	}
	s := newDetSim(t)
	s.tick(0, detDep("checkout", 0, 1).reps(6, 6, 6, 6).rs("checkout-a", 6).img("checkout-a", rfImg14).V())
	s.tick(30, img(rfSibling(30, 3, [4]uint32{6, 8, 2, 6}, 6, "checkout-b", 2, "checkout-c", 0)))
	s.tick(60, img(rfSibling(60, 4, [4]uint32{8, 10, 4, 6}, 6, "checkout-b", 0, "checkout-c", 4)))
	for at := 90; at <= 150; at += 30 {
		s.tick(at, img(rfSibling(at, 4, [4]uint32{8, 8, 8, 8}, 0, "checkout-b", 0, "checkout-c", 8)))
	}
	rfWant(t, s, D, "checkout", "g3 rollout succeeded checkout-a>checkout-c")
	e := s.ev(D, "checkout", 3)
	if !reflect.DeepEqual(e.Images, []string{rfImg15}) || !reflect.DeepEqual(e.PrevImages, []string{rfImg14}) || strings.Contains(e.Note, v2NoteSameImageReturn) {
		t.Fatalf("deploy 1.4 → 1.5; \"imaj aynı\" notu yok: %+v", e)
	}
	if st := s.st(D, "checkout"); st.CurrentRevision != "checkout-c" || st.Generation != 4 || st.PendingGeneration != 0 {
		t.Fatalf("durum: %+v", st)
	}
	if s.counts["start"] != 1 || s.counts["retarget"] != 1 || s.counts["scale_only"] != 1 {
		t.Fatalf("sayaçlar: %v", s.counts)
	}
}

// R2 (binen artış) KORUNAN DAVRANIŞ — rollout ortasında düz `kubectl rollout
// undo`, üstünde HPA artışıyla: iş yükü açık olayın ESKİ revizyonuna (a)
// yakınsar. Yeniden hedefleme YOK: R3 teyidinden sonra ROLLBACK, açık olay
// bugünkü gibi rolled_back (R5: hedef = olayın eski revizyonu). Kardeş RS'nin
// (c) varlığı sonucu değiştirmez. Düzeltmeden önce de sonra da geçer.
func TestDetectV2_MidRolloutUndoWithRidingBumpIsStillRollback(t *testing.T) {
	const D = V2KindDeployment
	s := newDetSim(t)
	s.autoImg = true
	s.tick(0, detDep("checkout", 0, 1).reps(6, 6, 6, 6).rs("checkout-a", 6).V())
	s.tick(30, rfSibling(30, 3, [4]uint32{6, 8, 2, 6}, 6, "checkout-b", 2, "checkout-c", 0).V())
	s.tick(60, rfSibling(60, 4, [4]uint32{8, 10, 4, 6}, 6, "checkout-b", 4, "checkout-c", 0).V()) // HPA 6→8
	rfWant(t, s, D, "checkout", "g3 rollout progressing checkout-a>checkout-b")
	s.tick(90, rfSibling(90, 5, [4]uint32{8, 10, 6, 8}, 6, "checkout-b", 2, "checkout-c", 0).V()) // undo: nesil 5
	if st := s.st(D, "checkout"); st.PendingGeneration != 5 || s.counts["ride_along"] != 2 {
		t.Fatalf("artışlar açık olayla bekler: %+v %v", st, s.counts)
	}
	s.tick(120, rfSibling(120, 5, [4]uint32{8, 8, 8, 8}, 8, "checkout-b", 0, "checkout-c", 0).V())
	rfWant(t, s, D, "checkout", "g3 rollout progressing checkout-a>checkout-b")
	if st := s.st(D, "checkout"); st.PendingGeneration != 5 || st.CurrentRevision != "checkout-b" || s.counts["known_debounce"] != 1 || s.counts["retarget"] != 0 {
		t.Fatalf("eski revizyona yakınsama yeniden hedeflenmez, R3 bekletir: %+v %v", st, s.counts)
	}
	s.tick(150, rfSibling(150, 5, [4]uint32{8, 8, 8, 8}, 8, "checkout-b", 0, "checkout-c", 0).V())
	rfWant(t, s, D, "checkout", "g3 rollout rolled_back checkout-a>checkout-b", "g5 rollback succeeded checkout-b>checkout-a")
	if e := s.ev(D, "checkout", 3); !strings.Contains(e.Note, "geri alındı: nesil 5") || !e.FinishedAt.Equal(detAt(90)) {
		t.Fatalf("geri alınan açık olay: %+v", e)
	}
	if e := s.ev(D, "checkout", 5); !e.StartedAt.Equal(detAt(90)) {
		t.Fatalf("started_at = pending_started_at (undo'nun ilk örneği): %v", e.StartedAt)
	}
	if st := s.st(D, "checkout"); st.CurrentRevision != "checkout-a" || st.Generation != 5 || st.PendingGeneration != 0 || s.counts["retarget"] != 0 {
		t.Fatalf("durum: %+v %v", st, s.counts)
	}
}

// R2 (binen artış) KARDEŞ KORUMASI / KORUNAN DAVRANIŞ — rollout ortasında
// `undo --to-revision`: iş yükü, açık olayın eski revizyonu (a) OLMAYAN ama
// olay başlamadan ÖNCE de bilinen bir revizyona yakınsar. O revizyon, olayın
// hedefiyle aynı tikte ilk görülen bir kardeş değildir → yeniden hedefleme
// yok; R3 teyidinden sonra ROLLBACK, açık olay superseded (R5: hedef olayın
// eski revizyonu değil). Koruma olmasaydı (yalnız "yakınsadı ve eski revizyon
// değil") bu geri alma "g2 rollout succeeded a>eski" görünürdü. Eski
// revizyonun known_revisions'taki yeri (a'dan önce ya da sonra) sonucu
// değiştirmez. Düzeltmeden önce de sonra da geçer.
func TestDetectV2_MidRolloutUndoToOlderRevisionIsRollback(t *testing.T) {
	const D = V2KindDeployment
	for _, tc := range []struct {
		name, older string
		known       []string // t=0 sonrası known_revisions (ad sırası)
	}{
		{"eski revizyon a'dan önce bilinir", "checkout-0", []string{"checkout-0", "checkout-a"}},
		{"eski revizyon a'dan sonra bilinir", "checkout-z", []string{"checkout-a", "checkout-z"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			obs := func(at int, gen uint64, reps [4]uint32, a, b, older uint32) V2Observation {
				d := detDep("checkout", at, gen).reps(reps[0], reps[1], reps[2], reps[3]).rs("checkout-a", a).rs(tc.older, older)
				if at > 0 {
					d.rs("checkout-b", b)
				}
				return d.V()
			}
			s := newDetSim(t)
			s.autoImg = true
			s.tick(0, obs(0, 1, [4]uint32{3, 3, 3, 3}, 3, 0, 0))
			if k := s.st(D, "checkout").KnownRevisions; !reflect.DeepEqual(k, tc.known) {
				t.Fatalf("known_revisions: %v", k)
			}
			s.tick(30, obs(30, 2, [4]uint32{3, 4, 2, 3}, 2, 2, 0))
			rfWant(t, s, D, "checkout", "g2 rollout progressing checkout-a>checkout-b")
			s.tick(60, obs(60, 3, [4]uint32{3, 4, 1, 3}, 1, 2, 1)) // undo --to-revision <eski>
			s.tick(90, obs(90, 3, [4]uint32{3, 3, 3, 3}, 0, 0, 3))
			rfWant(t, s, D, "checkout", "g2 rollout progressing checkout-a>checkout-b")
			if st := s.st(D, "checkout"); st.PendingGeneration != 3 || st.CurrentRevision != "checkout-b" || s.counts["known_debounce"] != 1 || s.counts["retarget"] != 0 {
				t.Fatalf("olaydan önce bilinen revizyona yakınsama yeniden hedeflenmez: %+v %v", st, s.counts)
			}
			s.tick(120, obs(120, 3, [4]uint32{3, 3, 3, 3}, 0, 0, 3))
			rfWant(t, s, D, "checkout", "g2 rollout superseded checkout-a>checkout-b", "g3 rollback succeeded checkout-b>"+tc.older)
			if e := s.ev(D, "checkout", 3); !e.StartedAt.Equal(detAt(60)) {
				t.Fatalf("started_at = pending_started_at: %v", e.StartedAt)
			}
			if st := s.st(D, "checkout"); st.CurrentRevision != tc.older || st.Generation != 3 || st.PendingGeneration != 0 || s.counts["retarget"] != 0 {
				t.Fatalf("durum: %+v %v", st, s.counts)
			}
		})
	}
}

// R2 (binen artış) KORUNAN DAVRANIŞ — açık olay bir GERİ ALMA ise (hedefi
// START'ta biliniyordu; seçim yapılmadı, kardeşi yok) yeniden hedeflenmez:
// art arda iki `undo --to-revision` (c→a, a→b açıkken →c). known_revisions
// sırası [a, b, c] tek başına "a < b < c" koşulunu sağlar; tür denetimi
// olmasaydı açık geri alma "g5 rollback succeeded a>c" diye yeniden
// hedeflenirdi. Düzeltmeden önce de sonra da geçer.
func TestDetectV2_OpenRollbackEventIsNotRetargeted(t *testing.T) {
	const D = V2KindDeployment
	mix := func(at int, gen uint64, a, b, c uint32) V2Observation {
		return detDep("checkout", at, gen).reps(3, 4, 2, 3).rs("checkout-a", a).rs("checkout-b", b).rs("checkout-c", c).V()
	}
	s := newDetSim(t)
	s.autoImg = true
	s.tick(0, detSteady("checkout", 0, 1, "checkout-a"))
	s.tick(30, detRolling("checkout", 30, 2, 2, "checkout-a", "checkout-b"))
	s.tick(60, detSteady("checkout", 60, 2, "checkout-b", "checkout-a"))
	s.tick(90, mix(90, 3, 0, 2, 2))
	s.tick(120, detSteady("checkout", 120, 3, "checkout-c", "checkout-a", "checkout-b"))
	s.tick(150, mix(150, 4, 2, 0, 2)) // undo --to-revision a
	s.tick(180, mix(180, 4, 2, 0, 2))
	s.tick(210, detSteady("checkout", 210, 4, "checkout-a", "checkout-b", "checkout-c"))
	s.tick(240, mix(240, 5, 2, 2, 0)) // undo --to-revision b
	s.tick(270, mix(270, 5, 2, 2, 0))
	rfWant(t, s, D, "checkout", "g2 rollout succeeded checkout-a>checkout-b", "g3 rollout succeeded checkout-b>checkout-c",
		"g4 rollback succeeded checkout-c>checkout-a", "g5 rollback progressing checkout-a>checkout-b")
	if k := s.st(D, "checkout").KnownRevisions; !reflect.DeepEqual(k, []string{"checkout-a", "checkout-b", "checkout-c"}) {
		t.Fatalf("known_revisions: %v", k)
	}
	s.tick(300, mix(300, 6, 1, 1, 2)) // b'ye dönüş sürerken undo --to-revision c
	s.tick(330, detSteady("checkout", 330, 6, "checkout-c", "checkout-a", "checkout-b"))
	if st := s.st(D, "checkout"); st.PendingGeneration != 6 || st.CurrentRevision != "checkout-b" || s.counts["retarget"] != 0 {
		t.Fatalf("açık geri alma yeniden hedeflenmez, R3 bekletir: %+v %v", st, s.counts)
	}
	s.tick(360, detSteady("checkout", 360, 6, "checkout-c", "checkout-a", "checkout-b"))
	rfWant(t, s, D, "checkout", "g2 rollout succeeded checkout-a>checkout-b", "g3 rollout succeeded checkout-b>checkout-c",
		"g4 rollback succeeded checkout-c>checkout-a", "g5 rollback superseded checkout-a>checkout-b", "g6 rollback succeeded checkout-b>checkout-c")
	if s.counts["retarget"] != 0 {
		t.Fatalf("sayaçlar: %v", s.counts)
	}
}

// R2 (binen artış) STUCK KORUMASI — tek tikte iki şablon değişiminde dedektör
// EN YENİ RS'yi (c) seçmişse rollout ortasında düz `kubectl rollout undo`
// olayın eski revizyonuna (a) değil ARA revizyona (b) iner; b, olayın
// hedefiyle aynı tikte ilk görülen bir kardeştir ve undo'nun kendi nesil
// artışı "binen artış" olur. Olay STUCK ise (ya da bir kez stuck oldu:
// stuck_at dolu) yeniden hedeflenmez: başarısız deploy "succeeded" görünmez,
// geri alma satırı kaybolmaz → R3 teyidiyle ROLLBACK, açık olay superseded
// (R5: hedef olayın eski revizyonu değil). Korumadan ÖNCE:
// "g3 rollout succeeded a>b stuck=…" (retarget + scale_only), rollback yok.
func TestDetectV2_StuckEventIsNotRetargetedByRidingBump(t *testing.T) {
	const D = V2KindDeployment
	for _, tc := range []struct {
		name, reason string
		stuckAt      int // olayın stuck olduğu örnek
		pde          bool
	}{
		{"progress deadline", V2StuckProgressDeadline, 60, true},
		{"zaman aşımı", V2StuckTimeout, 630, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newDetSim(t)
			s.autoImg = true
			s.tick(0, detDep("checkout", 0, 1).reps(6, 6, 6, 6).rs("checkout-a", 6).V())
			s.tick(30, rfSibling(30, 3, [4]uint32{6, 8, 2, 6}, 6, "checkout-c", 2, "checkout-b", 0).V()) // seçilen: c (en büyük spec)
			rfWant(t, s, D, "checkout", "g3 rollout progressing checkout-a>checkout-c")
			stuck := rfSibling(tc.stuckAt, 3, [4]uint32{6, 8, 2, 6}, 6, "checkout-c", 2, "checkout-b", 0)
			if tc.pde {
				stuck.pde()
			}
			s.tick(tc.stuckAt, stuck.V())
			rfWant(t, s, D, "checkout", "g3 rollout stuck checkout-a>checkout-c stuck="+tc.reason)
			at := tc.stuckAt + 30
			s.tick(at, rfSibling(at, 4, [4]uint32{6, 8, 2, 6}, 6, "checkout-c", 0, "checkout-b", 2).V()) // undo: nesil 4, ara RS'ye
			if st := s.st(D, "checkout"); st.PendingGeneration != 4 || s.counts["ride_along"] != 1 {
				t.Fatalf("undo'nun artışı açık olayla bekler: %+v %v", st, s.counts)
			}
			s.tick(at+30, rfSibling(at+30, 4, [4]uint32{6, 6, 6, 6}, 0, "checkout-c", 0, "checkout-b", 6).V())
			rfWant(t, s, D, "checkout", "g3 rollout stuck checkout-a>checkout-c stuck="+tc.reason)
			if st := s.st(D, "checkout"); st.PendingGeneration != 4 || st.CurrentRevision != "checkout-c" || s.counts["known_debounce"] != 1 || s.counts["retarget"] != 0 {
				t.Fatalf("stuck olay yeniden hedeflenmez, R3 bekletir: %+v %v", st, s.counts)
			}
			s.tick(at+60, rfSibling(at+60, 4, [4]uint32{6, 6, 6, 6}, 0, "checkout-c", 0, "checkout-b", 6).V())
			rfWant(t, s, D, "checkout", "g3 rollout superseded checkout-a>checkout-c stuck="+tc.reason, "g4 rollback succeeded checkout-c>checkout-b")
			if e := s.ev(D, "checkout", 4); !e.StartedAt.Equal(detAt(at)) {
				t.Fatalf("started_at = pending_started_at (undo'nun ilk örneği): %v", e.StartedAt)
			}
			if st := s.st(D, "checkout"); st.CurrentRevision != "checkout-b" || st.Generation != 4 || st.PendingGeneration != 0 ||
				s.counts["retarget"] != 0 || s.counts["scale_only"] != 0 {
				t.Fatalf("durum: %+v %v", st, s.counts)
			}
		})
	}
	// Korumanın BEDELİ: yanlış seçilmiş hedefli (ara RS b) olay, rollout
	// stuckAfter'dan uzun sürdüğü için stuck olduysa binen HPA artışıyla gerçek
	// hedefe (c) yakınsama yeniden hedeflenmez → düzeltmeden önceki görünüm
	// (superseded + en yeni revizyona Rollback) bu dar durumda kalır.
	t.Run("bedel: yanlış seçilmiş hedefli olay stuck olduysa eski görünüm kalır", func(t *testing.T) {
		s := newDetSim(t)
		s.autoImg = true
		s.tick(0, detDep("checkout", 0, 1).reps(6, 6, 6, 6).rs("checkout-a", 6).V())
		s.tick(30, rfSibling(30, 3, [4]uint32{6, 8, 2, 6}, 6, "checkout-b", 2, "checkout-c", 0).V()) // seçilen: b (ara RS)
		s.tick(630, rfSibling(630, 3, [4]uint32{6, 8, 2, 6}, 6, "checkout-b", 0, "checkout-c", 2).V())
		rfWant(t, s, D, "checkout", "g3 rollout stuck checkout-a>checkout-b stuck="+V2StuckTimeout)
		s.tick(660, rfSibling(660, 4, [4]uint32{8, 10, 4, 6}, 6, "checkout-b", 0, "checkout-c", 4).V()) // HPA 6→8
		s.tick(690, rfSibling(690, 4, [4]uint32{8, 8, 8, 8}, 0, "checkout-b", 0, "checkout-c", 8).V())
		s.tick(720, rfSibling(720, 4, [4]uint32{8, 8, 8, 8}, 0, "checkout-b", 0, "checkout-c", 8).V())
		rfWant(t, s, D, "checkout", "g3 rollout superseded checkout-a>checkout-b stuck="+V2StuckTimeout, "g4 rollback succeeded checkout-b>checkout-c")
		if s.counts["retarget"] != 0 || s.counts["known_debounce"] != 1 {
			t.Fatalf("sayaçlar: %v", s.counts)
		}
	})
}

// R2 (binen artış) BEDEL (i) — OPERATÖR KARARI BEKLİYOR (kararlaştırılan
// bedelin dışında): tek tikte iki şablon değişiminde dedektör EN YENİ RS'yi (c)
// seçmiş ve olay hiç stuck olmamışsa rollout ortasında düz `kubectl rollout
// undo` ara revizyona (b) iner. KSM verisi "yanlış seçilmiş hedef + binen HPA
// artışı" ile aynıdır (kardeşe yerleşme + bekleyen artış; RS yaratılma sırası
// okunmuyor) → olay b'ye yeniden hedeflenir, undo'nun artışı scale_only
// emilir: "g3 rollout succeeded a>b", rollback satırı YOK. Bu test davranışı
// SABİTLER, doğru saymaz; karar değişirse beklenen
// "g3 rollout superseded a>c" + "g4 rollback succeeded c>b" olur.
func TestDetectV2_RidingBumpUndoToSiblingIsShownAsRetarget(t *testing.T) {
	const D = V2KindDeployment
	s := newDetSim(t)
	s.autoImg = true
	s.tick(0, detDep("checkout", 0, 1).reps(6, 6, 6, 6).rs("checkout-a", 6).V())
	s.tick(30, rfSibling(30, 3, [4]uint32{6, 8, 2, 6}, 6, "checkout-c", 2, "checkout-b", 0).V()) // seçilen: c (en yeni)
	rfWant(t, s, D, "checkout", "g3 rollout progressing checkout-a>checkout-c")
	s.tick(60, rfSibling(60, 4, [4]uint32{6, 8, 4, 6}, 4, "checkout-c", 2, "checkout-b", 2).V()) // undo: nesil 4, replika sayısı aynı
	rfWant(t, s, D, "checkout", "g3 rollout progressing checkout-a>checkout-c")
	for at := 90; at <= 150; at += 30 {
		s.tick(at, rfSibling(at, 4, [4]uint32{6, 6, 6, 6}, 0, "checkout-c", 0, "checkout-b", 6).V())
		rfWant(t, s, D, "checkout", "g3 rollout succeeded checkout-a>checkout-b")
	}
	if st := s.st(D, "checkout"); st.CurrentRevision != "checkout-b" || st.Generation != 4 || st.PendingGeneration != 0 {
		t.Fatalf("durum: %+v", st)
	}
	if s.counts["start"] != 1 || s.counts["retarget"] != 1 || s.counts["scale_only"] != 1 || s.counts["known_debounce"] != 0 {
		t.Fatalf("sayaçlar: %v", s.counts)
	}
}

// R2 (binen artış) KARDEŞ KORUMASININ GÜVENLİ TARAFI — sıra koşulu
// sıra(olayın eski revizyonu) < sıra(olayın hedefi) < sıra(hedef) üç parçasıyla
// birlikte aranır; eski revizyon listede yoksa ya da olayın hedefi ondan ÖNCE
// yazılmışsa "hedef START'ta bilinmiyordu" kanıtlanamaz → yeniden hedefleme
// yok, R3 yolu (düzeltmeden önceki davranış).
func TestDetectV2_RidingRetargetNeedsOldRevisionBeforeEventTarget(t *testing.T) {
	const D = V2KindDeployment
	// Eski revizyon known_revisions'tan atıldı (knownRevisionsMax; eski RS
	// silindi: revisionHistoryLimit). Bilinen sınır: bu durumda tek tikte iki
	// değişim + binen HPA artışı yine superseded + Rollback görünür.
	t.Run("eski revizyon listeden atılmış", func(t *testing.T) {
		s := newDetSim(t)
		s.autoImg = true
		s.set.KnownRevisionsMax = 2
		s.tick(0, detDep("checkout", 0, 1).reps(6, 6, 6, 6).rs("checkout-a", 6).V())
		s.tick(30, rfSibling(30, 3, [4]uint32{6, 8, 2, 6}, 6, "checkout-b", 2, "checkout-c", 0).V())
		s.tick(60, rfSibling(60, 4, [4]uint32{8, 10, 4, 6}, 4, "checkout-b", 0, "checkout-c", 4).V()) // HPA 6→8
		rfWant(t, s, D, "checkout", "g3 rollout progressing checkout-a>checkout-b")
		gone := func(at int, status uint32) V2Observation { // checkout-a silindi
			return detDep("checkout", at, 4).reps(8, status, 8, 8).rs("checkout-b", 0).rs("checkout-c", 8).V()
		}
		s.tick(90, gone(90, 9)) // status > updated: yerleşik değil → R7: kanıt kurulmaz
		if k := s.st(D, "checkout").KnownRevisions; !reflect.DeepEqual(k, []string{"checkout-b", "checkout-c"}) || s.counts["known_unsettled"] != 1 {
			t.Fatalf("eski revizyon atılmış olmalı: %v %v", k, s.counts)
		}
		s.tick(120, gone(120, 8)) // yerleşti → R3 bekletir
		s.tick(150, gone(150, 8)) // teyit; eski revizyon listede yok → yeniden hedefleme yok
		rfWant(t, s, D, "checkout", "g3 rollout superseded checkout-a>checkout-b", "g4 rollback succeeded checkout-b>checkout-c")
		if st := s.st(D, "checkout"); st.CurrentRevision != "checkout-c" || st.Generation != 4 || st.PendingGeneration != 0 || s.counts["retarget"] != 0 {
			t.Fatalf("durum: %+v %v", st, s.counts)
		}
	})
	// Artışsız R2 (a) yeniden hedeflemesi olayın hedefini listede eski
	// revizyonundan ÖNCEki bir revizyona taşıdı (a>b açıkken checkout-0'a
	// yakınsama: known [0, a, b], olay a>0). Sonraki artışla b'ye yakınsama
	// "0'dan sonra ilk görülen" sayılmaz: b olay başlarken de biliniyordu.
	t.Run("olayın hedefi listede eski revizyonundan önce", func(t *testing.T) {
		obs := func(at int, gen uint64, reps [4]uint32, zero, a, b uint32) V2Observation {
			return detDep("checkout", at, gen).reps(reps[0], reps[1], reps[2], reps[3]).rs("checkout-0", zero).rs("checkout-a", a).rs("checkout-b", b).V()
		}
		s := newDetSim(t)
		s.autoImg = true
		s.tick(0, detDep("checkout", 0, 1).rs("checkout-0", 0).rs("checkout-a", 3).V())
		s.tick(30, obs(30, 2, [4]uint32{3, 4, 2, 3}, 0, 2, 2))
		rfWant(t, s, D, "checkout", "g2 rollout progressing checkout-a>checkout-b")
		s.tick(60, obs(60, 2, [4]uint32{3, 3, 3, 2}, 3, 0, 0)) // artışsız checkout-0'a yerleşme (hazır değil: olay açık kalır)
		rfWant(t, s, D, "checkout", "g2 rollout progressing checkout-a>checkout-0")
		if st := s.st(D, "checkout"); !reflect.DeepEqual(st.KnownRevisions, []string{"checkout-0", "checkout-a", "checkout-b"}) || s.counts["retarget"] != 1 {
			t.Fatalf("durum: %+v %v", st, s.counts)
		}
		s.tick(90, obs(90, 3, [4]uint32{3, 4, 2, 3}, 2, 0, 2)) // nesil 3
		s.tick(120, obs(120, 3, [4]uint32{3, 3, 3, 3}, 0, 0, 3))
		rfWant(t, s, D, "checkout", "g2 rollout progressing checkout-a>checkout-0")
		if st := s.st(D, "checkout"); st.PendingGeneration != 3 || st.CurrentRevision != "checkout-0" || s.counts["known_debounce"] != 1 || s.counts["retarget"] != 1 {
			t.Fatalf("sıra kanıtlamıyorsa yeniden hedeflenmez, R3 bekletir: %+v %v", st, s.counts)
		}
		s.tick(150, obs(150, 3, [4]uint32{3, 3, 3, 3}, 0, 0, 3))
		rfWant(t, s, D, "checkout", "g2 rollout superseded checkout-a>checkout-0", "g3 rollback succeeded checkout-0>checkout-b")
		if s.counts["retarget"] != 1 {
			t.Fatalf("sayaçlar: %v", s.counts)
		}
	})
}
