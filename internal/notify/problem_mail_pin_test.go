package notify

// problem_mail_pin_test.go — Problem e-postası yeni düzene geçerken (2027-01-01)
// DEĞİŞMEMESİ gereken yüzeylerin çivisi (operatör kararı): exception grubu,
// P1 anonsu, Oracle özeti, incident, bakım özeti, `legacy` şablonu, sohbet
// kanalları ve webhook bayt bayt aynı kalır. Özetler değişiklikten ÖNCEKİ
// koddan alındı; biri kırmızıysa o metin değişmiştir.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

var pinNow = time.Date(2027, 1, 1, 9, 27, 0, 0, time.UTC)

// pinView — SendProblemAlert'in kurduğu görünüm, sabit saatle.
func pinView(p chstore.Problem, life string) *alertView {
	std := chstore.StandardizeProblem(p, chstore.StdFacts{Now: pinNow})
	return &alertView{Life: life, Std: std, Now: pinNow,
		Thread: chstore.NotifyThread{Signature: "p:" + p.RuleID + "|" + p.Service, Topic: std.Headline, OpenedAt: p.StartedAt}}
}

func pinGroup(fp, typ string) chstore.ExceptionGroup {
	return chstore.ExceptionGroup{Fingerprint: fp, Type: typ, Service: "svc-a", Message: "bağlantı <reddedildi>", Occurrences: 42,
		FirstSeen: pinNow.Add(-time.Hour).UnixNano(), LastSeen: pinNow.UnixNano(), State: chstore.ExStateNew}
}

// pinKept — e-postası eski düzende kalan konular.
func pinKept() map[string]chstore.Problem {
	maint := maintSummaryProblem("Bakım sonrası özet", "Bu Problem'ler gecikti.", []listRow{{Text: "P1 svc-a: hata", Href: "https://apm.example.test/p"}},
		[]maintItem{{p: pinProblem()}}, pinNow)
	cands := []oracleP1Cand{{g: pinGroup("ora:s:1", "ERR-1"), ref: OracleGroupRef{SourceID: "s", SourceName: "src-crm", LastHour: 9}}}
	return map[string]chstore.Problem{
		"exception grubu": exceptionGroupProblem(pinGroup("fp1", "TimeoutError"), chstore.ExStateNew, "P1", "yeni"),
		"http grubu":      exceptionGroupProblem(pinGroup("fp2", "503"), chstore.ExStateRegressed, "P2", "geri döndü"),
		"oracle grubu":    exceptionGroupProblem(pinGroup("ora:s:1", "ERR-1"), chstore.ExStateNew, "P1", "yeni"),
		"oracle özeti":    oracleSourceRollupProblem(oracleRollup{ref: cands[0].ref, items: cands}, "Teknik hata"),
		"p1 anonsu":       exceptionAsProblem(pinGroup("fp3", "TimeoutError")),
		"incident": incidentAsProblem(chstore.Incident{ID: "inc1", Title: "Ödeme hatası", Service: "svc-a", Severity: "critical", Status: "open",
			StartedAt: pinNow.Add(-time.Hour).UnixNano()}, chstore.IncidentEvent{Kind: "created", Actor: "nobetci"}),
		"bakım özeti":           maint,
		"exception fırtınası":   pinExc("exception-storm", "exception_storm", 9, 3, "9 serviste yeni hata"),
		"paylaşılan bağımlılık": pinExc("exception:shared-dependency:db", "exception.shared", 5, 3, "5 servis aynı bağımlılıkta hata alıyor"),
		"ölümcül hata":          pinExc("exception:fatal-infrastructure", "exception.fatal_infrastructure", 4, 1, "OutOfMemoryError"),
	}
}

func pinExc(rule, metric string, v, th float64, desc string) chstore.Problem {
	return chstore.Problem{ID: "x1", RuleID: rule, RuleName: "Exception", Service: "svc-a", Status: "open", Severity: "critical", Priority: "P1",
		Metric: metric, Value: v, Threshold: th, StartedAt: pinNow.Add(-6 * time.Minute).UnixNano(), Description: desc}
}

