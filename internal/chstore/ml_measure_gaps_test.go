package chstore

import (
	"testing"
	"time"
)

// "Ölçülemedi" aralıkları: kısa ve eski olan düşer, süren kesinti görünür,
// kapalı dedektör kesinti sayılmaz.
func TestMLMeasureState(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	at := func(min int) int64 { return now.Add(time.Duration(min) * time.Minute).Unix() }
	gap := func(det string, a, b int) MLMeasureGap { return MLMeasureGap{Detector: det, From: at(a), To: at(b)} }
	st := MLMeasureState{Gaps: []MLMeasureGap{gap("svc_error_rate", -8*24*60, -8*24*60+30)}}.
		Advance(map[string]int64{"svc_error_rate": at(-2), "svc_response_time": at(-40)},
			[]MLMeasureGap{gap("svc_error_rate", -60, -45), gap("svc_error_rate", -30, -29)}, now)
	if len(st.Gaps) != 1 || st.Gaps[0].To != at(-45) {
		t.Fatalf("saklanan: %v", st.Gaps)
	}
	cfg := DefaultMLConfig()
	cfg.Enabled = true
	cfg.Detectors["svc_error_rate"], cfg.Detectors["svc_response_time"] = true, true
	if v := st.Visible(cfg, now); len(v) != 2 || !v[1].Open || v[1].Detector != "svc_response_time" || v[1].From != at(-40) {
		t.Fatalf("görünen: %v", v)
	}
	cfg.Detectors["svc_response_time"] = false
	if v := st.Visible(cfg, now); len(v) != 1 {
		t.Fatalf("kapalı dedektör: %v", v)
	}
	cfg.Enabled = false
	if v := (MLMeasureState{Covered: map[string]int64{"svc_error_rate": at(-500)}}).Visible(cfg, now); len(v) != 0 {
		t.Fatalf("motor kapalı: %v", v)
	}
}
