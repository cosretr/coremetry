package notify

// Operatör kararı 2026-12-31: bakım penceresi P1 hata ekip mailini de susturur.
// Önceden mail pencereye bakmıyordu.

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// mailRig — excRig + gerçek mail yolu: sahte SMTP sunucusu, tekrar kapısı gönderim kaydından.
type mailRig struct {
	*excRig
	mu    sync.Mutex
	mails []string
	port  int
}

func newMailRig(t *testing.T, types ...string) *mailRig {
	m := &mailRig{excRig: newExcRig(t, types...)}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	m.port = ln.Addr().(*net.TCPAddr).Port
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			m.serve(c)
		}
	}()
	m.e.mailIO = exceptionMailIO{
		list: func(_ context.Context, f chstore.ExceptionGroupFilter) ([]chstore.ExceptionGroup, error) {
			var out []chstore.ExceptionGroup
			for _, g := range m.groups {
				if g.State == f.State && g.Occurrences >= f.MinOccurrences {
					out = append(out, g)
				}
			}
			return out, nil
		},
		sent: func(_ context.Context, fp string) (bool, error) {
			return slices.ContainsFunc(m.log, func(l chstore.NotificationLog) bool {
				return l.OK && l.RelatedKind == "exception" && l.RelatedID == fp && l.ChannelName == teamRoutingChannelName
			}), nil
		},
		meta: func(context.Context, string) (*chstore.ServiceMetadata, error) {
			return &chstore.ServiceMetadata{OwnerTeam: "ekip"}, nil
		},
	}
	return m
}

func (m *mailRig) serve(c net.Conn) {
	defer func() { _ = c.Close() }()
	r := bufio.NewReader(c)
	say := func(s string) { _, _ = io.WriteString(c, s+"\r\n") }
	say("220 test")
	for {
		l, err := r.ReadString('\n')
		if err != nil {
			return
		}
		switch strings.ToUpper(strings.TrimSpace(l)) {
		case "QUIT":
			say("221 bye")
			return
		case "DATA":
			say("354 go")
			var b strings.Builder
			for {
				l, err = r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			m.mu.Lock()
			m.mails = append(m.mails, b.String())
			m.mu.Unlock()
		}
		say("250 ok")
	}
}

// p1 — mail eşiğini aşan grup.
func (m *mailRig) p1(fp, service string) chstore.ExceptionGroup {
	g := m.group(fp, chstore.ExStateNew, "P1")
	g.Occurrences, g.Service = 900, service
	m.groups[fp] = g
	return g
}

// mailTick — anons döngüsünün bir tiki; pencere listesi m.wins.
func (m *mailRig) mailTick(t *testing.T) {
	t.Helper()
	m.n.mwList, m.n.mwAt = m.wins, time.Now()
	m.n.smtp, m.n.smtpRead = SMTPSettings{Host: "127.0.0.1", Port: m.port, From: "coremetry@example.test"}, time.Now()
	m.e.run(context.Background(), chstore.TeamContacts{Enabled: true, Contacts: map[string]string{"ekip": "ekip@example.test"}})
}

func (m *mailRig) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.mails)
}

func (m *mailRig) wantMails(t *testing.T, want int, when string) {
	t.Helper()
	if got := m.count(); got != want {
		t.Fatalf("%s: %d mail, istenen %d", when, got, want)
	}
}

func TestExceptionMailMaintenance(t *testing.T) {
	m := newMailRig(t)
	m.maintenance()
	m.p1("aa11", "svc-a")
	m.mailTick(t)
	m.mailTick(t)
	m.wantMails(t, 0, "pencerede")
	if len(m.log) != 0 {
		t.Fatalf("pencerede gönderim kaydı yazıldı: %+v", m.log)
	}
	m.wins = nil
	m.mailTick(t)
	m.wantMails(t, 1, "pencere bitince")
	m.mailTick(t)
	m.wantMails(t, 1, "sonraki tik")
	// Metin olağan mailinki: gecikme cümlesi eklenmez.
	if strings.Contains(m.mails[0], "maintenance") || strings.Contains(m.log[0].BodyPreview, "bakım") {
		t.Fatalf("mail metni değişti: %s", m.mails[0])
	}
}

