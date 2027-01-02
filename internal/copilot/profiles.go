package copilot

// profiles.go — v0.10.175 (operatör: "birden fazla model eklenebilsin — ayrı
// endpoint'ler de olabilir; varsayılanı admin seçer"; spec onayı 2026-08-30).
//
// Tek provider/baseURL/apiKey/model yerine MODEL PROFİLLERİ: her profil kendi
// sağlayıcısı, endpoint'i, anahtarı, model adı, TLS ayarı ve isteğe bağlı
// tuning'iyle (maxTokens/temperature/timeoutS; 0/nil = küresel) bağımsız bir
// uç. Admin bir profili VARSAYILAN seçer; çağrı profili şu sırayla çözülür:
//   WithProfile(ctx, id) > surfaceProfiles[CallMeta.Surface] > varsayılan.
// Yüzey eşlemesi iki grup için kullanılır (chat-intent → küçük yerel model,
// *-auto-explain → arka plan), ama harita ham yüzey adıyla saklanır.
//
// Geriye uyumluluk — iki yönde:
//   - Eski düz alanlar (s.provider/apiKey/model/baseURL/skipTLS/cli) VARSAYILAN
//     profilin aynasıdır: Snapshot/Configured/Active/ActiveModel ve eski
//     Configure/SavePersisted çağrıları aynen çalışır (Configure = varsayılan
//     profili düzenler, ötekilere dokunmaz).
//   - Blob (persisted) profiller listesini VE düz alanları birlikte yazar:
//     rolling deploy'da eski binary düz alanları okur, yeni binary listeyi
//     ([[feedback-distributed-column-safety]] sınıfı — prod'u iki kez kırdı).
//     Profilsiz eski blob → tek 'default' profile göç (LoadPersisted).
// Profil başına http.Client (skipTLS + zaman aşımı) ve GitHub oturum jetonu;
// JSON/stream yetenek önbellekleri zaten (provider, base, model) anahtarlı —
// profil ayrımı için yeterli, dokunulmadı. Değişmeyen profilin runtime'ı
// SetProfiles'ta korunur (30 s'lik config refresh istemciyi yeniden kurmaz).

