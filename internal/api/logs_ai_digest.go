package api

// logs_ai_digest.go — Log Search Faz 6 (audit §7 "Servis hızlı özeti":
// "Ortak deterministik katman: desen özeti + önceki pencere farkı. LLM yalnız
// anlatır."). CoSRE log yüzeylerinin ORTAK kanıt katmanı: "Bu logları açıkla"
// (6.3, copilot_explain_logs.go) ve servis log özeti (6.7) aynı
// buildLogDigest + renderLogDigestTR çiftini çağırır.
//
// ES İŞİ (2026-11-06 olayı kuralı): yalnız kullanıcı tıklayınca; iki aralık ×
// TEK sayfa (500 satır, dar `_source`) = 2 `_search`, paralel, 10 sn bütçe.
// Doğrulama `_msearch`'ü (Desenler karşılaştırması) YOK — burada "yeni" =
// önceki pencerenin örnekleminde yok (ipucu; model "ilk kez" demez).
// İstekler ES sayacına isteğin rota etiketiyle düşer (2026-12-19 S16: HTTP uçları kalktı; sohbet turu etiketi logsExplainQueryTag).

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/logstore"
)

const (
	logDigestSample = 500 // aralık başına TEK ES sayfası
	logDigestTop    = 8
	logDigestNew    = 5
	logDigestRising = 5
	logDigestGone   = 3
	logDigestBudget = 10 * time.Second
	logDigestTplMax = 140 // rune
)

// logDigest — kapsamın desen özeti + hemen önceki eşit pencereyle farkı.
type logDigest struct {
	From, To         time.Time // istenen pencere
	PrevFrom, PrevTo time.Time
	Cur              *logstore.PatternsResult
	CurErr           error
	PrevOK           bool
	New              []patternsCompareRow
	Rising           []patternsCompareRow
	Gone             []patternsCompareRow
	loc              *time.Location // okuyanın dilimi; nil = UTC
}

// zone — SAF: saatlerin dilimi ve yazılacak adı.
func (d logDigest) zone() (*time.Location, string) {
	if d.loc == nil {
		return time.UTC, "UTC"
	}
	return d.loc, d.loc.String()
}

// logDigestPrevWindow — SAF: [from-(to-from), from]. Boş/ters pencere → sıfır.
func logDigestPrevWindow(from, to time.Time) (time.Time, time.Time) {
	if from.IsZero() || to.IsZero() || !to.After(from) {
		return time.Time{}, time.Time{}
	}
	return from.Add(-to.Sub(from)), from
}

// buildLogDigest — iki örneklem paralel; önceki pencere okunamazsa fark
// bölümü "okunamadı" olur, ana özet yine anlatılır.
func (s *Server) buildLogDigest(ctx context.Context, f logstore.Filter) logDigest {
	d := logDigest{From: f.From, To: f.To, loc: viewerLocFrom(ctx)}
	d.PrevFrom, d.PrevTo = logDigestPrevWindow(f.From, f.To)
	if s.logs == nil {
		d.CurErr = errExplainLogsUnconfigured
		return d
	}
	cctx, cancel := context.WithTimeout(ctx, logDigestBudget)
	defer cancel()
	var prev *logstore.PatternsResult
	var prevErr error
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		d.Cur, d.CurErr = logstore.GroupBySignatureN(cctx, s.logs, f, logstore.PatternsMaxGroups, logDigestSample)
	}()
	if !d.PrevFrom.IsZero() {
		pf := f
		pf.From, pf.To = d.PrevFrom, d.PrevTo
		wg.Add(1)
		go func() {
			defer wg.Done()
			prev, prevErr = logstore.GroupBySignatureN(cctx, s.logs, pf, logstore.PatternsMaxGroups, logDigestSample)
		}()
	}
	wg.Wait()
	if d.CurErr != nil {
		d.CurErr = logstore.MapBackendSlow(d.CurErr, cctx, ctx)
		return d
	}
	if prev != nil && prevErr == nil {
		d.PrevOK = true
		prev = logstore.AlignPatternBaseline(d.Cur, prev)
		n, r, g := comparePatternGroups(d.Cur, prev, logDigestNew)
		d.New, d.Rising, d.Gone = n, r, g
		if len(d.Rising) > logDigestRising {
			d.Rising = d.Rising[:logDigestRising]
		}
		if len(d.Gone) > logDigestGone {
			d.Gone = d.Gone[:logDigestGone]
		}
	}
	return d
}

