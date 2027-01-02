package api

// qwen_round4_test.go — soru turları 3 ve 4'ün (2027-01-02) bulguları. Hepsi
// SAF işlevler; cümleye değil kurala pin.

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

var r4Loc = time.FixedZone("UTC+3", 3*3600)

func r4At(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", s, r4Loc)
	if err != nil {
		panic(err)
	}
	return t
}

// r4Win — pencerenin "MM-DD HH:MM→MM-DD HH:MM" yazımı.
func r4Win(c ChatContext, now time.Time) string {
	to := now
	if c.WinToMs > 0 {
		to = time.UnixMilli(c.WinToMs)
	}
	from := to.Add(-time.Duration(c.RangeS) * time.Second)
	return from.In(r4Loc).Format("01-02 15:04") + "→" + to.In(r4Loc).Format("01-02 15:04")
}

func TestTurnClockWindows(t *testing.T) {
	// cumartesi, öğleden sonra
	now := r4At("2027-01-02 17:20")
	yday := ChatContext{Service: "checkout", RangeS: 3600, WinToMs: r4At("2027-01-01 11:00").UnixMilli(), RangeExplicit: true, UpdatedAt: now.UnixNano()}
	for _, c := range []struct {
		q    string
		prev *ChatContext
		want string
	}{
		{"15 16 arasında ne oldu", nil, "01-02 15:00→01-02 16:00"},
		{"saat 9dan 12ye kadar hata var mı", nil, "01-02 09:00→01-02 12:00"},
		{"15:30-16:10 arası nasıldı", nil, "01-02 15:30→01-02 16:10"},
		{"dün 15-16 arası nasıldı", nil, "01-01 15:00→01-01 16:00"},
		{"dün akşam 6 ile 8 arası", nil, "01-01 18:00→01-01 20:00"},
		{"dün öğleden sonra 2-4 arası", nil, "01-01 14:00→01-01 16:00"},
		{"dün gece 3 te ne oldu", nil, "01-02 02:30→01-02 03:30"},
		{"dün gece 11 ile 1 arası", nil, "01-01 23:00→01-02 01:00"},
		{"geçen cuma 10-11 arası", nil, "01-01 10:00→01-01 11:00"},
		{"2 gün önce 14-15 arası", nil, "12-31 14:00→12-31 15:00"},
		{"31 aralıkta 15-16 arası", nil, "12-31 15:00→12-31 16:00"},
		{"20 kasımda ne oldu", nil, "11-20 00:00→11-21 00:00"},
		{"2026 kasım 20 nasıldı", nil, "11-20 00:00→11-21 00:00"},
		{"18 19 arası", nil, "01-01 18:00→01-01 19:00"}, // henüz gelmedi, gün yazılmadı → dün
		{"saat 14'ten beri hata var mı", nil, "01-02 14:00→01-02 17:20"},
		{"sabahtan beri nasıl", nil, "01-02 06:00→01-02 17:20"},
		{"dünden beri yavaş mı", nil, "01-01 00:00→01-02 17:20"},
		{"son yarım saat nasıl", nil, "01-02 16:50→01-02 17:20"},
		{"3-4 saat önce ne oldu", nil, "01-02 13:20→01-02 14:20"},
		{"45 gün önce nasıldı", nil, "11-18 00:00→11-19 00:00"},
		// devam soruları: gün konuşulan pencereninki
		{"peki 12 13 arası?", &yday, "01-01 12:00→01-01 13:00"},
		{"12-13", &yday, "01-01 12:00→01-01 13:00"},
		{"şimdi nasıl", &yday, "01-02 16:20→01-02 17:20"},
		{"şu an düzelmiş mi", &yday, "01-02 16:20→01-02 17:20"},
		{"son bir saat", &yday, "01-02 16:20→01-02 17:20"},
	} {
		in := stateResolveIn{Question: c.q, Now: now, Loc: r4Loc, Services: []string{"checkout"}, ArgFill: true}
		if c.prev != nil {
			in.Prev, in.HasPrior = *c.prev, true
		}
		r := resolveChatState(in)
		if got := r4Win(r.Next, now); !r.WindowSet || got != c.want || r.CompareBaseline != "" {
			t.Errorf("%q → %s (set=%v kıyas=%q), beklenen %s", c.q, got, r.WindowSet, r.CompareBaseline, c.want)
		}
	}
}

