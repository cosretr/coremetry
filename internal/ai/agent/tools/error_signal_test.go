package tools

// v0.10.2494 (K14 a) — yapısal hata sinyali ve "önce mesajı oku" tetiği.

import (
	"reflect"
	"testing"
)

func TestHasErrorSignal(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
		want    bool
	}{
		{"sayı + toplam eşik üstü", `{"name":"checkout","spanCount":100,"errorCount":30}`, true},
		{"sayı + toplam eşik altı", `{"spanCount":100,"errorCount":5}`, false},
		{"tam eşik aşmaz", `{"spanCount":100,"errorCount":10}`, false},
		{"sayı + toplam oranı ezer", `{"spanCount":100,"errorCount":1,"errorRate":0.9}`, false},
		{"pay", `{"services":[{"name":"a","errorRate":0.02},{"name":"b","errorRate":0.4}]}`, true},
		{"yüzde yazan pay alanı", `{"errorRate":35}`, true},
		{"yüzde alanı", `{"red":{"error_rate_pct":12.5}}`, true},
		{"yüzde alanı altı", `{"error_pct":3}`, false},
		{"errors + spans iç içe", `{"red":{"spans":36000,"errors":1800},"prev_red":{"spans":35000,"errors":140}}`, false},
		{"errors + spans eşik üstü", `{"edges":[{"callCount":100,"errors":20}]}`, true},
		{"geçmiş pencere alanı sayılmaz", `{"priorErrorRate":0.9,"baseline_error_rate_pct":50}`, false},
		{"errors dizi (exception listesi) sinyal değil", `{"errors":[{"type":"X"}],"total":1}`, false},
		{"sıfır toplam", `{"errorCount":3,"spanCount":0}`, false},
		{"JSON değil", `checkout error rate 40%`, false},
		{"boş", ``, false},
	} {
		if got := HasErrorSignal(tc.content, ErrorSignalDefaultThreshold); got != tc.want {
			t.Errorf("%s: %v, beklenen %v", tc.name, got, tc.want)
		}
	}
}

func TestErrorSignalDetector(t *testing.T) {
	sig := `{"spanCount":100,"errorCount":40}`
	var nilDet *ErrorSignalDetector
	if nilDet.Observe("get_service_health", sig, false) != nil || nilDet.Fired() != nil {
		t.Fatal("nil dedektör kapalı olmalı")
	}
	d := NewErrorSignalDetector(0)
	if d.threshold != ErrorSignalDefaultThreshold {
		t.Fatalf("geçersiz eşik varsayılana dönmeli: %v", d.threshold)
	}
	if d.Observe("get_service_health", sig, true) != nil {
		t.Fatal("hata sonucu sinyal sayılmaz")
	}
	if got := d.Observe("get_service_health", sig, false); !reflect.DeepEqual(got, []string{StuckErrorSignalUnread}) {
		t.Fatalf("ilk sinyalde tetik beklenirdi: %v", got)
	}
	if d.Observe("get_operation_health", sig, false) != nil {
		t.Fatal("alışveriş başına bir kez")
	}
	if d.FiredBy() != "get_service_health" || !reflect.DeepEqual(d.Fired(), []string{StuckErrorSignalUnread}) {
		t.Fatalf("Fired/FiredBy: %v %q", d.Fired(), d.FiredBy())
	}

	read := NewErrorSignalDetector(0.10)
	if read.Observe("list_exception_groups", `{"groups":[]}`, false) != nil {
		t.Fatal("mesaj aracı tetiklemez")
	}
	if read.Observe("get_service_health", sig, false) != nil || read.Fired() != nil {
		t.Fatal("mesaj okunduktan sonra ipucu yok")
	}
	strict := NewErrorSignalDetector(0.5)
	if strict.Observe("get_service_health", sig, false) != nil {
		t.Fatal("eşik 0.5 iken %40 tetiklemez")
	}
	if StuckHintText([]string{StuckErrorSignalUnread}) != ErrorSignalUnreadHint {
		t.Fatal("ipucu metni StuckHintText'ten gelmeli")
	}
}
