package api

// chat_team_state.go — konuşmanın takımı (yalnız v2). Takım karttan seçilse ya
// da yazıyla söylense bile takım okumaları yalnız hesabın takımına bakıyor,
// sonraki turda "hangi takımdasın?" yeniden soruluyordu.
//
// Öncelik: modelin araca yazdığı açık takım > bu turda yazılan > yeni seçilen
// kart > konuşmanın takımı > hesabın takımı. Takım yalnız bir süzgeçtir, yetki
// vermez; katalogda olmayan ad saklanmaz.

import (
	"context"
	"regexp"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// Takımın yanındaki sözcükler (NormTeamName katlamasıyla: ı → i).
var (
	teamAfterRe  = regexp.MustCompile(`^['’\s]*(?:(?:takim|ekib|ekip|team)\p{L}*|servisler\p{L}*|services)`)
	teamBeforeRe = regexp.MustCompile(`(?:^|[^\p{L}])(?:takimim|ekibim|takim|ekip|my team(?: is)?)\s*[:=]?\s*$`)
)

// typedTeam — SAF: soruda yazılan takımın katalog adı ve kullanıcının onu
// kendi takımı diye söyleyip söylemediği. Yalnız takım sözcüğünün bitişiğindeki
// ad ya da çıplak ad sayılır ("payments servisi" takım değildir); iki takım
// yazıldıysa hiçbiri seçilmez.
func typedTeam(q string, teams, services []string, asked bool) (team string, own bool) {
	t := extractTeamEntity(q, teams)
	if t == "" {
		return "", false
	}
	folded, ft := chstore.NormTeamName(q), chstore.NormTeamName(t)
	i := indexBounded(folded, ft)
	if i < 0 { // "sy xyz" ↔ "SY-XYZ"
		if strings.Join(nameTokens(folded), " ") == strings.Join(nameTokens(ft), " ") {
			return t, asked
		}
		return "", false
	}
	rest := make([]string, 0, len(teams))
	for _, x := range teams {
		if chstore.NormTeamName(x) != ft {
			rest = append(rest, x)
		}
	}
	before, after := folded[:i], folded[i+len(ft):]
	if other := extractTeamEntity(before+" "+after, rest); other != "" && hasTeamWord(guidedTokens(normalizeGuidedMsg(q))) {
		return "", false
	}
	if isBareTeamAsk(q, t) {
		if !asked && canonicalIn(services, t) != "" {
			return "", false // aynı adda servis var
		}
		return t, asked
	}
	if teamBeforeRe.MatchString(before) {
		return t, true
	}
	if teamAfterRe.MatchString(after) {
		return t, strings.Contains(after, "takimindayim") || strings.Contains(after, "ekibindeyim") || strings.Contains(after, "takimindayiz")
	}
	return "", false
}

// teamTurn — SAF: bu turun takımı ve konuşmada saklanacak hâli.
type teamTurn struct {
	Question        string
	Pick            string // kartta / ekranda seçili takım (context.userTeam)
	Teams, Services []string
	Asked           bool // önceki cevap takımı sordu
}

// resolveTeamTurn — SAF. Kart her istekte aynı adı yollar: yazıyla söylenen
// takımı ancak DEĞİŞEN seçim ezer. Başka bir takımı soran kullanıcı o takımın
// üyesi olmaz: "takımımın …" derken konuşmanın takımı onun kendi sözü değilse
// daha önce kendi takımı dediğine (MyTeam), o da yoksa seçime / hesaba dönülür
// (fallback konuşmanın takımıdır).
func resolveTeamTurn(c ChatContext, in teamTurn) (next ChatContext, team, fallback string) {
	if len(in.Teams) == 0 { // katalog okunamadı: seçim aynen kullanılır, saklanmaz
		return c, in.Pick, ""
	}
	if c.Team != "" {
		if c.Team = canonicalTeam(in.Teams, c.Team); c.Team == "" {
			c.TeamOwn = false
		}
	}
	mine := canonicalTeam(in.Teams, c.MyTeam)
	if c.TeamOwn {
		mine = c.Team
	}
	pick := canonicalTeam(in.Teams, in.Pick)
	typed, own := typedTeam(in.Question, in.Teams, in.Services, in.Asked)
	switch {
	case typed != "":
		c.Team, c.TeamOwn = typed, own || typed == mine
	case pick != "" && pick != c.TeamPick:
		c.Team, c.TeamOwn = pick, true
	case pick == "" && c.TeamPick != "" && c.Team == c.TeamPick: // seçim kaldırıldı
		c.Team, c.TeamOwn = "", false
	}
	switch {
	case pick != "" && pick != c.TeamPick: // başka takım sorulurken kart değişti
		mine = pick
	case pick == "" && c.TeamPick != "" && mine == c.TeamPick:
		mine = ""
	}
	if c.MyTeam = mine; c.TeamOwn || mine == c.Team { // yalnız konuşmanın takımından farklıysa ayrıca saklanır
		c.MyTeam = ""
	}
	c.TeamPick = pick
	if typed == "" && !c.TeamOwn && c.Team != "" && hasTeamSelfSignal(guidedTokens(normalizeGuidedMsg(in.Question))) {
		if c.MyTeam != "" {
			c.Team, c.TeamOwn, c.MyTeam = c.MyTeam, true, ""
			return c, c.Team, ""
		}
		return c, pick, c.Team
	}
	if c.Team == "" {
		return c, in.Pick, "" // katalogda olmayan seçim: kapsam çözümü "servisi yok" der
	}
	return c, c.Team, ""
}

func canonicalTeam(teams []string, v string) string {
	n := chstore.NormTeamName(v)
	if n == "" {
		return ""
	}
	for _, t := range teams {
		if chstore.NormTeamName(t) == n {
			return t
		}
	}
	return ""
}

// lastAssistantAskedTeam — SAF: kullanıcının cevapladığı mesaj takımı sordu mu.
func lastAssistantAskedTeam(msgs []copilot.ChatMessage) bool {
	return strings.Contains(strings.ToLower(lastAssistantText(msgs)), copilot.ChatUserScopeAskMarker)
}

// chatTeamScope — turun kullanıcı kapsamı. Durum kapalıyken (stt nil) seçim
// aynen kullanılır; değerlendirme fikstürü her şeyi ezer.
func (s *Server) chatTeamScope(ctx context.Context, req *chatRequest, stt *chatStateTurn, fixture string) userScope {
	escape := requestScopeEscape(req.Context.Scope, req.Context.Command)
	pick := requestUserTeam(req.Context.UserTeam)
	if fixture != "" {
		return s.resolveUserScope(ctx, escape, fixture)
	}
	if stt == nil {
		return s.resolveUserScope(ctx, escape, pick)
	}
	next, team, fallback := resolveTeamTurn(stt.st.ctx, teamTurn{Question: stt.question, Pick: pick,
		Teams: s.guidedTeamNames(ctx), Services: stt.svcNames, Asked: lastAssistantAskedTeam(req.Messages)})
	if !chatContextEqual(stt.st.ctx, next) {
		stt.st.ctx, stt.st.dirty = next, true
	}
	us := s.resolveUserScope(ctx, escape, team)
	if us.Unscoped && fallback != "" && (us.Reason == scopeReasonNoTeam || us.Reason == scopeReasonNoIdentity) {
		us = s.resolveUserScope(ctx, escape, fallback)
	}
	return us
}

// scopedTeamName — SAF: turun takım kapsamı ("" = yok ya da v1).
func scopedTeamName(ctx context.Context) string {
	p := v2LoopPlanFrom(ctx)
	if p == nil || p.Scope.Unscoped || p.Scope.Reason != scopeReasonTeam {
		return ""
	}
	return p.Scope.Team
}

// ownTeam — "takımım" demetinin takımı ve servisleri.
type ownTeam struct {
	Name, Display, Axis string
	Services            []string
	Trimmed             int
	LogValues           []string // takım etiketinin log yazımları
	FromAccount         bool
}

// readOwnTeamServices — takımın servisleri, katalog yazımı ve ekseni.
func (s *Server) readOwnTeamServices(ctx context.Context, t *ownTeam) error {
	if teamBundleReadsSeam != nil { // yalnız test
		r := *teamBundleReadsSeam
		svcs, trimmed, err := r.Names(ctx, t.Name)
		t.Services, t.Trimmed, t.Display = svcs, trimmed, t.Name
		if r.Axis != nil {
			t.Axis = r.Axis(ctx, t.Name)
		}
		return err
	}
	mds, err := s.store.ListServiceMetadata(ctx)
	if err != nil {
		return err
	}
	ta := s.teamAliasesCtx(ctx)
	t.Services = servicesForUserTeam(ta, mds, t.Name)
	if len(t.Services) > maxTeamServices {
		t.Trimmed = len(t.Services) - maxTeamServices
		t.Services = t.Services[:maxTeamServices]
	}
	// Yazım KATALOGDAN: kullanıcı kaydında "sy" yazıyor olabilir, katalogda
	// "SY"; iki yazım iki ayrı takım gibi okunur.
	t.Display, t.Axis, t.LogValues = mcptools.TeamDisplayName(ta, mds, t.Name), teamExceptionsAxis(ta, mds, t.Name), teamLogLabelValues(ta, mds, t.Name)
	return nil
}
