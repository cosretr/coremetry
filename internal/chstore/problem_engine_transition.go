package chstore

// problem_engine_transition.go — `on` kipine geçiş kararının verisi (karar 3).
// Gölge raporunun içinde taşınır: ayrı tablo ya da ayar yoktur, lider değişince
// yeni lider son rapordan sürdürür.

// Geçiş kararının sınırları.
const (
	EngineReadyDays     = 3                    // karar için kendi tespitiyle kesintisiz gün (operatör 2027-01-01: 2-3 gün)
	EngineLedgerDays    = 7                    // raporda tutulan gün
	EngineMissedMax     = 200                  // raporda taşınan kaçırılmış P1
	EngineMissedGraceNs = 15 * 60 * int64(1e9) // v2'nin açması için beklenen süre
)

// ProblemEngineMissed — bugünkü motorun P1 dediği, v2'nin hiç açmadığı kayıt.
type ProblemEngineMissed struct {
	ID      string `json:"id"`
	RuleID  string `json:"ruleId"`
	Service string `json:"service,omitempty"`
	Reason  string `json:"reason,omitempty"` // eski motorun P1 gerekçesi
	// Why — yeni motorun açmama nedeni; boş = bilinmiyor.
	Why       string `json:"why,omitempty"`
	StartedAt int64  `json:"startedAt"`
	P1At      int64  `json:"p1At"`             // ilk P1 görüldüğü an
	Closed    bool   `json:"closed,omitempty"` // eski kayıt da kapandı
	// Pending — v2'ye hâlâ süre var: kaçırılmış sayılmaz.
	Pending bool `json:"pending,omitempty"`
}

// ProblemEngineDay — bir günde açılan Problem sayısı. Kullanıcı kuralı, SLO,
// öz sağlık ve sunucu kayıtları iki tarafta da sayılmaz: geçişte değişmezler.
type ProblemEngineDay struct {
	Day     string `json:"day"` // 2006-01-02, sunucunun saat dilimi
	Old     int    `json:"old"`
	OldP1   int    `json:"oldP1"`
	New     int    `json:"new"`
	Minutes int    `json:"minutes"` // o gün ölçülen dakika
	// Would / WouldP1 — motorun o gün bildirdiği ya da bildirim açık olsa
	// bildireceği Problem; P1'e yükseliş ayrıca sayılır.
	Would   int `json:"would"`
	WouldP1 int `json:"wouldP1"`
	// NewBy / OldBy — New ve Old'un dağılımı: yeni motorda kök olayın
	// "tür:ölçü" adı, eskide kural ailesi.
	NewBy map[string]int `json:"newBy,omitempty"`
	OldBy map[string]int `json:"oldBy,omitempty"`
}

// ProblemEngineClusters — karar 9'un ölçümü; davranış değişmez.
type ProblemEngineClusters struct {
	Services int `json:"services"` // birden çok cluster'da pod'u olan servis
	Extra    int `json:"extra"`    // o servislerin fazladan cluster sayısı
	Series   int `json:"series"`   // tahmini ek seri: ölçülen özne × 4 (istek, hata, p50, p90)
}

// ProblemEngineTransition — kendi tespitiyle kesintisiz dönem.
type ProblemEngineTransition struct {
	OwnSince      int64                  `json:"ownSince"` // unix ns
	LastAt        int64                  `json:"lastAt"`
	Missed        []ProblemEngineMissed  `json:"missed"`
	MissedDropped int                    `json:"missedDropped,omitempty"`
	Days          []ProblemEngineDay     `json:"days"`
	Clusters      *ProblemEngineClusters `json:"clusters,omitempty"` // nil: canlı dizin okunamadı
	// Covered — v2'nin açtığı, hâlâ açık eski kayıtlar: v2 önce kapanırsa
	// kaçırılmış sayılmasınlar.
	Covered []string `json:"covered,omitempty"`
}

// MissedP1 — SAF: süresi dolmuş, v2'nin açmadığı P1 sayısı.
func (t *ProblemEngineTransition) MissedP1() int {
	if t == nil {
		return 0
	}
	n := t.MissedDropped
	for _, m := range t.Missed {
		if !m.Pending {
			n++
		}
	}
	return n
}
