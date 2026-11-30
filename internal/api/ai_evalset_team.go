package api

// ai_evalset_team.go — v0.10.2513 (operatör onayı): "servislerim" vakaları
// kurulumun GERÇEK takımıyla koşar.
//
// Sorun: dört tek turlu ajan vakası (userTeam + expect.servicesInScope) her
// üretim koşusunda atlanıyordu — fikstür takımı kurulumun kataloğunda servis
// sahibi değil (no_services). Karar: koşu bir gerçek takım kullanır.
//
//   - Koşu isteği "team" verirse vakalar o takımla koşar.
//   - Vermezse kurulumdan deterministik seçim: son 1 saatte (ajan vakalarının
//     penceresi, evalBindTargetSeam ile aynı) trafiği olan en az bir servisin
//     sahibi takımlardan EN ÇOK trafikli servise sahip olan; eşitlikte ada göre.
//     Uygun takım yoksa vakalar bunu söyleyen gerekçeyle atlanır.
//   - Takım ↔ servis sahipliği, "servislerim" kapsamının okuduğu AYNI kaynak:
//     servis kataloğu (ListServiceMetadata, ownerTeam VEYA sreTeam) + takım
//     takma adları; mcptools.TeamCatalogue / TeamServiceNames (ad eşleştirmesi yok).
//   - Beklentideki fikstür takımı adı ve bindService (fikstür takımının tek
//     sentetik servisi) koşucunun mevcut ikamesiyle (evalBindCase) gerçek
//     takıma ve onun trafikli servisine bağlanır; ikinci mekanizma yok.
//     Bağlanamayan beklenti vakayı adlı gerekçeyle atlatır, kaldırmaz.
//   - Koşu özeti ve .md raporu takımı ve otomatik seçilip seçilmediğini yazar.

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// evalRunTeamWindow — trafik penceresi (ajan vakalarının bağlama penceresi).
const evalRunTeamWindow = time.Hour

// evalRunSetup — koşu özetinin (ve CH summary blobunun) koşu seçimleri.
type evalRunSetup struct {
	// Team — "servislerim" vakalarının takımı ("" = seçilmedi / vaka yok).
	Team string `json:"team,omitempty"`
	// TeamAuto — takım kurulumdan otomatik seçildi (istekte yoktu).
	TeamAuto bool `json:"teamAuto,omitempty"`
	// TeamNote — takım seçilemediyse neden (vakaların atlama gerekçesi).
	TeamNote string `json:"teamNote,omitempty"`
	// Thinking — sohbet döngüsü vakalarının düşünme seçimi ("" = canlı davranış).
	Thinking string `json:"thinking,omitempty"`
}

// evalRunTeam — koşunun takım çözümü (başlangıçta bir kez; sonra değişmez).
type evalRunTeam struct {
	Team     string
	Auto     bool
	Services []string // takımın pencerede trafikli servisleri (ada göre)
	Reason   string   // Team boşsa: vakaların atlama gerekçesi
}

func (t evalRunTeam) source() string {
	if t.Auto {
		return "auto"
	}
	return "request"
}

// setup — özetin koşu seçimleri (alanlar başlangıçtan sonra değişmez).
func (j *evalJob) setup() evalRunSetup {
	return evalRunSetup{Team: j.team.Team, TeamAuto: j.team.Team != "" && j.team.Auto, TeamNote: j.team.Reason, Thinking: j.thinking}
}

// evalTeamCase — SAF: "servislerim" vakası (fikstür takımı + kapsam beklentisi).
func evalTeamCase(c evalCase) bool {
	return strings.TrimSpace(c.UserTeam) != "" && c.Expect.ServicesInScope
}

func evalTeamCaseCount(cases []evalCase) int {
	n := 0
	for _, c := range cases {
		if evalTeamCase(c) {
			n++
		}
	}
	return n
}

// evalRunTeamSourceSeam — takım kaynağı: takma adlar, servis kataloğu ve
// pencerede trafikli SAHİPLİ servisler (MV okuması, service_summary_5m). var: test dikişi.
var evalRunTeamSourceSeam = func(ctx context.Context, s *Server) (chstore.TeamAliases, map[string]chstore.ServiceMetadata, []string, error) {
	if s == nil || s.store == nil {
		return chstore.TeamAliases{}, nil, nil, errors.New("depo yok")
	}
	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	mds, err := s.store.ListServiceMetadata(qctx)
	if err != nil {
		return chstore.TeamAliases{}, nil, nil, err
	}
	ta := s.teamAliasesCtx(qctx)
	owned := make([]string, 0, len(mds))
	for svc, md := range mds {
		if strings.TrimSpace(md.OwnerTeam) != "" || strings.TrimSpace(md.SRETeam) != "" {
			owned = append(owned, svc)
		}
	}
	if len(owned) == 0 {
		return ta, mds, nil, nil
	}
	sort.Strings(owned)
	now := time.Now()
	rows, err := s.store.GetServicesAggFilteredIn(qctx, now.Add(-evalRunTeamWindow), now, "", owned, "", "", len(owned), 0)
	if err != nil {
		return ta, mds, nil, err
	}
	live := make([]string, 0, len(rows))
	for _, r := range rows {
		if r.SpanCount > 0 {
			live = append(live, r.Name)
		}
	}
	return ta, mds, live, nil
}