func pinProblem() chstore.Problem {
	return chstore.Problem{ID: "p1", RuleID: "anomaly:svc-a:error_rate", RuleName: "Hata oranı", Service: "svc-a", Status: "open",
		Severity: "critical", Priority: "P1", PriorityReason: "critical + 51x threshold", Metric: "error_rate", Value: 15.4, Threshold: 0.3,
		StartedAt: pinNow.Add(-6 * time.Minute).UnixNano(), Description: "error_rate yükseldi",
		RunbookURL: "https://wiki.example.test/r", OncallURL: "https://oncall.example.test"}
}

func pinHash(parts ...string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(parts, "\x00"))))[:16]
}

func pinNotifier() *Notifier {
	n := New(nil)
	n.SetPublicURL("https://apm.example.test")
	return n
}

func checkPin(t *testing.T, name, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s: metin değişti (özet %q, istenen %q)", name, got, want)
	}
}

func TestKeptMailBytesPinned(t *testing.T) {
	want := map[string]string{
		"bakım özeti":           "efd2e3eda34bd575",
		"exception fırtınası":   "54ee35bc6c8c7e32",
		"paylaşılan bağımlılık": "9fb479a886928edd",
		"ölümcül hata":          "2633a1c494ac64cb",
		"exception grubu":       "47e63b616019282b",
		"http grubu":            "b2b56a305502016e",
		"incident":              "6d9a1281e96a3c9b",
		"konu":                  "401873cc86591941",
		"legacy":                "e8a717b1595a4df5",
		"oracle grubu":          "7b58f932b0226867",
		"oracle özeti":          "9d147374bb77dd3f",
		"p1 anonsu":             "39816279832a8484",
	}
	n := pinNotifier()
	rc := &chstore.RootCauseHypothesis{TopSuspect: "svc-b", Confidence: 0.8, ExemplarTraceID: "abc"}
	for name, p := range pinKept() {
		v := pinView(p, LifeOpened)
		ctx := withAlertView(context.Background(), v)
		text, htm := n.mailBodies(ctx, "kanal", p, rc, mailExtras{TopOp: "x", TraceID: "y"}, "https://apm.example.test/s", "https://q.example.test")
		checkPin(t, name, pinHash(text, htm, trEmailSubject(v), strings.Join(trThreadHeaders(v, p), "\n")), want[name])
	}
	p := pinProblem()
	text, htm := n.mailBodies(context.Background(), "kanal", p, rc, mailExtras{TopOp: "x"}, "https://apm.example.test/s", "")
	checkPin(t, "legacy", pinHash(text, htm), want["legacy"])
	// Konu ve konuşma başlıkları Problem mailinde de aynı.
	v := pinView(p, LifeResolved)
	checkPin(t, "konu", pinHash(trEmailSubject(v), strings.Join(trThreadHeaders(v, p), "\n")), want["konu"])
}

