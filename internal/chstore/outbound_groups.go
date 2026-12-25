package chstore

// outbound_groups.go — v0.10.2687: /external listesinin GRUPLU görünümü
// (operatör onayı 2026-12-24, mockup docs/frontend/mockups/external-gruplu.html
// seçenek A; docs/DECISIONS.md "External gruplu liste").
//
// SORUN: tek servisin tek tek çağırdığı yüzlerce hedef (cihaz IP'leri, iş
// zamanlayıcının batch host'ları) listeyi dolduruyor ve 500 satırlık tavan
// yüzünden asıl bağımlılıklar görünmüyordu.
//
// KURAL — tek yerde, SAF: classifyOutboundHosts.
//
//	hedefi TEK servis çağırıyor VE hedef toplam çağrının %1'inden az →
//	  o servisin böyle ≥ outboundGroupMinHosts hedefi varsa: servisin grubu
//	  yoksa ve hedef yalnız IP ise: "Diğer tekil hedefler" (≥ 2 hedefse)
//	aksi hâlde                                              → kendi satırı
//
// OKUMALAR: (1) üyelik — host başına hafif satır (kuantil yok), aramasız;
// (2) grup dışı host satırları + sparkline (bugünkü SQL, host IN ≤ 500);
// (3) grup RED'i + sparkline. (3) host listesini SQL'e gömmez (binlerce IP
// max_query_size'ı aşardı): aynı kuralı HAVING ile yeniden ifade eden GLOBAL
// IN alt sorgusunu kullanır. Grup kuantili bütün çağrıların TDigest'lerinden
// birleşir — satır ortalaması değildir. Açılan grubun hedefleri aynı üyelik
// okuması + aynı sınıflandırıcıyla seçilir (ikinci bir tanım yok).

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"
)

const (
	// outboundGroupMinHosts — bir servisin kendi grubu olması için en az hedef.
	outboundGroupMinHosts = 5
	// outboundRestMinHosts — tek hedeflik "diğer" grubu kurulmaz.
	outboundRestMinHosts = 2
	// outboundGroupsMax — en çok servis grubu; fazlasının hedefleri kendi satırında.
	outboundGroupsMax = 200
	// outboundMembersLimit — üyelik okumasının host tavanı (aşım ilan edilir).
	outboundMembersLimit = 20000
	// outboundGroupOwnRowShare — toplamın 1/100'ü ve üstü hedef gruba girmez.
	outboundGroupOwnRowShare = 100
	// outboundErrTargetPct — grubun "yüksek hata" saydığı hedefin en az hata
	// yüzdesi; hedef satırının kırmızı eşiğiyle aynı (lib/format/tone.ts). Tek
	// hatalı çağrı grubu kırmızı göstermesin.
	outboundErrTargetPct = 5
	// outboundGroupCallerNames — grup satırında taşınan çağıran adı.
	outboundGroupCallerNames = 8
)

// OutboundGroupRest — "Diğer tekil hedefler" anahtarı; servis grubunun
// anahtarı outboundGroupCallerPrefix + servis adı.
const (
	OutboundGroupRest         = "rest"
	outboundGroupCallerPrefix = "caller:"
)

// ValidOutboundGroupKey — SAF: istemcinin yolladığı grup anahtarı biçimi.
func ValidOutboundGroupKey(k string) bool {
	return k == OutboundGroupRest || (strings.HasPrefix(k, outboundGroupCallerPrefix) && len(k) > len(outboundGroupCallerPrefix))
}

// outboundIPHostRegex — "yalnız IP" hedef (IPv4, isteğe bağlı port). Go ve CH
// AYNI metni derler. '?' ve '{…}' yok: clickhouse-go ilkini bind, ikincisini
// parametre sayabilir.
const outboundIPHostRegex = `^[0-9]+[.][0-9]+[.][0-9]+[.][0-9]+(:[0-9]+|)$`

var outboundIPHostRe = regexp.MustCompile(outboundIPHostRegex)

