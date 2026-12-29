// Package winevents — önemli Windows olaylarının anlamı. Ajan bu olayları
// seçip gönderir (hostagent/internal/collectorcfg/events.go), Coremetry
// server_logs'ta olduğu gibi saklar; yorum yalnız burada yapılır. SAF: okuma
// internal/chstore'da, uç internal/api/windows_events.go'da, Problem
// internal/evaluator/iis_pool.go'da.
package winevents

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Kind — olayın türü (API sözleşmesi).
type Kind string

const (
	PoolStopped      Kind = "pool_stopped"      // havuz devre dışı: site cevap vermez
	PoolCrash        Kind = "pool_crash"        // çalışan süreç beklenmedik biçimde bitti
	PoolUnresponsive Kind = "pool_unresponsive" // süreç yanıt vermedi ya da zamanında açılmadı
	PoolRecycle      Kind = "pool_recycle"      // planlı ya da istenmiş yenileme; Reason nedeni
	AppCrash         Kind = "app_crash"
	DotnetException  Kind = "dotnet_exception"
	ServiceCrash     Kind = "service_crash"
	UncleanRestart   Kind = "unclean_restart"
)

const (
	ProviderWAS    = "Microsoft-Windows-WAS"
	providerApp    = "Application Error"
	providerDotnet = ".NET Runtime"
	providerSCM    = "Service Control Manager"
	providerPower  = "Microsoft-Windows-Kernel-Power"
	providerLog    = "EventLog"

	iisWorker = "w3wp.exe" // bütün IIS havuzlarının çalışan süreci
)

type meaning struct {
	kind   Kind
	reason string
	// WAS olaylarında havuz adının ve süreç kimliğinin sırası (0 = yok).
	pool, pid int
}

var catalog = map[string]map[int]meaning{
	ProviderWAS: {
		5002: {PoolStopped, "repeated_failures", 1, 0},
		5057: {PoolStopped, "identity", 1, 0},
		5059: {PoolStopped, "start_failure", 1, 0},
		5009: {PoolCrash, "", 1, 2},
		5010: {PoolUnresponsive, "ping", 1, 2},
		5011: {PoolCrash, "", 1, 2},
		5012: {PoolUnresponsive, "startup_timeout", 1, 2},
		5074: {PoolRecycle, "age", 2, 1},
		5075: {PoolRecycle, "requests", 2, 1},
		5076: {PoolRecycle, "schedule", 2, 1},
		5077: {PoolRecycle, "virtual_memory", 2, 1},
		5078: {PoolRecycle, "unhealthy", 2, 1},
		5079: {PoolRecycle, "manual", 1, 0},
		5080: {PoolRecycle, "config_change", 1, 0},
		5117: {PoolRecycle, "private_memory", 2, 1},
	},
	providerApp:    {1000: {kind: AppCrash}},
	providerDotnet: {1026: {kind: DotnetException}},
	providerSCM:    {7031: {kind: ServiceCrash}, 7034: {kind: ServiceCrash}},
	providerPower:  {41: {kind: UncleanRestart}},
	providerLog:    {6008: {kind: UncleanRestart}},
}

// Selection — okunacak olaylar: sağlayıcılar ve kimlikler, sıralı. kinds boş =
// hepsi.
func Selection(kinds ...Kind) (providers []string, ids []int) {
	for p, m := range catalog {
		for id, x := range m {
			if len(kinds) > 0 && !slices.Contains(kinds, x.kind) {
				continue
			}
			ids = append(ids, id)
			if !slices.Contains(providers, p) {
				providers = append(providers, p)
			}
		}
	}
	slices.Sort(providers)
	slices.Sort(ids)
	return providers, ids
}

// Event — bir Windows olayı. Pool yalnız kanıtlıysa doludur (Link).
type Event struct {
	Time     time.Time
	Host     string
	Server   string // sunucunun kendi servis adı (kaydın service.name'i)
	Kind     Kind
	Reason   string
	Provider string
	ID       int

	Pool string
	PID  int
	// App — çöken program, Service — kapanan Windows servisi.
	App, Module, Service         string
	ExceptionType, ExceptionCode string

	Text string // Windows'un yazdığı metin
}

