package chstore

// app_oom.go — uygulamanın kendi bellek hatası (Java OutOfMemoryError, .NET
// OutOfMemoryException; operatör onayı 2027-01-01). Pod'un çekirdek tarafından
// öldürülmesinden (OOMKilled, problem_standard_oom.go) ayrıdır: süreç ayakta
// kalabilir, istekler hata almaya devam eder.
//
// Aday servisler exception_groups'tan gelir (küçük durum tablosu); pod, istek
// sayısı ve hata türü yalnız o servislerin son 30 dakikalık ham span'lerinden.
// Yalnız trace'e yazılan hata görülür, yalnız log'a yazılan görülmez.

import (
	"context"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	RuleAppOOM     = "exception:out-of-memory"
	AppOOMMetric   = "exception.out_of_memory"
	AppOOMRuleName = "Uygulamanın belleği bitti"
	// AppOOMWindow — sayım penceresi; son hatadan bu kadar sonra Problem kapanır.
	AppOOMWindow = 30 * time.Minute
	// AppOOMRepeat — bu kadar ayrı istekte görülürse P1.
	AppOOMRepeat = 2

	excGroupsPerService = 300
	excTraceSample      = 50
	appOOMPodsShown     = 3
)

// Hata türü kodları; metinleri appOOMKindTR ve arayüz kataloğunda (std.m.oomk.*).
var appOOMKindTR = map[string]string{
	"heap": "heap doldu", "gc": "heap doldu, bellek temizliği yetişmiyor", "metaspace": "metaspace doldu",
	"thread": "yeni iş parçacığı açılamadı", "direct": "direct buffer doldu", "array": "dizi sınırı aşıldı",
	"dotnet": ".NET belleği yetmedi", "other": "bellek yetmedi",
}

// Hatayı saran yerel tipler (Spring "Handler dispatch failed…"). Tip VE mesajın
// başı aranır: çağrılan servisin yanıtında geçen "OutOfMemoryError" metni
// çağıranın bellek hatası değildir.
var (
	wrapperTypeRe = regexp.MustCompile(`(?:Servlet|Execution|Completion|UndeclaredThrowable|InvocationTarget)Exception$`)
	wrappedOOMRe  = regexp.MustCompile(`^(?:[A-Za-z ]+[:;] )?(?:nested exception is )?java\.lang\.OutOfMemoryError`)
)

// AppOOMKind — SAF: bu exception uygulamanın belleğinin bittiğini mi söylüyor, hangi türden.
func AppOOMKind(exType, msg, stack string) (string, bool) {
	t := strings.TrimSpace(exType)
	if t == "OutOfMemoryException" || strings.HasSuffix(t, ".OutOfMemoryException") {
		// GDI+ bozuk resim dosyasında da bu tipi atar; bellekle ilgisi yok.
		if strings.Contains(stack, "System.Drawing.") {
			return "", false
		}
		return "dotnet", true
	}
	if t != "OutOfMemoryError" && !strings.HasSuffix(t, ".OutOfMemoryError") && !(wrapperTypeRe.MatchString(t) && wrappedOOMRe.MatchString(msg)) {
		return "", false
	}
	for _, k := range [...]struct{ sub, kind string }{
		{"GC overhead limit", "gc"}, {"Java heap space", "heap"}, {"Metaspace", "metaspace"}, {"Compressed class space", "metaspace"},
		{"PermGen", "metaspace"}, {"native thread", "thread"}, {"irect buffer", "direct"}, {"array size", "array"},
	} {
		if strings.Contains(msg, k.sub) {
			return k.kind, true
		}
	}
	return "other", true
}

// ExcGroup — bir servisin bir pod'unda aynı hatanın penceredeki oluşumları
// (ClickHouse'ta toplanmış; ham satır ve yığın sıralanmaz).
type ExcGroup struct {
	Service, Namespace, Pod string
	Kind                    string
	Object                  string   // olmayan tablo / kolon (db_missing.go)
	Key                     string   // tip + mesaj + sorgu; pod'dan bağımsız
	Count                   uint64   // span
	Requests, EntryRequests uint64   // ayrı istek; Entry: hata giriş isteğine ulaştı
	Traces, EntryTraces     []string // en çok excTraceSample örnek
	FirstNs, LastNs         int64
}

// AppOOMFacts — bir servisin penceredeki hataları.
type AppOOMFacts struct {
	Service       string
	Requests      int      // ayrı istek (trace); iç içe span'ler bir sayılır
	EntryRequests int      // bu hatayla düşen giriş isteği
	Pods          []string // en çok görülenden aza
	Host          bool     // adlar pod değil sunucu (IIS)
	Kind          string   // en çok görülen tür
	Object        string   // o türde en çok görülen ad ("" = bilinmiyor)
	FirstNs       int64
	LastNs        int64
}

