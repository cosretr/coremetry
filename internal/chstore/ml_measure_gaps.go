package chstore

// ml_measure_gaps.go — servis alarmlarının "ölçülemedi" aralıkları
// (system_settings blob'u; tek yazar ML lideri, API okur).

import (
	"context"
	"encoding/json"
	"time"
)

const (
	mlMeasureStateKey = "ml_measure_state"
	mlMeasureGapKeep  = 7 * 24 * time.Hour
	mlMeasureGapMax   = 200
	// mlMeasureGapMin — bundan kısa aralık gösterilmez (5 dk'lık karar penceresi
	// tek dakikalık boşluğu zaten örter).
	mlMeasureGapMin = 3 * 60
	// mlMeasureLate — son yargılanan an tikin bu kadar katı geride kaldıysa
	// ölçüm şu an sürmüyor demektir.
	mlMeasureLate = 3
)

// MLMeasureGap — alarmın ölçülemediği süre [From, To) (unix sn). Open: sürüyor.
type MLMeasureGap struct {
	Detector string `json:"detector"`
	From     int64  `json:"from"`
	To       int64  `json:"to"`
	Open     bool   `json:"open,omitempty"`
}

// MLMeasureState — dedektör → yargılanan son an + ölçülemeyen aralıklar.
type MLMeasureState struct {
	Covered map[string]int64 `json:"covered"`
	Gaps    []MLMeasureGap   `json:"gaps"`
}

// Advance — SAF: yeni kapsam ve aralıklar eklenir, eskiyenler düşer.
func (s MLMeasureState) Advance(covered map[string]int64, lost []MLMeasureGap, now time.Time) MLMeasureState {
	out := MLMeasureState{Covered: covered, Gaps: []MLMeasureGap{}}
	oldest := now.Add(-mlMeasureGapKeep).Unix()
	for _, g := range append(append([]MLMeasureGap(nil), s.Gaps...), lost...) {
		if g.To < oldest || g.To-g.From < mlMeasureGapMin {
			continue
		}
		out.Gaps = append(out.Gaps, g)
	}
	if n := len(out.Gaps); n > mlMeasureGapMax {
		out.Gaps = out.Gaps[n-mlMeasureGapMax:]
	}
	return out
}

// Visible — SAF: gösterilecek aralıklar: saklananlar + şu an ölçülemeyen süre.
// Kapalı dedektörün süresi "ölçülemedi" değildir.
func (s MLMeasureState) Visible(cfg MLConfig, now time.Time) []MLMeasureGap {
	out := []MLMeasureGap{}
	for _, g := range s.Gaps {
		if cfg.DetectorOn(g.Detector) {
			out = append(out, g)
		}
	}
	if !cfg.Enabled {
		return out
	}
	for _, det := range []string{"svc_error_rate", "svc_response_time"} {
		if at := s.Covered[det]; at > 0 && cfg.DetectorOn(det) && now.Unix()-at > int64(mlMeasureLate*cfg.TickSec) {
			out = append(out, MLMeasureGap{Detector: det, From: at, To: now.Unix(), Open: true})
		}
	}
	return out
}

func (s *Store) GetMLMeasureState(ctx context.Context) (MLMeasureState, error) {
	raw, err := s.GetSetting(ctx, mlMeasureStateKey)
	if err != nil || len(raw) == 0 {
		return MLMeasureState{}, err
	}
	var st MLMeasureState
	if err := json.Unmarshal(raw, &st); err != nil {
		return MLMeasureState{}, err
	}
	return st, nil
}

func (s *Store) SaveMLMeasureState(ctx context.Context, st MLMeasureState) error {
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return s.PutSetting(ctx, mlMeasureStateKey, raw)
}
