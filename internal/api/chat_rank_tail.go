package api

// chat_rank_tail.go — v0.10.2550 (operatör 2026-12-04, prod cevabı): "en
// sorunlu / en hatalı servisler" sıralama cevabında SAYILARI SUNUCU YAZAR, ve
// takım kapsamlı kullanıcıda sıralama varsayılan olarak takımın servisleri
// üzerinden yapılır.
//
// 1) Sıralama tablosu (yalnız v2). Döngü-önce turda soru top_errors
//    (breakdown=services) aracıyla gelir; aracın sardığı guided rotalar
//    (guidedTopErrorServices / guidedTeamTopErrors / guidedMyTopErrors) hata
//    sayısına göre ilk 10 servisi okur (service_summary_5m). v0.10.2543'ün
//    sunucu eki mekanizmasıyla (route.AnswerTail; chat_loopfirst_tail.go)
//    cevabın arkasına kısa bir tablo girer: servis · hata oranı · hata · istek
//    · p99; oranına göre ilk rankTailRateN ve, farklıysa, hata sayısında öne
//    çıkan ilk rankTailCountN; yalnız sapan değer kalın (hata oranı ≥ %1 —
//    ürünün errorTone eşiği; en çok hata veren servisin hata sayısı); "+N
//    servis daha" ve Servisler sayfası linki. p99 aynı servislerin RED
//    okumasından (mcptools.ReadTeamServicesRED — takım tablosunun okuması,
//    service_summary_5m; yeni sorgu yok). Modele tablo değil kısa hâli
//    (TailBrief: sunucunun olguları + "TEKRAR YAZMA" KURAL'ı) gider; model
//    1–2 cümle yorum yazar. Model hata verse de tablo çıkar (failAnswer).
//    cosre_v2 kapalıyken (v1) rota kanıtı ve cevabı bayt aynı: ek kurulmaz.
//
// 2) Takım kapsamı (yalnız v2 döngü-önce). Kök neden: kullanıcı kapsamı araç
//    argümanına applyUserScope ile iner ve yalnız şeması `services` dizisi
//    alan araca konur; top_errors şeması ne `services` ne `team` alır, ve
//    breakdown=services rotası (guidedTopErrorServices) süzgeçsiz filo
//    sorgusudur. Kapsamlı kullanıcının "en sorunlu servisler" sorusu bu yüzden
//    sessizce filo genelinden cevaplanıyordu. Şimdi lfRun (rankScopeRoute)
//    kapsam "team" iken servissiz top_errors'ı adı geçen takım rotasına
//    (guidedTeamTopErrors — "X takımının en hatalı servisleri" ile aynı okuma)
//    çevirir; şema ve katalog değişmez. Kullanıcı açıkça "tüm servisler / tüm
//    filo / filo geneli" derse (setClearPhrases) filo kalır. Cevap kapsamı
//    söyler (tablo başlığı + modele giden olgu) ve ilk öneri "Tüm filoda en
//    hatalı servisler?" olur.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	// rankTailRateN — oranına göre gösterilen servis.
	rankTailRateN = 5
	// rankTailCountN — hata sayısında öne çıkan aday (oran listesinde yoksa eklenir).
	rankTailCountN = 3
	// rankFleetAsk — takım kapsamlı sıralamanın filo önerisi (setClearPhrases'tan "tüm filo" taşır).
	rankFleetAsk = "Tüm servislerde en hatalı servisler?"
	// rankSuggestMax — sıralama cevabının öneri tavanı.
	rankSuggestMax = 3
)

// rankRow — tablonun bir satırı.
type rankRow struct {
	Name   string
	Errors uint64
	Spans  uint64
	Rate   float64 // yüzde (hata / istek)
	P99    float64
	HasP99 bool
}

// rankTailView — renderRankTailTR girdisi (SAF).
type rankTailView struct {
	Team        string // "" = tüm filo
	TeamDefault bool   // takım, kullanıcının kapsamından (soru takım demedi)
	RangeS      int64
	// Window — okunan pencerenin etiketi (kullanıcının diliminde): bitişi
	// şimdiye yakınsa "son 4 saat", geçmişteyse "03.12 18:37 → 03.12 22:37".
	// "" = fmtRangeTR(RangeS).
	Window       string
	Rows         []rankRow // okuma sırası: hata sayısı azalan
	ServicesHref string
	loc          *time.Location // modele giden pencerenin dilim adı (nil = kurulum dilimi)
}

