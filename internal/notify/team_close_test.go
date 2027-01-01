package notify

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// Ekibin ÇÖZÜLDÜ maili: açılış mailini almış ekip kapanışı da bir kez alır.
// Huni, ÇÖZÜLDÜ döngüsü, ekip maili döngüsü ve SMTP gerçek; notification_log ve
// saat teamWorld'ün.

// closeWorld — teamWorld + ÇÖZÜLDÜ döngüsü + bir Slack kanalı.
type closeWorld struct {
	*teamWorld
	mode     string
	chanOK   bool // kanal açılışı aldı mı (kanalın ÇÖZÜLDÜ kararı)
	contacts chstore.TeamContacts
	slack    atomic.Int32 // Slack'e giden ÇÖZÜLDÜ
	srv      *httptest.Server
}

func newCloseWorld(t *testing.T) *closeWorld {
	w := &closeWorld{teamWorld: newTeamWorld(t), mode: chstore.NotifyModeEnforce, chanOK: true,
		contacts: chstore.TeamContacts{Enabled: true, MinSeverity: "info", Contacts: map[string]string{"ekip": "ekip@example.test"}}}
	w.srv = httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if b, _ := io.ReadAll(r.Body); strings.Contains(string(b), LifeResolved) {
			w.slack.Add(1)
		}
	}))
	t.Cleanup(w.srv.Close)
	w.wire()
	return w
}

// wire — süreç başlangıcı (boot) sonrası kancalar.
func (w *closeWorld) wire() {
	cfg := []byte(`{"webhookUrl":"` + w.srv.URL + `"}`)
	w.n.route.contacts = func(context.Context) (chstore.TeamContacts, error) { return w.contacts, nil }
	w.n.route.channels = func(context.Context, string) ([]chstore.NotificationChannel, error) {
		return []chstore.NotificationChannel{{ID: "c", Name: "slack", Type: "slack", Config: cfg}}, nil
	}
	w.n.route.clusters = func(context.Context, time.Duration) (map[string][]string, error) { return nil, nil }
	w.n.res.cands = func(_ context.Context, from, to time.Time) ([]chstore.Problem, error) {
		if r := w.p.ResolvedAt; w.p.Status == "resolved" && r != nil && *r >= from.UnixNano() && *r < to.UnixNano() {
			return []chstore.Problem{w.p}, nil
		}
		return nil, nil
	}
	w.n.res.markers = func(_ context.Context, since time.Time) ([]chstore.OpenHoldMarker, error) {
		w.mu.Lock()
		defer w.mu.Unlock()
		var out []chstore.OpenHoldMarker
		for _, e := range w.log {
			if strings.HasPrefix(e.Error, "resolved_notify:") && e.SentAt >= since.UnixNano() {
				out = append(out, chstore.OpenHoldMarker{ProblemID: e.RelatedID, Code: e.Error, At: e.SentAt})
			}
		}
		return out, nil
	}
	w.n.res.sends = func(context.Context, []string, time.Time) (map[string]chstore.ResolvedSendFacts, error) {
		if !w.chanOK {
			return nil, nil
		}
		return map[string]chstore.ResolvedSendFacts{w.p.ID: {OK: 1, P2: 1}}, nil
	}
	w.n.res.others = func(context.Context, []string, time.Time) ([]chstore.Problem, error) { return nil, nil }
	w.n.res.sink = w.n.logSink
	w.n.res.team = func(context.Context, []string) (map[string][]chstore.TeamMailEvent, error) {
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.readErr {
			return nil, errors.New("ch")
		}
		out := map[string][]chstore.TeamMailEvent{}
		for _, e := range w.log {
			out[e.RelatedID] = append(out[e.RelatedID], chstore.TeamMailEvent{At: e.SentAt, Channel: e.ChannelName, OK: e.OK, Code: e.Error, Target: e.Target})
		}
		return out, nil
	}
}

func (w *closeWorld) tick() {
	pol := chstore.DefaultNotifyPolicy()
	pol.ResolvedNotify = w.mode
	w.n.mwAt, w.n.smtpRead = time.Now(), time.Now()
	chstore.SetNotifyPolicy(pol)
	w.n.resolvedNotifyTick(context.Background(), w.now)
}

func (w *closeWorld) to(min int) {
	for target := w.base.Add(time.Duration(min) * time.Minute); w.now.Before(target); {
		w.now = w.now.Add(time.Minute)
		w.loop()
		w.tick()
	}
}

func (w *closeWorld) do(what string) {
	switch what {
	case "yeniden başlat":
		w.boot()
		w.wire()
		if w.smtpDown {
			w.n.smtp.Port = 1
		} else {
			w.n.smtp = SMTPSettings{Host: "127.0.0.1", Port: w.m.port, From: "coremetry@example.test"}
		}
	case "tür kapalı":
		w.contacts.Kinds = []string{chstore.NotifyKindIncident}
	case "ekip maili kapalı":
		w.contacts.Enabled = false
	case "en düşük önem kritik":
		w.contacts.MinSeverity = "critical"
	case "adres değişti":
		w.contacts.Contacts = map[string]string{"ekip": "yeni@example.test"}
	case "shadow", "off", "enforce":
		w.mode = what
	case "kanal almadı":
		w.chanOK = false
	case "karar işareti yazılamıyor":
		w.n.res.sink = func(context.Context, chstore.NotificationLog) error { return errors.New("ch") }
	case "okuma düzeldi":
		w.readErr = false
	default:
		w.teamWorld.do(what)
	}
}

