package api

// chat_dep_target.go — db_health / messaging_health'te soruda anılan
// bağımlılık varlığı (DB adı / messaging destination).
//
// Canlı soru turu bulgusu: "X topic'inde consumer gecikmesi var mı?"
// sınıflandırıcıda intent=messaging_health, service=X döndü; X servis
// kataloğunda olmadığı için rota "X adında bir servis bulamadım" diye
// yakın SERVİS adlarını sordu. X bir destination'dı. Karar ad şekline
// (nokta, büyük harf …) bakılarak değil, o niyetin VARLIK KATALOĞUNA
// (messaging destination'ları / DB adları ve instance'ları) tam eşle
// verilir; eşleşmezse eski yol (yakın servis adları) aynen sürer.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/cilcenk/coremetry/internal/mcptools"
)

// depTargetFor — SAF: niyet db_health / messaging_health ise slot değerini o
// niyetin kataloğunda arar (tam eş, harfe duyarsız). Başka niyet, boş slot ya
// da katalog eşi yoksa "".
func depTargetFor(intent guidedIntent, slot string, depNames func(guidedIntent) []string) string {
	if depNames == nil || (intent != guidedDBHealth && intent != guidedMessagingHealth) {
		return ""
	}
	v := strings.TrimSpace(slot)
	if v == "" {
		return ""
	}
	names := depNames(intent)
	for _, n := range names {
		if n == v {
			return n
		}
	}
	for _, n := range names {
		if strings.EqualFold(n, v) {
			return n
		}
	}
	return ""
}

// exactLiveName — SAF: v canlı listede tam (harfe duyarsız) var mı.
func exactLiveName(v string, live []string) bool {
	v = strings.TrimSpace(v)
	for _, n := range live {
		if strings.EqualFold(n, v) {
			return true
		}
	}
	return false
}

// depTargetWindow — katalog okuma penceresi (guided varsayılanı ile aynı).
const depTargetWindow = time.Hour

// depTargetReadTimeout — sınıflandırma yolundaki katalog okumasının kendi
// tavanı; aşılırsa nil (eski yol: yakın servis adları).
const depTargetReadTimeout = 3 * time.Second

// depTargetCacheTTL — katalog adları kısa önbellek (servis kataloğu emsali 60 sn).
const depTargetCacheTTL = 60 * time.Second

// depTargetCacheKey — SAF: TÜM girdiler hash'te (niyet + dakikaya oturan
// pencere). Okuyucuların ortam boyutu yok (messaging / DB MV'leri env
// taşımıyor), o yüzden env anahtarda değil.
func depTargetCacheKey(in guidedIntent, from, to time.Time) string {
	return "copilot:deptargets:v1:" + fnvStr(string(in), fmt.Sprint(from.Unix()/60), fmt.Sprint(to.Unix()/60))
}

// depTargetNames — niyetin varlık kataloğu (yalnız depTargetFor slot
// servis kataloğunda TAM bulunamadığında çağırır). Okuma hatası / zaman
// aşımında nil: eski yol.
func (s *Server) depTargetNames(ctx context.Context, in guidedIntent, anchorTo time.Time) []string {
	if in != guidedMessagingHealth && in != guidedDBHealth {
		return nil
	}
	to := anchorTo
	if to.IsZero() {
		to = time.Now()
	}
	to = to.Truncate(time.Minute)
	from := to.Add(-depTargetWindow)
	key := depTargetCacheKey(in, from, to)
	if b, ok, _ := s.cache.Get(ctx, key); ok && len(b) > 0 {
		var names []string
		if json.Unmarshal(b, &names) == nil {
			return names
		}
	}
	rctx, cancel := context.WithTimeout(ctx, depTargetReadTimeout)
	defer cancel()
	var names []string
	switch in {
	case guidedMessagingHealth:
		data, err := mcptools.ReadMessagingHealth(rctx, s.mcpDeps(), from, to, 0)
		if err != nil {
			return nil
		}
		names = messagingTargetNames(data.Rows)
	case guidedDBHealth:
		data, err := mcptools.ReadDBHealth(rctx, s.mcpDeps(), from, to, 0)
		if err != nil {
			return nil
		}
		names = dbTargetNames(data.Rows)
	}
	if b, err := json.Marshal(names); err == nil {
		_ = s.cache.Set(ctx, key, b, depTargetCacheTTL)
	}
	return names
}