// rankRowsOf — SAF: hata sıralaması + RED → satırlar (okuma sırası korunur).
func rankRowsOf(ranked []chstore.ErrorRank, red []chstore.ServiceSummary) []rankRow {
	by := make(map[string]chstore.ServiceSummary, len(red))
	for _, r := range red {
		by[r.Name] = r
	}
	out := make([]rankRow, 0, len(ranked))
	for _, r := range ranked {
		row := rankRow{Name: r.Name, Errors: r.Errors, Spans: r.Spans}
		if r.Spans > 0 {
			row.Rate = float64(r.Errors) / float64(r.Spans) * 100
		}
		if s, ok := by[r.Name]; ok && s.P99Ms > 0 {
			row.P99, row.HasP99 = s.P99Ms, true
		}
		out = append(out, row)
	}
	return out
}

// trThousands — SAF: kullanıcının okuduğu Türkçe sayı ("5.234"; ondalık: trDec).
// fmtThousands (inbox.go) İngilizce ayraçla başka yüzeyleri besler; o değişmez.
func trThousands(n uint64) string { return strings.ReplaceAll(fmtThousands(n), ",", ".") }

// rankPick — SAF: oranına göre ilk n ve listede olmayan hata sayısı
// liderleri (okuma sırasındaki ilk m). Sıra: oran azalan (eşitlikte hata).
func rankPick(rows []rankRow, n, m int) (byRate, byCount []rankRow) {
	sorted := append([]rankRow(nil), rows...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Rate != sorted[j].Rate {
			return sorted[i].Rate > sorted[j].Rate
		}
		return sorted[i].Errors > sorted[j].Errors
	})
	if len(sorted) > n {
		sorted = sorted[:n]
	}
	in := make(map[string]bool, len(sorted))
	for _, r := range sorted {
		in[r.Name] = true
	}
	for i, r := range rows {
		if i >= m {
			break
		}
		if !in[r.Name] {
			byCount = append(byCount, r)
		}
	}
	return sorted, byCount
}

// windowTR — SAF: pencere etiketi.
func (v rankTailView) windowTR() string {
	if v.Window != "" {
		return v.Window
	}
	return fmtRangeTR(v.RangeS)
}

// rankScopeTR — SAF: kapsamın insan metni.
func rankScopeTR(v rankTailView) string {
	if v.Team == "" {
		return "tüm servisler"
	}
	s := v.Team + " takımının servisleri"
	if v.TeamDefault {
		s += " (takım kapsamın)"
	}
	return s
}

