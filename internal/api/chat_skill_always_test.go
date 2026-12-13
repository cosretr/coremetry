package api

import (
	"reflect"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/cosrelearn"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// 2026-12-13 (operatör: "bu tarz sorunlar olmasın, toolları iyileştir ve
// artır") — skill kipinde sorunun gerektirdiği temel araç sunulmuyordu: pod
// sayfasında "hata var mı" turu health + metrics ile açıldı, pod alan
// find_traces / search_logs listede yoktu; 30 günlük kayıtta 85 load_skill
// çağrısının 46'sı yalnız 12'lik tablodan bir aracı açmak içindi.
//
// Kural: sunucu hangi skill'i seçerse seçsin (ya da hiç seçmesin) 12
// döngü-önce aracının tamamı her turda sunulur; skill yalnız uzman araç
// penceresini değiştirir.
func TestSkillOfferAlwaysHasEveryChatTool(t *testing.T) {
	universe := skillTestUniverse(t, true)
	turns := map[string]*skillTurn{
		"varsayılan":     planSkillTurn(skillPlanIn{Mode: chstore.CosreSkillModeServer}),
		"model kipi":     planSkillTurn(skillPlanIn{Mode: chstore.CosreSkillModeModel}),
		"yalnız metrics": newSkillTurn(chstore.CosreSkillModeServer, mcptools.SkillMetrics),
		"yalnız bilgi":   newSkillTurn(chstore.CosreSkillModeServer, mcptools.SkillKnowledge),
	}
	for label, st := range turns {
		offered := lfSpecNames(st.offer(universe, nil))
		for _, n := range mcptools.LoopFirstNames() {
			if !containsString(offered, n) {
				t.Errorf("%s: %s sunulmadı: %v", label, n, offered)
			}
		}
	}
	// Skill yalnız uzman pencereyi seçer: metrics odağında pod araçları açık,
	// başka skill'in uzman aracı kapalı.
	metrics := lfSpecNames(turns["yalnız metrics"].offer(universe, nil))
	if !containsString(metrics, "get_pod_health") || containsString(metrics, "get_log_histogram") {
		t.Errorf("metrics odağı: kendi uzman araçları açık, logs'unkiler kapalı olmalı: %v", metrics)
	}
	// Odak yokken (varsayılan küme) uzman araç sunulmaz.
	for _, n := range lfSpecNames(turns["varsayılan"].offer(universe, nil)) {
		if mcptools.IsSkillExtra(n) {
			t.Errorf("varsayılan kümede uzman araç olmamalı: %s", n)
		}
	}
}

// Bir araç sonucunun yönlendirme alanlarında adı geçen uzman araçlar (SAF).
func TestSkillHintTools(t *testing.T) {
	for _, c := range []struct {
		name, content string
		want          []string
	}{
		{"hata ipucu", `{"error":"endpoint_not_found","retryable":false,"hint":"yazımı near ile doğrula ya da list_operations kullan; yol UYDURMA"}`, []string{"list_operations"}},
		{"uyarı", `{"rows":[],"warnings":["pod kapsamı uygulanmadı","sayı için get_log_histogram, desen için log_patterns"]}`, []string{"get_log_histogram", "log_patterns"}},
		{"tekrar tek sayılır", `{"hint":"trace_stats, sonra yine trace_stats"}`, []string{"trace_stats"}},
		{"temel araç uzman değil", `{"hint":"find_traces ya da search_logs pod=x"}`, nil},
		{"bilinmeyen ad", `{"hint":"uydurma_arac kullan"}`, nil},
		{"veri alanı taranmaz", `{"rows":[{"message":"list_operations failed"}],"note":"trace_stats"}`, nil},
		{"iç içe hint taranmaz", `{"data":{"hint":"trace_stats"}}`, nil},
		{"uyarı biçimi bozuksa ipucu yine okunur", `{"hint":"list_operations kullan","warnings":[{"code":"x"}]}`, []string{"list_operations"}},
		{"ipucu nesneyse uyarı yine okunur", `{"hint":{"t":"x"},"warnings":["trace_stats"]}`, []string{"trace_stats"}},
		{"JSON değil", `list_operations kullan "hint"`, nil},
		{"boş", ``, nil},
	} {
		if got := skillHintTools(c.content); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, beklenen %v", c.name, got, c.want)
		}
	}
}