// ExternalGroup — gruplu listenin bir satırı; RED alanları gruptaki BÜTÜN
// çağrılardan. Matched aramaya uyan hedef sayısı (arama yoksa = Targets).
type ExternalGroup struct {
	Key         string               `json:"key"`
	Caller      string               `json:"caller,omitempty"` // "rest"te boş
	Targets     int                  `json:"targets"`
	Matched     int                  `json:"matched"`
	ErrTargets  int                  `json:"errTargets"`
	Callers     int                  `json:"callers"`
	CallerNames []string             `json:"callerNames"`
	Calls       uint64               `json:"calls"`
	Errors      uint64               `json:"errors"`
	ErrorRate   float64              `json:"errorRate"`
	AvgMs       float64              `json:"avgMs"`
	P50Ms       float64              `json:"p50Ms"`
	P95Ms       float64              `json:"p95Ms"`
	P99Ms       float64              `json:"p99Ms"`
	Spark       []ExternalSparkPoint `json:"spark,omitempty"`
	// Hosts — YALNIZ aramada: uyan hedefler (açılış ikinci istek istemesin).
	Hosts []ExternalHost `json:"hosts,omitempty"`
}

// outboundMember — üyelik okumasının satırı.
type outboundMember struct {
	Host    string
	Callers uint64
	Caller  string // Callers == 1 iken tek çağıran
	Calls   uint64
	Errors  uint64
}

// outboundGrouping — sınıflandırma sonucu.
type outboundGrouping struct {
	// MaxCalls — grup üyesinin çağrısı bundan KÜÇÜK (%1 eşiği, tamsayı).
	MaxCalls uint64
	Callers  []string // grubu olan servisler (çağrıya göre azalan)
	Members  map[string][]outboundMember
	Own      []outboundMember // kendi satırında kalanlar
}

// classifyOutboundHosts — SAF: dosya başındaki kural. Girdi sırası korunur.
func classifyOutboundHosts(ms []outboundMember) outboundGrouping {
	var total uint64
	for _, m := range ms {
		total += m.Calls
	}
	g := outboundGrouping{Members: map[string][]outboundMember{},
		// calls×100 < total ⟺ calls < ⌈total/100⌉ — SQL aynı tamsayıyı kullanır.
		MaxCalls: (total + outboundGroupOwnRowShare - 1) / outboundGroupOwnRowShare}
	single := func(m outboundMember) bool { return m.Callers == 1 && m.Caller != "" && m.Calls < g.MaxCalls }

	type agg struct {
		n     int
		calls uint64
	}
	per := map[string]agg{}
	for _, m := range ms {
		if single(m) {
			a := per[m.Caller]
			a.n++
			a.calls += m.Calls
			per[m.Caller] = a
		}
	}
	for c, a := range per {
		if a.n >= outboundGroupMinHosts {
			g.Callers = append(g.Callers, c)
		}
	}
	sort.Slice(g.Callers, func(i, j int) bool {
		a, b := per[g.Callers[i]].calls, per[g.Callers[j]].calls
		if a != b {
			return a > b
		}
		return g.Callers[i] < g.Callers[j]
	})
	if len(g.Callers) > outboundGroupsMax {
		g.Callers = g.Callers[:outboundGroupsMax]
	}
	grouped := make(map[string]bool, len(g.Callers))
	for _, c := range g.Callers {
		grouped[c] = true
	}
	restN := 0
	inRest := func(m outboundMember) bool {
		return single(m) && !grouped[m.Caller] && outboundIPHostRe.MatchString(m.Host)
	}
	for _, m := range ms {
		if inRest(m) {
			restN++
		}
	}
	for _, m := range ms {
		switch {
		case single(m) && grouped[m.Caller]:
			k := outboundGroupCallerPrefix + m.Caller
			g.Members[k] = append(g.Members[k], m)
		case restN >= outboundRestMinHosts && inRest(m):
			g.Members[OutboundGroupRest] = append(g.Members[OutboundGroupRest], m)
		default:
			g.Own = append(g.Own, m)
		}
	}
	return g
}

