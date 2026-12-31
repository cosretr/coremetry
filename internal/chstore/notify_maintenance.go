package chstore

// notify_maintenance.go — bakım penceresinde açıldığı için bildirimi atlanan
// Problem, incident ve exception gruplarının bekleyen listesi (gönderim:
// internal/notify/maintenance_notice.go).
//
// Depolama: ortak durum tablosu saved_views (mimari değişmez 5).
//
//	id            "nmw:" + problemId + ":" + heldAt (kapanış yalnız kendi kaydını kapatır)
//	              incident / exception: "nmx:" + tür + ":" + kimlik + ":" + heldAt
//	              Problem yükselmesi:   "nmx:escalation:" + problemId + ":" + heldAt
//	owner_id      ""                    (sistem satırı)
//	page          "notify-maintenance"  (genel /api/views yazamaz)
//	name          "pending"             ("" = sonuçlandı, mezar taşı)
//	query_string  JSON MaintenanceNotice
//	created_at    atlanma anı
//
// İki önek: v1.0.25 yalnız "nmw:" okur ve her satırı Problem sanır; bulamadığı
// Problem'in kaydını kapatırdı. Yeni türler ona görünmez, onun kayıtları aynen okunur.
// Yükselme kaydını v1.0.26 ve sonrası da tanımaz (kimlik tutmaz): açılış sanıp göndermez.
//
// notification_log işareti seçilmedi: pencere haftalarca sürebilir ve bekleyen
// küme 30 sn'de bir okunur; burada yalnız bekleyenler okunur. Mezar taşlarını
// saatlik süpürücü siler (SweepMaintenanceNotices).

import (
	"context"
	"encoding/json"
	"log"
	"strconv"
	"time"
)

// NotifyMaintenancePage — saved_views page değeri.
const NotifyMaintenancePage = "notify-maintenance"

const (
	notifyMaintenancePrefix     = "nmw:"
	notifyMaintenanceKindPrefix = "nmx:" // incident / exception / yükselme
	notifyMaintenanceEscalation = "escalation"
	// notifyMaintenanceRows — liste ve süpürmenin ortak satır koşulu.
	notifyMaintenanceRows = `(startsWith(id, '` + notifyMaintenancePrefix + `') OR startsWith(id, '` + notifyMaintenanceKindPrefix + `'))`
	// maintenanceNoticeListMax — bir okumada en çok bekleyen (en eskiler önce).
	maintenanceNoticeListMax = 5000
	// maintenanceNoticeLag — satır okuması gecikmiş replikadan gelebilir; bu
	// süre içinde "eski kapanış" ve "satır yok" kesin sayılmaz.
	maintenanceNoticeLag = 5 * time.Minute
	// maintenanceNoticeLogMax — notification_log'un ömrü (TTL 90 gün).
	maintenanceNoticeLogMax = 90 * 24 * time.Hour
	// maintenanceTombstoneKeep — sonuçlanmış kaydın (mezar taşı) ömrü.
	maintenanceTombstoneKeep = 7 * 24 * time.Hour
	// maintenanceSweepMax — bir süpürmede silinen en çok kimlik.
	maintenanceSweepMax = 1000
)

// MaintenanceNotice — bildirimi (açılış ya da yükselme) pencere yüzünden atlanan bir kayıt.
type MaintenanceNotice struct {
	ProblemID string `json:"problemId"` // bildirim kimliği (Problem.ID)
	HeldAt    int64  `json:"heldAt"`    // atlanma anı (unix ns)
	// Kind — "" = Problem (v1.0.25 biçimi), NotifyKindIncident, NotifyKindException.
	Kind string `json:"kind,omitempty"`
	// Service — yalnız kaynak özetinin üyelerinde: özetin sustuğu servis. Üyenin
	// kendi servisi pencerenin dışında olabilir; özeti susturan pencere beklenir.
	Service string `json:"service,omitempty"`
	// Lowered — P1 kaydı, grup P2 iken bırakıldı: P2 kendi kimliğiyle ayrı kayıt,
	// bu kayıt yalnız grubun yeniden P1 olmasını bekler. Satır kimliğine girmez.
	Lowered bool `json:"lowered,omitempty"`
	// Escalated — atlanan açılış değil, açık bir Problem'in yükselmesi (Kind "").
	// Pencere bitince yalnız hâlâ P1 ise bildirilir.
	Escalated bool `json:"escalated,omitempty"`
}

// Fresh — SAF: atlanma, gecikmiş replika okumasını kesin saymayacak kadar yeni mi.
func (m MaintenanceNotice) Fresh(now time.Time) bool {
	return now.UnixNano()-m.HeldAt < int64(maintenanceNoticeLag)
}