// Sohbet kanallarına giden gövde, hem Problem hem öteki konular için aynı.
func TestChatBodiesPinned(t *testing.T) {
	want := map[string]string{
		"mattermost/bakım özeti":           "60477b0d54a2da68",
		"slack/ölümcül hata":               "b03947899ef7d75b",
		"slack/exception fırtınası":        "13b0a8a6430d0460",
		"slack/paylaşılan bağımlılık":      "36f812e1614590af",
		"mattermost/exception fırtınası":   "13b0a8a6430d0460",
		"mattermost/paylaşılan bağımlılık": "36f812e1614590af",
		"mattermost/ölümcül hata":          "b03947899ef7d75b",
		"teams/exception fırtınası":        "e58366ca9810da03",
		"teams/paylaşılan bağımlılık":      "564e4418c394abb2",
		"teams/ölümcül hata":               "da90723a456beb5e",
		"zoomchat/exception fırtınası":     "7dc8813aeaafe421",
		"zoomchat/paylaşılan bağımlılık":   "5599ff537040cc8f",
		"zoomchat/ölümcül hata":            "39b4c191c4fc57c5",
		"mattermost/exception grubu":       "99a562f3132b86cf",
		"mattermost/http grubu":            "edf0c21b6a0558de",
		"mattermost/incident":              "e4859025a33d9750",
		"mattermost/oracle grubu":          "c47afce3d37965eb",
		"mattermost/oracle özeti":          "b06cf1b391d9da72",
		"mattermost/p1 anonsu":             "a57651a04cd46df1",
		"mattermost/problem":               "cf53679881bd5449",
		"slack/bakım özeti":                "60477b0d54a2da68",
		"slack/exception grubu":            "99a562f3132b86cf",
		"slack/http grubu":                 "edf0c21b6a0558de",
		"slack/incident":                   "e4859025a33d9750",
		"slack/oracle grubu":               "c47afce3d37965eb",
		"slack/oracle özeti":               "b06cf1b391d9da72",
		"slack/p1 anonsu":                  "a57651a04cd46df1",
		"slack/problem":                    "cf53679881bd5449",
		"teams/bakım özeti":                "17dba5c3b859c15f",
		"teams/exception grubu":            "0749b6f28442d607",
		"teams/http grubu":                 "3f12cba13863685f",
		"teams/incident":                   "5cd5e7578a8ffee2",
		"teams/oracle grubu":               "fd05ccc93f016f26",
		"teams/oracle özeti":               "0f3d97cecf96b37e",
		"teams/p1 anonsu":                  "b16faa73743d06c0",
		"teams/problem":                    "89a5a309017b8ee2",
		"whatsapp":                         "cbb6fe1c520523fc",
		"zoomchat/bakım özeti":             "dade453427fd8944",
		"zoomchat/exception grubu":         "44c62805f270a4b7",
		"zoomchat/http grubu":              "359b630a55959a99",
		"zoomchat/incident":                "d9b9dcf32573c87a",
		"zoomchat/oracle grubu":            "fcc6e2ef04898af1",
		"zoomchat/oracle özeti":            "d1c20897bfad0a25",
		"zoomchat/p1 anonsu":               "882e8368399d6481",
		"zoomchat/problem":                 "0c6a74f06b4f5a9d",
	}
	var mu sync.Mutex
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(r.URL.Path, "oauth") {
			_, _ = io.WriteString(w, `{"access_token":"x","expires_in":3600}`)
			return
		}
		mu.Lock()
		bodies = append(bodies, string(b))
		mu.Unlock()
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()
	cfg, _ := json.Marshal(map[string]any{"webhookUrl": srv.URL, "url": srv.URL, "accountId": "a", "clientId": "b", "clientSecret": "c",
		"toContact": "x@example.test", "apiBaseUrl": srv.URL, "oauthBaseUrl": srv.URL})
	n := pinNotifier()
	subjects := pinKept()
	subjects["problem"] = pinProblem()
	for _, typ := range []string{"slack", "mattermost", "teams", "zoomchat"} {
		for name, p := range subjects {
			bodies = nil
			c := chstore.NotificationChannel{ID: "c", Name: typ, Type: typ, Config: cfg}
			if err := n.dispatch(withAlertView(context.Background(), pinView(p, LifeOpened)), c, p); err != nil {
				t.Fatalf("%s/%s: %v", typ, name, err)
			}
			if err := n.dispatch(context.Background(), c, p); err != nil { // legacy
				t.Fatalf("%s/%s legacy: %v", typ, name, err)
			}
			checkPin(t, typ+"/"+name, pinHash(bodies...), want[typ+"/"+name])
		}
	}
	p := pinProblem()
	checkPin(t, "whatsapp", pinHash(n.buildWhatsAppTextTR(pinView(p, LifeOpened), p), buildWhatsAppText(p)), want["whatsapp"])

	// Webhook gövdesi makine sözleşmesi: Problem'in kendisi, görünümden bağımsız.
	bodies = nil
	if err := n.dispatch(withAlertView(context.Background(), pinView(p, LifeOpened)), chstore.NotificationChannel{Name: "w", Type: "webhook", Config: cfg}, p); err != nil {
		t.Fatal(err)
	}
	wantHook, _ := json.Marshal(map[string]any{"problem": p, "coremetryUrl": n.subjectURL(p), "ignoreUrl": ""})
	if bodies[0] != string(wantHook) {
		t.Errorf("webhook gövdesi değişti:\n%s\n%s", bodies[0], wantHook)
	}
}