// keys — grup anahtarları, çağrıya göre; "rest" sonda.
func (g outboundGrouping) keys() []string {
	out := make([]string, 0, len(g.Callers)+1)
	for _, c := range g.Callers {
		out = append(out, outboundGroupCallerPrefix+c)
	}
	if len(g.Members[OutboundGroupRest]) > 0 {
		out = append(out, OutboundGroupRest)
	}
	return out
}

// newExternalGroup — SAF: grup satırının üyelikten gelen alanları. Calls /
// Errors üyelikten başlar; RED okuması üstüne yazar.
func newExternalGroup(key string, ms []outboundMember, q string) ExternalGroup {
	g := ExternalGroup{Key: key, Caller: strings.TrimPrefix(key, outboundGroupCallerPrefix), Targets: len(ms)}
	if key == OutboundGroupRest {
		g.Caller = ""
	}
	byCaller := map[string]uint64{}
	for _, m := range ms {
		g.Calls += m.Calls
		g.Errors += m.Errors
		if m.Errors*100 >= m.Calls*outboundErrTargetPct && m.Errors > 0 {
			g.ErrTargets++
		}
		if outboundHostMatches(m.Host, q) {
			g.Matched++
		}
		byCaller[m.Caller] += m.Calls
	}
	g.Callers = len(byCaller)
	names := make([]string, 0, len(byCaller))
	for c := range byCaller {
		names = append(names, c)
	}
	sort.Slice(names, func(i, j int) bool {
		if byCaller[names[i]] != byCaller[names[j]] {
			return byCaller[names[i]] > byCaller[names[j]]
		}
		return names[i] < names[j]
	})
	if len(names) > outboundGroupCallerNames {
		names = names[:outboundGroupCallerNames]
	}
	g.CallerNames = names
	return g
}

// outboundHostMatches — harf duyarsız alt dizgi (filterExternalHostsQ anlamı).
func outboundHostMatches(host, q string) bool {
	return q == "" || strings.Contains(strings.ToLower(host), strings.ToLower(q))
}

// outboundMembersSQL — SAF: üyelik okuması. Bind: bucketStart, to, [env], [kapsam ×4].
func outboundMembersSQL(table string, hasEnv bool, scopeSQL string) string {
	return fmt.Sprintf(`
		SELECT host,
		       uniqExact(service_name)         AS callers,
		       toString(any(service_name))     AS caller,
		       countMerge(span_count_state)    AS calls,
		       countIfMerge(error_count_state) AS errors
		FROM %s
		WHERE time_bucket >= ? AND time_bucket < ?%s%s
		GROUP BY host
		ORDER BY calls DESC, host ASC
		LIMIT %d
		SETTINGS max_execution_time = %d`,
		outboundTableOf(table), outboundEnvQ("host", hasEnv, false), scopeSQL, outboundMembersLimit, outboundMaxExecSec)
}

// outboundGroupWhere — grup okumalarının ortak kaynağı: classifyOutboundHosts'un
// "tek çağıran + eşik altı" yarısı HAVING'de, grup seçimi dış WHERE'de.
// Bind: callers, bucketStart, to, [env], bucketStart, to, [env], [kapsam ×4],
// maxCalls, callers.
func outboundGroupWhere(table string, hasEnv bool, scopeSQL string) string {
	env := outboundEnvQ("host", hasEnv, false)
	return fmt.Sprintf(`
		FROM %[1]s
		WHERE time_bucket >= ? AND time_bucket < ?%[2]s
		  AND host GLOBAL IN (%[3]s
		  )
		  AND (service_name IN ? OR match(host, '%[4]s'))`,
		outboundTableOf(table), env, outboundSingleCallerHostsSQL(table, hasEnv, scopeSQL), outboundIPHostRegex)
}

