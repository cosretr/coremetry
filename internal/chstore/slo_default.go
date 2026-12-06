package chstore

// slo_default.go — v0.10.2579: SLO'su olmayan servisler için VARSAYILAN SLO
// hedefi (`system_settings` anahtarı `slo_default`), YALNIZ GÖLGE.
//
// Neden: onaylı dört adaydan "çift pencereli burn rate bildirim ölçütü"
// (2026-12-05) bir SLO hedefi ister; prod servislerinin çoğunda SLO yok.
// Bu ayar o servisler için bir hedef VARSAYAR ve bildirim replay'i
// (GET /api/admin/notify-policy/replay → `burnDefault`) "burn ölçütü bu
// hedefle ne yapardı" sorusunu sayar.
//
// DEĞİŞMEYENLER (pin: slo_default_test.go): hiçbir bildirim, Problem, öncelik
// ya da SLO ekranı değeri bu ayarı okumaz. Açık SLO'su olan servis gölgeye
// HİÇ girmez (kendi hedefi kendi yolunda: evaluator/slo_burn.go,
// problem_priority.sloBurnProblems). Kip yalnız off | shadow; enforce yok —
// burn ölçütü henüz bir bildirim kapısı değil (açık karar, spec taslağı).
//
// Gösterildiği her yerde kaynak "varsayılan" yazılır (SLODefaultSource).

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"time"
)

// SLODefaultKey — system_settings anahtarı.
const SLODefaultKey = "slo_default"

// SLODefaultSource — varsayılan hedefle hesaplanan her değerin etiketi.
const SLODefaultSource = "varsayılan"

// Varsayılan SLO kipleri.
const (
	SLODefaultOff    = "off"
	SLODefaultShadow = "shadow"
)

// Önerilen değerler (gerekçe raporda): erişilebilirlik %99,5 / 30 gün —
// bütçe ayda ~3,6 sa; %99,9 hedefi, hiç ölçülmemiş servislerde burn
// eşiklerini (14,4× → %1,44 hata) gürültüye yaklaştırırdı. Gecikme: %99
// isteğin, servisin KENDİ önceki 7 günlük p95'inin 2 katının altında kalması
// (gecikme gölgesi bu dilimde HESAPLANMAZ; alanlar karar için saklanır).
const (
	SLODefaultAvailabilityTarget = 0.995
	SLODefaultWindowDays         = 30 // BurnPolicies eşikleri 30 günlük pencereye göre
	SLODefaultLatencyTarget      = 0.99
	SLODefaultLatencyFactor      = 2.0
	sloDefaultTargetMin          = 0.9
	sloDefaultTargetMax          = 0.9999
	sloDefaultFactorMin          = 1.0
	sloDefaultFactorMax          = 10.0
	// SLODefaultMinSpans — iki pencerede de en az bu kadar span (evaluator
	// minSpans ile aynı): sessiz servis "sağlıklı" sayılmaz, bölme anlamlı.
	SLODefaultMinSpans = 50
)

// SLODefault — ayar blobu.
type SLODefault struct {
	Mode               string  `json:"mode"`
	AvailabilityTarget float64 `json:"availabilityTarget"`
	// LatencyTarget / LatencyBaselineFactor — önerilen gecikme varsayılanı
	// (eşik = faktör × servisin önceki 7 gün p95'i). v0.10.2579'te yalnız
	// saklanır; gölge hesap erişilebilirlikle sınırlı.
	LatencyTarget         float64 `json:"latencyTarget"`
	LatencyBaselineFactor float64 `json:"latencyBaselineFactor"`
	UpdatedBy             string  `json:"updatedBy,omitempty"`
	UpdatedAt             int64   `json:"updatedAt,omitempty"`
}

// DefaultSLODefault — kip shadow (yalnız replay okur; gönderim değişmez).
func DefaultSLODefault() SLODefault {
	return SLODefault{Mode: SLODefaultShadow, AvailabilityTarget: SLODefaultAvailabilityTarget,
		LatencyTarget: SLODefaultLatencyTarget, LatencyBaselineFactor: SLODefaultLatencyFactor}
}

func validSLOTarget(t float64) bool {
	return !math.IsNaN(t) && t >= sloDefaultTargetMin && t <= sloDefaultTargetMax
}

