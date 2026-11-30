package chstore

// entity_view_settings_test.go — v0.10.2498: system_settings `ui.entityView`
// blobunun saf kuralları. v0.10.2503 (operatör: "Aç") — blob yokken AÇIK;
// kuşağı eski blob bir kez açık okunur; kuşağı damgalı blobda yazılı değer
// (kapalı dahil) kazanır; bozuk blob son değeri korur.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestEntityViewDefaultOnWhenBlobMissing(t *testing.T) {
	entityViewCur.Store(nil)
	if !CurrentEntityView().NewView || !DefaultEntityView().NewView {
		t.Fatal("yüklenmemişken varsayılan AÇIK olmalı")
	}
	cases := []struct {
		raw  string
		want bool
	}{
		{"", true},
		{`{}`, true},
		{`{"updatedBy":"a"}`, true},
		{`{"newView":false}`, true}, // kuşaksız (v0.10.2498–2500): saklı değer okunmaz
		{`{"newView":true}`, true},
		{`{"defaultsRev":1}`, true},
		{`{"defaultsRev":1,"newView":true}`, true},
		{`{"defaultsRev":1,"newView":false}`, false}, // damgalı: operatörün seçimi
	}
	for _, c := range cases {
		a, ok := parseEntityView([]byte(c.raw))
		if !ok || a.NewView != c.want {
			t.Errorf("parse(%q) = %+v ok=%v, want newView=%v", c.raw, a, ok, c.want)
		}
	}
	if _, ok := parseEntityView([]byte(`{bozuk`)); ok {
		t.Error("bozuk blob ok=false dönmeli (son değer korunur)")
	}
}

func TestEntityViewSetRoundTrip(t *testing.T) {
	t.Cleanup(func() { entityViewCur.Store(nil) })
	at := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	SetEntityView(EntityViewSettings{NewView: true, UpdatedBy: " admin@example.test ", UpdatedAt: at})
	got := CurrentEntityView()
	if !got.NewView || got.UpdatedBy != "admin@example.test" || !got.UpdatedAt.Equal(at) {
		t.Fatalf("Current = %+v", got)
	}
}

// v0.10.2503 — mevcut kurulum BİR KEZ açılır: v0.10.2500'ün yazdığı kapalı
// blob açık okunur ve o yazımın "son değiştiren" bilgisi taşınmaz; yönetici
// sonra kapatırsa yazılan blob kuşağı taşır ve her yüklemede kapalı kalır.
func TestEntityViewFlipsOnOnceThenAdminChoicePersists(t *testing.T) {
	t.Cleanup(func() { entityViewCur.Store(nil) })
	load := func(raw []byte) EntityViewSettings {
		t.Helper()
		ctx := WithSettingsSnapshot(context.Background(), NewSettingsSnapshot(map[string][]byte{EntityViewKey: raw}))
		if err := (&Store{}).LoadEntityView(ctx); err != nil {
			t.Fatal(err)
		}
		return CurrentEntityView()
	}
	old := []byte(`{"newView":false,"updatedBy":"admin@example.test","updatedAt":"2026-11-28T10:00:00Z"}`)
	got := load(old)
	if !got.NewView || got.UpdatedBy != "" || !got.UpdatedAt.IsZero() {
		t.Fatalf("eski kuşak kapalı blob bir kez açık okunmalı: %+v", got)
	}
	// Yönetici kapatır: SaveEntityView'in yazdığı biçim (kuşak damgalı, açık false).
	off := EntityViewSettings{NewView: false, DefaultsRev: entityViewDefaultsRev, UpdatedBy: "admin@example.test"}
	saved, _ := json.Marshal(off)
	if !strings.Contains(string(saved), `"newView":false`) || !strings.Contains(string(saved), `"defaultsRev":1`) {
		t.Fatalf("yazılan blob kuşağı ve kapalı değeri taşımalı: %s", saved)
	}
	for i := 0; i < 2; i++ {
		entityViewCur.Store(nil)
		if got := load(saved); got.NewView || got.UpdatedBy != "admin@example.test" {
			t.Fatalf("yükleme %d: yöneticinin kapattığı görünüm kapalı kalmalı: %+v", i+1, got)
		}
	}
	// Bozuk blob son değeri korur.
	if got := load([]byte(`{bozuk`)); got.NewView {
		t.Fatalf("bozuk blob son değeri (kapalı) korumalı: %+v", got)
	}
}
