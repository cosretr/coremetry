package opamp

import (
	"os"
	"strings"
	"testing"
	"time"
)

// Metinler ajanın kaynağındakilerle aynı (ayrı Go modülü, içe aktarılamaz).
func TestDeliveryContract(t *testing.T) {
	src, err := os.ReadFile("../../hostagent/internal/control/engine.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{deliveryComponent, deliveryPrefix, deliveryTextWait, deliveryTextOK, deliveryTextFailed} {
		if !strings.Contains(string(src), `= "`+s+`"`) {
			t.Errorf("ajanda %q yok", s)
		}
	}
}

func TestParseDelivery(t *testing.T) {
	comp := func(c string) string {
		return `{"healthy":true,"componentHealthMap":{"otelcol":{},"delivery":` + c + `}}`
	}
	for in, want := range map[string]Delivery{
		"":  {},
		"{": {},
		`{"componentHealthMap":{"otelcol":{"status":"delivering"}}}`:                                                {},
		comp(`{"status":"waiting for the first delivery"}`):                                                         {State: DeliveryWaiting},
		comp(`{"status":"delivering","startTimeUnixNano":"1000000"}`):                                               {State: DeliveryOK},
		comp(`{"status":"not delivering","lastError":"connection refused","startTimeUnixNano":"1790000000000000"}`): {DeliveryFailing, "connection refused", 1790000000},
		comp(`{"status":"başka"}`):                                                                                  {},
	} {
		if got := ParseDelivery(in); got != want {
			t.Errorf("%s: %+v", in, got)
		}
	}
}

func TestDeriveHealthNoData(t *testing.T) {
	no := false
	in := HealthInput{Connected: true, LastSeen: time.Now(), Now: time.Now(), ReportsHealth: true, Healthy: &no, LastError: "delivery: connection refused"}
	if h := DeriveHealth(in); h != HealthNoData {
		t.Error(h)
	}
	if in.LastError = "exit 1"; DeriveHealth(in) != HealthUnhealthy {
		t.Error("başka hata 'veri gitmiyor' sayıldı")
	}
	if in.LastError, in.ConfigStatus = "delivery: x", ConfigFailed; DeriveHealth(in) != HealthConfigError {
		t.Error("öncelik")
	}
}
