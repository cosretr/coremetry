package chstore

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/ClickHouse/clickhouse-go/v2/lib/proto"
)

// MaintenanceWindow is an operator-declared time range during
// which alert notifications are suppressed. Problems still
// open + auto-resolve as usual (so the timeline survives the
// review afterwards), but the live fan-out to Slack / email
// / Zoom / etc. skips while the window is active.
//
// Match-mode on Service:
//   - "*"             → global silence (everything)
//   - "<exact name>"  → single-service silence
//   - "name*"         → prefix match (e.g. "payment*"
//     covers payment-api, payment-worker, …)
//
// Severity filter:
//   - "*"             → all severities
//   - "info" / "warning" / "critical" → only that severity
//
// Disabled = soft delete for audit trail. ListMaintenanceWindows
// hides disabled rows by default; the admin UI offers a
// "show disabled" toggle for a forensic review.
type MaintenanceWindow struct {
	ID        string `json:"id"`
	Service   string `json:"service"`
	Severity  string `json:"severity"`
	StartAt   int64  `json:"startAt"`
	EndAt     int64  `json:"endAt"`
	Reason    string `json:"reason"`
	CreatedBy string `json:"createdBy"`
	CreatedAt int64  `json:"createdAt"`
	Disabled  bool   `json:"disabled"`

	// Recurrence — nil = tek seferlik pencere. Doluysa StartAt/EndAt yalnız
	// İLK açılıştır; susturma kuraldan hesaplanır (maintenance_recurrence.go).
	Recurrence *Recurrence `json:"recurrence,omitempty"`
	// RecurrenceError — saklı kural okunamadı. Böyle bir pencere SUSTURMAZ,
	// StartAt/EndAt aralığında bile.
	RecurrenceError string `json:"recurrenceError,omitempty"`
	// recurrenceRaw — saklı metin, olduğu gibi: tam satır yazımında (kapatma)
	// okunamayan kural da kaybolmadan taşınır.
	recurrenceRaw string
}

// ActiveAt — pencere (servis ve şiddetten bağımsız) t anında açık mı.
func (w MaintenanceWindow) ActiveAt(t time.Time) bool {
	switch {
	case w.Disabled || w.RecurrenceError != "":
		return false
	case w.Recurrence != nil:
		return ActiveAt(*w.Recurrence, t)
	default:
		tns := t.UnixNano()
		return tns >= w.StartAt && tns <= w.EndAt
	}
}

// NextOccurrence — t anında süren ya da t'den sonraki ilk açılış; kalmadıysa
// (geçmiş, kapalı, kuralı okunamayan) ok=false.
func (w MaintenanceWindow) NextOccurrence(t time.Time) (o Occurrence, ok bool) {
	switch {
	case w.Disabled || w.RecurrenceError != "":
		return o, false
	case w.Recurrence != nil:
		if next := Occurrences(*w.Recurrence, t, 1); len(next) == 1 {
			return next[0], true
		}
		return o, false
	default:
		return Occurrence{Start: time.Unix(0, w.StartAt), End: time.Unix(0, w.EndAt)}, t.UnixNano() <= w.EndAt
	}
}

// ErrMaintenanceWindowNotFound: verilen kimlikte açık (kapatılmamış) pencere yok.
var ErrMaintenanceWindowNotFound = errors.New("maintenance window not found")

// ErrMaintenanceRecurrenceUnavailable: recurrence kolonu henüz yok (küme
// kipinde DDL ertelenir); kural yazılsaydı sessizce tek seferlik olurdu.
var ErrMaintenanceRecurrenceUnavailable = errors.New("recurring maintenance windows are not available yet: the maintenance_windows table is missing the recurrence column")

// probeMaintenanceRecurrenceCol — kolon şemada mı (system.columns metadata).
func (s *Store) probeMaintenanceRecurrenceCol(ctx context.Context) (bool, error) {
	var n uint64
	err := s.conn.QueryRow(ctx,
		`SELECT count() FROM system.columns
		 WHERE database = currentDatabase() AND table = 'maintenance_windows'
		   AND name = 'recurrence'
		 SETTINGS max_execution_time = 5`).Scan(&n)
	return err == nil && n == 1, err
}

