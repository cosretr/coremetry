package api

// chat_slots_test.go — sorudan yuva çıkarma, pod yuvasının devralınması,
// eksik argümanı kapsamdan doldurma ve argFill=off'ta eski davranış.
// Servis / pod adları uydurmadır.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	agentctx "github.com/cilcenk/coremetry/internal/ai/agent/context"
	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/cosrelearn"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

func setArgFill(t *testing.T, v string) {
	t.Helper()
	prev := chstore.CurrentCosreConversation()
	c := prev
	c.ArgFill = v
	chstore.SetCosreConversation(c)
	t.Cleanup(func() { chstore.SetCosreConversation(prev) })
}

const slotTestPod = "kasa-api-7d9f8-x2k4p"

func podPage(page, svc string) *agentctx.PageContext {
	return &agentctx.PageContext{Page: page, Pod: slotTestPod, Service: svc}
}

// slotCase — ölçüm tablosunun satırı: soru (+ ekran) → beklenen skill'ler
// (seçimin alt kümesi olmalı) ve beklenen yuvalar (tam eşit).
type slotCase struct {
	q      string
	page   *agentctx.PageContext
	skills []string
	want   chatSlots
	pod    string
}

var slotDetailCases = []slotCase{
	{q: "kasa-api 5xx dönen istekleri göster", skills: []string{mcptools.SkillTraces}, want: chatSlots{HTTPStatus: "5xx"}},
	{q: "sepet-svc'de 404 dönen istekler hangi endpoint'te", skills: []string{mcptools.SkillTraces}, want: chatSlots{HTTPStatus: "404"}},
	{q: "odeme-gw 500 hatası veren trace'ler", skills: []string{mcptools.SkillTraces}, want: chatSlots{HTTPStatus: "500"}},
	{q: "show me 503 responses for kasa-api", skills: []string{mcptools.SkillTraces}, want: chatSlots{HTTPStatus: "503"}},
	{q: "kasa-api son 1 saatte HTTP 502 alan istekler", skills: []string{mcptools.SkillTraces}, want: chatSlots{HTTPStatus: "502"}},
	{q: "status 429 olan çağrılar", skills: []string{mcptools.SkillTraces}, want: chatSlots{HTTPStatus: "429"}},
	{q: "odeme-gw 504 gateway timeout veren istekler", skills: []string{mcptools.SkillTraces}, want: chatSlots{HTTPStatus: "504"}},
	{q: "returning 404 for odeme-gw?", skills: []string{mcptools.SkillTraces}, want: chatSlots{HTTPStatus: "404"}},
	{q: "4xx oranı kasa-api", skills: []string{mcptools.SkillTraces}, want: chatSlots{HTTPStatus: "4xx"}},
	{q: "kasa-api'de ilk hata ne zaman görüldü", skills: []string{mcptools.SkillLogs}, want: chatSlots{Order: "oldest", Severity: "error"}},
	{q: "sepet-svc loglarında ilk hata", skills: []string{mcptools.SkillLogs}, want: chatSlots{Order: "oldest", Severity: "error"}},
	{q: "when was the first error in odeme-gw logs", skills: []string{mcptools.SkillLogs}, want: chatSlots{Order: "oldest", Severity: "error"}},
	{q: "en eski log satırı hangisi", skills: []string{mcptools.SkillLogs}, want: chatSlots{Order: "oldest"}},
	{q: "earliest warning in sepet-svc logs", skills: []string{mcptools.SkillLogs}, want: chatSlots{Order: "oldest", Severity: "warn"}},
	{q: `kasa-api'de "NullPointerException" ilk ne zaman çıktı`, skills: []string{mcptools.SkillLogs}, want: chatSlots{Order: "oldest", Text: "NullPointerException"}},
	{q: `kasa-api loglarında "connection reset" geçen satırlar`, skills: []string{mcptools.SkillLogs}, want: chatSlots{Text: "connection reset"}},
	{q: "odeme-gw logs containing “insufficient funds”", skills: []string{mcptools.SkillLogs}, want: chatSlots{Text: "insufficient funds"}},
	{q: "sepet-svc uyarı logları", skills: []string{mcptools.SkillLogs}, want: chatSlots{Severity: "warn"}},
	{q: "kasa-api warn logs since morning", skills: []string{mcptools.SkillLogs}, want: chatSlots{Severity: "warn"}},
	{q: "kasa-api error logları", skills: []string{mcptools.SkillLogs}, want: chatSlots{Severity: "error"}},
	{q: "odeme-gw bağlantı havuzu doldu mu", skills: []string{mcptools.SkillMetrics}, want: chatSlots{Family: "db_pool"}},
	{q: "sepet-svc datasource kullanımı", skills: []string{mcptools.SkillMetrics}, want: chatSlots{Family: "db_pool"}},
	{q: "kasa-api hikari active connections", skills: []string{mcptools.SkillMetrics}, want: chatSlots{Family: "db_pool"}},
	{q: "connection pool exhausted on kasa-api?", skills: []string{mcptools.SkillMetrics}, want: chatSlots{Family: "db_pool"}},
	{q: "odeme-gw thread sayısı arttı mı", skills: []string{mcptools.SkillMetrics}, want: chatSlots{Family: "jvm_threads"}},
	{q: "how many threads does sepet-svc use", skills: []string{mcptools.SkillMetrics}, want: chatSlots{Family: "jvm_threads"}},
	{q: "hangi pod en çok 500 hatası veriyor", skills: []string{mcptools.SkillMetrics, mcptools.SkillTraces}, want: chatSlots{HTTPStatus: "500"}},
	{q: "kasa-api http 500 dönen çağrılar ve ilk hata logu", skills: []string{mcptools.SkillTraces, mcptools.SkillLogs}, want: chatSlots{HTTPStatus: "500", Order: "oldest", Severity: "error"}},
	{q: "bu pod'un logları", page: podPage("pod", ""), skills: []string{mcptools.SkillLogs}, pod: slotTestPod},
	{q: "hata var mı", page: podPage("entity", "kasa-api"), skills: []string{mcptools.SkillHealth}, pod: slotTestPod},
	{q: "son 5xx'ler", page: podPage("pod", "kasa-api"), skills: []string{mcptools.SkillTraces}, want: chatSlots{HTTPStatus: "5xx"}, pod: slotTestPod},
	{q: "thread durumu nasıl", page: podPage("entity", ""), skills: []string{mcptools.SkillMetrics}, want: chatSlots{Family: "jvm_threads"}, pod: slotTestPod},
	{q: "which pod has the most pool waits", skills: []string{mcptools.SkillMetrics}, want: chatSlots{Family: "db_pool"}},
}

