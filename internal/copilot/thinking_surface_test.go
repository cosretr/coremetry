package copilot

// thinking_surface_test.go — v0.10.2458: yüzey başına düşünme kipi.
// Çözüm (off varsayılan / inherit / on), sınıflama, gövde (Qwen3 vs gemma vs
// profil beyanı), kalıcılık, öz-gözlem sayacı ve kip açıkken <think> soyumu.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// inheritThinking — bütün yüzeyler inherit: profil thinking anlamını pinleyen
// (v0.10.534 / v0.10.2375) eski testler için.
func inheritThinking(s *Service) *Service {
	m := map[string]string{}
	for _, i := range ThinkSurfaces() {
		m[string(i.ID)] = ThinkModeInherit
	}
	s.SetThinkingModes(m)
	return s
}

func surfaceCtx(label string) context.Context {
	return WithMeta(context.Background(), CallMeta{Surface: label})
}

func TestClassifyThinkSurface(t *testing.T) {
	cases := map[string]ThinkSurface{
		"chat-intent":            ThinkIntent,
		"chat-intent-none":       ThinkIntent,
		"chat-resource-classify": ThinkIntent,
		"wiki-select":            ThinkIntent,
		"chat-guided":            ThinkGuided,
		"chat-drawer":            ThinkGuided,
		"explain-trace":          ThinkTrace,
		"explain-trace:chat":     ThinkTrace,
		"explain-trace:nudge":    ThinkTrace,
		"compare-traces":         ThinkTrace,
		"explain-span":           ThinkExplain,
		"explain-problem:chat":   ThinkExplain,
		"runbook":                ThinkExplain,
		"runbook:chat":           ThinkExplain,
		"insight-service":        ThinkExplain,
		"problem-auto-explain":   ThinkExplain,
		"exception-auto-explain": ThinkExplain,
		"chat":                   ThinkInvestigation,
		"chat-research":          ThinkInvestigation,
		"sre-investigation":      ThinkInvestigation,
		"rootcause-verdict":      ThinkInvestigation,
		"sre-replay-judge":       ThinkOther,
		"chat-general":           ThinkOther,
		"wiki-chat":              ThinkOther,
		"nl-to-query":            ThinkOther,
		"settings-probe":         ThinkOther,
		"":                       ThinkOther,
	}
	for label, want := range cases {
		if got := ClassifyThinkSurface(label); got != want {
			t.Errorf("%q → %s, want %s", label, got, want)
		}
	}
	for _, i := range ThinkSurfaces() {
		if !knownThinkSurface(i.ID) || i.Label == "" {
			t.Errorf("surface info %+v", i)
		}
	}
}

// Açık ctx yüzeyi etiket sınıflamasını ezer (sağlık raporu, doğrulayıcı).
func TestThinkSurfaceCtxOverride(t *testing.T) {
	ctx := surfaceCtx("chat-guided")
	if got := ThinkSurfaceOf(ctx); got != ThinkGuided {
		t.Fatalf("label: %s", got)
	}
	if got := ThinkSurfaceOf(WithThinkingSurface(ctx, ThinkHealthReport)); got != ThinkHealthReport {
		t.Fatalf("override: %s", got)
	}
	if got := ThinkSurfaceOf(WithThinkingSurface(ctx, "")); got != ThinkGuided {
		t.Fatalf("empty override must not change: %s", got)
	}
}

