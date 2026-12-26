package opamp

import (
	"encoding/json"
	"strconv"
	"strings"
)

// DeliveryState — Windows ajanının "merkezi Collector veriyi kabul ediyor mu"
// bilgisi (v0.10.2709). Yalnız gömülü Collector ile; bilgi yoksa boş.
type DeliveryState string

const (
	DeliveryUnknown DeliveryState = ""
	DeliveryWaiting DeliveryState = "waiting"
	DeliveryOK      DeliveryState = "ok"
	DeliveryFailing DeliveryState = "failing"
)

// Ajanın yazdığı metinler (hostagent/internal/control Component/Delivery*;
// eşitliği delivery_test.go pinler).
const (
	deliveryComponent  = "delivery"
	deliveryPrefix     = "delivery: "
	deliveryTextWait   = "waiting for the first delivery"
	deliveryTextOK     = "delivering"
	deliveryTextFailed = "not delivering"
)

// Delivery — sağlık raporunun teslim bileşeni.
type Delivery struct {
	State DeliveryState
	Error string
	Since int64 // unix ms; yalnız DeliveryFailing: ilk başarısızlık
}

// ParseDelivery — opamp_agents.health_json (protojson ComponentHealth).
func ParseDelivery(healthJSON string) Delivery {
	if !strings.Contains(healthJSON, `"`+deliveryComponent+`"`) {
		return Delivery{}
	}
	var h struct {
		Map map[string]struct {
			Status    string `json:"status"`
			LastError string `json:"lastError"`
			Start     string `json:"startTimeUnixNano"`
		} `json:"componentHealthMap"`
	}
	if json.Unmarshal([]byte(healthJSON), &h) != nil {
		return Delivery{}
	}
	c := h.Map[deliveryComponent]
	switch c.Status {
	case deliveryTextWait:
		return Delivery{State: DeliveryWaiting}
	case deliveryTextOK:
		return Delivery{State: DeliveryOK}
	case deliveryTextFailed:
		ns, _ := strconv.ParseInt(c.Start, 10, 64)
		return Delivery{State: DeliveryFailing, Error: c.LastError, Since: ns / 1e6}
	}
	return Delivery{}
}