import (
	"context"
	"errors"
	"fmt"
	"github.com/cilcenk/coremetry/internal/ai/modelcaps"
	"github.com/cilcenk/coremetry/internal/ai/provider"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

// DefaultProfileID — göçte ve New()'da üretilen tek profilin kimliği.
const DefaultProfileID = "default"

// MaxProfiles — tek system_settings blobu her AI yazımında yeniden yazılır (#13).
const MaxProfiles = 20

// ErrProfileNotFound — API 404'e çevirir (#12).
var ErrProfileNotFound = errors.New("profil yok")

type ModelProfile struct {
	ID       string `json:"id"`
	Label    string `json:"label,omitempty"`
	Provider string `json:"provider"`
	BaseURL  string `json:"baseUrl,omitempty"`
	// APIKey blob'da saklanır; API katmanı ayar yanıtlarında ASLA geri vermez (hasKey).
	// Tek istisna (v0.10.2496): admin'in isteğe bağlı gösterimi, api/ai_settings_key_reveal.go.
	APIKey  string `json:"apiKey,omitempty"`
	Model   string `json:"model,omitempty"`
	SkipTLS bool   `json:"skipTls,omitempty"`
	// Profil başına tuning; 0 / nil = küresel değer (ConfigureTuning).
	MaxTokens   int      `json:"maxTokens,omitempty"`
	Temperature *float64 `json:"temperature,omitempty"`
	TimeoutS    int      `json:"timeoutS,omitempty"`
	// Thinking — v0.10.534 (modelcaps): "" dokunma | "off" | "on". Ailenin
	// anahtarı biliniyorsa (Qwen3: chat_template_kwargs.enable_thinking)
	// gövdeye iner; bilinmiyorsa bir kez uyarılır, gövde değişmez.
	Thinking string `json:"thinking,omitempty"`
	// ThinkingSwitch — v0.10.2458: admin BEYANI "bu uç Qwen3 şablon anahtarını
	// (chat_template_kwargs.enable_thinking) kabul eder" — geçit takma adı
	// model ailesini saklıyorsa. Ad Qwen3 ise gereksiz (modelcaps zaten bilir).
	ThinkingSwitch bool `json:"thinkingSwitch,omitempty"`
	// ThinkingSwitchKind — v0.10.2656: admin BEYANI, UCUN anladığı düşünme
	// anahtarı: "" = otomatik (model ailesi + ThinkingSwitch; bugünkü gövde
	// bayt bayt aynı) | "chat_template_kwargs" (şablon alanı) | "reasoning"
	// (üst düzey reasoning nesnesi) | "enable_thinking" (üst düzey boolean
	// alan). Boş değilse aileyi ve ThinkingSwitch'i ezer. Model / host adından çıkarım YOK; yalnız openai-uyumlu profil.
	ThinkingSwitchKind string `json:"thinkingSwitchKind,omitempty"`
	// Toolset — v0.10.1302 (modelcaps): CoSRE sohbet kataloğu "" otomatik
	// (model adı ≤12B → simple, aksi/bilinmeyen → full) | "simple" (serbest-
	// sorgu araçları gizli) | "full". Çözüm: (*Service).ToolsetFor.
	Toolset string `json:"toolset,omitempty"`
	// Description — v0.10.1138: sohbet model seçicisindeki kısa açıklama
	// ("Hızlı, kısa cevaplar"); sır değil, /api/copilot/config'e girer.
	Description string `json:"description,omitempty"`
	// Roles — v0.10.1138: bu profili sohbette AÇIKÇA seçebilecek roller
	// (admin|editor|viewer). Boş = herkes. Yalnız açık seçimi kısıtlar:
	// seçimsiz istek varsayılan profil / yüzey eşlemesiyle koşar.
	Roles []string `json:"roles,omitempty"`
	// Deep — v0.10.1150: "Derin düşün" profili. Sohbette Derin açıkken ve
	// kullanıcı AÇIKÇA profil seçmemişken bu profil kullanılır (rol allowlist'i
	// yine geçerli; geçmezse sessizce mevcut model). Tek profil işaretli olur:
	// UpsertProfile yenisini işaretleyince diğerlerinden düşürür.
	Deep bool `json:"deep,omitempty"`
	// Headers — v0.10.1238: bu profilin her LLM isteğine eklenen HTTP
	// başlıkları (ör. geçit yönlendirmesi `x-cluster: test-v2`). Auth/sürüm
	// başlıklarını ezemez (provider.ValidateHeaders ayrılmış adları reddeder).
	Headers map[string]string `json:"headers,omitempty"`
	// LocalOnly — v0.10.1451 (karar 8, R1): admin BEYANI "bu uç self-hosted;
	// kaynak kod ve wiki içeriği yalnız buna gidebilir". Yalnız openai-uyumlu
	// + özel host (validateLocalOnly); model adından çıkarım YOK (sensitive.go).
	LocalOnly bool `json:"localOnly,omitempty"`
	// StrictToolArgs — v0.10.1456 (C1, opsiyonel guided decoding): openai-
	// uyumlu araç tanımlarına `strict:true` + additionalProperties:false
	// (provider/tools.go). Varsayılan kapalı = modele giden katalog bayt bayt
	// aynı. Anthropic yolunda yok sayılır; model ailesinden çıkarım YOK.
	StrictToolArgs bool `json:"strictToolArgs,omitempty"`
	// TextToolCalls — v0.10.2495, üç değer v0.10.2499: "" = OTOMATİK
	// (metinden çağrı ayrıştırıcısı — provider/toolcall_text.go — sessiz
	// emniyet ağı olarak kalır, akış kapısının satır muhafızı UYGULANMAZ;
	// metinden çağrı gelirse yayınlanan metin geri alınır) | "on" = eski yol
	// (ayrıştırıcı + satır muhafızı; çağrıyı metne gömen model) | "off" =
	// ikisi de yok. Model adından çıkarım YOK: admin beyanı, profil verisi.
	TextToolCalls string `json:"textToolCalls,omitempty"`
	// MaxConcurrent — operatör kararı 2026-12-19: bu profilin sunucusuna
	// (host) aynı anda en çok kaç ETKİLEŞİMLİ çağrı (provider_gate.go).
	// 0 = varsayılan (gateInteractiveMax = 2; davranış bayt bayt aynı).
	// Kapı host anahtarlı: aynı host'u kullanan profillerin EN BÜYÜĞÜ geçerli
	// (hostInteractiveLimits). Arka plan sınırı değişmez.
	MaxConcurrent int `json:"maxConcurrent,omitempty"`
	// PresencePenalty — QA 2026-12-19 ayar deneyi: model kartının DOĞRUDAN
	// (düşünme kapalı) kip önerisindeki presence_penalty'yi ezer (Qwen 3.8
	// Flash ailesinde bugün 1.5). nil = kartın değeri (gövde bayt bayt aynı).
	// Yalnız önerilen örneklemesi olan modelde ve aynı yoldan iner
	// (modelcaps.WithSampling); uç reddederse aynı düşüşle sökülür
	// (sampling_fallback.go). Katı JSON çağrısında örnekleme hiç inmez.
	PresencePenalty *float64 `json:"presencePenalty,omitempty"`
}

// PresencePenaltyMin / PresencePenaltyMax — openai-uyumlu alanın aralığı.
const (
	PresencePenaltyMin = -2.0
	PresencePenaltyMax = 2.0
)

// MaxConcurrentLimit — profil maxConcurrent üst sınırı (0 = varsayılan, 1..32).
const MaxConcurrentLimit = 32

// Profil textToolCalls değerleri (boş = otomatik).
const (
	TextToolCallsOff = "off"
	TextToolCallsOn  = "on"
)

// ValidTextToolCalls — SAF: kapalı küme ("" | "on" | "off").
func ValidTextToolCalls(v string) bool {
	return v == "" || v == TextToolCallsOn || v == TextToolCallsOff
}

// ErrProfileForbidden — çağıranın rolü profili seçemez (API 403'e çevirir).
var ErrProfileForbidden = errors.New("bu model profili rolüne kapalı")

// profileRoles — rol allowlist'inin geçerli değerleri (auth rolleriyle aynı
// dizgiler; copilot paketi auth'u içe aktarmaz).
var profileRoles = map[string]bool{"admin": true, "editor": true, "viewer": true}

// ProfileRoleAllowed — SAF: boş liste herkes; aksi hâlde rol listede olmalı.
func ProfileRoleAllowed(p ModelProfile, role string) bool {
	if len(p.Roles) == 0 {
		return true
	}
	for _, r := range p.Roles {
		if r == role {
			return true
		}
	}
	return false
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func sameHeaders(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if bv, ok := b[k]; !ok || bv != v {
			return false
		}
	}
	return true
}

// sameProfile — Temperature işaretçi olduğu için == kullanılamaz.
func sameProfile(a, b ModelProfile) bool {
	if a.ID != b.ID || a.Label != b.Label || a.Provider != b.Provider || a.BaseURL != b.BaseURL ||
		a.APIKey != b.APIKey || a.Model != b.Model || a.SkipTLS != b.SkipTLS ||
		a.MaxTokens != b.MaxTokens || a.TimeoutS != b.TimeoutS || a.Thinking != b.Thinking || a.ThinkingSwitch != b.ThinkingSwitch || a.ThinkingSwitchKind != b.ThinkingSwitchKind || a.Toolset != b.Toolset ||
		a.Description != b.Description || !sameStrings(a.Roles, b.Roles) || a.Deep != b.Deep || a.LocalOnly != b.LocalOnly || a.StrictToolArgs != b.StrictToolArgs || a.TextToolCalls != b.TextToolCalls ||
		a.MaxConcurrent != b.MaxConcurrent || !sameHeaders(a.Headers, b.Headers) {
		return false
	}
	if !sameFloatPtr(a.PresencePenalty, b.PresencePenalty) {
		return false
	}
	return sameFloatPtr(a.Temperature, b.Temperature)
}

// sameFloatPtr — iki isteğe bağlı sayı aynı mı (ikisi de nil ya da eşit).
func sameFloatPtr(a, b *float64) bool {
	if (a == nil) != (b == nil) {
		return false
	}
	return a == nil || *a == *b
}

type profileRuntime struct {
	cfg        ModelProfile
	cli        *http.Client
	cliSkipTLS bool
	ghSessTok  string
	ghSessExp  time.Time
}

func (rt *profileRuntime) effectiveTimeout(global time.Duration) time.Duration {
	if rt.cfg.TimeoutS > 0 {
		return time.Duration(rt.cfg.TimeoutS) * time.Second
	}
	return global
}

// ensureClient — zaman aşımı / TLS değişmediyse mevcut istemci kalır.
func (rt *profileRuntime) ensureClient(global time.Duration) {
	want := rt.effectiveTimeout(global)
	if rt.cli != nil && rt.cli.Timeout == want && rt.cliSkipTLS == rt.cfg.SkipTLS {
		return
	}
	rt.cli = buildCopilotHTTPClient(rt.cfg.SkipTLS, want)
	rt.cliSkipTLS = rt.cfg.SkipTLS
}

type profileKey struct{}

// WithProfile — bu çağrı için profil override'ı (bağlantı testi, ileride sohbet seçici).
func WithProfile(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, profileKey{}, id)
}