var (
	reExceptionType = regexp.MustCompile(`(?i)exception info:\s*([\w+` + "`" + `]+(?:\.[\w+` + "`" + `]+)+)`)
	reExceptionCode = regexp.MustCompile(`(?i)exception code:?\s*(?:0x)?([0-9a-f]{8})\b`)
	reApplication   = regexp.MustCompile(`(?im)^\s*application:\s*(\S.*?)\s*$`)
	rePool          = regexp.MustCompile(`(?i)application pool '([^']+)'`)
	rePID           = regexp.MustCompile(`(?i)process id (?:of|was) '(\d+)'`)
)

// Parse — kaydın gövdesi. ok=false: gövde olay değil ya da seçili olaylardan
// biri değil (`logs: on` günlüğün tamamını gönderir).
func Parse(body string) (e Event, ok bool) {
	dec := json.NewDecoder(strings.NewReader(body))
	dec.UseNumber()
	var raw any
	if dec.Decode(&raw) != nil {
		return e, false
	}
	b, _ := unwrap(raw).(map[string]any)
	e.Provider, e.ID = str(b["provider"], "name"), num(str(b["event_id"], "id"), 10)
	m, ok := catalog[e.Provider][e.ID]
	if !ok {
		return e, false
	}
	e.Kind, e.Reason = m.kind, m.reason
	data, _ := b["event_data"].(map[string]any)
	arg := func(n int, names ...string) string {
		for _, name := range names {
			if v := scalar(data[name]); v != "" {
				return v
			}
		}
		if n == 0 {
			return ""
		}
		return scalar(data["param"+strconv.Itoa(n)])
	}
	if e.Text = strings.TrimSpace(scalar(b["message"])); e.Text == "" {
		e.Text = joined(data)
	}
	switch e.Provider {
	case ProviderWAS:
		e.Pool = orElse(arg(m.pool, "AppPoolID"), group(rePool, e.Text))
		if m.pid > 0 {
			e.PID = num(orElse(arg(m.pid, "ProcessID"), group(rePID, e.Text)), 10)
		}
	case providerApp:
		e.App, e.Module = arg(1, "AppName"), arg(4, "ModuleName")
		e.ExceptionCode = strings.TrimPrefix(strings.ToLower(arg(7, "ExceptionCode")), "0x")
		e.PID = num(arg(9, "ProcessId"), 16) // Windows bu alanı onaltılık yazar
	case providerDotnet:
		e.App, e.ExceptionType, e.ExceptionCode = group(reApplication, e.Text), group(reExceptionType, e.Text), group(reExceptionCode, e.Text)
		e.PID = num(str(b["execution"], "process_id"), 10) // çoğu sürümde 0
	case providerSCM:
		e.Service = arg(1)
	}
	return e, true
}

// linkWindow — süreç kimlikleri yeniden kullanılır: çökme ile WAS'ın onu fark
// etmesi arasında saniyeler olur.
const linkWindow = 2 * time.Minute

// Link — 1000 ve 1026 yalnız "w3wp.exe" der. Havuz iki kanıttan biriyle
// yazılır: aynı sunucuda, yakın zamanda, aynı süreç kimliğini tek bir havuza
// bağlayan WAS olayı; ya da metinde havuz adı (InText). known: ada göre
// aranacak ek havuzlar. Kanıt yoksa ya da çelişiyorsa Pool boş kalır.
func Link(evs []Event, known ...string) {
	for i := range evs {
		e := &evs[i]
		if e.Pool != "" || !strings.EqualFold(e.App, iisWorker) {
			continue
		}
		found, clash := "", false
		say := func(pool string) {
			clash = clash || found != "" && !strings.EqualFold(found, pool)
			found = pool
		}
		for _, w := range evs {
			if w.Provider != ProviderWAS || w.Pool == "" || w.Host != e.Host {
				continue
			}
			if e.PID > 0 && w.PID == e.PID && w.Time.Sub(e.Time).Abs() <= linkWindow || InText(e.Text, w.Pool) {
				say(w.Pool)
			}
		}
		for _, p := range known {
			if found == "" && InText(e.Text, p) {
				say(p)
			}
		}
		if !clash {
			e.Pool = found
		}
	}
}