// reprobeMaintenanceRecurrenceCol — bayrağın güncel hâli; false ise yeniden
// dener (false → true bir kez loglanır). Ertelenen DDL sonrasının yanında her
// okuma ve yazma da buradan geçer: kolonu başka bir pod'un DDL'i indirdiyse bu
// pod, restart beklemeden tekrarlayan pencereleri görür. Kolon yokken bedeli
// 30 saniyede bir metadata okumasıdır.
func (s *Store) reprobeMaintenanceRecurrenceCol(ctx context.Context) bool {
	if s.hasMaintenanceRecurrenceCol.Load() {
		return true
	}
	if ok, _ := s.probeMaintenanceRecurrenceCol(ctx); ok && s.hasMaintenanceRecurrenceCol.CompareAndSwap(false, true) {
		log.Printf("[chstore] maintenance_windows.recurrence görüldü — tekrarlayan bakım pencereleri devrede (restart gerekmedi)")
	}
	return s.hasMaintenanceRecurrenceCol.Load()
}

// isMissingColumn: bağlanılan sunucu kolonu tanımıyor; SELECT 47
// (UNKNOWN_IDENTIFIER), INSERT 16 (NO_SUCH_COLUMN_IN_TABLE) döner.
func isMissingColumn(err error) bool {
	var ex *proto.Exception
	return errors.As(err, &ex) && (ex.Code == 47 || ex.Code == 16)
}

// maintenanceSelectCols: liste ve nokta okumanın ortak kolonları;
// scanMaintenanceWindow ile aynı sırada. Kolon yoksa eski sorgu.
func maintenanceSelectCols(recurrence bool) string {
	cols := `id, service, severity,
		       toUnixTimestamp64Nano(start_at),
		       toUnixTimestamp64Nano(end_at),
		       reason, created_by,
		       toUnixTimestamp64Nano(created_at),
		       disabled`
	if recurrence {
		cols += `, recurrence`
	}
	return cols
}

func scanMaintenanceWindow(rows driver.Rows, recurrence bool) (MaintenanceWindow, error) {
	var w MaintenanceWindow
	var dis uint8
	dest := []any{&w.ID, &w.Service, &w.Severity,
		&w.StartAt, &w.EndAt, &w.Reason, &w.CreatedBy,
		&w.CreatedAt, &dis}
	if recurrence {
		dest = append(dest, &w.recurrenceRaw)
	}
	if err := rows.Scan(dest...); err != nil {
		return w, err
	}
	w.Disabled = dis != 0
	if w.recurrenceRaw != "" {
		if rule, err := ParseRecurrence([]byte(w.recurrenceRaw)); err != nil {
			w.RecurrenceError = err.Error()
			logUnreadableRecurrence(w)
		} else {
			w.Recurrence = &rule
		}
	}
	return w, nil
}

// unreadableRecurrences — loglanan (kimlik, metin) çiftleri: bildirim yolu
// listeyi 30 saniyede bir okur, aynı bozuk kural her seferinde loglanmaz.
var unreadableRecurrences sync.Map

func logUnreadableRecurrence(w MaintenanceWindow) {
	if _, seen := unreadableRecurrences.LoadOrStore([2]string{w.ID, w.recurrenceRaw}, true); !seen && !w.Disabled {
		log.Printf("[maintenance] window %s: stored rule is unreadable, it does NOT silence anything: %s", w.ID, w.RecurrenceError)
	}
}

// ListMaintenanceWindows returns every active or future
// window, sorted earliest-end first so the about-to-expire
// row is on top (typical operator question: "how much longer
// is this silenced?"). Past + disabled rows are hidden.
//
// Tekrarlayan pencere, ilk açılışı (end_at) geçmişte kalsa da listelenir ve
// başa sıralanır (LIMIT onu düşürmesin). until'i geçmiş kuralı SQL, LIMIT'ten
// ÖNCE eler; açılışı kalmamış olanların kesin elemesi Go'dadır.
func (s *Store) ListMaintenanceWindows(ctx context.Context, includeDisabled bool) ([]MaintenanceWindow, error) {
	recurrence := s.reprobeMaintenanceRecurrenceCol(ctx) // tek anlık görüntü (SQL == Scan)
	out, err := s.queryMaintenanceWindows(ctx, recurrence, maintenanceListTail(includeDisabled, recurrence))
	if recurrence && isMissingColumn(err) {
		// Kolon bu sunucuya henüz inmemiş (probe başka bir replikayı gördü).
		// Hata dönmek yeni açılan pod'da BÜTÜN pencereleri etkisiz bırakırdı.
		out, err = s.queryMaintenanceWindows(ctx, false, maintenanceListTail(includeDisabled, false))
	}
	if err != nil || includeDisabled {
		return out, err
	}
	if len(out) >= maintenanceListLimit {
		log.Printf("[maintenance] window list hit its %d row limit; windows beyond it do NOT silence anything", maintenanceListLimit)
	}
	now := time.Now()
	return slices.DeleteFunc(out, func(w MaintenanceWindow) bool {
		if w.Recurrence == nil {
			return false // tek seferlik satırı SQL eledi; okunamayan kural görünür kalır
		}
		_, ok := w.NextOccurrence(now)
		return !ok
	}), nil
}

