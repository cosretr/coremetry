package notify

// mail_chart.go — Problem e-postasındaki grafik. Sunucuda PNG çizilir ve
// maile gömülür (cid): Outlook SVG ve data: adresini göstermez, dış resmi
// engeller. Seriyi MailChartReader verir (api/mail_chart.go; Problem
// sayfasındaki grafikle aynı kaynak). Seri yoksa grafik yoktur, mail aynı gider.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"html"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"math"
	"mime/multipart"
	"net/textproto"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/tzdefault"
)

// Birimler (MailChart.Unit).
const (
	MailUnitCount   = "count"
	MailUnitMs      = "ms"
	MailUnitPercent = "percent"
	MailUnitRate    = "reqps"
)

const (
	mailChartLead  = 30 * time.Minute // sorundan önceki en az pay
	mailChartTail  = 10 * time.Minute // sorundan sonraki pay
	mailChartMax   = 24 * time.Hour
	mailChartW     = 1100 // 2x; mailde 550 px
	mailChartH     = 410
	mailChartFont  = 36.0 // masaüstünde 18 px, 360 px telefonda yaklaşık 10 px
	mailChartFewPx = 3    // en az bu kadar ölçülmüş nokta
)

// MailChart — tek ızgarada bir ya da iki seri. Ölçülmeyen dakika NaN'dır ve
// boşluk kalır; sıfır diye çizilmez.
type MailChart struct {
	T0, Step int64 // unix sn
	// Başarılı / hatalı çağrı, dakikada; ikisi aynı okumadan.
	OK, Failed []float64
	// Tek çizgi (OK boşken).
	Line     []float64
	Label    string // "Yanıt süresi" ya da başarılı/hatalı grafiğin adı ("istek", "çağrı")
	Unit     string
	Ref      float64 // kesikli çizgi; 0 = yok
	RefLabel string  // "normal" | "sınır"
}

// MailChartReader — Problem'in grafiği; okunamadıysa ya da eksikse ok=false.
type MailChartReader func(ctx context.Context, p chstore.Problem, from, to time.Time) (MailChart, bool)

// SetMailChart — main.go bağlar; nil = grafiksiz mail.
func (n *Notifier) SetMailChart(r MailChartReader) { n.mailChart.Store(&r) }

// mailChartWindow — SAF: sorundan 30-60 dk önce → şimdi ya da bitiş + 10 dk.
func mailChartWindow(p chstore.Problem, now time.Time) (from, to time.Time, ok bool) {
	if p.StartedAt <= 0 {
		return from, to, false
	}
	start, to := time.Unix(0, p.StartedAt), now
	if p.ResolvedAt != nil && *p.ResolvedAt > p.StartedAt {
		if end := time.Unix(0, *p.ResolvedAt).Add(mailChartTail); end.Before(to) {
			to = end
		}
	}
	from = start.Add(-min(max(to.Sub(start), mailChartLead), 2*mailChartLead))
	if to.Sub(from) > mailChartMax {
		from = to.Add(-mailChartMax)
	}
	from, to = from.Truncate(time.Minute), to.Truncate(time.Minute)
	return from, to, to.After(from)
}

// drawnChart — mailin grafiği: PNG ve yanındaki metin.
type drawnChart struct {
	PNG             []byte
	Title, Per, Alt string
	Legend          []chartKey
	W, H            int // görünen boyut (1x)
}

type chartKey struct {
	Color, Label string
	Dash         bool
}

func measured(vs []float64) (n int, peak float64) {
	for _, v := range vs {
		if finite(v) {
			n, peak = n+1, max(peak, v)
		}
	}
	return n, peak
}

// span — SAF: [a, b) aralığındaki ölçülmüş noktalar.
func (c MailChart) span(vs []float64, a, b int64) (out []float64) {
	for i, v := range vs {
		if t := c.T0 + int64(i)*c.Step; t >= a && t < b && finite(v) {
			out = append(out, v)
		}
	}
	return out
}

func median(vs []float64) float64 {
	s := slices.Sorted(slices.Values(vs))
	return s[len(s)/2]
}

func (c MailChart) text(v float64) string {
	switch c.Unit {
	case MailUnitMs:
		return chstore.TRMs(v)
	case MailUnitPercent:
		return chstore.TRPct(v)
	case MailUnitRate:
		return chstore.TRNum(v) + " / sn"
	}
	if v > 0 && v < 1 {
		return chstore.TRNum(v)
	}
	return chstore.TRCount(v)
}