// messagingTargetNames — SAF: destination adları (tekil, sıra korunur).
func messagingTargetNames(rows []mcptools.MessagingHealthRow) []string {
	var out []string
	seen := map[string]bool{}
	for _, r := range rows {
		if r.Destination != "" && !seen[r.Destination] {
			seen[r.Destination] = true
			out = append(out, r.Destination)
		}
	}
	return out
}

// dbTargetNames — SAF: DB adları ve instance'lar (tekil). "default" DB adı
// bir ad değil, sürücünün boş değeri: katalogda yer almaz.
func dbTargetNames(rows []mcptools.DBHealthRow) []string {
	var out []string
	seen := map[string]bool{}
	add := func(n string) {
		if n != "" && n != "default" && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	for _, r := range rows {
		add(r.DBName)
		add(r.Instance)
	}
	return out
}

// dbNameTargets — SAF: metin taramasının DB adayları — yalnız DB ADLARI.
// Instance adları çoğu kez sistemin genel adıdır ("oracle", "postgres"); metinde
// geçmeleri belirli bir DB'yi anmak değildir (servis slotunda ise dbTargetNames).
func dbNameTargets(rows []mcptools.DBHealthRow) []string {
	var out []string
	seen := map[string]bool{}
	for _, r := range rows {
		if r.DBName != "" && r.DBName != "default" && !seen[r.DBName] {
			seen[r.DBName] = true
			out = append(out, r.DBName)
		}
	}
	return out
}

// depTargetInText — SAF: soruda katalogdaki bir adın TAM jeton olarak geçmesi
// (harfe duyarsız; Türkçe ek kesme işaretinden sonra atılır: "x.y'inde" → x.y).
// Tek ad eşleşirse o, hiç ya da birden çok farklı ad eşleşirse "".
func depTargetInText(question string, names []string) string {
	if len(names) == 0 {
		return ""
	}
	toks := map[string]bool{}
	for _, f := range strings.FieldsFunc(question, func(r rune) bool {
		return !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == '_' || r == '-' || r == '\'' || r == '’' || r == '/')
	}) {
		if k := strings.IndexAny(f, "'’"); k >= 0 {
			f = f[:k]
		}
		f = strings.Trim(f, ".-_/")
		if f != "" {
			toks[strings.ToLower(f)] = true
		}
	}
	found := ""
	for _, n := range names {
		if !toks[strings.ToLower(n)] {
			continue
		}
		if found != "" && !strings.EqualFold(found, n) {
			return ""
		}
		found = n
	}
	return found
}

// depTargetFirstTR — SAF: router yolunda soruda anılan hedefin ayrıntısı önce,
// filo kırılımı aynen arkasında (filo görünümü hiçbir zaman düşmez).
func depTargetFirstTR(targetEv, fleetEv string) string {
	return "SORUDA ANILAN HEDEF (önce bunu anlat):\n" + targetEv + "\nTÜM SERVİSLER GÖRÜNÜMÜ (bağlam):\n" + fleetEv
}

// truncDBHealth — SAF: tam okuma → gösterim kesimi (ReadDBHealth limit kuralı).
func truncDBHealth(d mcptools.DBHealthData, n int) mcptools.DBHealthData {
	if n > 0 && len(d.Rows) > n {
		d.Rows, d.Truncated = d.Rows[:n], true
	}
	return d
}

// truncMessagingHealth — SAF: truncDBHealth ikizi.
func truncMessagingHealth(d mcptools.MessagingHealthData, n int) mcptools.MessagingHealthData {
	if n > 0 && len(d.Rows) > n {
		d.Rows, d.Truncated = d.Rows[:n], true
	}
	return d
}

// messagingTargetRows — SAF: destination'ın satırları (sistem/cluster başına).
func messagingTargetRows(rows []mcptools.MessagingHealthRow, target string) []mcptools.MessagingHealthRow {
	var out []mcptools.MessagingHealthRow
	for _, r := range rows {
		if strings.EqualFold(r.Destination, target) {
			out = append(out, r)
		}
	}
	return out
}

// dbTargetRows — SAF: DB adı ya da instance'ı hedefe eşit satırlar.
func dbTargetRows(rows []mcptools.DBHealthRow, target string) []mcptools.DBHealthRow {
	var out []mcptools.DBHealthRow
	for _, r := range rows {
		if strings.EqualFold(r.DBName, target) || strings.EqualFold(r.Instance, target) {
			out = append(out, r)
		}
	}
	return out
}

