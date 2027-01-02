package api

// Dal incelemesi ve sohbet turu 2 (2027-01-02) bulgularının SAF testleri.

import (
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
	"github.com/cilcenk/coremetry/internal/trword"
)

func TestServiceNamesSurviveWordRestore(t *testing.T) {
	svcs := []string{"musteri-api", "kullanici", "statement-service", "statement-generator"}
	trword.Protect(svcs)
	t.Cleanup(func() { trword.Protect(nil) })
	for q, want := range map[string]string{
		"musteri servisi nasil":                    "musteri-api",
		"kullanici servisinde hata var mi":         "kullanici",
		"statement servis agir calisiyo sebebi ne": "",
		"statement servisleri nasil":               "",
		"statement nasil":                          "",
		"statement-generator servisi neden yavaş":  "statement-generator",
	} {
		if got := extractServiceEntity(normalizeGuidedMsg(q), svcs, nil); got != want {
			t.Errorf("%q: %q, %q bekleniyordu", q, got, want)
		}
	}
}

func TestServiceWordName(t *testing.T) {
	svcs := []string{"statement-service", "statement-generator"}
	for q, want := range map[string]string{"statement servis agir calisiyo sebebi ne": "statement-service", "statement servisleri nasil": "", "yeni servis nasil": ""} {
		if got := serviceWordName(q, svcs); got != want {
			t.Errorf("%q: %q", q, got)
		}
	}
}

func TestNoReadNeeded(t *testing.T) {
	st := ChatContext{Service: "checkout"}
	for a, retry := range map[string]bool{
		"Rica ederim.":             false,
		"Rica ederim, iyi günler!": false,
		"Tamam, görüşürüz.":        false,
		"Bunu bilemem.":            false,
		"Yarın için tahmin yapabilen bir aracım yok. Dün aynı saatlere göre kıyas yapabilirim; istersen bakayım.": false,
		"Deploy yok.":                                       true,
		"Telemetride hata yok.":                             true,
		"Telemetri hatası yok.":                             true,
		"Son 1 saatte telemetride hata yok.":                true,
		"Bunu hesaplayamam. Ama son bir saatte deploy yok.": true,
		"Tamam, hata yok.":                                  true,
		"Evet, aynı şekilde devam ediyor.":                  true,
		"Sayıları okuyorum.":                                true,
	} {
		if got := noToolTelemetryAnswer(true, 0, "peki durum ne", st, a); got != retry {
			t.Errorf("%q: ek tur %v, %v bekleniyordu", a, got, retry)
		}
	}
}

func TestSlowPrefetchScope(t *testing.T) {
	plan := func(q string) bool {
		_, _, ok := subjectPrefetchPlan(subjectPrefetchIn{Question: q, Service: "checkout", PageService: "checkout", Offered: func(string) bool { return true }})
		return ok
	}
	for q, want := range map[string]bool{
		"neden yavaş": true, "niye agir calisiyor": true,
		"bütün servisler neden yavaş": false, "takımımın servisleri neden yavaş": false, "hangi servisler yavaş ve neden": false,
		"bu sayfa neden yavaş açılıyor": false, "coremetry neden yavaş": false,
	} {
		if plan(q) != want {
			t.Errorf("%q: %v bekleniyordu", q, want)
		}
	}
}

func TestSingleLinePastedError(t *testing.T) {
	for q, want := range map[string]bool{
		"bu hata nerede: SocketTimeoutException: Read timed out after 30000 ms while calling psp-gateway": true,
		"TimeoutException nedir": false, "TimeoutException: kaç kez oldu?": false, "checkout'ta NullPointerException var mı": false,
	} {
		if pastedErrorAsk(q) != want {
			t.Errorf("%q: %v bekleniyordu", q, want)
		}
	}
}

func TestHowToShapes(t *testing.T) {
	for q, want := range map[string]bool{
		"p95 1 sn yi gecerse haber versin istiyorum nerden ayarlanir": true, "alarm kurcam buna nasil yapiliyo": true, "alarm kurali nasil eklenir": true,
		"hata nerden geliyor": false, "hata nasıl oluştu": false, "checkout nasıl": false, "yeni eklenen endpoint nasıl": false, "pod nasıl kurtuldu": false,
	} {
		if got := hasHowToShape(guidedTokens(normalizeGuidedMsg(q))); got != want {
			t.Errorf("%q: %v bekleniyordu", q, want)
		}
	}
}

func TestNightIsNotAnErrorMessage(t *testing.T) {
	for _, q := range []string{"checkout da hata var mi dun gece", "checkout'ta bu sabah hata var mı", "checkout'ta öğleden sonra hata var mı"} {
		if a, ok := errMsgAskDetect(q, []string{"checkout"}, "checkout"); ok {
			t.Errorf("%q: %q arandı", q, a.Keyword)
		}
	}
	if a, ok := errMsgAskDetect("checkout'ta dün gece insufficient funds hatası var mı", []string{"checkout"}, "checkout"); !ok || a.Keyword != "insufficient funds" {
		t.Errorf("mesaj araması bozuldu: %+v %v", a, ok)
	}
}

