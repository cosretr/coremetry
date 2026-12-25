package opamp

import (
	"testing"
	"time"

	"github.com/open-telemetry/opamp-go/protobufs"
)

const layerUID = "0190b0f0-0000-7000-8000-000000000001"

func mustLayer(t *testing.T, scope LayerScope, name string, sel Selector, body string) Layer {
	t.Helper()
	l, err := NewLayer(scope, name, sel)
	if err != nil {
		t.Fatal(err)
	}
	l.Body = body
	return l
}

func TestNewLayer(t *testing.T) {
	for _, c := range []struct {
		scope LayerScope
		name  string
		sel   Selector
		key   string // "" = hata
	}{
		{ScopeBase, "std", Selector{}, "10-base-std.yaml"},
		{ScopeBase, "std", Selector{Env: "test"}, "10-base-std.yaml"},
		{ScopeBase, "", Selector{}, ""},
		{ScopeBase, "../x", Selector{}, ""},
		{ScopeEnv, "", Selector{Env: "Prod TR"}, "20-env-prod-tr.yaml"},
		{ScopeEnv, "", Selector{}, ""},
		{ScopeEnv, "", Selector{Env: "a\nb"}, ""},
		{ScopeFleet, "", Selector{Fleet: "iis-a"}, "40-fleet-iis-a.yaml"},
		{ScopeFleet, "", Selector{Fleet: "IIS"}, ""},
		{ScopeHost, "host-a", Selector{UID: layerUID, Env: "test"}, "80-host-" + layerUID + ".yaml"},
		{ScopeHost, "host-a", Selector{UID: layerUID}, ""},
		{ScopeHost, "host-a", Selector{UID: "x", Env: "test"}, ""},
		{"service", "a", Selector{}, ""},
	} {
		l, err := NewLayer(c.scope, c.name, c.sel)
		if (err == nil) != (c.key != "") || (err == nil && l.FileKey != c.key) {
			t.Errorf("%+v → %q, %v", c, l.FileKey, err)
		}
	}
	a := mustLayer(t, ScopeHost, "eski-ad", Selector{UID: layerUID, Env: "test"}, "")
	if b := mustLayer(t, ScopeHost, "yeni-ad", Selector{UID: layerUID, Env: "test"}, ""); a.ID != b.ID {
		t.Error("host adı katman kimliğini değiştirmemeli")
	}
}

func TestLayerCollides(t *testing.T) {
	all := mustLayer(t, ScopeFleet, "", Selector{Fleet: "f"}, "")
	test := mustLayer(t, ScopeFleet, "", Selector{Fleet: "f", Env: "test"}, "")
	prod := mustLayer(t, ScopeFleet, "", Selector{Fleet: "f", Env: "prod"}, "")
	if !all.Collides(test) || test.Collides(prod) || all.Collides(all) {
		t.Error("çakışma kuralı")
	}
}

func TestDesiredConfig(t *testing.T) {
	layers := []Layer{
		mustLayer(t, ScopeBase, "std", Selector{}, "collection_interval: 60s\n"),
		mustLayer(t, ScopeEnv, "", Selector{Env: "prod"}, "instrumentation: off\n"),
		mustLayer(t, ScopeFleet, "", Selector{Fleet: "iis", Env: "test"}, "receivers:\n  iis: on\n"),
		mustLayer(t, ScopeHost, "h", Selector{UID: layerUID, Env: "test"}, "agent: off\n"),
	}
	files, hash := DesiredConfig(layers, Target{Env: "test", Fleet: "iis", UID: layerUID}, false)
	if len(files) != 3 || hash != ConfigMapHash(files) {
		t.Fatalf("%v", files)
	}
	if _, ok := files["20-env-prod.yaml"]; ok {
		t.Fatal("başka ortamın katmanı geldi")
	}
	if files, _ = DesiredConfig(layers, Target{Env: "prod", UID: layerUID}, false); len(files) != 2 {
		t.Fatalf("host katmanı ortamla sınırlı değil: %v", files)
	}
	// Katman yok: hiç almamışa hiçbir şey, almışa açık varsayılan; boş map yok.
	if files, hash = DesiredConfig(nil, Target{Env: "test"}, false); files != nil || hash != "" {
		t.Fatalf("%v %q", files, hash)
	}
	files, hash = DesiredConfig(nil, Target{Env: "test"}, true)
	if len(files) != 1 || string(files[DefaultIntentKey].Body) != DefaultIntentBody || hash == "" {
		t.Fatalf("%v", files)
	}
}

func TestManagedAgent(t *testing.T) {
	const acc = uint64(protobufs.AgentCapabilities_AgentCapabilities_AcceptsRemoteConfig)
	const rep = uint64(protobufs.AgentCapabilities_AgentCapabilities_ReportsRemoteConfig)
	for _, c := range []struct {
		kind string
		caps uint64
		want bool
	}{
		{"windows-agent", acc | rep, true}, {"windows-agent", acc, false}, {"windows-agent", rep, false},
		{"collector", acc | rep, false}, {"collector-gateway", acc | rep, false}, {"", acc | rep, false},
	} {
		if ManagedAgent(c.kind, c.caps) != c.want {
			t.Errorf("%+v", c)
		}
	}
}

func TestNeedsSecondApproval(t *testing.T) {
	for env, want := range map[string]bool{
		"": true, "prod": true, "PROD": true, "production": true, "prd": true, "prod-dr": true, "prod1": true, "prod01": true, "PRD2": true, "live": true, "canli": true, "canlı": true, "preprod2": false, "non-prod1": false, "delivery": false, "tr_prod": true,
		"test": false, "preprod": false, "pre-prod": false, "non-prod": false, "nonprod": false, "uat": false, "product-a": false,
	} {
		if NeedsSecondApproval(Selector{Env: env}) != want {
			t.Errorf("%q → %v", env, !want)
		}
	}
}

func TestDeriveConfigState(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	for _, c := range []struct {
		name, want, desired, applied string
		st                           ConfigStatus
		age                          time.Duration
		state                        ConfigState
	}{
		{"katman yok", "", "", "", ConfigUnset, 0, ConfigStateNone},
		{"gönderilmedi", "h2", "h1", "h1", ConfigApplied, 0, ConfigStatePending},
		{"uyguluyor", "h2", "h2", "h1", ConfigApplying, time.Minute, ConfigStateApplying},
		{"yanıt yok", "h2", "h2", "h1", ConfigApplying, 6 * time.Minute, ConfigStateStalled},
		{"uygulandı", "h2", "h2", "h2", ConfigApplied, 0, ConfigStateApplied},
		{"ajan reddetti", "h2", "h2", "h2", ConfigFailed, 0, ConfigStateRolledBack},
		{"eski konfigle uygulandı", "h2", "h2", "h1", ConfigApplied, 0, ConfigStateRolledBack},
		{"eski hata, yeni yayın", "h3", "h2", "h2", ConfigFailed, 0, ConfigStatePending},
	} {
		got := DeriveConfigState(c.want, HealthInput{Now: now, ConfigStatusSince: now.Add(-c.age),
			ConfigStatus: c.st, DesiredHash: c.desired, AppliedHash: c.applied})
		if got != c.state {
			t.Errorf("%s: %s", c.name, got)
		}
	}
}
