package notify

// incident_alert.go — v0.10.748: incident açılış/çözüm bildirimi
// (operatör: "anomali, incident ve problems ayrı ayrı gelsin", Dilim 2).
//
// Yeni bir bildirim hattı YAZILMADI: incident, Problem şekline sokulup
// SendProblemAlert'ten geçer — ciddiyet süzgeci, kanal eşleşmesi
// (v0.10.747 tür süzgeci "incident"), sessiz saat, bakım penceresi,
// ekip-maili, iki katmanlı tekrar tabanı (incident id + durum) ve
// notification_log hepsi bedava. exceptionAsProblem ile aynı desen.
//
// Kimlik grameri: ID = incident id (tekrar tabanı ve related_id),
// RuleID = "incident:<id>" (chstore.ProblemNotifyKind → incident;
// computePriority → critical P1 / warning P2), Kind = "incident"
// (konu linki /incident?id=, related_kind). Aktör ve olay gövdesi
// açıklamada — operatör kararı: manuel açılış da bildirir, kim açtığı
// yazar.

import (
	"context"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// IncidentLifecycle — chstore.IncidentLifecycleHook imzası; boot'ta
// store.SetIncidentLifecycleHook(notifier.IncidentLifecycle). Çağıranı
// bloklamaz: diğer açılış yollarıyla aynı `go` + Background disiplini
// (istek bağlamı kapanınca bildirim yarım kalmasın).
func (n *Notifier) IncidentLifecycle(_ context.Context, inc chstore.Incident, ev chstore.IncidentEvent) {
	ctx, p := incidentAlert(inc, ev)
	go n.SendProblemAlert(ctx, p)
}

// incidentAlert — SAF: olayın bildirimi ve bağlamı. Yükselme açılış değildir:
// bakıma denk gelirse sonradan "açıldı" diye gitmez (WithRefire).
func incidentAlert(inc chstore.Incident, ev chstore.IncidentEvent) (context.Context, chstore.Problem) {
	ctx := context.Background()
	if ev.Kind != "created" {
		ctx = WithRefire(ctx)
	}
	return ctx, incidentAsProblem(inc, ev)
}

// readOpenIncidents — bakımda atlanan incident'ların şu anki hâli
// (maintenance_notice.go). Incidents kapalıyken hiçbiri bildirilmez.
func (n *Notifier) readOpenIncidents(ctx context.Context, ids []string) ([]chstore.Problem, error) {
	if !chstore.IncidentsEnabled() {
		return nil, nil
	}
	var out []chstore.Problem
	for _, id := range ids {
		inc, err := n.store.GetIncident(ctx, id)
		if err != nil {
			return nil, err
		}
		if inc == nil {
			continue
		}
		var events []chstore.IncidentEvent
		if inc.Status == "open" {
			if events, err = n.store.IncidentTimeline(ctx, id); err != nil {
				return nil, err
			}
		}
		out = append(out, incidentNow(*inc, events))
	}
	return out, nil
}

// incidentNow — SAF: incident'ın açılış bildirimi, şu anki durumu ve şiddetiyle.
func incidentNow(inc chstore.Incident, events []chstore.IncidentEvent) chstore.Problem {
	var opened chstore.IncidentEvent
	for _, ev := range events {
		if ev.Kind == "created" {
			opened = ev
		}
	}
	p := incidentAsProblem(inc, opened)
	p.Status = inc.Status
	return p
}

// incidentAsProblem — SAF. created → open, resolved → resolved; boş
// ciddiyet warning (store varsayılanıyla aynı); boş aktör "system".
func incidentAsProblem(inc chstore.Incident, ev chstore.IncidentEvent) chstore.Problem {
	status := "open"
	if ev.Kind == "resolved" {
		status = "resolved"
	}
	sev := inc.Severity
	if sev == "" {
		sev = "warning"
	}
	actor := ev.Actor
	if actor == "" {
		actor = "system"
	}
	desc := inc.Title
	if inc.Summary != "" {
		desc += " — " + inc.Summary
	}
	if ev.Body != "" {
		desc += " · " + ev.Body
	}
	desc += " · actor: " + actor
	return chstore.Problem{
		ID:          inc.ID,
		RuleID:      "incident:" + inc.ID,
		RuleName:    "Incident · " + inc.Title,
		Severity:    sev,
		Service:     inc.Service,
		Kind:        chstore.NotifyKindIncident,
		Metric:      "incident",
		Status:      status,
		Description: desc,
		Assignee:    inc.Assignee,
		StartedAt:   inc.StartedAt,
		ResolvedAt:  inc.ResolvedAt,
		Clusters:    inc.Clusters,
	}
}

// subjectURL — bildirimdeki "Open in Coremetry" linki konuya göre:
// incident → /incident?id= (Incidents sayfasının kendi linkiyle aynı),
// problem → problemURL. Yedi şablon (e-posta/slack/webhook/zoom/...)
// bunu çağırır; ham problemURL(p.ID) çağrısı kalmadı (pin testte).
func (n *Notifier) subjectURL(p chstore.Problem) string {
	if p.Kind == chstore.NotifyKindIncident {
		base := n.PublicURL()
		if base == "" {
			return ""
		}
		return withNotifySrc(base + "/incident?id=" + p.ID)
	}
	if strings.HasPrefix(p.ID, maintSummaryIDPrefix) { // bakım sonrası özet: Problem listesi
		base := n.PublicURL()
		if base == "" {
			return ""
		}
		return withNotifySrc(base + "/problems")
	}
	if isOracleSourceRollupID(p.ID) { // v0.10.1109 — kaynak özeti: Exceptions'ın Oracle çipi
		base := n.PublicURL()
		if base == "" {
			return ""
		}
		return withNotifySrc(base + "/problems?oracle=only")
	}
	if fp := exceptionGroupFingerprint(p.ID); fp != "" { // v0.10.782 — grup satırı Exceptions'ta açılır
		base := n.PublicURL()
		if base == "" {
			return ""
		}
		return withNotifySrc(base + "/problems?exception=" + fp)
	}
	return n.problemURL(p.ID)
}