func TestTurnClockNotAWindow(t *testing.T) {
	now := r4At("2027-01-02 17:20")
	for _, q := range []string{
		"p95 400 ile 500 ms arası mı", "3.17 ile 3.59 farkı ne", "pay-15 ile pay-16 servisleri", "5-10 tane trace göster",
		"şimdi ne yapayım", "2 3 deploy olmuş", "hata 500 mü 503 mü", "checkout nasıl", "ilk 10 servis",
		"son 1-2 saat", "http 404 ve 500 hataları", "v2.15 sürümü nasıl",
	} {
		in := stateResolveIn{Question: q, Now: now, Loc: r4Loc, ArgFill: true}
		c := resolveTurnClock(normalizeGuidedMsg(q), in.Prev, false, false, now, r4Loc)
		if c.Set || c.Future != "" {
			t.Errorf("%q saat sanıldı: %+v", q, c)
		}
	}
}

// Bugün yazılmış ama henüz gelmemiş saat dünün verisiyle cevaplanmaz.
func TestTurnClockFuture(t *testing.T) {
	now := r4At("2027-01-02 01:20")
	r := resolveChatState(stateResolveIn{Question: "bugün 15-16 arası nasıldı", Now: now, Loc: r4Loc, ArgFill: true})
	if r.FutureWindow == "" || r.WindowSet || r.FutureBack.ToMs != r4At("2027-01-01 16:00").UnixMilli() || r.FutureBack.RangeS != 3600 {
		t.Fatalf("gelecek pencere: %+v", r)
	}
	if got := pastQuestion("Bugün 15-16 arası nasıldı", r.FutureBack.ToMs, now, r4Loc); got != "dün 15-16 arası nasıldı" {
		t.Errorf("%q", got)
	}
	o := chatOffer{Kind: offerKindWindow, RangeS: 3600, ToMs: r.FutureBack.ToMs, Label: r.FutureBack.Label, At: now.UnixMilli()}
	acc := resolveChatState(stateResolveIn{Question: "evet", Prev: ChatContext{Offer: &o, UpdatedAt: now.UnixNano()}, HasPrior: true, Now: now, Loc: r4Loc, ArgFill: true})
	if got := r4Win(acc.Next, now); got != "01-01 15:00→01-01 16:00" {
		t.Errorf("kabul → %s", got)
	}
}

func TestTurnClockCompare(t *testing.T) {
	now := r4At("2027-01-02 17:20")
	hour := ChatContext{Service: "checkout", RangeS: 3600, WinToMs: r4At("2027-01-01 16:00").UnixMilli(), RangeExplicit: true, UpdatedAt: now.UnixNano()}
	for _, c := range []struct {
		q          string
		prev       *ChatContext
		base, want string
	}{
		{"15:00i 14:00le karşılaştır", nil, "shift_60m", "01-02 15:00→01-02 16:00"},
		{"saat 15 ile 14'ü karşılaştır", nil, "shift_60m", "01-02 15:00→01-02 16:00"},
		{"10-11 ile 11-12 arasını kıyasla", nil, "shift_60m", "01-02 11:00→01-02 12:00"},
		{"dün 15-16 ile bugün 15-16 karşılaştır", nil, "shift_1440m", "01-02 15:00→01-02 16:00"},
		{"dün 10:00 ı 11:00 le karşılaştır", nil, "shift_60m", "01-01 11:00→01-01 12:00"},
		{"dün de böyle miydi", nil, "yesterday", ""},
		{"dün de yavaş mıydı", &hour, "yesterday", ""},
		{"deploydan önce nasıldı", nil, "deploy", ""},
	} {
		in := stateResolveIn{Question: c.q, Now: now, Loc: r4Loc, Services: []string{"checkout"}, ArgFill: true}
		if c.prev != nil {
			in.Prev, in.HasPrior = *c.prev, true
		}
		r := resolveChatState(in)
		if r.CompareBaseline != c.base {
			t.Errorf("%q tabanı %q, beklenen %q", c.q, r.CompareBaseline, c.base)
		}
		if got := r4Win(r.Next, now); c.want != "" && got != c.want {
			t.Errorf("%q → %s, beklenen %s", c.q, got, c.want)
		}
		if c.want == "" && c.base != "deploy" && r.WindowSet {
			t.Errorf("%q pencereyi kaydırdı: %s", c.q, r4Win(r.Next, now))
		}
	}
}