const maintenanceListLimit = 500

// maintenanceLiveRule: until'i geçmemiş kural. İki günlük pay, son açılışın
// ertesi güne sarkması ve UTC'nin gerisindeki dilimler içindir. until'i boş ya
// da okunamayan kural ELENMEZ. Date32: kural yılı 2200'e kadar geçerli.
const maintenanceLiveRule = "(recurrence != '' AND ifNull(toDate32OrNull(JSONExtractString(recurrence, 'until')) >= toDate32(now('UTC')) - 2, 1))"

// maintenanceListTail — SAF: listenin WHERE / ORDER BY / LIMIT'i.
func maintenanceListTail(includeDisabled, recurrence bool) string {
	where, order := "disabled = 0 AND end_at >= now()", "end_at ASC"
	if includeDisabled {
		// Son 30 günde oluşturulan YA DA son yazımı (kapatma) son 30 günde
		// olan satırlar. İkinci koşul, created_at artık silmede bugüne
		// dönmediği için gerekli: yoksa eski bir pencere kapatılır kapatılmaz
		// bu görünümden düşerdi.
		where = "created_at >= now() - INTERVAL 30 DAY OR version >= toUnixTimestamp64Nano(now64(9) - INTERVAL 30 DAY)"
	}
	if recurrence {
		order = maintenanceLiveRule + " DESC, " + order
		if includeDisabled {
			where += " OR (disabled = 0 AND recurrence != '')"
		} else {
			where = "disabled = 0 AND (end_at >= now() OR " + maintenanceLiveRule + ")"
		}
	}
	return "WHERE " + where + `
		ORDER BY ` + order + `
		LIMIT ` + strconv.Itoa(maintenanceListLimit)
}