// slotNegativeCases — yuva ÇIKMAMASI gereken sorular (sayı, süre, adet,
// metinde pod adı, tek tırnak, pod sayfası olmayan ekran).
var slotNegativeCases = []slotCase{
	{q: "kasa-api p99 500 ms üstünde mi"},
	{q: "son 500 satırı göster"},
	{q: "500 trace getir"},
	{q: "sepet-svc'de 500 istek var mı"},
	{q: "son 1 saatte 404 kayıt"},
	{q: "en yavaş 500 span"},
	{q: "limit 400 olsun"},
	{q: "2500 rps üstünde mi"},
	{q: "port 5000 açık mı"},
	{q: "500 hata var mı"},
	{q: "odeme-gw'de 500 hatalı istek"},
	{q: "kasa-api hata oranı nedir"},
	{q: "ilk 10 trace"},
	{q: "first, list the services"},
	{q: "kasa-api-7d9f8-x2k4p pod'unun logları"},
	{q: "kasa-api'nin 'timeout' logları", want: chatSlots{}},
	{q: "bu servisin durumu", page: &agentctx.PageContext{Page: "service", Service: "kasa-api", Pod: slotTestPod}},
	{q: "sürüm 4.0.1 ne zaman çıktı"},
	{q: "kasa-api 450 ms gecikme"},
	{q: "about 500 errors yesterday"},
}

func TestExtractChatSlotsTable(t *testing.T) {
	for _, c := range append(append([]slotCase(nil), slotDetailCases...), slotNegativeCases...) {
		if got := extractChatSlots(c.q); got != c.want {
			t.Errorf("%q → %+v, beklenen %+v", c.q, got, c.want)
		}
		if pod, _ := pagePod(c.page, nil); pod != c.pod {
			t.Errorf("%q: pod %q, beklenen %q", c.q, pod, c.pod)
		}
	}
}