// digestUnavailable — ana örneklem okunamadı mı (yanıtta hata gibi davranılır).
func (d logDigest) unavailable() bool { return d.CurErr != nil || d.Cur == nil }

// digestSlow — okunamama nedeni arka uç yavaşlığı mı (degraded yanıtı).
func (d logDigest) slow() bool { return errors.Is(d.CurErr, logstore.ErrBackendSlow) }

func digestClock(ns int64, loc *time.Location) string {
	if ns <= 0 {
		return "—"
	}
	return time.Unix(0, ns).In(loc).Format("15:04:05")
}

// renderLogDigestTR — SAF: ortak kanıt bölümü. Okunamayan kaynak itiraf
// edilir (yokluk sıfır değil); örnekleme tavanı dolduysa kapsanan alt pencere
// yazılır (v0.10.441 dürüstlük zarfı).
func renderLogDigestTR(d logDigest) string {
	var b strings.Builder
	loc, zone := d.zone()
	if !d.From.IsZero() && !d.To.IsZero() {
		fmt.Fprintf(&b, "PENCERE: %s → %s %s (%s)\n", d.From.In(loc).Format("2006-01-02 15:04"),
			d.To.In(loc).Format("15:04"), zone, fmtRangeTR(int64(d.To.Sub(d.From).Seconds())))
	}
	switch {
	case d.unavailable():
		b.WriteString("DESENLER: OKUNAMADI — kapsam hakkında sonuç çıkarma (sıfır DEĞİL).\n")
		return b.String()
	case len(d.Cur.Groups) == 0:
		b.WriteString("DESENLER: bu kapsamda örneklenen satır yok.\n")
		return b.String()
	}
	c := d.Cur
	fmt.Fprintf(&b, "DESENLER (%d örnek satırdan %d farklı desen, ilk %d):\n", c.Sampled, c.Distinct, min(len(c.Groups), logDigestTop))
	if c.Truncated && c.CoveredFromNs > 0 {
		fmt.Fprintf(&b, "(Örnekleme tavanı doldu: sayımlar yalnız %s → %s %s alt penceresini anlatır; başlangıç daha önce olabilir.)\n",
			digestClock(c.CoveredFromNs, loc), digestClock(c.CoveredToNs, loc), zone)
	}
	for i, g := range c.Groups {
		if i >= logDigestTop {
			break
		}
		fmt.Fprintf(&b, "%d. %q — %d satır, %s, örnekte ilk %s son %s", i+1, oneLineSample(g.Template, logDigestTplMax),
			g.Count, sevWord(g.Severity, g.SeverityText), digestClock(g.FirstSeen, loc), digestClock(g.LastSeen, loc))
		if len(g.Services) > 0 {
			fmt.Fprintf(&b, "; servisler: %s", strings.Join(g.Services, ", "))
			if g.ServiceCount > len(g.Services) {
				fmt.Fprintf(&b, " +%d", g.ServiceCount-len(g.Services))
			}
		}
		b.WriteString("\n")
	}
	b.WriteString(digestLeadErrorTR(d))
	if !d.PrevOK {
		b.WriteString("ÖNCEKİ PENCERE: okunamadı — yeni / artan desen bilgisi yok (sıfır DEĞİL).\n")
		return b.String()
	}
	fmt.Fprintf(&b, "ÖNCEKİ PENCEREYLE FARK (%s → %s %s; örneklem karşılaştırması, kesin sayım değil):\n",
		d.PrevFrom.In(loc).Format("15:04"), d.PrevTo.In(loc).Format("15:04"), zone)
	row := func(label string, rows []patternsCompareRow, ratio bool) {
		if len(rows) == 0 {
			fmt.Fprintf(&b, "%s: yok\n", label)
			return
		}
		fmt.Fprintf(&b, "%s:\n", label)
		for _, r := range rows {
			fmt.Fprintf(&b, "- %q — şimdi %d, önce %d", oneLineSample(r.Template, logDigestTplMax), r.CountA, r.CountB)
			if ratio && r.Ratio > 0 {
				fmt.Fprintf(&b, " (payı ×%.1f)", r.Ratio)
			}
			b.WriteString("\n")
		}
	}
	row("YENİ (önceki örneklemde yok)", d.New, false)
	row("ARTAN", d.Rising, true)
	row("KAYBOLAN", d.Gone, false)
	return b.String()
}