// closed — giden ekip ÇÖZÜLDÜ mailleri, dakika.
func (w *closeWorld) closed() []int {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []int
	for _, e := range w.log {
		if e.ChannelName == chstore.TeamMailResolvedChannel && e.OK {
			out = append(out, int(time.Duration(e.SentAt-w.base.UnixNano())/time.Minute))
		}
	}
	return out
}

func TestTeamCloseMail(t *testing.T) {
	type step struct {
		min  int
		what string
	}
	const week = 7 * 24 * 60
	for name, c := range map[string]struct {
		steps  []step
		until  int
		opened []int
		closed []int // karar anı kapanış + 15 dk, tarama [şimdi−45, şimdi−15)
		slack  int32
	}{
		"açılış + kapanış":               {[]step{{0, "aç"}, {20, "kapan"}}, 120, []int{0}, []int{36}, 1},
		"açılış gitmemiş":                {[]step{{0, "smtp bozuk"}, {0, "aç"}, {5, "smtp düzeldi"}, {20, "kapan"}}, 120, nil, nil, 1},
		"shadow":                         {[]step{{0, "shadow"}, {0, "aç"}, {20, "kapan"}}, 120, []int{0}, nil, 0},
		"off":                            {[]step{{0, "off"}, {0, "aç"}, {20, "kapan"}}, 120, []int{0}, nil, 0},
		"kanal elenmiş, ekip almış":      {[]step{{0, "kanal almadı"}, {0, "aç"}, {20, "kapan"}}, 120, []int{0}, []int{36}, 0},
		"10 dk sonra açılıp kapanır":     {[]step{{0, "aç"}, {20, "kapan"}, {30, "aç"}, {45, "kapan"}}, 180, []int{0}, []int{61}, 1},
		"kapanışı almış, bekleyen düşer": {[]step{{0, "aç"}, {20, "kapan"}, {40, "aç"}, {45, "kapan"}}, 180, []int{0}, []int{36}, 2},
		"bekleyen gitti, sonra kapanır":  {[]step{{0, "aç"}, {20, "kapan"}, {30, "aç"}, {100, "kapan"}}, 300, []int{0, 50}, []int{116}, 1},
		"bir hafta sonra yeni açılış": {[]step{{0, "aç"}, {20, "kapan"}, {week, "aç"}, {week + 20, "kapan"}},
			week + 120, []int{0, week}, []int{36, week + 36}, 2},
		"bir hafta sonra, başlangıcı geriye tarihli": {[]step{{0, "aç"}, {20, "kapan"}, {week, "geriye tarihli aç"}, {week + 20, "kapan"}},
			week + 120, []int{0, week}, []int{36, week + 36}, 2},
		"önceki kapanış gölgede, yeni açılış gitmemiş": {[]step{{0, "shadow"}, {0, "aç"}, {20, "kapan"}, {week, "enforce"}, {week, "ekip maili kapalı"},
			{week, "aç"}, {week + 20, "kapan"}}, week + 120, []int{0}, nil, 1},
		"restart, kapanış gitmeden":  {[]step{{0, "aç"}, {20, "kapan"}, {25, "yeniden başlat"}}, 120, []int{0}, []int{36}, 1},
		"restart, kapanış gittikten": {[]step{{0, "aç"}, {20, "kapan"}, {38, "yeniden başlat"}}, 120, []int{0}, []int{36}, 1},
		"tür kapalı":                 {[]step{{0, "aç"}, {20, "kapan"}, {21, "tür kapalı"}}, 120, []int{0}, nil, 1},
		"ekip maili kapalı":          {[]step{{0, "aç"}, {20, "kapan"}, {21, "ekip maili kapalı"}}, 120, []int{0}, nil, 1},
		"en düşük önem yükseldi":     {[]step{{0, "aç"}, {20, "kapan"}, {21, "en düşük önem kritik"}}, 120, []int{0}, []int{36}, 1},
		"adres değişti":              {[]step{{0, "aç"}, {20, "kapan"}, {21, "adres değişti"}}, 120, []int{0}, []int{36}, 1},
		// Kanal bir kez; ekibe 10 dk sonra yeniden.
		"smtp hatası":          {[]step{{0, "aç"}, {20, "kapan"}, {30, "smtp bozuk"}, {40, "smtp düzeldi"}}, 120, []int{0}, []int{46}, 1},
		"smtp hatası, restart": {[]step{{0, "aç"}, {20, "kapan"}, {30, "smtp bozuk"}, {40, "smtp düzeldi"}, {41, "yeniden başlat"}}, 120, []int{0}, []int{46}, 1},
		"smtp hatası, işaret yazılamıyor": {[]step{{0, "aç"}, {20, "kapan"}, {30, "smtp bozuk"}, {30, "karar işareti yazılamıyor"}, {40, "smtp düzeldi"}},
			120, []int{0}, []int{46}, 1},
		"smtp düzelmedi":   {[]step{{0, "aç"}, {20, "kapan"}, {30, "smtp bozuk"}}, 300, []int{0}, nil, 1},
		"geçmiş okunamadı": {[]step{{0, "aç"}, {20, "kapan"}, {30, "okuma bozuk"}, {40, "okuma düzeldi"}}, 120, []int{0}, []int{41}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			w := newCloseWorld(t)
			for _, s := range c.steps {
				w.to(s.min)
				w.do(s.what)
			}
			w.to(c.until)
			if !slices.Equal(w.sent, c.opened) || !slices.Equal(w.closed(), c.closed) || w.slack.Load() != c.slack {
				t.Errorf("açılış %v, ÇÖZÜLDÜ %v, kanal %d; istenen %v, %v, %d", w.sent, w.closed(), w.slack.Load(), c.opened, c.closed, c.slack)
			}
			if got := w.m.count(); got != len(c.opened)+len(c.closed) {
				t.Errorf("SMTP'ye giden mail %d", got)
			}
		})
	}
}