func TestResolveSurfaceThinking(t *testing.T) {
	for _, c := range []struct{ mode, profile, want string }{
		{"", "", "off"}, {"", "on", "off"}, {"bogus", "on", "off"},
		{ThinkModeOff, "on", "off"},
		{ThinkModeOn, "", "on"}, {ThinkModeOn, "off", "on"},
		{ThinkModeInherit, "", ""}, {ThinkModeInherit, "on", "on"}, {ThinkModeInherit, "off", "off"},
	} {
		if got := ResolveSurfaceThinking(c.mode, c.profile); got != c.want {
			t.Errorf("mode=%q profile=%q → %q, want %q", c.mode, c.profile, got, c.want)
		}
	}
	// v0.10.2503 (operatör 2026-11-29; v0.10.2471'in "her yüzey açık"
	// varsayılanını anlatım yüzeylerinde tersine çevirir): araştırma, Derin
	// kip doğrulayıcısı ve karışık `other` AÇIK; anlatım / açıklama / özet
	// yüzeyleri ve sınıflayıcı KAPALI. Tablo açıkça yazılı: yeni yüzey
	// eklenince varsayılanı burada bilinçli seçilir.
	want := map[string]string{
		"investigation": ThinkModeOn, "verifier": ThinkModeOn, "other": ThinkModeOn,
		"intent": ThinkModeOff, "guided": ThinkModeOff, "health_report": ThinkModeOff,
		"explain": ThinkModeOff, "trace": ThinkModeOff, "trace_narrative": ThinkModeOff,
	}
	s := New(ProviderOpenAI, "", "qwen3-8b")
	if !reflect.DeepEqual(s.ThinkingModes(), want) {
		t.Errorf("fresh service: %v, want %v (operator default 2026-11-29)", s.ThinkingModes(), want)
	}
	if len(s.ThinkingModes()) != len(ThinkSurfaces()) {
		t.Fatalf("modes must list every surface")
	}
	if !reflect.DeepEqual(s.ThinkingModes(), DefaultThinkingModes()) {
		t.Fatalf("fresh service must equal DefaultThinkingModes: %v", s.ThinkingModes())
	}
}

// v0.10.2471 — kayıtlı ayar varsayılanı ezer; yalnız kaydı olmayan yüzey yeni
// varsayılanı alır. Kayıt seyrek: dokunulmayan yüzey depoya yazılmaz.
func TestThinkingStoredModesWinOverDefault(t *testing.T) {
	store := newMemStore()
	store.m[ThinkingRevKey] = []byte(`{"rev":1}`) // v0.10.2503 — kuşağı damgalı kayıt operatörün seçimi
	store.m[ThinkingSettingsKey] = []byte(`{"guided":"on","intent":"on","trace":"inherit"}`)
	s := New(ProviderOpenAI, "", "qwen3-8b")
	if err := s.LoadPersisted(context.Background(), store); err != nil {
		t.Fatal(err)
	}
	got := s.ThinkingModes()
	for k, want := range map[string]string{"guided": "on", "intent": "on", "trace": "inherit", // kayıtlı
		"health_report": "off", "explain": "off", "investigation": "on", "verifier": "on", "other": "on"} { // kayıtsız → varsayılan
		if got[k] != want {
			t.Errorf("%s=%s, want %s", k, got[k], want)
		}
	}
	if _, err := s.SaveThinkingModes(context.Background(), store, map[string]string{"explain": "on"}); err != nil {
		t.Fatal(err)
	}
	var blob map[string]string
	if err := json.Unmarshal(store.m[ThinkingSettingsKey], &blob); err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"guided": "on", "intent": "on", "trace": "inherit", "explain": "on"}; !reflect.DeepEqual(blob, want) {
		t.Fatalf("stored blob must hold only explicit surfaces: %v, want %v", blob, want)
	}
}

// v0.10.2471 — bütçe / cevap tavanı varsayılanı izler (mekanik v0.10.2458 ile aynı).
// v0.10.2503 — kayıtsız araştırma (chat) çağrısı düşünen bütçeyle; kayıtsız
// guided / açıklama / intent çağrısı düşünmesiz.
func TestThinkingDefaultDrivesBudgetAndBody(t *testing.T) {
	llm := newTuneLLM(t)
	s := llm.service(ModelProfile{Model: "qwen3-8b"})
	s.SetThinkingModes(nil) // gerçek varsayılan
	on := map[string]any{"enable_thinking": true}
	off := map[string]any{"enable_thinking": false}
	for _, c := range []struct {
		label string
		want  any
	}{{"chat-guided", off}, {"chat", on}, {"sre-investigate", on}, {"explain-problem", off}, {"explain-trace", off}, {"chat-intent", off}} {
		if _, err := s.Explain(surfaceCtx(c.label), "sys", "user"); err != nil {
			t.Fatalf("%s: %v", c.label, err)
		}
		if got := thinkingKwargs(t, llm); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: chat_template_kwargs=%v, want %v", c.label, got, c.want)
		}
	}
	caps := capsForProfile(ModelProfile{Model: "qwen3-8b"})
	thOn, _ := s.effectiveThinking(surfaceCtx("chat"), ModelProfile{Model: "qwen3-8b"})
	thOff, _ := s.effectiveThinking(surfaceCtx("chat-guided"), ModelProfile{Model: "qwen3-8b"})
	if a, b := resolveMaxTokens(0, 0, caps, thOn, 0), resolveMaxTokens(0, 0, caps, thOff, 0); b != defaultMaxTokens || (caps.DefaultMaxTokens > defaultMaxTokens && a <= b) {
		t.Errorf("budget must follow the surface default: chat=%d guided=%d (model default %d)", a, b, caps.DefaultMaxTokens)
	}
}