// digestErrorSeverity — OTel SeverityNumber ERROR tabanı.
const digestErrorSeverity = 17

// digestLeadErrorTR — SAF: en çok satırlı hata deseni, örneklemdeki payı ve
// önceki pencerede olup olmadığı. Model payı %6 olan deseni "çöküş" diye
// anlatıyor, önceki pencere için "belirsiz" yazıyordu.
func digestLeadErrorTR(d logDigest) string {
	if d.Cur == nil || d.Cur.Sampled <= 0 {
		return ""
	}
	loc, zone := d.zone()
	var top *logstore.SignatureGroup
	for i := range d.Cur.Groups {
		if g := &d.Cur.Groups[i]; int(g.Severity) >= digestErrorSeverity && (top == nil || g.Count > top.Count) {
			top = g
		}
	}
	if top == nil {
		return "BASKIN HATA (sunucu): örneklemde hata deseni yok.\n"
	}
	out := fmt.Sprintf("BASKIN HATA (sunucu): %q — %d satır (örneklemin %%%s kadarı), ilk %s %s", oneLineSample(top.Template, logDigestTplMax), top.Count,
		healthPct(float64(top.Count)*100/float64(d.Cur.Sampled)), digestClock(top.FirstSeen, loc), zone)
	out += d.leadBeforeTR(top)
	if rest, others := int64(d.Cur.Sampled)-int64(top.Count), d.Cur.Distinct-1; rest > 0 && others > 0 {
		out += fmt.Sprintf("; kalan %d satır %d ayrı desen", rest, others)
	}
	return out + ".\n"
}

// leadBeforeTR — SAF: baskın desenin önceki pencere sözü. Yeni listesi
// tavanlıdır: dolu listenin altında kalan desen için söz yazılmaz.
func (d logDigest) leadBeforeTR(g *logstore.SignatureGroup) string {
	if !d.PrevOK {
		return "; önceki pencere okunamadı"
	}
	for _, r := range d.New {
		if r.Hash == g.Hash {
			return "; önceki pencerenin örnekleminde yok"
		}
	}
	if n := len(d.New); n >= logDigestNew && d.New[n-1].CountA >= g.Count {
		return ""
	}
	return "; önceki pencerenin örnekleminde de vardı"
}

// digestPatternLinks — SAF: yeni + artan desenlerin arama dizeleri (UI bunları
// mevcut süzgece AND'ler; "linkler süzgeçli"). Sorgusu boş olan atlanır, ≤n.
func digestPatternLinks(d logDigest, n int) []logsExplainPatternLink {
	out := []logsExplainPatternLink{}
	seen := map[string]bool{}
	add := func(kind string, rows []patternsCompareRow) {
		for _, r := range rows {
			if len(out) >= n {
				return
			}
			if r.Query == "" || seen[r.Query] {
				continue
			}
			seen[r.Query] = true
			out = append(out, logsExplainPatternLink{Kind: kind, Label: oneLineSample(r.Template, 80), Query: r.Query})
		}
	}
	add("new", d.New)
	add("rising", d.Rising)
	return out
}

// logsExplainPatternLink — yanıttaki desen bağlantısı (FE lib/types.ts
// LogsExplainPatternLink).
type logsExplainPatternLink struct {
	Kind  string `json:"kind"` // new | rising
	Label string `json:"label"`
	Query string `json:"query"`
}
