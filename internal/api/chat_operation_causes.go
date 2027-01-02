package api

// chat_operation_causes.go — endpoint / operasyon kartında hatalı örneklerin
// nedenleri, sayılarıyla (v2 sohbet). Kart yalnız en yavaş iki hatayı açıyordu;
// ikisi de "insufficient funds" çıkınca "hatalar iş kuralı, arıza değil"
// dendi, oysa hataların %43'ü "cassette jam" idi.

import (
	"fmt"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
	"github.com/cilcenk/coremetry/internal/sourcestate"
)

const (
	opCausePad   = 5 * time.Minute // uzun trace'in alt span'i pencerenin dışına taşabilir
	opCausesShow = 5
)

func failedTraceIDs(rows []chstore.TraceRow) []string {
	var ids []string
	for _, r := range rows {
		if r.HasError {
			ids = append(ids, r.TraceID)
		}
	}
	return ids
}

// errCausesTR — SAF: nedenler çok görülenden aza. Okunamadıysa bunu yazar.
func errCausesTR(set chstore.TraceErrorCauseSet, asked int, err error) string {
	causes, read := set.Causes, set.Read
	if err != nil {
		return fmt.Sprintf("Hatalı trace'lerin nedenleri OKUNAMADI (%s); tek örnekten genelleme yapma.\n", sourcestate.Classify(err))
	}
	if read == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Hatalı %d trace'in nedeni (son hatalı kayıtlar; hata zincirinin dibi):\n", read)
	for i, c := range causes {
		if i == opCausesShow {
			rest := 0
			for _, r := range causes[i:] {
				rest += r.Traces
			}
			fmt.Fprintf(&b, "- diğer %d neden: %d trace\n", len(causes)-i, rest)
			break
		}
		msg, kind := c.Message, " → iş kuralı reddi DEĞİL, teknik arıza say"
		if msg == "" {
			msg, kind = "mesaj yok", ""
		} else if mcptools.BusinessRejectMessage(msg) {
			kind = " → iş kuralı reddi"
		}
		fmt.Fprintf(&b, "- %d/%d: %s · %s: %s%s (örnek %s)\n", c.Traces, read, c.Service, c.Name, clipBytes(msg, 160), kind, c.TraceID)
	}
	if set.Elsewhere > 0 {
		fmt.Fprintf(&b, "%d trace'te hata bu operasyonda değil, başka bir çağrıda; paya katılmadı.\n", set.Elsewhere)
	}
	if miss := asked - read - set.Elsewhere; miss > 0 {
		fmt.Fprintf(&b, "%d trace'in hatalı adımı okunamadı.\n", miss)
	}
	if len(causes) > 1 {
		b.WriteString("Birden çok neden var: HEPSİNİ payıyla yaz, tek örneği bütün hataların nedeni diye anlatma; \"arıza mı\" sorusuna iki payı da söyle.\n")
	}
	return b.String()
}