// evalTeamLiveServices — SAF: takımın (katalog sahipliği) trafikli servisleri, ada göre.
func evalTeamLiveServices(ta chstore.TeamAliases, mds map[string]chstore.ServiceMetadata, live map[string]bool, team string) []string {
	var out []string
	for _, svc := range mcptools.TeamServiceNames(ta, mds, team) {
		if live[svc] {
			out = append(out, svc)
		}
	}
	return out
}

func evalLiveSet(live []string) map[string]bool {
	m := make(map[string]bool, len(live))
	for _, s := range live {
		m[s] = true
	}
	return m
}

// evalNoTeamReason — otomatik seçimde uygun takım yoksa vakaların gerekçesi.
const evalNoTeamReason = "koşu takımı yok: kurulumda son 1 saatte trafiği olan servise sahip takım bulunamadı (istekte takım verilmedi)"

// evalPickRunTeam — SAF, deterministik: trafikli servisi en çok olan takım;
// eşitlikte ada göre (küçük önce). Uygun takım yoksa Reason dolu.
func evalPickRunTeam(ta chstore.TeamAliases, mds map[string]chstore.ServiceMetadata, live []string) evalRunTeam {
	set := evalLiveSet(live)
	best := evalRunTeam{Auto: true}
	for _, e := range mcptools.TeamCatalogue(ta, mds) {
		svcs := evalTeamLiveServices(ta, mds, set, e.Team)
		if len(svcs) == 0 {
			continue
		}
		if len(svcs) > len(best.Services) || (len(svcs) == len(best.Services) && e.Team < best.Team) {
			best.Team, best.Services = e.Team, svcs
		}
	}
	if best.Team == "" {
		best.Reason = evalNoTeamReason
	}
	return best
}

// evalResolveRunTeam — koşunun takımı: istekteki takım ya da otomatik seçim.
func (s *Server) evalResolveRunTeam(ctx context.Context, requested string) evalRunTeam {
	ta, mds, live, err := evalRunTeamSourceSeam(ctx, s)
	if requested != "" {
		t := evalRunTeam{Team: requested}
		if err == nil {
			t.Services = evalTeamLiveServices(ta, mds, evalLiveSet(live), requested)
		}
		return t
	}
	if err != nil {
		return evalRunTeam{Auto: true, Reason: "koşu takımı seçilemedi: takım kataloğu okunamadı (" + err.Error() + ")"}
	}
	return evalPickRunTeam(ta, mds, live)
}

// evalTeamBindCase — SAF: vakanın fikstür takımı koşu takımına bağlanır
// (soru + mustContain / keyFacts / knownEntities: evalBindCase ikamesi).
func evalTeamBindCase(c evalCase, team string) evalCase {
	if !evalTeamCase(c) || team == "" {
		return c
	}
	c = evalBindCase(c, c.UserTeam, team)
	c.UserTeam = team
	return c
}

// evalTeamMapCase — SAF: "servislerim" vakasının koşu takımına eşlenmesi.
// Dönüş: eşlenen vaka, bindService'in bağlandığı servis ("" = bağlama yok) ve
// atlama gerekçesi ("" = koşar). bindService takımın trafikli servisiyse
// aynen kalır; değilse takımın ilk (ada göre) trafikli servisine bağlanır.
func evalTeamMapCase(c evalCase, t evalRunTeam) (evalCase, string, string) {
	if t.Team == "" {
		reason := t.Reason
		if reason == "" {
			reason = evalNoTeamReason
		}
		return c, "", reason
	}
	c = evalTeamBindCase(c, t.Team)
	if c.BindService == "" || evalNameIn(c.BindService, t.Services) {
		return c, "", ""
	}
	if len(t.Services) == 0 {
		return c, "", fmt.Sprintf("beklenti eşlenemedi: bindService %q takım %q'nin servisine bağlanamadı — takımın son 1 saatte trafikli servisi yok", c.BindService, t.Team)
	}
	to := t.Services[0]
	return evalBindCase(c, c.BindService, to), to, ""
}

// evalRunSetupLines — SAF: .md raporunun koşu seçimi satırları. always=false
// (akıcılık raporu, döngü-önce karnesi): yalnız seçim varsa — varsayılan koşunun
// raporu bayt aynı kalır (TestEvalFluencyReportGoldenUnchanged).
func evalRunSetupLines(run evalRunSummary, always bool) string {
	var b strings.Builder
	switch {
	case run.Team != "" && run.TeamAuto:
		fmt.Fprintf(&b, "- Servislerim takımı: %s (otomatik seçildi: son 1 saatte en çok trafikli servise sahip takım)\n", evalMdCell(run.Team))
	case run.Team != "":
		fmt.Fprintf(&b, "- Servislerim takımı: %s (istekte verildi)\n", evalMdCell(run.Team))
	case run.TeamNote != "":
		fmt.Fprintf(&b, "- Servislerim takımı: yok — %s\n", evalMdCell(run.TeamNote))
	}
	if always || run.Thinking != "" {
		fmt.Fprintf(&b, "- Düşünme (sohbet döngüsü vakaları): %s\n", evalThinkingLabel(run.Thinking))
	}
	return b.String()
}

// evalThinkingLabel — SAF: koşunun düşünme seçiminin rapor metni.
func evalThinkingLabel(m string) string {
	switch m {
	case copilot.ThinkModeOn:
		return "açık (koşu seçimi)"
	case copilot.ThinkModeOff:
		return "kapalı (koşu seçimi)"
	}
	return "canlı davranış"
}