// messagingSpanLagNoteTR — span'ler kuyruk derinliği taşımaz; tüketim p95'i
// işleme süresidir. Lag yalnız Kafka istemci metriğinden okunur.
const messagingSpanLagNoteTR = "Not: span'lerden consumer lag (bekleyen mesaj sayısı) ölçülemez; tüketim p95'i mesajı İŞLEME süresidir, kuyrukta bekleme değil. Lag yalnız aşağıdaki Kafka istemci metriğinden gelir.\n"

// renderMessagingTargetEvidenceTR — SAF: tek destination'ın kanıtı.
func renderMessagingTargetEvidenceTR(rows []mcptools.MessagingHealthRow, lag *mcptools.MessagingLag, target string, rangeS int64) (string, string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "Mesajlaşma — destination %s, son %s.\n", target, fmtAgoTR(rangeS))
	if len(rows) == 0 {
		fmt.Fprintf(&b, "Pencerede %s için messaging span'i görülmedi (üretim de tüketim de yok).\n", target)
		return b.String(), "messaging MV (destination boş)", nil
	}
	for _, m := range rows {
		fmt.Fprintf(&b, "- %s/%s · %s · %d mesaj-span (üretim %d, tüketim %d) · hata %%%.2f (üretim %d, tüketim %d)",
			m.System, m.Cluster, m.Destination, m.Calls, m.ProduceCalls, m.ConsumeCalls, m.ErrorRatePct, m.ProduceErrors, m.ConsumeErrors)
		if m.ProduceP95Ms > 0 {
			fmt.Fprintf(&b, " · üretim p95 %.1fms", m.ProduceP95Ms)
		}
		if m.ConsumeP95Ms > 0 {
			fmt.Fprintf(&b, " · tüketim p95 %.1fms", m.ConsumeP95Ms)
		}
		fmt.Fprintf(&b, " · genel p95 %.1fms", m.P95Ms)
		if len(m.Callers) > 0 {
			fmt.Fprintf(&b, " · dokunan servisler: %s", strings.Join(m.Callers, ", "))
		}
		b.WriteString("\n")
	}
	b.WriteString(messagingSpanLagNoteTR)
	switch {
	case lag == nil:
		b.WriteString("Consumer lag: okunmadı — bir lag sayısı SÖYLEME.\n")
	case len(lag.Rows) > 0:
		b.WriteString("Consumer lag (Kafka istemci metriği, kayıt):\n")
		for _, l := range lag.Rows {
			fmt.Fprintf(&b, "- %s · %s · son %.0f · en yüksek %.0f\n", l.Service, l.Topic, l.Last, l.Max)
		}
	default:
		fmt.Fprintf(&b, "Consumer lag: %s — bir lag sayısı SÖYLEME; bunu açıkça yaz.\n", lag.Status)
	}
	return b.String(), fmt.Sprintf("messaging MV (destination %s, %s)", target, fmtAgoTR(rangeS)), nil
}

// renderDBTargetEvidenceTR — SAF: tek DB'nin (ad ya da instance) kanıtı.
func renderDBTargetEvidenceTR(rows []mcptools.DBHealthRow, target string, rangeS int64) (string, string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "Veritabanı — %s, son %s.\n", target, fmtAgoTR(rangeS))
	if len(rows) == 0 {
		fmt.Fprintf(&b, "Pencerede %s için DB çağrısı görülmedi.\n", target)
		return b.String(), "db_summary_5m (hedef boş)", nil
	}
	for _, d := range rows {
		name := d.System + "/" + d.Instance
		if d.DBName != "" && d.DBName != "default" {
			name += "·" + d.DBName
		}
		fmt.Fprintf(&b, "- %s · %d çağrı · %d hata (%%%.2f) · avg %.1fms · p50 %.1fms · p95 %.1fms · p99 %.1fms\n",
			name, d.Calls, d.Errors, d.ErrorRatePct, d.AvgMs, d.P50Ms, d.P95Ms, d.P99Ms)
	}
	return b.String(), fmt.Sprintf("db_summary_5m MV (%s, %s)", target, fmtAgoTR(rangeS)), nil
}
