package api

// copilot_top_errors.go — v0.10.1256 (operatör: "en yavaş trace'ler tüm
// trace'ler arasında anlamlı değil; takımla ilgili ya da hatalı olanlar, en
// hatalı servisler, sonra onların operasyonları"). İki adımlı akış:
//   "(takımımın) en hatalı servisleri?" → hata sayısına göre ilk 10 servis
//   "X en hatalı operasyonları?"         → o servisin hatalı operasyonları
// İkisi de MV'den (service_summary_5m / operation_summary_5m).

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

const topErrorRows = 10

// hasTopErrorSignal — SAF: "en/çok/top" + "hatal" ("en hatalı servisler",
// "en çok hata alan operasyonlar"). Sıralama isteği; düz "hatalar" değil.
func hasTopErrorSignal(toks []string) bool {
	rank := false
	for _, t := range toks {
		if t == "en" || t == "top" {
			rank = true
		}
	}
	if !rank && !tokenHasPrefix(toks, "çok") {
		return false
	}
	return tokenHasPrefix(toks, "hatal", "hata")
}

func hasOperationWord(toks []string) bool {
	return tokenHasPrefix(toks, "operasyon", "işlem", "endpoint", "uç")
}

func hasServiceWord(toks []string) bool { return tokenHasPrefix(toks, "servis", "service") }

// renderTopErrorsTR — SAF.
func renderTopErrorsTR(title string, rows []chstore.ErrorRank, rangeS int64, noun string) string {
	var b strings.Builder
	if len(rows) == 0 {
		fmt.Fprintf(&b, "%s: son %s içinde hata yok.\n", title, fmtAgoTR(rangeS))
		return b.String()
	}
	fmt.Fprintf(&b, "%s (son %s, hata sayısına göre, ilk %d %s):\n", title, fmtAgoTR(rangeS), len(rows), noun)
	for _, r := range rows {
		rate := 0.0
		if r.Spans > 0 {
			rate = float64(r.Errors) / float64(r.Spans) * 100
		}
		fmt.Fprintf(&b, "- %s: %d hata / %d istek (%%%.2f)\n", r.Name, r.Errors, r.Spans, rate)
	}
	return b.String()
}

func (s *Server) guidedTopErrorServicesFleet(ctx context.Context, emit func(string, any), from, to time.Time) (string, string, []chstore.ErrorRank, error) {
	n := emitGuidedStep(emit, "top_error_services", `{"scope":"fleet"}`)
	rows, err := s.topErrorRows(ctx, from, to, nil, topErrorRows)
	ev := ""
	if err == nil {
		ev = renderTopErrorsTR("Filoda en hatalı servisler", rows, int64(to.Sub(from).Seconds()), "servis")
	}
	emitGuidedStepResult(emit, n, "top_error_services", ev, err)
	return ev, "servis hata sıralaması (service_summary_5m)", rows, err
}

// topErrWorstClassMax — en kötü operasyonun gösterilen hata sınıfı tavanı.
const topErrWorstClassMax = 3

// topErrorsExplainAsk — SAF (QA 2026-12-19 q11): sıralama sorusu en
// kötüsünün AÇIKLAMASINI da istiyor mu ("…sırala, en kötüsünü açıkla",
// "neden hata veriyor"). Yalnız açık açıklama fiili / neden sorusu; sıralama
// sözcükleri ("en kötü", "worst", "detaylı listele") düz sıralama çipiyle
// aynı tek okumalı yolda kalır.
func topErrorsExplainAsk(question string) bool {
	toks := guidedTokens(normalizeGuidedMsg(question))
	return hasWhySignal(toks) || tokenHasPrefix(toks, "açıkla", "acikla", "anlat", "incele", "explain", "describe")
}

// topErrWorstProfileSeam — test dikişi (nil → s.store.ServiceOperationErrorProfile).
var topErrWorstProfileSeam func(ctx context.Context, service, op string, from, to time.Time) (chstore.ErrorProfile, error)

// topErrWorstCacheTTL — en kötü operasyon profilinin kısa önbelleği (aynı
// soru / çip tekrarında ham okuma yinelenmesin).
const topErrWorstCacheTTL = 60 * time.Second

// worstOpCacheKey — SAF: önbellek anahtarı BÜTÜN girdileri hash'ler (servis,
// operasyon, ortam, dakikaya yuvarlanmış from / to — pencere bunlardan çıkar).
func worstOpCacheKey(service, op, env string, from, to time.Time) string {
	return "copilot:toperr-worst:v1:" + fnvStr(service, op, env, fmt.Sprint(from.Unix()/60), fmt.Sprint(to.Unix()/60))
}

