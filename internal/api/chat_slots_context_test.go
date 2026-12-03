package api

// chat_slots_context_test.go — dilim 8: göreli gün penceresinin sınırları
// (sabit saat), sorudan pod'un entity doğrulaması (uçtan uca, argFill açık /
// kapalı) ve pencere önerisinin kabulü. Adlar uydurmadır.

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
)

func TestRelativeDayWindowBounds(t *testing.T) {
	at := func(d, h int) time.Time { return time.Date(2026, 11, d, h, 0, 0, 0, slotTestLoc) }
	type c struct {
		q        string
		now      time.Time
		from, to time.Time
	}
	dec := func(d, h int) time.Time { return time.Date(2026, 12, d, h, 0, 0, 0, slotTestLoc) }
	for _, x := range []c{
		{"geçen salı", slotTestNow, dec(1, 0), dec(2, 0)},
		{"3 gün önce", slotTestNow, at(30, 0), dec(1, 0)},
		{"önceki gün", slotTestNow, dec(1, 0), dec(2, 0)},
		{"2 gün önce sabah", slotTestNow, dec(1, 6), dec(1, 12)},
		{"geçen salı gece", slotTestNow, dec(1, 22), dec(2, 6)},
		{"hafta sonu", slotTestNow, at(28, 0), at(30, 0)},
		// bugün salı: "geçen salı" bir hafta öncesi
		{"geçen salı", dec(1, 10), at(24, 0), at(25, 0)},
		// cumartesi öğlen: "hafta sonu" sürüyor (şimdiye kırpılır), "geçen hafta sonu" bir önceki
		{"hafta sonu", dec(5, 12), dec(5, 0), dec(5, 12)},
		{"geçen hafta sonu", dec(5, 12), at(28, 0), at(30, 0)},
	} {
		w, ok := relativeDayWindow(guidedTokens(normalizeGuidedMsg(x.q)), x.now, slotTestLoc)
		if !ok {
			t.Errorf("%q: pencere yok", x.q)
			continue
		}
		to := time.UnixMilli(w.ToMs)
		from := to.Add(-time.Duration(w.RangeS) * time.Second)
		if !from.Equal(x.from) || !to.Equal(x.to) {
			t.Errorf("%q @%s: [%s, %s), beklenen [%s, %s) (%s)", x.q, x.now.Format("02.01 15:04"), from.In(slotTestLoc), to.In(slotTestLoc), x.from, x.to, w.Label)
		}
	}
	// Tırnak içindeki "dün" pencere değildir (yalnız argFill açıkken; kapalıyken eski hâl).
	in := stateResolveIn{Question: `loglarda "dün" geçen satırlar`, Now: slotTestNow, Loc: slotTestLoc, ArgFill: true}
	if r := resolveChatState(in); r.WindowSet {
		t.Errorf("tırnak içi dün pencere oldu: %q", r.Next.WinLabel)
	}
	in.ArgFill = false
	if r := resolveChatState(in); !r.WindowSet {
		t.Error("argFill kapalıyken eski davranış (dün penceresi) korunmalı")
	}
	// argFill kapalıyken yeni ifadeler tanınmaz: "geçen salı" pencere üretmez.
	if r := resolveChatState(stateResolveIn{Question: "geçen salı kasa-api", Now: slotTestNow, Loc: slotTestLoc}); r.WindowSet {
		t.Errorf("kapalıyken yeni ifade: %q", r.Next.WinLabel)
	}
}

func TestPodOwnerOf(t *testing.T) {
	if ok, _ := podOwnerOf(nil); ok {
		t.Fatal("kayıt yok → doğrulanmadı")
	}
	p := func(svcs ...string) entity.ResolvedPod {
		return entity.ResolvedPod{Name: "kasa-api-7d9f8-x2k4p", Services: svcs}
	}
	if ok, svc := podOwnerOf([]entity.ResolvedPod{p("kasa-api"), p("kasa-api")}); !ok || svc != "kasa-api" {
		t.Fatalf("tek sahip: %v %q", ok, svc)
	}
	if ok, svc := podOwnerOf([]entity.ResolvedPod{p("kasa-api"), p("sepet-svc")}); !ok || svc != "" {
		t.Fatalf("farklı sahipler: pod doğrulanır, servis belirsiz: %v %q", ok, svc)
	}
	if ok, svc := podOwnerOf([]entity.ResolvedPod{p()}); !ok || svc != "" {
		t.Fatalf("sahipsiz pod: %v %q", ok, svc)
	}
}

