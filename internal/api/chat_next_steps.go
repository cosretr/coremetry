package api

// chat_next_steps.go — v0.10.2501 (operatör 2026-11-29: "sohbet havasında
// alıcı bir konuşma"): döngü-önce cevabın altındaki SONRAKİ ADIM çipleri.
//
// Cevaptan sonra en çok üç tıklanabilir takip sorusu. Çipleri SUNUCU üretir,
// deterministik olarak: bu alışverişte yürüyen araçlardan ve konuşma
// durumundan (servis, trace). Ek model çağrısı yok; modelin yazdığı çip yok.
//
// Yeni bileşen ailesi yok: çipler mevcut `answer.followups` kanalından gider
// (chatFollowup; v2 akışında data-followups, önyüzde FollowupChips). Tık,
// çipin sorusunu bir sonraki tur olarak gönderir. Tür (Kind) kuralın
// kimliğidir; önyüz aynı kimlikle etiketi ve soruyu TR / EN kataloğundan
// çizer (components/ai/nextStepChip.ts), Subject yer tutucuyu doldurur.
//
// Kural: tetikleyici, alışverişte EN SON yürüyen veri aracının alanıdır
// (nextStepRows). Satırdaki adaylar sırayla denenir; şu adaylar düşer:
// cevaplayacak aracı bu alışverişte zaten yürümüş olan, öznesi (servis /
// trace) konuşma durumunda bulunmayan, daha önce sorulmuş ya da ≥ 0,8 benzer
// olan (dedupFollowupsAsked). En çok üç çip.
//
// Mevcut çiplerle ilişki: döngü-önce cevap, sarılan guided rotanın adım
// çiplerini zaten taşıyordu (v0.10.2497, lfTurn.decorate). Ayar açıkken soru
// çipleri bu dosyanın kurallarından gelir (önce), boş kalan yer mevcut metin
// çipleriyle dolar; toplam soru çipi üçü geçmez. Soru olmayan çipler (aksiyon,
// bağlantı, seçici, açıklama, "daha uzun bekle") aynen kalır.
//
// Ayar `cosre_conversation.followUps`, varsayılan AÇIK. Kapalıyken toplayıcı
// nil'dir: cevap olayı ve akış bayt aynı (bu dosyadan hiçbir çip gelmez).

