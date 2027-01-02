package api

// chat_error_message_search.go — top_errors contains=<metin>: span HATA
// MESAJLARINDA arama (döngü-önce sohbeti).
//
// Canlı QA turu 6 (v0.10.2662, operatör onaylı): "X'te JWT hataları ne
// zamandan beri var?" ve "Y'de timeout var mı?" soruları YANLIŞ "yok" cevabı
// aldı — model yalnız search_logs ve exception gruplarına baktı; metin span
// durum mesajındaydı (uygulama log yazmıyor). Bu kip hatalı span'lerin durum
// mesajında (ve exception tip / mesajında) arar: toplam, servis hatalarındaki
// pay, ilk / son görülme, ilk 3 operasyon (servis · span · tür → karşı taraf;
// istemci span'leri dahil), ilk 3 mesaj, 2 örnek trace. Eşleşme yoksa AÇIK
// "aranıp bulunamadı" metni döner — "aranmadı" ile karışmasın.
//
// Kapsam: service verilirse o servis (pencere tavanı 24 sa). Servis boşsa
// guided sıralama kuralı (chat_rank_tail.go rankScopeRoute): takımı olan
// kullanıcıda takım servisleri (soru filoyu açıkça istemedikçe); takımsız
// kullanıcıda filo taraması YOK, kapsam sorulur (operatör 2026-12-07,
// find_traces / search_logs ile aynı needs_scope sınıfı); kapsam kaçışı /
// kapalı kapsamda filo (pencere tavanı 1 sa). Okuma: chstore.ErrorMessageSearch.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

const lfAnswerErrSearch lfAnswerKind = "error_messages"

const (
	lfErrSearchView = "error_messages"

	errSearchMinRunes   = 2
	errSearchMaxRunes   = 100
	errSearchTopN       = 3
	errSearchMsgRunes   = 140
	errSearchMaxBytes   = 1228
	errSearchBudget     = 18 * time.Second
	errSearchEdgeFrac   = 20 // ilk eşleşme pencerenin ilk 1/20'sinde → "daha eskisi olabilir"
	errSearchSampleCaps = 2
	// errSearchUnreadHead — okuma hatası kanıtının başı; ön-getirme
	// (chat_error_message_prefetch.go) bu sonucu tohumlamaz.
	errSearchUnreadHead = "Hata mesajı araması okunamadı"
)

// lfPlanErrorSearch — SAF: top_errors contains=<metin> planı.
func lfPlanErrorSearch(svc, txt string, a mcptools.LFTopErrorsArgs) (lfCall, error) {
	if strings.TrimSpace(a.Exception) != "" {
		return lfCall{}, lfBadArgs("contains ve exception birlikte", "tek çağrıda birini ver: metin araması için contains, listedeki grubu açmak için exception")
	}
	if bd := strings.TrimSpace(a.Breakdown); bd != "" {
		return lfCall{}, lfBadArgs(fmt.Sprintf("contains ile breakdown=%q", bd), "metin aramasında breakdown'ı boş bırak")
	}
	if n := utf8.RuneCountInString(txt); n < errSearchMinRunes || n > errSearchMaxRunes {
		return lfCall{}, lfBadArgs(fmt.Sprintf("contains %d karakter", n), fmt.Sprintf("kullanıcının andığı anahtar kelimeyi ver (%d–%d karakter), ör. timeout, JWT, 503", errSearchMinRunes, errSearchMaxRunes))
	}
	if a.RangeS <= 0 && specificErrorCode(txt) != "" {
		a.RangeS = errCodeDefaultRangeS // chat_error_code_search.go
	}
	c := lfCall{View: lfErrSearchView, RangeS: int64(mcptools.LFRangeS(a.RangeS)), Answer: lfAnswerErrSearch, Contains: txt}
	if svc != "" {
		c.Route = guidedRoute{Intent: guidedTopErrorOps, Service: svc}
	} else {
		c.Route = guidedRoute{Intent: guidedTopErrorServices}
	}
	return c, nil
}

// errSearchNeedsScope — takımsız kullanıcının servissiz araması (filo taraması yok).
func errSearchNeedsScope() error {
	return lfArgErr{mcp.ToolError{Error: mcptools.ErrNeedsScope, Retryable: false,
		Hint:   "kullanıcının takımı bilinmiyor — filo geneli arama YAPMA; kullanıcıya hangi takımda olduğunu ya da hangi servisi kastettiğini sor",
		Detail: "no scope: pass service (exact name); if the user has no team, ask which team they are on (or which service they mean) — never search the whole fleet"}}
}

