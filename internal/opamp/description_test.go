// OpAMP dilim 1a — AgentDescription → opamp_agents satırı eşlemesi
// (docs/agent/opamp-server-design.md §S2). Sözleşme:
//   - identifying: service.name, service.version, service.instance.id (= UID).
//   - non-identifying zorunlular: os.type, host.arch, host.name,
//     os.description, deployment.environment.name, coremetry.agent.kind.
//   - K8s ajanında k8s.* beşlisi, K8s dışında host.id zorunlu.
//   - coremetry.fleet isteğe bağlı, [a-z0-9-]{1,63}.
//   - coremetry.package.<ad>.version → paket haritası.
//   - Bilinmeyen öznitelikler description_json'da OLDUĞU GİBİ kalır.
//
// Engelleyici (bağlantı reddedilir) yalnız iki durum: UID uyuşmazlığı ve
// ortam yokluğu (token kapsamı K4 onsuz denetlenemez). Diğer eksikler satırı
// yazdırır ama Issue olarak UI'ya taşınır.
package opamp

import (
	"encoding/json"
	"reflect"
	"sort"
	"testing"
)

const testUID = "01932b4c-5d6e-7f80-91a2-b3c4d5e6f708"

func windowsDesc() Description {
	return Description{
		Identifying: map[string]string{
			"service.name":        "coremetry-windows-agent",
			"service.version":     "1.2.3",
			"service.instance.id": testUID,
		},
		NonIdentifying: map[string]string{
			"os.type":                     "windows",
			"host.arch":                   "amd64",
			"host.name":                   "win-app-01",
			"os.description":              "Windows Server 2022",
			"deployment.environment.name": "prep",
			"coremetry.agent.kind":        "windows-agent",
			"coremetry.fleet":             "iis-web",
			"host.id":                     "6f1d1c2e-0000-4000-8000-000000000001",
			"coremetry.package.dotnet-autoinstrumentation.version": "1.9.0",
			"coremetry.package.otelcol.version":                    "0.115.0",
			"custom.team":                                          "payments",
		},
	}
}

func k8sDesc() Description {
	return Description{
		Identifying: map[string]string{
			"service.name":        "otelcol-contrib",
			"service.version":     "0.115.0",
			"service.instance.id": testUID,
		},
		NonIdentifying: map[string]string{
			"os.type":                     "linux",
			"host.arch":                   "amd64",
			"host.name":                   "collector-abc12",
			"os.description":              "Linux 5.14",
			"deployment.environment.name": "prod",
			"coremetry.agent.kind":        "collector",
			"k8s.cluster.name":            "cluster-a",
			"k8s.namespace.name":          "observability",
			"k8s.pod.name":                "collector-abc12",
			"k8s.pod.uid":                 "0b8a7f8e-1111-4222-8333-444455556666",
			"k8s.node.name":               "node-1",
		},
	}
}

func issueCodes(is []Issue) []string {
	out := make([]string, 0, len(is))
	for _, i := range is {
		out = append(out, i.Code+":"+i.Key)
	}
	sort.Strings(out)
	return out
}

func mustUID(t *testing.T) InstanceUID {
	t.Helper()
	u, err := ParseInstanceUIDText(testUID)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestMapDescriptionWindowsAgent(t *testing.T) {
	row, issues := MapDescription(mustUID(t), windowsDesc())
	if len(issues) != 0 {
		t.Fatalf("beklenmeyen issue: %v", issueCodes(issues))
	}
	want := AgentDescriptionRow{
		InstanceUID:    testUID,
		ServiceName:    "coremetry-windows-agent",
		ServiceVersion: "1.2.3",
		AgentKind:      "windows-agent",
		Env:            "prep",
		Fleet:          "iis-web",
		HostName:       "win-app-01",
		HostID:         "6f1d1c2e-0000-4000-8000-000000000001",
		Packages: map[string]string{
			"dotnet-autoinstrumentation": "1.9.0",
			"otelcol":                    "0.115.0",
		},
	}
	got := row
	got.DescriptionJSON = ""
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("satır\n got %+v\nwant %+v", got, want)
	}
	// Bilinmeyen öznitelik kaybolmaz (invariant 1).
	var dj struct {
		Identifying    map[string]string `json:"identifying"`
		NonIdentifying map[string]string `json:"non_identifying"`
	}
	if err := json.Unmarshal([]byte(row.DescriptionJSON), &dj); err != nil {
		t.Fatalf("description_json geçersiz: %v", err)
	}
	if dj.NonIdentifying["custom.team"] != "payments" || dj.Identifying["service.name"] != "coremetry-windows-agent" {
		t.Fatalf("description_json öznitelik düşürdü: %s", row.DescriptionJSON)
	}
	// Deterministik: aynı girdi aynı JSON (tam satır değişiminde gereksiz fark yok).
	row2, _ := MapDescription(mustUID(t), windowsDesc())
	if row2.DescriptionJSON != row.DescriptionJSON {
		t.Fatal("description_json deterministik değil")
	}
}