// Yalnız zaman yazan devam sorusunun konusu konuşmanınkidir.
func TestWindowOnlyAsk(t *testing.T) {
	for q, want := range map[string]bool{"peki 16 17 arası?": true, "dün 10-11 nasıldı": true, "son 1 saat": true,
		"16 17 arası hangi hatalar": false, "nasılsın bugün neler yaptın": false} {
		if got := windowOnlyAsk(q); got != want {
			t.Errorf("%q → %v", q, got)
		}
	}
}

// Tavsiye cümlesi öneri çipi olmaz; öneri kendi cümlesinin servisinindir.
func TestOfferIsARealOffer(t *testing.T) {
	now := time.Unix(1, 0)
	if o := detectOfferExt("İstersen Traces sayfasından yavaş trace'lere bakabilirsin.", "checkout", now); o != nil {
		t.Errorf("tavsiye öneri sanıldı: %+v", o)
	}
	if o := detectOfferExt("checkout'un loglarına bakayım mı? Bu arada trace'ler normal.", "checkout", now); o == nil || o.Kind != "logs" {
		t.Errorf("öneri bulunamadı: %+v", o)
	}
}

func r4Plan(in subjectPrefetchIn) (string, string) {
	in.Offered = r3Offered
	tool, args, _ := subjectPrefetchPlan(in)
	return tool, string(args)
}

// Servis ve pencere belliyse o pencereyi sunucu okur.
func TestStatedWindowIsRead(t *testing.T) {
	base := subjectPrefetchIn{Service: "checkout", RangeS: 3600, WindowStated: true}
	for _, c := range []struct {
		q     string
		focus *chatFocus
		tool  string
	}{
		{"peki 16 17 arası?", nil, mcptools.LFServiceHealthName},
		{"dün bu saatlerde nasıldı 15-16", nil, mcptools.LFServiceHealthName},
		{"15 16 arası hangi hatalar vardı", nil, mcptools.LFTopErrorsName},
		{"peki 16 17 arası?", &chatFocus{Kind: focusQueue, Name: "orders.v1"}, mcptools.MessagingFlowName},
		{"15 16 arası deploy var mı", nil, ""},
		{"15 16 arası loglarına bak", nil, ""},
	} {
		in := base
		in.Question, in.Focus = c.q, c.focus
		if tool, args := r4Plan(in); tool != c.tool || tool != "" && !strings.Contains(args, `"range_s":3600`) {
			t.Errorf("%q → %q %s, beklenen %q", c.q, tool, args, c.tool)
		}
	}
	if tool, _ := r4Plan(subjectPrefetchIn{Question: "nasıl", Service: "checkout", RangeS: 3600}); tool != "" {
		t.Errorf("pencere yazılmadan okundu: %s", tool)
	}
}

// Modelin hiçbir yerde geçmeyen servis tahmini konuşmanın servisine çevrilir.
func TestInventedServiceIsReplaced(t *testing.T) {
	schema := map[string]any{"properties": map[string]any{"service": map[string]any{"type": "string"}}}
	sc := toolScreenScope{StateService: "checkout", ServiceNamed: func(s string) bool { return serviceTraced(s, "ödeme tarafı ledger'ı bekliyor") }}
	for in, want := range map[string]string{"fraud-engine": "checkout", "ledger-service": "ledger-service", "checkout": "checkout"} {
		out, _ := applyScreenContext("service_health", json.RawMessage(`{"service":"`+in+`"}`), schema, sc, time.Now())
		if !strings.Contains(string(out), `"`+want+`"`) {
			t.Errorf("%s → %s, beklenen %s", in, out, want)
		}
	}
	if serviceTraced("payment-service", "bu servis nasıl") {
		t.Error("\"servis\" sözcüğü iz sayıldı")
	}
}