// outboundSingleCallerHostsSQL — classifyOutboundHosts'un "tek çağıran + eşik
// altı" yarısı; grup okumalarının (burada ve outbound_group_paths.go) ortak alt
// sorgusu. Bind: bucketStart, to, [env], [kapsam ×4], maxCalls.
func outboundSingleCallerHostsSQL(table string, hasEnv bool, scopeSQL string) string {
	return `
			SELECT host
			FROM ` + outboundTableOf(table) + `
			WHERE time_bucket >= ? AND time_bucket < ?` + outboundEnvQ("host", hasEnv, false) + scopeSQL + `
			GROUP BY host
			HAVING uniqExact(service_name) = 1 AND countMerge(span_count_state) < ?`
}

// outboundGroupsSQL — SAF: grup başına RED + kuantil ("" = diğer tekil).
func outboundGroupsSQL(table string, hasEnv bool, scopeSQL string) string {
	return `
		SELECT if(service_name IN ?, toString(service_name), '')              AS grp,
		       ` + outboundREDCols + outboundGroupWhere(table, hasEnv, scopeSQL) + `
		GROUP BY grp
		LIMIT ` + fmt.Sprint(outboundGroupsMax+1) + `
		` + outboundSettings()
}

// outboundGroupSparkSQL — SAF: grup sparkline'ları tek sorguda.
func outboundGroupSparkSQL(table string, stepSec int, hasEnv bool, scopeSQL string) string {
	return fmt.Sprintf(`
		SELECT if(service_name IN ?, toString(service_name), '')              AS grp,
		       toInt64(intDiv(toUnixTimestamp(time_bucket), %[1]d) * %[1]d) AS b,
		       countMerge(span_count_state)    AS calls,
		       countIfMerge(error_count_state) AS errors%[2]s
		GROUP BY grp, b
		ORDER BY grp, b
		LIMIT %[3]d
		SETTINGS max_execution_time = %[4]d`,
		stepSec, outboundGroupWhere(table, hasEnv, scopeSQL),
		(outboundGroupsMax+1)*(outboundSparkPoints+2), outboundMaxExecSec)
}

// outboundGroupArgs — iki grup okumasının bind'leri (outboundGroupWhere sırası).
func outboundGroupArgs(callers []string, bucketStart, to time.Time, env string, scopeArgs []any, maxCalls uint64) []any {
	if len(callers) == 0 {
		callers = []string{""} // boş IN listesi sözdizimi hatası olurdu; "" servis adı değil
	}
	win := []any{bucketStart, to}
	if env != "" {
		win = append(win, env)
	}
	args := append([]any{callers}, win...)
	args = append(args, win...)
	args = append(args, scopeArgs...)
	return append(args, maxCalls, callers)
}

// outboundMembers — üyelik okuması; ikinci dönüş: tavan aşıldı.
func (s *Store) outboundMembers(ctx context.Context, plan OutboundPlan, q OutboundReadQuery) ([]outboundMember, bool, error) {
	table := outboundTableOf(plan.Table)
	bucketStart := q.From.Truncate(time.Duration(plan.BucketSec) * time.Second)
	scopeSQL, scopeArgs := outboundScopeFilter(q.Scope, q.From, q.To)
	args := []any{bucketStart, q.To}
	if q.Env != "" {
		args = append(args, q.Env)
	}
	args = append(args, scopeArgs...)
	rows, err := s.telemetryReadConn().Query(ctx,
		s.weighSQL(outboundMembersSQL(table, q.Env != "", scopeSQL), bucketStart, table), args...)
	if err != nil {
		return nil, false, fmt.Errorf("external üyelik (%s): %w", table, err)
	}
	defer rows.Close()
	var ms []outboundMember
	for rows.Next() {
		var m outboundMember
		if err := rows.Scan(&m.Host, &m.Callers, &m.Caller, &m.Calls, &m.Errors); err != nil {
			return nil, false, err
		}
		ms = append(ms, m)
	}
	return ms, len(ms) >= outboundMembersLimit, rows.Err()
}

