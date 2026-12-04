package notify

// question_link_test.go — v0.10.2540: "Sorularınız için Zoom kanalı" satırı.
// Her kanal için iki pin: ayar boş → gövde bayt bayt aynı; ayar dolu →
// satır tam şu. Kaçış (HTML özel karakterli URL), kapsam (yalnız Problem
// bildirimi; incident / exception P1 / webhook / özet / takip yok).

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// qURL — & ve ' HTML'de kaçışlanmalı; doğrulamadan geçer.
const qURL = "https://zoom.example.test/launch/chat?jid=ops&src='x'"

func qCtx(u string) context.Context {
	return context.WithValue(context.Background(), questionLinkKey{}, u)
}

func TestQuestionLineBuilders(t *testing.T) {
	for name, f := range map[string]func(string) string{
		"text": questionLineText, "slack": questionLineSlack, "md": questionLineMarkdown,
		"html": func(u string) string { return questionRowHTML(u, "F") },
	} {
		if f("") != "" {
			t.Errorf("%s: boş link boş satır vermeli", name)
		}
	}
	if got := questionLineText(qURL); got != "Sorularınız için Zoom kanalı: "+qURL {
		t.Errorf("düz: %q", got)
	}
	if got := questionLineSlack(qURL); got != "Sorularınız için <"+qURL+"|Zoom kanalı>" {
		t.Errorf("slack: %q", got)
	}
	if got := questionLineMarkdown("https://zoom.example.test/a_(b)"); got != "Sorularınız için [Zoom kanalı](https://zoom.example.test/a_%28b%29)" {
		t.Errorf("markdown: %q", got)
	}
	wantRow := `<tr><td style="F;padding:4px 0 0;font-size:11px;color:#9ca3af" align="center">Sorularınız için ` +
		`<a href="https://zoom.example.test/launch/chat?jid=ops&amp;src=&#39;x&#39;" style="F;color:#6b7280;text-decoration:underline">Zoom kanalı</a></td></tr>`
	if got := questionRowHTML(qURL, "F"); got != wantRow {
		t.Errorf("html:\n%s\n%s", got, wantRow)
	}
}

func TestQuestionURLOfAndScope(t *testing.T) {
	if questionURLOf(context.Background()) != "" {
		t.Error("ctx'te link yok → boş")
	}
	if questionURLOf(qCtx("javascript:alert(1)")) != "" {
		t.Error("geçersiz link ctx'te olsa da satır üretmemeli")
	}
	p := chstore.Problem{ID: "p1", Kind: chstore.NotifyKindAnomaly}
	// Ayar boş (varsayılan) → ctx değişmez.
	if questionURLOf(withQuestionLink(context.Background(), p)) != "" {
		t.Error("ayar boşken link yok")
	}
	pol := chstore.DefaultNotifyPolicy()
	pol.QuestionChannelURL = qURL
	chstore.SetNotifyPolicy(pol)
	defer chstore.SetNotifyPolicy(chstore.DefaultNotifyPolicy())
	if got := questionURLOf(withQuestionLink(context.Background(), p)); got != qURL {
		t.Errorf("problem bildirimi linki taşımalı: %q", got)
	}
	inc := incidentAsProblem(chstore.Incident{ID: "i1", Title: "t"}, chstore.IncidentEvent{Kind: "created"})
	if questionURLOf(withQuestionLink(context.Background(), inc)) != "" {
		t.Error("incident bildirimi kapsam dışı")
	}
}