func TestScreenPreambleSaysClock(t *testing.T) {
	to := r4At("2027-01-01 16:00")
	got := screenContextPreambleTR(ChatScreenContext{RangeS: 3600, AnchorTo: to, Anchored: true, Loc: r4Loc, Clock: true})
	if !strings.Contains(got, "01/01 cuma 15:00–16:00") || strings.Contains(got, "son 1 saat") {
		t.Errorf("önsöz: %s", got)
	}
}

func TestExplainFollowUpGoesToLoop(t *testing.T) {
	const ex = "KONU: Explain root cause — exception grubu ab12\nZaman aşımı ledger çağrısında, bağlantı havuzu dolu görünüyor ve istekler bekliyor."
	for q, want := range map[string]bool{"hala oluyor mu": true, "hangi alt çağrıdan geliyor": true, "ne zaman başladı": true,
		"kısalt": false, "bu ne demek": false, "teşekkürler": false, "hangi sorgu yavaş açıkla": true} {
		if got := explainLoopTurn(true, ex, "exception:ab12", q, false); got != want {
			t.Errorf("%q → %v", q, got)
		}
	}
	if explainLoopTurn(false, ex, "", "hala oluyor mu", false) || explainLoopTurn(true, ex, "", "hala oluyor mu", true) || explainLoopTurn(true, "", "", "nasıl", false) {
		t.Error("v1, trace takibi ya da açıklamasız tur döngüye alındı")
	}
	p := explainLoopPromptTR(ex, "exception:ab12", nil)
	if !strings.Contains(p, "fingerprint=ab12") || !strings.Contains(p, "bağlantı havuzu") {
		t.Errorf("istem: %s", p)
	}
	_, body, _ := strings.Cut(ex, "\n")
	if p := explainLoopPromptTR(ex, "exception:ab12", []copilot.ChatMessage{{Role: "assistant", Text: body}}); strings.Contains(p, "bağlantı havuzu") {
		t.Error("konuşmadaki açıklama ikinci kez yazıldı")
	}
	if tool, args := r4Plan(subjectPrefetchIn{Question: "hala oluyor mu", Explained: explainFocus("exception:ab12"), RangeS: 3600}); tool != "get_exception_samples" || !strings.Contains(args, "ab12") {
		t.Errorf("istisna okunmadı: %s %s", tool, args)
	}
}

// Köprü bağlamı yalnız aynı konuşmaya geçer.
func TestBridgeStaysInConversation(t *testing.T) {
	a := conversationMark([]copilot.ChatMessage{{Role: "user", Text: "checkout nasıl"}})
	b := conversationMark([]copilot.ChatMessage{{Role: "user", Text: "selam"}})
	st := &chatContextState{conv: "c1", bridged: true, ctx: ChatContext{Service: "checkout", Mark: a}}
	st.checkBridge(a)
	if st.ctx.Service != "checkout" {
		t.Error("aynı konuşmanın bağlamı düştü")
	}
	st = &chatContextState{conv: "c2", bridged: true, ctx: ChatContext{Service: "checkout", Mark: a}}
	if st.checkBridge(b); st.ctx.Service != "" || st.bridged {
		t.Errorf("başka konuşmanın bağlamı devralındı: %+v", st.ctx)
	}
}

func TestUnreadAnswerNamesSubject(t *testing.T) {
	if got := unreadAnswerTR(false, "checkout"); !strings.Contains(got, "checkout") || strings.Contains(got, "Servis adını") {
		t.Errorf("%q", got)
	}
	for _, q := range []string{"tşk", "tskler", "saol", "eyw"} {
		if answerClassHint(q, ChatContext{Service: "checkout"}, false) != classChat {
			t.Errorf("%q sohbet sayılmadı", q)
		}
	}
}

// 2 Ocak'ta "31/12" geçen yılın günüdür.
func TestVerifyYearOfLabel(t *testing.T) {
	now := r4At("2027-01-02 01:00")
	if verifyYearOf(12, 31, now) != 2026 || verifyYearOf(1, 2, now) != 2027 {
		t.Error("yılsız tarihin yılı yanlış")
	}
}