func thinkingKwargs(t *testing.T, l *tuneLLM) any {
	t.Helper()
	body, _ := l.last(t)
	return body["chat_template_kwargs"]
}

// Gövde: Qwen3 profilinde varsayılan (v0.10.2503: araştırma on, anlatım /
// açıklama / intent off) enable_thinking gönderir, kayıtlı kip kazanır, inherit profilin değerini
// (boşsa hiç); gemma'da hiçbir kipte anahtar yok; profil thinkingSwitch beyanı
// adı tanınmayan modelde anahtarı açar.
func TestProviderBodyPerSurfaceThinking(t *testing.T) {
	off := map[string]any{"enable_thinking": false}
	on := map[string]any{"enable_thinking": true}
	type step struct {
		modes map[string]string
		label string
		want  any
	}
	cases := []struct {
		name    string
		profile ModelProfile
		steps   []step
	}{
		{"qwen3", ModelProfile{Model: tuneQwen}, []step{
			{nil, "explain-trace", off},
			{nil, "chat", off}, // v0.10.2658 — Qwen3.8 Flash kartı: kayıtsız döngü kapalı
			{map[string]string{"investigation": "on"}, "chat", on},
			{nil, "explain-trace:chat", off},
			{nil, "chat-intent", off},
			{map[string]string{"trace": "off"}, "explain-trace", off},
			{map[string]string{"trace": "on"}, "explain-trace", on},
			{map[string]string{"trace": "on"}, "chat-intent", off},
			{map[string]string{"intent": "on"}, "chat-intent", on},
			{map[string]string{"intent": "inherit"}, "chat-intent", nil},
		}},
		{"qwen3 profile thinking=off, inherit", ModelProfile{Model: "qwen3-30b", Thinking: "off"}, []step{
			{nil, "chat", on}, // varsayılan on profilin off'unu ezer; profil yalnız inherit'te
			{map[string]string{"investigation": "inherit"}, "chat", off},
		}},
		{"gemma never gets the key", ModelProfile{Model: tuneGemma, Thinking: "on"}, []step{
			{nil, "explain-span", nil},
			{map[string]string{"explain": "on"}, "explain-span", nil},
			{map[string]string{"explain": "inherit"}, "explain-span", nil},
		}},
		{"alias with profile thinkingSwitch", ModelProfile{Model: "cosre-default", ThinkingSwitch: true}, []step{
			{nil, "chat-guided", off},
			{nil, "chat", on},
			{map[string]string{"guided": "on"}, "chat-guided", on},
		}},
		{"alias without flag", ModelProfile{Model: "cosre-default"}, []step{
			{map[string]string{"guided": "on"}, "chat-guided", nil},
		}},
	}
	for _, c := range cases {
		llm := newTuneLLM(t)
		s := llm.service(c.profile)
		s.SetThinkingModes(nil) // service() inherit kurar; bu test gerçek varsayılandan başlar
		for i, st := range c.steps {
			s.SetThinkingModes(st.modes)
			if _, err := s.Explain(surfaceCtx(st.label), "sys", "user"); err != nil {
				t.Fatalf("%s #%d: %v", c.name, i, err)
			}
			if got := thinkingKwargs(t, llm); !reflect.DeepEqual(got, st.want) {
				t.Errorf("%s #%d (%s, %v): chat_template_kwargs=%v, want %v", c.name, i, st.label, st.modes, got, st.want)
			}
			// araçlı yol aynı kararı verir
			if _, err := s.ChatWithTools(surfaceCtx(st.label), "sys", []ChatMessage{{Role: "user", Text: "u"}}, nil); err != nil {
				t.Fatalf("%s #%d tools: %v", c.name, i, err)
			}
			if got := thinkingKwargs(t, llm); !reflect.DeepEqual(got, st.want) {
				t.Errorf("%s #%d tools: chat_template_kwargs=%v, want %v", c.name, i, got, st.want)
			}
		}
	}
}