// InText — metin havuzu ADIYLA mı anıyor: `IIS APPPOOL\ad`, `-ap "ad"` ya da
// `application pool 'ad'`. Çıplak geçiş sayılmaz: "orders" bir tablo ya da ad
// alanı da olabilir.
func InText(text, pool string) bool {
	if pool == "" {
		return false
	}
	text, pool = strings.ToLower(text), strings.ToLower(pool)
	for _, before := range []string{`apppool\`, `-ap "`, `application pool '`, `application pool "`} {
		for rest := text; ; {
			_, after, ok := strings.Cut(rest, before+pool)
			if !ok {
				break
			}
			if after == "" || strings.ContainsRune("'\"\r\n\t ;,)", rune(after[0])) {
				return true
			}
			rest = after
		}
	}
	return false
}

var ascii = map[rune]rune{'ç': 'c', 'ğ': 'g', 'ı': 'i', 'ö': 'o', 'ş': 's', 'ü': 'u', 'â': 'a', 'î': 'i', 'û': 'u'}

// ServiceName — ajanın havuz adından servis adı yapma kuralı
// (hostagent/internal/tracing/names.go plain; arayüzde hostStackView.ts
// iisServiceName).
func ServiceName(pool string) string {
	var b strings.Builder
	dash := false
	for _, r := range pool {
		for _, r := range strings.ToLower(string(r)) {
			if a, ok := ascii[r]; ok {
				r = a
			}
			switch {
			case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '_':
				b.WriteRune(r)
				dash = false
			case r == '\u0307': // İ → i + birleşen nokta
			case !dash:
				b.WriteByte('-')
				dash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

// Serves — havuz bu serviste mi (arayüzdeki iisServiceOf ile aynı kural).
func Serves(pool, service string) bool {
	if pool == "" || service == "" {
		return false
	}
	return pool == service || ServiceName(pool) == strings.ToLower(service)
}

// unwrap — OTLP'nin iç içe değeri düz map'e. ConvertLogs harita gövdesini
// protobuf'un Go yapısı olarak yazar: {"values":[{"key":…,"value":{"Value":
// {"StringValue":…}}}]}. Düz JSON olduğu gibi geçer.
func unwrap(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	if in, ok := m["Value"].(map[string]any); ok && len(m) == 1 {
		for k, x := range in {
			if k == "KvlistValue" || k == "ArrayValue" {
				return unwrap(x)
			}
			return x
		}
	}
	if vals, ok := m["values"].([]any); ok && len(m) == 1 {
		out, list := map[string]any{}, make([]any, 0, len(vals))
		for _, x := range vals {
			kv, _ := x.(map[string]any)
			if k, ok := kv["key"].(string); ok {
				out[k] = unwrap(kv["value"])
			} else {
				list = append(list, unwrap(x))
			}
		}
		if len(list) > 0 {
			return list
		}
		return out
	}
	out := make(map[string]any, len(m))
	for k, x := range m {
		out[k] = unwrap(x)
	}
	return out
}

func scalar(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case json.Number:
		return x.String()
	}
	return ""
}

func str(v any, key string) string {
	m, _ := v.(map[string]any)
	return scalar(m[key])
}

func num(s string, base int) int {
	if base == 16 {
		s = strings.TrimPrefix(strings.ToLower(s), "0x")
	}
	n, err := strconv.ParseInt(s, base, 32) // sığmayan sayı kimlik değildir
	if err != nil || n < 0 {
		return 0
	}
	return int(n)
}

func orElse(v, d string) string {
	if v == "" {
		return d
	}
	return v
}

func group(re *regexp.Regexp, s string) string {
	if m := re.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	return ""
}

func joined(data map[string]any) string {
	keys := make([]string, 0, len(data))
	for k, v := range data {
		if scalar(v) != "" {
			keys = append(keys, k)
		}
	}
	slices.SortFunc(keys, func(a, b string) int {
		if len(a) != len(b) { // param2, param10'dan önce
			return len(a) - len(b)
		}
		return strings.Compare(a, b)
	})
	for i, k := range keys {
		keys[i] = scalar(data[k])
	}
	return strings.Join(keys, " · ")
}
