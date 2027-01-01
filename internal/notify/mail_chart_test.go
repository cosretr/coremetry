package notify

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image/color"
	"image/png"
	"io"
	"math"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// Örnek seriler: lo sorundan önceki, hi sorun sırasındaki değer.

func chartStart(p chstore.Problem) (from, to time.Time, n int) {
	from, to, _ = mailChartWindow(p, pinNow)
	return from, to, int(to.Sub(from)/time.Minute) + 1
}

var nan = math.NaN()

func wave(i int) float64 { return 1 + 0.03*math.Sin(float64(i)*1.1) + 0.02*math.Sin(float64(i)*0.37) }

func inProblem(p chstore.Problem, t int64) bool {
	return t >= p.StartedAt/1e9 && (p.ResolvedAt == nil || t < *p.ResolvedAt/1e9)
}

func reqChart(p chstore.Problem, total, surge, loPct, hiPct float64) MailChart {
	from, _, n := chartStart(p)
	c := MailChart{T0: from.Unix(), Step: 60, Label: "istek", Unit: MailUnitCount}
	for i := range n {
		tot, pct := total*wave(i), loPct
		if inProblem(p, c.T0+int64(i)*60) {
			tot, pct = tot*surge, hiPct*wave(i+3)
		}
		bad := math.Round(tot * pct / 100)
		c.OK, c.Failed = append(c.OK, tot-bad), append(c.Failed, bad)
	}
	return c
}

func lineChart(p chstore.Problem, label, unit string, lo, hi, ref float64, refLabel string) MailChart {
	from, _, n := chartStart(p)
	c := MailChart{T0: from.Unix(), Step: 60, Label: label, Unit: unit, Ref: ref, RefLabel: refLabel}
	for i := range n {
		v := lo * wave(i)
		if inProblem(p, c.T0+int64(i)*60) {
			v = hi * wave(i)
		}
		c.Line = append(c.Line, v)
	}
	return c
}

// sendRig — iki alıcılı e-posta kanalından gerçek SMTP yoluyla gönderir
// (imzalayıcı var: alıcı başına ayrı mail); gidenlerin ham halini döner.
func sendRig(t *testing.T, m *mailRig, p chstore.Problem) []string {
	t.Helper()
	m.mu.Lock()
	m.mails = nil
	m.mu.Unlock()
	m.n.SetPublicURL("https://apm.example.test")
	m.n.SetActionSigner(func(_, _, who string, _ time.Duration) (string, error) { return "imza-" + who, nil })
	m.n.smtp, m.n.smtpRead = SMTPSettings{Host: "127.0.0.1", Port: m.port, From: "coremetry@example.test"}, time.Now()
	cfg, _ := json.Marshal(EmailChannelConfig{Recipients: []string{"a@example.test", "b@example.test"}})
	if err := m.n.sendEmail(withAlertView(context.Background(), pinView(p, LifeOpened)), chstore.NotificationChannel{Name: "ops", Type: "email", Config: cfg}, p); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.mails
}

func chartOf(t *testing.T, c MailChart, p chstore.Problem) *drawnChart {
	t.Helper()
	from, to, ok := mailChartWindow(p, pinNow)
	if !ok {
		t.Fatal("pencere yok")
	}
	return drawMailChart(c, p, nil, from, to, pinNow)
}

func TestMailChartPNG(t *testing.T) {
	p := problemMailCases()[0].p
	for name, c := range map[string]MailChart{
		"normal": reqChart(p, 2480, 1, 0.3, 15), "küçük oran": reqChart(p, 2480, 1, 0.1, 1), "sıçrama": reqChart(p, 900, 4, 0.3, 15),
		"hatasız": reqChart(p, 2480, 1, 0, 0), "süre": lineChart(p, "Yanıt süresi", MailUnitMs, 320, 1430, 320, "normal"),
		"büyük sayı": lineChart(p, "Bekleyen mesaj", MailUnitCount, 1e6, 4e9, 1e6, "normal"),
	} {
		d := chartOf(t, c, p)
		if d == nil {
			t.Errorf("%s: grafik yok", name)
			continue
		}
		img, err := png.Decode(bytes.NewReader(d.PNG))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if b := img.Bounds(); b.Dx() != mailChartW || b.Dy() != mailChartH || d.W*2 != b.Dx() {
			t.Errorf("%s: boyut %v", name, b)
		}
		if len(d.PNG) > 60<<10 {
			t.Errorf("%s: %d bayt, sınır 60 KB", name, len(d.PNG))
		}
		if r, g, b, a := img.At(mailChartW-3, 3).RGBA(); r&g&b&a != 0xffff {
			t.Errorf("%s: zemin beyaz değil (koyu temada okunmaz)", name)
		}
	}
	// Grafik olmayan haller: üçten az nokta, sorunun kendisi ölçülmemiş, boy uyuşmazlığı.
	hole := reqChart(p, 2480, 1, 0.3, 15)
	for i := range hole.OK {
		if inProblem(p, hole.T0+int64(i)*60) {
			hole.OK[i], hole.Failed[i] = nan, nan
		}
	}
	short := reqChart(p, 2480, 1, 0.3, 15)
	short.Failed = short.Failed[:3]
	for name, c := range map[string]MailChart{"boş": {}, "iki nokta": {T0: pinNow.Unix() - 120, Step: 60, Line: []float64{1, 2}}, "sorun ölçülmemiş": hole, "boy": short} {
		if d := chartOf(t, c, p); d != nil {
			t.Errorf("%s: grafik çizildi", name)
		}
	}
}