// errSearchScope — SAF: servis boşken arama kapsamı. services nil + err nil = filo.
func errSearchScope(svc string, p *v2LoopPlan) (services []string, label string, err error) {
	if svc != "" {
		return []string{svc}, svc, nil
	}
	if p == nil {
		return nil, "filo", nil
	}
	u := p.Scope
	if len(u.Services) > 0 && !u.Unscoped && !p.FleetAsked {
		label = "kapsamdaki servisler"
		if strings.TrimSpace(u.Team) != "" {
			label = "takım " + strings.TrimSpace(u.Team)
		}
		return append([]string(nil), u.Services...), fmt.Sprintf("%s (%d servis)", label, len(u.Services)), nil
	}
	switch u.Reason {
	case scopeReasonNoTeam, scopeReasonNoIdentity, scopeReasonNoServices:
		return nil, "", errSearchNeedsScope()
	}
	return nil, "filo", nil
}

// errSearchReader — okumalar (test dikişi).
type errSearchReader interface {
	ErrorMessageSearch(ctx context.Context, q chstore.ErrorMessageQuery) (chstore.ErrorMessageResult, error)
	ServiceWindowRED(ctx context.Context, service string, from, to time.Time) (chstore.ServiceWindowRED, error)
}

var errSearchReadFn = func(s *Server) errSearchReader {
	if s == nil || s.store == nil {
		return nil
	}
	return s.store
}

// errSearchView — render girdisi.
type errSearchView struct {
	Text, Scope      string
	Res              chstore.ErrorMessageResult
	ServiceErrors    uint64 // tek servisli aramada servisin penceredeki hata sayısı (0 = bilinmiyor)
	WindowS          int64
	ClampedToS       int64
	EdgeNoteMaxRange int64 // "daha eskisi" notunun önerdiği en geniş pencere (sn)
}

// errSearchOpLabel — SAF: "svc · span (tür → karşı taraf)".
func errSearchOpLabel(g chstore.ErrorMessageGroup) string {
	in := g.Kind
	if g.Peer != "" {
		in += " → " + truncateRunes(g.Peer, 40)
	}
	return fmt.Sprintf("%s · %s (%s)", g.Service, truncateRunes(g.Span, 60), in)
}

// errSearchTop — SAF: grupları anahtara göre topla, en çok n.
func errSearchTop(groups []chstore.ErrorMessageGroup, key func(chstore.ErrorMessageGroup) string, n int) ([]excNamedCount, int) {
	m := map[string]uint64{}
	for _, g := range groups {
		m[key(g)] += g.Count
	}
	return excTopNamed(m, n)
}

// renderErrorSearchTR — SAF: modele giden kanıt (≤ errSearchMaxBytes; sığmazsa
// mesaj satırları sondan düşer).
func renderErrorSearchTR(v errSearchView) string {
	out := errSearchText(v, errSearchTopN)
	for k := errSearchTopN - 1; len(out) > errSearchMaxBytes && k >= 1; k-- {
		out = errSearchText(v, k)
	}
	return out
}

func errSearchText(v errSearchView, nMsgs int) string {
	var b strings.Builder
	win := v.WindowS
	if v.ClampedToS > 0 {
		win = v.ClampedToS
	}
	head := fmt.Sprintf("Hata mesajı araması — %q · %s, son %s (hatalı span'lerin durum / exception mesajları tarandı).", v.Text, v.Scope, fmtAgoTR(win))
	r := v.Res
	if r.Total == 0 {
		b.WriteString(head + "\n")
		b.WriteString("Eşleşen hata mesajı yok (span hata mesajları tarandı). Bu okuma yalnız span hatalarıdır; loglar ayrı (search_logs). Bu sonuç hata olmadığını göstermez, yalnız aranan metnin mesajlarda geçmediğini gösterir; hata sayısı sayaçtan okunur.\n")
		if v.ClampedToS > 0 {
			fmt.Fprintf(&b, "Not: pencere %s ile sınırlı (ham span okuması).\n", fmtAgoTR(v.ClampedToS))
		}
		return strings.TrimSpace(b.String())
	}
	b.WriteString(head + "\n")
	fmt.Fprintf(&b, "Eşleşen: %s hatalı span", fmtCountTR(r.Total))
	if v.ServiceErrors > 0 && r.Total <= v.ServiceErrors {
		fmt.Fprintf(&b, " — servisin %s hatasının %%%s'i", fmtCountTR(v.ServiceErrors), evalLFNum(100*float64(r.Total)/float64(v.ServiceErrors)))
	}
	b.WriteString(".\n")
	if r.FirstSeen > 0 && r.LastSeen > 0 {
		fmt.Fprintf(&b, "Pencerede ilk %s · son %s.\n", excISO(r.FirstSeen), excISO(r.LastSeen))
		span := r.To.Sub(r.From)
		if span > 0 && time.Unix(0, r.FirstSeen).Sub(r.From) < span/errSearchEdgeFrac {
			if v.EdgeNoteMaxRange > win {
				fmt.Fprintf(&b, "Not: ilk eşleşme pencerenin başında — daha eskiden beri olabilir; range_s'i genişlet (en çok %s).\n", fmtAgoTR(v.EdgeNoteMaxRange))
			} else {
				b.WriteString("Not: ilk eşleşme pencerenin başında — daha eskiden beri olabilir (pencere tavanda).\n")
			}
		}
	}
	ops, opsMore := errSearchTop(r.Groups, errSearchOpLabel, errSearchTopN)
	b.WriteString("Operasyonlar: " + excNamedTR(ops, opsMore) + ".\n")
	msgs, _ := errSearchTop(r.Groups, func(g chstore.ErrorMessageGroup) string { return g.Message }, nMsgs)
	b.WriteString("Mesajlar:\n")
	for _, m := range msgs {
		fmt.Fprintf(&b, "- %q %s\n", truncateRunes(strings.Join(strings.Fields(m.Name), " "), errSearchMsgRunes), fmtCountTR(m.Count))
	}
	var traces []string
	for _, g := range r.Groups {
		if len(traces) >= errSearchSampleCaps {
			break
		}
		if tid := strings.ToLower(strings.TrimSpace(g.SampleTraceID)); fuTraceRe.MatchString(tid) && strings.Trim(tid, "0") != "" && !containsString(traces, tid) {
			traces = append(traces, tid)
		}
	}
	if len(traces) > 0 {
		b.WriteString("Örnek trace: " + strings.Join(traces, ", ") + "\n")
	}
	if r.GroupCount > uint64(len(r.Groups)) {
		fmt.Fprintf(&b, "Not: dağılım en çok görülen %d gruptan (toplam %d grup); toplam sayı tamdır.\n", len(r.Groups), r.GroupCount)
	}
	if v.ClampedToS > 0 {
		fmt.Fprintf(&b, "Not: pencere %s ile sınırlandı (ham span okuması).\n", fmtAgoTR(v.ClampedToS))
	}
	return strings.TrimSpace(b.String())
}

