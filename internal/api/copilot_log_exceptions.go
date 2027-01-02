package api

// copilot_log_exceptions.go — v0.10.2666 (spec docs/logs/log-exception-groups.md):
// CoSRE metnine log kaynaklı exception grupları.
//
//   - Servis exception demeti (top_errors breakdown=exceptions; guided
//     "X exception'ları") ve takım exception demeti: span gruplarından SONRA
//     "Loglardaki exception grupları (log kaynaklı)" bölümü — ≤ 5 grup, teknik
//     önce. Desteklenmiyor / zaman aşımı / okunamadı → TEK satır; "yok"
//     denmez (okuma olmadan yokluk iddiası yok). Araç açıklaması ve şeması
//     DEĞİŞMEZ (skill kipi açıklama tavanının payı yok) — yalnız sonuç metni.
//   - Servis sağlık / log hataları demeti: ilk 3 TEKNİK grup tek satırda,
//     yalnız varsa (yokluk ya da okunamama orada sessiz — bölüm ek kanıt).
//
// Maliyet: tur başına TEK sınırlı okuma (kapsamlı, ≤ 1 sa pencere, ≤ 10 sn),
// diğer okumalarla PARALEL başlar, en çok logExcCoSREWait beklenir; sonuç
// 60 sn Redis'te (anahtar tüm girdiler; hata ve zaman aşımı önbelleğe
// girmez). Backend yeteneği yoksa (stub / desteklemeyen backend) hiçbir
// okuma ve adım çipi yok.

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/logstore"
)

const (
	logExcCoSREWait = 6 * time.Second
	// Saatten geniş soru önce bütün penceresiyle okunur; yetişmezse son bir saat.
	logExcWideWait     = 5 * time.Second
	logExcTotalWait    = 9 * time.Second
	logExcSectionTop   = 5
	logExcBriefTop     = 3
	logExcSectionTitle = "Loglardaki exception grupları (log kaynaklı"
	logExcMsgMaxRunes  = 90
	logExcClsMaxRunes  = 110
	logExcTool         = "log_exception_groups"
)

// logExcPending — arka planda koşan okuma.
type logExcPending struct {
	clockLoc *time.Location
	ch       chan logExcOutcome
	deadline time.Time
	from, to time.Time
	emit     func(string, any)
	step     int
}

// logExcCoSREWindow — SAF: turun penceresi → tavan (v2 sohbetinde 24 saat,
// değilse 1 saat); bitiş korunur, dakikaya oturtulmuş.
func logExcCoSREWindow(from, to time.Time, v2 bool) (time.Time, time.Time) {
	to = to.Truncate(time.Minute)
	if !from.Before(to) {
		from = time.Time{}
	}
	ceiling := logstore.LogExceptionsMaxWindow
	if v2 {
		ceiling = logstore.LogExceptionsAskWindow
	}
	return logstore.LogExceptionWindowMax(from, to, to, ceiling)
}

// startLogExc — yetenek varsa okumayı başlatır (adım çipiyle); yoksa nil.
func (s *Server) startLogExc(ctx context.Context, emit func(string, any), sc logExcScope) *logExcPending {
	if s.logExceptionGrouper() == nil {
		return nil
	}
	if emit == nil {
		emit = func(string, any) {}
	}
	asked := sc.From
	sc.From, sc.To = logExcCoSREWindow(sc.From, sc.To, cosreV2Marked(ctx))
	var clock *time.Location
	if cosreV2Marked(ctx) {
		clock = chatLoc(ctx)
	}
	wide, total := sc.To.Sub(sc.From) > logstore.LogExceptionsMaxWindow, logExcCoSREWait
	if wide {
		sc.MaxWindow, total = logstore.LogExceptionsAskWindow, logExcTotalWait
	}
	a := map[string]any{"service": sc.Service, "team": sc.Team, "env": sc.Env, "window_s": int64(sc.To.Sub(sc.From).Seconds())}
	if team := scopedTeamName(ctx); sc.Team == "" && len(sc.Services) > 0 { // takım etiketi yok: katalogdaki servisleriyle
		a["team"], a["services"] = cmp.Or(sc.TeamLabel, team), len(sc.Services)
	}
	args, _ := json.Marshal(a)
	n := emitGuidedStep(emit, logExcTool, string(args))
	p := &logExcPending{ch: make(chan logExcOutcome, 1), deadline: time.Now().Add(total), from: sc.From, to: sc.To, emit: emit, step: n, clockLoc: clock}
	cfg := s.teamLogsCfgDigest()
	go func() {
		c, cancel := context.WithTimeout(ctx, total)
		defer cancel()
		p.ch <- s.readAskedLogExc(c, cfg, sc, asked, wide)
	}()
	return p
}

