package api

// chat_tool_local_time.go — 2026-12-19 (canlı QA, döngü-önce yolu): modele
// giden ARAÇ SONUÇLARINDAKİ saatler kullanıcının diliminde.
//
// Kök neden 1: mcptools araçları insan-okur zaman alanlarını UTC yazıyor
// (service_health_report.go nsISO → "son deploy … (2026-12-19T17:57:26Z)",
// list_deployments / list_deploys TimeISO, compare_periods from_iso …).
// v0.10.2550 kuralı (chat_local_time.go) yalnız sunucunun kendi bloklarını
// yerelleştirdi; araç sonucu modele UTC gitti, model "Z"yi atıp duvar
// saatini kopyaladı: Istanbul'da 20:57 olan deploy cevapta "17:57" oldu.
//
// Kök neden 2: pencere taşıyan araçlar (trace_stats, get_blast_radius,
// endpoint_metrics …) yalnız `window_s` döndürüyor; saat yok. Model pencereyi
// kendi hesapladı ve uydurdu ("son 1 saatte (18:19–19:19)", gerçek pencere
// 22:14–23:14 Istanbul).
//
// Düzeltme tek geçitte (döngünün modele giden kopyası, copilot_chat.go): UTC
// "Z" damgaları turun diliminde AÇIK ofsetle yazılır (aynı an, bayt değişir:
// "2026-12-19T20:57:26+03:00"); `window_s` taşıyan JSON sonucun başına
// yerel pencere etiketi eklenir ("window_local": "22:14–23:14
// (Europe/Istanbul)"). `*_unix_ns` alanının yanına yerel saati yazılır
// (localizeToolUnixNs); değeri değişmez. URL içindeki damgalar
// (`=`/`/` sonrası) ve araçların kendi verisi dokunulmaz; dilim bilinmiyorsa
// (v2 dışı sohbet, v2Loc nil) bayt aynı.

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/mcptools"
)

// toolISOZRe — UTC ("Z") ISO-8601 damgası; saniye ve kesir isteğe bağlı.
var toolISOZRe = regexp.MustCompile(`(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})(:\d{2})?(\.\d{1,9})?Z`)