// renderWorstOpErrorsTR — SAF: en kötü operasyonun hata sınıfları (error.type /
// HTTP / gRPC / DB), örnek status mesajı ve örnek hatalı trace kimliği.
// Okuma operasyona daraltılmış, sıralamanın penceresinden ama ham okuma
// kuralıyla en çok 1 sa (chstore.HealthErrProfileMax), satır / süre tavanlı
// (read_overflow_mode=break) — bu yüzden satır gelmemesi ASLA "yok" diye
// yazılmaz; grup tavanı dolduysa kesildiği söylenir. rankS = sıralama penceresi.
func renderWorstOpErrorsTR(op string, p chstore.ErrorProfile, err error, rankS int64) string {
	var b strings.Builder
	if err != nil {
		fmt.Fprintf(&b, "EN KÖTÜ OPERASYON — %s: hatalı span profili OKUNAMADI (okunamadı ≠ hata yok): %v. Açıklamayı yalnız sıralamadaki sayılarla yap.\n", op, err)
		return b.String()
	}
	win := "son " + fmtAgoTR(int64(p.To.Sub(p.From).Seconds()))
	if p.Clamped {
		win += fmt.Sprintf("; sıralama penceresi %s, ham okuma en çok 1 sa", fmtAgoTR(rankS))
	}
	var rows []chstore.ErrorProfileRow
	for _, r := range p.Rows {
		if r.Operation == op {
			rows = append(rows, r)
		}
	}
	if len(rows) == 0 {
		fmt.Fprintf(&b, "EN KÖTÜ OPERASYON — %s: hatalı span profili okumasından (%s, satır / süre tavanlı) bu operasyon için satır gelmedi — bu YOKLUK KANITI DEĞİL; sıralamadaki sayılar geçerli. Hata sınıfı / örnek mesaj bu turda bilinmiyor, uydurma.\n", op, win)
		return b.String()
	}
	trunc := ""
	if p.Truncated {
		trunc = "; grup tavanı doldu, liste KESİK"
	}
	fmt.Fprintf(&b, "EN KÖTÜ OPERASYON — %s (hatalı span profili, %s%s):\n", op, win, trunc)
	for i, r := range rows {
		if i >= topErrWorstClassMax {
			fmt.Fprintf(&b, "- (+%d sınıf daha)\n", len(rows)-i)
			break
		}
		fmt.Fprintf(&b, "- %s: %d hata / %d trace", mcptools.ErrorClassLabel(r), r.Errors, r.Traces)
		if m := oneLine(r.Message); m != "" {
			fmt.Fprintf(&b, " · örnek mesaj: %q", m)
		}
		if r.Sample != "" {
			fmt.Fprintf(&b, " · örnek hatalı trace: %s", r.Sample)
		}
		b.WriteString("\n")
	}
	b.WriteString("Sıralamadan sonra en kötü operasyonu bu hata sınıfları, örnek mesaj ve örnek trace ile açıkla; burada olmayan neden uydurma.\n")
	return b.String()
}

// topErrorWorstOpDetail — en kötü operasyonun hata açıklaması kanıtı: tek
// sınırlı ham okuma (ServiceOperationErrorProfile — operasyona daraltılmış,
// ≤1 sa, LIMIT + max_execution_time + satır tavanı), 60 sn önbellekli.
func (s *Server) topErrorWorstOpDetail(ctx context.Context, emit func(string, any), service, op string, from, to time.Time) string {
	read := topErrWorstProfileSeam
	if read == nil {
		if s == nil || s.store == nil {
			return ""
		}
		read = func(ctx context.Context, service, op string, from, to time.Time) (chstore.ErrorProfile, error) {
			key := worstOpCacheKey(service, op, "", from, to)
			var p chstore.ErrorProfile
			if s.metricChartCacheGet(ctx, key, &p) {
				return p, nil
			}
			p, err := s.store.ServiceOperationErrorProfile(ctx, service, op, "", from, to)
			if err == nil {
				s.metricChartCacheSet(ctx, key, p, topErrWorstCacheTTL)
			}
			return p, err
		}
	}
	n := emitGuidedStep(emit, "worst_operation_errors", `{"service":`+jsonStr(service)+`,"operation":`+jsonStr(op)+`}`)
	p, err := read(ctx, service, op, from, to)
	ev := renderWorstOpErrorsTR(op, p, err, int64(to.Sub(from).Seconds()))
	emitGuidedStepResult(emit, n, "worst_operation_errors", ev, err)
	return ev
}

