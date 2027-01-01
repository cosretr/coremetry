// Package problemcore — Problem motoru v2'nin saf çekirdeği: olay ve Problem
// modeli (docs/anomaly/problem-motoru-v2.md §3, §8 D0). Yalnız standart
// kütüphane; chstore ve ml içe aktarılmaz. Bu dosyada mantık yok ve D0'dan
// sonra dondurulmuştur.
package problemcore

// Class — olay sınıfı, ağırdan hafife (§2.1): küçük değer daha ağırdır.
type Class uint8

const (
	ClsMonitor  Class = iota + 1 // izleme kesildi
	ClsUnavail                   // erişilemezlik
	ClsError                     // hata
	ClsSlow                      // yavaşlama
	ClsResource                  // kaynak
	ClsCustom                    // özel (kullanıcı kuralı, SLO, watcher)
	ClsInfo                      // bilgi (deploy, exception, log şablonu, yük)
)

// EvState — kaynağın bir tikte olay için bildirdiği durum (§2.2). Partide hiç
// gelmeyen olay StBlind sayılır; yokluk temizlik değildir.
type EvState uint8

const (
	StOpen   EvState = iota // sürüyor
	StClean                 // ölçüldü, temiz
	StBlind                 // ölçülemedi
	StClosed                // kaynağı kapattı
)

// Ölçü adları. Birimler: oranlar 0..1, süreler ms, lag kayıt, yük istek/dk.
const (
	MErr    = "error_rate"
	MMedian = "resp_median"
	MP90    = "resp_p90"
	MDepErr = "dep_error"
	MDepLat = "dep_latency"
	MLag    = "lag"
	MLagCut = "lag_cut"
	MLoad   = "load"
)

// ReasonBlind — uzun süre ölçülemediği için kapanan olayın EndReason'ı.
const ReasonBlind = "ölçülemedi"

// ReasonBrief — açılmadan biten ağır arıza: geçmişte kaydı olur, bildirilmez.
const ReasonBrief = "açılmadan kendiliğinden bitti"

// ReasonNewNormal — seviyesi 3 gün kararlı kaldığı için kapanan olayın
// EndReason'ı.
const ReasonNewNormal = "yeni olağan"

// Event — bir varlıkta bir ölçünün sapması.
type Event struct {
	ID        string
	Entity    string
	Kind      string // service | endpoint | pod | workload | node | host | db | queue | ext
	Cluster   string
	Namespace string
	Service   string
	Measure   string
	Label     string // özel kuralın adı; yalnız başlıkta kullanılır
	Source    string

	Target    string // bağımlılık olayı: çözülmüş hedef varlık kimliği
	TargetRaw string // çözülemediyse Target "" ve TargetRaw dolu

	Class Class
	State EvState

	// Learning — yalnız StBlind'de: yeni lider tabanı hâlâ okuyor. Ölçülemedi
	// süresi (BlindMaxMin) bu sürede işlemez.
	Learning bool

	Opens   bool // tek başına Problem açar
	Maint   bool // bakım penceresinde
	Sure    bool // ağır ve kesin: teyit beklemeden açılır
	Heavy   bool // ağır dizi görüldü: açılmadan biterse geçmişe yazılır
	Past    bool // dizi açılmadan bitti; yeni ihlal dizisi ateşleyene dek Problem açmaz
	Chronic bool // son 24 saatte aynı (varlık, ölçü) olayı vardı ya da 24 saattir açık

	StartNs int64
	LastNs  int64 // son ölçülmüş dakikanın sonu
	EndNs   int64 // 0 = açık

	// CleanRun — sondan art arda ölçülmüş temiz dakika; son ihlal =
	// LastNs − CleanRun dk. Sayaç tabanlı kuralda kapanışa dek 0.
	CleanRun int

	Base      float64
	Observed  float64
	Threshold float64
	Peak      float64
	Affected  float64 // son 5 dk
	Failed    float64 // son 5 dk
	Load      float64

	FailedTotal float64 // arıza başından son ihlale; 0 = sayılmıyor
	FailedPeak  float64 // en kötü dakikada

	EndReason string
}

