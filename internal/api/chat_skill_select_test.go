package api

// v0.10.2494 (cosre-convergence-audit C9 gölge, K13 a) — skill seçicisi ve
// basit/araştırma sınıflandırıcısı: tablo testleri + eval kümeleri üzerinde
// ÇEVRİMDIŞI ölçüm (pinli; seçici, kayıt ya da vaka değişince kayma görünür).

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"reflect"
	"sort"
	"strings"
	"testing"

	agentctx "github.com/cilcenk/coremetry/internal/ai/agent/context"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot/evalset"
	"github.com/cilcenk/coremetry/internal/cosrelearn"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// selectChatSkills — rankChatSkills çıktısı kayıt sırasıyla; sinyal yoksa
// tüm skill'ler. v0.10.2535 — gölge kaydıyla birlikte üretim kodundan
// kalktı; seçici tablosu bu biçimle pinli kaldı.
func selectChatSkills(in skillSelectIn) []string {
	ranked := rankChatSkills(in)
	if len(ranked) == 0 {
		return mcptools.SkillNames()
	}
	out := make([]string, 0, len(ranked))
	for _, n := range mcptools.SkillNames() {
		if containsStr(ranked, n) {
			out = append(out, n)
		}
	}
	return out
}

// loop_stop'un kapalı skill kümesi mcptools kaydının aynası (v0.10.2535 —
// chat_skill_shadow_test.go'dan taşındı).
func TestLoopSkillsKnownMirrorsRegistry(t *testing.T) {
	want := map[string]bool{}
	for _, n := range mcptools.SkillNames() {
		want[n] = true
	}
	if got := cosrelearn.LoopSkillsKnown(); !reflect.DeepEqual(got, want) {
		t.Fatalf("cosrelearn.loopSkillsKnown %v ≠ mcptools.Skills %v", got, want)
	}
}

func TestSelectChatSkillsTable(t *testing.T) {
	all := mcptools.SkillNames()
	for _, tc := range []struct {
		name string
		in   skillSelectIn
		want []string
	}{
		{"boş soru → hepsi", skillSelectIn{}, all},
		{"selam → hepsi", skillSelectIn{Question: "merhaba"}, all},
		{"log", skillSelectIn{Question: "payments loglarında timeout var mı"}, []string{mcptools.SkillLogs}},
		{"deploy (guided deploy_impact)", skillSelectIn{Question: "inventory'de son 24 saatte deploy oldu mu?"}, []string{mcptools.SkillHealth, mcptools.SkillChanges}},
		{"kafka", skillSelectIn{Question: "en çok lag olan kafka consumer group hangisi"}, []string{mcptools.SkillTopology}},
		{"pod bellek", skillSelectIn{Question: "hangi pod en çok memory kullanıyor"}, []string{mcptools.SkillMetrics}},
		{"runbook", skillSelectIn{Question: "bu alarmın runbook'u nerede"}, []string{mcptools.SkillProblems, mcptools.SkillKnowledge}},
		{"belge (v0.10.2525)", skillSelectIn{Question: "inventory stok senkronizasyonu için belge var mı?"}, []string{mcptools.SkillKnowledge}},
		{"kılavuz büyük harf", skillSelectIn{Question: "ORDERS KILAVUZU nerede"}, []string{mcptools.SkillKnowledge}},
		{"english docs", skillSelectIn{Question: "are there docs for the refund flow?"}, []string{mcptools.SkillKnowledge}},
		{"trace id", skillSelectIn{Question: "4bf92f3577b34da6a3ce929d0e0e4736 neden yavaş"}, []string{mcptools.SkillHealth, mcptools.SkillTraces}},
		{"english logs", skillSelectIn{Question: "show error logs for checkout"}, []string{mcptools.SkillHealth, mcptools.SkillLogs}},
		{"guided devri kazanır + sinyal", skillSelectIn{Question: "bunu incele", Intent: guidedDeployImpact}, []string{mcptools.SkillHealth, mcptools.SkillChanges}},
		{"ekran: trace sayfası", skillSelectIn{Question: "bunu özetle", Page: &agentctx.PageContext{Page: "trace", TraceID: "x"}}, []string{mcptools.SkillTraces}},
		{"ekran: problem kimliği", skillSelectIn{Question: "özetle", Page: &agentctx.PageContext{Page: "service", ProblemID: "p1"}}, []string{mcptools.SkillHealth, mcptools.SkillProblems}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := selectChatSkills(tc.in); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("%q → %v, beklenen %v", tc.in.Question, got, tc.want)
			}
		})
	}
}

