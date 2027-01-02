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

// yearSlipNow — SAF: from'un dilimindeki şimdi. "Z" ile yazılan saat çoğu kez
// kullanıcının yerel saatidir; yılbaşı gecesi UTC hâlâ eski yıldayken yerelde
// yıl değişmiştir. O yüzden "Z"de en ileri dilimin (UTC+14) saati alınır.
func yearSlipNow(from, now time.Time) time.Time {
	now = now.In(from.Location())
	if _, off := from.Zone(); off == 0 {
		now = now.Add(14 * time.Hour)
	}
	return now
}

// yearSlip — SAF: from saklama süresinin dışında ama aynı gün ve saat daha
// yakın bir yılda içindeyse o an.
func yearSlip(from, now time.Time, retention string, defaultDays int) (time.Time, bool) {
	aged := func(t time.Time) bool { return chstore.TraceAgedOut(t.UnixNano(), now, retention, defaultDays) }
	latest := yearSlipNow(from, now)
	if from.Year() >= latest.Year() || !aged(from) {
		return time.Time{}, false
	}
	fixed := from.AddDate(latest.Year()-from.Year(), 0, 0)
	if fixed.After(latest) { // ocakta "31 aralık" geçen yılındır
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
	if from.IsZero() || from.Year() >= yearSlipNow(from, now).Year() {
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
	at := fixed.Format(time.RFC3339)
	if fixed.After(now) {
		at += " (UTC'de henüz gelmedi; yerel saati Z ile değil kendi ofsetiyle yaz)"
	}
	return fmt.Sprintf("%s=%s saklama süresinden eski; şimdi %s. Yıl yanlış olabilir: aynı gün ve saat %s. "+
		"Kullanıcı bilerek o yılı sorduysa yılı değiştirme, yeniden çağırma: o dönemin verisi artık saklanmıyor de. "+
		"Bu pencerenin boş dönmesi \"veri yok\" bulgusu değildir.",
		field, from.Format(time.RFC3339), now.In(from.Location()).Format(time.RFC3339), at)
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
