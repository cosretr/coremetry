package chstore

import (
	"context"
	"testing"
)

func TestSadeShellDefaultOffAndLoad(t *testing.T) {
	sadeShellCur.Store(nil)
	t.Cleanup(func() { sadeShellCur.Store(nil) })
	if CurrentSadeShell().Enabled {
		t.Fatal("yüklenmemişken varsayılan KAPALI olmalı")
	}
	steps := []struct {
		raw  string
		want bool
	}{
		{"", false},
		{`{}`, false},
		{`{"enabled":true,"updatedBy":" admin@example.test "}`, true},
		{`{bozuk`, true}, // bozuk blob son değeri korur
		{`{"enabled":false}`, false},
		{`{"enabled":"evet"}`, false},
	}
	for _, c := range steps {
		ctx := WithSettingsSnapshot(context.Background(), NewSettingsSnapshot(map[string][]byte{SadeShellKey: []byte(c.raw)}))
		if err := (&Store{}).LoadSadeShell(ctx); err != nil {
			t.Fatal(err)
		}
		if got := CurrentSadeShell(); got.Enabled != c.want {
			t.Errorf("%q → %+v, want enabled=%v", c.raw, got, c.want)
		}
	}
}