func profileFromContext(ctx context.Context) string {
	v, _ := ctx.Value(profileKey{}).(string)
	return v
}

var profileIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)

// ValidateProfile — kimlik biçimi, sağlayıcı, tuning sınırları (ValidateTuning).
func ValidateProfile(p ModelProfile) error {
	if !profileIDRe.MatchString(p.ID) {
		return errors.New("profil kimliği [a-z0-9][a-z0-9_-]{0,39} olmalı")
	}
	switch p.Provider {
	case ProviderAnthropic, ProviderGitHub, ProviderOpenAI:
	default:
		return errors.New("provider 'anthropic', 'github' ya da 'openai' olmalı")
	}
	if len(p.Label) > 60 {
		return errors.New("label ≤ 60 karakter")
	}
	if !modelcaps.ValidThinking(p.Thinking) {
		return errors.New("thinking boş, 'off' ya da 'on' olmalı")
	}
	if !modelcaps.ValidSwitch(p.ThinkingSwitchKind) { // v0.10.2656
		return errors.New("thinkingSwitchKind boş (otomatik), 'chat_template_kwargs', 'reasoning' ya da 'enable_thinking' olmalı")
	}
	if p.ThinkingSwitchKind != "" && p.Provider != ProviderOpenAI {
		return errors.New("thinkingSwitchKind yalnız openai-uyumlu profilde")
	}
	if !modelcaps.ValidToolset(p.Toolset) { // v0.10.1302
		return errors.New("toolset boş (otomatik), 'simple' ya da 'full' olmalı")
	}
	if !ValidTextToolCalls(p.TextToolCalls) { // v0.10.2495
		return errors.New("textToolCalls boş (otomatik), 'on' ya da 'off' olmalı")
	}
	if p.MaxConcurrent < 0 || p.MaxConcurrent > MaxConcurrentLimit {
		return fmt.Errorf("maxConcurrent 0 (varsayılan) ya da 1..%d olmalı", MaxConcurrentLimit)
	}
	if pp := p.PresencePenalty; pp != nil && !(*pp >= PresencePenaltyMin && *pp <= PresencePenaltyMax) { // NaN da reddedilir
		return fmt.Errorf("presencePenalty boş (model kartı) ya da %g..%g olmalı", PresencePenaltyMin, PresencePenaltyMax)
	}
	if len([]rune(p.Description)) > 120 {
		return errors.New("description ≤ 120 karakter")
	}
	if err := provider.ValidateHeaders(p.Headers); err != nil {
		return err
	}
	if err := validateLocalOnly(p); err != nil { // v0.10.1451
		return err
	}
	seen := map[string]bool{}
	for _, r := range p.Roles {
		if !profileRoles[r] {
			return fmt.Errorf("roles yalnız admin, editor, viewer içerebilir (%q)", r)
		}
		if seen[r] {
			return fmt.Errorf("roles tekrar ediyor (%q)", r)
		}
		seen[r] = true
	}
	// v0.10.2375 — maxTokens üst sınırı model-farkında (çıktı tavanı bilinen
	// modelde o; bilinmeyende 32768 aynen).
	return validateTuningWithin(p.MaxTokens, p.Temperature, p.TimeoutS, profileMaxTokensLimit(p.Model))
}