// Kalıcılık: kısmi PUT birleşir, ayrı anahtara yazılır, LoadPersisted (ai_copilot
// blobu boşken de) okur; bilinmeyen yüzey / kip reddedilir, store'a yazılmaz.
func TestThinkingModesPersistRoundTrip(t *testing.T) {
	store := newMemStore()
	s := New(ProviderOpenAI, "", "qwen3-8b")
	got, err := s.SaveThinkingModes(context.Background(), store, map[string]string{"trace": "on", "investigation": "inherit"})
	if err != nil {
		t.Fatal(err)
	}
	if got["trace"] != "on" || got["investigation"] != "inherit" || got["intent"] != "off" {
		t.Fatalf("merged %v", got)
	}
	var blob map[string]string
	if err := json.Unmarshal(store.m[ThinkingSettingsKey], &blob); err != nil || blob["trace"] != "on" {
		t.Fatalf("stored %s: %v", store.m[ThinkingSettingsKey], err)
	}
	if _, ok := store.m[settingsKey]; ok {
		t.Fatal("ai_copilot blob must not be written")
	}
	s2 := New(ProviderOpenAI, "", "qwen3-8b")
	if err := s2.LoadPersisted(context.Background(), store); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s2.ThinkingModes(), got) {
		t.Fatalf("reload %v, want %v", s2.ThinkingModes(), got)
	}
	for _, bad := range []map[string]string{{"nope": "on"}, {"trace": "auto"}} {
		if _, err := s.SaveThinkingModes(context.Background(), store, bad); err == nil {
			t.Errorf("%v must be rejected", bad)
		}
	}
	if s.ThinkingModes()["trace"] != "on" {
		t.Fatal("rejected PUT changed live modes")
	}
	// Bozuk blob yok sayılır (son iyi değer kalır).
	store.m[ThinkingSettingsKey] = []byte(`{"trace":"maybe"}`)
	if err := s2.LoadPersisted(context.Background(), store); err != nil {
		t.Fatal(err)
	}
	if s2.ThinkingModes()["trace"] != "on" {
		t.Fatal("invalid blob must be ignored")
	}
}

// Öz-gözlem: çağrı yüzey × düşünme etiketiyle sayılır.
func TestThinkingStatsPerSurface(t *testing.T) {
	llm := newTuneLLM(t)
	s := llm.service(ModelProfile{Model: tuneQwen})
	s.SetThinkingModes(map[string]string{"trace": "on"})
	for _, l := range []string{"explain-trace", "explain-trace", "chat-intent"} {
		if _, err := s.Explain(surfaceCtx(l), "sys", "user"); err != nil {
			t.Fatal(err)
		}
	}
	gl := newTuneLLM(t) // anahtarı olmayan model → unsupported
	gs := gl.service(ModelProfile{Model: tuneGemma})
	gs.SetThinkingModes(nil)
	if _, err := gs.Explain(surfaceCtx("explain-span"), "sys", "user"); err != nil {
		t.Fatal(err)
	}
	stats := s.ThinkingStats()
	if len(stats) != 2 || stats[0].Surface != "intent" || stats[0].Thinking != "off" || stats[0].Calls != 1 ||
		stats[1].Surface != "trace" || stats[1].Thinking != "on" || stats[1].Calls != 2 {
		t.Fatalf("stats %+v", stats)
	}
	if g := gs.ThinkingStats(); len(g) != 1 || g[0].Thinking != "unsupported" || g[0].Surface != "explain" {
		t.Fatalf("gemma stats %+v", g)
	}
}