func TestChatWouldRouteTable(t *testing.T) {
	for _, tc := range []struct {
		q, want string
	}{
		// basit: tek metrik / durum / liste / selam
		{"merhaba", wouldRouteFast},
		{"checkout nasıl?", wouldRouteFast},
		{"checkout son 1 saatte kaç istek aldı", wouldRouteFast},
		{"servisleri listele", wouldRouteFast},
		{"açık problemler neler", wouldRouteFast},
		{"what is the p99 of checkout", wouldRouteFast},
		{"hi there", wouldRouteFast},
		// araştırma
		{"checkout neden yavaşladı", wouldRouteInvestigation},
		{"why is checkout slow", wouldRouteInvestigation},
		{"checkout ile payments gecikmesini karşılaştır", wouldRouteInvestigation},
		{"compare checkout vs payments", wouldRouteInvestigation},
		{"bu olayın kök nedeni ne", wouldRouteInvestigation},
		{"what is the root cause", wouldRouteInvestigation},
		{"hatalar ne zaman başladı", wouldRouteInvestigation},
		{"when did the errors start", wouldRouteInvestigation},
		{"deploydan sonra ne değişti", wouldRouteInvestigation},
		{"what changed after the release", wouldRouteInvestigation},
		{"hangi servisler etkilendi", wouldRouteInvestigation},
		{"which services are affected", wouldRouteInvestigation},
		{"bu trace'i incele", wouldRouteInvestigation},
		{"inspect this trace", wouldRouteInvestigation},
		{"4bf92f3577b34da6a3ce929d0e0e4736", wouldRouteInvestigation},
		{"bu hatayı açıkla", wouldRouteInvestigation},
		{"explain this error", wouldRouteInvestigation},
		{"olağan dışı bir şey var mı", wouldRouteInvestigation},
		{"anything anomalous in payments", wouldRouteInvestigation},
		{"anything unusual today", wouldRouteInvestigation},
	} {
		if got := chatWouldRoute(tc.q); got != tc.want {
			t.Errorf("%q → %s, beklenen %s", tc.q, got, tc.want)
		}
	}
}

// ── çevrimdışı ölçüm ─────────────────────────────────────────────────────

// skillEvalCase — bir soru + (varsa) beklenen araç adları.
type skillEvalCase struct {
	ID       string
	Question string
	Expected []string // her biri katalogda kalmalı
	AnyOf    []string // en az biri kalmalı
	// v0.10.2525 — konuşma turu: aynı vakanın önceki kullanıcı turları ve
	// kümenin varlık kataloğu (beklenen entity'ler); ölçüm durumu bunlarla
	// yeniden oynatır (loop-first-spec Bölüm 1: "durum girdisiyle").
	Prior    []string
	Services []string
	// TraceFollowUp — v0.10.2600: tur trace panel bağlamında (panel.subject trace:…).
	TraceFollowUp bool
}