// readAskedLogExc — sorulan pencere; geniş okuma yetişmezse son bir saat ve
// sonuç yalnız o parçanın okunduğunu söyler.
func (s *Server) readAskedLogExc(ctx context.Context, cfg string, sc logExcScope, asked time.Time, wide bool) logExcOutcome {
	mark := func(o logExcOutcome) logExcOutcome {
		if !asked.IsZero() && o.FromMs-asked.UnixMilli() > int64(time.Minute/time.Millisecond) {
			o.AskedFromMs = asked.UnixMilli()
		}
		return o
	}
	if !wide {
		return mark(s.logExcCached(ctx, cfg, sc))
	}
	wctx, cancel := context.WithTimeout(ctx, logExcWideWait)
	o := s.logExcCached(wctx, cfg, sc)
	cancel()
	if o.State != logExcTimedOut || ctx.Err() != nil {
		return mark(o)
	}
	narrow := sc
	narrow.MaxWindow = 0
	narrow.From, narrow.To = logstore.LogExceptionWindow(sc.From, sc.To, sc.To)
	if n := s.logExcCached(ctx, cfg, narrow); n.State == logExcOK {
		return mark(n)
	}
	return mark(o)
}

// logExcCached — önbellek → okuma; yalnız ok / unsupported yazılır.
func (s *Server) logExcCached(ctx context.Context, cfg string, sc logExcScope) logExcOutcome {
	key := logExcKey("copilot:logexc:v2:", cfg, sc)
	if s.cache != nil {
		if b, ok, _ := s.cache.Get(ctx, key); ok && len(b) > 0 {
			var o logExcOutcome
			if json.Unmarshal(b, &o) == nil && (o.State == logExcOK || o.State == logExcUnsupported) {
				return o
			}
		}
	}
	o := s.readLogExceptions(ctx, sc)
	if s.cache != nil && (o.State == logExcOK || o.State == logExcUnsupported) {
		if b, err := json.Marshal(o); err == nil {
			_ = s.cache.Set(ctx, key, b, logExcTTL)
		}
	}
	return o
}

// wait — deadline'a kadar; geçerse zaman aşımı sonucu (kanal tamponlu, sızıntı
// yok). Adım kanıtı ÇAĞIRANIN goroutine'inde yayınlanır (emit eşzamanlı değil).
func (p *logExcPending) wait() logExcOutcome {
	if p == nil {
		return logExcOutcome{}
	}
	o := p.waitRaw()
	o.clockLoc = p.clockLoc
	emitGuidedStepResult(p.emit, p.step, logExcTool, renderLogExcSectionTR(o, nil), nil)
	return o
}

func (p *logExcPending) waitRaw() logExcOutcome {
	timeout := logExcOutcome{State: logExcTimedOut, Reason: "zaman aşımı", FromMs: p.from.UnixMilli(), ToMs: p.to.UnixMilli()}
	d := time.Until(p.deadline)
	if d <= 0 {
		select {
		case o := <-p.ch:
			return o
		default:
			return timeout
		}
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case o := <-p.ch:
		return o
	case <-t.C:
		return timeout
	}
}

// sortLogExcTechnicalFirst — SAF: teknik önce, sonra sayı azalan (kopya).
func sortLogExcTechnicalFirst(gs []logstore.LogExceptionGroup) []logstore.LogExceptionGroup {
	out := append([]logstore.LogExceptionGroup(nil), gs...)
	sort.SliceStable(out, func(i, j int) bool {
		ti, tj := out[i].Kind == logstore.LogExceptionKindTechnical, out[j].Kind == logstore.LogExceptionKindTechnical
		if ti != tj {
			return ti
		}
		return out[i].Count > out[j].Count
	})
	return out
}

func logExcKindTR(kind string) string {
	if kind == logstore.LogExceptionKindCoded {
		return "kodlu"
	}
	return "teknik"
}

func clipTR(s string, n int) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + "…"
}

