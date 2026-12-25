package opampclient

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/open-telemetry/opamp-go/protobufs"
)

// testdata/description.json is read by both sides of the contract: here
// (the agent sends exactly this) and by internal/opamp in the server module
// (it maps without a single issue). Changing an attribute breaks one of them.
func TestDescriptionContract(t *testing.T) {
	uid := uuid.MustParse("01990000-0000-7000-8000-000000000001")
	id := testHost()
	id.CollectorVersion = "0.167.0"
	d := describe(uid, id)
	flat := func(kvs []*protobufs.KeyValue) map[string]string {
		m := map[string]string{}
		for _, x := range kvs {
			m[x.Key] = x.Value.GetStringValue()
		}
		return m
	}
	got := map[string]map[string]string{
		"identifying": flat(d.IdentifyingAttributes), "non_identifying": flat(d.NonIdentifyingAttributes),
	}
	b, err := os.ReadFile("testdata/description.json")
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]map[string]string
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		out, _ := json.MarshalIndent(got, "", "  ")
		t.Fatalf("description changed:\n%s", out)
	}

	// A dev build is not a package version (S6: SemVer), and unknown
	// optional values are left out instead of sent empty.
	d = describe(uid, Identity{Version: "dev", Environment: "prep", HostName: "h", OSType: "windows", OSDescription: "x", Arch: "amd64"})
	for _, k := range []string{"coremetry.package.coremetry-windows-agent.version", "coremetry.package.otelcol.version", "coremetry.fleet", "host.id"} {
		if v, ok := flat(d.NonIdentifyingAttributes)[k]; ok {
			t.Errorf("%s = %q sent", k, v)
		}
	}
}