// TestQuestionLineEmail — klasik + TR şablon, düz + HTML.
func TestQuestionLineEmail(t *testing.T) {
	n := &Notifier{}
	p := chstore.Problem{ID: "p1", RuleName: "r", Service: "svc", Severity: "critical", Status: "open", Description: "d"}
	footer := n.kindFooterText(chstore.ProblemNotifyKind(p))
	line := "Sorularınız için Zoom kanalı: " + qURL + "\n"
	row := questionRowHTML(qURL, `font-family:Segoe UI,Roboto,Helvetica,Arial,sans-serif`)

	// Klasik: boş → bayt bayt aynı.
	if n.buildEmailBodyQ(p, nil, "", "") != n.buildEmailBodyWith(p, nil, "") || n.buildEmailHTMLQ(p, nil, "", "") != n.buildEmailHTMLWith(p, nil, "") {
		t.Fatal("klasik: boş link gövdeyi değiştirmemeli")
	}
	plain := n.buildEmailBodyQ(p, nil, "", qURL)
	if !strings.Contains(plain, footer+line) || strings.Replace(plain, line, "", 1) != n.buildEmailBodyWith(p, nil, "") {
		t.Fatalf("klasik düz: satır tür altbilgisinin hemen altında, başka fark yok:\n%s", plain)
	}
	htm := n.buildEmailHTMLQ(p, nil, "", qURL)
	if !strings.Contains(htm, row+`</table>`) || strings.Replace(htm, row, "", 1) != n.buildEmailHTMLWith(p, nil, "") {
		t.Fatalf("klasik html: altbilgi tablosunun son satırı:\n%s", htm)
	}
	if strings.Contains(htm, "&src='x'") {
		t.Error("html: link kaçışlı olmalı")
	}

	// TR şablon.
	v, tp := trTestView()
	tfooter := n.kindFooterText(chstore.ProblemNotifyKind(tp))
	if n.buildEmailBodyTRQ(v, tp, nil, "", "") != n.buildEmailBodyTR(v, tp, nil, "") || n.buildEmailHTMLTRQ(v, tp, nil, "", "") != n.buildEmailHTMLTR(v, tp, nil, "") {
		t.Fatal("tr: boş link gövdeyi değiştirmemeli")
	}
	tplain := n.buildEmailBodyTRQ(v, tp, nil, "", qURL)
	if !strings.Contains(tplain, tfooter+line) || strings.Replace(tplain, line, "", 1) != n.buildEmailBodyTR(v, tp, nil, "") {
		t.Fatalf("tr düz:\n%s", tplain)
	}
	thtm := n.buildEmailHTMLTRQ(v, tp, nil, "", qURL)
	if !strings.Contains(thtm, row+`</table>`) || strings.Replace(thtm, row, "", 1) != n.buildEmailHTMLTR(v, tp, nil, "") {
		t.Fatalf("tr html:\n%s", thtm)
	}
}

// captureJSON — Slack / Teams webhook'u; gövdeleri kaydeder.
type captureJSON struct {
	mu   sync.Mutex
	body []map[string]any
}

func (c *captureJSON) server(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		c.mu.Lock()
		c.body = append(c.body, m)
		c.mu.Unlock()
	}))
	t.Cleanup(srv.Close)
	return srv
}

func webhookChannel(typ, url string) chstore.NotificationChannel {
	cfg, _ := json.Marshal(SlackChannelConfig{WebhookURL: url})
	return chstore.NotificationChannel{ID: typ + "-1", Type: typ, Name: typ, Config: cfg, Enabled: true}
}

func TestQuestionLineSlackTeams(t *testing.T) {
	n := New(nil)
	p := chstore.Problem{ID: "p1", RuleName: "r", Service: "svc", Severity: "critical", Status: "open", Description: "d"}
	v, tp := trTestView()
	for _, tc := range []struct {
		name string
		ctx  func(context.Context) context.Context
		p    chstore.Problem
	}{
		{"legacy", func(c context.Context) context.Context { return c }, p},
		{"tr", func(c context.Context) context.Context { return withAlertView(c, v) }, tp},
	} {
		cj := &captureJSON{}
		srv := cj.server(t)
		sl, tm := webhookChannel("slack", srv.URL), webhookChannel("teams", srv.URL)
		for _, ctx := range []context.Context{tc.ctx(context.Background()), tc.ctx(qCtx(qURL))} {
			if err := n.sendSlack(ctx, sl, tc.p); err != nil {
				t.Fatal(err)
			}
			if err := n.sendTeams(ctx, tm, tc.p); err != nil {
				t.Fatal(err)
			}
		}
		slackOff, teamsOff, slackOn, teamsOn := cj.body[0], cj.body[1], cj.body[2], cj.body[3]

		// Slack: ilk attachment'ın son alanı; onu çıkarınca boş hâliyle aynı.
		fields := slackOn["attachments"].([]any)[0].(map[string]any)["fields"].([]any)
		last := fields[len(fields)-1].(map[string]any)
		if last["value"] != "Sorularınız için <"+qURL+"|Zoom kanalı>" || last["title"] != "" {
			t.Errorf("%s slack satırı: %v", tc.name, last)
		}
		slackOn["attachments"].([]any)[0].(map[string]any)["fields"] = fields[:len(fields)-1]
		if !reflect.DeepEqual(slackOn, slackOff) {
			t.Errorf("%s slack: satır dışında fark var\n%v\n%v", tc.name, slackOn, slackOff)
		}
		// Teams: son bölüm; onu çıkarınca boş hâliyle aynı.
		secs := teamsOn["sections"].([]any)
		lastSec := secs[len(secs)-1].(map[string]any)
		if lastSec["text"] != "Sorularınız için [Zoom kanalı](https://zoom.example.test/launch/chat?jid=ops&src='x')" || len(lastSec) != 1 {
			t.Errorf("%s teams satırı: %v", tc.name, lastSec)
		}
		teamsOn["sections"] = secs[:len(secs)-1]
		if !reflect.DeepEqual(teamsOn, teamsOff) {
			t.Errorf("%s teams: satır dışında fark var", tc.name)
		}
	}
}