// TestSlotOfflineMeasurement — ölçüm: önce (yuva sinyali ve çıkarıcı yok) /
// sonra isabetleri. Skill isabeti: beklenen küme seçimin alt kümesi. Yuva
// isabeti: niyet yuvaları + ekran pod'u tam eşit. Pinli.
func TestSlotOfflineMeasurement(t *testing.T) {
	type score struct{ skills, slots, both int }
	measure := func(after bool) (score, []string) {
		var s score
		var miss []string
		for _, c := range slotDetailCases {
			var cues map[string][]string
			got, pod := chatSlots{}, ""
			if after {
				cues = skillCueStemsSlots
				got = extractChatSlots(c.q)
				pod, _ = pagePod(c.page, nil)
			}
			sel := rankChatSkillsWith(skillSelectIn{Question: c.q, Page: c.page}, cues)
			skOK := true
			for _, w := range c.skills {
				skOK = skOK && containsStr(sel, w)
			}
			slOK := got == c.want && pod == c.pod
			if skOK {
				s.skills++
			}
			if slOK {
				s.slots++
			}
			if skOK && slOK {
				s.both++
			} else if after {
				miss = append(miss, fmt.Sprintf("%q sel=%v slots=%+v pod=%q", c.q, sel, got, pod))
			}
		}
		return s, miss
	}
	before, _ := measure(false)
	after, miss := measure(true)
	n := len(slotDetailCases)
	t.Logf("\nyuva ölçümü (%d detay sorusu):\n  önce:  skill %d/%d · yuva %d/%d · ikisi %d/%d\n  sonra: skill %d/%d · yuva %d/%d · ikisi %d/%d\nıskalar:\n  %s",
		n, before.skills, n, before.slots, n, before.both, n, after.skills, n, after.slots, n, after.both, n, strings.Join(miss, "\n  "))
	if n < 30 {
		t.Fatalf("en az 30 detay sorusu gerekli: %d", n)
	}
	if want := (score{skills: 20, slots: 0, both: 0}); before != want {
		t.Errorf("önce ölçümü pinden kaydı: %+v (pin %+v)", before, want)
	}
	if want := (score{skills: n, slots: n, both: n}); after != want {
		t.Errorf("sonra ölçümü pinden kaydı: %+v (pin %+v)", after, want)
	}
}

// Yanlış pozitif: yuvasız soruda öneri satırı yazılmaz, skill eklenmez.
func TestSlotNegativesAddNothing(t *testing.T) {
	has := func(string, string, string) bool { return true }
	for _, c := range slotNegativeCases {
		if line := chatSlotLineTR(extractChatSlots(c.q), has); line != "" {
			t.Errorf("%q: öneri satırı yazılmamalı: %s", c.q, line)
		}
		before := rankChatSkillsWith(skillSelectIn{Question: c.q, Page: c.page}, nil)
		after := rankChatSkillsWith(skillSelectIn{Question: c.q, Page: c.page}, skillCueStemsSlots)
		if strings.Join(before, "+") != strings.Join(after, "+") {
			t.Errorf("%q: yuva tablosu skill eklememeli: %v → %v", c.q, before, after)
		}
	}
}

func queryToolSchemas(t *testing.T) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	for _, tl := range mcptools.V2ToolList(tfuAllDeps(), "full") {
		if argFillTools[tl.Name] {
			out[tl.Name] = tl.InputSchema
		}
	}
	for n := range argFillTools {
		if out[n] == nil {
			t.Fatalf("%s şeması yok", n)
		}
	}
	return out
}

func TestChatSlotLineUsesSchema(t *testing.T) {
	has := schemaHasFn(queryToolSchemas(t))
	got := chatSlotLineTR(chatSlots{HTTPStatus: "5xx", Order: "oldest", Severity: "error", Text: "connection reset", Family: "db_pool"}, has)
	for _, w := range []string{"öneri", "query_traces http_status=5xx", `query_logs severity=error order=oldest text="connection reset"`} {
		if !strings.Contains(got, w) {
			t.Errorf("satırda %q yok: %s", w, got)
		}
	}
	// query_metrics family enum'unda db_pool yoksa öneri yazılmaz (şemadan).
	if strings.Contains(got, "family=db_pool") != has("query_metrics", "family", "db_pool") {
		t.Errorf("aile önerisi şemaya uymuyor: %s", got)
	}
	if chatSlotLineTR(chatSlots{Family: "yok_boyle"}, has) != "" {
		t.Error("enum dışı değer önerilmez")
	}
}