// Kip açıkken model <think> bloğu üretirse cevap (buffered, akış, araçlı)
// soyulmuş gelir — katı JSON yüzeyi (niyet) dahil.
func TestThinkBlockStrippedWhenSurfaceOn(t *testing.T) {
	const answer = `{"intent":"service_health"}`
	raw := "<think>kullanıcı sağlık soruyor…</think>\n" + answer
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		if st, _ := req["stream"].(bool); st {
			w.Header().Set("Content-Type", "text/event-stream")
			for _, part := range []string{"<think>kullanıcı ", "sağlık soruyor…</think>\n", answer} {
				b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": part}}}})
				_, _ = w.Write([]byte("data: " + string(b) + "\n\n"))
			}
			_, _ = w.Write([]byte("data: [DONE]\n\n"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": raw}, "finish_reason": "stop"}}})
		_, _ = w.Write(b)
	}))
	defer srv.Close()
	p := ModelProfile{ID: "p", Provider: ProviderOpenAI, BaseURL: srv.URL + "/v1", Model: tuneQwen}
	s := New(ProviderOpenAI, "", p.Model)
	s.Configure(ProviderOpenAI, "", p.Model, p.BaseURL, false, true)
	s.SetProfiles([]ModelProfile{p}, "p", nil)
	s.SetThinkingModes(map[string]string{"intent": "on", "guided": "on", "investigation": "on"})

	if out, err := s.Explain(WithJSONMode(surfaceCtx("chat-intent")), "sys", "u"); err != nil || out != answer {
		t.Fatalf("buffered: %q %v", out, err)
	}
	var deltas strings.Builder
	out, err := s.StreamText(surfaceCtx("chat-guided"), "sys", "u", func(d string) { deltas.WriteString(d) })
	if err != nil || out != answer || strings.Contains(deltas.String(), "think") {
		t.Fatalf("stream: out=%q deltas=%q err=%v", out, deltas.String(), err)
	}
	turn, err := s.ChatWithTools(surfaceCtx("chat"), "sys", []ChatMessage{{Role: "user", Text: "u"}}, nil)
	if err != nil || turn.Text != answer {
		t.Fatalf("tools: %q %v", turn.Text, err)
	}
}

// v0.10.2503 — tek seferlik kuşak (operatör 2026-11-29: mevcut kurulum elle
// ayar gerektirmesin). Kuşak anahtarı olmayan kurulumda kayıtlı tablo OKUNMAZ:
// her yüzey önerilen varsayılanı alır. İlk admin yazımı kuşağı damgalar;
// sonraki yüklemelerde yazılan değer kazanır ve eski kayıt geri gelmez.
func TestThinkingDefaultsRevResetsStoredTableOnce(t *testing.T) {
	ctx := context.Background()
	store := newMemStore()
	// v0.10.2500'ün bıraktığı kayıt: v0.10.2471 varsayılanının tersine çevrilmiş
	// ve aynen yazılmış yüzeyler karışık.
	old := `{"guided":"on","health_report":"on","explain":"inherit","intent":"on","investigation":"off","trace":"on"}`
	store.m[ThinkingSettingsKey] = []byte(old)
	s := New(ProviderOpenAI, "", "qwen3-8b")
	for i := 0; i < 2; i++ { // açılış + 30 sn yenileme: sonuç aynı
		if err := s.LoadPersisted(ctx, store); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(s.ThinkingModes(), DefaultThinkingModes()) {
			t.Fatalf("yükleme %d: kuşaksız kayıt okunmamalı, önerilen varsayılan geçerli: %v", i+1, s.ThinkingModes())
		}
	}
	if string(store.m[ThinkingSettingsKey]) != old || store.m[ThinkingRevKey] != nil {
		t.Fatal("okuma yolu depoya yazmamalı")
	}
	// Canlı tablodaki eski kayıt da düşer (çalışan pod'da sürüm geçişi yok ama
	// yenileme döngüsü aynı işlev: bellekte kalan eski değer sızmasın).
	s.SetThinkingModes(map[string]string{"guided": "on"})
	if err := s.LoadPersisted(ctx, store); err != nil || s.ThinkingModes()["guided"] != ThinkModeOff {
		t.Fatalf("bellekteki eski kayıt düşmeli: %v (%v)", s.ThinkingModes(), err)
	}

	// Admin kuşaktan SONRA bir yüzeyi değiştirir: yalnız o yüzey saklanır, kuşak damgalanır.
	got, err := s.SaveThinkingModes(ctx, store, map[string]string{"guided": "on"})
	if err != nil {
		t.Fatal(err)
	}
	want := DefaultThinkingModes()
	want["guided"] = ThinkModeOn
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("yazım sonrası tablo %v, beklenen %v", got, want)
	}
	if string(store.m[ThinkingSettingsKey]) != `{"guided":"on"}` || string(store.m[ThinkingRevKey]) != `{"rev":1}` {
		t.Fatalf("depo: tablo %s, kuşak %s", store.m[ThinkingSettingsKey], store.m[ThinkingRevKey])
	}
	for i := 0; i < 2; i++ { // yeni süreç, iki yükleme: seçim kalıcı, yeniden sıfırlanmaz
		s2 := New(ProviderOpenAI, "", "qwen3-8b")
		if err := s2.LoadPersisted(ctx, store); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(s2.ThinkingModes(), want) {
			t.Fatalf("yükleme %d: kuşaktan sonra yazılan seçim korunmalı: %v", i+1, s2.ThinkingModes())
		}
	}

	// Kayıt yok → önerilen varsayılan; bozuk kuşak anahtarı eski kuşak sayılır.
	if fresh := New(ProviderOpenAI, "", "qwen3-8b"); fresh.LoadPersisted(ctx, newMemStore()) != nil ||
		!reflect.DeepEqual(fresh.ThinkingModes(), DefaultThinkingModes()) {
		t.Fatalf("kayıtsız kurulum: %v", fresh.ThinkingModes())
	}
	store.m[ThinkingRevKey] = []byte(`{bozuk`)
	s3 := New(ProviderOpenAI, "", "qwen3-8b")
	if err := s3.LoadPersisted(ctx, store); err != nil || !reflect.DeepEqual(s3.ThinkingModes(), DefaultThinkingModes()) {
		t.Fatalf("bozuk kuşak anahtarı eski kuşak sayılmalı: %v (%v)", s3.ThinkingModes(), err)
	}
}