import (
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// Kural kimlikleri (chatFollowup.Kind; önyüz kataloğu aynı adları okur).
const (
	nsCompareYesterday = "next_compare_yesterday"
	nsFailingTraces    = "next_failing_traces"
	nsDependencies     = "next_dependencies"
	nsErrorLogs        = "next_error_logs"
	nsDeploys          = "next_deploys"
	nsProblems         = "next_problems"
	nsTopErrors        = "next_top_errors"
	nsTeamTopErrors    = "next_team_top_errors"
	nsTraceLogs        = "next_trace_logs"
	// Servis dışı özne (chat_focus.go) — konuşulan şeyin takibi.
	nsQueueErrors    = "next_queue_errors"
	nsDBQueries      = "next_db_queries"
	nsExternalTraces = "next_external_traces"
	nsExceptionWhere = "next_exception_where"
)

// nextStepMax — cevap başına en çok soru çipi.
const nextStepMax = 3

// nextStepSubject — şablonun yer tutucusu (önyüz kataloğundaki "{subject}").
const nextStepSubject = "{subject}"

// Özne türleri.
const (
	nsSubjectService = "service"
	nsSubjectTrace   = "trace"
	nsSubjectFocus   = "focus"
	nsSubjectTeam    = "team"
	nsSubjectNone    = ""
)

// nextStepRule — bir çip kuralı. Label görünen kısa metin, Ask gönderilen
// soru (yer tutuculu). Tool: soruyu cevaplayacak döngü-önce aracı; bu
// alışverişte yürüdüyse çip önerilmez.
type nextStepRule struct {
	Kind    string
	Label   string
	Ask     string
	Tool    string
	Subject string
}

// nextStepRules — kural kataloğu (TR metinler; EN karşılıkları önyüz
// kataloğunda, eşitliği TestNextStepCatalogInSync pinler).
var nextStepRules = map[string]nextStepRule{
	nsCompareYesterday: {nsCompareYesterday, "Dünle kıyasla", "{subject} bugün düne göre nasıl?", mcptools.LFCompareWindowsName, nsSubjectService},
	nsFailingTraces:    {nsFailingTraces, "Hatalı trace'leri göster", "{subject} hatalı trace'lerini göster", mcptools.FindTracesName, nsSubjectService},
	nsDependencies:     {nsDependencies, "Bağımlılıklara bak", "{subject} bağımlılıklarına bak", mcptools.LFDependenciesName, nsSubjectService},
	nsErrorLogs:        {nsErrorLogs, "Hata loglarına bak", "{subject} hata loglarına bak", mcptools.SearchLogsV2Name, nsSubjectService},
	nsDeploys:          {nsDeploys, "Son deploy'lara bak", "{subject} son deploy'larına bak", mcptools.LFCompareWindowsName, nsSubjectService},
	nsProblems:         {nsProblems, "Açık problemler", "{subject} açık problemlerini göster", mcptools.LFProblemsName, nsSubjectService},
	nsTopErrors:        {nsTopErrors, "En çok hata verenler", "en çok hata veren servisler hangileri?", mcptools.LFTopErrorsName, nsSubjectNone},
	nsTeamTopErrors:    {nsTeamTopErrors, "En çok hata verenler", "{subject} takımının en çok hata veren servisleri hangileri?", mcptools.LFTopErrorsName, nsSubjectTeam},
	nsTraceLogs:        {nsTraceLogs, "Bu trace'in logları", "{subject} trace'inin loglarını göster", mcptools.SearchLogsV2Name, nsSubjectTrace},
	nsQueueErrors:      {nsQueueErrors, "Bu kuyruğun hataları", "{subject} kuyruğunda hata veren tüketici var mı?", mcptools.FindTracesName, nsSubjectFocus},
	nsDBQueries:        {nsDBQueries, "En yavaş sorgular", "{subject} veritabanının en yavaş sorguları hangileri?", mcptools.SearchLogsV2Name, nsSubjectFocus},
	nsExternalTraces:   {nsExternalTraces, "Bu hedefe giden hatalı çağrılar", "{subject} adresine giden hatalı çağrıların trace'lerini göster", mcptools.FindTracesName, nsSubjectFocus},
	nsExceptionWhere:   {nsExceptionWhere, "Hatanın görüldüğü yerler", "{subject} hatası hangi operasyonlarda görülüyor?", mcptools.LFTopErrorsName, nsSubjectFocus},
}

// focusSteps — taşınan öznenin çipi; satırın adaylarından önce gelir.
var focusSteps = map[string]string{focusQueue: nsQueueErrors, focusDatabase: nsDBQueries, focusExternal: nsExternalTraces, focusException: nsExceptionWhere}

// Tetikleyici alanlar.
const (
	nsRowHealth   = "health"
	nsRowTeam     = "team"
	nsRowErrors   = "errors"
	nsRowProblems = "problems"
	nsRowTraces   = "traces"
	nsRowTrace    = "trace"
	nsRowLogs     = "logs"
	nsRowMetrics  = "metrics"
	nsRowChanges  = "changes"
	nsRowTopology = "topology"
)

// nextStepRows — tetikleyici alan → adaylar, öncelik sırasıyla.
var nextStepRows = map[string][]string{
	nsRowHealth:   {nsCompareYesterday, nsFailingTraces, nsDependencies},
	nsRowTeam:     {nsTeamTopErrors, nsTopErrors, nsProblems},
	nsRowErrors:   {nsFailingTraces, nsErrorLogs, nsDeploys},
	nsRowProblems: {nsErrorLogs, nsDeploys, nsDependencies},
	nsRowTraces:   {nsTraceLogs, nsErrorLogs, nsDependencies},
	nsRowTrace:    {nsTraceLogs, nsDependencies, nsCompareYesterday},
	nsRowLogs:     {nsFailingTraces, nsDeploys, nsProblems},
	nsRowMetrics:  {nsCompareYesterday, nsDeploys, nsProblems},
	nsRowChanges:  {nsFailingTraces, nsErrorLogs, nsProblems},
	nsRowTopology: {nsFailingTraces, nsProblems, nsCompareYesterday},
}

// nextStepRowByTool — döngü-önce aracı → tetikleyici alan.
var nextStepRowByTool = map[string]string{
	mcptools.LFServiceHealthName:  nsRowHealth,
	mcptools.LFTeamOverviewName:   nsRowTeam,
	mcptools.LFTopErrorsName:      nsRowErrors,
	mcptools.LFProblemsName:       nsRowProblems,
	mcptools.FindTracesName:       nsRowTraces,
	mcptools.ExplainTraceName:     nsRowTrace,
	mcptools.SearchLogsV2Name:     nsRowLogs,
	mcptools.LFMetricChartName:    nsRowMetrics,
	mcptools.LFCompareWindowsName: nsRowChanges,
	mcptools.LFDependenciesName:   nsRowTopology,
	// İstisna araçları: açık problem değil hata satırı.
	"list_exception_groups": nsRowErrors,
	"get_exception_samples": nsRowErrors,
}

// nextStepRowBySkill — uzman aracın skill'i → tetikleyici alan (skill kipi
// açıkken evrene giren araçlar). Bilgi araması çip üretmez.
var nextStepRowBySkill = map[string]string{
	mcptools.SkillHealth: nsRowHealth, mcptools.SkillTraces: nsRowTraces, mcptools.SkillLogs: nsRowLogs,
	mcptools.SkillMetrics: nsRowMetrics, mcptools.SkillChanges: nsRowChanges, mcptools.SkillTopology: nsRowTopology,
	mcptools.SkillProblems: nsRowProblems,
}

// nextStepRowOf — SAF: aracın tetikleyici alanı ("" = çip üretmeyen araç:
// resolve_entity, bilgi araması, yardımcılar, dış araçlar).
func nextStepRowOf(tool string) string {
	if r := nextStepRowByTool[tool]; r != "" {
		return r
	}
	if mcptools.IsSkillExtra(tool) {
		return nextStepRowBySkill[mcptools.SkillChatHome(tool)]
	}
	return ""
}

// nextStepIn — kuralların SAF girdisi.
type nextStepIn struct {
	Called  []string // bu alışverişte başarıyla yürüyen araçlar, sırayla
	Service string   // konuşma durumundaki servis
	Team    string   // konuşmanın takımı
	Trace   string   // konuşma durumundaki trace kimliği
	Asked   []string // konuşmadaki kullanıcı metinleri
	Focus   *chatFocus
	Prior   []string // önceki turda başarıyla yürüyen araçlar
}

// nextStepChips — SAF: cevabın sonraki adım çipleri (en çok üç; yoksa nil).
func nextStepChips(in nextStepIn) []chatFollowup {
	row := ""
	called := make(map[string]bool, len(in.Called))
	for i := len(in.Called) - 1; i >= 0; i-- {
		called[in.Called[i]] = true
		if row == "" {
			row = nextStepRowOf(in.Called[i])
		}
	}
	if row == "" {
		return nil
	}
	svc, trace := strings.TrimSpace(in.Service), strings.ToLower(strings.TrimSpace(in.Trace))
	if !fuServiceRe.MatchString(svc) {
		svc = ""
	}
	if !isHex32(trace) {
		trace = ""
	}
	var cands []chatFollowup
	kinds := nextStepRows[row]
	if f := in.Focus; f != nil && focusSteps[f.Kind] != "" {
		kinds = append([]string{focusSteps[f.Kind]}, kinds...)
	}
	for _, kind := range kinds {
		r := nextStepRules[kind]
		if kind == nsTopErrors && in.Team != "" {
			continue // takım biliniyor: aynı çip takımlı yazıldı
		}
		if called[r.Tool] || (containsString(in.Prior, r.Tool) && r.Tool == mcptools.LFCompareWindowsName && kind == nsCompareYesterday) {
			continue // bu alışverişte zaten bakıldı
		}
		subject := ""
		switch r.Subject {
		case nsSubjectService:
			subject = svc
		case nsSubjectTrace:
			subject = trace
		case nsSubjectFocus:
			subject = in.Focus.Name
		case nsSubjectTeam:
			subject = in.Team
		}
		if r.Subject != nsSubjectNone && subject == "" {
			continue // özne durumda yok: çip tahmin etmez
		}
		cands = append(cands, chatFollowup{Kind: r.Kind, Label: r.Label, Subject: subject,
			Text: strings.ReplaceAll(r.Ask, nextStepSubject, subject)})
	}
	return dedupFollowupsAsked(cands, in.Asked, nextStepMax)
}

// nextSteps — alışverişin toplayıcısı; nil = ayar kapalı (her yöntem no-op).
type nextSteps struct {
	stt    *chatStateTurn
	called []string
}

// okStepTools — SAF: saklanan adım özetlerinden ("araç · ok · …") başarılı araçlar.
func okStepTools(steps []string) []string {
	var out []string
	for _, s := range steps {
		p := strings.SplitN(s, " · ", 3)
		if len(p) >= 2 && p[1] == "ok" {
			out = append(out, p[0])
		}
	}
	return out
}

// newNextSteps — ayar kapalıyken nil (cevap olayı ve akış bayt aynı).
func newNextSteps(stt *chatStateTurn) *nextSteps {
	if !chstore.CurrentCosreConversation().FollowUps {
		return nil
	}
	return &nextSteps{stt: stt}
}

// note — yürüyen bir araç (hata dönen sayılmaz: veri vermedi).
func (n *nextSteps) note(tool string, isErr bool) {
	if n != nil && !isErr {
		n.called = append(n.called, tool)
	}
}

// isQuestionChip — SAF: tık yalnız metin gönderen çip (aksiyon, bağlantı,
// seçici, açıklama ve "daha uzun bekle" çipi değil).
func isQuestionChip(c chatFollowup) bool {
	return c.Action == nil && c.Href == "" && c.ExplainAsk == nil && c.Pick == nil && !c.LongWait
}

// withTeamName — SAF: "Takımımın …" çipleri konuşmanın takımıyla yazılır; tık,
// hesaptaki takıma değil ekrandaki cevabın takımına gider.
func withTeamName(chips []chatFollowup, team string) []chatFollowup {
	if team == "" {
		return chips
	}
	out := append([]chatFollowup(nil), chips...)
	for i, c := range out {
		if rest, ok := strings.CutPrefix(c.Text, "Takımımın "); ok && isQuestionChip(c) {
			out[i].Text = team + " takımının " + rest
		}
	}
	return out
}

// apply — cevap olayına sonraki adım çipleri: kural çipleri önce, soru
// olmayan mevcut çipler aynen, boş kalan yer mevcut soru çipleriyle (toplam
// soru çipi ≤ 3). Kural çipi yoksa olay AYNEN.
func (n *nextSteps) apply(ans map[string]any, asked []string) {
	if n == nil || strings.TrimSpace(stateAnswerText(ans)) == "" {
		return
	}
	in := nextStepIn{Called: n.called, Asked: asked}
	if n.stt != nil && n.stt.st != nil {
		in.Service, in.Trace = n.stt.st.ctx.Service, n.stt.st.ctx.Trace
		in.Team = n.stt.st.ctx.Team
		in.Focus = n.stt.st.ctx.Focus
		in.Prior = okStepTools(n.stt.st.ctx.Steps)
	}
	chips := nextStepChips(in)
	if len(chips) == 0 {
		return
	}
	existing, _ := ans["followups"].([]chatFollowup)
	existing = withTeamName(existing, in.Team)
	questions := len(chips)
	seen := map[string]bool{}
	for _, c := range chips {
		seen[c.Text] = true
	}
	for _, c := range existing {
		if seen[c.Text] {
			continue
		}
		if isQuestionChip(c) {
			if questions >= nextStepMax {
				continue
			}
			questions++
		}
		seen[c.Text] = true
		chips = append(chips, c)
	}
	delete(ans, "suggestions")
	withAnswerFollowups(ans, chips)
}
