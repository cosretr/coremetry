package problemcore

import "strings"

// types.go'daki sekiz adın dışında kalan ölçüler. Kök neden ve bağ kuralları
// bunları adla ayırır; kaynaklar (gölge kabuk, uçtan uca koşu) aynı sabitleri
// kullanır.
const (
	// Bilgi olayları.
	MDeploy       = "deploy"
	MRollout      = "rollout"
	MRolloutStuck = "rollout_stuck" // takılı ya da geri alınmış rollout
	MException    = "exception_new"

	// Erişilemezlik ve çökme.
	MNodeNotReady = "node_notready"
	MWorkloadDown = "workload_down"
	MHostService  = "host_service_down"
	MNameErr      = "exception_fatal" // bağımlılığın adı çözülemiyor (karar 6)
	MProbe        = "probe_fail"
	MHung         = "hung" // istek gelmiyor ve çağıranlar bu hedefe hata alıyor (karar 4)
	MCrash        = "crash"
	MOOM          = "oom_kill" // tek kill ClsResource + Opens, döngü ClsError

	MDBMissing = "db_missing" // veritabanında olmayan tablo / kolon sorgulanıyor
	MAppOOM    = "app_oom"    // uygulama bellek hatası attı; süreç ayakta olabilir

	// Kaynak baskısı.
	MNodeCPU  = "node_cpu"
	MNodeMem  = "node_mem"
	MThrottle = "cpu_throttle"
	MGC       = "gc"
	MHeap     = "heap"
	MPool     = "pool"
	MThreads  = "threads"
	MDisk     = "disk"

	// İzleme kesildi.
	MSourceCut = "source_cut"
)

const minuteNs = int64(60 * 1e9)

// Belgedeki sabit süreler (§3.1–3.3); Config'te yer almazlar.
const (
	linkSlackNs   = 5 * minuteNs    // "en çok 5 dk önce kapanmış", B-ORTAK başlangıç farkı
	persistNs     = 7 * minuteNs    // bundan uzun aralığa yayılan ihlal kısa sıçrama değildir
	infoBeforeNs  = 30 * minuteNs   // bilgi ve kaynak olayı belirtiden en çok 30 dk önce
	historyNs     = 1440 * minuteNs // kapanmış Problem durumda bu kadar tutulur
	maxOldInfo    = 100             // etkin Problemde tutulan eski kapanmış bilgi olayı
	maxOldMembers = 200             // etkin Problemde tutulan öteki eski kapanmış üye
	maxHops       = 3               // zayıf bağla kökten en çok 3 çağrı adımı
	maxExcGroups  = 5               // Problem başına exception grubu
	sharedMin     = 5               // B-ORTAK güçlü kademe: çağıran sayısı
	sharedShare   = 0.30            // B-ORTAK güçlü kademe: çağıran payı
)

func isDep(e *Event) bool {
	return (e.Measure == MDepErr || e.Measure == MDepLat) && (e.Target != "" || e.TargetRaw != "")
}

// opens — bilgi olayı hiçbir koşulda Problem açmaz (§2.1).
func opens(e *Event) bool { return e.Opens && e.Class != ClsInfo }

func isSymptom(e *Event) bool {
	return e.Class == ClsUnavail || e.Class == ClsError || e.Class == ClsSlow
}

func isLoadDrop(e *Event) bool { return e.Measure == MLoad && e.Observed < e.Base }
func isLoadRise(e *Event) bool { return e.Measure == MLoad && e.Observed > e.Base }

func isDeploy(e *Event) bool {
	return e.Measure == MDeploy || e.Measure == MRollout || e.Measure == MRolloutStuck
}

// inService — varlık bir servisin parçası olabilir mi (Service alanı sahibini
// söyler; ad tahmini yapılmaz).
func inService(kind string) bool {
	switch kind {
	case "service", "endpoint", "pod", "workload", "queue":
		return true
	}
	return false
}

func sameService(a, b *Event) bool {
	return a.Service != "" && a.Service == b.Service && inService(a.Kind) && inService(b.Kind) &&
		(a.Cluster == b.Cluster || a.Cluster == "" || b.Cluster == "") &&
		(a.Namespace == b.Namespace || a.Namespace == "" || b.Namespace == "")
}

// lastViolation — son ihlal dakikasının sonu (LastNs − CleanRun dk).
func lastViolation(e *Event) int64 {
	v := e.LastNs - int64(e.CleanRun)*minuteNs
	if e.EndNs > 0 && v > e.EndNs {
		v = e.EndNs
	}
	return max(v, e.StartNs)
}

func overlaps(a, b *Event) bool {
	return (a.EndNs == 0 || b.StartNs <= a.EndNs+linkSlackNs) &&
		(b.EndNs == 0 || a.StartNs <= b.EndNs+linkSlackNs)
}

func absDiff(a, b int64) int64 {
	if a > b {
		return a - b
	}
	return b - a
}

func kindOf(id string) string {
	p, _, ok := strings.Cut(id, ":")
	if !ok {
		return "service"
	}
	switch p {
	case "svc":
		return "service"
	case "wl":
		return "workload"
	}
	return p
}

// shortName — varlık kimliğinin okunur adı.
func shortName(id string) string {
	p, rest, ok := strings.Cut(id, ":")
	if !ok {
		return id
	}
	switch p {
	case "svc", "endpoint", "db", "queue", "ext", "host":
		return rest
	case "node", "pod", "wl":
		return rest[strings.LastIndex(rest, "/")+1:]
	}
	return id
}
