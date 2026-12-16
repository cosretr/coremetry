package cosrelearn

// loop_health_test.go — v0.10.2532 (chat-improvement dilim 1): künye
// gidiş-dönüşü, eski sırayla yazılmış kayıtların okunması ve "yazılan ama
// okunmayan alan" ratchet'i.

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

// Eski (v0.10.2531) sırayla yazılmış künyeler aynı değerleri vermeli.
func TestParseLoopStopDetailOldOrder(t *testing.T) {
	cases := []struct {
		old  string
		want LoopShape
	}{
		{"stop=stop rounds=3 calls=2 tools=0 schema_bytes=0 loop_first=1 skill_mode=server skills=logs+health sel=signal+state " +
			"loads=1 load_rounds=1 load_err=2 widen=1 misses=search_logs peak_tools=14 peak_bytes=15021 doc_bytes=648 fast_thinking=1",
			LoopShape{Stop: "stop", Rounds: 3, Calls: 2, LoopFirst: true, FastThinking: "1",
				SkillMode: "server", Skills: "logs+health", SkillSel: "signal+state", Loads: 1, LoadRounds: 1, LoadErr: 2, Widen: 1,
				Misses: "search_logs", PeakTools: 14, PeakBytes: 15021, DocBytes: 648}},
		// v0.10.2535 — eski gölge kaydı (skillShadow): would_tools, would_bytes
		// ve route anahtarları okunmaz, kalan alanlar aynı.
		{"stop=stop rounds=1 calls=0 tools=0 schema_bytes=0 skills=logs would_tools=20 would_bytes=100 route=fast misses=get_trace loop_first=1",
			LoopShape{Stop: "stop", Rounds: 1, Skills: "logs", Misses: "get_trace", LoopFirst: true}},
		{"stop=stop rounds=3 calls=2 tools=30 schema_bytes=900 free=1 tier=medium stuck=same_result struct_rounds=1 text_rounds=1 nocall_rounds=1 length_rounds=1",
			LoopShape{Stop: "stop", Rounds: 3, Calls: 2, Tools: 30, SchemaBytes: 900, Free: 1, Tier: "medium", Stuck: "same_result",
				StructRounds: 1, TextRounds: 1, NocallRounds: 1, LengthRounds: 1}},
	}
	for _, c := range cases {
		got := ParseLoopStopDetail(c.old)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("eski sıra okunmadı:\n%q\n got %+v\nwant %+v", c.old, got, c.want)
		}
		// Yeni sırayla yeniden yazılan künye aynı değerlere döner.
		if back := ParseLoopStopDetail(LoopStopDetail(got)); !reflect.DeepEqual(back, c.want) {
			t.Errorf("yeni sıra gidiş-dönüş: %+v", back)
		}
		// Panel iki sıradan da aynı özeti çıkarır.
		at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
		a := AggregateLoopHealth([]LoopStopRecord{{At: at, Detail: c.old}}, 512)
		b := AggregateLoopHealth([]LoopStopRecord{{At: at, Detail: LoopStopDetail(got)}}, 512)
		if !reflect.DeepEqual(a, b) {
			t.Errorf("eski / yeni sıra özeti farklı:\n%+v\n%+v", a, b)
		}
	}
}

// loopRatchetBases — skill kipi etkin taban (kip sayaçları ve listeler
// yazılır). Her alan tabanda yazılır.
func loopRatchetBases() []LoopShape {
	common := LoopShape{Stop: "stop", Rounds: 3, Calls: 2, Tools: 30, SchemaBytes: 900, Overflow: OverflowRetried,
		Free: 1, Tier: "medium", Stuck: "same_result", StructRounds: 1, TextRounds: 1, NocallRounds: 1, LengthRounds: 1,
		FastThinking: "0", Fills: "pod", ArgChecked: 4, ArgBad: 1, ArgBadTools: "query_logs"}
	mode := common
	mode.SkillMode, mode.Skills, mode.SkillSel, mode.Misses = "server", "logs", "signal", "get_trace"
	mode.Loads, mode.LoadRounds, mode.LoadErr, mode.Widen, mode.PeakTools, mode.PeakBytes, mode.DocBytes = 1, 1, 1, 1, 10, 1000, 100
	ex := mode // araç dizisi örnekleri: getirim koşmuş taban (ex / exsim / exfirst yazılır)
	ex.ExRan, ex.Ex, ex.ExSim, ex.ExFirst = true, 1, 40, "resolve_entity"
	return []LoopShape{mode, ex}
}