// ValidateSLODefault — SAF: PUT gövdesi kontrolü (okuma tarafı normalize eder).
func ValidateSLODefault(c SLODefault) error {
	if c.Mode != SLODefaultOff && c.Mode != SLODefaultShadow {
		return fmt.Errorf("mode must be off|shadow")
	}
	if !validSLOTarget(c.AvailabilityTarget) || !validSLOTarget(c.LatencyTarget) {
		return fmt.Errorf("targets must be between %.2f and %.4f", sloDefaultTargetMin, sloDefaultTargetMax)
	}
	if math.IsNaN(c.LatencyBaselineFactor) || c.LatencyBaselineFactor < sloDefaultFactorMin || c.LatencyBaselineFactor > sloDefaultFactorMax {
		return fmt.Errorf("latencyBaselineFactor must be between %.0f and %.0f", sloDefaultFactorMin, sloDefaultFactorMax)
	}
	return nil
}

// NormalizeSLODefault — SAF: tanınmayan / aralık dışı alan varsayılana döner.
func NormalizeSLODefault(c SLODefault) SLODefault {
	d := DefaultSLODefault()
	if c.Mode != SLODefaultOff && c.Mode != SLODefaultShadow {
		c.Mode = d.Mode
	}
	if !validSLOTarget(c.AvailabilityTarget) {
		c.AvailabilityTarget = d.AvailabilityTarget
	}
	if !validSLOTarget(c.LatencyTarget) {
		c.LatencyTarget = d.LatencyTarget
	}
	if math.IsNaN(c.LatencyBaselineFactor) || c.LatencyBaselineFactor < sloDefaultFactorMin || c.LatencyBaselineFactor > sloDefaultFactorMax {
		c.LatencyBaselineFactor = d.LatencyBaselineFactor
	}
	return c
}

// ReadSLODefault — kayıtlı blob; satır yok → varsayılan; CH / JSON hatası →
// hata (ayar ekranı varsayılanla dolup kaydı ezmesin).
func (s *Store) ReadSLODefault(ctx context.Context) (SLODefault, error) {
	raw, err := s.GetSetting(ctx, SLODefaultKey)
	if err != nil {
		return SLODefault{}, err
	}
	if len(raw) == 0 {
		return DefaultSLODefault(), nil
	}
	var c SLODefault
	if err := json.Unmarshal(raw, &c); err != nil {
		return SLODefault{}, fmt.Errorf("slo_default blob'u çözülemedi: %w", err)
	}
	return NormalizeSLODefault(c), nil
}

// SaveSLODefault — normalize edilmiş hâli yazar.
func (s *Store) SaveSLODefault(ctx context.Context, c SLODefault) error {
	raw, err := json.Marshal(NormalizeSLODefault(c))
	if err != nil {
		return err
	}
	return s.PutSetting(ctx, SLODefaultKey, raw)
}

// ── Gölge burn hesabı (replay) ─────────────────────────────────────────

// BurnHourCounts — (servis, saat) için 1 / 6 / 24 saatlik pencere sayıları
// (pencere saat kovasının SONUNDA biter: kova + önceki 5 / 23 kova).
type BurnHourCounts struct {
	Service  string
	Hour     int64 // kova başı, unix sn
	T1, E1   uint64
	T6, E6   uint64
	T24, E24 uint64
}

// burnWindowCounts — SAF: politikanın pencere süresine karşılık gelen sayılar.
func burnWindowCounts(c BurnHourCounts, w time.Duration) (total, errs uint64, ok bool) {
	switch w {
	case time.Hour:
		return c.T1, c.E1, true
	case 6 * time.Hour:
		return c.T6, c.E6, true
	case 24 * time.Hour:
		return c.T24, c.E24, true
	}
	return 0, 0, false
}

func burnRateOf(total, errs uint64, target float64) float64 {
	if total == 0 || target >= 1 {
		return 0
	}
	return (float64(errs) / float64(total)) / (1 - target)
}

// ClassifyBurnHour — SAF: BurnPolicies'i (critical önce) evaluator ile aynı
// kuralla uygular: iki pencerede de ≥ SLODefaultMinSpans VE iki hız eşiği.
// Dönen şiddet "" = ihlal yok; fast/slow ateşleyen politikanın hızları.
func ClassifyBurnHour(c BurnHourCounts, target float64) (sev string, fast, slow float64) {
	for _, pol := range BurnPolicies {
		ft, fe, ok1 := burnWindowCounts(c, pol.FastWindow)
		st, se, ok2 := burnWindowCounts(c, pol.SlowWindow)
		if !ok1 || !ok2 || ft < SLODefaultMinSpans || st < SLODefaultMinSpans {
			continue
		}
		f, s := burnRateOf(ft, fe, target), burnRateOf(st, se, target)
		if f >= pol.FastRate && s >= pol.SlowRate {
			return pol.Severity, f, s
		}
	}
	return "", 0, 0
}

