package chstore

// problem_engine_history.go — motorun açtığı ve kapattığı Problemlerin geçmişi
// (system_settings `problem_engine_history`). Gölgede problems tablosuna satır
// yazılmaz; kapanan Problem burada durmazsa dışa aktarmada hiç görünmezdi
// (docs/anomaly/problem-motoru-v2.md §7.5).

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
)

const (
	ProblemEngineHistoryKey = "problem_engine_history"
	engineHistoryMax        = 512 << 10
)

// EngineHistoryRow — `on` kipinde yazılacak satır ve geçişlerin anı.
type EngineHistoryRow struct {
	Problem
	OpenedAt int64 `json:"openedAt,omitempty"` // unix ns; 0 = açılmadan bitti
	P1At     int64 `json:"p1At,omitempty"`     // P1 olduğu an
}

// FitEngineHistory — SAF: en yeni başlayanlar önce; sığmayan en eskiler düşer.
func FitEngineHistory(rows []EngineHistoryRow, limit int) ([]byte, error) {
	rows = slices.Clone(rows)
	slices.SortFunc(rows, func(a, b EngineHistoryRow) int {
		return cmp.Or(cmp.Compare(b.StartedAt, a.StartedAt), cmp.Compare(a.ID, b.ID))
	})
	for i := range rows {
		rows[i].Facts = nil // açıklamanın son satırında aynısı var
	}
	for {
		raw, err := json.Marshal(rows)
		if err != nil || len(raw) <= limit {
			return raw, err
		}
		rows = rows[:len(rows)-len(rows)/8-1]
	}
}

func (s *Store) SaveProblemEngineHistory(ctx context.Context, rows []EngineHistoryRow) error {
	raw, err := FitEngineHistory(rows, engineHistoryMax)
	if err != nil {
		return err
	}
	return s.PutSetting(ctx, ProblemEngineHistoryKey, raw)
}

// GetProblemEngineHistory — hiç yazılmamışsa boş.
func (s *Store) GetProblemEngineHistory(ctx context.Context) ([]EngineHistoryRow, error) {
	raw, err := s.GetSetting(ctx, ProblemEngineHistoryKey)
	if err != nil || len(raw) == 0 {
		return nil, err
	}
	var rows []EngineHistoryRow
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, fmt.Errorf("%s bozuk: %w", ProblemEngineHistoryKey, err)
	}
	for i := range rows {
		attachEngineFacts(&rows[i].Problem)
	}
	return rows, nil
}