func TestMapDescriptionK8sCollector(t *testing.T) {
	row, issues := MapDescription(mustUID(t), k8sDesc())
	if len(issues) != 0 {
		t.Fatalf("beklenmeyen issue: %v", issueCodes(issues))
	}
	if row.K8sCluster != "cluster-a" || row.K8sNamespace != "observability" ||
		row.K8sPod != "collector-abc12" || row.K8sPodUID != "0b8a7f8e-1111-4222-8333-444455556666" {
		t.Fatalf("k8s alanları: %+v", row)
	}
	if row.HostID != "" || row.AgentKind != "collector" || row.Env != "prod" {
		t.Fatalf("satır: %+v", row)
	}
	if len(row.Packages) != 0 {
		t.Fatalf("paket yokken harita boş olmalı: %v", row.Packages)
	}
}

func TestMapDescriptionIssues(t *testing.T) {
	cases := []struct {
		name     string
		mutate   func(d *Description)
		want     []string
		blocking bool
	}{
		{
			name:     "UID uyuşmazlığı uyarı, engellemez (operatör 2026-12-15)",
			mutate:   func(d *Description) { d.Identifying["service.instance.id"] = "11223344-5566-4788-99aa-bbccddeeff00" },
			want:     []string{"uid_mismatch:service.instance.id"},
			blocking: false,
		},
		{
			name:     "service.instance.id yok uyarı, engellemez",
			mutate:   func(d *Description) { delete(d.Identifying, "service.instance.id") },
			want:     []string{"uid_mismatch:service.instance.id"},
			blocking: false,
		},
		{
			name:     "UID büyük harfle yazılmış kabul",
			mutate:   func(d *Description) { d.Identifying["service.instance.id"] = "01932B4C-5D6E-7F80-91A2-B3C4D5E6F708" },
			want:     []string{},
			blocking: false,
		},
		{
			name:     "ortam yok engeller",
			mutate:   func(d *Description) { delete(d.NonIdentifying, "deployment.environment.name") },
			want:     []string{"missing_required:deployment.environment.name"},
			blocking: true,
		},
		{
			name:     "ortam yalnız boşluk engeller",
			mutate:   func(d *Description) { d.NonIdentifying["deployment.environment.name"] = "  " },
			want:     []string{"missing_required:deployment.environment.name"},
			blocking: true,
		},
		{
			name: "identifying eksikleri uyarı",
			mutate: func(d *Description) {
				delete(d.Identifying, "service.name")
				delete(d.Identifying, "service.version")
			},
			want: []string{"missing_required:service.name", "missing_required:service.version"},
		},
		{
			name: "extension varsayılanları eksik uyarı",
			mutate: func(d *Description) {
				delete(d.NonIdentifying, "os.type")
				delete(d.NonIdentifying, "os.description")
			},
			want: []string{"missing_required:os.description", "missing_required:os.type"},
		},
		{
			name:   "tür yok uyarı",
			mutate: func(d *Description) { delete(d.NonIdentifying, "coremetry.agent.kind") },
			want:   []string{"missing_required:coremetry.agent.kind"},
		},
		{
			name:   "bilinmeyen tür uyarı",
			mutate: func(d *Description) { d.NonIdentifying["coremetry.agent.kind"] = "dynatrace" },
			want:   []string{"invalid_value:coremetry.agent.kind"},
		},
		{
			name:   "fleet büyük harf geçersiz",
			mutate: func(d *Description) { d.NonIdentifying["coremetry.fleet"] = "IIS-Web" },
			want:   []string{"invalid_value:coremetry.fleet"},
		},
		{
			name: "fleet 64 karakter geçersiz",
			mutate: func(d *Description) {
				d.NonIdentifying["coremetry.fleet"] = "a123456789b123456789c123456789d123456789e123456789f123456789g123"
			},
			want: []string{"invalid_value:coremetry.fleet"},
		},
		{
			name:   "fleet yok sorun değil",
			mutate: func(d *Description) { delete(d.NonIdentifying, "coremetry.fleet") },
			want:   []string{},
		},
		{
			name:   "K8s dışında host.id zorunlu",
			mutate: func(d *Description) { delete(d.NonIdentifying, "host.id") },
			want:   []string{"missing_required:host.id"},
		},
		{
			name:   "bilinmeyen paket adı uyarı",
			mutate: func(d *Description) { d.NonIdentifying["coremetry.package.foo.version"] = "1.0.0" },
			want:   []string{"unknown_package:coremetry.package.foo.version"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := windowsDesc()
			c.mutate(&d)
			_, issues := MapDescription(mustUID(t), d)
			got := issueCodes(issues)
			want := append([]string{}, c.want...)
			sort.Strings(want)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("issue\n got %v\nwant %v", got, want)
			}
			if Blocking(issues) != c.blocking {
				t.Fatalf("Blocking = %v, istenen %v", Blocking(issues), c.blocking)
			}
		})
	}
}