// v0.10.2505 (operatör-bildirimli: explain-trace:chat turu 64,6 sn, çıktının
// ~%96'sı düşünme) — trace açıklaması varsayılan olarak düşünme-kapalı anahtarı
// taşır; Derin kipte taşımaz (v0.10.2505 öncesi gövde); kayıtlı admin kipi
// Derin'de de kazanır; anahtarı olmayan profil ve diğer yüzeyler bayt bayt aynı.
func TestTraceExplainThinkingOffByDefaultNotInDeep(t *testing.T) {
	off := map[string]any{"enable_thinking": false}
	on := map[string]any{"enable_thinking": true}
	llm := newTuneLLM(t)
	s := llm.service(ModelProfile{Model: tuneQwen})
	deep := func(label string) context.Context { return WithDeepAnswer(surfaceCtx(label)) }
	for i, c := range []struct {
		modes map[string]string
		ctx   context.Context
		want  any
	}{
		{nil, surfaceCtx("explain-trace:chat"), off},
		{nil, surfaceCtx("explain-trace"), off},
		{nil, deep("explain-trace:chat"), on}, // Derin düşünmeyi korur
		{nil, WithoutDeepAnswer(deep("explain-trace:chat")), off},
		{map[string]string{"trace": "off"}, deep("explain-trace:chat"), off}, // kayıtlı seçim Derin'de de kazanır
		{map[string]string{"trace": "on"}, surfaceCtx("explain-trace:chat"), on},
		{map[string]string{"trace": "inherit"}, surfaceCtx("explain-trace:chat"), nil},
		{nil, deep("chat-intent"), off},                                                  // Derin istisnası yalnız trace
		{nil, WithThinkingSurface(deep("explain-trace:chat"), ThinkTraceNarrative), off}, // anlatım Derin'de de eskisi gibi
	} {
		s.SetThinkingModes(c.modes)
		if _, err := s.Explain(c.ctx, "sys", "user"); err != nil {
			t.Fatalf("#%d: %v", i, err)
		}
		if got := thinkingKwargs(t, llm); !reflect.DeepEqual(got, c.want) {
			t.Errorf("#%d (%v): chat_template_kwargs=%v, want %v", i, c.modes, got, c.want)
		}
	}
	// Öncelik (prod bulgusu): yüzey kipi profilin Thinking alanından ÖNCE gelir.
	// Profil "off" iken yüzey "on" (v0.10.2471–2501 varsayılanı) gövdeye
	// enable_thinking=true yazıyordu — profilde düşünmeyi kapatmak trace
	// açıklamasını etkilemiyordu. Profilin alanı yalnız yüzey "inherit" iken okunur.
	for i, c := range []struct {
		profile ModelProfile
		modes   map[string]string
		want    any
	}{
		{ModelProfile{Model: tuneQwen, Thinking: "off"}, map[string]string{"trace": "on"}, on},     // eski varsayılan: profil ezilir
		{ModelProfile{Model: tuneQwen, Thinking: "off"}, nil, off},                                 // yeni varsayılan
		{ModelProfile{Model: tuneQwen, Thinking: "on"}, nil, off},                                  // profil "on" da yüzeyi ezmez
		{ModelProfile{Model: tuneQwen, Thinking: "on"}, map[string]string{"trace": "inherit"}, on}, // inherit → profil
		{ModelProfile{Model: "cosre-default", ThinkingSwitch: true, Thinking: "off"}, nil, off},    // geçit takma adı + beyan
		{ModelProfile{Model: "cosre-default", Thinking: "off"}, nil, nil},                          // takma ad, beyan yok: anahtar gönderilemez
		{ModelProfile{Model: "cosre-default"}, map[string]string{"trace": "off"}, nil},             //   〃 (kayıtlı off da gövdeye inemez)
	} {
		l := newTuneLLM(t)
		ps := l.service(c.profile)
		ps.SetThinkingModes(c.modes)
		if _, err := ps.Explain(surfaceCtx("explain-trace:chat"), "sys", "user"); err != nil {
			t.Fatalf("öncelik #%d: %v", i, err)
		}
		if got := thinkingKwargs(t, l); !reflect.DeepEqual(got, c.want) {
			t.Errorf("öncelik #%d (%+v, %v): chat_template_kwargs=%v, want %v", i, c.profile, c.modes, got, c.want)
		}
	}
	// Anahtarı olmayan profil: gövdeye hiçbir kipte düşünme alanı inmez.
	g := newTuneLLM(t)
	gs := g.service(ModelProfile{Model: tuneGemma})
	gs.SetThinkingModes(nil)
	if _, err := gs.Explain(surfaceCtx("explain-trace:chat"), "sys", "user"); err != nil {
		t.Fatal(err)
	}
	if got := thinkingKwargs(t, g); got != nil {
		t.Errorf("anahtarsız profil gövdesi değişti: %v", got)
	}
	// Diğer yüzeyler: istek gövdesi v0.10.2505 öncesi varsayılanla (kayıtsız
	// trace "on" iken) bayt bayt aynı.
	for _, label := range []string{"chat", "chat-guided", "explain-problem", "explain-span", "chat-intent", "runbook", "sre-investigate"} {
		s.SetThinkingModes(nil)
		if _, err := s.Explain(surfaceCtx(label), "sys", "user"); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		now := llm.lastRaw(t)
		s.SetThinkingModes(map[string]string{"trace": "on"}) // eski trace varsayılanı
		if _, err := s.Explain(surfaceCtx(label), "sys", "user"); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		if before := llm.lastRaw(t); before != now {
			t.Errorf("%s: istek gövdesi değişti\n önce: %s\n şimdi: %s", label, before, now)
		}
	}
	// Bütçe: düşünme kapalıyken trace açıklamasının completion bütçesi taban
	// (profil / küresel değer yoksa defaultMaxTokens); bu sürüm tavan eklemez.
	s.SetThinkingModes(nil)
	if _, err := s.Explain(surfaceCtx("explain-trace:chat"), "sys", "user"); err != nil {
		t.Fatal(err)
	}
	body, _ := llm.last(t)
	if got, _ := body["max_tokens"].(float64); int(got) != defaultMaxTokens {
		t.Errorf("explain-trace:chat max_tokens=%v, want %d", body["max_tokens"], defaultMaxTokens)
	}
}