// sloDefaultBurnSQL — SAF: SLO'suz servislerin saatlik 1/6/24 sa pencere
// sayıları, YALNIZ ön süzgeçten geçen (herhangi bir politikayı aşabilecek)
// satırlar. service_summary_5m (MV-first), saat kovasına toplanır; pencereler
// RANGE çerçevesiyle (boş saatler pencereyi kaydırmaz). Dış zaman sınırı
// birincil anahtarı budar; LIMIT + max_execution_time.
func sloDefaultBurnSQL(from, to time.Time, explicit []string, target float64) (string, []any) {
	budget := 1 - target
	crit, warn := BurnPolicies[0], BurnPolicies[1]
	excl := ""
	args := []any{from.Add(-24 * time.Hour), to}
	if len(explicit) > 0 {
		excl = " AND service_name NOT IN (?)"
		args = append(args, explicit)
	}
	q := `SELECT service_name, h, t1, e1, t6, e6, t24, e24 FROM (
	SELECT service_name, h, t AS t1, e AS e1,
	  sum(t) OVER w6 AS t6, sum(e) OVER w6 AS e6,
	  sum(t) OVER w24 AS t24, sum(e) OVER w24 AS e24
	FROM (
	  SELECT service_name, toUInt32(toStartOfHour(time_bucket)) AS h,
	    countMerge(span_count_state) AS t,
	    countIfMerge(error_count_state) AS e
	  FROM service_summary_5m
	  WHERE time_bucket >= ? AND time_bucket < ?` + excl + `
	  GROUP BY service_name, h
	)
	WINDOW w6 AS (PARTITION BY service_name ORDER BY h RANGE BETWEEN 18000 PRECEDING AND CURRENT ROW),
	       w24 AS (PARTITION BY service_name ORDER BY h RANGE BETWEEN 82800 PRECEDING AND CURRENT ROW)
)
WHERE h >= ? AND (
  (t1 >= ? AND t6 >= ? AND e1 >= ? * t1 AND e6 >= ? * t6)
  OR (t6 >= ? AND t24 >= ? AND e6 >= ? * t6 AND e24 >= ? * t24))
ORDER BY service_name, h
LIMIT ?
SETTINGS max_execution_time = 20`
	ms := uint64(SLODefaultMinSpans)
	args = append(args, uint32(from.Unix()),
		ms, ms, crit.FastRate*budget, crit.SlowRate*budget,
		ms, ms, warn.FastRate*budget, warn.SlowRate*budget,
		notifyReplayBurnRowsLimit)
	return q, args
}

// sloDefaultMeasuredSQL — SAF: pencerede ≥ SLODefaultMinSpans span'ı olan
// SLO'suz servisler (burn ölçütünün ölçebildiği küme).
func sloDefaultMeasuredSQL(from, to time.Time, explicit []string) (string, []any) {
	excl := ""
	args := []any{from, to}
	if len(explicit) > 0 {
		excl = " AND service_name NOT IN (?)"
		args = append(args, explicit)
	}
	q := `SELECT service_name FROM service_summary_5m
WHERE time_bucket >= ? AND time_bucket < ?` + excl + `
GROUP BY service_name
HAVING countMerge(span_count_state) >= ?
LIMIT ?
SETTINGS max_execution_time = 20`
	args = append(args, uint64(SLODefaultMinSpans), notifyReplayBurnRowsLimit)
	return q, args
}

const (
	notifyReplayBurnRowsLimit   = 20000
	notifyReplayBurnEpisodesMax = 200
)