// ── küme yönetimi (s.mu altında) ───────────────────────────────────────

func (s *Service) setProfilesLocked(profiles []ModelProfile, defaultID string, surface map[string]string) {
	next := make(map[string]*profileRuntime, len(profiles))
	order := make([]string, 0, len(profiles))
	rebuilt := false
	for _, p := range profiles {
		if p.ID == "" {
			continue
		}
		if _, dup := next[p.ID]; dup { // elle düzenlenmiş blobda kopya kimlik (#14)
			continue
		}
		if p.Provider == "" {
			p.Provider = ProviderAnthropic
		}
		rt := &profileRuntime{cfg: p}
		if old := s.profiles[p.ID]; old != nil {
			if sameProfile(old.cfg, p) {
				rt = old
			} else {
				rebuilt = true
				if old.cfg.Provider == p.Provider && old.cfg.APIKey == p.APIKey {
					rt.ghSessTok, rt.ghSessExp = old.ghSessTok, old.ghSessExp
				}
			}
		} else {
			rebuilt = true
		}
		rt.ensureClient(s.clientTimeoutLocked())
		next[p.ID] = rt
		order = append(order, p.ID)
	}
	if rebuilt || len(next) != len(s.profiles) {
		// Bir profil değişti/eklendi/silindi → (provider, base, model) anahtarlı
		// yetenek önbellekleri sıfırlanır (aynı üçlü, farklı TLS/anahtar — #10).
		// Değişmeyen küme (30 s refresh) DOKUNMAZ.
		s.streamUnsupported = nil
		s.streamNoEnd = nil
		s.jsonModeUnsupported = nil
		s.jsonSchemaUnsupported = nil
	}
	s.profiles = next
	s.profileOrder = order
	if _, ok := next[defaultID]; !ok {
		defaultID = ""
		if len(order) > 0 {
			defaultID = order[0]
		}
	}
	s.defaultID = defaultID
	s.surfaceProfiles = map[string]string{}
	for k, v := range surface {
		if _, ok := next[v]; ok && k != "" {
			s.surfaceProfiles[k] = v
		}
	}
	s.mirrorDefaultLocked()
	gate.setInteractiveLimits(hostInteractiveLimits(s.profilesLocked())) // 2026-12-19
}

// hostInteractiveLimits — SAF, operatör kararı 2026-12-19: profil kümesinden
// sağlayıcı host'u → etkileşimli kapı sınırı. Aynı host'u kullanan profillerin
// en büyük maxConcurrent'ı; hiçbiri ayarlamamışsa host listede yok (kapı
// varsayılanı). Host, kapının anahtarıyla aynı: istek URL'sinin Host'u
// (port dahil); baseUrl boşsa sağlayıcının bulut varsayılanı.
func hostInteractiveLimits(profiles []ModelProfile) map[string]int {
	out := map[string]int{}
	for _, p := range profiles {
		n := effectiveMaxConcurrent(p)
		if n <= 0 {
			continue
		}
		h := profileHost(p)
		if h == "" {
			continue
		}
		if n > out[h] {
			out[h] = n
		}
	}
	return out
}

// SelfHostedMaxConcurrent — operatör kararı 2026-12-19: kendi ağ geçidine
// (OpenAI-uyumlu, özel base URL) bağlı profilin maxConcurrent boşken
// varsayılanı. Prod'daki yerel LLM ağ geçidi paralel çağrıyı kaldırır; bulut
// sağlayıcı varsayılanları (base URL boş: Anthropic / OpenAI / GitHub) 2'de
// kalır (gateInteractiveMax) — hız sınırı hatası riski.
const SelfHostedMaxConcurrent = 8

// effectiveMaxConcurrent — SAF: profilin kapıya önerdiği etkileşimli sınır.
// Açık değer kazanır; boşsa özel base URL'li OpenAI-uyumlu profil
// SelfHostedMaxConcurrent, diğerleri 0 (= kapı varsayılanı 2). Host adına
// bakılmaz: ayrım yalnız sağlayıcı türü + base URL'in admin'ce girilmiş olması.
func effectiveMaxConcurrent(p ModelProfile) int {
	if p.MaxConcurrent > 0 {
		return p.MaxConcurrent
	}
	if p.Provider == ProviderOpenAI && strings.TrimSpace(p.BaseURL) != "" {
		return SelfHostedMaxConcurrent
	}
	return 0
}

// profileHost — SAF: profilin çağrı host'u (kapı anahtarı).
func profileHost(p ModelProfile) string {
	if b := strings.TrimSpace(p.BaseURL); b != "" {
		u, err := url.Parse(b)
		if err != nil {
			return ""
		}
		return u.Host
	}
	switch p.Provider {
	case ProviderOpenAI:
		return "api.openai.com"
	case ProviderGitHub:
		return "api.githubcopilot.com"
	case ProviderAnthropic, "":
		return "api.anthropic.com"
	}
	return ""
}