// drawMailChart — SAF: seri → PNG + metin. nil = çizilecek kadar veri yok.
func drawMailChart(c MailChart, p chstore.Problem, dep *chstore.RecentDeploy, from, to, now time.Time) *drawnChart {
	reqs := len(c.OK) > 0
	main := c.Line
	if reqs {
		main = c.OK
		if len(c.OK) != len(c.Failed) {
			return nil
		}
	}
	if k, _ := measured(main); k < mailChartFewPx || c.Step <= 0 {
		return nil
	}
	start := p.StartedAt / int64(time.Second)
	end := to.Unix()
	closed := p.ResolvedAt != nil && *p.ResolvedAt > p.StartedAt
	if closed {
		end = min(end, *p.ResolvedAt/int64(time.Second))
	}
	d := &drawnChart{W: mailChartW / 2, H: mailChartH / 2}
	loc := tzdefault.Location()
	subj, watched := c.Label, main
	if reqs {
		d.Title, d.Per = "Başarılı ve hatalı "+c.Label, "dakikada"
		d.Legend = []chartKey{{Color: chartOK, Label: "Başarılı " + c.Label}, {Color: mailRed, Label: "Hatalı " + c.Label}}
		subj, watched = "hatalı "+c.Label+" dakikada", c.Failed
	} else {
		d.Title = c.Label
		d.Legend = []chartKey{{Color: chartLine, Label: c.Label}}
		if c.Ref > 0 && c.RefLabel != "" {
			d.Legend = append(d.Legend, chartKey{Color: mailGrey, Label: upperTR(c.RefLabel) + " " + c.text(c.Ref), Dash: true})
		}
		subj = lowerTR(subj)
	}
	during := c.span(watched, start, end+c.Step)
	if len(during) == 0 {
		return nil // sorunun kendisi ölçülmemiş: grafik yanıltır
	}
	d.Alt = atClock(p.StartedAt, now, loc) + " başlayan sorunda " + subj + " en çok " + c.text(slices.Max(during)) + " oldu"
	if before := c.span(watched, 0, start); len(before) > 0 {
		d.Alt += "; öncesinde " + c.text(median(before)) + " idi"
	}
	d.Alt += "."
	img, err := c.paint(start, end, from.Unix(), to.Unix(), dep, now, loc)
	if err != nil {
		log.Printf("[notify] mail grafiği çizilemedi: %v", err)
		return nil
	}
	d.PNG = img
	return d
}

func upperTR(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	return strings.ToUpperSpecial(unicode.TurkishCase, string(r[:1])) + string(r[1:])
}

// ── Çizim ───────────────────────────────────────────────────────────────

const (
	chartOK   = "#15803d"
	chartLine = "#2563eb"
)

var mailFace = sync.OnceValues(func() (font.Face, error) {
	f, err := opentype.Parse(goregular.TTF)
	if err != nil {
		return nil, err
	}
	return opentype.NewFace(f, &opentype.FaceOptions{Size: mailChartFont, DPI: 72, Hinting: font.HintingFull})
})

// Face tek kullanıcılıktır (iç arabelleği var).
var mailFaceMu sync.Mutex

func hexColor(h string) color.RGBA {
	v := [3]uint8{}
	for i := range v {
		hi, lo := strings.IndexByte("0123456789abcdef", h[1+2*i]), strings.IndexByte("0123456789abcdef", h[2+2*i])
		v[i] = uint8(hi<<4 | lo)
	}
	return color.RGBA{v[0], v[1], v[2], 255}
}

// niceMax — SAF: 2-4 aralıklı yuvarlak eksen. whole = kesirli adım olmaz.
func niceMax(peak float64, whole bool) (top, step float64) {
	if peak <= 0 {
		return 1, 1
	}
	raw := peak / 3
	mag := math.Pow(10, math.Floor(math.Log10(raw)))
	step = 10 * mag
	for _, k := range []float64{1, 2, 2.5, 5} {
		if k*mag >= raw {
			step = k * mag
			break
		}
	}
	if whole {
		step = max(1, math.Ceil(step))
	}
	return step * math.Ceil(peak/step-1e-9), step
}

type band struct {
	top, bottom float64
	max, step   float64
}

func (b band) y(v float64) float64 {
	return b.bottom - min(max(v/b.max, 0), 1)*(b.bottom-b.top)
}

// chartBands — SAF: hatalı istek başarılının yanında görünmeyecek kadar azsa
// (en çok %8'i) altta kendi ölçeğiyle çizilir; aynı eksende düz çizgi kalırdı.
func (c MailChart) chartBands(top, bottom float64) []band {
	mk := func(t, b, peak float64) band {
		m, s := niceMax(peak, c.Unit == MailUnitCount)
		return band{t, b, m, s}
	}
	if len(c.OK) == 0 {
		_, peak := measured(c.Line)
		return []band{mk(top, bottom, max(peak, c.Ref))}
	}
	_, ok := measured(c.OK)
	_, bad := measured(c.Failed)
	if bad <= 0 || bad >= 0.08*ok {
		return []band{mk(top, bottom, max(ok, bad))}
	}
	mid := top + (bottom-top)*0.56
	up, low := mk(top, mid-22, ok), mk(mid+22, bottom, bad)
	up.step, low.step = up.max, low.max // dar bantta yalnız 0 ve tepe
	return []band{up, low}
}

