package chstore

// problem_engine_setting.go — Problem motoru v2'nin kip ayarı ve gölge
// blob'ları (docs/anomaly/problem-motoru-v2.md §4.1, §5, §8 D4).
//
//	problem_engine         {"mode":"off"|"shadow"|"on"}
//	  off     motor hiç koşmaz, okuma da yapmaz
//	  shadow  VARSAYILAN: motor koşar, yalnız kendi üç blob'una yazar; problems, bildirim
//	          ve liste değişmez
//	  on      motor `pm:` Problem satırlarını yazar, liste onları gösterir;
//	          bildirimi ayrı anahtardır (notify). Yalnız yönetici değiştirir
//	               + "notify":true|false (yok = false, yalnız on iken anlamlı)
//	  false   satır yazılır, hiçbir kanala bildirim gitmez; "gönderilirdi" kaydı
//	          notification_log'a düşer; eski ailelerin bildirimi bugünkü gibi sürer
//	  true    motor bildirir, sahiplendiği eski ailelerin bildirimi düşer (EngineOwnsRule)
//	               + "detect":"own"|"legacy" (yok = own)
//	  legacy  olaylar eski dedektörlerden gelir; motor VictoriaMetrics'e hiç sormaz
//	  own     VARSAYILAN: servis, rota, bağımlılık ve kuyruk ölçülerini motor kendisi okur (§8b)
//	problem_engine_shadow  iki motorun karşılaştırma raporu
//	problem_engine_history açtığı ve kapattığı Problemler (dışa aktarma okur)
//	problem_engine_index   lider devrinde Problem kimliğini taşıyan dizin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync/atomic"
)

// system_settings anahtarları.
const (
	ProblemEngineKey       = "problem_engine"
	ProblemEngineShadowKey = "problem_engine_shadow"
	ProblemEngineIndexKey  = "problem_engine_index"
)

// Kipler.
const (
	ProblemEngineOff        = "off"
	ProblemEngineShadowMode = "shadow"
	ProblemEngineOn         = "on"
)

// Tespit kaynakları.
const (
	ProblemEngineDetectLegacy = "legacy"
	ProblemEngineDetectOwn    = "own"
)

// ProblemEngineBlobMax — iki blob'un da tavanı (bayt).
const ProblemEngineBlobMax = 256 << 10

// ErrProblemEngineMode — tanınmayan kip.
var ErrProblemEngineMode = errors.New("problem_engine: kip off, shadow ya da on olmalı")

// ErrProblemEngineDetect — tanınmayan tespit kaynağı.
var ErrProblemEngineDetect = errors.New("problem_engine: detect legacy ya da own olmalı")

// ProblemEngineSetting — ayar blobu.
type ProblemEngineSetting struct {
	Mode   string `json:"mode"`
	Detect string `json:"detect,omitempty"` // boş = own
	// Notify — `on` kipinde motor bildirsin mi. Alanı olmayan eski kayıt dahil
	// varsayılan kapalı: kipi açmak tek başına mail başlatmaz.
	Notify bool `json:"notify,omitempty"`
}

// Notifies — SAF: motorun Problemleri kanallara gidiyor mu.
func (c ProblemEngineSetting) Notifies() bool { return c.Mode == ProblemEngineOn && c.Notify }

// OwnDetect — SAF: motor metrikleri kendisi mi okuyor.
func (c ProblemEngineSetting) OwnDetect() bool {
	return c.Runs() && c.DetectName() == ProblemEngineDetectOwn
}

// Runs — SAF: motor koşuyor mu.
func (c ProblemEngineSetting) Runs() bool {
	return c.Mode == ProblemEngineShadowMode || c.Mode == ProblemEngineOn
}

// DetectName — SAF: etkin kaynağın adı (boş = own).
func (c ProblemEngineSetting) DetectName() string {
	if c.Detect == "" {
		return ProblemEngineDetectOwn
	}
	return c.Detect
}