// loadSkillEvalSets — sohbet sorusu taşıyan kümeler: set adı → vakalar.
// Konuşma kümesinde her tur ayrı vaka (turun anyOfCalls'u).
func loadSkillEvalSets(t *testing.T) map[string][]skillEvalCase {
	t.Helper()
	chatSurfaces := map[string]bool{"ChatLoop": true, "ChatCodeResolve": true, "IntentClassify": true, "GeneralChat": true, "OffTopicGeneral": true}
	out := map[string][]skillEvalCase{}
	read := func(fsys fs.FS, dir, prefix string) {
		files, err := fs.Glob(fsys, path.Join(dir, "*.json"))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			raw, err := fs.ReadFile(fsys, f)
			if err != nil {
				t.Fatal(err)
			}
			var doc struct {
				Cases []struct {
					ID      string `json:"id"`
					Surface string `json:"surface"`
					User    string `json:"user"`
					Expect  struct {
						ExpectedTools []string `json:"expectedTools"`
						AnyOfTools    []string `json:"anyOfTools"`
					} `json:"expect"`
					Turns []struct {
						User  string `json:"user"`
						Panel *struct {
							Subject string `json:"subject"`
						} `json:"panel"`
						Expect struct {
							AnyOfCalls []string `json:"anyOfCalls"`
							Entity     string   `json:"entity"`
						} `json:"expect"`
					} `json:"turns"`
				} `json:"cases"`
			}
			if err := json.Unmarshal(raw, &doc); err != nil {
				t.Fatalf("%s: %v", f, err)
			}
			set := prefix + strings.TrimSuffix(path.Base(f), ".json")
			var services []string
			for _, c := range doc.Cases {
				for _, tr := range c.Turns {
					if e := tr.Expect.Entity; e != "" && !containsStr(services, e) {
						services = append(services, e)
					}
				}
			}
			for _, c := range doc.Cases {
				if len(c.Turns) > 0 {
					var prior []string
					for i, tr := range c.Turns {
						if strings.TrimSpace(tr.User) != "" {
							out[set] = append(out[set], skillEvalCase{ID: fmt.Sprintf("%s#%d", c.ID, i), Question: tr.User, AnyOf: tr.Expect.AnyOfCalls,
								Prior: append([]string(nil), prior...), Services: services,
								TraceFollowUp: tr.Panel != nil && strings.HasPrefix(tr.Panel.Subject, "trace:")})
							prior = append(prior, tr.User)
						}
					}
					continue
				}
				if !chatSurfaces[c.Surface] || strings.TrimSpace(c.User) == "" {
					continue
				}
				out[set] = append(out[set], skillEvalCase{ID: c.ID, Question: c.User, Expected: c.Expect.ExpectedTools, AnyOf: c.Expect.AnyOfTools})
			}
		}
	}
	read(evalset.FS, ".", "")
	read(evalset.ConversationFS, "conversation", "conversation/")
	read(evalset.RealFS, "real", "real/")
	return out
}

// skillEvalInherited — v0.10.2525: konuşma turunun devraldığı skill kümesi.
// Önceki turlar canlı yolla oynatılır (resolveChatState → planSkillTurn
// server → stateSkills); son tur skillInherited ile okunur. Önceki turu
// olmayan soru için nil (ölçüm değişmez).
func skillEvalInherited(c skillEvalCase) []string {
	if len(c.Prior) == 0 {
		return nil
	}
	now := chatStateNow()
	var prev ChatContext
	for i, q := range append(append([]string(nil), c.Prior...), c.Question) {
		res := resolveChatState(stateResolveIn{Question: q, Prev: prev, HasPrior: i > 0, Now: now, Services: c.Services})
		if i == len(c.Prior) {
			return skillInherited(res)
		}
		st := planSkillTurn(skillPlanIn{Mode: chstore.CosreSkillModeServer, Select: skillSelectIn{Question: q}, State: res})
		prev = res.Next
		prev.Skills, prev.UpdatedAt = st.stateSkills(), now.UnixNano()
	}
	return nil
}

