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

	appOOMPerService = 300
	appOOMPodsShown  = 3
)

// Hata türü kodları; metinleri appOOMKindTR ve arayüz kataloğunda (std.m.oomk.*).
var appOOMKindTR = map[string]string{
	"heap": "heap doldu", "gc": "heap doldu, bellek temizliği yetişmiyor", "metaspace": "metaspace doldu",
	"thread": "yeni iş parçacığı açılamadı", "direct": "direct buffer doldu", "array": "dizi sınırı aşıldı",
	"dotnet": ".NET belleği yetmedi", "other": "bellek yetmedi",
}

// wrappedOOMRe — hatayı saran tipler (Spring: "Handler dispatch failed…").
// Başka servisin yanıtında geçen "OutOfMemoryError" metni sayılmaz.
var wrappedOOMRe = regexp.MustCompile(`(?:nested exception is |^Handler dispatch failed[:;] )java\.lang\.OutOfMemoryError`)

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
	if t != "OutOfMemoryError" && !strings.HasSuffix(t, ".OutOfMemoryError") && !wrappedOOMRe.MatchString(msg) {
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

// AppOOMHit — bir bellek hatası oluşumu.
type AppOOMHit struct {
	Service, Cluster, Namespace, Pod, TraceID, Kind string
	TimeNs                                          int64
}

// AppOOMFacts — bir servisin penceredeki bellek hataları.
type AppOOMFacts struct {
	Service  string
	Requests int      // ayrı istek (trace); iç içe span'ler bir sayılır
	Pods     []string // en çok görülenden aza
	Host     bool     // adlar pod değil sunucu (IIS)
	Kind     string   // en son görülen tür
	FirstNs  int64
	LastNs   int64
}

// Repeated — P1 kuralı: ikinci istek ya da ikinci pod.
func (f AppOOMFacts) Repeated() bool { return f.Requests >= AppOOMRepeat || len(f.Pods) >= 2 }

// SummarizeAppOOM — SAF: oluşumlar → servis özeti; afterNs ve öncesi sayılmaz.
func SummarizeAppOOM(service string, hits []AppOOMHit, afterNs int64) (AppOOMFacts, bool) {
	f := AppOOMFacts{Service: service, Host: true}
	reqs, pods := map[string]bool{}, map[string]int{}
	for _, h := range hits {
		if h.Service != service || h.TimeNs <= afterNs {
			continue
		}
		id := h.TraceID
		if id == "" {
			id = "t" + strconv.FormatInt(h.TimeNs/int64(time.Second), 10)
		}
		reqs[id] = true
		if h.Pod != "" {
			pods[h.Pod]++
			if h.Namespace != "" {
				f.Host = false
			}
		}
		if f.FirstNs == 0 || h.TimeNs < f.FirstNs {
			f.FirstNs = h.TimeNs
		}
		if h.TimeNs > f.LastNs {
			f.LastNs, f.Kind = h.TimeNs, h.Kind
		}
	}
	f.Requests = len(reqs)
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

// appOOMCandidatesSQL — pencerede görülmüş bellek hatası grupları.
const appOOMCandidatesSQL = `
		SELECT service, fingerprint, state
		FROM exception_groups FINAL
		WHERE last_seen >= toDateTime64(?, 9, 'UTC') AND service != ''
		  AND ` + NotOracleGroupSQL + `
		  AND (endsWith(ex_type, 'OutOfMemoryError') OR endsWith(ex_type, 'OutOfMemoryException')
		       OR position(ex_message, 'java.lang.OutOfMemoryError') > 0)
		ORDER BY last_seen DESC
		LIMIT 5000
		SETTINGS max_execution_time = 10`

// appOOMHitsSQL — saf. Bind: servisler, from, to. k8s=false: k8s_* kolonu
// olmayan kurulumda yer bilgisi host_name'den.
func appOOMHitsSQL(f exFrag, k8s bool) string {
	place := `cluster, k8s_namespace, k8s_pod`
	if !k8s {
		place = `cluster, '' AS k8s_namespace, host_name AS k8s_pod`
	}
	return `SELECT service_name, ` + place + `, time, trace_id,
		       ` + f.Type + ` AS oom_type, ` + f.Msg + ` AS oom_msg, ` + f.Stack + ` AS oom_stack
		FROM spans
		WHERE service_name IN (?)
		  AND time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC')
		  AND ` + f.Match + `
		  AND (endsWith(` + f.Type + `, 'OutOfMemoryError') OR endsWith(` + f.Type + `, 'OutOfMemoryException')
		       OR position(` + f.Msg + `, 'java.lang.OutOfMemoryError') > 0)
		ORDER BY time DESC
		LIMIT ` + strconv.Itoa(appOOMPerService) + ` BY service_name
		LIMIT 50000
		SETTINGS max_execution_time = 10`
}

// FindAppOOM — son penceredeki bellek hataları, servis başına. also: açık
// Problem'i olan servisler (grup kaydı gecikse de okunur). Operatörün
// "yok say" dediği grubun oluşumları sayılmaz.
func (s *Store) FindAppOOM(ctx context.Context, now time.Time, also []string) (map[string][]AppOOMHit, error) {
	from := now.Add(-AppOOMWindow)
	rows, err := s.conn.Query(ctx, appOOMCandidatesSQL, chDateTime64Arg(from))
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
	out, err := s.appOOMHits(ctx, services, from, now, ignored, true)
	if isUnknownIdentifier(err) {
		out, err = s.appOOMHits(ctx, services, from, now, ignored, false)
	}
	return out, err
}

func (s *Store) appOOMHits(ctx context.Context, services []string, from, to time.Time, ignored map[string]bool, k8s bool) (map[string][]AppOOMHit, error) {
	rows, err := s.conn.Query(ctx, appOOMHitsSQL(exFragments(s.hasExCols), k8s), services, chDateTime64Arg(from), chDateTime64Arg(to))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]AppOOMHit{}
	for rows.Next() {
		var h AppOOMHit
		var at time.Time
		var typ, msg, stack string
		if err := rows.Scan(&h.Service, &h.Cluster, &h.Namespace, &h.Pod, &at, &h.TraceID, &typ, &msg, &stack); err != nil {
			return nil, err
		}
		kind, ok := AppOOMKind(typ, msg, stack)
		if !ok || len(ignored) > 0 && ignored[FingerprintException(typ, msg, h.Service, stack)] {
			continue
		}
		h.Kind, h.TimeNs = kind, at.UnixNano()
		out[h.Service] = append(out[h.Service], h)
	}
	return out, rows.Err()
}

// ── OOMKilled Problem'ine eklenen hata ──────────────────────────────────

var appOOMNoteRe = regexp.MustCompile(` ?Uygulama da birden çok kez bellek hatası verdi \(([0-9]+) istek\)\.`)

// AppOOMOwnerNote — SAF: servisin OOMKilled Problem'ine eklenen P1 düzeyindeki
// bellek hatasının açıklamaya yazılan cümlesi (oomProblemPriority geri okur;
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