// Repeated — P1 kuralı: ikinci istek ya da ikinci pod.
func (f AppOOMFacts) Repeated() bool { return f.Requests >= AppOOMRepeat || len(f.Pods) >= 2 }

// excRequests — SAF: ayrı istek sayısı. Bütün örnekler tamsa birleşim (kesin);
// değilse aynı hatanın pod toplamlarının en büyüğü (alt sınır).
func excRequests(gs []ExcGroup, count func(ExcGroup) (uint64, []string)) int {
	seen, byKey, full := map[string]bool{}, map[string]uint64{}, true
	var best uint64
	for _, g := range gs {
		n, traces := count(g)
		full = full && n <= uint64(len(traces))
		for _, t := range traces {
			seen[t] = true
		}
		byKey[g.Key] += n
		best = max(best, byKey[g.Key])
	}
	if full {
		return len(seen)
	}
	return max(len(seen), int(best))
}

// mostSeen — SAF: en çok görülen ad (eşitlikte alfabetik ilk).
func mostSeen(m map[string]uint64) string {
	best := ""
	for k, n := range m {
		if best == "" || n > m[best] || n == m[best] && k < best {
			best = k
		}
	}
	return best
}

// SummarizeAppOOM — SAF: gruplar → servis özeti. afterNs'ten önce biten grup
// sayılmaz; iki yana taşan grubun yalnız son oluşumu sayılır.
func SummarizeAppOOM(service string, groups []ExcGroup, afterNs int64) (AppOOMFacts, bool) {
	f := AppOOMFacts{Service: service, Host: true}
	var gs []ExcGroup
	kinds, objects, pods := map[string]uint64{}, map[string]map[string]uint64{}, map[string]uint64{}
	for _, g := range groups {
		if g.Service != service || g.LastNs <= afterNs {
			continue
		}
		if g.FirstNs <= afterNs {
			g.FirstNs, g.Count, g.Requests, g.EntryRequests = g.LastNs, 1, 1, min(g.EntryRequests, 1)
			g.Traces, g.EntryTraces = g.Traces[:min(len(g.Traces), 1)], g.EntryTraces[:min(len(g.EntryTraces), 1)]
		}
		gs = append(gs, g)
		kinds[g.Kind] += g.Count
		if g.Object != "" {
			if objects[g.Kind] == nil {
				objects[g.Kind] = map[string]uint64{}
			}
			objects[g.Kind][g.Object] += g.Count
		}
		if g.Pod != "" {
			pods[g.Pod] += g.Count
			f.Host = f.Host && g.Namespace == ""
		}
		if f.FirstNs == 0 || g.FirstNs < f.FirstNs {
			f.FirstNs = g.FirstNs
		}
		f.LastNs = max(f.LastNs, g.LastNs)
	}
	f.Requests = excRequests(gs, func(g ExcGroup) (uint64, []string) { return g.Requests, g.Traces })
	f.EntryRequests = excRequests(gs, func(g ExcGroup) (uint64, []string) { return g.EntryRequests, g.EntryTraces })
	f.Kind = mostSeen(kinds)
	f.Object = mostSeen(objects[f.Kind])
	for p := range pods {
		f.Pods = append(f.Pods, p)
	}
	sort.Slice(f.Pods, func(i, j int) bool {
		if a, b := pods[f.Pods[i]], pods[f.Pods[j]]; a != b {
			return a > b
		}
		return f.Pods[i] < f.Pods[j]
	})
	f.Host = f.Host && len(f.Pods) > 0
	return f, f.Requests > 0
}

// AppOOMSentence — SAF: Problem açıklaması; appOOMParse geri okur.
func AppOOMSentence(f AppOOMFacts) string {
	s := f.Service + " · uygulamanın belleği bitti (" + appOOMKindTR[f.Kind] + "): son " +
		strconv.Itoa(int(AppOOMWindow/time.Minute)) + " dk'da " + strconv.Itoa(f.Requests) + " istekte"
	if n := len(f.Pods); n > 0 {
		place := "pod"
		if f.Host {
			place = "sunucu"
		}
		s += ", " + strconv.Itoa(n) + " " + place + ": " + strings.Join(f.Pods[:min(n, appOOMPodsShown)], ", ")
		if n > appOOMPodsShown {
			s += " +" + strconv.Itoa(n-appOOMPodsShown)
		}
	}
	return s + "."
}

var appOOMRe = regexp.MustCompile(`^(.+?) · uygulamanın belleği bitti \((.+?)\): son ([0-9]+) dk'da ([0-9]+) istekte(?:, ([0-9]+) (pod|sunucu): (.+?))?\.(?: ·.*)?$`)