// logExcWindowTR — SAF: okunan pencere. Geçmişte bittiyse saatleriyle; sorulan
// pencerenin yalnız bir kısmı okunduysa bu yazılır.
func logExcWindowTR(o logExcOutcome) string {
	win := "son " + fmtAgoTR((o.ToMs-o.FromMs)/1000)
	if o.clockLoc != nil {
		win = slowWindowTR(time.UnixMilli(o.FromMs), time.UnixMilli(o.ToMs), time.Now(), o.clockLoc)
	}
	if o.AskedFromMs > 0 {
		win += "; sorulan " + fmtAgoTR((o.ToMs-o.AskedFromMs)/1000) + " penceresinin yalnız bu kısmı okundu"
	}
	return win
}

// renderLogExcSectionTR — SAF: bölüm metni. Boş durum (okuma yok) → "".
// loc nil → zaman damgası yazılmaz (adım çipi kanıtı).
func renderLogExcSectionTR(o logExcOutcome, loc *time.Location) string {
	win := logExcWindowTR(o)
	switch o.State {
	case "":
		return ""
	case logExcUnsupported:
		return fmt.Sprintf("%s): bu log backend'inde okunamıyor (%s) — log exception'ı 'yok' DEME.\n", logExcSectionTitle, o.Reason)
	case logExcTimedOut:
		return fmt.Sprintf("%s, %s): okuma zaman aşımına düştü — okunamadı, 'yok' DEME.\n", logExcSectionTitle, win)
	case logExcFailed:
		return fmt.Sprintf("%s, %s): okunamadı (%s) — 'yok' DEME.\n", logExcSectionTitle, win, clipTR(o.Reason, 120))
	}
	r := o.Res
	if r == nil || len(r.Groups) == 0 {
		return fmt.Sprintf("%s, %s): bu pencerede log exception'ı yok.\n", logExcSectionTitle, win)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s, %s): %d grup, toplam %d satır; teknik önce", logExcSectionTitle, win, len(r.Groups), r.Total)
	if r.Partial {
		b.WriteString(" (kısmi sonuç)")
	}
	b.WriteString(":\n")
	gs := sortLogExcTechnicalFirst(r.Groups)
	for i, g := range gs {
		if i >= logExcSectionTop {
			fmt.Fprintf(&b, "… ve %d grup daha.\n", len(gs)-logExcSectionTop)
			break
		}
		fmt.Fprintf(&b, "- %s", clipTR(g.Class, logExcClsMaxRunes))
		if g.Message != "" {
			fmt.Fprintf(&b, " · %s", clipTR(g.Message, logExcMsgMaxRunes))
		}
		fmt.Fprintf(&b, " · %d (%s)", g.Count, logExcKindTR(g.Kind))
		if loc != nil && g.FirstSeenNs > 0 && g.LastSeenNs > 0 {
			fmt.Fprintf(&b, " · ilk %s / son %s", excSeenTR(g.FirstSeenNs, loc), excSeenTR(g.LastSeenNs, loc))
		}
		b.WriteString("\n")
	}
	return b.String()
}

// renderLogExcBriefTR — SAF: sağlık / log demeti için ilk 3 teknik grup tek
// satırda; teknik grup yoksa ya da okuma ok değilse "".
func renderLogExcBriefTR(o logExcOutcome) string {
	if o.State != logExcOK || o.Res == nil {
		return ""
	}
	var parts []string
	for _, g := range sortLogExcTechnicalFirst(o.Res.Groups) {
		if g.Kind != logstore.LogExceptionKindTechnical || len(parts) >= logExcBriefTop {
			break
		}
		p := clipTR(g.Class, logExcClsMaxRunes)
		if g.Message != "" {
			p += ": " + clipTR(g.Message, 60)
		}
		parts = append(parts, fmt.Sprintf("%s ×%d", p, g.Count))
	}
	if len(parts) == 0 {
		return ""
	}
	return fmt.Sprintf("Log kaynaklı teknik exception'lar (%s, ilk %d): %s.\n",
		logExcWindowTR(o), len(parts), strings.Join(parts, "; "))
}

// teamLogExcScope — SAF: takım kapsamı. Takım log alanı ayarlı ve etiket
// değeri varsa takım etiketi (log tarafının kendi takım bilgisi); değilse
// katalogdan çözülen servis kümesi (iki backend de servis kapsamını okur).
func teamLogExcScope(teamFields, values []string, team string, svcs []string, env string, from, to time.Time) logExcScope {
	sc := logExcScope{Team: team, Env: env, From: from, To: to}
	if len(teamFields) > 0 && len(values) > 0 {
		sc.TeamValues = values
		return sc
	}
	sc.Team, sc.Service, sc.TeamLabel = "", "", team
	sc.TeamValues = nil
	sc.Services = append([]string(nil), svcs...)
	return sc
}
