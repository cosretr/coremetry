package api

// chat_local_time.go — v0.10.2550 (operatör 2026-12-04, prod cevabı): sohbette
// kullanıcıya görünen ve modele bağlam olarak giden saatler KULLANICININ
// diliminde.
//
// Belirti: üstteki anlatım satırı her zaman UTC yazıyordu ("15:37 → 19:37
// UTC"), bağlam şeridinin çipi tarayıcı saatiyle "22:37'de biter" diyordu,
// model de dilim belirtmeden "19:37" yazıyordu: üç yer üç saat.
//
// Kaynak YENİ DEĞİL: istek bağlamının dilimi (tarayıcının IANA adı > ofseti >
// COREMETRY_TZ — chatLocationNamed) turun başında ctx'e yazılır
// (withViewerLoc, v0.10.2483). Bu dosya yalnız onu okur ve biçimler.
//
// Kural: kullanıcıya görünen metin yerel saat (dilim adı yazılmaz, ekrandaki
// saatle aynı); modele giden blokta saat yerel VE dilim açık yazılı
// ("22:37 (Europe/Istanbul)") ki model de yerel saatle konuşsun. ClickHouse'a
// giden sınırlar, loglar ve kimlikler UTC kalır (dokunulmaz).

import (
	"context"
	"regexp"
	"time"

	"github.com/cilcenk/coremetry/internal/tzdefault"
)

// chatLocOr — SAF: verilen dilim, yoksa kurulumun gösterim dilimi (COREMETRY_TZ).
func chatLocOr(loc *time.Location) *time.Location {
	if loc != nil {
		return loc
	}
	return tzdefault.Location()
}

// chatLoc — turun dilimi (withViewerLoc), yoksa kurulumun gösterim dilimi.
func chatLoc(ctx context.Context) *time.Location {
	return chatLocOr(viewerLocFrom(ctx))
}

// clockStampTR — SAF: yerel saat damgası; bugünden başka güne düşüyorsa tarihli
// ("15:04" / "02.01 15:04"). pastWindowLabelTR'nin damgasıyla aynı biçim.
func clockStampTR(t, now time.Time, loc *time.Location) string {
	loc = chatLocOr(loc)
	t, n := t.In(loc), now.In(loc)
	if t.Year() != n.Year() || t.YearDay() != n.YearDay() {
		return t.Format("02.01 15:04")
	}
	return t.Format("15:04")
}

// clockRe — saat biçimli metin ("15:04").
var clockRe = regexp.MustCompile(`\b\d{1,2}:\d{2}\b`)

// withZoneTR — SAF: modele giden etikete dilim adı; etikette saat yoksa
// ("son 1 saat") aynen. "22:37 → 23:37" → "22:37 → 23:37 (Europe/Istanbul)".
func withZoneTR(label string, loc *time.Location) string {
	if label == "" || !clockRe.MatchString(label) {
		return label
	}
	return label + " (" + chatLocOr(loc).String() + ")"
}

// v0.10.2553 — kalan UTC etiketli model girdileri. Kural v0.10.2550 ile aynı;
// dilim bilinmiyorsa (loc nil: sohbet dışı çağıran, saf test) bayt aynı.

// stampIn — SAF: saat damgası; loc nil → UTC (bugünkü bayt), verilince yerel (etiketsiz).
func stampIn(t time.Time, layout string, loc *time.Location) string {
	if loc == nil {
		return t.UTC().Format(layout)
	}
	return t.In(loc).Format(layout)
}

// zoneTagTR — SAF: damganın dilim eki: loc nil → " UTC" (bugünkü bayt), verilince " (Europe/Istanbul)".
func zoneTagTR(loc *time.Location) string {
	if loc == nil {
		return " UTC"
	}
	return " (" + loc.String() + ")"
}

// zoneNoteTR — SAF: etiketsiz satır damgaları için bölüm notu ("" = loc nil: bayt aynı).
func zoneNoteTR(loc *time.Location) string {
	if loc == nil {
		return ""
	}
	return "Saatler " + loc.String() + " diliminde.\n"
}

// v2Loc — v0.10.2553: kalan model girdilerinin dilimi; YALNIZ v2 sohbetinde
// (cosreV2Marked) turun dilimi, aksi hâlde nil → UTC etiketli bugünkü bayt
// (cosre_v2 kapalı yol ve ✨ Explain uçları bayt aynı).
func v2Loc(ctx context.Context) *time.Location {
	if !cosreV2Marked(ctx) {
		return nil
	}
	return viewerLocFrom(ctx)
}