// Sonucun adını verdiği uzman araç sonraki turda açılır: load_skill turu
// gerekmez. Tavan: alışveriş başına SkillHintPinsMax.
func TestSkillNoteResultOpensNamedTool(t *testing.T) {
	universe := skillTestUniverse(t, true)
	st := planSkillTurn(skillPlanIn{Mode: chstore.CosreSkillModeServer})
	st.xch = &chatExchange{}
	first := lfSpecNames(st.plan(stepInput{Specs: universe}, stepPlan{}).Specs)
	if containsString(first, "list_operations") {
		t.Fatalf("ön koşul: list_operations varsayılan kümede sunulmamalı: %v", first)
	}
	// Sunulan araç ve evrende olmayan ad sayılmaz.
	st.noteResult(`{"hint":"search_logs ya da uydurma_arac"}`)
	if st.hintTools != 0 || len(st.pinned) != 0 {
		t.Fatalf("sunulan / bilinmeyen ad açılmamalı: %d %v", st.hintTools, st.pinned)
	}
	st.noteResult(`{"error":"endpoint_not_found","retryable":false,"hint":"list_operations kullan"}`)
	st.noteResult(`{"error":"endpoint_not_found","retryable":false,"hint":"list_operations kullan"}`) // ikinci kez sayılmaz
	next := lfSpecNames(st.plan(stepInput{Specs: universe}, stepPlan{}).Specs)
	if !containsString(next, "list_operations") || st.hintTools != 1 {
		t.Fatalf("adı verilen araç sonraki turda açılmalı (hintTools=%d): %v", st.hintTools, next)
	}
	if len(next) != len(first)+1 {
		t.Errorf("yalnız adı verilen araç eklenmeli: %d → %d", len(first), len(next))
	}
	if d := cosrelearn.LoopStopDetail(st.xch.loopShape); !strings.Contains(d, " hint_tools=1") {
		t.Errorf("künyede hint_tools=1 yok: %q", d)
	}
	// Tavan.
	st.noteResult(`{"warnings":["trace_stats get_trace get_log_histogram log_patterns get_pod_health list_pods"]}`)
	if len(st.pinned) != mcptools.SkillHintPinsMax || st.hintTools != mcptools.SkillHintPinsMax {
		t.Errorf("alışveriş başına en çok %d araç: %d (%v)", mcptools.SkillHintPinsMax, st.hintTools, st.pinned)
	}
	// Tavan turu son normal turun listesini taşır; açılan araç çağrılınca kalır.
	capTurn := lfSpecNames(st.plan(stepInput{Specs: universe, Kind: stepCap}, stepPlan{}).Specs)
	if !reflect.DeepEqual(capTurn, next) {
		t.Errorf("tavan turu son listeyi aynen taşımalı: %v", capTurn)
	}
	(*skillTurn)(nil).noteResult(`{"hint":"list_operations"}`) // nil alıcı no-op
}