// loopRatchetAlt — alanın İKİNCİ geçerli değeri (kapalı kümeden). Yeni bir
// LoopShape alanı eklenince buraya değer eklenmeden test kırılır.
var loopRatchetAlt = map[string]any{
	"Stop": "round_cap", "Rounds": 5, "Calls": 7, "Tools": 40, "SchemaBytes": 2000, "Overflow": OverflowFailed,
	"Free": 3, "Tier": "complex", "CueFallback": true, "Stuck": "empty_streak", "Skills": "logs+traces",
	"Misses": "get_trace+search_logs", "StructRounds": 2, "TextRounds": 2, "NocallRounds": 2, "LengthRounds": 2, "LoopFirst": true,
	"SkillMode": "model", "SkillSel": "state", "Loads": 2, "LoadRounds": 2, "LoadErr": 2, "Widen": 2, "HintTools": 2,
	"PeakTools": 20, "PeakBytes": 2000, "DocBytes": 300, "FastThinking": "1", "Fills": "service",
	"ArgChecked": 6, "ArgBad": 2, "ArgBadTools": "query_logs+query_traces",
	"ExRan": true, "Ex": 2, "ExSim": 60, "ExFirst": "find_traces",
}

// loopHealthUnread — RATCHET tabanı: künyede yazılıp panel özetine düşmeyen
// alanlar (gerekçeli). Taban 0; yalnız aşağı.
var loopHealthUnread = map[string]string{}

const loopHealthUnreadBase = 0

// TestLoopHealthReadsEveryField — her LoopShape alanı (1) yazılır, (2)
// ayrıştırıcıdan aynı döner, (3) panel özetini değiştirir. Yeni alan eklenip
// AggregateLoopHealth'te okunmazsa kırılır.
func TestLoopHealthReadsEveryField(t *testing.T) {
	if len(loopHealthUnread) > loopHealthUnreadBase {
		t.Fatalf("okunmayan alan tabanı %d'den büyüdü: %v", loopHealthUnreadBase, loopHealthUnread)
	}
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	agg := func(l LoopShape) LoopHealth {
		return AggregateLoopHealth([]LoopStopRecord{{At: at, Detail: LoopStopDetail(l)}}, 512)
	}
	for _, base := range loopRatchetBases() {
		if got := ParseLoopStopDetail(LoopStopDetail(base)); !reflect.DeepEqual(got, base) {
			t.Fatalf("taban gidiş-dönüş:\n got %+v\nwant %+v", got, base)
		}
	}
	typ := reflect.TypeOf(LoopShape{})
	for i := 0; i < typ.NumField(); i++ {
		name := typ.Field(i).Name
		if _, ok := loopHealthUnread[name]; ok {
			continue
		}
		alt, ok := loopRatchetAlt[name]
		if !ok {
			t.Errorf("yeni alan %s: loopRatchetAlt'a ikinci değer ekle, yaz, ayrıştır ve AggregateLoopHealth'te oku", name)
			continue
		}
		read := false
		for _, base := range loopRatchetBases() {
			l := base
			reflect.ValueOf(&l).Elem().Field(i).Set(reflect.ValueOf(alt))
			if LoopStopDetail(l) == LoopStopDetail(base) {
				continue // bu tabanda yazılmıyor
			}
			if got := ParseLoopStopDetail(LoopStopDetail(l)); !reflect.DeepEqual(got, l) {
				t.Errorf("%s gidiş-dönüş bozuk: %+v", name, got)
				continue
			}
			if !reflect.DeepEqual(agg(l), agg(base)) {
				read = true
				break
			}
		}
		if !read {
			t.Errorf("%s yazılıyor ama panel özeti okumuyor (AggregateLoopHealth)", name)
		}
	}
}