// skillEvalRow — bir kümenin özeti.
type skillEvalRow struct {
	Set        string
	Cases      int // soru sayısı
	Scored     int // kayıtlı araç beklentisi olan vaka
	ZeroMiss   int // bunlardan seçimin hiç ıskalamadığı
	AvgBytes   int // seçimle ortalama katalog baytı (CatalogSize)
	TodayBytes int // bugünkü v2 kataloğu
}

func (r skillEvalRow) String() string {
	share := "-"
	if r.Scored > 0 {
		share = fmt.Sprintf("%d/%d %3d%%", r.ZeroMiss, r.Scored, r.ZeroMiss*100/r.Scored)
	}
	return fmt.Sprintf("%-28s cases=%3d zero_miss=%-12s avg_bytes=%6d today=%6d (%2d%%)", r.Set, r.Cases, share, r.AvgBytes, r.TodayBytes, r.AvgBytes*100/max(r.TodayBytes, 1))
}

// Pinli tablo (v0.10.2494; v0.10.2525 konuşma turları durumla: takip turu
// önceki turun skill kümesini devralır, loopfirst 61/64 → 64/64). Seçici, kayıt, araç açıklaması ya da vaka
// değişince kayar: yeni satırları testin çıktısından al, farkı commit
// gövdesine yaz. v0.10.2525: sinyalsiz tur "hepsi" yerine canlı varsayılan
// kümeyle (health + problems) ölçülür; belge sorusu ıskası artık görünür
// (loopfirst lf-know-no-document#1 servis değiştiği için devralmaz).
// v0.10.2528: servis değişiminde yalnız knowledge devralınır (spec 1.2
// madde 5); lf-know-no-document#1 artık belge aracını görür, loopfirst
// 63/64 → 64/64, TOPLAM 164/166 → 165/166; başka satır değişmedi.
// QA 2026-12-20: get_log_histogram services[] (+237 B) ve "filo" → "tüm servisler"
// metni (+11 B) — today 70.292 → 70.540;
// logs içeren kümelerde avg_bytes küçük artış, ıska sayıları aynı.
// 2027-01-01: get_db_health `database` argümanı (+118 B) ve loopfirst'e
// lf-health-database-errors (2 tur, 65/65).
var skillEvalPins = []string{
	"agent_loop                   cases= 11 zero_miss=11/11 100%   avg_bytes= 33296 today= 70378 (47%)",
	"agent_search                 cases=  1 zero_miss=1/1 100%     avg_bytes= 36965 today= 70378 (52%)",
	"business_code                cases=  6 zero_miss=5/6  83%     avg_bytes= 39437 today= 70378 (56%)",
	"conversation/abstain         cases= 10 zero_miss=8/8 100%     avg_bytes= 28756 today= 70378 (40%)",
	"conversation/evidence        cases=  6 zero_miss=4/4 100%     avg_bytes= 29756 today= 70378 (42%)",
	"conversation/evidence_rules  cases=  6 zero_miss=4/4 100%     avg_bytes= 26687 today= 70378 (37%)",
	"conversation/fluency         cases= 55 zero_miss=41/41 100%   avg_bytes= 28537 today= 70378 (40%)",
	"conversation/investigate     cases=  6 zero_miss=2/2 100%     avg_bytes= 36180 today= 70378 (51%)",
	"conversation/learning        cases=  5 zero_miss=5/5 100%     avg_bytes= 31435 today= 70378 (44%)",
	"conversation/loopfirst       cases= 88 zero_miss=65/65 100%   avg_bytes= 30267 today= 70378 (43%)",
	"conversation/seam            cases=  4 zero_miss=4/4 100%     avg_bytes= 27082 today= 70378 (38%)",
	"conversation/search          cases=  7 zero_miss=7/7 100%     avg_bytes= 40266 today= 70378 (57%)",
	"conversation/style           cases=  5 zero_miss=4/4 100%     avg_bytes= 33647 today= 70378 (47%)",
	"conversation/trace_followup  cases=  3 zero_miss=3/3 100%     avg_bytes= 55997 today= 70378 (79%)",
	"exception_chat               cases=  5 zero_miss=-            avg_bytes= 31331 today= 70378 (44%)",
	"intent                       cases= 33 zero_miss=-            avg_bytes= 28158 today= 70378 (40%)",
	"real/seed                    cases= 27 zero_miss=13/13 100%   avg_bytes= 28804 today= 70378 (40%)",
	"TOPLAM                       cases=278 zero_miss=177/178  99% avg_bytes= 30444 today= 70378 (43%)",
}

