package api

// qwen_round7_test.go — soru turu 5'in (2027-01-02) regresyonları: konuşma
// durumu, saat ifadeleri, öneriler.

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/copilot"
)

var r7Services = []string{"card-service", "mobile-bff", "loan-service", "underwriting-service", "fraud-scoring-v2"}

func r7Resolve(q string, prev ChatContext, now time.Time, hasPrior bool) stateResolveOut {
	return resolveChatState(stateResolveIn{Question: q, Prev: prev, Now: now, Loc: r4Loc, Services: r7Services, HasPrior: hasPrior, ArgFill: true})
}

// Çözücünün bütünü sınanır: saat ayrıştırıcısı adedi reddetse de ortak tarih
// ayrıştırıcısı onu yeniden saat okuyordu.
func TestResolvedCountsAreNotHours(t *testing.T) {
	now := r4At("2027-01-02 04:53")
	prev := ChatContext{RangeS: 3600, RangeExplicit: true, WinToMs: r4At("2027-01-01 11:00").UnixMilli()}
	for _, q := range []string{"en yavaş 10-15 servis hangileri", "en yavaş 10-15 endpoint hangisi", "bana 10-15 trace göster", "ilk 10-20 servis"} {
		for _, p := range []ChatContext{{}, prev} {
			if r := r7Resolve(q, p, now, p.RangeS > 0); r.WindowSet {
				t.Errorf("%q pencere oldu: %s", q, r4Win(r.Next, now))
			}
		}
	}
	if r := r7Resolve("dün 10-11 servis nasıldı", ChatContext{}, now, false); r4Win(r.Next, now) != "01-01 10:00→01-01 11:00" {
		t.Errorf("saat çifti kayboldu: %s", r4Win(r.Next, now))
	}
}

func TestResolvedWordWindows(t *testing.T) {
	now := r4At("2027-01-02 04:53") // cumartesi
	pinned := ChatContext{RangeS: 3600, RangeExplicit: true, WinToMs: r4At("2027-01-01 11:00").UnixMilli()}
	for _, c := range []struct{ q, want, base string }{
		{"son bir buçuk saatte hata var mı", "01-02 03:23→01-02 04:53", ""},
		{"son 1.5 saat nasıl", "01-02 03:23→01-02 04:53", ""},
		{"pazartesi sabahı nasıldı", "12-28 06:00→12-28 12:00", ""},
		{"cuma akşamı ne oldu", "01-01 18:00→01-02 00:00", ""},
		{"cumartesi sabahı hata var mıydı", "12-26 06:00→12-26 12:00", ""}, // bugünkü sabah henüz gelmedi
		{"dün sabah nasıldı", "01-01 06:00→01-01 12:00", ""},
		{"dün 9 buçuk 10 buçuk arası", "01-01 09:30→01-01 10:30", ""},
		{"deploydan sonra hata artan servis var mı dün", "01-01 00:00→01-02 00:00", "deploy"},
		{"deploydan sonra dün hata arttı mı", "01-01 00:00→01-02 00:00", "deploy"},
	} {
		for _, p := range []ChatContext{{}, pinned} {
			r := r7Resolve(c.q, p, now, p.RangeS > 0)
			if got := r4Win(r.Next, now); !r.WindowSet || got != c.want || r.CompareBaseline != c.base {
				t.Errorf("%q → %s taban=%q (set=%v), beklenen %s %q", c.q, got, r.CompareBaseline, r.WindowSet, c.want, c.base)
			}
		}
	}
	if r := r7Resolve("deploy öncesine göre nasıl", pinned, now, true); r.WindowSet || r.CompareBaseline != "deploy" {
		t.Errorf("günsüz deploy kıyası pencere kurdu: %+v", r.Next)
	}
}