// appOOMHeadline — SAF: başlık cümlesi ve metin anahtarı.
func appOOMHeadline(p Problem) (string, *StdMsg) {
	d := strings.TrimSpace(StripProblemHold(p.Description))
	m := appOOMRe.FindStringSubmatch(d)
	if m == nil {
		return p.Service + ": uygulamanın belleği bitti", stdM("h.appOomShort", "sp", subjectPrefix(p.Service))
	}
	kind := "other"
	for k, tr := range appOOMKindTR {
		if tr == m[2] {
			kind = k
		}
	}
	head := p.Service + ": uygulamanın belleği bitti (" + m[2] + "), " + m[4] + " istekte"
	if m[5] == "" {
		return head, stdM("h.appOom", "sp", subjectPrefix(p.Service), "kindK", "oomk."+kind, "n", m[4], "win", m[3])
	}
	key := "h.appOomPods"
	if m[6] == "sunucu" {
		key = "h.appOomHosts"
	}
	return head + ", " + m[5] + " " + m[6], stdM(key, "sp", subjectPrefix(p.Service), "kindK", "oomk."+kind, "n", m[4], "win", m[3], "pods", m[5], "names", m[7])
}

// appOOMProblemPriority — SAF: tek istek P2, tekrar ya da ikinci pod P1. Kararı
// dedektör şiddete yazar; açıkken P1'den inilmez.
func appOOMProblemPriority(p Problem) (string, string, *StdMsg, bool) {
	switch {
	case p.RuleID != RuleAppOOM:
		return "", "", nil, false
	case p.Severity == "critical":
		return "P1", "uygulamanın belleği birden çok kez ya da birden çok pod'da bitti", stdM("prio.appOomRepeat"), true
	}
	return "P2", "uygulamanın belleği bir kez bitti", stdM("prio.appOom"), true
}

// excSpec — ham exception okumasının kuralı (bellek hatası, veritabanında
// olmayan nesne). cond: %T tip, %M mesaj ifadesi.
type excSpec struct {
	cond  string
	match func(typ, msg, stack, stmt string) (kind, object string, ok bool)
}

func (e excSpec) where(typ, msg string) string {
	return strings.NewReplacer("%T", typ, "%M", msg).Replace(e.cond)
}

var appOOMSpec = excSpec{
	cond: `(endsWith(%T, 'OutOfMemoryError') OR endsWith(%T, 'OutOfMemoryException') OR position(%M, 'java.lang.OutOfMemoryError') > 0)`,
	match: func(typ, msg, stack, _ string) (string, string, bool) {
		k, ok := AppOOMKind(typ, msg, stack)
		return k, "", ok
	},
}

// excCandidatesSQL — pencerede görülmüş, kurala uyabilecek exception grupları.
func excCandidatesSQL(e excSpec) string {
	return `
		SELECT service, fingerprint, state
		FROM exception_groups FINAL
		WHERE last_seen >= toDateTime64(?, 9, 'UTC') AND service != ''
		  AND ` + NotOracleGroupSQL + `
		  AND ` + e.where("ex_type", "ex_message") + `
		ORDER BY last_seen DESC
		LIMIT 5000
		SETTINGS max_execution_time = 10`
}

// excHitsSQL — saf. Bind: servisler, from, to. k8s=false: k8s_* kolonu
// olmayan kurulumda yer bilgisi host_name'den. Yığın ve sorgu metni yalnız grup
// başına bir örnek: ham satırlar sıralanırsa tek yoğun servis bellek sınırını
// aşıp bütün servislerin okumasını düşürüyordu.
func excHitsSQL(e excSpec, f exFrag, k8s bool) string {
	place := `k8s_namespace AS ns, k8s_pod AS pod`
	if !k8s {
		place = `'' AS ns, host_name AS pod`
	}
	sample := strconv.Itoa(excTraceSample)
	return `SELECT service_name, ns, pod, any(typ), any(msg), any(stack), any(stmt), toString(err_key), count(),
		       uniq(trace_id), groupUniqArray(` + sample + `)(trace_id),
		       uniqIf(trace_id, entry), groupUniqArrayIf(` + sample + `)(trace_id, entry),
		       toUnixTimestamp64Nano(min(time)), toUnixTimestamp64Nano(max(time)) AS last_ns
		FROM (
			SELECT service_name, ` + place + `, time, trace_id, kind IN ('server', 'consumer') AS entry,
			       substring(` + f.Type + `, 1, 300) AS typ, substring(` + f.Msg + `, 1, 2000) AS msg,
			       substring(` + f.Stack + `, 1, 6000) AS stack, substring(db_statement, 1, 4000) AS stmt,
			       cityHash64(typ, replaceRegexpAll(msg, '[0-9]+', '0'), normalizedQueryHash(stmt)) AS err_key
			FROM spans
			WHERE service_name IN (?)
			  AND time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')
			  AND ` + f.Match + `
			  AND ` + e.where(f.Type, f.Msg) + `
		)
		GROUP BY service_name, ns, pod, err_key
		ORDER BY last_ns DESC
		LIMIT ` + strconv.Itoa(excGroupsPerService) + ` BY service_name
		LIMIT 20000
		SETTINGS max_execution_time = 10`
}