// SLODefaultBurnHours — ön süzgeçten geçen saatler + ölçülebilen servisler.
// truncated = satır tavanına dayandı.
func (s *Store) SLODefaultBurnHours(ctx context.Context, from, to time.Time, explicit []string, target float64) ([]BurnHourCounts, map[string]bool, bool, error) {
	q, args := sloDefaultBurnSQL(from, to, explicit, target)
	rows, err := s.conn.Query(ctx, q, args...)
	if err != nil {
		return nil, nil, false, err
	}
	var out []BurnHourCounts
	for rows.Next() {
		var c BurnHourCounts
		var h uint32
		if err := rows.Scan(&c.Service, &h, &c.T1, &c.E1, &c.T6, &c.E6, &c.T24, &c.E24); err != nil {
			rows.Close()
			return nil, nil, false, err
		}
		c.Hour = int64(h)
		out = append(out, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, false, err
	}
	trunc := len(out) >= notifyReplayBurnRowsLimit
	mq, margs := sloDefaultMeasuredSQL(from, to, explicit)
	mrows, err := s.conn.Query(ctx, mq, margs...)
	if err != nil {
		return nil, nil, false, err
	}
	defer mrows.Close()
	measured := map[string]bool{}
	for mrows.Next() {
		var svc string
		if err := mrows.Scan(&svc); err != nil {
			return nil, nil, false, err
		}
		measured[svc] = true
	}
	if len(measured) >= notifyReplayBurnRowsLimit {
		trunc = true
	}
	return out, measured, trunc, mrows.Err()
}

// NotifyReplayBurnEpisode — varsayılan hedefle ardışık ihlal saatleri.
type NotifyReplayBurnEpisode struct {
	Service   string  `json:"service"`
	Severity  string  `json:"severity"`  // en ağır saat
	StartedAt int64   `json:"startedAt"` // unix ns
	EndedAt   int64   `json:"endedAt"`
	Hours     int     `json:"hours"`
	FastRate  float64 `json:"fastRate"` // en yüksek hızlı pencere hızı
	SLOSource string  `json:"sloSource"`
	Notified  bool    `json:"notified"` // servisin ±1 sa içinde gönderilmiş Problem bildirimi var
}

// NotifyReplayBurnDefault — replay'in `burnDefault` bölümü. "Fazla" = burn
// ölçütü TETİKLEYİCİ olsaydı gidecek ama bugün gitmemiş bölüm; "eksik" =
// ölçüt KAPI olsaydı tutulacak bugünkü gönderim. İki okuma da açık karar.
type NotifyReplayBurnDefault struct {
	SLOSource          string                    `json:"sloSource"`
	Mode               string                    `json:"mode"`
	AvailabilityTarget float64                   `json:"availabilityTarget"`
	WindowDays         int                       `json:"windowDays"`
	Evaluated          bool                      `json:"evaluated"`
	Error              string                    `json:"error,omitempty"`
	ServicesMeasured   int                       `json:"servicesMeasured"`
	ServicesExplicit   int                       `json:"servicesExplicit"`
	BreachHours        int                       `json:"breachHours"`
	Episodes           int                       `json:"episodes"`
	EpisodesBySeverity map[string]int            `json:"episodesBySeverity"`
	Extra              int                       `json:"extra"`
	SentMeasured       int                       `json:"sentMeasured"`
	Fewer              int                       `json:"fewer"`
	FewerByPriority    map[string]int            `json:"fewerByPriority"`
	SentUnmeasured     int                       `json:"sentUnmeasured"`
	SentExplicit       int                       `json:"sentExplicit"`
	Truncated          bool                      `json:"truncated"`
	List               []NotifyReplayBurnEpisode `json:"list"`
}

// SLODefaultBurnInput — FoldSLODefaultBurn girdisi.
type SLODefaultBurnInput struct {
	From, To  time.Time
	Setting   SLODefault
	Hours     []BurnHourCounts
	Measured  map[string]bool
	Explicit  map[string]bool
	Problems  []Problem
	Sends     map[string]ReplaySend
	Truncated bool
}

// sloDefaultMatchSlack — gönderim ile ihlal saatinin eşleşme toleransı.
const sloDefaultMatchSlack = int64(3600)

var burnSevRank = map[string]int{"critical": 2, "warning": 1}

// NewSLODefaultBurnReport — SAF: hesaplanmamış (kip off / okuma hatası) bölüm.
func NewSLODefaultBurnReport(c SLODefault) NotifyReplayBurnDefault {
	return NotifyReplayBurnDefault{SLOSource: SLODefaultSource, Mode: c.Mode,
		AvailabilityTarget: c.AvailabilityTarget, WindowDays: SLODefaultWindowDays,
		EpisodesBySeverity: map[string]int{}, FewerByPriority: map[string]int{}, List: []NotifyReplayBurnEpisode{}}
}

// FoldSLODefaultBurn — SAF: ihlal saatleri → bölümler; pencere içi gönderilmiş
// Problem bildirimleriyle karşılaştırma. Açık SLO'lu servis hiçbir sayaca
// girmez (yalnız SentExplicit / ServicesExplicit).
func FoldSLODefaultBurn(in SLODefaultBurnInput) NotifyReplayBurnDefault {
	c := NormalizeSLODefault(in.Setting)
	rep := NewSLODefaultBurnReport(c)
	rep.Evaluated, rep.Truncated = true, in.Truncated
	rep.ServicesExplicit = len(in.Explicit)
	for svc := range in.Measured {
		if !in.Explicit[svc] {
			rep.ServicesMeasured++
		}
	}
	fromS, toS := in.From.Unix(), in.To.Unix()

	// Servis başına ihlal saatleri (artan).
	breach := map[string][]int64{}
	var eps []NotifyReplayBurnEpisode
	hours := append([]BurnHourCounts(nil), in.Hours...)
	sort.SliceStable(hours, func(i, j int) bool {
		if hours[i].Service != hours[j].Service {
			return hours[i].Service < hours[j].Service
		}
		return hours[i].Hour < hours[j].Hour
	})
	var cur *NotifyReplayBurnEpisode
	var lastH int64
	for _, h := range hours {
		if in.Explicit[h.Service] || h.Hour < fromS || h.Hour >= toS {
			continue
		}
		sev, fast, _ := ClassifyBurnHour(h, c.AvailabilityTarget)
		if sev == "" {
			continue
		}
		rep.BreachHours++
		breach[h.Service] = append(breach[h.Service], h.Hour)
		if cur != nil && cur.Service == h.Service && h.Hour-lastH == 3600 {
			cur.Hours++
			cur.EndedAt = (h.Hour + 3600) * int64(time.Second)
			if burnSevRank[sev] > burnSevRank[cur.Severity] {
				cur.Severity = sev
			}
			cur.FastRate = math.Max(cur.FastRate, fast)
		} else {
			if cur != nil {
				eps = append(eps, *cur)
			}
			cur = &NotifyReplayBurnEpisode{Service: h.Service, Severity: sev, Hours: 1, FastRate: fast,
				StartedAt: h.Hour * int64(time.Second), EndedAt: (h.Hour + 3600) * int64(time.Second), SLOSource: SLODefaultSource}
		}
		lastH = h.Hour
	}
	if cur != nil {
		eps = append(eps, *cur)
	}

	// Pencere içi gönderilmiş Problem bildirimleri (servis → açılış sn).
	sent := map[string][]int64{}
	for _, p := range in.Problems {
		start := p.StartedAt / int64(time.Second)
		if start < fromS || start >= toS {
			continue
		}
		sd, ok := in.Sends[p.ID]
		if !ok || sd.OK == 0 {
			continue
		}
		switch {
		case p.Service != "" && in.Explicit[p.Service]:
			rep.SentExplicit++
			continue
		case p.Service == "" || !in.Measured[p.Service]:
			rep.SentUnmeasured++
			continue
		}
		rep.SentMeasured++
		sent[p.Service] = append(sent[p.Service], start)
		hb := start / 3600 * 3600
		covered := false
		for _, b := range breach[p.Service] {
			if b >= hb-sloDefaultMatchSlack && b <= hb+sloDefaultMatchSlack {
				covered = true
				break
			}
		}
		if !covered {
			rep.Fewer++
			prio := subjectPriority(sd.FirstSubject)
			if prio == "" {
				prio = "?"
			}
			rep.FewerByPriority[prio]++
		}
	}

	for i := range eps {
		e := &eps[i]
		lo, hi := e.StartedAt/int64(time.Second)-sloDefaultMatchSlack, e.EndedAt/int64(time.Second)+sloDefaultMatchSlack
		for _, t := range sent[e.Service] {
			if t >= lo && t <= hi {
				e.Notified = true
				break
			}
		}
		rep.Episodes++
		rep.EpisodesBySeverity[e.Severity]++
		if !e.Notified {
			rep.Extra++
		}
	}
	sort.SliceStable(eps, func(i, j int) bool {
		if eps[i].Notified != eps[j].Notified {
			return !eps[i].Notified
		}
		return eps[i].StartedAt > eps[j].StartedAt
	})
	if len(eps) > notifyReplayBurnEpisodesMax {
		eps = eps[:notifyReplayBurnEpisodesMax]
	}
	rep.List = append(rep.List, eps...)
	return rep
}