// mirrorDefaultLocked — düz alanlar = varsayılan profil (bkz. dosya başlığı).
func (s *Service) mirrorDefaultLocked() {
	d := s.profiles[s.defaultID]
	if d == nil {
		return
	}
	s.provider, s.apiKey, s.model, s.baseURL, s.skipTLS = d.cfg.Provider, d.cfg.APIKey, d.cfg.Model, d.cfg.BaseURL, d.cfg.SkipTLS
	s.cli, s.cliSkipTLS = d.cli, d.cliSkipTLS
}

// profilesLocked — kayıt sırasıyla kopya (anahtarlar dahil; API katmanı soyar).
func (s *Service) profilesLocked() []ModelProfile {
	out := make([]ModelProfile, 0, len(s.profileOrder))
	for _, id := range s.profileOrder {
		if rt := s.profiles[id]; rt != nil {
			out = append(out, rt.cfg)
		}
	}
	return out
}

func (s *Service) resolveProfileLocked(ctx context.Context) *profileRuntime {
	if id := profileFromContext(ctx); id != "" {
		if rt := s.profiles[id]; rt != nil {
			return rt
		}
	}
	surface := MetaFromContext(ctx).Surface
	if id := s.surfaceProfiles[surface]; id != "" {
		if rt := s.profiles[id]; rt != nil {
			return rt
		}
	}
	// v0.10.819 — yüzey haritada yoksa GRUBUNUN kayıtlı bir kardeşi: kayıtlı
	// harita yeni yüzeyi (chat-offtopic) bilmez; grup kaydedildiğinde genişler
	// ama eski kayıtlarda kardeş yüzeyin profili geçerli sayılır (inceleme).
	if id := s.groupSiblingProfileLocked(surface); id != "" {
		if rt := s.profiles[id]; rt != nil {
			return rt
		}
	}
	if rt := s.profiles[s.defaultID]; rt != nil {
		return rt
	}
	// Profil kümesi boş (yalnız eski düz alanlar) → geçici aynadan.
	return &profileRuntime{cfg: ModelProfile{ID: DefaultProfileID, Provider: s.provider, APIKey: s.apiKey, Model: s.model, BaseURL: s.baseURL, SkipTLS: s.skipTLS}, cli: s.cli, cliSkipTLS: s.cliSkipTLS}
}

// groupSiblingProfileLocked — SAF (kilit altında): yüzeyin grubundaki ilk
// kayıtlı kardeşin profil kimliği; grup yoksa ya da hiçbir kardeş kayıtlı
// değilse "".
func (s *Service) groupSiblingProfileLocked(surface string) string {
	for _, members := range surfaceGroups {
		in := false
		for _, m := range members {
			if m == surface {
				in = true
				break
			}
		}
		if !in {
			continue
		}
		for _, m := range members {
			if id := s.surfaceProfiles[m]; id != "" {
				return id
			}
		}
	}
	return ""
}

// clientForLocked — varsayılan profil için AYNA (s.cli) yetkilidir: eski
// yol ve testler s.cli'yi doğrudan değiştirir (captureRT); öteki profiller
// kendi istemcisini kullanır.
func (s *Service) clientForLocked(rt *profileRuntime) *http.Client {
	if rt.cfg.ID == s.defaultID && s.cli != nil {
		return s.cli
	}
	if rt.cli == nil {
		return s.cli
	}
	return rt.cli
}

// profileIdentity — çağrının gideceği profilin (provider, model, baseURL) üçlüsü.
// profileID — v0.10.409: ai_calls.profile_id (çözülen profilin kimliği).
func (s *Service) profileID(ctx context.Context) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if rt := s.resolveProfileLocked(ctx); rt != nil {
		return rt.cfg.ID
	}
	return ""
}

// ProfileIDFor — v0.10.1461: çağrının ÇÖZÜLEN profil kimliği (kod turu step
// etiketi ve audit satırı; RouteSensitive sonrası yerel profil).
func (s *Service) ProfileIDFor(ctx context.Context) string {
	if s == nil {
		return ""
	}
	return s.profileID(ctx)
}

func (s *Service) profileIdentity(ctx context.Context) (provider, model, baseURL string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rt := s.resolveProfileLocked(ctx)
	return rt.cfg.Provider, rt.cfg.Model, rt.cfg.BaseURL
}

// ── dışa açık okuma ────────────────────────────────────────────────────

// Profiles — kayıt sırasıyla profiller (anahtarlar DAHİL — çağıran soyar).
func (s *Service) Profiles() []ModelProfile {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.profilesLocked()
}

func (s *Service) DefaultProfileID() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.defaultID
}

// SurfaceProfiles — yüzey → profil kimliği (kopya).
func (s *Service) SurfaceProfiles() map[string]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]string, len(s.surfaceProfiles))
	for k, v := range s.surfaceProfiles {
		out[k] = v
	}
	return out
}