func TestQuestionLineZoom(t *testing.T) {
	fz := &fakeZoom{}
	srv := httptest.NewServer(fz.handler())
	defer srv.Close()
	n := New(nil)
	c := zoomChannel(t, srv.URL)
	v, tp := trTestView()
	tail := "\n\nSorularınız için Zoom kanalı: " + qURL
	for i, ctx := range []context.Context{context.Background(), withAlertView(context.Background(), v)} {
		on := context.WithValue(ctx, questionLinkKey{}, qURL)
		if err := n.sendZoomChat(ctx, c, tp); err != nil {
			t.Fatal(err)
		}
		if err := n.sendZoomChat(on, c, tp); err != nil {
			t.Fatal(err)
		}
		off, got := fz.body[2*i]["message"].(string), fz.body[2*i+1]["message"].(string)
		if got != off+tail {
			t.Errorf("zoom %d: satır mesajın sonunda olmalı:\n%q\n%q", i, off, got)
		}
	}
	// CoSRE bloğu (ayrı ek) satırın ARKASINDAN gelir — Zoom düzenlemesiyle aynı sıra.
	ctx := context.WithValue(qCtx(qURL), sreDigestKey{}, sufficientDigest())
	if err := n.sendZoomChat(ctx, c, tp); err != nil {
		t.Fatal(err)
	}
	msg := fz.body[len(fz.body)-1]["message"].(string)
	if i, j := strings.Index(msg, tail), strings.Index(msg, "CoSRE"); i < 0 || j < i {
		t.Errorf("sıra: satır sonra CoSRE bloğu:\n%s", msg)
	}
}

func TestQuestionLineWhatsApp(t *testing.T) {
	n := &Notifier{}
	v, p := trTestView()
	for _, base := range []string{buildWhatsAppText(p), n.buildWhatsAppTextTR(v, p)} {
		if withQuestionText(base, "") != base {
			t.Error("boş link metni değiştirmemeli")
		}
		if got := withQuestionText(base, qURL); got != base+"\n\nSorularınız için Zoom kanalı: "+qURL {
			t.Errorf("whatsapp: %q", got)
		}
	}
}

// TestQuestionLineWiring — kaynak pini: hangi yol satırı taşır, hangisi taşımaz.
func TestQuestionLineWiring(t *testing.T) {
	src := func(name string) string {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	body := func(s, sig string) string {
		i := strings.Index(s, sig)
		if i < 0 {
			t.Fatalf("%s yok", sig)
		}
		rest := s[i:]
		if j := strings.Index(rest, "\n}\n"); j >= 0 {
			return rest[:j]
		}
		return rest
	}
	nsrc := src("notify.go")
	if !strings.Contains(body(nsrc, "func (n *Notifier) SendProblemAlert("), "ctx = withQuestionLink(ctx, p)") {
		t.Error("SendProblemAlert linki ctx'e koymalı")
	}
	if !strings.Contains(body(nsrc, "func (n *Notifier) sendEmail("), "questionURLOf(ctx)") {
		t.Error("e-posta (kanal + ekip maili) satırı taşımalı")
	}
	wa := body(nsrc, "func (n *Notifier) sendWhatsApp(")
	if i, j := strings.Index(wa, "withQuestionText(bodyText"), strings.Index(wa, "n.withSREText(ctx, bodyText)"); i < 0 || j < i {
		t.Error("whatsapp: satır CoSRE bloğundan önce eklenmeli")
	}
	if strings.Contains(body(nsrc, "func (n *Notifier) sendWebhook("), "question") {
		t.Error("webhook (makine gövdesi) değişmez")
	}
	for _, f := range []string{"exception_notifier.go", "digest.go", "sre_followup.go", "incident_alert.go"} {
		if strings.Contains(src(f), "withQuestion") || strings.Contains(src(f), "questionURLOf") {
			t.Errorf("%s: kapsam dışı bildirim satırı taşımamalı", f)
		}
	}
}