// Mail açılışın alıcılarına, açılışın konuşmasına ve mevcut metinle gider.
func TestTeamCloseMailJoinsOpeningConversation(t *testing.T) {
	w := newCloseWorld(t)
	w.do("aç")
	w.to(20)
	w.do("kapan")
	w.do("adres değişti")
	w.to(40)
	if len(w.m.mails) != 2 {
		t.Fatalf("%d mail", len(w.m.mails))
	}
	head := func(mail, name string) string {
		for _, l := range strings.Split(mail, "\r\n") {
			if v, ok := strings.CutPrefix(l, name+": "); ok {
				return v
			}
		}
		return ""
	}
	first, second := w.m.mails[0], w.m.mails[1]
	root := head(first, "Message-ID")
	if root == "" || head(second, "In-Reply-To") != root || head(second, "Subject") != head(first, "Subject") {
		t.Errorf("konuşma bağı: kök %q, In-Reply-To %q, konu %q", root, head(second, "In-Reply-To"), head(second, "Subject"))
	}
	if to := head(second, "To"); to != "ekip@example.test" {
		t.Errorf("alıcı %q, açılışın alıcısı değil", to)
	}
}

// Çökme (işaret yazılmadan) ve eşzamanlı iki tur ikinci maili göndermez.
func TestTeamCloseMailOnce(t *testing.T) {
	w := newCloseWorld(t)
	w.do("aç")
	w.to(20)
	w.do("kapan")
	w.tick() // politika ve saat; karar anı gelmedi
	w.now = w.base.Add(40 * time.Minute)
	w.n.res.sink = func(context.Context, chstore.NotificationLog) error { return errors.New("çöktü") }
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() { w.n.resolvedNotifyTick(context.Background(), w.now) })
	}
	wg.Wait()
	w.do("yeniden başlat")
	w.tick()
	if got := w.closed(); len(got) != 1 {
		t.Errorf("ekip ÇÖZÜLDÜ mailleri %v", got)
	}
}

// Döngü dışından gelen çözülme (incident) ve exception grubu ekibe gitmez.
func TestTeamCloseMailOnlyFromLoop(t *testing.T) {
	for name, rule := range map[string]string{"incident": "incident:x", "exception": chstore.ExceptionGroupRulePrefix + "fp"} {
		w := newCloseWorld(t)
		w.do("aç")
		w.p.RuleID = rule
		w.do("kapan")
		w.alert(context.Background())
		w.to(120)
		if got := w.closed(); len(got) != 0 {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// Adres başına giden mailde yeniden deneme yalnız alamayan adresedir.
func TestSplitDelivered(t *testing.T) {
	to := []string{"a@example.test", "b@example.test"}
	part := errors.Join(&rcptError{"b@example.test", errors.New("550")})
	for name, c := range map[string]struct {
		err         error
		got, failed []string
	}{
		"hepsi aldı":    {nil, to, nil},
		"biri alamadı":  {part, to[:1], to[1:]},
		"ortak mail":    {fmt.Errorf("bağlantı yok"), nil, to},
		"hiçbiri almaz": {errors.Join(&rcptError{to[0], io.EOF}, &rcptError{to[1], io.EOF}), nil, to},
	} {
		if got, failed := splitDelivered(to, c.err); !slices.Equal(got, c.got) || !slices.Equal(failed, c.failed) {
			t.Errorf("%s: aldı %v, alamadı %v", name, got, failed)
		}
	}
	if part.Error() != "b@example.test: 550" {
		t.Errorf("geçmişteki hata metni değişti: %q", part)
	}
}