// Çağrılmış araçlar tavanı doldursa da odak skill'in penceresi boş kalmaz ve
// load_skill görülmemiş aracı "açık" saymaz.
func TestSkillWindowSurvivesFullCeiling(t *testing.T) {
	universe := skillTestUniverse(t, true)
	st := newSkillTurn(chstore.CosreSkillModeServer, mcptools.SkillLogs)
	called := map[string]bool{}
	for _, sp := range universe {
		if mcptools.IsSkillExtra(sp.Name) && mcptools.SkillChatHome(sp.Name) != mcptools.SkillLogs && len(called) < mcptools.SkillMaxTools {
			called[sp.Name] = true
		}
	}
	offered := lfSpecNames(st.offer(universe, called))
	logs := 0
	for _, n := range offered {
		if mcptools.SkillChatHome(n) == mcptools.SkillLogs && mcptools.IsSkillExtra(n) {
			logs++
		}
	}
	if logs != skillWindowMin || st.shown < skillWindowMin {
		t.Errorf("tavan doluyken pencerede %d uzman araç olmalı: %d (shown=%d): %v", skillWindowMin, logs, st.shown, offered)
	}
	for n := range called {
		if !containsString(offered, n) {
			t.Errorf("çağrılmış araç düşmemeli: %s", n)
		}
	}
}

// v0.10.2629 — sunucu birden çok skill seçtiğinde yalnız odağın uzman araçları
// açılıyordu: endpoint sayfasının hazır sorusunda odak traces, modelin istediği
// get_operation_health health'teydi ve bir load_skill turuna mal oluyordu.
// Odak dışındaki etkin skill'ler en öncelikli uzman araçlarını pencereye katar.
func TestSkillSecondaryActiveSkillsContributeTopExtras(t *testing.T) {
	universe := skillTestUniverse(t, true)
	by := map[string]copilot.ToolSpec{}
	for _, sp := range universe {
		by[sp.Name] = sp
	}
	extrasOf := func(offered []string, skill string) []string {
		var out []string
		for _, n := range skillExtrasIn(skill, by) {
			if containsString(offered, n) {
				out = append(out, n)
			}
		}
		return out
	}
	st := newSkillTurn(chstore.CosreSkillModeServer, mcptools.SkillTraces, mcptools.SkillHealth)
	offered := lfSpecNames(st.offer(universe, nil))
	health := skillExtrasIn(mcptools.SkillHealth, by)
	if got := extrasOf(offered, mcptools.SkillHealth); !reflect.DeepEqual(got, health[:skillSecondaryExtras]) {
		t.Errorf("ikincil skill en öncelikli %d uzman aracını katmalı: %v (kayıt sırası %v)", skillSecondaryExtras, got, health)
	}
	if !containsString(offered, "get_operation_health") || !containsString(offered, "trace_stats") {
		t.Errorf("odak traces + ikincil health: iki skill'in de ilk aracı açık olmalı: %v", offered)
	}
	if got := extrasOf(offered, mcptools.SkillTraces); len(got) < skillWindowMin+2 {
		t.Errorf("odak penceresi daralmamalı: %v", got)
	}
	// Tek skill: ikincil yok, liste eskisi gibi.
	solo := lfSpecNames(newSkillTurn(chstore.CosreSkillModeServer, mcptools.SkillTraces).offer(universe, nil))
	if got := extrasOf(solo, mcptools.SkillHealth); len(got) != 0 {
		t.Errorf("etkin olmayan skill'in uzman aracı sunulmamalı: %v", got)
	}
	// Beş etkin skill: odak dışında en çok skillSecondaryMax skill katkı verir.
	five := newSkillTurn(chstore.CosreSkillModeServer, mcptools.SkillTraces, mcptools.SkillLogs, mcptools.SkillTopology, mcptools.SkillHealth, mcptools.SkillKnowledge)
	fo := lfSpecNames(five.offer(universe, nil))
	if got := extrasOf(fo, mcptools.SkillKnowledge); len(got) != 0 {
		t.Errorf("dördüncü ikincil skill katkı vermemeli: %v", got)
	}
	for _, sk := range []string{mcptools.SkillLogs, mcptools.SkillTopology, mcptools.SkillHealth} {
		if got := extrasOf(fo, sk); len(got) != skillSecondaryExtras {
			t.Errorf("%s: %d uzman araç bekleniyordu: %v", sk, skillSecondaryExtras, got)
		}
	}
	skillCheckCeiling(t, "beş etkin skill", five.offer(universe, nil))
}