// validate — SAF: yazılabilir ve saklı bulunabilir değer.
func (c ProblemEngineSetting) validate() error {
	if !ValidProblemEngineMode(c.Mode) {
		return fmt.Errorf("%w (gelen %q)", ErrProblemEngineMode, c.Mode)
	}
	if !ValidProblemEngineDetect(c.Detect) {
		return fmt.Errorf("%w (gelen %q)", ErrProblemEngineDetect, c.Detect)
	}
	return nil
}

// DefaultProblemEngine — kayıt yokken gölge: Problem listesini ve bildirimi
// değiştirmez, yalnız iki motorun karşılaştırmasını üretir.
func DefaultProblemEngine() ProblemEngineSetting {
	return ProblemEngineSetting{Mode: ProblemEngineShadowMode}
}

// ValidProblemEngineMode — SAF.
func ValidProblemEngineMode(m string) bool {
	return m == ProblemEngineOff || m == ProblemEngineShadowMode || m == ProblemEngineOn
}

// ValidProblemEngineDetect — SAF: boş, alanı olmayan eski kayıttır.
func ValidProblemEngineDetect(d string) bool {
	return d == "" || d == ProblemEngineDetectLegacy || d == ProblemEngineDetectOwn
}

// decodeProblemEngine — SAF: boş blob = varsayılan; geçersiz değer = hata.
func decodeProblemEngine(raw []byte) (ProblemEngineSetting, error) {
	if len(raw) == 0 {
		return DefaultProblemEngine(), nil
	}
	var c ProblemEngineSetting
	if err := json.Unmarshal(raw, &c); err != nil {
		return ProblemEngineSetting{}, fmt.Errorf("problem_engine blob'u çözülemedi: %w", err)
	}
	if err := c.validate(); err != nil {
		return ProblemEngineSetting{}, err
	}
	return c, nil
}

var (
	problemEngineCfg     atomic.Pointer[ProblemEngineSetting]
	problemEngineFailing atomic.Bool
)

// CurrentProblemEngine — hidrate edilmemişse (ayar hiç okunamadıysa) kapalı:
// yöneticinin "off" kaydı okunamadığı için motor açılmaz.
func CurrentProblemEngine() ProblemEngineSetting {
	if c := problemEngineCfg.Load(); c != nil {
		return *c
	}
	return ProblemEngineSetting{Mode: ProblemEngineOff}
}

// ProblemEngineKnown — ayar en az bir kez okundu. Okunamadığı için "off" görünen
// kip, motor kapatılmış sayılmaz: açık pm: satırları o bilgiyle kapatılmaz.
func ProblemEngineKnown() bool { return problemEngineCfg.Load() != nil }

// EngineDropsAlert — eski kuralın bildirimi şu an düşer mi: yalnız motor
// gerçekten bildirirken ve aile onunsa. Bildirim kapalıyken eski aile susmaz.
func EngineDropsAlert(ruleID string) bool {
	return CurrentProblemEngine().Notifies() && EngineOwnsRule(ruleID)
}

// EngineMuted — motor `on`, bildirimi kapalı: pm: satırı hiçbir kanala gitmez.
func EngineMuted() bool {
	c := CurrentProblemEngine()
	return c.Mode == ProblemEngineOn && !c.Notify
}

// SetProblemEngineModeForTest — TEST KAPISI; `on` bildirimi de açar. Dönen işlev
// eski hâline getirir.
func SetProblemEngineModeForTest(mode string) (restore func()) {
	return SetProblemEngineForTest(ProblemEngineSetting{Mode: mode, Notify: mode == ProblemEngineOn})
}

// SetProblemEngineForTest — TEST KAPISI; dönen işlev eski hâline getirir.
func SetProblemEngineForTest(c ProblemEngineSetting) (restore func()) {
	prev := problemEngineCfg.Load()
	problemEngineCfg.Store(&c)
	return func() { problemEngineCfg.Store(prev) }
}

