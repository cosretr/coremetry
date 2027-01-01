package problemengine

import (
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
)

const (
	srcMonitor = "monitor"
	srcExt     = "ext"

	mDBErrCount = "db_error_count"
	mSlowStmt   = "slow_statement"
	mExtCap     = "ext_series_cap"
	mStorm      = "exception_storm"
	mSharedDep  = "exception_shared"
	mCapacity   = "db_capacity"

	fleetKind = "fleet"
)

// subjectOf — satırın öznesi. Servissiz satır filo düzeyindedir: kurala özel
// bir kimlik alır, bir servise iliştirilmez.
func subjectOf(p chstore.Problem) (id, kind string) {
	s := p.Service
	switch {
	case s == "":
		return "fleet:" + p.RuleID, fleetKind
	case strings.HasPrefix(s, "db:"):
		return s, "db"
	case strings.HasPrefix(s, "queue:"):
		return s, "queue"
	case strings.HasPrefix(s, "ext:"):
		return s, "ext"
	}
	switch chstore.ProblemSubjectKind(p.Kind) {
	case chstore.ProblemKindDB:
		return "db:" + s, "db"
	case chstore.ProblemKindExternal:
		return "ext:" + s, "ext"
	}
	return entity.ServiceID(s), "service"
}

// hostSubject — "<aile>:<sunucu>:<ad>" kimliğinden sunucu; "*" = filo satırı.
func hostSubject(p chstore.Problem) (id, kind string) {
	_, rest, _ := strings.Cut(p.ID, ":")
	host, name, _ := strings.Cut(rest, ":")
	switch host {
	case "":
		return "", ""
	case chstore.HostServiceFleet:
		return "fleet:" + p.RuleID + ":" + name, fleetKind
	}
	return entity.HostID(host), "host"
}

// legacyFamily — sayım anahtarı: kural kimliğinin ailesi.
func legacyFamily(ruleID string) string {
	if strings.HasPrefix(ruleID, chstore.PromotedAnomalyRulePrefix+"svc:") {
		return chstore.PromotedAnomalyRulePrefix + "svc"
	}
	f, _, _ := strings.Cut(ruleID, ":")
	return f
}

