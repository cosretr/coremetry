package api

import (
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// Prod dışa aktarımı 2026-12-17: onlarca ms'lik olağan istekler, sürenin çoğu
// tek adımda geçtiği için Yavaşlık etiketi alıyordu.
func TestTraceUsualPace(t *testing.T) {
	for _, c := range []struct {
		name   string
		rootMs float64
		r      chstore.OpPrevalence
		want   bool
	}{
		{"p95 altında", 84, chstore.OpPrevalence{Calls: 1840, P95Ms: 120}, true},
		{"p95 üstünde", 140, chstore.OpPrevalence{Calls: 1840, P95Ms: 120}, false},
		{"hep yavaş işlem", 2300, chstore.OpPrevalence{Calls: 1840, P95Ms: 3000}, false},
		{"az çağrı", 84, chstore.OpPrevalence{Calls: 5, P95Ms: 120}, false},
		{"p95 yok", 84, chstore.OpPrevalence{Calls: 1840}, false},
		{"süre yok", 0, chstore.OpPrevalence{Calls: 1840, P95Ms: 120}, false},
	} {
		if got := traceUsualPace(c.rootMs, c.r); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
	to := time.Now()
	k := tracePrevalenceKey{Kind: tracePrevOp, Service: "orders-api", Op: "GET /orders/{id}"}
	p := tracePrevalenceView(k, chstore.OpPrevalence{Calls: 1840, P95Ms: 120}, to.Add(-time.Hour), to, 84, true)
	if line := tracePrevalenceLine(p); !strings.HasSuffix(line, "; "+traceUsualPaceTR+".") || !traceUsualLineRe.MatchString("Trace x\n"+line) {
		t.Errorf("kanıt satırı: %q", line)
	}
	p.Usual = false // trace'te hatalı span var
	if strings.Contains(tracePrevalenceLine(p), traceUsualPaceTR) {
		t.Error("hatalı trace'te olağan süre yazılmamalı")
	}
	k.Kind = tracePrevError
	if tracePrevalenceView(k, chstore.OpPrevalence{Calls: 1840, Errors: 3, P95Ms: 120}, to.Add(-time.Hour), to, 84, true).Usual {
		t.Error("hata türünde olağan süre hesaplanmaz")
	}
}

func TestFixTraceSlowLabel(t *testing.T) {
	ev := "Trace x with 2 spans\n\nYAYGINLIK (sunucu hesapladı, son 1 saat; VERİDİR): orders-api · GET /orders — 1840 çağrı, p95 120 ms; " + traceUsualPaceTR + "."
	const body = "\nKARAR: Yavaşlık yok, istek 84 ms sürdü.\nSonraki adım: yok."
	for _, c := range []struct{ name, ev, in, want string }{
		{"etiket düzelir", ev, "Yavaşlık" + body, "Başarılı" + body},
		{"süslü etiket", ev, "**TÜR: Yavaşlık**" + body, "Başarılı" + body},
		{"bekleme satırı önde", ev, "dış bağımlılık bekleme: db 61 ms\n\nYavaşlık" + body, "dış bağımlılık bekleme: db 61 ms\n\nBaşarılı" + body},
		{"başka etiket", ev, "Yetki hatası" + body, "Yetki hatası" + body},
		{"olgu yok", strings.Replace(ev, traceUsualPaceTR, "x", 1), "Yavaşlık" + body, "Yavaşlık" + body},
		{"olgu yalnız logda", "LOGLAR\n- 10:00 INFO a | | " + traceUsualPaceTR, "Yavaşlık" + body, "Yavaşlık" + body},
	} {
		if got := fixTraceSlowLabel(c.ev, c.in); got != c.want {
			t.Errorf("%s:\n%q\nbeklenen %q", c.name, got, c.want)
		}
	}
}
