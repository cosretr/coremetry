package api

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/open-telemetry/opamp-go/protobufs"
)

// TestOpampAgentsKeyHashesAllInputs — her girdi anahtarı değiştirir
// (cross-poisoning, v0.5.187); clamp'lenen değerler aynı anahtara iner.
func TestOpampAgentsKeyHashesAllInputs(t *testing.T) {
	base := "/api/opamp/agents?env=prod&kind=collector&connected=1&q=node&health=healthy&offset=50&limit=50"
	key := func(u string) string { return opampAgentsKey(parseOpampListParams(httptest.NewRequest("GET", u, nil))) }
	k0 := key(base)
	for _, v := range []string{
		strings.Replace(base, "env=prod", "env=test", 1),
		strings.Replace(base, "kind=collector", "kind=windows-agent", 1),
		strings.Replace(base, "connected=1", "connected=0", 1),
		strings.Replace(base, "q=node", "q=nodf", 1),
		strings.Replace(base, "health=healthy", "health=offline", 1),
		strings.Replace(base, "offset=50", "offset=100", 1),
		strings.Replace(base, "limit=50", "limit=100", 1),
		base + "&forgotten=1",
		base + "&token=pkg_1",
	} {
		if key(v) == k0 {
			t.Errorf("anahtar değişmedi: %s", v)
		}
	}
	// Geçersiz değerler clamp'lenir: sınırsız ayrı cache girdisi basılmaz.
	if key("/api/opamp/agents?kind=x&health=y&connected=z&limit=99999") != key("/api/opamp/agents") {
		t.Error("geçersiz süzgeç değerleri varsayılana inmeli")
	}
	// Ayraç: "a"+"bc" ≠ "ab"+"c".
	if key("/api/opamp/agents?env=a&q=bc") == key("/api/opamp/agents?env=ab&q=c") {
		t.Error("serbest metinler ayraçsız birleşmiş")
	}
}

func TestPageOpampAgents(t *testing.T) {
	now := time.Now()
	rh := uint64(protobufs.AgentCapabilities_AgentCapabilities_ReportsHealth)
	rows := []chstore.OpampAgentRow{
		{InstanceUID: "u3", HostName: "host-c", Connected: true, Capabilities: rh, Health: 1, LastSeen: now},
		{InstanceUID: "u1", HostName: "host-a", Connected: true, Capabilities: rh, Health: 0, LastSeen: now},
		{InstanceUID: "u2", HostName: "host-b", Connected: false, LastSeen: now.Add(-time.Hour)},
		{InstanceUID: "u4", K8sPod: "pod-x", HostName: "node-1", Connected: true, LastSeen: now},
	}
	page, total, counts := pageOpampAgents(rows, opampListParams{Limit: 2}, now)
	if total != 4 || len(page) != 2 || page[0].Host != "host-a" || page[1].Host != "host-b" {
		t.Fatalf("sayfa: total=%d %+v", total, page)
	}
	if counts["healthy"] != 1 || counts["unhealthy"] != 1 || counts["offline"] != 1 || counts["unknown"] != 1 {
		t.Fatalf("sayımlar: %v", counts)
	}
	page, total, _ = pageOpampAgents(rows, opampListParams{Health: "offline", Limit: 50}, now)
	if total != 1 || page[0].UID != "u2" {
		t.Fatalf("sağlık süzgeci: %+v", page)
	}
	page, _, _ = pageOpampAgents(rows, opampListParams{Limit: 50}, now)
	if page[3].Host != "pod-x" {
		t.Fatalf("K8s satırında host = pod adı olmalı: %+v", page[3])
	}
	page, total, _ = pageOpampAgents(rows, opampListParams{Offset: 10, Limit: 50}, now)
	if total != 4 || page == nil || len(page) != 0 {
		t.Fatalf("taşan offset boş dizi dönmeli: %v %d", page, total)
	}
}

func TestValidateOpampTokenCreate(t *testing.T) {
	ok, err := validateOpampTokenCreate(opampTokenCreate{Name: " win-fleet ", ScopeEnv: " prod ", ScopeFleet: "iis-web", ExpiresDays: 90})
	if err != nil || ok.Name != "win-fleet" || ok.ScopeEnv != "prod" {
		t.Fatalf("geçerli gövde: %+v %v", ok, err)
	}
	for _, bad := range []opampTokenCreate{
		{Name: "", ScopeEnv: "prod"},
		{Name: "a", ScopeEnv: ""},
		{Name: "a", ScopeEnv: "prod", ScopeFleet: "Bad_Fleet"},
		{Name: "a", ScopeEnv: "prod", ExpiresDays: -1},
		{Name: "a", ScopeEnv: "prod", ExpiresDays: 4000},
	} {
		if _, err := validateOpampTokenCreate(bad); err == nil {
			t.Errorf("reddedilmeliydi: %+v", bad)
		}
	}
}

// TestOpampTokenViewHasNoSecret — liste görünümü hash taşımaz.
func TestOpampTokenViewHasNoSecret(t *testing.T) {
	v := toOpampTokenView(chstore.OpampTokenRecord{ID: "i", Name: "n", Prefix: "cma_abcd1234", TokenHash: "deadbeefhash", ScopeEnv: "prod"})
	b, _ := json.Marshal(v)
	if strings.Contains(string(b), "deadbeefhash") || strings.Contains(strings.ToLower(string(b)), "hash") {
		t.Fatalf("görünüm hash sızdırıyor: %s", b)
	}
}

func TestBuildOpampAgentDetailIssues(t *testing.T) {
	const uid = "01932b4c-5d6e-7f80-91a2-b3c4d5e6f708"
	desc := `{"identifying":{"service.name":"otelcol-contrib","service.version":"0.115.0","service.instance.id":"11111111-2222-4333-8444-555555555555"},` +
		`"non_identifying":{"os.type":"linux","host.arch":"amd64","host.name":"node-a","os.description":"Linux","deployment.environment.name":"prod","coremetry.agent.kind":"collector","host.id":"h-1"}}`
	row := chstore.OpampAgentRow{InstanceUID: uid, HostName: "node-a", DescriptionJSON: desc, Connected: true, LastSeen: time.Now(), Health: -1}
	evs := []chstore.OpampAgentEvent{{Time: time.Now(), Kind: "connected", DetailJSON: `{"transport":"ws"}`}, {Time: time.Now(), Kind: "health", DetailJSON: "bozuk"}}
	d := buildOpampAgentDetail(row, evs, time.Now())
	issues := d["issues"].([]opampIssueView)
	if len(issues) != 1 || issues[0].Code != "uid_mismatch" || issues[0].Blocking {
		t.Fatalf("issues: %+v", issues)
	}
	if d["agent"].(opampAgentItem).IssueCount != 1 {
		t.Fatal("issueCount")
	}
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatalf("bozuk detail_json yanıtı bozmamalı: %v", err)
	}
	if !strings.Contains(string(b), `"identifying"`) {
		t.Fatalf("öznitelikler yok: %s", b)
	}
}