// GetOutboundHostsGrouped — /api/external?view=grouped. Hosts = kendi
// satırında kalanlar, Groups = grup satırları. MV yoksa düz liste +
// groupIgnored (topology_edges_5m grup kuantilini ifade edemez).
func (s *Store) GetOutboundHostsGrouped(ctx context.Context, plan OutboundPlan, q OutboundReadQuery) (*ExternalHostsPage, error) {
	if !plan.MV {
		page, err := s.GetOutboundHosts(ctx, plan, q)
		if err == nil {
			page.GroupIgnored = true
		}
		return page, err
	}
	page := newOutboundPage(plan, q)
	page.Groups = []ExternalGroup{}
	ms, truncated, err := s.outboundMembers(ctx, plan, q)
	if err != nil {
		return nil, err
	}
	page.TargetsTruncated = truncated
	cl := classifyOutboundHosts(ms)

	// Çizilecek hedefler: kendi satırları; aramada grup üyelerinin uyanları da
	// (tek okuma, ortak 500 tavanı).
	show := make([]outboundMember, 0, len(cl.Own))
	for _, m := range cl.Own {
		if outboundHostMatches(m.Host, q.Q) {
			show = append(show, m)
		}
	}
	page.Targets = len(show)
	groupOf := map[string]int{}
	for _, k := range cl.keys() {
		g := newExternalGroup(k, cl.Members[k], q.Q)
		if g.Matched == 0 {
			continue
		}
		page.Targets += g.Matched
		if q.Q != "" {
			for _, m := range cl.Members[k] {
				if outboundHostMatches(m.Host, q.Q) {
					groupOf[m.Host] = len(page.Groups)
					show = append(show, m)
				}
			}
		}
		page.Groups = append(page.Groups, g)
	}
	hosts, capped := topOutboundHosts(show)
	page.HostsCapped = capped

	var rows []ExternalHost
	eg, ectx := errgroup.WithContext(ctx)
	if len(hosts) > 0 {
		eg.Go(func() (e error) {
			rows, e = s.outboundHostRows(ectx, plan, q, hosts)
			return e
		})
	}
	if len(page.Groups) > 0 {
		eg.Go(func() error { return s.fillOutboundGroups(ectx, plan, q, cl, page.Groups) })
	}
	if err := eg.Wait(); err != nil {
		return nil, err
	}
	page.SparkStepSec = outboundSparkStepSec(q.From, q.To, plan.BucketSec)
	for _, h := range rows {
		if i, ok := groupOf[h.Host]; ok {
			page.Groups[i].Hosts = append(page.Groups[i].Hosts, h)
		} else {
			page.Hosts = append(page.Hosts, h)
		}
	}
	return page, nil
}

// topOutboundHosts — SAF: çağrı, hata, ad sırasıyla ilk outboundHostsLimit host.
func topOutboundHosts(ms []outboundMember) ([]string, bool) {
	s := append([]outboundMember(nil), ms...)
	sort.Slice(s, func(i, j int) bool {
		if s[i].Calls != s[j].Calls {
			return s[i].Calls > s[j].Calls
		}
		if s[i].Errors != s[j].Errors {
			return s[i].Errors > s[j].Errors
		}
		return s[i].Host < s[j].Host
	})
	capped := len(s) > outboundHostsLimit
	if capped {
		s = s[:outboundHostsLimit]
	}
	out := make([]string, 0, len(s))
	for _, m := range s {
		out = append(out, m.Host)
	}
	return out, capped
}

// outboundHostRows — verilen hostların satırları + sparkline, verilen sırada.
// Kapsam ve arama üyelikte uygulandı; burada yalnız host IN (ORDER BY öneki).
func (s *Store) outboundHostRows(ctx context.Context, plan OutboundPlan, q OutboundReadQuery, hosts []string) ([]ExternalHost, error) {
	q.Q = ""
	rows, _, err := s.outboundHostRead(ctx, plan, q, "\n\t\t  AND host IN ?", []any{hosts})
	if err != nil {
		return nil, err
	}
	pos := make(map[string]int, len(hosts))
	for i, h := range hosts {
		pos[h] = i
	}
	sort.SliceStable(rows, func(i, j int) bool { return pos[rows[i].Host] < pos[rows[j].Host] })
	return rows, nil
}