// lastRaw — son isteğin ham gövdesi (bayt bayt kıyas).
func (l *tuneLLM) lastRaw(t *testing.T) string {
	t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.bodies) == 0 {
		t.Fatal("uç hiç istek almadı")
	}
	return string(l.bodies[len(l.bodies)-1])
}

// v0.10.2658 (operatör kararı 2026-12-19) — model kartının döngü varsayılanı:
// Qwen3.8 Flash'ta kayıtsız investigation kapalı, öteki ailelerde açık; kayıtlı
// on / off / inherit her ailede kazanır; Derin turu (kayıtsızken) düşünür,
// kayıtlı "off" Derin'de de kazanır. Diğer yüzeyler etkilenmez.
func TestLoopThinkingModelDefault(t *testing.T) {
	off := map[string]any{"enable_thinking": false}
	on := map[string]any{"enable_thinking": true}
	deep := func(label string) context.Context { return WithDeepAnswer(surfaceCtx(label)) }
	type step struct {
		modes map[string]string
		ctx   context.Context
		want  any
	}
	for _, c := range []struct {
		model string
		steps []step
	}{
		{tuneQwen, []step{
			{nil, surfaceCtx("chat"), off},
			{nil, surfaceCtx("sre-investigate"), off},
			{nil, surfaceCtx(SurfaceChatResearch), off},
			{nil, deep("chat"), on},
			{nil, WithoutDeepAnswer(deep("chat")), off},
			{map[string]string{"investigation": "on"}, surfaceCtx("chat"), on},
			{map[string]string{"investigation": "off"}, deep("chat"), off}, // kayıtlı off Derin'de de kazanır
			{map[string]string{"investigation": "inherit"}, surfaceCtx("chat"), nil},
			{nil, WithThinkingSurface(surfaceCtx("chat"), ThinkVerifier), on},
			{nil, surfaceCtx("nl-query"), on}, // other
			{nil, surfaceCtx("chat-guided"), off},
		}},
		{"qwen3-30b", []step{
			{nil, surfaceCtx("chat"), on},
			{nil, deep("chat"), on},
			{map[string]string{"investigation": "off"}, surfaceCtx("chat"), off},
		}},
	} {
		llm := newTuneLLM(t)
		s := llm.service(ModelProfile{Model: c.model})
		for i, st := range c.steps {
			s.SetThinkingModes(st.modes)
			if _, err := s.Explain(st.ctx, "sys", "user"); err != nil {
				t.Fatalf("%s #%d: %v", c.model, i, err)
			}
			if got := thinkingKwargs(t, llm); !reflect.DeepEqual(got, st.want) {
				t.Errorf("%s #%d (%v): chat_template_kwargs=%v, want %v", c.model, i, st.modes, got, st.want)
			}
		}
	}
	// Admin görünümü: kayıtsız → model varsayılanı; kayıtlı → stored.
	llm := newTuneLLM(t)
	s := llm.service(ModelProfile{Model: tuneQwen})
	s.SetThinkingModes(nil)
	if st := s.ThinkingSurfaceStates()["investigation"]; st.Mode != "off" || st.Stored || st.Default != "off" || st.DefaultSource != ThinkDefaultModel {
		t.Fatalf("unsaved Qwen3.8 Flash investigation: %+v", st)
	}
	s.SetThinkingModes(map[string]string{"investigation": "on"})
	if st := s.ThinkingSurfaceStates()["investigation"]; st.Mode != "on" || !st.Stored || st.Default != "off" {
		t.Fatalf("saved on wins: %+v", st)
	}
}

