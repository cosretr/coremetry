package chstore

// notify_engine.go — Problem motoru `on` kipindeyken bildirimi düşen eski
// açılışların kaydı (docs/anomaly/problem-motoru-v2.md §5, geri dönüş). Motor
// kapatılınca hâlâ açık olup v2'nin de bildirmediği satırlar bir kez bildirilir:
// eski motor yalnız açılışta bildirir, düşen açılış kendiliğinden geri gelmez.
//
// Depolama bakım kayıtlarıyla ortaktır (saved_views, page "notify-maintenance");
// kimlik öneki "nme:" olduğundan bakım döngüsü ve eski sürümler görmez, mezar
// taşlarını aynı süpürme siler. Bir açılış tek satırdır: kimlik + başlangıç.

import (
	"context"
	"encoding/json"
	"strconv"
)

// Bildirimi kapalı motorun "gönderilirdi" kayıtları — notification_log.error
// (channel_kind='policy', related_id = Problem kimliği). Gönderim değildir.
const (
	EngineWouldSend  = "pm:would_send"
	EngineWouldRaise = "pm:would_raise" // P1'e yükseliş
)

const (
	notifyEnginePrefix  = "nme:"
	engineDroppedMax    = 5000
	engineDroppedActive = "pending"
)

// EngineDropped — bildirimi düşen açılış.
type EngineDropped struct {
	ProblemID string `json:"problemId"`
	StartedAt int64  `json:"startedAt"`
	At        int64  `json:"at"` // düşme anı
}

// Key — açılışın kimliği.
func (d EngineDropped) Key() string {
	return d.ProblemID + ":" + strconv.FormatInt(d.StartedAt, 10)
}

func engineDroppedRow(d EngineDropped, name string) (SavedView, error) {
	raw, err := json.Marshal(d)
	return SavedView{ID: notifyEnginePrefix + d.Key(), Name: name, Page: NotifyMaintenancePage,
		QueryString: string(raw), CreatedAt: d.At}, err
}

func (s *Store) writeEngineDropped(ctx context.Context, ds []EngineDropped, name string) error {
	if len(ds) == 0 {
		return nil
	}
	vs := make([]SavedView, len(ds))
	for i, d := range ds {
		v, err := engineDroppedRow(d, name)
		if err != nil {
			return err
		}
		vs[i] = v
	}
	return s.upsertSavedViews(ctx, vs)
}

// PutEngineDropped — düşen açılışı kaydeder.
func (s *Store) PutEngineDropped(ctx context.Context, d EngineDropped) error {
	return s.writeEngineDropped(ctx, []EngineDropped{d}, engineDroppedActive)
}

// ClearEngineDropped — kayıtları tek yazımda kapatır.
func (s *Store) ClearEngineDropped(ctx context.Context, ds []EngineDropped) error {
	return s.writeEngineDropped(ctx, ds, "")
}

const engineDroppedListSQL = `
		SELECT query_string
		FROM saved_views FINAL
		WHERE page = ? AND owner_id = '' AND startsWith(id, '` + notifyEnginePrefix + `') AND name != ''
		ORDER BY created_at, id
		LIMIT ?
		SETTINGS max_execution_time = 5`

// ListEngineDropped — bekleyen kayıtlar, en eski önce.
func (s *Store) ListEngineDropped(ctx context.Context) ([]EngineDropped, error) {
	rows, err := s.conn.Query(ctx, engineDroppedListSQL, NotifyMaintenancePage, engineDroppedMax)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EngineDropped
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var d EngineDropped
		if json.Unmarshal([]byte(raw), &d) == nil && d.ProblemID != "" {
			out = append(out, d)
		}
	}
	return out, rows.Err()
}

// EngineProblemRows — verilen kimliklerin pm: satırları, kapanmışlar dahil.
func (s *Store) EngineProblemRows(ctx context.Context, ids []string) ([]Problem, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	return s.ListProblems(ctx, ProblemFilter{IDs: ids, Limit: len(ids)})
}