func TestSpacedServiceNames(t *testing.T) {
	now := r4At("2027-01-02 04:53")
	prev := ChatContext{Service: "mobile-bff"}
	for q, want := range map[string]string{
		"card servis iste": "card-service", "underwriting service nasıl": "underwriting-service", "loan servisi neden yavaş": "loan-service",
		"fraud scoring v2 nasıl": "fraud-scoring-v2", "düne göre nasıl peki": "mobile-bff", "card servisleri nasıl": "mobile-bff",
	} {
		r := r7Resolve(q, prev, now, true)
		if r.Next.Service != want {
			t.Errorf("%q → %q, beklenen %q", q, r.Next.Service, want)
		}
	}
}

// Çözücü adı tanımasa da modelin okuduğu, soruda anılan servis konu olur.
func TestToolServiceMovesTopic(t *testing.T) {
	note := func(q, svc string) string {
		stt := &chatStateTurn{st: &chatContextState{ctx: ChatContext{Service: "mobile-bff", Operation: "GET /x"}}, svcNames: r7Services, question: q}
		stt.noteTool("service_health", []byte(`{"service":"`+svc+`"}`), `{}`, false)
		return stt.st.ctx.Service
	}
	if got := note("card srv iste", "card-service"); got != "card-service" {
		t.Errorf("konu taşınmadı: %s", got)
	}
	if got := note("neden reddediyor", "card-service"); got != "mobile-bff" {
		t.Errorf("soruda anılmayan servis konu oldu: %s", got)
	}
}

// İki konuşma aynı kullanıcıda: köprü karışmaz; aynı cümleyle başlasalar bile
// istemcinin elindeki durum geçer.
func TestBridgePerConversation(t *testing.T) {
	s := &Server{cache: &ctxMemCache{m: map[string][]byte{}}}
	ctx := auth.ContextWithClaims(context.Background(), &auth.Claims{UserID: "u1"})
	turn := func(first, conv string, n int) *chatContextState {
		mark := conversationMark([]copilot.ChatMessage{{Role: "user", Text: first}})
		st := s.loadChatContextFor(ctx, conv, n == 1, mark)
		st.checkBridge(mark)
		return st
	}
	save := func(st *chatContextState, svc string, echo int64) {
		st.ctx.Service, st.ctx.EchoAt, st.dirty = svc, echo, true
		s.flushChatContext(ctx, st)
	}
	save(turn("loan nasıl", "", 1), "loan-service", 100)
	save(turn("card nasıl", "", 1), "card-service", 200) // başka sekme
	if a := turn("loan nasıl", "conv-a", 2); a.ctx.Service != "loan-service" {
		t.Fatalf("köprü başka konuşmayla ezildi: %+v", a.ctx)
	}
	// aynı ilk cümle: damga tutmuyorsa köprü bırakılır
	save(turn("neler oluyor", "", 1), "loan-service", 300)
	save(turn("neler oluyor", "", 1), "card-service", 400)
	a := turn("neler oluyor", "conv-b", 2)
	a.checkEcho(&chatStateWire{Service: "loan-service", UpdatedAt: 300})
	if a.ctx.Service != "" || a.bridged {
		t.Fatalf("başka konuşmanın durumu kaldı: %+v", a.ctx)
	}
	b := turn("neler oluyor", "conv-c", 2)
	b.checkEcho(&chatStateWire{Service: "card-service", UpdatedAt: 400})
	if b.ctx.Service != "card-service" {
		t.Fatalf("kendi köprüsü düştü: %+v", b.ctx)
	}
}

func TestOfferWindowSurvivesEcho(t *testing.T) {
	now := r4At("2027-01-02 04:53")
	prev := ChatContext{RangeS: 3600, RangeExplicit: true, WinToMs: r4At("2027-01-01 16:00").UnixMilli()}
	o := detectOfferIn("Bu saatte veri yok. Örneğin 18:00–19:00 arasına bakayım mı?", "card-service", now, prev, r4Loc)
	if o == nil || o.Kind != offerKindWindow || o.RangeS != 3600 || o.ToMs != r4At("2027-01-01 19:00").UnixMilli() {
		t.Fatalf("saatli öneri okunmadı: %+v", o)
	}
	o.At = now.UnixMilli()
	wire := chatStateWireOf(ChatContext{Service: "card-service", Offer: o}, now, r4Loc)
	echo, ok := validateStateEcho(wire, r7Services, nil, now)
	if !ok || echo.Offer == nil {
		t.Fatalf("öneri yankıda düştü: %+v", echo)
	}
	r := r7Resolve("evet", mergeStateEcho(ChatContext{}, echo), now, true)
	if r.Offer == nil || r4Win(r.Next, now) != "01-01 18:00→01-01 19:00" || r.Next.WinLabel != "01/01 cuma 18:00–19:00" {
		t.Fatalf("kabul edilen pencere: %s %q", r4Win(r.Next, now), r.Next.WinLabel)
	}
}