// fillOutboundGroups — grup RED'i + sparkline (iki okuma, grup sayısından bağımsız).
func (s *Store) fillOutboundGroups(ctx context.Context, plan OutboundPlan, q OutboundReadQuery, cl outboundGrouping, groups []ExternalGroup) error {
	table := outboundTableOf(plan.Table)
	bucketStart := q.From.Truncate(time.Duration(plan.BucketSec) * time.Second)
	scopeSQL, scopeArgs := outboundScopeFilter(q.Scope, q.From, q.To)
	args := outboundGroupArgs(cl.Callers, bucketStart, q.To, q.Env, scopeArgs, cl.MaxCalls)
	idx := make(map[string]int, len(groups))
	for i, g := range groups {
		idx[g.Caller] = i // "rest" → ""
	}
	conn := s.telemetryReadConn()
	rows, err := conn.Query(ctx, s.weighSQL(outboundGroupsSQL(table, q.Env != "", scopeSQL), bucketStart, table), args...)
	if err != nil {
		return fmt.Errorf("external gruplar (%s): %w", table, err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var g ExternalGroup
		var avg *float64
		if err := rows.Scan(&name, &g.Calls, &g.Errors, &avg, &g.P50Ms, &g.P95Ms, &g.P99Ms); err != nil {
			return err
		}
		i, ok := idx[name]
		if !ok {
			continue
		}
		t := &groups[i]
		t.Calls, t.Errors, t.P50Ms, t.P95Ms, t.P99Ms, t.AvgMs = g.Calls, g.Errors, g.P50Ms, g.P95Ms, g.P99Ms, safeF(avg)
		if t.Calls > 0 {
			t.ErrorRate = float64(t.Errors) * 100 / float64(t.Calls)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	step := outboundSparkStepSec(q.From, q.To, plan.BucketSec)
	srows, err := conn.Query(ctx, s.weighSQL(outboundGroupSparkSQL(table, step, q.Env != "", scopeSQL), bucketStart, table), args...)
	if err != nil {
		return fmt.Errorf("external grup sparkline (%s): %w", table, err)
	}
	defer srows.Close()
	for srows.Next() {
		var name string
		var p ExternalSparkPoint
		if err := srows.Scan(&name, &p.T, &p.Calls, &p.Errors); err != nil {
			return err
		}
		if i, ok := idx[name]; ok {
			groups[i].Spark = append(groups[i].Spark, p)
		}
	}
	return srows.Err()
}

// ExternalGroupPage — /api/external/group yanıtı: açılan grubun hedefleri.
type ExternalGroupPage struct {
	Key          string         `json:"key"`
	Hosts        []ExternalHost `json:"hosts"`
	Targets      int            `json:"targets"`
	SparkStepSec int            `json:"sparkStepSec,omitempty"`
	HostsCapped  bool           `json:"hostsCapped,omitempty"`
}

// GetOutboundGroupHosts — bir grubun ilk outboundHostsLimit hedefi. Grup artık
// yoksa (canlı pencere kaydı, MV yok) boş liste.
func (s *Store) GetOutboundGroupHosts(ctx context.Context, plan OutboundPlan, key string, q OutboundReadQuery) (*ExternalGroupPage, error) {
	page := &ExternalGroupPage{Key: key, Hosts: []ExternalHost{}}
	if !plan.MV {
		return page, nil
	}
	ms, _, err := s.outboundMembers(ctx, plan, q)
	if err != nil {
		return nil, err
	}
	members := classifyOutboundHosts(ms).Members[key]
	page.Targets = len(members)
	if len(members) == 0 {
		return page, nil
	}
	hosts, capped := topOutboundHosts(members)
	page.HostsCapped = capped
	page.SparkStepSec = outboundSparkStepSec(q.From, q.To, plan.BucketSec)
	page.Hosts, err = s.outboundHostRows(ctx, plan, q, hosts)
	return page, err
}
