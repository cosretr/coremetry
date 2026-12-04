package api

import (
	"strings"
	"testing"
)

// v0.10.2536 (chat audit §5) — bağlam şeridindeki aralık seçicisi istemcide
// düz `rangeS`i ayarlar. Öncelik sunucuda değişmez: sorudan çıkarılan pencere
// ("sabah") seçicinin gönderdiği `rangeS`ten (burada 7 gün) güçlüdür. Bu test
// yalnız bugünkü davranışı sabitler; sunucu kodu değişmedi.
func TestChatPickerRangeLosesToQuestionWindow(t *testing.T) {
	loopFirstOff(t)
	setConversationState(t, true)
	rg := newStateRig(t, referansLoop, referansGuided)
	const picked = int64(7 * 86400)
	rg.ask("checkout'ta sabah bir şey mi oldu", map[string]any{"rangeS": picked})
	st := rg.state()
	if !strings.HasPrefix(st.WinLabel, "bu sabah") || st.RangeS <= 0 || st.RangeS == picked || !st.RangeExplicit {
		t.Fatalf("soru penceresi seçiciyi ezmedi: %+v", st)
	}
	calls := rg.tools.snapshot()
	if len(calls) != 1 || int64(calls[0].args["range_s"].(float64)) != st.RangeS {
		t.Fatalf("araç penceresi sorudan değil: %+v (durum %d)", calls, st.RangeS)
	}
}