// renderRankTailTR — SAF (tablo testli): sunucu eki; başında "\n\n". Satır yoksa "".
func renderRankTailTR(v rankTailView) string {
	if len(v.Rows) == 0 {
		return ""
	}
	byRate, byCount := rankPick(v.Rows, rankTailRateN, rankTailCountN)
	var maxErr uint64
	for _, r := range v.Rows {
		if r.Errors > maxErr {
			maxErr = r.Errors
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\n\n**En çok hata veren servisler** — %s, %s; hata sayısına göre ilk %d servis içinde hata oranına göre:\n\n",
		mdCell(rankScopeTR(v)), v.windowTR(), len(v.Rows))
	b.WriteString("| Servis | Hata oranı | Hata | İstek | p99 |\n| --- | ---: | ---: | ---: | ---: |\n")
	row := func(r rankRow) {
		rate := teamOverviewEmph(r.Rate >= teamErrTonePct, "%"+trDec(r.Rate, 2))
		errs := teamOverviewEmph(maxErr > 0 && r.Errors == maxErr, trThousands(r.Errors))
		p99 := "—"
		if r.HasP99 {
			p99 = fmt.Sprintf("%.0f ms", r.P99)
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", mdCell(r.Name), rate, errs, trThousands(r.Spans), p99)
	}
	for _, r := range byRate {
		row(r)
	}
	for _, r := range byCount {
		row(r)
	}
	b.WriteString("\n")
	if len(byCount) > 0 {
		names := make([]string, len(byCount))
		for i, r := range byCount {
			names[i] = mdCell(r.Name)
		}
		fmt.Fprintf(&b, "_Hata sayısında öne çıktığı için eklendi: %s._\n\n", strings.Join(names, ", "))
	}
	more := len(v.Rows) - len(byRate) - len(byCount)
	link := "[Servisler](/services)"
	if v.ServicesHref != "" {
		link = fmt.Sprintf("[Servisler · %s](%s)", mdCell(v.Team), v.ServicesHref)
	}
	if more > 0 {
		fmt.Fprintf(&b, "+%d servis daha bu sıralamada. Tümü: %s", more, link)
	} else {
		b.WriteString("Tümü: " + link)
	}
	return b.String()
}

// rankTailNoteTR — SAF: kanıttaki KURAL (guided v2'de kanıtta; döngü-önce turda TailBrief'e taşınır).
func rankTailNoteTR(v rankTailView) string {
	return fmt.Sprintf("SUNUCU EKİ (cevabın ALTINA deterministik eklenir, sen YAZMA): %s için sıralama tablosu "+
		"(servis · hata oranı · hata · istek · p99). Tabloyu ve satırlarını TEKRAR YAZMA; yalnız 1–2 cümle yorum yaz "+
		"ve kapsamı (%s) söyle.\n", rankScopeTR(v), rankScopeTR(v))
}

// rankTailBriefTR — SAF: modele giden olgular (düz metin).
func rankTailBriefTR(v rankTailView) string {
	byRate, _ := rankPick(v.Rows, 1, 0)
	parts := []string{"kapsam: " + rankScopeTR(v), "pencere: " + withZoneTR(v.windowTR(), v.loc)}
	if len(byRate) == 1 {
		r := byRate[0]
		parts = append(parts, fmt.Sprintf("oranca en kötü: %s %%%s (%s hata / %s istek)", r.Name, trDec(r.Rate, 2), trThousands(r.Errors), trThousands(r.Spans)))
	}
	if len(v.Rows) > 0 {
		r := v.Rows[0]
		parts = append(parts, fmt.Sprintf("hata sayısında ilk: %s %s hata (%%%s)", r.Name, trThousands(r.Errors), trDec(r.Rate, 2)))
	}
	return "Sıralama (sunucu hesabı): " + strings.Join(parts, " · ") + ".\n"
}

// rankTail — v2'de sıralama rotasının sunucu ekini kurar: RED okuması (p99),
// route.AnswerTail / TailBrief; kanıta eklenecek KURAL'ı döndürür. v1'de ya
// da satır yokken "" (rota bayt aynı).
func (s *Server) rankTail(ctx context.Context, route *guidedRoute, ranked []chstore.ErrorRank, team string, from, to time.Time, rangeS int64) string {
	if !cosreV2Marked(ctx) || len(ranked) == 0 {
		return ""
	}
	reads := s.teamReads()
	names := errorRankNames(ranked)
	var red []chstore.ServiceSummary
	if reads.RED != nil {
		red, _ = reads.RED(ctx, names, from, to) // okunamazsa p99 "—"
	}
	loc := chatLoc(ctx)
	v := rankTailView{Team: team, TeamDefault: route.TeamDefault, RangeS: rangeS, Rows: rankRowsOf(ranked, red), loc: loc,
		Window: pastWindowLabelTR(rangeS, to.UnixMilli(), time.Now(), loc)} // geçmişte biten pencere "son N" yazılmaz
	if team != "" && reads.Axis != nil {
		v.ServicesHref, _ = teamServicesPageHref(team, reads.Axis(ctx, team))
	}
	route.AnswerTail = renderRankTailTR(v)
	note := rankTailNoteTR(v)
	route.TailBrief, route.tailEvNote = rankTailBriefTR(v)+note, note
	return note
}

// topErrorRows — hata sıralaması okuması (testte teamBundleReadsSeam.Top).
func (s *Server) topErrorRows(ctx context.Context, from, to time.Time, svcs []string, limit int) ([]chstore.ErrorRank, error) {
	if teamBundleReadsSeam != nil && teamBundleReadsSeam.Top != nil {
		return teamBundleReadsSeam.Top(ctx, from, to, svcs, limit)
	}
	return s.store.TopErrorServices(ctx, from, to, svcs, limit)
}

// rankScopeRoute — SAF: döngü-önce top_errors (servissiz, breakdown=services)
// rotası kullanıcının takım kapsamıyla. Kapsam "team" değilse, takım boşsa ya
// da kullanıcı açıkça filoyu istediyse (fleet) rota aynen.
func rankScopeRoute(route guidedRoute, u userScope, fleet bool) guidedRoute {
	if route.Intent != guidedTopErrorServices || fleet || u.Unscoped || u.Reason != scopeReasonTeam || strings.TrimSpace(u.Team) == "" {
		return route
	}
	route.Intent, route.Team, route.TeamDefault = guidedTeamTopErrors, strings.TrimSpace(u.Team), true
	return route
}

// rankSuggestions — SAF: sıralama rotasının metin önerileri (guidedSuggestions
// dalı): takım kapsamı varsayılan geldiyse önce filo önerisi; en çok rankSuggestMax.
func rankSuggestions(route guidedRoute, base []string) []string {
	if !route.TeamDefault {
		return base
	}
	out := append([]string{rankFleetAsk}, base...)
	if len(out) > rankSuggestMax {
		out = out[:rankSuggestMax]
	}
	return out
}
