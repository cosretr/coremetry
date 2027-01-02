package mcptools

// window_year.go — ISO pencerede yanlış yıl. Model yılı bilmeyince geçen yılın
// aynı gününü yazıyor, okuma saklama süresinin dışına düşüyor ve "veri yok"
// cevabı gerçek bir bulgu sanılıyordu. Eşik deponun kendi saklama süresi
// (chstore.TraceAgedOut); yalnız yılı düzeltilince saklanan aralığa düşen
// pencere yakalanır, gerçekten eski bir pencereye dokunulmaz.

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcp"
)

// yearSlip — SAF: from saklama süresinin dışında ama aynı gün ve saat daha
// yakın bir yılda içindeyse o an.
func yearSlip(from, now time.Time, retention string, defaultDays int) (time.Time, bool) {
	aged := func(t time.Time) bool { return chstore.TraceAgedOut(t.UnixNano(), now, retention, defaultDays) }
	if from.Year() >= now.In(from.Location()).Year() || !aged(from) {
		return time.Time{}, false
	}
	fixed := from.AddDate(now.In(from.Location()).Year()-from.Year(), 0, 0)
	if fixed.After(now) { // ocakta "31 aralık" geçen yılındır
		fixed = fixed.AddDate(-1, 0, 0)
	}
	if !fixed.After(from) || aged(fixed) {
		return time.Time{}, false
	}
	return fixed, true
}

// yearSlipHint — "" = pencerenin yılı makul. Saklama süresi yalnız yıl
// farklıyken okunur; okunamazsa kurulumun varsayılanı kullanılır.
func yearSlipHint(ctx context.Context, d Deps, field string, from, now time.Time) string {
	if from.IsZero() || from.Year() >= now.In(from.Location()).Year() {
		return ""
	}
	ret, def := "", 0
	if d.Store != nil {
		def = d.Store.DefaultSpansDays()
		if sp, err := d.Store.GetRetention(ctx); err == nil {
			ret = sp.Spans
		}
	}
	fixed, ok := yearSlip(from, now, ret, def)
	if !ok {
		return ""
	}
	return fmt.Sprintf("%s=%s saklama süresinden eski; bugün %s. Yıl yanlış olabilir: aynı gün ve saat %s. "+
		"Bu pencerenin boş dönmesi \"veri yok\" bulgusu değildir.",
		field, from.Format(time.RFC3339), now.In(from.Location()).Format("2006-01-02"), fixed.Format(time.RFC3339))
}

// yearSlipError — bad_args: model düzeltilmiş yılla yeniden çağırır.
type yearSlipError struct{ hint string }

func (e yearSlipError) Error() string { return "pencere geçersiz: " + e.hint }
func (e yearSlipError) ToolError() mcp.ToolError {
	return mcp.ToolError{Error: mcp.ToolErrBadArgs, Retryable: true, Detail: "pencerenin yılı yanlış görünüyor", Hint: e.hint}
}

// checkWindowYear — sohbette hata (okuma hiç koşmaz), dış MCP istemcisinde
// yalnız not: dış sözleşmede bu pencere geçerli bir istektir.
func checkWindowYear(ctx context.Context, d Deps, field string, from, now time.Time) (note string, err error) {
	hint := yearSlipHint(ctx, d, field, from, now)
	if hint != "" && ChatReadsOn(ctx) {
		return "", yearSlipError{hint}
	}
	return hint, nil
}

// joinNotes — boş olmayan notlar tek satırda.
func joinNotes(notes ...string) string {
	kept := notes[:0:0]
	for _, n := range notes {
		if n != "" {
			kept = append(kept, n)
		}
	}
	return strings.Join(kept, "; ")
}