func TestApplyScreenContextPodFill(t *testing.T) {
	sch := queryToolSchemas(t)
	now := time.Now()
	sc := toolScreenScope{ArgFill: true, Pod: slotTestPod, PodService: "kasa-api"}
	args := func(tool, in string) map[string]any {
		out, _ := applyScreenContext(tool, json.RawMessage(in), sch[tool], sc, now)
		m := map[string]any{}
		_ = json.Unmarshal(out, &m)
		return m
	}
	if m := args("query_logs", `{"service":"kasa-api"}`); m["pod"] != slotTestPod {
		t.Errorf("query_logs: pod doldurulmalı: %v", m)
	}
	if m := args("query_logs", `{}`); m["pod"] != slotTestPod {
		t.Errorf("servissiz query_logs: pod doldurulmalı: %v", m)
	}
	if m := args("query_traces", `{"service":"kasa-api","pod":"baska-pod"}`); m["pod"] != "baska-pod" {
		t.Errorf("modelin pod'u ezilmemeli: %v", m)
	}
	if m := args("query_traces", `{"service":"sepet-svc"}`); m["pod"] != nil {
		t.Errorf("model başka servis verdi: pod doldurulmamalı: %v", m)
	}
	if m := args("query_logs", `{"trace_id":"4bf92f3577b34da6a3ce929d0e0e4736"}`); m["pod"] != nil {
		t.Errorf("trace_id taşıyan çağrıya pod eklenmez: %v", m)
	}
	_, hasPod := sch["query_metrics"]["properties"].(map[string]any)["pod"]
	if m := args("query_metrics", `{"service":"kasa-api"}`); (m["pod"] != nil) != hasPod {
		t.Errorf("query_metrics: pod yalnız şemada varsa (şemada=%v): %v", hasPod, m)
	}
	// Kapsam dışı araç: şemasında pod olsa da doldurulmaz.
	fake := map[string]any{"properties": map[string]any{"pod": map[string]any{"type": "string"}}}
	if out, a := applyScreenContext("get_pod_health", json.RawMessage(`{}`), fake, sc, now); a.Pod != "" || strings.Contains(string(out), slotTestPod) {
		t.Errorf("argFillTools dışı araç doldurulmamalı: %s", out)
	}
	// Pod'un servisi bilinmiyor: servis yazan çağrıya doldurulmaz.
	sc.PodService = ""
	if m := args("query_logs", `{"service":"kasa-api"}`); m["pod"] != nil {
		t.Errorf("servisi bilinmeyen pod, servisli çağrıya eklenmez: %v", m)
	}
}

func TestPodFillAllowed(t *testing.T) {
	for _, c := range []struct {
		model, final, pod string
		want              bool
	}{
		{"", "", "", true}, {"", "", "a", true}, {"", "a", "a", true}, {"", "A", "a", true},
		{"", "b", "a", false}, {"", "a", "", false}, {"a", "a", "a", true}, {"b", "b", "a", false}, {"a", "a", "", false},
	} {
		if got := podFillAllowed(c.model, c.final, c.pod); got != c.want {
			t.Errorf("%+v → %v", c, got)
		}
	}
}

func TestAnnotateArgFill(t *testing.T) {
	in := `{"tool":"query_logs","ok":true,"request":{"service":"kasa-api"},"data":[1]}`
	got := annotateArgFill("query_logs", in, mcptools.ScopeApplied{Pod: slotTestPod, Env: "prod"})
	want := `{"tool":"query_logs","ok":true,"warnings":["pod kapsamdan dolduruldu: ` + slotTestPod + `","env kapsamdan dolduruldu: prod"],"request":{"service":"kasa-api"},"data":[1]}`
	if got != want {
		t.Fatalf("\n got %s\nwant %s", got, want)
	}
	in2 := `{"tool":"query_traces","ok":true,"warnings":["önceki"],"request":{}}`
	if got := annotateArgFill("query_traces", in2, mcptools.ScopeApplied{Service: "kasa-api"}); got != `{"tool":"query_traces","ok":true,"warnings":["önceki","service kapsamdan dolduruldu: kasa-api"],"request":{}}` {
		t.Fatalf("var olan warnings'e eklenmeli: %s", got)
	}
	for _, c := range []struct{ tool, content string }{
		{"query_logs", "düz metin"}, {"get_trace", in}, {"query_logs", `{"a":`},
	} {
		if got := annotateArgFill(c.tool, c.content, mcptools.ScopeApplied{Pod: "x"}); got != c.content {
			t.Errorf("%s %q aynen kalmalı: %s", c.tool, c.content, got)
		}
	}
	if got := annotateArgFill("query_logs", in, mcptools.ScopeApplied{}); got != in {
		t.Error("doldurma yokken aynen")
	}
}

