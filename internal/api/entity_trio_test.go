package api

// entity_trio_test.go — v0.10.2498: /api/entity-trio/pod önbellek anahtarı
// TÜM girdileri ayrı ayrı özetler (v0.5.187 çapraz zehirlenme sınıfı) ve uç
// defterde kayıtlıdır.

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestEntityTrioPodKeyHashesAllInputs(t *testing.T) {
	from := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	to := from.Add(time.Hour)
	base := entityTrioPodKey("c-1", "ns", "pod-a", "svc-a", from, to)
	if base != entityTrioPodKey("c-1", "ns", "pod-a", "svc-a", from, to) {
		t.Fatal("aynı girdi aynı anahtarı vermeli")
	}
	variants := map[string]string{
		"cluster":   entityTrioPodKey("c-2", "ns", "pod-a", "svc-a", from, to),
		"namespace": entityTrioPodKey("c-1", "ns2", "pod-a", "svc-a", from, to),
		"pod":       entityTrioPodKey("c-1", "ns", "pod-b", "svc-a", from, to),
		"service":   entityTrioPodKey("c-1", "ns", "pod-a", "", from, to),
		"window":    entityTrioPodKey("c-1", "ns", "pod-a", "svc-a", from.Add(-time.Hour), to),
		// Ayırıcılı özet: alan sınırı kayınca anahtar değişmeli ("ab"+"c" ≠ "a"+"bc").
		"boundary": entityTrioPodKey("c-1n", "s", "pod-a", "svc-a", from, to),
	}
	seen := map[string]string{base: "base"}
	for name, k := range variants {
		if prev, dup := seen[k]; dup {
			t.Fatalf("%s anahtarı %s ile çakışıyor: %s", name, prev, k)
		}
		seen[k] = name
	}
}

func TestEntityTrioPodRouteRegisteredAndValidates(t *testing.T) {
	src, err := os.ReadFile("entity_trio.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), `registerRoutesExtra("entity-trio"`) || !strings.Contains(string(src), `"GET /api/entity-trio/pod"`) {
		t.Fatal("uç kendi dosyasında, metot önekiyle ve defterde kayıtlı olmalı")
	}
	// Varlık modeli kapalıyken (entitySettings yok) uç 404 {"disabled":true} döner; sorgu koşmaz.
	s := &Server{}
	mux := http.NewServeMux()
	s.registerEntityTrioRoutes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/entity-trio/pod?cluster=c-1&pod=p", nil))
	if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), `"disabled":true`) {
		t.Fatalf("varlık modeli kapalı → %d %s", w.Code, w.Body)
	}
}
