package winevents

import (
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	logscollpb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	logspb "go.opentelemetry.io/proto/otlp/logs/v1"

	"github.com/cilcenk/coremetry/internal/otlp"
)

func anyVal(v any) *commonpb.AnyValue {
	switch x := v.(type) {
	case int:
		return &commonpb.AnyValue{Value: &commonpb.AnyValue_IntValue{IntValue: int64(x)}}
	case string:
		return &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: x}}
	case map[string]any:
		kv := &commonpb.KeyValueList{}
		for k, e := range x {
			kv.Values = append(kv.Values, &commonpb.KeyValue{Key: k, Value: anyVal(e)})
		}
		return &commonpb.AnyValue{Value: &commonpb.AnyValue_KvlistValue{KvlistValue: kv}}
	}
	panic("tür")
}

// stored — alıcının ürettiği gövdenin server_logs'ta duran hâli.
func stored(provider string, id int, message string, data map[string]any) string {
	return otlp.ConvertLogs(&logscollpb.ExportLogsServiceRequest{ResourceLogs: []*logspb.ResourceLogs{{ScopeLogs: []*logspb.ScopeLogs{{LogRecords: []*logspb.LogRecord{{
		Body: anyVal(map[string]any{
			"event_id": map[string]any{"qualifiers": 0, "id": id}, "provider": map[string]any{"name": provider, "guid": "", "event_source": ""},
			"record_id": 5002, "message": message, "event_data": data, "execution": map[string]any{"process_id": 0, "thread_id": 0},
		})}}}}}}})[0].Body
}

func TestParse(t *testing.T) {
	const net = "Application: w3wp.exe\r\nFramework Version: v4.0.30319\r\nDescription: The process was terminated due to an unhandled exception.\r\nException Info: System.InvalidOperationException\r\n   at Demo.Orders.Load()"
	for name, c := range map[string]struct {
		body string
		want Event
	}{
		"havuz durdu": {stored(ProviderWAS, 5002, "durdu", map[string]any{"param1": "Demo Web"}),
			Event{Kind: PoolStopped, Reason: "repeated_failures", Provider: ProviderWAS, ID: 5002, Pool: "Demo Web", Text: "durdu"}},
		"adlı alanlar": {stored(ProviderWAS, 5011, "çöktü", map[string]any{"AppPoolID": "Demo Web", "ProcessID": "6700", "ErrorCode": "8007006d"}),
			Event{Kind: PoolCrash, Provider: ProviderWAS, ID: 5011, Pool: "Demo Web", PID: 6700, Text: "çöktü"}},
		"yenilemede önce süreç": {stored(ProviderWAS, 5117, "m", map[string]any{"param1": "6700", "param2": "Demo Web"}),
			Event{Kind: PoolRecycle, Reason: "private_memory", Provider: ProviderWAS, ID: 5117, Pool: "Demo Web", PID: 6700, Text: "m"}},
		"yalnız metin": {stored(ProviderWAS, 5009, "A process serving application pool 'Demo Web' terminated unexpectedly. The process id was '42'. The process exit code was '0xff'.", nil),
			Event{Kind: PoolCrash, Provider: ProviderWAS, ID: 5009, Pool: "Demo Web", PID: 42, Text: "A process serving application pool 'Demo Web' terminated unexpectedly. The process id was '42'. The process exit code was '0xff'."}},
		"program çöktü": {stored(providerApp, 1000, "m", map[string]any{"param1": "w3wp.exe", "param4": "demo.dll", "param7": "c0000005", "param9": "1a2c"}),
			Event{Kind: AppCrash, Provider: providerApp, ID: 1000, App: "w3wp.exe", Module: "demo.dll", ExceptionCode: "c0000005", PID: 0x1a2c, Text: "m"}},
		"program çöktü, yeni Windows": {stored(providerApp, 1000, "m", map[string]any{"AppName": "w3wp.exe", "ModuleName": "demo.dll", "ExceptionCode": "0xC0000005", "ProcessId": "0x1A2C"}),
			Event{Kind: AppCrash, Provider: providerApp, ID: 1000, App: "w3wp.exe", Module: "demo.dll", ExceptionCode: "c0000005", PID: 0x1a2c, Text: "m"}},
		".NET": {stored(providerDotnet, 1026, net, map[string]any{"param1": net}),
			Event{Kind: DotnetException, Provider: providerDotnet, ID: 1026, App: "w3wp.exe", ExceptionType: "System.InvalidOperationException", Text: net}},
		"servis": {stored(providerSCM, 7034, "", map[string]any{"param2": "3", "param1": "Orders Service"}),
			Event{Kind: ServiceCrash, Provider: providerSCM, ID: 7034, Service: "Orders Service", Text: "Orders Service · 3"}},
		"düz JSON": {`{"provider":{"name":"EventLog"},"event_id":{"id":6008},"message":"kapandı"}`,
			Event{Kind: UncleanRestart, Provider: providerLog, ID: 6008, Text: "kapandı"}},
	} {
		got, ok := Parse(c.body)
		if !ok || got != c.want {
			t.Errorf("%s: %v\n got %+v\nwant %+v", name, ok, got, c.want)
		}
	}
	for _, body := range []string{"", "düz metin", "[1]", "{}", stored(providerSCM, 7036, "m", nil), stored("Başka", 1000, "m", nil)} {
		if e, ok := Parse(body); ok {
			t.Errorf("seçilmemiş olay okundu: %+v", e)
		}
	}
}