func (s *Store) queryMaintenanceWindows(ctx context.Context, recurrence bool, tail string, args ...any) ([]MaintenanceWindow, error) {
	rows, err := s.conn.Query(ctx, `
		SELECT `+maintenanceSelectCols(recurrence)+`
		FROM maintenance_windows FINAL
		`+tail+`
		SETTINGS max_execution_time = 10`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MaintenanceWindow
	for rows.Next() {
		w, err := scanMaintenanceWindow(rows, recurrence)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// UpsertMaintenanceWindow writes / updates a window. ID set
// by caller (new rows generated upstream); ReplacingMergeTree
// keyed by id so re-upsert replaces the WHOLE row: created_at
// de taşınır (0 = yeni satır, şimdi).
func (s *Store) UpsertMaintenanceWindow(ctx context.Context, w MaintenanceWindow) error {
	rule := w.recurrenceRaw
	if rule == "" && w.Recurrence != nil {
		raw, err := json.Marshal(w.Recurrence)
		if err != nil {
			return err
		}
		rule = string(raw)
	}
	cols := "id, service, severity, start_at, end_at, reason, created_by, created_at, disabled"
	recurrence := s.reprobeMaintenanceRecurrenceCol(ctx)
	if recurrence {
		cols += ", recurrence"
	} else if rule != "" {
		return ErrMaintenanceRecurrenceUnavailable
	}
	b, err := s.conn.PrepareBatch(ctx, "INSERT INTO maintenance_windows ("+cols+")")
	if recurrence && isMissingColumn(err) {
		// ALTER bu sunucuya henüz inmemiş: kural varsa sessizce düşürülmez,
		// yoksa satır kolon anılmadan yazılır.
		if rule != "" {
			return ErrMaintenanceRecurrenceUnavailable
		}
		recurrence = false
		b, err = s.conn.PrepareBatch(ctx, "INSERT INTO maintenance_windows ("+strings.TrimSuffix(cols, ", recurrence")+")")
	}
	if err != nil {
		return err
	}
	var dis uint8
	if w.Disabled {
		dis = 1
	}
	sev := w.Severity
	if sev == "" {
		sev = "*"
	}
	created := time.Now()
	if w.CreatedAt > 0 {
		created = time.Unix(0, w.CreatedAt)
	}
	args := []any{
		w.ID, w.Service, sev,
		time.Unix(0, w.StartAt).UTC(),
		time.Unix(0, w.EndAt).UTC(),
		w.Reason, w.CreatedBy, created.UTC(), dis,
	}
	if recurrence {
		args = append(args, rule)
	}
	if err := b.Append(args...); err != nil {
		return err
	}
	return b.Send()
}

// DeleteMaintenanceWindow soft-deletes by upserting with
// disabled=1. Preserves the row for audit trail.
//
// Satır KİMLİKLE okunur. Eskiden son 30 günde oluşturulanların listesinde
// aranıyordu: daha eski bir pencere bulunamıyor, fonksiyon yine de nil dönüyor
// ve pencere susturmaya devam ederken denetime "silindi" yazılıyordu.
// Bulunamayan ya da zaten kapalı kimlik ErrMaintenanceWindowNotFound döner;
// başarıda kapatılan satır döner (denetim kaydı için).
//
// Bağlanılan sunucuda recurrence kolonu yoksa satır kolonsuz okunur ve kuralı
// olup olmadığı BİLİNEMEZ. Bitişi geçmiş açık satır büyük olasılıkla
// tekrarlayandır (süresi dolan tek seferlik pencere listede görünmez): kuralı
// silerek kapatmak yerine ErrMaintenanceRecurrenceUnavailable döner. Bitişi
// gelmemiş satır kapatılır ve belirsizlik loglanır.
func (s *Store) DeleteMaintenanceWindow(ctx context.Context, id string) (MaintenanceWindow, error) {
	const byID = "WHERE id = ? AND disabled = 0\n\t\tLIMIT 1"
	recurrence := s.reprobeMaintenanceRecurrenceCol(ctx)
	rows, err := s.queryMaintenanceWindows(ctx, recurrence, byID, id)
	ruleUnknown := recurrence && isMissingColumn(err)
	if ruleUnknown {
		rows, err = s.queryMaintenanceWindows(ctx, false, byID, id)
	}
	if err != nil {
		return MaintenanceWindow{}, err
	}
	if len(rows) == 0 {
		return MaintenanceWindow{}, ErrMaintenanceWindowNotFound
	}
	w := rows[0]
	if ruleUnknown {
		if w.EndAt < time.Now().UnixNano() {
			return MaintenanceWindow{}, ErrMaintenanceRecurrenceUnavailable
		}
		log.Printf("[maintenance] window %s: closing without the recurrence column, a stored rule (if any) is not carried over", w.ID)
	}
	w.Disabled = true
	return w, s.UpsertMaintenanceWindow(ctx, w)
}

// IsMaintenanceActive reports whether any non-disabled window
// matches (service, severity, now). Used by the evaluator +
// anomaly detector to skip notification fan-out without
// blocking the problem-state machine (problems still open +
// resolve as usual; only the notify is suppressed).
//
// The list is small (typically <100 entries even on busy
// stacks) so we scan in Go rather than a per-call CH query.
// Caller is expected to refresh the list periodically — the
// evaluator does this once per tick.
func IsMaintenanceActive(windows []MaintenanceWindow, service, severity string, t time.Time) bool {
	for _, w := range windows {
		if !w.ActiveAt(t) {
			continue
		}
		if !matchSeverity(w.Severity, severity) {
			continue
		}
		if !matchService(w.Service, service) {
			continue
		}
		return true
	}
	return false
}

func matchSeverity(pattern, actual string) bool {
	if pattern == "" || pattern == "*" {
		return true
	}
	return strings.EqualFold(pattern, actual)
}

func matchService(pattern, actual string) bool {
	if pattern == "" || pattern == "*" {
		return true
	}
	// Suffix-* wildcard: "payment*" matches "payment-api".
	if strings.HasSuffix(pattern, "*") {
		prefix := strings.TrimSuffix(pattern, "*")
		return strings.HasPrefix(actual, prefix)
	}
	return strings.EqualFold(pattern, actual)
}