func TestMapDescriptionK8sPartial(t *testing.T) {
	d := k8sDesc()
	delete(d.NonIdentifying, "k8s.pod.uid")
	delete(d.NonIdentifying, "k8s.node.name")
	row, issues := MapDescription(mustUID(t), d)
	got := issueCodes(issues)
	want := []string{"missing_required:k8s.node.name", "missing_required:k8s.pod.uid"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("issue\n got %v\nwant %v", got, want)
	}
	// K8s ajanında host.id istenmez.
	if row.K8sPod != "collector-abc12" {
		t.Fatalf("kısmi k8s satırı yine yazılmalı: %+v", row)
	}
}

// Boş description (ilk mesajda gelmemiş olabilir) çökmez; ortam yok → engel.
func TestMapDescriptionEmpty(t *testing.T) {
	row, issues := MapDescription(mustUID(t), Description{})
	if row.InstanceUID != testUID {
		t.Fatalf("UID satıra yazılmalı: %+v", row)
	}
	if !Blocking(issues) {
		t.Fatal("boş description engelleyici olmalı")
	}
	if row.DescriptionJSON == "" {
		t.Fatal("description_json boş bile olsa geçerli JSON olmalı")
	}
}

// TestStoredIssues — çekmecedeki issue listesi saklanan description_json'dan
// yeniden türetilir; engelleyici olmayan uid_mismatch uyarı olarak görünür.
func TestStoredIssues(t *testing.T) {
	d := windowsDesc()
	d.Identifying["service.instance.id"] = "11111111-2222-4333-8444-555555555555"
	row, _ := MapDescription(mustUID(t), d)
	got := StoredIssues(testUID, row.DescriptionJSON)
	if len(got) != 1 || got[0].Code != "uid_mismatch" || got[0].Blocking {
		t.Fatalf("beklenen tek engelleyici olmayan uid_mismatch, gelen %+v", got)
	}
	clean, _ := MapDescription(mustUID(t), windowsDesc())
	if got := StoredIssues(testUID, clean.DescriptionJSON); len(got) != 0 {
		t.Fatalf("temiz description issue üretmemeli: %+v", got)
	}
	for _, bad := range []string{"", "{"} {
		if got := StoredIssues(testUID, bad); got != nil {
			t.Fatalf("%q → nil beklenir: %+v", bad, got)
		}
	}
}
