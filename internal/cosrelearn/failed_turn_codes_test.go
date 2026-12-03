package cosrelearn

import (
	"reflect"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// TestLoopStopReasonCodeTable — v0.10.2533 (chat-improvement dilim 3):
// künyenin HER durma nedeni → başarısız tur gerekçesi. Mevcut üç kod
// (round_cap ailesi, context_overflow) aynen; truncated / empty / deadline
// yeni gerekçeye terfi eder; cevap, iptal, hata ve onay gerekçe doğurmaz.
func TestLoopStopReasonCodeTable(t *testing.T) {
	want := map[string][]string{
		"stop":             nil,
		"round_cap":        {FailRoundCap},
		"call_cap":         {FailRoundCap},
		"token_budget":     {FailRoundCap},
		"cancelled":        nil, // kullanıcı ayrıldı: arıza değil (v0.10.1280)
		"deadline":         {FailDeadline},
		"error":            nil, // etkileşim satırından okunur (TurnFailReasons)
		"approval_pending": nil,
		"truncated":        {FailTruncated},
		"empty":            {FailEmptyTurn},
		"none":             nil,
		"other":            nil,
	}
	for stop := range loopStopKnown {
		if _, ok := want[stop]; !ok {
			t.Errorf("durma nedeni %q tabloda yok: gerekçesi kararlaştırılmalı", stop)
		}
	}
	for stop, w := range want {
		d := LoopStopDetail(LoopShape{Stop: stop, Rounds: 2, Calls: 1, Tools: 12, SchemaBytes: 900})
		if got := LoopStopReasons(d); !reflect.DeepEqual(got, w) {
			t.Errorf("stop=%s → %v, want %v", stop, got, w)
		}
		// overflow eki gerekçeyi bozmaz, context_overflow ekler.
		d = LoopStopDetail(LoopShape{Stop: stop, Overflow: OverflowRetried})
		ww := append(append([]string{}, w...), FailCtxOverflow)
		if got := LoopStopReasons(d); !reflect.DeepEqual(got, ww) {
			t.Errorf("stop=%s overflow → %v, want %v", stop, got, ww)
		}
	}
}

// TestFailReasonsClosedSet — her tablo gerekçesi kapalı kümede (API süzgeci,
// saklı bayrak okuması ve FE etiketi bu kümeden); mevcut kodların sırası aynı.
func TestFailReasonsClosedSet(t *testing.T) {
	known := map[string]bool{}
	for _, k := range FailReasons {
		known[k] = true
	}
	for stop, k := range loopStopFail {
		if !known[k] {
			t.Errorf("stop=%s → %q kapalı kümede değil", stop, k)
		}
	}
	head := []string{FailReask, FailComplaint, FailToolError, FailTimeout, FailRoundCap, FailCtxOverflow, FailVerifyMismatch,
		FailProviderError, FailError, FailEmpty, FailClarifyOnly}
	if !reflect.DeepEqual(FailReasons[:len(head)], head) {
		t.Fatalf("mevcut gerekçelerin sırası değişti: %v", FailReasons)
	}
	// Saklı bayrak (hourly sweep) yeni kodları okurken düşürmez.
	all := []string{FailTruncated, FailEmptyTurn, FailDeadline}
	if got := ParseFailedTurnDetail(FailedTurnDetail(all)); !reflect.DeepEqual(got, all) {
		t.Fatalf("saklı bayrak gidiş-dönüş: %v", got)
	}
}

// TestDetectFailedTurnsNewStops — status=ok kalan kesik / dürüst cümleli boş
// tur ve süre tavanına dayanan tur kuyruğa kendi gerekçesiyle girer.
func TestDetectFailedTurnsNewStops(t *testing.T) {
	rows := []chstore.CosreInteraction{
		ftTurn("t1", "a", 0, "servis-a gecikme neden arttı"),
		ftTurn("t2", "b", 0, "kuyruk-b birikiyor mu"),
		ftTurn("t3", "c", 0, "son bir saatte hata oranı"),
		ftTurn("t4", "d", 0, "servis-d durum"),
	}
	sig := func(id, stop string) chstore.CosreSignal {
		return chstore.CosreSignal{ExchangeID: id, Kind: SigLoopStop, UserEmail: SystemSignalActor,
			Detail: LoopStopDetail(LoopShape{Stop: stop, Rounds: 3, Tools: 12})}
	}
	sigs := []chstore.CosreSignal{sig("t1", "truncated"), sig("t2", "empty"), sig("t3", "deadline"), sig("t4", "cancelled")}
	got := map[string][]string{}
	for _, ft := range DetectFailedTurns(rows, sigs) {
		got[ft.ExchangeID] = ft.Reasons
	}
	want := map[string][]string{"t1": {FailTruncated}, "t2": {FailEmptyTurn}, "t3": {FailDeadline}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