func TestAggregateLoopHealthCounts(t *testing.T) {
	d1 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	d2 := d1.Add(24 * time.Hour)
	recs := []LoopStopRecord{
		{At: d1, Detail: LoopStopDetail(LoopShape{Stop: "stop", Rounds: 2, Calls: 1, Tools: 10, Fills: "pod+env"})},
		{At: d1, Detail: LoopStopDetail(LoopShape{Stop: "truncated", Rounds: 1, LengthRounds: 1})},
		{At: d2, Detail: LoopStopDetail(LoopShape{Stop: "empty", Rounds: 20, Calls: 0})},
		{At: d2, Detail: LoopStopDetail(LoopShape{Stop: "round_cap", Rounds: 8, Calls: 14, Tools: 30})},
		{At: d2, Detail: "garbage"},
	}
	h := AggregateLoopHealth(recs, 512)
	if h.Turns != 4 || h.NoCallTurns != 2 || h.LengthTurns != 1 {
		t.Fatalf("%+v", h)
	}
	if !reflect.DeepEqual(h.Rounds, []LoopHealthCount{{"1", 1}, {"2", 1}, {"8", 1}, {"15+", 1}}) {
		t.Fatalf("rounds %+v", h.Rounds)
	}
	if !reflect.DeepEqual(h.Cats["fills"], []LoopHealthCount{{"env", 1}, {"pod", 1}}) {
		t.Fatalf("fills %+v", h.Cats["fills"])
	}
	if s := h.Sizes["tools"]; s.Turns != 2 || s.Avg != 20 || s.Max != 30 {
		t.Fatalf("tools %+v", s)
	}
	want := []LoopHealthDay{{Day: "2026-12-01", Turns: 2, Truncated: 1}, {Day: "2026-12-02", Turns: 2, Cap: 1, Empty: 1}}
	if !reflect.DeepEqual(h.Daily, want) {
		t.Fatalf("daily %+v", h.Daily)
	}
}

// Tavana değen künye: kırpık sayılır, yarım son öğe atılır.
func TestAggregateLoopHealthClipped(t *testing.T) {
	d := LoopStopDetail(LoopShape{Stop: "stop", Rounds: 1, Skills: "logs", Misses: "get_trace+search_logs"})
	cut := d[:len(d)-3] // "…search_l" gibi yarım ad
	h := AggregateLoopHealth([]LoopStopRecord{{Detail: cut}}, len(cut))
	if h.Clipped != 1 || h.Turns != 1 || len(h.Cats["misses"]) != 0 {
		t.Fatalf("%+v", h)
	}
}

// v0.10.2553 — şema uyarısı sayaçları: sabit alanlar listelerden önce,
// kip kapalıyken (ArgChecked 0) bayt aynı; panel toplamı ve araç sayımı.
func TestLoopStopArgFields(t *testing.T) {
	base := LoopShape{Stop: "stop", Rounds: 2, Calls: 3, Stuck: "same_result", Misses: "get_trace", Skills: "logs", SkillMode: "server"}
	off := LoopStopDetail(base)
	l := base
	l.ArgChecked, l.ArgBad, l.ArgBadTools = 3, 2, "query_logs+query_traces+bad name"
	d := LoopStopDetail(l)
	if !strings.Contains(d, " arg_checked=3 arg_bad=2 ") || len(d)-len(off) > 26+len(" arg_bad_tools=query_logs+query_traces") {
		t.Fatalf("künye: %q", d)
	}
	if strings.Index(d, "arg_checked=") > strings.Index(d, "stuck=") || strings.Index(d, "arg_bad_tools=") > strings.Index(d, "misses=") {
		t.Fatalf("sıra: %q", d)
	}
	clean := base
	clean.ArgChecked = 3
	if strings.Contains(LoopStopDetail(clean), "arg_bad_tools") {
		t.Fatal("uyarısız turda araç listesi yazıldı")
	}
	h := AggregateLoopHealth([]LoopStopRecord{{Detail: d}, {Detail: LoopStopDetail(clean)}, {Detail: off}}, 512)
	if h.Sums["arg_checked"] != 6 || h.Sums["arg_bad"] != 2 {
		t.Fatalf("toplam %+v", h.Sums)
	}
	if !reflect.DeepEqual(h.Cats["arg_bad_tools"], []LoopHealthCount{{"query_logs", 1}, {"query_traces", 1}}) {
		t.Fatalf("araçlar %+v", h.Cats["arg_bad_tools"])
	}
}