// Uçtan uca: soruda geçen pod entity'den doğrulanınca modelin pod'suz
// query_logs çağrısına konur, warnings ve künyede görünür; doğrulanamayan
// aday konmaz; argFill kapalıyken doğrulayıcı hiç çağrılmaz.
func TestQuestionPodFillWire(t *testing.T) {
	const pod = "checkout-7d9f8-x2k4p"
	calls := 0
	prev := chatQuestionPodVerify
	t.Cleanup(func() { chatQuestionPodVerify = prev })
	chatQuestionPodVerify = func(_ context.Context, _ *Server, p string) (bool, string) {
		calls++
		return p == pod, "checkout"
	}
	call := &[2]string{"query_logs", `{"service":"checkout"}`}
	podArg := func(r lfRun) any {
		cs := lfCallsOf(r.tools, "query_logs")
		if len(cs) == 0 {
			t.Fatal("query_logs çağrılmadı")
		}
		return cs[0].args["pod"]
	}
	setArgFill(t, chstore.CosreArgFillOn)
	on := lfV2Exchange(t, auth.RoleViewer, pod+" pod'unun loglarında hata var mı", call)
	if podArg(on) != pod || calls != 1 {
		t.Fatalf("açık: pod doldurulmalı (doğrulama %d kez): %v", calls, podArg(on))
	}
	if !strings.Contains(on.stream, "pod kapsamdan dolduruldu: "+pod) && !strings.Contains(string(on.bodies[len(on.bodies)-1]), "pod kapsamdan dolduruldu: "+pod) {
		t.Error("açık: doldurma warnings'te görünmeli")
	}
	calls = 0
	miss := lfV2Exchange(t, auth.RoleViewer, "checkout-6f5d4-b8n9m pod'unun loglarında hata var mı", call)
	if podArg(miss) != nil || calls != 1 {
		t.Fatalf("doğrulanamayan aday yuva olmaz (doğrulama %d kez): %v", calls, podArg(miss))
	}
	calls = 0
	setArgFill(t, chstore.CosreArgFillOff)
	off := lfV2Exchange(t, auth.RoleViewer, pod+" pod'unun loglarında hata var mı", call)
	if podArg(off) != nil || calls != 0 {
		t.Fatalf("kapalı: pod konmaz, doğrulayıcı çağrılmaz (%d): %v", calls, podArg(off))
	}
}

// Pencere önerisi kabulü: önceki soru önerinin penceresiyle yürür.
func TestOfferWindowAccept(t *testing.T) {
	o := detectOffer("sepet-svc loglarında son 1 saatte timeout yok. Son 24 saate bakayım mı?", "sepet-svc", slotTestNow.Add(-time.Minute), true)
	if o == nil || o.Kind != offerKindWindow || o.RangeS != 86400 || o.Label != "sepet-svc son 1 gün" {
		t.Fatalf("pencere önerisi: %+v", o)
	}
	if detectOffer("sepet-svc loglarında son 1 saatte timeout yok. Son 24 saate bakayım mı?", "sepet-svc", slotTestNow, false) != nil {
		t.Fatal("kapalıyken eski algılayıcı: öneri yok")
	}
	r := resolveChatState(stateResolveIn{Question: "evet", Now: slotTestNow, Loc: slotTestLoc, ArgFill: true, HasPrior: true,
		Prev: ChatContext{Service: "sepet-svc", RangeS: 3600, RangeExplicit: true, Offer: o, UpdatedAt: slotTestNow.Add(-time.Minute).UnixNano()}})
	if r.Offer == nil || !r.WindowSet || r.InheritWindow || r.Next.RangeS != 86400 || r.Next.WinToMs != 0 || !r.InheritService {
		t.Fatalf("kabul: pencere 24 saat olmalı: %+v", r)
	}
	if offerPrompt(*r.Offer) != "" {
		t.Fatal("pencere önerisinin kendi istemi yok (önceki soru yürür)")
	}
	// Bayat öneri yürümez.
	r = resolveChatState(stateResolveIn{Question: "evet", Now: slotTestNow.Add(time.Hour), Loc: slotTestLoc, ArgFill: true, HasPrior: true,
		Prev: ChatContext{Service: "sepet-svc", Offer: o, UpdatedAt: slotTestNow.UnixNano()}})
	if r.Offer != nil {
		t.Fatal("TTL dışı öneri yürümemeli")
	}
}