// Notified — SAF: lastSend (0 = yok) bu açılışı zaten bildirmiş mi. Ölçü yalnız
// atlanma anıdır, StartedAt DEĞİL: kimliği sabit Problem'lerde (ölümcül
// exception, küme) StartedAt önceki açılışlardan eski olabilir ve onların
// gönderimi bu açılışı bildirilmiş gösterirdi. Yükselme kaydında da aynı ölçü:
// Problem'in pencereden önceki bildirimi yükselmeyi bildirmiş sayılmaz.
func (m MaintenanceNotice) Notified(lastSend int64) bool {
	return lastSend > 0 && lastSend >= m.HeldAt
}

func maintenanceNoticeFromRow(id, owner, name, page, query string) (MaintenanceNotice, bool) {
	if page != NotifyMaintenancePage || owner != "" || name == "" {
		return MaintenanceNotice{}, false
	}
	var m MaintenanceNotice
	if err := json.Unmarshal([]byte(query), &m); err != nil || m.ProblemID == "" || m.HeldAt <= 0 ||
		id != maintenanceNoticeID(m) {
		return MaintenanceNotice{}, false
	}
	switch m.Kind {
	case "":
		return m, true
	case NotifyKindIncident, NotifyKindException:
		return m, !m.Escalated
	}
	return MaintenanceNotice{}, false
}

func maintenanceNoticeID(m MaintenanceNotice) string {
	kind := m.Kind
	if kind == "" && m.Escalated {
		kind = notifyMaintenanceEscalation
	}
	if kind != "" {
		return notifyMaintenanceKindPrefix + kind + ":" + m.ProblemID + ":" + strconv.FormatInt(m.HeldAt, 10)
	}
	return notifyMaintenancePrefix + m.ProblemID + ":" + strconv.FormatInt(m.HeldAt, 10)
}

func maintenanceNoticeRow(m MaintenanceNotice, name string) (SavedView, error) {
	raw, err := json.Marshal(m)
	return SavedView{ID: maintenanceNoticeID(m), Name: name, Page: NotifyMaintenancePage,
		QueryString: string(raw), CreatedAt: m.HeldAt}, err
}

// PutMaintenanceNotices — bekleyen kayıtları tek yazımda ekler (açılış başına satır).
func (s *Store) PutMaintenanceNotices(ctx context.Context, ms []MaintenanceNotice) error {
	return s.writeMaintenanceNotices(ctx, ms, "pending")
}

// ClearMaintenanceNotices — kayıtları tek yazımda kapatır (hepsi ya da hiçbiri).
// DeleteSavedView kullanılmaz: o, satırı göremezse sessizce "silindi" der;
// gönderim bu yazıma bağlıdır.
func (s *Store) ClearMaintenanceNotices(ctx context.Context, ms []MaintenanceNotice) error {
	return s.writeMaintenanceNotices(ctx, ms, "")
}

func (s *Store) writeMaintenanceNotices(ctx context.Context, ms []MaintenanceNotice, name string) error {
	if len(ms) == 0 {
		return nil
	}
	vs := make([]SavedView, len(ms))
	for i, m := range ms {
		v, err := maintenanceNoticeRow(m, name)
		if err != nil {
			return err
		}
		vs[i] = v
	}
	return s.upsertSavedViews(ctx, vs)
}

const maintenanceNoticeListSQL = `
		SELECT id, owner_id, name, page, query_string
		FROM saved_views FINAL
		WHERE page = ? AND owner_id = '' AND ` + notifyMaintenanceRows + ` AND name != ''
		ORDER BY created_at, id
		LIMIT ?
		SETTINGS max_execution_time = 5`

// ListMaintenanceNotices — bekleyen kayıtlar, en eski önce.
func (s *Store) ListMaintenanceNotices(ctx context.Context) ([]MaintenanceNotice, error) {
	rows, err := s.conn.Query(ctx, maintenanceNoticeListSQL, NotifyMaintenancePage, maintenanceNoticeListMax)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MaintenanceNotice
	for rows.Next() {
		var id, owner, name, page, query string
		if err := rows.Scan(&id, &owner, &name, &page, &query); err != nil {
			return nil, err
		}
		if m, ok := maintenanceNoticeFromRow(id, owner, name, page, query); ok {
			out = append(out, m)
		}
	}
	if len(out) >= maintenanceNoticeListMax {
		log.Printf("[notify] bakım bildirimi: bekleyen liste %d satır tavanında; kalanlar sırayla işlenecek", maintenanceNoticeListMax)
	}
	return out, rows.Err()
}

// lastProblemSendsSQL — SAF: kimlik başına son başarılı gönderim anı.
func lastProblemSendsSQL(ids []string, since time.Time) (string, []any) {
	return `
		SELECT related_id, toUnixTimestamp64Nano(max(sent_at)) AS at
		FROM notification_log
		WHERE sent_at >= toDateTime64(?, 9, 'UTC')
		  AND channel_kind NOT IN ('none', 'ignore', 'policy') AND ok = 1
		  AND related_kind IN ('problem', 'watcher', 'incident', 'exception') AND related_id IN (?)
		GROUP BY related_id
		LIMIT ?
		SETTINGS max_execution_time = 10`,
		[]any{chDateTime64Arg(since), ids, len(ids)}
}