func TestLink(t *testing.T) {
	at := time.Unix(1_700_000_000, 0)
	was := func(host, pool string, pid int, after time.Duration) Event {
		return Event{Host: host, Provider: ProviderWAS, Kind: PoolCrash, Pool: pool, PID: pid, Time: at.Add(after)}
	}
	crash := func(app, text string) Event {
		return Event{Host: "web-01", Provider: providerApp, Kind: AppCrash, App: app, PID: 77, Text: text, Time: at}
	}
	for name, c := range map[string]struct {
		evs  []Event
		want string
	}{
		"aynı süreç":                 {[]Event{crash("w3wp.exe", ""), was("web-01", "Demo Web", 77, 3*time.Second)}, "Demo Web"},
		"başka sunucu":               {[]Event{crash("w3wp.exe", ""), was("web-02", "Demo Web", 77, time.Second)}, ""},
		"başka süreç":                {[]Event{crash("w3wp.exe", ""), was("web-01", "Demo Web", 78, time.Second)}, ""},
		"kimlik yeniden kullanılmış": {[]Event{crash("w3wp.exe", ""), was("web-01", "Demo Web", 77, time.Hour)}, ""},
		"iki havuz aynı kimlik":      {[]Event{crash("w3wp.exe", ""), was("web-01", "a", 77, time.Second), was("web-01", "b", 77, time.Minute)}, ""},
		"IIS süreci değil":           {[]Event{crash("demo.exe", ""), was("web-01", "Demo Web", 77, time.Second)}, ""},
		"metinde ad":                 {[]Event{crash("w3wp.exe", `Login failed for user 'IIS APPPOOL\Known'.`)}, "Known"},
		"metinde çıplak ad":          {[]Event{crash("w3wp.exe", "Invalid object name 'Known'. at Known.Load()")}, ""},
		"metinde uzun ad":            {[]Event{crash("w3wp.exe", `IIS APPPOOL\Known2`)}, ""},
	} {
		if Link(c.evs, "Known"); c.evs[0].Pool != c.want {
			t.Errorf("%s: %q, beklenen %q", name, c.evs[0].Pool, c.want)
		}
	}
	// Süreç kimliği yoksa (1026) "0 = 0" kanıt değildir.
	evs := []Event{{Host: "web-01", App: iisWorker, Time: at}, was("web-01", "Demo Web", 0, 0)}
	if Link(evs); evs[0].Pool != "" {
		t.Errorf("kimliksiz bağlandı: %+v", evs[0])
	}
}

func TestServes(t *testing.T) {
	for _, c := range []struct {
		pool, service string
		want          bool
	}{
		{"Demo Web", "demo-web", true}, {"demo-web", "demo-web", true}, {"SİPARİŞ (Çağrı)", "siparis-cagri", true}, {"Demo.Web_1", "demo.web_1", true},
		{"Demo", "demo-web", false}, {"", "demo-web", false}, {"***", "", false}, {"Orders", "Orders", true},
	} {
		if Serves(c.pool, c.service) != c.want {
			t.Errorf("%q ↔ %q: %v değil (%s)", c.pool, c.service, c.want, ServiceName(c.pool))
		}
	}
}

// Ajan ayrı modüldür: iki liste kaynaktan karşılaştırılır.
func TestAgentSendsTheSame(t *testing.T) {
	src, err := os.ReadFile("../../hostagent/internal/collectorcfg/events.go")
	if err != nil {
		t.Fatal(err)
	}
	agent := map[string][]int{}
	for _, m := range regexp.MustCompile(`(?m)^\t\{"\w+", "([^"]+)", \[\]\[2\]int\{(.+)\}\},$`).FindAllStringSubmatch(string(src), -1) {
		for _, r := range regexp.MustCompile(`\{(\d+), (\d+)\}`).FindAllStringSubmatch(m[2], -1) {
			from, _ := strconv.Atoi(r[1])
			to, _ := strconv.Atoi(r[2])
			for id := from; id <= to; id++ {
				agent[m[1]] = append(agent[m[1]], id)
			}
		}
	}
	providers, ids := Selection()
	if len(agent) != len(providers) || len(ids) != 21 {
		t.Fatalf("ajan %v, sunucu %v %v", agent, providers, ids)
	}
	for p, m := range catalog {
		var have []int
		for id := range m {
			have = append(have, id)
		}
		slices.Sort(have)
		if !slices.Equal(have, agent[p]) {
			t.Errorf("%s: ajan %v, sunucu %v", p, agent[p], have)
		}
	}
	if p, ids := Selection(PoolStopped); !slices.Equal(p, []string{ProviderWAS}) || !slices.Equal(ids, []int{5002, 5057, 5059}) {
		t.Errorf("tür seçimi: %v %v", p, ids)
	}
	if !strings.Contains(stored(ProviderWAS, 5002, "", nil), `"IntValue":5002}`) {
		t.Error("chstore'un ön süzgeci bu yazımı arar (server_events.go)")
	}
}

// Sığmayan süreç kimliği başka bir sürece dönüşmez.
func TestNum(t *testing.T) {
	for _, c := range []struct {
		s    string
		base int
		want int
	}{{"6700", 10, 6700}, {"0x1A2C", 16, 6700}, {"-1", 10, 0}, {"4294974000", 10, 0}, {"", 10, 0}} {
		if got := num(c.s, c.base); got != c.want {
			t.Errorf("num(%q, %d) = %d, beklenen %d", c.s, c.base, got, c.want)
		}
	}
}