// errSearchTraceLinks — SAF: kanıttaki örnek trace'lerin çipleri.
func errSearchTraceLinks(r chstore.ErrorMessageResult) []guidedAnswerLink {
	var out []guidedAnswerLink
	seen := map[string]bool{}
	for _, g := range r.Groups {
		tid := strings.ToLower(strings.TrimSpace(g.SampleTraceID))
		if len(out) >= errSearchSampleCaps || !fuTraceRe.MatchString(tid) || strings.Trim(tid, "0") == "" || seen[tid] {
			continue
		}
		seen[tid] = true
		out = append(out, guidedAnswerLink{Label: "Örnek trace · " + truncateRunes(g.Span, 40), Href: excTraceHref(tid, "")})
	}
	return out
}

// errSearchGroupsSorted — SAF: grupları sayıya göre azalan (okuma sırası korunmazsa).
func errSearchGroupsSorted(gs []chstore.ErrorMessageGroup) {
	sort.SliceStable(gs, func(i, j int) bool { return gs[i].Count > gs[j].Count })
}

// lfErrorSearch — top_errors contains=<metin>: okur, kanıtı kaydediciye yazar.
func (s *Server) lfErrorSearch(ctx context.Context, cp *lfRecorder, route guidedRoute, text string, from, to time.Time) (bool, error) {
	if code := specificErrorCode(text); code != "" {
		return s.lfErrorCodeSearch(ctx, cp, route.Service, code, from, to)
	}
	rd := errSearchReadFn(s)
	if rd == nil {
		return false, nil
	}
	services, label, err := errSearchScope(route.Service, v2LoopPlanFrom(ctx))
	if err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(ctx, errSearchBudget)
	defer cancel()
	n := emitGuidedStep(cp.emit, "error_message_search", fmt.Sprintf(`{"contains":%s,"scope":%s}`, jsonStr(text), jsonStr(label)))
	res, err := rd.ErrorMessageSearch(ctx, chstore.ErrorMessageQuery{Services: services, Text: text, From: from, To: to})
	if err != nil {
		emitGuidedStepResult(cp.emit, n, "error_message_search", "", err)
		cp.text = fmt.Sprintf(errSearchUnreadHead+" (%q · %s): %v — bu YOKLUK kanıtı değil; pencereyi daralt ya da servisi ver.", text, label, err)
		return true, nil
	}
	errSearchGroupsSorted(res.Groups)
	maxRange := int64(chstore.ErrorSearchFleetMax.Seconds())
	if len(services) > 0 {
		maxRange = int64(chstore.ErrorSearchScopedMax.Seconds())
	}
	v := errSearchView{Text: text, Scope: label, Res: res, WindowS: int64(to.Sub(from).Seconds()), EdgeNoteMaxRange: maxRange}
	if res.Clamped {
		v.ClampedToS = int64(res.To.Sub(res.From).Seconds())
	}
	if len(services) == 1 && res.Total > 0 {
		if red, rerr := rd.ServiceWindowRED(ctx, services[0], res.From, res.To); rerr == nil {
			v.ServiceErrors = red.Errors
		}
	}
	cp.text = renderErrorSearchTR(v)
	cp.links = errSearchTraceLinks(res)
	emitGuidedStepResult(cp.emit, n, "error_message_search", cp.text, nil)
	return true, nil
}