// Ölçülmeyen dakika sıfır değildir: orada hiçbir çizgi yoktur.
func TestMailChartGap(t *testing.T) {
	p := problemMailCases()[0].p
	c := reqChart(p, 2480, 1, 0.3, 15)
	for i := 10; i < 20; i++ {
		c.OK[i], c.Failed[i] = nan, nan
	}
	img, err := png.Decode(bytes.NewReader(chartOf(t, c, p).PNG))
	if err != nil {
		t.Fatal(err)
	}
	has := func(frac float64) (green, red bool) {
		x := 100 + int(frac*float64(mailChartW-106))
		for y := range mailChartH {
			px := color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
			green = green || px == hexColor(chartOK)
			red = red || px == hexColor(mailRed)
		}
		return green, red
	}
	if g, r := has(14.5 / 36); g || r {
		t.Error("boşluğun üstünden çizgi geçiyor")
	}
	if g, r := has(5.0 / 36); !g || !r {
		t.Errorf("ölçülen yerde çizgi yok: %v %v", g, r)
	}
}

func TestMailChartAxisAndBands(t *testing.T) {
	for _, c := range []struct {
		peak      float64
		whole     bool
		top, step float64
	}{{2550, true, 3000, 1000}, {26, true, 30, 10}, {2, true, 2, 1}, {0, true, 1, 1}, {1487, false, 1500, 500}, {0.4, false, 0.4, 0.2}, {92, false, 100, 50}} {
		if top, step := niceMax(c.peak, c.whole); math.Abs(top-c.top) > 1e-9 || math.Abs(step-c.step) > 1e-9 {
			t.Errorf("%v: %v/%v, istenen %v/%v", c.peak, top, step, c.top, c.step)
		}
	}
	p := problemMailCases()[0].p
	for name, c := range map[string]struct {
		c MailChart
		n int
	}{"büyük oran aynı eksende": {reqChart(p, 2480, 1, 0.3, 15), 1}, "küçük oran kendi ölçeğinde": {reqChart(p, 2480, 1, 0.1, 1), 2}, "hatasız": {reqChart(p, 2480, 1, 0, 0), 1}} {
		if got := len(c.c.chartBands(20, 340)); got != c.n {
			t.Errorf("%s: %d bant", name, got)
		}
	}
}

func TestMailChartWindow(t *testing.T) {
	at := func(m int) int64 { return pinNow.Add(time.Duration(m) * time.Minute).UnixNano() }
	for name, c := range map[string]struct {
		start, end int
		from, to   int
	}{
		"yeni": {-6, 0, -36, 0}, "45 dakikalık": {-45, 0, -90, 0}, "uzun": {-300, 0, -360, 0}, "iki günlük": {-2880, 0, -1440, 0},
		"bitmiş": {-120, -60, -180, -50}, "az önce bitmiş": {-26, -2, -56, 0},
	} {
		p := chstore.Problem{StartedAt: at(c.start)}
		if c.end < 0 {
			e := at(c.end)
			p.ResolvedAt = &e
		}
		from, to, ok := mailChartWindow(p, pinNow)
		if !ok || from.UnixNano() != at(c.from) || to.UnixNano() != at(c.to) {
			t.Errorf("%s: %v – %v", name, from, to)
		}
	}
	if _, _, ok := mailChartWindow(chstore.Problem{}, pinNow); ok {
		t.Error("başlangıcı olmayan Problem'e pencere")
	}
}