// Scope — ölçümü kesilen kapsam. Cluster "" = kaynağın tümü.
type Scope struct{ Source, Cluster string }

// Batch — bir tikin girdisi.
type Batch struct {
	Events []Event
	Blind  []Scope
}

// Root — kök neden kararı.
type Root struct {
	Entity     string
	Rule       string
	Confidence string // strong | weak | unclear
	Reason     string
	Cause      string // ölçülen neden, düz söz; "" = henüz belli değil
}

// Problem — birbirine bağlı olaylar.
type Problem struct {
	ID         string
	Status     string // analysis | open | closed | merged | transient
	Priority   string // P1 | P2 | P3
	Why        string // önceliğin gerekçesi; öncelik gibi geri alınmaz
	Title      string
	MergedInto string

	Class   Class
	StartNs int64
	OpenNs  int64
	EndNs   int64

	Members  []string // üye olay kimlikleri
	Affected []string // yalnız etkilenen varlıklar
	Related  []string // ilgili Problem kimlikleri

	Root Root

	Frequent    bool // sık tekrar
	Maint       bool // bütün açan olayları bakımda
	Notified    bool
	PreNotified bool // eski motor bildirmişti; açılış bildirimi gitmez
}

// Op — adım işlevinin çıktısı.
type Op struct {
	Kind      string // open | update | prio_up | root_changed | merged | closed | transient
	ProblemID string
	Other     string
	Note      string
	AtNs      int64
}

// Episode — aynı imzanın bir bölümü (sık tekrar geçmişi).
type Episode struct {
	StartNs   int64
	EndNs     int64
	Priority  string
	Magnitude float64
}

// IndexEntry — kimlik dizini satırı; kimlik buradan alınır, yeniden hesaplanmaz.
type IndexEntry struct {
	ProblemID string
	SeedEvent string
	StartNs   int64
	OpenNs    int64
	Notified  bool
	Events    []string // en çok 4 olay kimliği
	Title     string   // yalnız devirde: olayı artık gelmeyen Problemin son başlığı; dizine yazılmaz
}

// Config — adım işlevinin süreleri (dakika) ve tavanları.
type Config struct {
	ConfirmMin    int // teyit: gereken ölçülmüş dakika
	ConfirmMaxMin int // teyit verisi gelmezse açılana dek beklenen süre
	CloseWaitMin  int // kapanış beklemesi
	FlapMin       int // titreme penceresi
	AbsorbMin     int // emme sınırı (yaş istisnası)
	BlindMaxMin   int // ölçülemeyen olayın en uzun açık kalma süresi
	WeakWindowMin int // zayıf bağda en büyük başlangıç farkı
	MaxEvents     int
	MaxProblems   int
	MaxNeighbors  int
}

// DefaultConfig — belgedeki varsayılanlar (§3.1, §3.5).
func DefaultConfig() Config {
	return Config{
		ConfirmMin:    2,
		ConfirmMaxMin: 5,
		CloseWaitMin:  10,
		FlapMin:       10,
		AbsorbMin:     90,
		BlindMaxMin:   180,
		WeakWindowMin: 15,
		MaxEvents:     5000,
		MaxProblems:   500,
		MaxNeighbors:  64,
	}
}

// Topology — çekirdeğin gördüğü varlık grafı.
type Topology interface {
	// Callees — çağrılanlar; en çok 64, sıralı.
	Callees(entity string) []string
	// Callers — çağıran sayısı; ok = false: bilinmiyor.
	Callers(entity string) (n int, ok bool)
	// Parents — pod → iş yükü → node; servis → iş yükü, host.
	Parents(entity string) []string
	// Measured — çağıranın o hedefe istemci ölçüsü var VE hedef varlığa eşlendi.
	Measured(caller, callee string, calleeClass Class) bool
	// PodShare — servisin canlı pod'larından kaçı o node'da.
	PodShare(service, node string) (onNode, total int, ok bool)
	// Truncated — okuma kesildi; bu tikte bağ kurulmaz.
	Truncated() bool
}