func TestNowAsked(t *testing.T) {
	for q, want := range map[string]bool{"kafkada birikme var mı şu an": true, "şimdi ne yapayım": false, "son 6 saatte şu an ne var": false, "kafka nasıl": false} {
		if nowAsked(q) != want {
			t.Errorf("%q", q)
		}
	}
}

// "teşekkürler" devralınan servis ve pencereyle sağlık taraması koşturuyordu.
func TestSmallTalkReadsNothing(t *testing.T) {
	in := func(q string) subjectPrefetchIn {
		return subjectPrefetchIn{Question: q, Service: "mobile-bff", RangeS: 3600, WindowStated: true, Offered: func(string) bool { return true }}
	}
	for _, q := range []string{"teşekkürler", "tskler", "tamam sağ ol"} {
		if tool, _, ok := subjectPrefetchPlan(in(q)); ok {
			t.Errorf("%q → %s", q, tool)
		}
		if tool, _, ok := unreadFallbackCall(in(q), ChatContext{}); ok {
			t.Errorf("%q yedek okuma → %s", q, tool)
		}
	}
	if _, _, ok := subjectPrefetchPlan(in("durumu nasıl")); !ok {
		t.Error("sağlık sorusu okunmadı")
	}
}

// Konu aynıysa cevabın başına servis adı eklenmez.
func TestKnownSubjectNeedsNoPrefix(t *testing.T) {
	var a answerSubject
	a.note([]byte(`{"service":"card-service"}`))
	msgs := []copilot.ChatMessage{{Role: "user", Text: "kart tarafı nasıl"}, {Role: "assistant", Text: "card-service'te hata payı %6."}, {Role: "user", Text: "restart olmuş mu"}}
	if !a.known("", msgs) {
		t.Error("önceki cevabın andığı servis bilinmiyor sayıldı")
	}
	if a.known("", msgs[:1]) {
		t.Error("hiç anılmayan servis biliniyor sayıldı")
	}
}

func TestPartialWindowNote(t *testing.T) {
	first := time.Date(2027, 1, 1, 19, 31, 0, 0, time.UTC)
	if got := partialWindowNoteTR(1, 2*3600, 8*3600, first, r4Loc); !strings.Contains(got, "yalnız 2 saat") || !strings.Contains(got, "22:31") {
		t.Fatal(got)
	}
	if got := partialWindowNoteTR(1, 3600, 3600, first, r4Loc); got != "" {
		t.Fatal(got)
	}
}

func TestServiceSortAsk(t *testing.T) {
	for q, want := range map[string]string{"en yavaş servis hangisi şu an": "p99_ms", "en çok hata veren servis": "error_rate", "servisleri listele": ""} {
		if got := serviceSortAsk(q); got != want {
			t.Errorf("%q → %q", q, got)
		}
	}
}

func TestWindowLabelFollowsAtISO(t *testing.T) {
	now := time.Date(2027, 1, 2, 1, 53, 0, 0, time.UTC)
	got := toolWindowLocalLabel(`{"at_iso":"2027-01-01T14:51:00Z","window_s":3600}`, func(s int) (time.Time, time.Time) {
		return now.Add(-time.Duration(s) * time.Second), now
	}, now, r4Loc)
	if !strings.Contains(got, "17:51") || !strings.Contains(got, "18:51") {
		t.Fatal(got)
	}
}