func (c MailChart) paint(start, end, from, to int64, dep *chstore.RecentDeploy, now time.Time, loc *time.Location) ([]byte, error) {
	face, err := mailFace()
	if err != nil {
		return nil, err
	}
	mailFaceMu.Lock()
	defer mailFaceMu.Unlock()
	img := image.NewRGBA(image.Rect(0, 0, mailChartW, mailChartH))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	ink := image.NewUniform(hexColor(mailGrey))
	width := func(s string) float64 { return float64(font.MeasureString(face, s)) / 64 }
	text := func(x, y float64, s string) {
		dr := font.Drawer{Dst: img, Src: ink, Face: face, Dot: fixed.P(int(math.Round(x)), int(math.Round(y)))}
		dr.DrawString(s)
	}
	fill := func(x0, y0, x1, y1 float64, col string) {
		draw.Draw(img, image.Rect(int(math.Round(x0)), int(math.Round(y0)), int(math.Round(x1)), int(math.Round(y1))), image.NewUniform(hexColor(col)), image.Point{}, draw.Src)
	}

	deployed := ""
	if dep != nil && dep.TimeUnixNs/1e9 > from && dep.TimeUnixNs/1e9 < to {
		deployed = strings.TrimSpace(dep.Version)
	}
	top, bottom := 20.0, mailChartH-60.0
	if deployed != "" { // sürüm yazısının satırı: çizgilerin üstüne binmesin
		top = 56
	}
	bands := c.chartBands(top, bottom)
	left := 0.0
	for _, b := range bands {
		for v := 0.0; v <= b.max*1.0001; v += b.step {
			left = max(left, width(c.text(v)))
		}
	}
	left += 16
	const right = mailChartW - 6.0
	x := func(t int64) float64 {
		return left + min(max(float64(t-from)/float64(to-from), 0), 1)*(right-left)
	}

	if x1, x2 := x(max(start, from)), x(end); x2 > x1 {
		fill(x1, top, max(x2, x1+3), bottom, "#fdeaea")
	}
	for _, b := range bands {
		for v := 0.0; v <= b.max*1.0001; v += b.step {
			y := b.y(v)
			fill(left, y-1, right, y+1, "#e5e7eb")
			s := c.text(v)
			text(left-16-width(s), y+13, s)
		}
	}
	if deployed != "" {
		dx := x(dep.TimeUnixNs / int64(time.Second))
		for y := top; y < bottom; y += 16 {
			fill(dx-1, y, dx+1, min(y+9, bottom), mailGrey)
		}
		s := mailClip(deployed, 24) + " yayına çıktı"
		text(min(max(dx-width(s)/2, left), right-width(s)), top-18, s)
	}
	if len(c.OK) == 0 && c.Ref > 0 {
		y := bands[0].y(c.Ref)
		for px := left; px < right; px += 20 {
			fill(px, y-1.5, min(px+12, right), y+1.5, mailGrey)
		}
	}
	line := func(vs []float64, b band, col string, w float64) {
		c.stroke(img, vs, func(i int) (float64, float64) { return x(c.T0 + int64(i)*c.Step), b.y(vs[i]) }, hexColor(col), w, from, to)
	}
	if len(c.OK) > 0 {
		line(c.OK, bands[0], chartOK, 4.5)
		line(c.Failed, bands[len(bands)-1], mailRed, 6)
	} else {
		line(c.Line, bands[0], chartLine, 5)
	}

	// Saatler: sorunun başı ve sonu önce yerleşir, pencere uçları sığarsa.
	type mark struct{ t int64 }
	marks := []mark{{start}}
	if end < to {
		marks = append(marks, mark{end})
	}
	marks = append(marks, mark{from}, mark{to})
	var used [][2]float64
	for _, m := range marks {
		if m.t < from || m.t > to {
			continue
		}
		s := mailClock(m.t*int64(time.Second), now, loc)
		w := width(s)
		lx := min(max(x(m.t)-w/2, left), right-w)
		if slices.ContainsFunc(used, func(u [2]float64) bool { return lx < u[1]+18 && lx+w+18 > u[0] }) {
			continue
		}
		used = append(used, [2]float64{lx, lx + w})
		text(lx, mailChartH-12, s)
	}
	var out bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// stroke — yuvarlak uçlu kalın çizgi. Komşusu ölçülmemiş nokta tek başına nokta
// olarak kalır; boşluğun üstünden çizgi geçmez.
func (c MailChart) stroke(img draw.Image, vs []float64, at func(int) (float64, float64), col color.RGBA, w float64, from, to int64) {
	r := vector.NewRasterizer(mailChartW, mailChartH)
	h := w / 2
	in := func(i int) bool {
		t := c.T0 + int64(i)*c.Step
		return i >= 0 && i < len(vs) && finite(vs[i]) && t >= from && t <= to
	}
	poly := func(pts ...[2]float64) {
		r.MoveTo(float32(pts[0][0]), float32(pts[0][1]))
		for _, p := range pts[1:] {
			r.LineTo(float32(p[0]), float32(p[1]))
		}
		r.ClosePath()
	}
	for i := range vs {
		if !in(i) {
			continue
		}
		px, py := at(i)
		var dot [16][2]float64
		for k := range dot {
			sin, cos := math.Sincos(2 * math.Pi * float64(k) / float64(len(dot)))
			dot[k] = [2]float64{px + h*cos, py + h*sin}
		}
		poly(dot[:]...)
		if !in(i + 1) {
			continue
		}
		qx, qy := at(i + 1)
		dx, dy := qx-px, qy-py
		l := math.Hypot(dx, dy)
		if l == 0 {
			continue
		}
		nx, ny := -dy/l*h, dx/l*h
		// Dolgu yönü dairelerle aynı (ters yön örtüşmede delik açar).
		poly([2]float64{px - nx, py - ny}, [2]float64{qx - nx, qy - ny}, [2]float64{qx + nx, qy + ny}, [2]float64{px + nx, py + ny})
	}
	r.Draw(img, img.Bounds(), image.NewUniform(col), image.Point{})
}

// ── Mail parçaları ──────────────────────────────────────────────────────

// cid — resme özel kimlik: aynı konuşmadaki iki mailin grafiği karışmasın.
func (d *drawnChart) cid() string {
	return fmt.Sprintf("grafik-%x", sha256.Sum256(d.PNG))[:23] + "@coremetry"
}

// html — başlık ve lejant HTML metni, yalnız çizim resim: resim engellense de
// neye bakıldığı okunur, alt metni grafiğin söylediğini söyler.
func (d *drawnChart) html() string {
	if d == nil {
		return ""
	}
	esc := html.EscapeString
	var b strings.Builder
	b.WriteString(`<table role="presentation" cellpadding="0" cellspacing="0" border="0" width="100%" style="margin:18px 0 0"><tr><td style="` + mailFont +
		`;font-size:14px;color:#111827"><b>` + esc(d.Title) + `</b>`)
	if d.Per != "" {
		b.WriteString(` <span style="color:#6b7280">` + esc(d.Per) + `</span>`)
	}
	b.WriteString(`</td></tr><tr><td style="` + mailFont + `;font-size:13px;line-height:1.6;color:#374151;padding:2px 0 6px">`)
	for i, k := range d.Legend {
		if i > 0 {
			b.WriteString(` &nbsp; `)
		}
		mark := "&#9473;"
		if k.Dash {
			mark = "-&nbsp;-"
		}
		b.WriteString(`<span style="color:` + k.Color + `;font-weight:700">` + mark + `</span>&nbsp;` + strings.ReplaceAll(esc(k.Label), " ", "&nbsp;"))
	}
	fmt.Fprintf(&b, `</td></tr><tr><td><img src="cid:%s" width="%d" alt="%s" style="display:block;width:100%%;max-width:%dpx;height:auto;border:0;%s;font-size:13px;color:#374151"></td></tr></table>`,
		d.cid(), d.W, esc(d.Alt), d.W, mailFont)
	return b.String()
}

// relatedWithImage — gövdeyi ve PNG'yi multipart/related içinde birleştirir.
func relatedWithImage(ctype string, body []byte, d *drawnChart) (string, []byte, error) {
	var out bytes.Buffer
	w := multipart.NewWriter(&out)
	pw, err := w.CreatePart(textproto.MIMEHeader{"Content-Type": {ctype}})
	if err != nil {
		return "", nil, err
	}
	if _, err := pw.Write(body); err != nil {
		return "", nil, err
	}
	pw, err = w.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {`image/png; name="grafik.png"`},
		"Content-Transfer-Encoding": {"base64"},
		"Content-ID":                {"<" + d.cid() + ">"},
		"Content-Disposition":       {`inline; filename="grafik.png"`},
	})
	if err != nil {
		return "", nil, err
	}
	enc := base64.StdEncoding.EncodeToString(d.PNG)
	for len(enc) > 0 {
		k := min(76, len(enc))
		if _, err := pw.Write([]byte(enc[:k] + "\r\n")); err != nil {
			return "", nil, err
		}
		enc = enc[k:]
	}
	if err := w.Close(); err != nil {
		return "", nil, err
	}
	return `multipart/related; type="multipart/alternative"; boundary=` + w.Boundary(), out.Bytes(), nil
}