func TestSkillShadowOfflineMeasurement(t *testing.T) {
	today := mcptools.V2ToolList(tfuAllDeps(), "full")
	size := func(set map[string]bool) int {
		var c mcptools.CatalogSize
		for _, tl := range today {
			if mcptools.SkillKeeps(set, tl.Name) {
				c.Add(tl.ChatDescription(), tl.InputSchema)
			}
		}
		return c.Bytes()
	}
	todayBytes := size(mcptools.SkillToolSet(mcptools.SkillNames()))
	sets := loadSkillEvalSets(t)
	names := make([]string, 0, len(sets))
	for n := range sets {
		names = append(names, n)
	}
	sort.Strings(names)
	var rows []string
	var misses []string
	tot := skillEvalRow{Set: "TOPLAM", TodayBytes: todayBytes}
	totBytes := 0
	for _, n := range names {
		r := skillEvalRow{Set: n, TodayBytes: todayBytes}
		sum := 0
		for _, c := range sets[n] {
			sel := rankChatSkills(skillSelectIn{Question: c.Question, TraceFollowUp: c.TraceFollowUp})
			for _, n := range skillEvalInherited(c) { // takip turu önceki kümeyi devralır
				if !containsStr(sel, n) {
					sel = append(sel, n)
				}
			}
			if len(sel) == 0 { // v0.10.2525 — canlı kip gibi: sinyalsiz tur varsayılan küme, "hepsi" değil
				sel = append(sel, mcptools.SkillDefault...)
			}
			set := mcptools.SkillToolSet(sel)
			r.Cases++
			sum += size(set)
			scored, miss := false, []string{}
			for _, e := range c.Expected {
				if mcptools.SkillRegistered(e) {
					scored = true
					if !set[e] {
						miss = append(miss, e)
					}
				}
			}
			var any []string
			for _, a := range c.AnyOf {
				if mcptools.SkillRegistered(a) {
					any = append(any, a)
				}
			}
			if len(any) > 0 {
				scored = true
				kept := false
				for _, a := range any {
					kept = kept || set[a]
				}
				if !kept {
					miss = append(miss, "anyOf"+fmt.Sprint(any))
				}
			}
			if scored {
				r.Scored++
				if len(miss) == 0 {
					r.ZeroMiss++
				} else {
					misses = append(misses, fmt.Sprintf("%s %s %q sel=%v miss=%v", n, c.ID, c.Question, sel, miss))
				}
			}
		}
		if r.Cases > 0 {
			r.AvgBytes = sum / r.Cases
		}
		tot.Cases += r.Cases
		tot.Scored += r.Scored
		tot.ZeroMiss += r.ZeroMiss
		totBytes += sum
		rows = append(rows, r.String())
	}
	tot.AvgBytes = totBytes / max(tot.Cases, 1)
	rows = append(rows, tot.String())
	t.Logf("\nskill gölge ölçümü (çevrimdışı, eval kümeleri):\n  %s\nıskalar:\n  %s", strings.Join(rows, "\n  "), strings.Join(misses, "\n  "))
	if !reflect.DeepEqual(rows, skillEvalPins) {
		t.Errorf("çevrimdışı ölçüm pinden kaydı; yeni tablo:\n%s", "\t\""+strings.Join(rows, "\",\n\t\"")+"\",")
	}
}