// localizeToolISOClocks — SAF: metindeki UTC "Z" damgalarını loc'ta açık
// ofsetle yazar. loc nil → aynen. O anda ofseti 0 olan dilim (UTC) → aynen.
// URL parçası sayılan damga (önünde `=` ya da `/`) ve rakam/harf bitişik
// olanlar dokunulmaz (bağlantı bozulmasın: "+" sorguda boşluk olur).
func localizeToolISOClocks(s string, loc *time.Location) string {
	if loc == nil || !strings.Contains(s, "Z") {
		return s
	}
	idx := toolISOZRe.FindAllStringSubmatchIndex(s, -1)
	if len(idx) == 0 {
		return s
	}
	var b strings.Builder
	last := 0
	for _, m := range idx {
		start, end := m[0], m[1]
		if start > 0 {
			if p := s[start-1]; p == '=' || p == '/' || isASCIIAlnum(p) {
				continue
			}
		}
		if end < len(s) && isASCIIAlnum(s[end]) {
			continue
		}
		sec, frac := "", ""
		if m[12] >= 0 {
			sec = s[m[12]:m[13]]
		}
		if m[14] >= 0 {
			frac = s[m[14]:m[15]]
		}
		layout := "2006-01-02T15:04"
		parse := s[start : start+16]
		if sec != "" {
			layout += ":05"
			parse += sec
		}
		t, err := time.ParseInLocation(layout, parse, time.UTC)
		if err != nil {
			continue
		}
		lt := t.In(loc)
		if _, off := lt.Zone(); off == 0 {
			continue
		}
		b.WriteString(s[last:start])
		b.WriteString(lt.Format(layout))
		b.WriteString(frac)
		b.WriteString(lt.Format("-07:00"))
		last = end
	}
	if last == 0 {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}

func isASCIIAlnum(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// toolWindowFields — pencere etiketinin okunduğu üst düzey alanlar.
type toolWindowFields struct {
	WindowS     *int64          `json:"window_s"`
	WindowLocal json.RawMessage `json:"window_local"`
	FromISO     json.RawMessage `json:"from_iso"`
	AtISO       string          `json:"at_iso"` // pencerenin başı (get_correlated_changes)
}

// toolWindowLocalLabel — SAF: JSON nesne sonucunun `window_s`'inden yerel
// pencere etiketi ("22:14–23:14 (Europe/Istanbul)"). Etiket yoksa "":
// nesne değil / çözülmedi / window_s yok / zaten from_iso ya da window_local var.
func toolWindowLocalLabel(raw string, window func(rangeS int) (time.Time, time.Time), now time.Time, loc *time.Location) string {
	if loc == nil {
		return ""
	}
	from, to := toolResultWindow(raw, window, now)
	if from.IsZero() || to.IsZero() {
		return ""
	}
	return toolWindowLabelTR(from, to, now, loc)
}

// toolResultWindow — SAF: sonucun GERÇEKTEN okuduğu pencere; at_iso taşıyan
// araç turun penceresini değil onu okur. Sıfır = bilinmiyor.
func toolResultWindow(raw string, window func(rangeS int) (time.Time, time.Time), now time.Time) (from, to time.Time) {
	if !strings.HasPrefix(strings.TrimSpace(raw), "{") {
		return
	}
	var f toolWindowFields
	if json.Unmarshal([]byte(raw), &f) != nil || f.WindowS == nil || *f.WindowS <= 0 {
		return
	}
	if len(f.WindowLocal) > 0 || len(f.FromISO) > 0 {
		return
	}
	from, to = window(int(*f.WindowS))
	if at, err := time.Parse(time.RFC3339, f.AtISO); err == nil {
		from, to = at, at.Add(time.Duration(*f.WindowS)*time.Second)
		if to.After(now) {
			to = now
		}
	}
	return from, to
}

func toolWindowLabelTR(from, to, now time.Time, loc *time.Location) string {
	// Gün sınırını geçen pencerede İKİ uç da tarihli: "19.12 23:14–00:14" ve
	// "19.12 00:14–00:14" modele günü tahmin ettiriyordu (QA 2026-12-20 tur 5d:
	// "son 1 gün" 18.12–19.12 diye yazıldı, doğrusu 19.12–20.12).
	if lf, lt := from.In(loc), to.In(loc); lf.YearDay() != lt.YearDay() || lf.Year() != lt.Year() {
		if y := now.In(loc).Year(); lf.Year() != y || lt.Year() != y { // yılsız "31 Aralık" bu yıl sanılıyordu
			return withZoneTR(dayMonYearClockTR(lf)+" – "+dayMonYearClockTR(lt), loc)
		}
		return withZoneTR(dayMonClockTR(lf)+" – "+dayMonClockTR(lt), loc)
	}
	if lf := from.In(loc); lf.Year() != now.In(loc).Year() {
		return withZoneTR(dayMonYearClockTR(lf)+"–"+to.In(loc).Format("15:04"), loc)
	}
	return withZoneTR(clockStampTR(from, now, loc)+"–"+clockStampTR(to, now, loc), loc)
}

// dayMonClockTR: "19.12 23:14" modelce "19:23" diye okunuyordu (QA
// 2026-12-20 tur 5e); ay adı (chat_howto_route.go trMonthNames) karışmaz.

// dayMonClockTR — SAF: "19 Aralık 23:14".
func dayMonClockTR(t time.Time) string {
	return fmt.Sprintf("%d %s %s", t.Day(), trMonthNames[t.Month()], t.Format("15:04"))
}

// dayMonYearClockTR — SAF: "31 Aralık 2026 23:14".
func dayMonYearClockTR(t time.Time) string {
	return fmt.Sprintf("%d %s %d %s", t.Day(), trMonthNames[t.Month()], t.Year(), t.Format("15:04"))
}

// prependWindowLocal — SAF: etiketi JSON nesnenin İLK alanı yapar (kırpma
// tavanı sonu keser; baştaki alan kalır). Nesne değilse aynen.
func prependWindowLocal(content, label string) string {
	if label == "" {
		return content
	}
	trim := strings.TrimLeft(content, " \t\r\n")
	if !strings.HasPrefix(trim, "{") {
		return content
	}
	q, _ := json.Marshal(label)
	rest := strings.TrimLeft(trim[1:], " \t\r\n")
	sep := ","
	if strings.HasPrefix(rest, "}") {
		sep = ""
	}
	return `{"window_local":` + string(q) + sep + rest
}

// localizeToolResultForModel — döngünün modele giden kopyası: önce pencere
// etiketi (ham, kırpılmamış çıktıdan), sonra UTC damgaların yerelleştirilmesi.
// Dilim yalnız v2 sohbetinde (v2Loc); aksi hâlde bayt aynı.
func localizeToolResultForModel(ctx context.Context, raw, content string, isErr bool) string {
	loc := v2Loc(ctx)
	if loc == nil {
		return content
	}
	if !isErr {
		window, now := func(rangeS int) (time.Time, time.Time) { return mcptools.LoopFirstWindow(ctx, rangeS) }, time.Now()
		label := toolWindowLocalLabel(raw, window, now, loc)
		if p := v2LoopPlanFrom(ctx); p != nil && label != "" {
			from, to := toolResultWindow(raw, window, now)
			label += unreadPeriodTR(p.Periods, from, to)
		}
		content = prependWindowLocal(content, label)
	}
	return markOtherDayTR(localizeToolUnixNs(localizeToolISOClocks(content, loc), time.Now(), loc), time.Now(), loc)
}

// otherDayRe — cümle içindeki olay damgası ("ilk …", "son …", "başladı …").
var otherDayRe = regexp.MustCompile(`(?:ilk|son|başladı) (\d{4}-\d{2}-\d{2})T\d{2}:\d{2}(?::\d{2})?(?:\.\d{1,9})?[+-]\d{2}:\d{2}`)

// markOtherDayTR — SAF: bugünden olmayan damganın yanına günü yazar ("(dün)",
// "(30 Aralık)"). Model damganın yalnız saatini alıyor, dünkü exception'ı
// "10:39–12:17" diye gün söylemeden anlatıyordu.
func markOtherDayTR(s string, now time.Time, loc *time.Location) string {
	today := now.In(loc)
	return otherDayRe.ReplaceAllStringFunc(s, func(m string) string {
		day := otherDayRe.FindStringSubmatch(m)[1]
		t, err := time.Parse(time.DateOnly, day)
		switch {
		case err != nil || day == today.Format(time.DateOnly):
			return m
		case day == today.AddDate(0, 0, -1).Format(time.DateOnly):
			return m + " (dün)"
		}
		return fmt.Sprintf("%s (%d %s)", m, t.Day(), trMonthNames[t.Month()])
	})
}

// toolUnixNsRe — "started_at_unix_ns":1798828966000000000
var toolUnixNsRe = regexp.MustCompile(`"([a-z_]+)_unix_ns":\s*(\d{19})\b`)

// localizeToolUnixNs — SAF: ham nanosaniyenin ÖNÜNE yerel saatini yazar.
// Model 19 haneyi kafadan saate çeviriyordu: 13:21'de açılan Problem'e
// "17:41'de açılıyor" dedi. Sayı kalır, başka araç argüman olarak ister.
func localizeToolUnixNs(s string, now time.Time, loc *time.Location) string {
	if loc == nil || !strings.Contains(s, "_unix_ns") {
		return s
	}
	return toolUnixNsRe.ReplaceAllStringFunc(s, func(m string) string {
		g := toolUnixNsRe.FindStringSubmatch(m)
		ns, err := strconv.ParseInt(g[2], 10, 64)
		if err != nil {
			return m
		}
		t := time.Unix(0, ns).In(loc)
		at := dayMonClockTR(t)
		if t.Year() != now.In(loc).Year() {
			at = dayMonYearClockTR(t)
		}
		return fmt.Sprintf(`"%s_local":"%s",%s`, g[1], at, m)
	})
}
