package notify

import (
	"context"
	"errors"
	"io"
	"mime/quotedprintable"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// Ekip maili kimlik başına değil AÇILIŞ başına gider. Önceki kapı aynı kimliğe 90
// gün içinde bir mail gittiyse bir daha göndermiyordu: bir hafta sonra yeniden
// bozulan servisin (kimliği sabit Problem) ekibi habersiz kalıyordu.

// teamWorld — notification_log'u ve saati taklit eden dünya; huni, kapı, döngü ve
// SMTP gerçek.
type teamWorld struct {
	t    *testing.T
	m    *mailRig
	n    *Notifier
	mu   sync.Mutex
	base time.Time
	now  time.Time
	log  []chstore.NotificationLog
	p    chstore.Problem
	sent []int // giden ekip mailleri, dakika

	readErr, markErr, smtpDown bool
}

func newTeamWorld(t *testing.T) *teamWorld {
	w := &teamWorld{t: t, m: newMailRig(t), base: time.Now().Add(-30 * 24 * time.Hour)}
	w.now = w.base
	w.p = chstore.Problem{ID: "ml-svc:svc-a", RuleID: "", RuleName: "Hata oranı", Service: "svc-a", Metric: "error_rate",
		Value: 12, Threshold: 1, Severity: "warning", RunbookURL: "https://runbook.example.test"}
	w.boot()
	return w
}

// boot — yeni süreç: bellek boş, notification_log aynı.
func (w *teamWorld) boot() {
	r := newMaintRig(w.t)
	n := r.attach(New(nil))
	n.logSink = func(_ context.Context, e chstore.NotificationLog) error {
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.markErr && e.Error == chstore.TeamMailHeld {
			return errors.New("ch")
		}
		e.SentAt = w.now.UnixNano()
		w.log = append(w.log, e)
		if e.ChannelName == teamRoutingChannelName && e.OK {
			w.sent = append(w.sent, int(w.now.Sub(w.base)/time.Minute))
		}
		return nil
	}
	n.route = routeSources{
		ignored: func(context.Context, string) (bool, error) { return false, nil },
		teams: func(context.Context, string) (*chstore.ServiceMetadata, error) {
			return &chstore.ServiceMetadata{OwnerTeam: "ekip"}, nil
		},
		contacts: func(context.Context) (chstore.TeamContacts, error) {
			return chstore.TeamContacts{Enabled: true, MinSeverity: "info", Contacts: map[string]string{"ekip": "ekip@example.test"}}, nil
		},
		channels: func(context.Context, string) ([]chstore.NotificationChannel, error) { return nil, nil },
		mails: func(_ context.Context, kinds []string, id string) (chstore.TeamMailFacts, error) {
			if w.readErr {
				return chstore.TeamMailFacts{}, errors.New("ch")
			}
			return w.facts(kinds, id), nil
		},
	}
	n.team = teamMailBook{
		now: func() time.Time { return w.now },
		pending: func(context.Context, time.Time) ([]chstore.TeamMailFacts, error) {
			return []chstore.TeamMailFacts{w.facts([]string{"problem"}, w.p.ID)}, nil
		},
		problems: func(context.Context, []string) ([]chstore.Problem, error) { return []chstore.Problem{w.p}, nil },
	}
	w.n = n
}

// facts — teamMailFactsSQL'in ikizi.
func (w *teamWorld) facts(kinds []string, id string) chstore.TeamMailFacts {
	w.mu.Lock()
	defer w.mu.Unlock()
	f := chstore.TeamMailFacts{ProblemID: id}
	for _, e := range w.log {
		if e.RelatedID != id || e.RelatedKind != "policy" && !slices.Contains(kinds, e.RelatedKind) || w.now.UnixNano()-e.SentAt > int64(90*24*time.Hour) {
			continue
		}
		switch {
		case e.ChannelName == teamRoutingChannelName && e.OK:
			f.SentAt = max(f.SentAt, e.SentAt)
		case e.ChannelName == teamRoutingChannelName:
			f.FailedAt = max(f.FailedAt, e.SentAt)
		case e.Error == chstore.TeamMailClosed:
			f.ClosedAt = max(f.ClosedAt, e.SentAt)
		case e.Error == chstore.TeamMailHeld:
			f.HeldAt = max(f.HeldAt, e.SentAt)
		case e.Error == chstore.TeamMailDropped:
			f.DroppedAt = max(f.DroppedAt, e.SentAt)
		}
	}
	return f
}

func (w *teamWorld) alert(ctx context.Context) {
	port := w.m.port
	if w.smtpDown {
		port = 1
	}
	w.n.mwAt, w.n.smtp, w.n.smtpRead = time.Now(), SMTPSettings{Host: "127.0.0.1", Port: port, From: "coremetry@example.test"}, time.Now()
	w.n.SendProblemAlert(ctx, w.p)
	w.n.shadow.wg.Wait()
}

// to — saati ilerletir; döngü her dakika koşar.
func (w *teamWorld) to(min int) {
	for target := w.base.Add(time.Duration(min) * time.Minute); w.now.Before(target); {
		step := time.Minute
		if target.Sub(w.now) > 3*time.Hour { // uzun boşluğu dakika dakika yürüme
			step = time.Hour
		}
		w.now = w.now.Add(step)
		w.loop()
	}
}

func (w *teamWorld) loop() {
	w.n.mwAt, w.n.smtpRead = time.Now(), time.Now()
	w.n.teamMailRound(context.Background())
}

func (w *teamWorld) do(what string) {
	switch what {
	case "aç":
		w.p.Status, w.p.ResolvedAt, w.p.StartedAt = "open", nil, w.now.UnixNano()
		w.alert(context.Background())
	case "geriye tarihli aç": // ML / terfi / ölümcül exception: StartedAt ilk mailden önce
		w.p.Status, w.p.ResolvedAt, w.p.StartedAt = "open", nil, w.base.Add(-time.Hour).UnixNano()
		w.alert(context.Background())
	case "tik":
		w.alert(context.Background())
	case "yüksel":
		w.p.Severity, w.p.AISummary = "critical", "özet"
		w.alert(WithRefire(context.Background()))
	case "kapan":
		chstore.MarkResolved(&w.p, w.now.UnixNano())
		_ = w.n.logSink(context.Background(), chstore.TeamMailMarker(w.p.ID, chstore.TeamMailClosed, ""))
	case "eski sürümde kapan": // kapanış işareti yok
		chstore.MarkResolved(&w.p, w.now.UnixNano())
	case "üstlen":
		w.p.Status = "acknowledged"
	case "yeniden başlat":
		w.boot()
	case "iki çağrı":
		w.p.Status, w.p.StartedAt = "open", w.now.UnixNano()
		w.n.mwAt, w.n.smtp, w.n.smtpRead = time.Now(), SMTPSettings{Host: "127.0.0.1", Port: w.m.port, From: "coremetry@example.test"}, time.Now()
		var wg sync.WaitGroup
		for range 2 {
			wg.Go(func() { w.n.SendProblemAlert(context.Background(), w.p) })
		}
		wg.Wait()
		w.n.shadow.wg.Wait()
	case "okuma bozuk":
		w.readErr = true
	case "işaret yazılamıyor":
		w.markErr = true
	case "smtp bozuk":
		w.smtpDown = true
		w.n.smtp.Port = 1
	case "smtp düzeldi":
		w.smtpDown = false
		w.n.smtp.Port = w.m.port
	default:
		w.t.Fatalf("bilinmeyen adım %q", what)
	}
}

func TestTeamMailPerOpening(t *testing.T) {
	type step struct {
		min  int
		what string
	}
	const hour, day = 60, 24 * 60
	for name, c := range map[string]struct {
		steps []step
		until int
		want  []int // mailin gittiği dakika
	}{
		"ilk açılış":              {[]step{{0, "aç"}}, 90, []int{0}},
		"sürerken tik":            {[]step{{0, "aç"}, {1, "tik"}, {2, "tik"}, {3 * hour, "tik"}}, 4 * hour, []int{0}},
		"yükseliş":                {[]step{{0, "aç"}, {5, "yüksel"}}, 90, []int{0}},
		"10 dk sonra, kısa sürer": {[]step{{0, "aç"}, {20, "kapan"}, {30, "aç"}, {45, "kapan"}}, 3 * hour, []int{0}},
		"10 dk sonra, sürer":      {[]step{{0, "aç"}, {20, "kapan"}, {30, "aç"}}, 3 * hour, []int{0, 50}},
		"tam 30 dk sonra":         {[]step{{0, "aç"}, {20, "kapan"}, {50, "aç"}}, 3 * hour, []int{0, 50}},
		"2 saat sonra":            {[]step{{0, "aç"}, {20, "kapan"}, {20 + 2*hour, "aç"}}, 4 * hour, []int{0, 140}},
		"1 hafta sonra":           {[]step{{0, "aç"}, {20, "kapan"}, {7 * day, "aç"}, {7*day + 5, "yüksel"}}, 7*day + 60, []int{0, 7 * day}},
		"1 hafta sonra, başlangıcı geriye tarihli": {[]step{{0, "aç"}, {20, "kapan"}, {7 * day, "geriye tarihli aç"}, {7*day + 1, "tik"}},
			7*day + 60, []int{0, 7 * day}},
		"üç ayrı arıza":                    {[]step{{0, "aç"}, {20, "kapan"}, {100, "aç"}, {120, "kapan"}, {200, "aç"}}, 300, []int{0, 100, 200}},
		"beklerken yükseliş":               {[]step{{0, "aç"}, {20, "kapan"}, {30, "aç"}, {35, "yüksel"}, {50, "tik"}}, 3 * hour, []int{0, 50}},
		"beklerken kapanıp yeniden açılır": {[]step{{0, "aç"}, {20, "kapan"}, {30, "aç"}, {35, "kapan"}, {40, "aç"}}, 3 * hour, []int{0, 65}},
		"beklerken üstlenilir":             {[]step{{0, "aç"}, {20, "kapan"}, {30, "aç"}, {35, "üstlen"}}, 3 * hour, []int{0}},
		"restart, sürerken":                {[]step{{0, "aç"}, {5, "yeniden başlat"}, {6, "tik"}, {7, "yüksel"}}, 90, []int{0}},
		"restart, beklerken":               {[]step{{0, "aç"}, {20, "kapan"}, {30, "aç"}, {40, "yeniden başlat"}, {41, "tik"}}, 3 * hour, []int{0, 50}},
		"restart, bekleyen gittikten sonra": {[]step{{0, "aç"}, {20, "kapan"}, {30, "aç"}, {60, "yeniden başlat"}, {61, "tik"}},
			3 * hour, []int{0, 50}},
		"güncelleme anında açık":               {[]step{{0, "aç"}, {10, "yeniden başlat"}, {11, "tik"}, {12, "yüksel"}}, 3 * hour, []int{0}},
		"güncellemeden önce kapalı":            {[]step{{0, "aç"}, {20, "eski sürümde kapan"}, {30, "aç"}, {31, "tik"}}, 3 * hour, []int{0, 30}},
		"iki eşzamanlı çağrı":                  {[]step{{0, "iki çağrı"}}, 90, []int{0}},
		"yeniden açılışta iki eşzamanlı çağrı": {[]step{{0, "aç"}, {20, "kapan"}, {100, "iki çağrı"}}, 3 * hour, []int{0, 100}},
		"okuma hatası":                         {[]step{{0, "aç"}, {5, "okuma bozuk"}, {6, "tik"}}, 90, []int{0, 6}},
		"bekletme yazılamıyor":                 {[]step{{0, "aç"}, {20, "kapan"}, {21, "işaret yazılamıyor"}, {30, "aç"}}, 90, []int{0, 30}},
		"bekleyenin SMTP'si bozuk":             {[]step{{0, "aç"}, {20, "kapan"}, {30, "aç"}, {40, "smtp bozuk"}, {55, "smtp düzeldi"}}, 3 * hour, []int{0, 60}},
	} {
		t.Run(name, func(t *testing.T) {
			w := newTeamWorld(t)
			for _, s := range c.steps {
				w.to(s.min)
				w.do(s.what)
			}
			w.to(c.until)
			if !slices.Equal(w.sent, c.want) {
				t.Errorf("mailler %v. dakikalarda, istenen %v", w.sent, c.want)
			}
			if got := w.m.count(); got != len(c.want) {
				t.Errorf("SMTP'ye giden mail %d, istenen %d", got, len(c.want))
			}
		})
	}
}

// Bekletme dolunca bakım penceresi açıksa mail düşmez, pencere bitince gider.
func TestHeldTeamMailWaitsForMaintenance(t *testing.T) {
	w := newTeamWorld(t)
	w.do("aç")
	w.to(20)
	w.do("kapan")
	w.to(30)
	w.do("aç")
	w.n.mwList = []chstore.MaintenanceWindow{{ID: "w", Service: "svc-a", StartAt: time.Now().Add(-time.Hour).UnixNano(), EndAt: time.Now().Add(time.Hour).UnixNano()}}
	w.to(80)
	if !slices.Equal(w.sent, []int{0}) {
		t.Fatalf("bakımda gitti: %v", w.sent)
	}
	w.n.mwList = nil
	w.to(90)
	if !slices.Equal(w.sent, []int{0, 81}) {
		t.Errorf("mailler %v", w.sent)
	}
}

// Yeniden açılışın maili "sürüyor" demez; konu ve konuşma başlığı ilk mailinkidir.
func TestReopenedTeamMailText(t *testing.T) {
	w := newTeamWorld(t)
	w.do("aç")
	w.to(20)
	w.do("kapan")
	w.to(200)
	w.do("aç")
	first, second := w.m.mails[0], w.m.mails[1]
	head := func(mail, name string) string {
		for _, l := range strings.Split(mail, "\r\n") {
			if v, ok := strings.CutPrefix(l, name+": "); ok {
				return v
			}
		}
		return ""
	}
	if a, b := head(first, "Subject"), head(second, "Subject"); a == "" || a != b {
		t.Errorf("konu değişti: %q → %q", a, b)
	}
	if root := head(first, "Message-ID"); root == "" || head(second, "References") != root || head(second, "Message-ID") == root {
		t.Errorf("konuşma bağı: kök %q, References %q", root, head(second, "References"))
	}
	_, raw, _ := strings.Cut(second, "\r\n\r\n")
	body, err := io.ReadAll(quotedprintable.NewReader(strings.NewReader(raw)))
	if err != nil || !strings.Contains(string(body), LifeReopened) || strings.Contains(string(body), LifeUpdate) {
		t.Errorf("metin yeniden başladığını söylemiyor (%v):\n%.1500s", err, body)
	}
}

// Incident'in problems satırı ve kapanış işareti yok: kimlik başına tek mail sürer.
func TestIncidentTeamMailStaysOncePerID(t *testing.T) {
	w := newTeamWorld(t)
	p := chstore.Problem{ID: "inc-1", RuleID: "incident:inc-1", Kind: chstore.NotifyKindIncident, StartedAt: w.now.Add(time.Hour).UnixNano()}
	if send, _ := w.n.teamMailGate(context.Background(), &routeReads{}, p); !send {
		t.Error("ilk mail gitmeli")
	}
	w.log = append(w.log, chstore.NotificationLog{ChannelName: teamRoutingChannelName, RelatedKind: "problem", RelatedID: "inc-1", OK: true, SentAt: w.now.UnixNano()})
	w.now = w.now.Add(48 * time.Hour)
	if send, _ := w.n.teamMailGate(context.Background(), &routeReads{}, p); send {
		t.Error("incident'e ikinci mail")
	}
}