func TestNoteArgFillsRecordsLoopStop(t *testing.T) {
	x := &chatExchange{}
	x.noteArgFills("query_logs", mcptools.ScopeApplied{Pod: "p", Service: "s"})
	x.noteArgFills("query_traces", mcptools.ScopeApplied{Env: "prod"})
	x.noteArgFills("get_trace", mcptools.ScopeApplied{Pod: "p"})
	if x.loopShape.Fills != "env+pod+service" {
		t.Fatalf("fills: %q", x.loopShape.Fills)
	}
	d := cosrelearn.LoopStopDetail(x.loopShape)
	if !strings.Contains(d, " fills=pod+service+env") {
		t.Fatalf("künye: %s", d)
	}
	if cosrelearn.ParseLoopStopDetail(d).Fills != "pod+service+env" {
		t.Fatalf("ayrıştırma: %s", d)
	}
	if strings.Contains(cosrelearn.LoopStopDetail(cosrelearn.LoopShape{}), "fills") {
		t.Error("doldurma yokken anahtar yazılmaz")
	}
}

func TestResolvePodSlot(t *testing.T) {
	now := time.Now()
	svcs := []string{"kasa-api", "sepet-svc"}
	base := stateResolveIn{Now: now, Services: svcs, ArgFill: true}
	// Ekran pod'u yazılır, servisi taşınır.
	in := base
	in.Question, in.PagePod, in.PagePodService = "bu pod'un logları", slotTestPod, "kasa-api"
	r := resolveChatState(in)
	if !r.PodSet || r.Next.Pod != slotTestPod || r.Next.PodService != "kasa-api" {
		t.Fatalf("ekran pod'u: %+v", r)
	}
	prev := r.Next
	prev.Service = "kasa-api"
	// Devam sorusu devralır.
	in = base
	in.Question, in.Prev, in.HasPrior = "peki hatalar?", prev, true
	if r := resolveChatState(in); !r.InheritPod || r.Next.Pod != slotTestPod {
		t.Fatalf("devam sorusu pod'u devralmalı: %+v", r)
	}
	// Servis değişince düşer.
	in.Question = "sepet-svc loglarına bak"
	if r := resolveChatState(in); r.InheritPod || r.Next.Pod != "" || r.Next.PodService != "" {
		t.Fatalf("servis değişti: pod düşmeli: %+v", r.Next)
	}
	// Filo sorusu devralmaz.
	in.Question = "tüm servislerde hata var mı"
	if r := resolveChatState(in); r.InheritPod || r.Next.Pod != "" {
		t.Fatalf("filo sorusu: pod düşmeli: %+v", r.Next)
	}
	// Ekranda pod var ama soru BAŞKA servisi açıkça anıyor: ekran pod'u yazılmaz.
	in = base
	in.Question, in.PagePod, in.PagePodService = "sepet-svc loglarına bak", slotTestPod, "kasa-api"
	if r := resolveChatState(in); r.PodSet || r.Next.Pod != "" {
		t.Fatalf("başka servis: ekran pod'u yazılmamalı: %+v", r.Next)
	}
	// Ekran pod'unun servisi bilinmiyor + açık servis: yazılmaz.
	in.PagePodService = ""
	in.Question = "kasa-api loglarına bak"
	if r := resolveChatState(in); r.PodSet {
		t.Fatal("servisi bilinmeyen ekran pod'u açık servisle bağlanmaz")
	}
}