func TestExceptionMailMaintenanceConditionGone(t *testing.T) {
	gone := map[string]func(*chstore.ExceptionGroup){
		"durdu":         func(g *chstore.ExceptionGroup) { g.LastSeen -= int64(30 * time.Minute) },
		"P2'ye indi":    func(g *chstore.ExceptionGroup) { g.Priority = "P2" },
		"çözüldü":       func(g *chstore.ExceptionGroup) { g.State = "resolved" },
		"üstlenildi":    func(g *chstore.ExceptionGroup) { g.State = "acknowledged" },
		"yok sayıldı":   func(g *chstore.ExceptionGroup) { g.State = "ignored" },
		"koşul sürüyor": nil,
	}
	for name, change := range gone {
		t.Run(name, func(t *testing.T) {
			m := newMailRig(t)
			m.maintenance()
			g := m.p1("aa11", "svc-a")
			m.mailTick(t)
			want := 1
			if change != nil {
				change(&g)
				m.groups["aa11"] = g
				want = 0
			}
			m.wins = nil
			m.mailTick(t)
			m.wantMails(t, want, "pencere bitince")
		})
	}
}

func TestExceptionMailMaintenanceScope(t *testing.T) {
	win := func(service, severity string) chstore.MaintenanceWindow {
		now := time.Now()
		return chstore.MaintenanceWindow{ID: "w", Service: service, Severity: severity, StartAt: now.Add(-time.Hour).UnixNano(), EndAt: now.Add(time.Hour).UnixNano()}
	}
	for _, c := range []struct {
		name string
		win  chstore.MaintenanceWindow
		want int
	}{
		{"yalnız öteki servis bakımda", win("svc-b", "*"), 1},
		{"yıldızlı ad bu servisi kapsamıyor", win("svc-b*", "*"), 1},
		{"yıldızlı ad kapsıyor", win("svc-*", "*"), 0},
		{"kanal bildirimi gibi: critical pencere susturur", win("svc-a", "critical"), 0},
		{"warning penceresi P1'i susturmaz", win("svc-a", "warning"), 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newMailRig(t)
			m.wins = []chstore.MaintenanceWindow{c.win}
			m.p1("aa11", "svc-a")
			m.mailTick(t)
			m.wantMails(t, c.want, c.name)
		})
	}
}

// Yeni lider / yeniden başlayan süreç: pencerede devralan da susar, sonrasında bir kez gönderir.
func TestExceptionMailMaintenanceLeaderChange(t *testing.T) {
	m := newMailRig(t)
	m.maintenance()
	m.p1("aa11", "svc-a")
	m.mailTick(t)
	m.restart()
	m.mailTick(t)
	m.wantMails(t, 0, "pencerede yeni lider")
	m.wins = nil
	m.restart()
	m.mailTick(t)
	m.wantMails(t, 1, "pencere bitince yeni lider")
	m.restart()
	m.mailTick(t)
	m.wantMails(t, 1, "bir sonraki lider")
}

// Ekip maili ile kanalın geciken bildirimi birbirini "gitti" saymaz; iki sırada da ikisi de bir kez gider.
func TestExceptionMailAndHeldChannelNoticeBothGo(t *testing.T) {
	for _, mode := range []string{chstore.NotifyModeShadow, chstore.NotifyModeEnforce} {
		for _, mailFirst := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/mail önce=%v", mode, mailFirst), func(t *testing.T) {
				m := newMailRig(t, "slack")
				pol := chstore.DefaultNotifyPolicy()
				pol.Mode = mode
				chstore.SetNotifyPolicy(pol)
				m.maintenance()
				g := m.p1("aa11", "svc-a")
				m.hold(g, exceptionGroupID("aa11", chstore.ExStateNew))
				m.mailTick(t)
				if len(m.notices) != 1 || m.count() != 0 {
					t.Fatalf("pencerede kayıt %d, mail %d", len(m.notices), m.count())
				}
				m.wins = nil
				for range 2 {
					if mailFirst {
						m.mailTick(t)
					}
					m.tick(m.n, time.Second)
					m.mailTick(t)
				}
				m.wantMails(t, 1, "pencere bitince")
				if len(m.bodies) != 1 || len(m.notices) != 0 {
					t.Fatalf("kanal mesajı %d, kalan kayıt %d", len(m.bodies), len(m.notices))
				}
			})
		}
	}
}

// Pencere listesi okunamazsa huninin kuralı: son bilinen liste geçerli.
func TestExceptionMailMaintenanceUsesFunnelGate(t *testing.T) {
	body := funcBody(t, mustRead(t, "exception_maintenance.go"), "func (e *ExceptionNotifier) mailInMaintenance(")
	if !strings.Contains(body, "e.n.maintenanceSilenced(ctx, ") {
		t.Fatal("mail penceresi SendProblemAlert'in kapısından sorulmuyor")
	}
	m := newMailRig(t)
	m.p1("aa11", "svc-a")
	m.e.mailIO.sent = func(context.Context, string) (bool, error) { return false, errors.New("okunamadı") }
	m.mailTick(t)
	m.wantMails(t, 0, "gönderim geçmişi okunamadı")
}