// FindAppOOM — son penceredeki bellek hataları, servis başına. also: açık
// Problem'i olan servisler (grup kaydı gecikse de okunur). Operatörün
// "yok say" dediği grubun oluşumları sayılmaz.
func (s *Store) FindAppOOM(ctx context.Context, now time.Time, also []string) (map[string][]ExcGroup, error) {
	return s.findExcHits(ctx, appOOMSpec, now, also)
}

func (s *Store) findExcHits(ctx context.Context, e excSpec, now time.Time, also []string) (map[string][]ExcGroup, error) {
	from := now.Add(-AppOOMWindow)
	rows, err := s.conn.Query(ctx, excCandidatesSQL(e), chDateTime64Arg(from))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	services, ignored := slices.Clone(also), map[string]bool{}
	for rows.Next() {
		var svc, fp, state string
		if err := rows.Scan(&svc, &fp, &state); err != nil {
			return nil, err
		}
		if state == "ignored" {
			ignored[fp] = true
			continue
		}
		services = append(services, svc)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	slices.Sort(services)
	services = slices.Compact(services)
	if len(services) == 0 {
		return nil, nil
	}
	out, err := s.excHits(ctx, e, services, from, now, ignored, true)
	if isUnknownIdentifier(err) {
		out, err = s.excHits(ctx, e, services, from, now, ignored, false)
	}
	return out, err
}

func (s *Store) excHits(ctx context.Context, e excSpec, services []string, from, to time.Time, ignored map[string]bool, k8s bool) (map[string][]ExcGroup, error) {
	rows, err := s.conn.Query(ctx, excHitsSQL(e, exFragments(s.hasExCols), k8s), services, chDateTime64Arg(from), chDateTime64Arg(to))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]ExcGroup{}
	for rows.Next() {
		var g ExcGroup
		var typ, msg, stack, stmt string
		if err := rows.Scan(&g.Service, &g.Namespace, &g.Pod, &typ, &msg, &stack, &stmt, &g.Key, &g.Count,
			&g.Requests, &g.Traces, &g.EntryRequests, &g.EntryTraces, &g.FirstNs, &g.LastNs); err != nil {
			return nil, err
		}
		kind, object, ok := e.match(typ, msg, stack, stmt)
		if !ok || len(ignored) > 0 && ignored[FingerprintException(typ, msg, g.Service, stack)] {
			continue
		}
		g.Kind, g.Object = kind, object
		out[g.Service] = append(out[g.Service], g)
	}
	return out, rows.Err()
}

// ── OOMKilled Problem'ine eklenen hata ──────────────────────────────────

var appOOMNoteRe = regexp.MustCompile(` ?Uygulama da birden çok kez bellek hatası verdi \(([0-9]+) istek\)\.`)

// AppOOMOwnerNote — SAF: servisin OOMKilled Problem'ine eklenen P1 düzeyindeki
// bellek hatasının açıklamaya yazılan cümlesi (appOOMNotePriority geri okur;
// ek olmasaydı P1, P2 sahibin içinde kaybolurdu). P2 düzeyinde "".
func AppOOMOwnerNote(evs []MLEvent, service string, now time.Time) string {
	for _, e := range evs {
		if e.Detector != MLDetMemberAppOOM || e.Service != service || e.Stage != MLStageLive || e.LastSeen < now.Add(-10*time.Minute).UnixNano() {
			continue
		}
		if m, ok := MemberEvidenceOf(e); ok && m.Row != nil && m.Row.Severity == "critical" {
			return " Uygulama da birden çok kez bellek hatası verdi (" + strconv.Itoa(int(m.Value)) + " istek)."
		}
	}
	return ""
}

func stripAppOOMNote(desc string) string { return appOOMNoteRe.ReplaceAllString(desc, "") }

// AppOOMNoteOf — SAF: açıklamadaki ek cümle (yoksa "").
func AppOOMNoteOf(desc string) string { return appOOMNoteRe.FindString(desc) }

// appOOMNotePriority — SAF: ek cümle taşıyan servis Problem'i P1'dir (satırın
// ölçüsü sonradan hata oranına dönse de).
func appOOMNotePriority(p Problem) (string, string, *StdMsg, bool) {
	if !IsMLSvcProblem(p.RuleID) || !appOOMNoteRe.MatchString(p.Description) {
		return "", "", nil, false
	}
	return "P1", "uygulamanın belleği birden çok kez ya da birden çok pod'da bitti", stdM("prio.appOomRepeat"), true
}
