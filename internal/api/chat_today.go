package api

// chat_today.go — modele bugünün tarihi. Yokluğunda model yılı eğitim
// verisinden tahmin etti: compare_periods'u bir yıl önceyle çağırdı ve "veri
// yok" cevabı aldı. Satır gün boyunca değişmez (saat yazılmaz): önek önbelleği
// aynı gün içinde bozulmaz.

import (
	"context"
	"fmt"
	"time"
)

// todayLineTR — SAF: "BUGÜN: 2 Ocak 2027 cumartesi, saat dilimi Europe/Istanbul (UTC+03:00)".
func todayLineTR(now time.Time, loc *time.Location) string {
	t := now.In(chatLocOr(loc))
	return fmt.Sprintf("\n\nBUGÜN: %d %s %d %s, saat dilimi %s (UTC%s). Yılı söylenmeyen tarih en yakın geçmiş gündür; "+
		"araca ISO zaman yazarken bu yılı ve bu saat farkını kullan. İki olayın arasını kafadan süreye çevirme: "+
		"araç süre vermediyse iki saati yaz (\"deploy 17:51, Problem 21:33\").",
		t.Day(), trMonthNames[t.Month()], t.Year(), trWeekdayName(t.Weekday()), t.Location(), t.Format("-07:00"))
}

// chatTodayPromptTR — yalnız v2 sohbetinde; v1 istemi bayt bayt aynı kalır.
func chatTodayPromptTR(ctx context.Context) string {
	if !cosreV2Marked(ctx) {
		return ""
	}
	return todayLineTR(chatClockNow(ctx, chatStateNow), chatLoc(ctx))
}