// ReadProblemEngine — kayıtlı ayar; satır yoksa varsayılan, okunamıyorsa ya da
// saklı değer geçersizse hata.
func (s *Store) ReadProblemEngine(ctx context.Context) (ProblemEngineSetting, error) {
	raw, err := s.GetSetting(ctx, ProblemEngineKey)
	if err != nil {
		return ProblemEngineSetting{}, err
	}
	return decodeProblemEngine(raw)
}

// SaveProblemEngine — ayarı yazar ve bu süreçte yayınlar; öteki pod'lar 30 sn
// içinde okur. Geçersiz değer yazılmaz.
func (s *Store) SaveProblemEngine(ctx context.Context, c ProblemEngineSetting) error {
	if err := c.validate(); err != nil {
		return err
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if err := s.PutSetting(ctx, ProblemEngineKey, raw); err != nil {
		return err
	}
	problemEngineCfg.Store(&c)
	return nil
}

// LoadProblemEngine — boot hidrasyonu + 30 sn yenileme.
func (s *Store) LoadProblemEngine(ctx context.Context) {
	if s == nil {
		return
	}
	loadProblemEngineWith(func() ([]byte, error) { return s.GetSetting(ctx, ProblemEngineKey) })
}

// loadProblemEngineWith — okunamayan ya da reddedilen değerde son iyi değer
// korunur; hiç okunamadıysa kip kapalıdır.
func loadProblemEngineWith(read func() ([]byte, error)) {
	raw, err := read()
	var c ProblemEngineSetting
	if err == nil {
		c, err = decodeProblemEngine(raw)
	}
	if err != nil {
		if problemEngineFailing.CompareAndSwap(false, true) {
			log.Printf("[settings] problem_engine kullanılamadı: %v; geçerli kip %q kalıyor", err, CurrentProblemEngine().Mode)
		}
		return
	}
	problemEngineFailing.Store(false)
	problemEngineCfg.Store(&c)
}

// ProblemEngineRead — son tikte okunanlar.
type ProblemEngineRead struct {
	MLRows            int   `json:"mlRows"`
	OpenRows          int   `json:"openRows"`
	ResolvedRows      int   `json:"resolvedRows"`
	Relations         int   `json:"relations"`
	RelationReads     int   `json:"relationReads"`
	DurationMs        int64 `json:"durationMs"`
	MLTruncated       bool  `json:"mlTruncated"`
	ResolvedTruncated bool  `json:"resolvedTruncated"`
	// TopologyTruncated — çağrı grafı kesildi ya da okunamadı: bu tikte bağ
	// kurulmadı. Olay okuması kesildiyse de (iki alan üstte) bağ kurulmaz.
	TopologyTruncated bool   `json:"topologyTruncated"`
	TopologyError     string `json:"topologyError,omitempty"`
	LiveOK            bool   `json:"liveOk"` // pod → node görüntüsü var
	HostOK            bool   `json:"hostOk"`
	// SkippedTicks / FailedTicks — bu liderlik süresince.
	SkippedTicks int `json:"skippedTicks"`
	FailedTicks  int `json:"failedTicks"`
	// WriteFailures — yazılamayan blob (dizin ya da rapor); sonraki tikte
	// yeniden denenir.
	WriteFailures int `json:"writeFailures"`
}

// ProblemEngineCoverage — motorun kendi tespitinin (detect=own) son tiki.
// Servis sayıları ayrıktır; ölçülemeyen = Services − Measured. Learning,
// NoBaseline ve LowLoad ölçülenlerin içindedir.
type ProblemEngineCoverage struct {
	Services   int `json:"services"`   // son 12 dakikada verisi görülen ya da açık olayı olan
	Measured   int `json:"measured"`   // son dakikası ölçülen
	Learning   int `json:"learning"`   // tabanı ya da oynaklığı henüz okunmadı: göreli karar yok
	NoBaseline int `json:"noBaseline"` // geçmiş okundu, 3 sağlam gün yok
	LowLoad    int `json:"lowLoad"`    // son dakikada yargı tabanının altında istek

	Queries    int   `json:"queries"` // bu dakikada harcanan VM isteği (üst sınırıyla sayılır)
	DurationMs int64 `json:"durationMs"`
	Pending    int   `json:"pending"` // mutlak kuralın, olağanı henüz okunmamış serideki açık bulgusu; okunana dek Problem açmaz

	Skipped []string `json:"skipped,omitempty"` // bütçeye ya da süreye sığmayan işler
	Backoff []string `json:"backoff,omitempty"` // beklemedeki aileler
	Errors  []string `json:"errors,omitempty"`  // bu tikte düşen işler, en çok 5
	// Bağımlılık (çağıran × hedef), kuyruk ve havuz. PairsLearning: ölçülüyor ama
	// tabanı ya da oynaklığı yok. TargetsUnknown / TargetsMany: ham hedef hiçbir
	// varlığa ya da birden çoğuna uyuyor (yalnız olayı olan çağıranlarda bakılır).
	Pairs          int `json:"pairs"`
	PairsMeasured  int `json:"pairsMeasured"`
	PairsLearning  int `json:"pairsLearning"`
	PairsDropped   int `json:"pairsDropped"` // tavana takılan
	TargetsUnknown int `json:"targetsUnknown"`
	TargetsMany    int `json:"targetsMany"`
	Topics         int `json:"topics"`
	TopicsLearning int `json:"topicsLearning"`
	Pools          int `json:"pools"` // havuzu ölçülen servis

	// Rotalar. Routes: son taramada isteği olan; RoutesMeasured: izlenenlerden son
	// 5 dakikada okunan; RoutesDropped: servis başına 10 ya da toplam 2.000 tavanına
	// takılan. RoutesNarrow: bu dakikanın dar okumasındaki rota, RoutesUnasked:
	// sorguya sığmayan. RouteScanAgeSec: en eski ailenin son tam taramasının yaşı.
	Routes          int   `json:"routes"`
	RoutesMeasured  int   `json:"routesMeasured"`
	RoutesLearning  int   `json:"routesLearning"`
	RoutesDropped   int   `json:"routesDropped"`
	RoutesNarrow    int   `json:"routesNarrow"`
	RoutesUnasked   int   `json:"routesUnasked"`
	RouteScanAgeSec int64 `json:"routeScanAgeSec"`

	Clusters         int      `json:"clusters"`
	ClustersMeasured int      `json:"clustersMeasured"`
	BlindClusters    []string `json:"blindClusters,omitempty"`
	PodsUnresolved   int      `json:"podsUnresolved"` // canlı dizinde iş yükü bulunamayan
	// Unmeasured — bu kurulumda ölçülemeyen ölçüler ve nedeni.
	Unmeasured []string `json:"unmeasured,omitempty"`

	// IncidentsUnknown — geçmiş arızalar okunamadı ya da kesildi: taban yalnız
	// medyana dayanır.
	IncidentsUnknown bool `json:"incidentsUnknown,omitempty"`
}

// ProblemEngineRow — v2'nin etkin bir Problemi ve eski motordaki karşılığı.
type ProblemEngineRow struct {
	ID         string   `json:"id"`
	Status     string   `json:"status"` // analysis | open
	Priority   string   `json:"priority,omitempty"`
	Title      string   `json:"title,omitempty"`
	StartedAt  int64    `json:"startedAt"` // unix ns
	Root       string   `json:"root,omitempty"`
	RootRule   string   `json:"rootRule,omitempty"`
	Confidence string   `json:"confidence,omitempty"`
	Reason     string   `json:"reason,omitempty"`
	Members    int      `json:"members"`
	Affected   []string `json:"affected,omitempty"` // en çok 10
	AffectedN  int      `json:"affectedN"`
	Related    []string `json:"related,omitempty"` // en çok 5
	Frequent   bool     `json:"frequent,omitempty"`
	WouldSend  bool     `json:"wouldSend,omitempty"`
	Old        []string `json:"old,omitempty"` // eşleşen eski satırlar, en çok 10
	OldN       int      `json:"oldN"`
	// Verdict — both: iki motor da gördü · new_only: yalnız v2.
	Verdict string `json:"verdict"`
}

// ProblemEngineOldRow — v2'de karşılığı bulunmayan eski satır.
type ProblemEngineOldRow struct {
	ID        string `json:"id"`
	RuleID    string `json:"ruleId"`
	Service   string `json:"service,omitempty"`
	Severity  string `json:"severity,omitempty"`
	StartedAt int64  `json:"startedAt"`
	// Verdict — old_only: v2 bu aileyi görüyor ama Problemi yok ·
	// unmeasured: aile v2'ye verilmiyor, kıyas ölçülmedi.
	Verdict string `json:"verdict"`
}

// Karşılaştırma sonuçları.
const (
	EngineVerdictBoth       = "both"
	EngineVerdictNewOnly    = "new_only"
	EngineVerdictOldOnly    = "old_only"
	EngineVerdictUnmeasured = "unmeasured"
)

// ProblemEngineLive — `on` kipinin son tiki.
type ProblemEngineLive struct {
	Since       int64 `json:"since"`       // unix ns
	NotifySince int64 `json:"notifySince"` // bildirim ne zaman açıldı; 0 = kapalı
	Rows        int   `json:"rows"`        // açık pm: satırı
	RowFailures int   `json:"rowFailures"` // bu tikte yazılamayan satır; yazılana dek bildirilmez
	Waiting     int   `json:"waiting"`     // süreye sığmayan bildirim, sonraki tikte
	Dropped     int   `json:"dropped"`     // bildirimi düşen, v2'nin de bildirmediği açık eski kayıt
}

// ProblemEngineShadow — gölge raporu. "Aynı" diye bir sonuç yoktur: iki
// motorun birlikte görmediği arıza bu rapordan anlaşılamaz (Unmeasured).
type ProblemEngineShadow struct {
	At   int64  `json:"at"` // unix ns
	Mode string `json:"mode"`
	// Detect — olayların kaynağı; Coverage yalnız own iken dolu.
	Detect   string                 `json:"detect,omitempty"`
	Coverage *ProblemEngineCoverage `json:"coverage,omitempty"`
	// Transition — `on` kararının birikimi; yalnız own iken dolu.
	Transition *ProblemEngineTransition `json:"transition,omitempty"`

	// Live — yalnız `on` kipinde: yazılan satırlar ve gönderilenler.
	Live *ProblemEngineLive `json:"live,omitempty"`

	// BlindSince — motor ne zamandır karar veremiyor (unix ns); 0 = ölçüyor.
	// BlindWhy nedeni. Öz sağlık kuralı self-problem-engine okur.
	BlindSince int64  `json:"blindSince,omitempty"`
	BlindWhy   string `json:"blindWhy,omitempty"`

	OldOpen       int `json:"oldOpen"`
	NewOpen       int `json:"newOpen"`
	NewAnalysis   int `json:"newAnalysis"`
	Both          int `json:"both"` // eski satır sayısı
	OldOnly       int `json:"oldOnly"`
	NewOnly       int `json:"newOnly"`
	OldUnmeasured int `json:"oldUnmeasured"`
	// Unmeasured — bu rapordan okunamayacak ölçüler.
	Unmeasured []string `json:"unmeasured"`

	Rows    []ProblemEngineRow    `json:"rows"`
	OldRows []ProblemEngineOldRow `json:"oldRows"`
	// RowsDropped / OldRowsDropped — blob tavanı yüzünden rapora sığmayan.
	RowsDropped    int `json:"rowsDropped"`
	OldRowsDropped int `json:"oldRowsDropped"`

	Read ProblemEngineRead `json:"read"`

	WeakMembers  int     `json:"weakMembers"`
	TotalMembers int     `json:"totalMembers"`
	WeakShare    float64 `json:"weakShare"` // 0..1

	CappedDetectors []string `json:"cappedDetectors"` // günlük tavana değen
	CapsKnown       bool     `json:"capsKnown"`       // sayım okunabildi

	IndexDropped int `json:"indexDropped"` // dizine sığmayan Problem
	Reseeded     int `json:"reseeded"`     // lider devrinde kimliği dizinden gelmeyen

	WouldSend     int            `json:"wouldSend"` // bu liderlikte, son 24 saat
	WouldSendBy   map[string]int `json:"wouldSendBy,omitempty"`
	Suppressed    int            `json:"suppressed"` // sık tekrar ya da bakım: şu an tutulan
	Unmapped      map[string]int `json:"unmapped,omitempty"`
	CoreDropped   map[string]int `json:"coreDropped,omitempty"` // 24 saat
	Blind         []string       `json:"blind,omitempty"`
	TargetUnknown int            `json:"targetUnknown"` // hedefi varlığa çözülemeyen bağımlılık olayı
	TargetMany    int            `json:"targetMany"`    // birden çok varlığa uyan
}

// FitProblemEngineShadow — SAF: raporu max bayta sığdırır; önce karşılıksız
// eski satırların, sonra v2 satırlarının sonundan düşer ve düşeni sayar. Geçiş
// kararının birikimi en son düşer: yeniden üretilemez.
func FitProblemEngineShadow(r ProblemEngineShadow, max int) ([]byte, error) {
	for {
		raw, err := json.Marshal(r)
		if err != nil || len(raw) <= max {
			return raw, err
		}
		switch {
		case len(r.OldRows) > 0:
			n := len(r.OldRows)/4 + 1
			r.OldRows, r.OldRowsDropped = r.OldRows[:len(r.OldRows)-n], r.OldRowsDropped+n
		case len(r.Rows) > 0:
			n := len(r.Rows)/8 + 1
			r.Rows, r.RowsDropped = r.Rows[:len(r.Rows)-n], r.RowsDropped+n
		case r.Transition != nil && len(r.Transition.Missed) > 0:
			t := *r.Transition
			n := len(t.Missed)/4 + 1
			t.Missed, t.MissedDropped = t.Missed[:len(t.Missed)-n], t.MissedDropped+n
			r.Transition = &t
		default:
			return nil, fmt.Errorf("problem_engine_shadow %d bayt, tavan %d", len(raw), max)
		}
	}
}

// SaveProblemEngineShadow — gölge raporunu yazar (tavana sığdırarak).
func (s *Store) SaveProblemEngineShadow(ctx context.Context, r ProblemEngineShadow) error {
	raw, err := FitProblemEngineShadow(r, ProblemEngineBlobMax)
	if err != nil {
		return err
	}
	return s.PutSetting(ctx, ProblemEngineShadowKey, raw)
}

// SaveProblemEngineIndex — kimlik dizinini yazar; tavanı aşan yazılmaz.
func (s *Store) SaveProblemEngineIndex(ctx context.Context, raw []byte) error {
	if len(raw) > ProblemEngineBlobMax {
		return fmt.Errorf("problem_engine_index %d bayt, tavan %d", len(raw), ProblemEngineBlobMax)
	}
	return s.PutSetting(ctx, ProblemEngineIndexKey, raw)
}

// GetProblemEngineIndex — ok=false: dizin hiç yazılmamış.
func (s *Store) GetProblemEngineIndex(ctx context.Context) ([]byte, bool, error) {
	raw, err := s.GetSetting(ctx, ProblemEngineIndexKey)
	if err != nil {
		return nil, false, err
	}
	return raw, len(raw) > 0, nil
}

// GetProblemEngineShadow — son gölge raporu; ok=false: motor hiç rapor yazmadı.
func (s *Store) GetProblemEngineShadow(ctx context.Context) (json.RawMessage, bool, error) {
	raw, err := s.GetSetting(ctx, ProblemEngineShadowKey)
	if err != nil {
		return nil, false, err
	}
	return raw, len(raw) > 0, nil
}

// UnloadProblemEngineForTest — "ayar henüz okunamadı" hâli; dönen işlev geri alır.
func UnloadProblemEngineForTest() (restore func()) {
	old := problemEngineCfg.Swap(nil)
	return func() { problemEngineCfg.Store(old) }
}