func TestExternalHostsCallerCapIsNotAbsence(t *testing.T) {
	rows := []chstore.ExternalHost{{Host: "psp.example.net", Calls: 10, Errors: 1, Callers: 12, CallerNames: []string{"a", "b"}}}
	got := externalHostsTextTR(rows, "checkout", "")
	if strings.Contains(got, "kaydı yok") || !strings.Contains(got, "bilinmiyor): psp.example.net") {
		t.Errorf("tavan yokluk sanıldı: %s", got)
	}
	if got = externalHostsTextTR(rows, "a", ""); strings.Contains(got, "bilinmiyor") {
		t.Errorf("bilinen çağıran: %s", got)
	}
}

func TestClauseMatchesReads(t *testing.T) {
	turn := func(tool string, args map[string]any) *chatStateTurn {
		x := &chatStateTurn{st: &chatContextState{}, assumedWin: "son 1 güne"}
		x.st.ctx.RangeS = 86400
		x.noteReadArgs(tool, args)
		return x
	}
	for name, c := range map[string]struct {
		t        *chatStateTurn
		svc, win string
	}{
		"uyuyor":        {turn("x", map[string]any{"service": "checkout", "range_s": 86400.0}), "checkout", "son 1 güne"},
		"başka pencere": {turn("x", map[string]any{"service": "checkout", "range_s": 21600.0}), "checkout", ""},
		"başka servis":  {turn("x", map[string]any{"service": "ledger", "range_s": 86400.0}), "", "son 1 güne"},
		"açık problem":  {turn(mcptools.LFProblemsName, map[string]any{"service": "checkout", "range_s": 86400.0}), "checkout", ""},
		"argüman yok":   {turn("x", map[string]any{}), "checkout", "son 1 güne"},
	} {
		if svc, win := c.t.clauseMatchesReads("checkout", "son 1 güne"); svc != c.svc || win != c.win {
			t.Errorf("%s: %q %q", name, svc, win)
		}
	}
}

func TestCarriedCriticalStepUsesOwnTime(t *testing.T) {
	fs := ledgerFacts(mcptools.ExplainTraceName, "", "", `{"critical_path":[{"service":"ledger","name":"post","kind":"server","self_ms":309,"self_on_path_ms":334,"top":true}]}`)
	if len(fs) != 1 || fs[0].Value != 309 {
		t.Errorf("%+v", fs)
	}
}

func TestExceptionFollowUpKeepsTools(t *testing.T) {
	turn := &chatStateTurn{st: &chatContextState{}}
	if turn.priorExceptionRead() || (*chatStateTurn)(nil).priorExceptionRead() {
		t.Error("önceki araç yokken")
	}
	turn.st.ctx.Steps = []string{"list_exception_groups · ok · 3 grup"}
	if !turn.priorExceptionRead() {
		t.Error("önceki istisna okuması")
	}
	if got := rankChatSkills(skillSelectIn{Question: "kodda nerden geliyo", ExcFollowUp: true}); len(got) == 0 || got[0] != mcptools.SkillProblems {
		t.Errorf("sıra: %v", got)
	}
}

func TestPodTrafficInGuidedEvidence(t *testing.T) {
	d := mcptools.PodHealthData{Service: "checkout", Traffic: []mcptools.PodTrafficRow{{Pod: "checkout-1", Spans: 1200, Errors: 6, ErrorRatePct: 0.5, AvgMs: 285}}}
	if got, _, _ := renderPodHealthEvidenceTR(d); !strings.Contains(got, "checkout-1: ortalama 285 ms, 1.200 span, 6 hata (%0,50)") {
		t.Errorf("%s", got)
	}
	d.Traffic, d.TrafficUnavailable = nil, true
	if got, _, _ := renderPodHealthEvidenceTR(d); !strings.Contains(got, "okunamadı") {
		t.Errorf("%s", got)
	}
}

func TestDurationsInHoursMatchEvidence(t *testing.T) {
	for ans, ok := range map[string]bool{"4,1 saattir açık.": true, "41 dakika 12 saniye sürdü.": true, "7,3 saattir açık.": false} {
		x := &answerVerifyTurn{loc: time.UTC, catalog: []string{"checkout"}}
		x.addTool("problems", nil, `{"evidence":"4.1 saattir açık, süre 41m 12s"}`)
		x.setAnswer(verifyTierLoop, ans)
		o, done := x.finish()
		if !done {
			t.Fatal("doğrulama koşmadı")
		}
		t.Logf("%q %s", ans, o.Compact)
		if bad := strings.Contains(o.Compact, "†") || !strings.Contains(o.Compact, "duration=1/1/0/0") && !strings.Contains(o.Compact, "duration=2/2/0/0"); bad == ok {
			t.Errorf("%q: %s", ans, o.Compact)
		}
	}
}