// v0.10.2658 — kartı boş ailelerde istek gövdesi bayt bayt aynı: kayıtsız
// investigation gövdesi (Derin olsun olmasın) eski varsayılanın — kayıtlı "on" —
// gövdesiyle aynı; çözüm her yüzey × Derin için eski kuralla (Derin + trace →
// on, yoksa defaultThinkMode) eşit.
func TestLoopThinkingDefaultBodyUnchangedOtherFamilies(t *testing.T) {
	for _, m := range []string{tuneGemma, "qwen3-30b", "cosre-default", "gpt-4o", ""} {
		c := capsForProfile(ModelProfile{Model: m})
		for _, inf := range ThinkSurfaces() {
			for _, deep := range []bool{false, true} {
				old := defaultThinkMode(inf.ID)
				if deep && inf.ID == ThinkTrace {
					old = ThinkModeOn
				}
				if got, _ := unsavedThinkMode(inf.ID, c, deep); got != old {
					t.Errorf("%q %s deep=%v: %s, want %s (pre-2658)", m, inf.ID, deep, got, old)
				}
			}
		}
	}
	for _, m := range []string{tuneGemma, "qwen3-30b", "cosre-default"} {
		for _, deep := range []bool{false, true} {
			llm := newTuneLLM(t)
			s := llm.service(ModelProfile{Model: m})
			ctx := surfaceCtx("chat")
			if deep {
				ctx = WithDeepAnswer(ctx)
			}
			var bodies [2]string
			for i, modes := range []map[string]string{nil, {"investigation": "on"}} {
				s.SetThinkingModes(modes)
				if _, err := s.Explain(ctx, "sys", "user"); err != nil {
					t.Fatal(err)
				}
				bodies[i] = llm.lastRaw(t)
			}
			if bodies[0] != bodies[1] {
				t.Errorf("%s deep=%v: unsaved body %s != saved-on body %s", m, deep, bodies[0], bodies[1])
			}
		}
	}
}
