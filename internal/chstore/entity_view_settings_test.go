package chstore

// entity_view_settings_test.go — v0.10.2498: system_settings `ui.entityView`
// blobunun saf kuralları — blob yokken KAPALI, yalnız açık true açar, bozuk
// blob son değeri korur.

import (
	"testing"
	"time"
)

func TestEntityViewDefaultOffWhenBlobMissing(t *testing.T) {
	entityViewCur.Store(nil)
	if CurrentEntityView().NewView {
		t.Fatal("yüklenmemişken varsayılan KAPALI olmalı")
	}
	cases := []struct {
		raw  string
		want bool
	}{
		{"", false},
		{`{}`, false},
		{`{"updatedBy":"a"}`, false},
		{`{"newView":false}`, false},
		{`{"newView":true}`, true},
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