// Gömülü resim: related > (alternative, png), cid ile img eşleşir; iki gövde de
// yerinde. Ayrıştırma net/mail + mime/multipart ile (gerçek istemci gibi).
func TestMailChartMIME(t *testing.T) {
	m := newMailRig(t)
	c := problemMailCases()[0]
	calls := 0
	m.n.SetMailChart(func(_ context.Context, p chstore.Problem, _, _ time.Time) (MailChart, bool) {
		calls++
		return reqChart(p, 2480, 1, 0.3, 15), true
	})
	mails := sendRig(t, m, c.p)
	if len(mails) != 2 || calls != 1 {
		t.Fatalf("%d mail, %d okuma; iki alıcıya tek çizim beklenir", len(mails), calls)
	}
	var shas []string
	for _, raw := range mails {
		msg, err := mail.ReadMessage(strings.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		ct, prm, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
		if err != nil || ct != "multipart/related" || prm["type"] != "multipart/alternative" {
			t.Fatalf("%s %v %v", ct, prm, err)
		}
		r := multipart.NewReader(msg.Body, prm["boundary"])
		alt, err := r.NextPart()
		if err != nil {
			t.Fatal(err)
		}
		act, aprm, _ := mime.ParseMediaType(alt.Header.Get("Content-Type"))
		if act != "multipart/alternative" {
			t.Fatal(act)
		}
		ar := multipart.NewReader(alt, aprm["boundary"])
		plain, err := ar.NextPart()
		if err != nil {
			t.Fatal(err)
		}
		pb, _ := io.ReadAll(plain)
		hp, err := ar.NextPart()
		if err != nil {
			t.Fatal(err)
		}
		hb, _ := io.ReadAll(hp)
		pic, err := r.NextPart()
		if err != nil {
			t.Fatal(err)
		}
		cid := strings.Trim(pic.Header.Get("Content-ID"), "<>")
		if pic.Header.Get("Content-Type") != `image/png; name="grafik.png"` || !strings.HasSuffix(cid, "@coremetry") || strings.Count(string(hb), `src="cid:`+cid+`"`) != 1 {
			t.Errorf("cid %q html'de yok", cid)
		}
		b64, _ := io.ReadAll(pic)
		data, err := base64.StdEncoding.DecodeString(strings.NewReplacer("\r", "", "\n", "").Replace(string(b64)))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := png.Decode(bytes.NewReader(data)); err != nil {
			t.Fatal(err)
		}
		shas = append(shas, string(data))
		html := string(hb)
		if strings.Contains(html, "data:image") || strings.Contains(html, "<svg") || strings.Contains(html, `src="http`) {
			t.Error("Outlook'un göstermediği resim biçimi")
		}
		if strings.Index(html, "Problem&#39;i aç") > strings.Index(html, "<img") && strings.Contains(html, "Problem&#39;i aç") || strings.Index(html, "Problem'i aç") > strings.Index(html, "<img") {
			t.Error("düğme resmin altında kaldı")
		}
		alt1 := "09:21'de başlayan sorunda hatalı istek dakikada en çok"
		if !strings.Contains(string(pb), alt1) || !strings.Contains(html, `alt="09:21&#39;de başlayan sorunda hatalı istek dakikada en çok`) {
			t.Error("grafiğin cümlesi yok")
		}
		for _, line := range strings.Split(raw, "\n") {
			if len(line) > 998 {
				t.Errorf("%d karakterlik satır", len(line))
			}
		}
	}
	if shas[0] != shas[1] {
		t.Error("alıcılara farklı resim gitti")
	}
}

// Okuma düşerse, takılırsa ya da ayar yoksa mail resimsiz ve eski MIME yapısında.
func TestMailWithoutChart(t *testing.T) {
	for name, r := range map[string]MailChartReader{
		"okunamadı": func(context.Context, chstore.Problem, time.Time, time.Time) (MailChart, bool) {
			return MailChart{}, false
		},
		"boş": func(context.Context, chstore.Problem, time.Time, time.Time) (MailChart, bool) {
			return MailChart{}, true
		},
		"takıldı": func(ctx context.Context, _ chstore.Problem, _, _ time.Time) (MailChart, bool) {
			time.Sleep(2 * mailReadsMax)
			return MailChart{}, false
		},
	} {
		m := newMailRig(t)
		m.n.SetMailChart(r)
		at := time.Now()
		mails := sendRig(t, m, problemMailCases()[0].p)
		if d := time.Since(at); d > mailReadsMax+2*time.Second {
			t.Errorf("%s: mail %v bekledi", name, d)
		}
		for _, raw := range mails {
			if strings.Contains(raw, "multipart/related") || strings.Contains(raw, "image/png") || !strings.Contains(raw, "Content-Type: multipart/alternative; boundary=") {
				t.Errorf("%s: yapı değişti", name)
			}
		}
		if len(mails) != 2 {
			t.Errorf("%s: %d mail", name, len(mails))
		}
	}
}

// Grafik yalnız Problem mailinde ve yalnız açılış / yeniden başlama / çözülmede.
func TestMailChartScope(t *testing.T) {
	n := pinNotifier()
	calls := 0
	n.SetMailChart(func(_ context.Context, p chstore.Problem, _, _ time.Time) (MailChart, bool) {
		calls++
		return reqChart(p, 2480, 1, 0.3, 15), true
	})
	p := problemMailCases()[0].p
	for life, want := range map[string]bool{LifeOpened: true, LifeReopened: true, LifeResolved: true, LifeUnmeasured: false, LifeUpdate: false} {
		if got := n.mailExtrasFor(context.Background(), pinView(p, life), p).Chart != nil; got != want {
			t.Errorf("%s: grafik %v", life, got)
		}
	}
	calls = 0
	m := newMailRig(t)
	m.n.SetMailChart(func(context.Context, chstore.Problem, time.Time, time.Time) (MailChart, bool) {
		calls++
		return MailChart{}, false
	})
	for name, q := range pinKept() {
		for _, raw := range sendRig(t, m, q) {
			if strings.Contains(raw, "multipart/related") {
				t.Errorf("%s: grafik eklendi", name)
			}
		}
	}
	if calls != 0 {
		t.Errorf("eski düzendeki mailler için %d grafik okundu", calls)
	}
}