// argFill=off: çözücü girdi aynıyken (ArgFill=false) ekran pod'u hiçbir şey
// değiştirmez; durum JSON'u ve araç argümanı bugünküyle aynı; kapı kapalı.
func TestArgFillOffByteIdentical(t *testing.T) {
	now := time.Now()
	prev := ChatContext{Service: "kasa-api", Pod: "eski-pod", UpdatedAt: now.UnixNano()}
	in := stateResolveIn{Question: "peki hatalar?", Prev: prev, Now: now, Services: []string{"kasa-api"}, HasPrior: true}
	plain := resolveChatState(in)
	in.PagePod, in.PagePodService = slotTestPod, "kasa-api" // kapalıyken çağıran bunları koymaz; koysa bile okunmaz
	off := resolveChatState(in)
	a, _ := json.Marshal(plain.Next)
	b, _ := json.Marshal(off.Next)
	if string(a) != string(b) || off.PodSet || off.InheritPod || strings.Contains(string(b), "podService") {
		t.Fatalf("kapalıyken durum değişmemeli:\n%s\n%s", a, b)
	}
	sch := queryToolSchemas(t)
	sc := toolScreenScope{Env: "prod"}
	raw := json.RawMessage(`{"service":"kasa-api"}`)
	got, ap := applyScreenContext("query_logs", raw, sch["query_logs"], sc, now)
	// kapalıyken Pod / PodService hiç doldurulmaz (copilot_chat.go chatArgFillOn)
	if ap.Pod != "" || strings.Contains(string(got), `"pod"`) {
		t.Fatalf("kapalıyken pod eklenmez: %s", got)
	}
	if (*chatStateTurn)(nil).promptLine() != "" {
		t.Fatal("durumsuz tur istem satırı yazmaz")
	}
	st := &chatStateTurn{st: &chatContextState{ctx: prev}}
	if st.promptLine() != chatStateLineTR(prev) {
		t.Fatal("slotLine boşken istem satırı eskisiyle aynı")
	}
	// Kapı: ayar off → kapalı; v2 işaretsiz → kapalı; varsayılan → açık.
	v2 := withCosreV2Loop(context.Background())
	setArgFill(t, chstore.CosreArgFillOff)
	if chatArgFillOn(v2) {
		t.Fatal("argFill=off açık sayıldı")
	}
	setArgFill(t, chstore.CosreArgFillOn)
	if !chatArgFillOn(v2) || chatArgFillOn(context.Background()) {
		t.Fatal("kapı: yalnız v2 + on")
	}
	if chstore.DefaultCosreConversation().ArgFill != chstore.CosreArgFillOn {
		t.Fatal("varsayılan on")
	}
}

// Tel üstünde: argFill=off iken istek gövdesinde ve akışta bu dilimin hiçbir
// izi yok; on iken öneri satırı istemde (testin ısırdığının kanıtı).
func TestArgFillOffWire(t *testing.T) {
	const q = `checkout loglarında "connection reset" ilk hata ne zaman`
	call := &[2]string{"query_logs", `{"service":"checkout"}`}
	setArgFill(t, chstore.CosreArgFillOff)
	off := lfV2Exchange(t, auth.RoleViewer, q, call)
	for i, b := range off.bodies {
		if strings.Contains(string(b), "SORUDAN ÇIKAN YUVALAR") || strings.Contains(string(b), "kapsamdan dolduruldu") {
			t.Errorf("kapalı: gövde %d yuva izi taşıyor", i)
		}
	}
	if strings.Contains(off.stream, "kapsamdan dolduruldu") {
		t.Error("kapalı: akışta doldurma izi")
	}
	off2 := lfV2Exchange(t, auth.RoleViewer, q, call)
	if strings.Join(lfDigests(off.bodies), ",") != strings.Join(lfDigests(off2.bodies), ",") {
		t.Fatal("kapalı: iki koşu aynı baytı vermeli (karşılaştırma tabanı)")
	}
	setArgFill(t, chstore.CosreArgFillOn)
	on := lfV2Exchange(t, auth.RoleViewer, q, call)
	if strings.Join(lfDigests(on.bodies), ",") == strings.Join(lfDigests(off.bodies), ",") {
		t.Fatal("açık: istek farklı olmalıydı (öneri satırı)")
	}
	if !strings.Contains(string(on.bodies[0]), "SORUDAN ÇIKAN YUVALAR") {
		t.Fatal("açık: öneri satırı istemde olmalı")
	}
}
