package mcptools

// chat_wording.go — sohbete giden sayı ve not biçimi. Küçük model ham
// ondalıkları (371.51508425039657) ve "say so" gibi yönergeleri cevaba aynen
// taşıyordu. Dış MCP yanıtı değişmez.

import (
	"context"
	"fmt"
	"math"
)

// roundForChat — SAF: 100 ve üstü tam sayı, 1–100 tek ondalık, altı iki anlamlı basamak.
func roundForChat(v float64) float64 {
	a := math.Abs(v)
	switch {
	case a == 0 || math.IsNaN(v) || math.IsInf(v, 0):
		return v
	case a >= 100:
		return math.Round(v)
	case a >= 1:
		return math.Round(v*10) / 10
	}
	p := math.Pow(10, 1-math.Floor(math.Log10(a)))
	return math.Round(v*p) / p
}

func roundOperationRow(r OperationHealthRow) OperationHealthRow {
	for _, p := range []*float64{&r.ErrorRatePct, &r.AvgMs, &r.P50Ms, &r.P95Ms, &r.P99Ms, &r.ReqPerMin} {
		*p = roundForChat(*p)
	}
	return r
}

// roundOperationRows — get_operation_health gövdesindeki satırlar.
func roundOperationRows(out map[string]any) map[string]any {
	switch rows := out["rows"].(type) {
	case []OperationHealthRow:
		for i := range rows {
			rows[i] = roundOperationRow(rows[i])
		}
	case []FleetEndpointRow:
		for i := range rows {
			rows[i].OperationHealthRow = roundOperationRow(rows[i].OperationHealthRow)
		}
	}
	return out
}

// logPatternsChatNote — SAF: pencere yansız yazılır, istenen süre için okunacak yer söylenir.
func logPatternsChatNote(asked, used, rows int) string {
	n := fmt.Sprintf("Yalnız yeni ya da artan desenler, son %d dakika; sayılar örneklemeden tahmindir.", used/60)
	if rows == 0 {
		n = fmt.Sprintf("Son %d dakikada yeni ya da artan desen yok; bu, log olmadığı anlamına gelmez.", used/60)
	}
	if asked != used {
		n += fmt.Sprintf(" Son %d dakikanın en sık desenleri: top_errors breakdown=log_patterns.", asked/60)
	}
	return n
}

// operationResult — sohbette yuvarlanmış satırlar, dış istemcide ham.
func operationResult(ctx context.Context, out map[string]any) map[string]any {
	if out == nil || !ChatReadsOn(ctx) {
		return out
	}
	return roundOperationRows(out)
}