// LastProblemSends — kayıtların kimliğine giden son başarılı gönderim
// (kimlik → unix ns; yoksa anahtar yok).
func (s *Store) LastProblemSends(ctx context.Context, ms []MaintenanceNotice) (map[string]int64, error) {
	out := map[string]int64{}
	if len(ms) == 0 {
		return out, nil
	}
	ids := make([]string, len(ms))
	since := ms[0].HeldAt
	for i, m := range ms {
		ids[i] = m.ProblemID
		since = min(since, m.HeldAt)
	}
	since = max(since, time.Now().Add(-maintenanceNoticeLogMax).UnixNano())
	q, args := lastProblemSendsSQL(ids, time.Unix(0, since))
	rows, err := s.conn.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var at int64
		if err := rows.Scan(&id, &at); err != nil {
			return nil, err
		}
		out[id] = at
	}
	return out, rows.Err()
}

// MaintenanceNoticeVerdict sonuçları.
const (
	MaintenanceNoticeWait = "wait" // pencere sürüyor ya da okuma henüz kesin değil
	MaintenanceNoticeSend = "send" // pencere bitti, Problem hâlâ açık
	MaintenanceNoticeDrop = "drop" // kapandı ya da üstlenildi
)

// MaintenanceNoticeVerdict — SAF: bekleyen Problem ya da incident kaydının kararı
// (exception: notify/exception_maintenance.go). p nil = Problem
// satırı okunamadı (hata değil, sonuçta yok); silenced = Problem şu an herhangi
// bir aktif pencerenin içinde.
func MaintenanceNoticeVerdict(m MaintenanceNotice, p *Problem, silenced bool, now time.Time) string {
	fresh := m.Fresh(now)
	switch {
	case p == nil:
		if fresh {
			return MaintenanceNoticeWait
		}
		return MaintenanceNoticeDrop
	case p.Status == "resolved":
		// Kapanış atlanmadan ESKİYSE satır önceki açılışa ait olabilir (aynı
		// kimlikle yeniden açılan Problem, gecikmiş okuma).
		if fresh && p.ResolvedAt != nil && *p.ResolvedAt < m.HeldAt {
			return MaintenanceNoticeWait
		}
		return MaintenanceNoticeDrop
	case silenced:
		return MaintenanceNoticeWait
	case p.Status != "open":
		return MaintenanceNoticeDrop
	}
	return MaintenanceNoticeSend
}

// MaintenanceEscalationVerdict — SAF: yükselme kaydının kararı. Açılışınkinin
// aynısı; ayrıca Problem hâlâ P1 değilse bildirilmez. Satır gecikmiş replikadan
// yükselmeden önceki hâliyle gelmiş olabilir: kayıt yeniyken beklenir.
func MaintenanceEscalationVerdict(m MaintenanceNotice, p *Problem, priority string, silenced bool, now time.Time) string {
	v := MaintenanceNoticeVerdict(m, p, silenced, now)
	if v != MaintenanceNoticeSend || priority == "P1" {
		return v
	}
	if m.Fresh(now) {
		return MaintenanceNoticeWait
	}
	return MaintenanceNoticeDrop
}

// maintenanceSweepListSQL — bütün sürümleri boş adlı ve eski kimlikler. FINAL
// değil: birleşmemiş "pending" sürümü duran kimlik atlanır, yoksa mezar taşı
// silinince kayıt yeniden bekliyor görünürdü.
const maintenanceSweepListSQL = `
		SELECT id
		FROM saved_views
		WHERE page = ? AND owner_id = '' AND (` + notifyMaintenanceRows + ` OR startsWith(id, '` + notifyEnginePrefix + `'))
		GROUP BY id
		HAVING max(name) = '' AND max(version) < ?
		LIMIT ?
		SETTINGS max_execution_time = 10`

const maintenanceSweepDeleteSQL = `ALTER TABLE saved_views DELETE WHERE page = ? AND name = '' AND version < ? AND id IN (?)`

// SweepMaintenanceNotices — cutoff'tan önce sonuçlanmış kayıtların mezar
// taşlarını siler (StartAIChatSweeper). Bekleyen kayda dokunmaz; silinecek
// yoksa mutasyon gönderilmez.
func (s *Store) SweepMaintenanceNotices(ctx context.Context, cutoff time.Time) (int, error) {
	cutNs := uint64(cutoff.UnixNano())
	rows, err := s.conn.Query(ctx, maintenanceSweepListSQL, NotifyMaintenancePage, cutNs, maintenanceSweepMax)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return 0, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil || len(ids) == 0 {
		return 0, err
	}
	if err := s.conn.Exec(ctx, maintenanceSweepDeleteSQL, NotifyMaintenancePage, cutNs, ids); err != nil {
		return 0, err
	}
	s.ctlBump(ctx, ctlSavedViews)
	return len(ids), nil
}
