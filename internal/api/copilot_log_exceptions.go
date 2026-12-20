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
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/logstore"
)

const (
	logExcCoSREWait    = 6 * time.Second
	logExcSectionTop   = 5
	logExcBriefTop     = 3
	logExcSectionTitle = "Loglardaki exception grupları (log kaynaklı"
	logExcMsgMaxRunes  = 90
	logExcClsMaxRunes  = 110
	logExcTool         = "log_exception_groups"
)

// logExcPending — arka planda koşan okuma.
type logExcPending struct {
	ch       chan logExcOutcome
	deadline time.Time
	from, to time.Time
	emit     func(string, any)
	step     int
}

// logExcCoSREWindow — SAF: turun penceresi → ≤ 1 sa (bitiş korunur), dakikaya oturtulmuş.
func logExcCoSREWindow(from, to time.Time) (time.Time, time.Time) {
	to = to.Truncate(time.Minute)
	if !from.Before(to) {
		from = time.Time{}
	}
	return logstore.LogExceptionWindow(from, to, to)
}

// startLogExc — yetenek varsa okumayı başlatır (adım çipiyle); yoksa nil.
func (s *Server) startLogExc(ctx context.Context, emit func(string, any), sc logExcScope) *logExcPending {
	if s.logExceptionGrouper() == nil {
		return nil
	}
	if emit == nil {
		emit = func(string, any) {}
	}
	sc.From, sc.To = logExcCoSREWindow(sc.From, sc.To)
	args, _ := json.Marshal(map[string]any{"service": sc.Service, "team": sc.Team, "env": sc.Env, "window_s": int64(sc.To.Sub(sc.From).Seconds())})
	n := emitGuidedStep(emit, logExcTool, string(args))
	p := &logExcPending{ch: make(chan logExcOutcome, 1), deadline: time.Now().Add(logExcCoSREWait), from: sc.From, to: sc.To, emit: emit, step: n}
	cfg := s.teamLogsCfgDigest()
	go func() {
		c, cancel := context.WithTimeout(ctx, logExcCoSREWait)
		defer cancel()
		p.ch <- s.logExcCached(c, cfg, sc)
	}()
	return p
}

// logExcCached — önbellek → okuma; yalnız ok / unsupported yazılır.
func (s *Server) logExcCached(ctx context.Context, cfg string, sc logExcScope) logExcOutcome {
	key := logExcKey("copilot:logexc:v1:", cfg, sc)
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

// renderLogExcSectionTR — SAF: bölüm metni. Boş durum (okuma yok) → "".
// loc nil → zaman damgası yazılmaz (adım çipi kanıtı).
func renderLogExcSectionTR(o logExcOutcome, loc *time.Location) string {
	win := fmtAgoTR((o.ToMs - o.FromMs) / 1000)
	switch o.State {
	case "":
		return ""
	case logExcUnsupported:
		return fmt.Sprintf("%s): bu log backend'inde okunamıyor (%s) — log exception'ı 'yok' DEME.\n", logExcSectionTitle, o.Reason)
	case logExcTimedOut:
		return fmt.Sprintf("%s, son %s): okuma zaman aşımına düştü — okunamadı, 'yok' DEME.\n", logExcSectionTitle, win)
	case logExcFailed:
		return fmt.Sprintf("%s, son %s): okunamadı (%s) — 'yok' DEME.\n", logExcSectionTitle, win, clipTR(o.Reason, 120))
	}
	r := o.Res
	if r == nil || len(r.Groups) == 0 {
		return fmt.Sprintf("%s, son %s): bu pencerede log exception'ı yok.\n", logExcSectionTitle, win)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s, son %s): %d grup, toplam %d satır; teknik önce", logExcSectionTitle, win, len(r.Groups), r.Total)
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
	return fmt.Sprintf("Log kaynaklı teknik exception'lar (son %s, ilk %d): %s.\n",
		fmtAgoTR((o.ToMs-o.FromMs)/1000), len(parts), strings.Join(parts, "; "))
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
	sc.Team, sc.Service = "", ""
	sc.TeamValues = nil
	sc.Services = append([]string(nil), svcs...)
	return sc
}