// FromLegacyProblem — SAF: eski Problem satırı → olay. false: satır v2'ye
// verilmiyor. Bunlar ya ML olaylarından türer (anomaly-auto: hepsi zaten
// FromMLEvent'ten gelir) ya emekli ailedir (anomaly:<servis>:*, svc-slowdown,
// iç anomaly-cluster:) ya da Faz 1'de okunmaz (exception-group:).
func FromLegacyProblem(p chstore.Problem, resolved bool) (pc.Event, bool) {
	rule := p.RuleID
	out := pc.Event{ID: p.ID, StartNs: p.StartedAt, Observed: p.Value, Threshold: p.Threshold, Peak: p.Value, Source: srcCH, Opens: true}
	out.Entity, out.Kind = subjectOf(p)
	if out.Kind == "service" {
		out.Service = p.Service
	}
	if resolved {
		out.State = pc.StClosed
		if p.ResolvedAt != nil {
			out.EndNs, out.LastNs = *p.ResolvedAt, *p.ResolvedAt
		}
	}
	has := func(prefix string) bool { return strings.HasPrefix(rule, prefix) }
	is := func(measure string, class pc.Class) { out.Measure, out.Class = measure, class }
	switch {
	case rule == "":
		return pc.Event{}, false

	// Dış kaynak: genel "anomaly:" ailesinden ÖNCE bakılır.
	case has(chstore.RuleExtDownPrefix):
		out.Source = srcExt
		is(pc.MProbe, pc.ClsUnavail)
	case has(chstore.RuleExtCapPrefix):
		out.Source = srcExt
		is(mExtCap, pc.ClsError)
	case has(chstore.RuleExtSeriesPrefix), has(chstore.RuleExtClusterPrefix):
		out.Source = srcExt
		is(p.Metric, pc.ClsError)

	case has(chstore.PromotedAnomalyRulePrefix), has("anomaly:"), has("anomaly-cluster:"), has(chstore.RuleSvcSlowdownPrefix),
		has(chstore.ExceptionGroupRulePrefix), has("incident:"), has("pm:"):
		return pc.Event{}, false

	case has(chstore.RuleDBHealthPrefix):
		switch p.Metric {
		case chstore.DBHealthMetricErrorPct:
			is(pc.MErr, pc.ClsError)
			out.Observed, out.Threshold, out.Peak = p.Value/100, p.Threshold/100, p.Value/100
		case chstore.DBHealthMetricErrorCount:
			is(mDBErrCount, pc.ClsError)
			out.Failed = p.Value
		default:
			is(pc.MP90, pc.ClsSlow)
		}
	case has(chstore.RuleDBCapacityPrefix):
		out.Source = srcVM
		is(mCapacity, pc.ClsResource)
		out.Opens = p.Severity == "critical"
	case rule == "db-slow-stmt":
		is(mSlowStmt, pc.ClsResource)
		out.Opens = false
	case has("runtime:"):
		out.Opens = false
		m := pc.MGC
		if strings.HasPrefix(rule, "runtime:dotnet-") && strings.Contains(rule, "threadpool") {
			m = pc.MThreads
		}
		is(m, pc.ClsResource)

	case has("monitor:"):
		// Satırdaki servis alanı monitörün ADIDIR, bir servis değil.
		out.Source, out.Entity, out.Kind, out.Service = srcMonitor, rule, "monitor", ""
		is(pc.MProbe, pc.ClsUnavail)

	case rule == chstore.RuleHostDisk, rule == chstore.RuleHostService, rule == chstore.RuleIISPool:
		out.Source, out.Service = srcVM, ""
		out.Entity, out.Kind = hostSubject(p)
		switch rule {
		case chstore.RuleHostDisk:
			is(pc.MDisk, pc.ClsResource)
		case chstore.RuleHostService:
			is(pc.MHostService, pc.ClsUnavail)
		default:
			is(pc.MCrash, pc.ClsError)
		}

	case rule == "exception-storm":
		is(mStorm, pc.ClsError)
	case has("exception:shared-dependency"):
		is(mSharedDep, pc.ClsError)
	case rule == chstore.RuleDBMissing:
		is(pc.MDBMissing, pc.ClsError)
		out.Sure = p.Severity == "critical"
	case rule == chstore.RuleAppOOM:
		is(pc.MAppOOM, pc.ClsError)
		out.Sure = p.Severity == "critical"
	case has("exception:"):
		is(pc.MNameErr, pc.ClsError)

	case has("self-"):
		out.Entity, out.Kind, out.Service = "self:"+strings.TrimPrefix(rule, "self-"), "monitor", ""
		out.Source = selfScope(rule)
		if len(p.Clusters) == 1 {
			out.Cluster = p.Clusters[0]
		}
		is(pc.MSourceCut, pc.ClsMonitor)

	default: // kullanıcı kuralı, ES log kuralı, watcher, hedefli kural, builtin-*, slo:*
		is("rule:"+rule, pc.ClsCustom)
		out.Label = p.RuleName
	}
	if out.Entity == "" || out.Measure == "" {
		return pc.Event{}, false
	}
	return out, true
}

// selfScope — öz sağlık kuralının kör bıraktığı kaynak. Yalnız ingest'i kesen
// iki kural CH'den türeyen olayları dondurur; ötekiler (disk, kanal, Redis …)
// yalnız kendini anlatır, hiçbir ölçümü durdurmaz.
func selfScope(rule string) string {
	if strings.HasPrefix(rule, "self-ingest-stall") || strings.HasPrefix(rule, "self-spool-depth") {
		return srcCH
	}
	return rule
}