// SurfaceProfileID — v0.10.940 (evalset paneli): `surface` etiketli bir
// çağrının ÇÖZÜLECEĞİ profil kimliği — resolveProfileLocked'un WithProfile'sız
// hâli (yüzey haritası > grup kardeşi > varsayılan). Neden gerekli: panel
// çağrıyı "evalset-<Yüzey>" etiketiyle kaydeder (üretim satırı sanılmasın);
// o etiket haritada olmadığı için varsayılana düşer ve chat-intent'i küçük
// modele bağlayan kurulumda IntentClassify vakası YANLIŞ modeli ölçerdi.
// Koşucu bunun yerine üretim etiketinin profilini sorar, WithProfile ile
// sabitler. Grup/harita mantığı KOPYALANMAZ — tek çözücü, tek doğru.
// Profil kümesi boşsa (eski düz alanlar) geçici aynanın kimliği döner.
func (s *Service) SurfaceProfileID(surface string) string {
	if s == nil {
		return ""
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.resolveProfileLocked(WithMeta(context.Background(), CallMeta{Surface: surface})).cfg.ID
}

// ProfileView — v0.10.940: ANAHTARSIZ profil görünümü (evalset kataloğu).
// Anahtar da hasKey de BİLİNÇLİ yok: katalog "hangi uç, hangi model"
// sorusunu cevaplar; Profiles()/ProfilesSnapshot anahtar taşır ve çağıranın
// soymasına güvenmek bir sonraki alanda sızıntıdır. Model boşsa sağlayıcının
// varsayılanı (ModelFor ile aynı kural — ekranda "" değil gerçekten giden ad).
// Bilinmeyen kimlik ok=false; küme boşken DefaultProfileID geçici aynayı anlatır.
func (s *Service) ProfileView(id string) (label, provider, model, baseURL string, ok bool) {
	if s == nil {
		return "", "", "", "", false
	}
	s.mu.RLock()
	var cfg ModelProfile
	if rt := s.profiles[id]; rt != nil {
		cfg, ok = rt.cfg, true
	} else if len(s.profiles) == 0 && id == DefaultProfileID {
		cfg, ok = ModelProfile{ID: DefaultProfileID, Provider: s.provider, Model: s.model, BaseURL: s.baseURL}, true
	}
	s.mu.RUnlock()
	if !ok {
		return "", "", "", "", false
	}
	model = cfg.Model
	if model == "" {
		model = s.DefaultModels()[cfg.Provider]
	}
	return cfg.Label, cfg.Provider, model, cfg.BaseURL, true
}

// ProfileTimeout — profilin etkin istemci zaman aşımı ("" = varsayılan).
func (s *Service) ProfileTimeout(id string) time.Duration {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rt := s.profiles[id]
	if rt == nil {
		rt = s.profiles[s.defaultID]
	}
	if rt == nil {
		return s.clientTimeoutLocked()
	}
	return rt.effectiveTimeout(s.clientTimeoutLocked())
}

// CheckProfileAccess — v0.10.1138: sohbetteki AÇIK profil seçiminin kapısı.
// Bilinmeyen kimlik ErrProfileNotFound, rolü kapalı profil ErrProfileForbidden.
// Nil servis (AI hiç yapılandırılmamış) bilinmeyen sayılır.
func (s *Service) CheckProfileAccess(id, role string) error {
	if s == nil {
		return ErrProfileNotFound
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	rt := s.profiles[id]
	if rt == nil {
		return ErrProfileNotFound
	}
	if !ProfileRoleAllowed(rt.cfg, role) {
		return ErrProfileForbidden
	}
	return nil
}

// DeepProfile — v0.10.1150: "Derin düşün" için işaretli profil (sıradaki
// ilk işaretli; normalde tek). Yoksa ok=false.
func (s *Service) DeepProfile() (ModelProfile, bool) {
	if s == nil {
		return ModelProfile{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.profilesLocked() {
		if p.Deep {
			return p, true
		}
	}
	return ModelProfile{}, false
}

// ProfilesSnapshot — tek RLock altında tutarlı üçlü (API yükü; #15).
func (s *Service) ProfilesSnapshot() (profiles []ModelProfile, defaultID string, surface map[string]string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	surface = make(map[string]string, len(s.surfaceProfiles))
	for k, v := range s.surfaceProfiles {
		surface[k] = v
	}
	return s.profilesLocked(), s.defaultID, surface
}

// ModelFor — çağrının ÇÖZÜLEN profilindeki model (WithProfile > yüzey
// haritası > grup kardeşi > varsayılan); alan boşsa sağlayıcının varsayılanı.
// Profil kimlik taşımıyorsa ya da AI kapalıysa "". ActiveModel'in
// profil-farkında hâli: "sen hangi modelsin" cevabı sohbetin GERÇEKTEN
// kullandığı modeli söylesin (ActiveModel varsayılan profili okur).
func (s *Service) ModelFor(ctx context.Context) string {
	if !s.activeFor(ctx, true) {
		return ""
	}
	p, m, _ := s.profileIdentity(ctx)
	if m == "" {
		m = s.DefaultModels()[p]
	}
	return m
}

// MaxTokensFor — v0.10.1136: çağrının ÇÖZÜLEN profilinde yürürlükteki
// completion bütçesi (callSnapshot'ın AYNI kuralı: profil > küresel >
// modelin varsayılanı > defaultMaxTokens). Wiki bağlam bütçesi pencereden bunu düşer.
func (s *Service) MaxTokensFor(ctx context.Context) int {
	if s == nil {
		return defaultMaxTokens
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	p := s.resolveProfileLocked(ctx).cfg
	window := cachedContextWindow(p)           // v0.10.2375 — callSnapshot ile aynı çözüm (model_tuning.go)
	thinking, _ := s.effectiveThinking(ctx, p) // v0.10.2458 — yüzey başına düşünme (callSnapshot ile aynı)
	maxTok := resolveMaxTokens(p.MaxTokens, s.maxTokens, capsForProfile(p), thinking, window)
	return deepMaxTokensFor(ctx, maxTok, p.Model, window) // v0.10.1150 — Derin kapalıyken aynen
}

// ToolsetFor — v0.10.1302: çağrının ÇÖZÜLEN profilinde (WithProfile —
// sohbet model seçicisi ve Derin profili — > yüzey haritası > grup kardeşi >
// varsayılan) yürürlükteki CoSRE araç seti: açık ayar, boşsa model adından
// otomatik kural (modelcaps.DefaultToolset). nil servis → "full" (bugünkü
// katalog). MaxTokensFor'un kardeşi.
func (s *Service) ToolsetFor(ctx context.Context) string {
	if s == nil {
		return modelcaps.ToolsetFull
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	p := s.resolveProfileLocked(ctx).cfg
	return modelcaps.ResolveToolset(p.Toolset, p.Model)
}

// DefaultMaxTokens — küresel varsayılan completion bütçesi (AI yokken de).
func DefaultMaxTokens() int { return defaultMaxTokens }

// activeFor — çağrının ÇÖZÜLEN profili kimlik taşıyor mu (anahtar ya da
// openai + base URL); ana anahtar ayrı. Active()'in profil-farkında hâli:
// varsayılan anahtarsızken bile anahtarlı profil çalışır (#1).
func (s *Service) activeFor(ctx context.Context, requireEnabled bool) bool {
	if s == nil {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if requireEnabled && !s.enabled {
		return false
	}
	p := s.resolveProfileLocked(ctx).cfg
	return p.APIKey != "" || (p.Provider == ProviderOpenAI && p.BaseURL != "")
}

// SetProfiles — kümeyi değiştirir (yükleme/göç). Kalıcılık için Save* kullan.
func (s *Service) SetProfiles(profiles []ModelProfile, defaultID string, surface map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.setProfilesLocked(profiles, defaultID, surface)
}

// ── kalıcı düzenlemeler (blob + bellek) ────────────────────────────────

// UpsertProfile — ekler/günceller; boş APIKey mevcut anahtarı KORUR (UI boş
// kutuyu "değişmedi" diye gönderir — Secrets in Settings kuralı). İlk profil
// otomatik varsayılan olur.
func (s *Service) UpsertProfile(ctx context.Context, store SettingsStore, p ModelProfile) error {
	if err := ValidateProfile(p); err != nil {
		return err
	}
	s.saveMu.Lock() // oku-değiştir-yaz tek sırada (#8)
	defer s.saveMu.Unlock()
	s.mu.Lock()
	list := s.profilesLocked()
	found := false
	for i := range list {
		if list[i].ID == p.ID {
			if p.APIKey == "" {
				p.APIKey = list[i].APIKey
			}
			list[i] = p
			found = true
		}
	}
	if !found {
		if len(list) >= MaxProfiles {
			s.mu.Unlock()
			return fmt.Errorf("en fazla %d profil", MaxProfiles)
		}
		list = append(list, p)
	}
	if p.Deep {
		// v0.10.1150 — derin profil tektir: yeni işaret eskisini düşürür.
		for i := range list {
			if list[i].ID != p.ID {
				list[i].Deep = false
			}
		}
	}
	def := s.defaultID
	if def == "" {
		def = p.ID
	}
	surface := s.surfaceProfiles
	s.mu.Unlock()
	return s.saveProfiles(ctx, store, list, def, surface)
}

// DeleteProfile — varsayılan silinemez (önce başka profili varsayılan yap).
func (s *Service) DeleteProfile(ctx context.Context, store SettingsStore, id string) error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	s.mu.Lock()
	if s.profiles[id] == nil {
		s.mu.Unlock()
		return fmt.Errorf("%w: %s", ErrProfileNotFound, id)
	}
	if id == s.defaultID {
		s.mu.Unlock()
		return errors.New("varsayılan profil silinemez — önce başka bir profili varsayılan yap")
	}
	list := make([]ModelProfile, 0, len(s.profiles))
	for _, p := range s.profilesLocked() {
		if p.ID != id {
			list = append(list, p)
		}
	}
	surface := map[string]string{}
	for k, v := range s.surfaceProfiles {
		if v != id {
			surface[k] = v
		}
	}
	def := s.defaultID
	s.mu.Unlock()
	return s.saveProfiles(ctx, store, list, def, surface)
}

func (s *Service) SetDefaultProfile(ctx context.Context, store SettingsStore, id string) error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	s.mu.Lock()
	if s.profiles[id] == nil {
		s.mu.Unlock()
		return fmt.Errorf("%w: %s", ErrProfileNotFound, id)
	}
	list, surface := s.profilesLocked(), s.surfaceProfiles
	s.mu.Unlock()
	return s.saveProfiles(ctx, store, list, id, surface)
}

// SetSurfaceProfiles — yüzey → profil haritasını değiştirir ("" = sil).
func (s *Service) SetSurfaceProfiles(ctx context.Context, store SettingsStore, surface map[string]string) error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	s.mu.Lock()
	for k, v := range surface {
		if v != "" && s.profiles[v] == nil {
			s.mu.Unlock()
			return fmt.Errorf("%w: %s (%s)", ErrProfileNotFound, v, k)
		}
	}
	list, def := s.profilesLocked(), s.defaultID
	s.mu.Unlock()
	clean := map[string]string{}
	for k, v := range surface {
		if v != "" {
			clean[k] = v
		}
	}
	return s.saveProfiles(ctx, store, list, def, clean)
}

// saveProfiles — blobu (profiller + varsayılanın düz aynası + küresel vidalar)
// yazar, sonra belleği günceller. Sıra: önce disk (çok-pod refresh aynı
// şekli okur), sonra bellek.
func (s *Service) saveProfiles(ctx context.Context, store SettingsStore, list []ModelProfile, defaultID string, surface map[string]string) error {
	if len(list) == 0 {
		return errors.New("en az bir profil gerekli")
	}
	if _, ok := indexProfile(list, defaultID); !ok {
		defaultID = list[0].ID
	}
	d, _ := indexProfile(list, defaultID)
	s.mu.RLock()
	p := persisted{
		Provider: d.Provider, APIKey: d.APIKey, Model: d.Model, BaseURL: d.BaseURL, SkipTLS: d.SkipTLS,
		Enabled:   boolPtr(s.enabled),
		MaxTokens: s.maxTokens, Temperature: s.temperature, TimeoutS: s.timeoutS,
		AutoExplain: s.autoExplain, IntentClassify: s.intentClassify,
		Profiles: list, DefaultProfile: defaultID, SurfaceProfiles: surface,
	}
	s.mu.RUnlock()
	if store != nil {
		raw, err := marshalPersisted(p)
		if err != nil {
			return err
		}
		if err := store.PutSetting(ctx, settingsKey, raw); err != nil {
			return err
		}
	}
	s.SetProfiles(list, defaultID, surface)
	return nil
}

func indexProfile(list []ModelProfile, id string) (ModelProfile, bool) {
	for _, p := range list {
		if p.ID == id {
			return p, true
		}
	}
	return ModelProfile{}, false
}

func boolPtr(b bool) *bool { return &b }

// ProfileIDs — sıralı kimlikler (hata mesajları / testler).
func (s *Service) ProfileIDs() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := append([]string(nil), s.profileOrder...)
	sort.Strings(ids)
	return ids
}

// Surface grupları — UI iki seçici gösterir, harita ham yüzeylerle saklanır.
const (
	SurfaceGroupIntent     = "intent"
	SurfaceGroupBackground = "background"
	// SurfaceGroupResearch — v0.10.2365 (S6, karar 21): sohbet döngüsünün
	// araçlı araştırma turları; anlatım "chat"te kalır. Eşlenmemişse tek profil.
	SurfaceGroupResearch = "research"
	SurfaceChatResearch  = "chat-research"
)

var surfaceGroups = map[string][]string{
	SurfaceGroupIntent: {"chat-intent", "chat-intent-none", "chat-offtopic"}, // none/off_topic satırı da aynı profille yazılır (#6, v0.10.819)
	// v0.10.1287 — AI SRE araştırma anlatımı da arka plan çağrısı: Ayarlar'daki
	// "arka plan" profili onu da taşır (kayıtlı eski haritada kardeş geri düşüşü).
	SurfaceGroupBackground: {"problem-auto-explain", "exception-auto-explain", "sre-investigation", "sre-replay-judge"}, // sre-replay-judge: CoSRE replay notlaması hakemi
	SurfaceGroupResearch:   {SurfaceChatResearch},
}

// MappedSurfaceProfile — v0.10.2365 (S6): yüzeyin haritada AÇIKÇA eşlendiği
// ve hâlâ kayıtlı profil; eşleme yoksa "" (varsayılana / kardeşe düşmez —
// SurfaceProfileID'nin aksine). Profil ayrımı yalnız açık eşlemeyle açılır.
func (s *Service) MappedSurfaceProfile(surface string) string {
	if s == nil {
		return ""
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if id := s.surfaceProfiles[surface]; id != "" && s.profiles[id] != nil {
		return id
	}
	return ""
}

// ProbeProfile — bağlantı yoklaması: ana anahtar KAPALIYKEN ve varsayılan
// anahtarsızken de çalışır (onboarding sırası: ekle → dene → varsayılan yap,
// #1); ai_calls satırı ctx'teki CallMeta yüzeyiyle yazılır (#2).
func (s *Service) ProbeProfile(ctx context.Context, id, systemPrompt, userPrompt string) (string, error) {
	s.mu.RLock()
	_, ok := s.profiles[id]
	s.mu.RUnlock()
	if !ok {
		return "", fmt.Errorf("%w: %s", ErrProfileNotFound, id)
	}
	return s.explain(WithProfile(ctx, id), systemPrompt, userPrompt, false)
}

// SurfaceMapFromGroups — {intent: id, background: id} → ham yüzey haritası.
func SurfaceMapFromGroups(groups map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for g, id := range groups {
		surfaces, ok := surfaceGroups[g]
		if !ok {
			return nil, fmt.Errorf("bilinmeyen yüzey grubu: %s", g)
		}
		for _, sf := range surfaces {
			if strings.TrimSpace(id) != "" {
				out[sf] = id
			} else {
				out[sf] = ""
			}
		}
	}
	return out, nil
}

// GroupsFromSurfaceMap — ham harita → {intent, background} (grubun ilk yüzeyi temsil eder).
func GroupsFromSurfaceMap(m map[string]string) map[string]string {
	out := map[string]string{}
	for g, surfaces := range surfaceGroups {
		out[g] = m[surfaces[0]]
	}
	return out
}