func (s *Server) guidedTopErrorOpsBundle(ctx context.Context, emit func(string, any), service string, from, to time.Time, explainWorst bool) (string, string, error) {
	n := emitGuidedStep(emit, "top_error_operations", `{"service":`+jsonStr(service)+`}`)
	rows, err := s.store.TopErrorOperations(ctx, service, from, to, topErrorRows)
	if err != nil {
		emitGuidedStepResult(emit, n, "top_error_operations", "", err)
		return "", "", err
	}
	ev := renderTopErrorsTR(service+" en hatalı operasyonları", rows, int64(to.Sub(from).Seconds()), "operasyon")
	stateTurnFrom(ctx).noteRows(operationRows(service, errorRankNames(rows))) // v0.10.2473 — "ikincisini aç" (chat_turn_rows.go)
	emitGuidedStepResult(emit, n, "top_error_operations", ev, nil)
	if explainWorst && len(rows) > 0 && rows[0].Errors > 0 { // QA 2026-12-19 q11 — "en kötüsünü açıkla"
		ev += s.topErrorWorstOpDetail(ctx, emit, service, rows[0].Name, from, to)
		return ev, "operasyon hata sıralaması (operation_summary_5m) + en kötü operasyonun hatalı span profili (spans)", nil
	}
	return ev, "operasyon hata sıralaması (operation_summary_5m)", nil
}

// guidedTeamTopErrorsBundle — v0.10.1402: ADI GEÇEN takımın en hatalı
// servisleri ("platform takımının en hatalı servisleri?" — CoSRE Takımım
// kartının çipi). Takım → servis çözümü team_services ile AYNI katalog
// kuralı (mcptools.ReadTeamServiceNames, alias farkındalıklı, 100'lük
// tavan); sıralama my_top_errors ile AYNI okuma (TopErrorServices,
// service_summary_5m). İki takım cevabı ayrışmasın diye ikinci uygulama yok.
func (s *Server) guidedTeamTopErrorsBundle(ctx context.Context, emit func(string, any), route *guidedRoute, from, to time.Time, rangeS int64) (string, string, error) {
	team := route.Team
	if team == "" {
		return "", "", errors.New("team_top_errors: takım adı boş")
	}
	nResolve := emitGuidedStep(emit, "resolve_team_services", `{"team":`+jsonStr(team)+`}`)
	svcs, _, err := s.teamReads().Names(ctx, team) // v0.10.2550 — okuma yüzü (üretimde mcptools.ReadTeamServiceNames; testte sahte)
	if err != nil {
		emitGuidedStepResult(emit, nResolve, "resolve_team_services", "", err)
		return "", "", err
	}
	if len(svcs) == 0 {
		ev := fmt.Sprintf("%q takımı hiçbir serviste ownerTeam/sreTeam olarak geçmiyor (Service Catalog). "+
			"Kullanıcıya söyle: katalogda takım ataması yapılmalı ya da başka bir takım adı denemeli.\n", team)
		emitGuidedStepResult(emit, nResolve, "resolve_team_services", ev, nil)
		return ev, fmt.Sprintf("servis kataloğu (takım: %s)", team), nil
	}
	emitGuidedStepResult(emit, nResolve, "resolve_team_services",
		fmt.Sprintf("%q takımına eşleşen servisler (%d):\n- %s\n", team, len(svcs), strings.Join(svcs, "\n- ")), nil)
	n := emitGuidedStep(emit, "top_error_services", fmt.Sprintf(`{"team":%s,"teamServices":%d}`, jsonStr(team), len(svcs)))
	rows, err := s.topErrorRows(ctx, from, to, svcs, topErrorRows)
	if err != nil {
		emitGuidedStepResult(emit, n, "top_error_services", "", err)
		return "", "", err
	}
	ev := renderTopErrorsTR(team+" takımının en hatalı servisleri", rows, rangeS, "servis")
	emitGuidedStepResult(emit, n, "top_error_services", ev, nil)
	route.TeamServices = errorRankNames(rows) // takip çipleri için sıralı
	if route.TeamDefault {                    // v0.10.2550 — kapsam kullanıcının takımından: model bunu söylesin
		ev = fmt.Sprintf("Kapsam: kullanıcının takım kapsamı (%s); soru filoyu açıkça istemedi. Filo geneli ayrı bir sonraki adım.\n", team) + ev
	}
	ev += s.rankTail(ctx, route, rows, team, from, to, rangeS) // v0.10.2550 — v2 sıralama tablosu (v1: "")
	return ev, fmt.Sprintf("takım: %s — servis hata sıralaması (service_summary_5m)", team), nil
}

// topErrorFollowups — SAF: ilk üç servisin operasyon çipi.
func topErrorFollowups(names []string) []string {
	var out []string
	for i, n := range names {
		if i >= 3 {
			break
		}
		out = append(out, n+" en hatalı operasyonları?")
	}
	return out
}
