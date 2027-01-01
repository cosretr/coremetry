package api

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/mcptools"
)

// copilot_deps.go — bağımlılık sağlığı bundle'ları (v0.9.420, CoSRE
// fikir #5): "hangi db yavaş?", "kafka lag nasıl?". İkisi de MV-destekli
// tek okuma (db_summary_5m ailesi / messaging MV'leri) — spans taraması
// yok. Servisli soruda not düşülür (kırılımlar global; servis-özel detay
// Databases/Messaging sayfasında).
//
// v0.9.1147 (AI Faz 3.4, D6) — OKUMA BURADAN ÇIKTI. Aynı iki okuma artık
// mcptools'un ortak katmanında yaşıyor (ReadDBHealth / ReadMessagingHealth)
// ve get_db_health / get_messaging_health tool'ları da oradan besleniyor.
// Bu dosyada kalan iş TEK: yapısal veriyi Türkçe kanıt metnine çevirmek.
// Bölüm şöyle:
//
//	bundle  = adım çipi + ortak okuma + renderer  (Server metodu)
//	renderer = SAF fonksiyon (veri → metin)       (tablo testli, byte-pinli)
//
// Metin BİLEREK bayt-bayt eskisi: guided cevap kalitesi bu bloklara
// göre kalibre edildi. Tek ekleme, okuma STORE TAVANINA dayandığında
// düşen ek not — eski hâl 200 destination'lık tavanı "tam 200 var" gibi
// gösteriyordu (v0.9.813'ün ısırdığı sınıf) ve bayrak zaten elimizdeydi.

// guidedDepRows — kanıt bloğunda gösterilen satır sayısı. Okuma kesilmeden
// yapılır (soruda anılan hedef tüm satırlardan bulunur); kesme GÖSTERİMİN
// kararı (truncDBHealth / truncMessagingHealth).
const guidedDepRows = 10

// guidedDepSlowest — p95 kısayolunda kaç ad anılır.
const guidedDepSlowest = 3

func (s *Server) guidedDBHealthBundle(ctx context.Context, emit func(string, any), service, target, question string, from, to time.Time, rangeS int64) (string, string, error) {
	nDB := emitGuidedStep(emit, "db_summary", "")
	// v0.9.821 — çağıran listesi ve receiver keşfi bu bundle'a hiç
	// girmiyor (aşağıda yalnız sayaç/quantile okunuyor), o yüzden HAFİF
	// ikiz: dört katalog probu + dört metric_points taraması + bir tam
	// çağıran taraması boşuna ödenmiyor. (v0.9.1147: aynı hafif çağrı
	// artık ReadDBHealth'in içinde — zarfın RowsCapped bayrağı bonus.)
	// Okuma kesilmeden yapılır (aynı sorgu; kesme gösterimin kararı): soruda
	// anılan DB tüm satırlardan bulunur (chat_dep_target.go).
	data, err := mcptools.ReadDBHealth(ctx, s.mcpDeps(), from, to, 0)
	if err != nil {
		emitGuidedStepResult(emit, nDB, "db_summary", "", err)
		return "", "", err
	}
	// QA 2026-12-19 (d3) — "DB X'i kim çağırıyor / hangisi en yavaş": hedefin
	// çağıranları kenar gecikmesiyle tek MV okumasından (chat_db_callers.go).
	cev, csrc, cok, cnote := s.guidedDBCallersEvidence(ctx, data, target, question, from, to, rangeS)
	if cok {
		emitGuidedStepResult(emit, nDB, "db_summary", cev, nil)
		return cev, csrc, nil
	}
	var ev, src string
	var rerr error
	switch {
	case target != "": // sınıflandırıcı hedefi adıyla verdi: yalnız o hedef
		ev, src, rerr = renderDBTargetEvidenceTR(dbTargetRows(data.Rows, target), target, rangeS)
		ev += s.guidedDBErrorsEvidence(ctx, data.Rows, target, from, to)
	default:
		ev, src, rerr = renderDBHealthEvidenceTR(truncDBHealth(data, guidedDepRows), service, rangeS)
		// Router yolu: metindeki katalog adı filo görünümünü DÜŞÜRMEZ; hedefin
		// ayrıntısı önce, filo kırılımı arkasında (genel adlar da güvenli).
		if t := depTargetInText(question, dbNameTargets(data.Rows)); t != "" && service == "" {
			tev, tsrc, _ := renderDBTargetEvidenceTR(dbTargetRows(data.Rows, t), t, rangeS)
			tev += s.guidedDBErrorsEvidence(ctx, data.Rows, t, from, to)
			ev, src = depTargetFirstTR(tev, ev), tsrc+" + "+src
		}
	}
	ev = cnote + ev // hedef bulunamadı + katalog tavanlı: sessiz düşüş yok
	emitGuidedStepResult(emit, nDB, "db_summary", ev, rerr)
	return ev, src, rerr
}

// guidedDBErrorsEvidence — hedef TEK veritabanıysa hata sayısı, kıyas ve
// kırılım (get_db_health{database} ile aynı okuma ve metin). Birden çok eşte ya
// da hedef hatasızken "" (satırın kendisi yeter); okunamazsa bunu yazar.
func (s *Server) guidedDBErrorsEvidence(ctx context.Context, rows []mcptools.DBHealthRow, target string, from, to time.Time) string {
	m := mcptools.MatchDBTargets(rows, target)
	if len(m) != 1 || s.store == nil {
		return ""
	}
	sum, err := s.store.GetDatabaseErrorSummary(ctx, m[0].System, m[0].Instance, m[0].DBName, from, to)
	if err != nil {
		return "Hata kırılımı okunamadı (hata olmadığı anlamına gelmez).\n"
	}
	return localizeToolISOClocks(mcptools.RenderDBTargetHealthTR(sum), v2Loc(ctx))
}

// renderDBHealthEvidenceTR — SAF. (kanıt metni, kaynak) döndürür; hata
// dönüşü imza uyumu içindir (bundle'lar üçlü döner) ve daima nil.
func renderDBHealthEvidenceTR(data mcptools.DBHealthData, service string, rangeS int64) (string, string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "Veritabanı kırılımı — son %s, tüm servisler.\n", fmtAgoTR(rangeS))
	if service != "" {
		fmt.Fprintf(&b, "Not: soru %s servisini anıyor; bu kırılım TÜM çağıranları kapsar — servis-özel detay Databases sayfasında.\n", service)
	}
	if len(data.Rows) == 0 {
		b.WriteString("Pencerede DB çağrısı görülmedi (db.system'li span yok).\n")
		return b.String(), "db_summary_5m (boş)", nil
	}
	// En yoğun N — hacim bağlamı; ardından p95'e göre en yavaş 3 ayrıca işaretlenir.
	if data.Truncated {
		fmt.Fprintf(&b, "(%d instance'tan en yoğun %d'u)\n", data.Total, len(data.Rows))
	}
	for _, d := range data.Rows {
		name := d.System + "/" + d.Instance
		if d.DBName != "" && d.DBName != "default" {
			name += "·" + d.DBName
		}
		fmt.Fprintf(&b, "- %s · %d çağrı · hata %%%.2f · avg %.1fms · p95 %.1fms\n",
			name, d.Calls, d.ErrorRatePct, d.AvgMs, d.P95Ms)
	}
	if slow := mcptools.DBHealthSlowestByP95(data.Rows, guidedDepSlowest); len(slow) > 0 {
		b.WriteString("p95'e göre en yavaşlar: ")
		for i, d := range slow {
			if i > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%s/%s (%.1fms)", d.System, d.Instance, d.P95Ms)
		}
		b.WriteString("\n")
	}
	if data.StoreCapped {
		fmt.Fprintf(&b, "Not: DB satır okuması tavana (%d) dayandı — liste EKSİK olabilir, sayılar alt sınırdır.\n", data.StoreRowLimit)
	}
	return b.String(), fmt.Sprintf("db_summary_5m MV (%d instance, %s)", data.Total, fmtAgoTR(rangeS)), nil
}

func (s *Server) guidedMessagingBundle(ctx context.Context, emit func(string, any), service, target, question string, from, to time.Time, rangeS int64) (string, string, error) {
	nMsg := emitGuidedStep(emit, "messaging_summary", "")
	// v0.9.813 — GetMessaging artık zarf döndürüyor (RowsCapped ilanı
	// için); copilot bağlamı satırların kendisini istiyor. v0.9.1147 —
	// zarfı ortak katman açıyor ve bayrağı BURAYA da taşıyor. Okuma kesilmeden
	// (aynı sorgu): soruda anılan destination tüm satırlardan bulunur.
	data, err := mcptools.ReadMessagingHealth(ctx, s.mcpDeps(), from, to, 0)
	if err != nil {
		emitGuidedStepResult(emit, nMsg, "messaging_summary", "", err)
		return "", "", err
	}
	fromText := false
	if target == "" && service == "" { // router yolu: metindeki katalog adı
		target, fromText = depTargetInText(question, messagingTargetNames(data.Rows)), true
	}
	var tev, tsrc string
	if target != "" { // destination satırları + o destination'ın consumer lag'i
		rows := messagingTargetRows(data.Rows, target)
		var lag *mcptools.MessagingLag
		if len(rows) > 0 {
			lag = mcptools.ReadDestinationLag(ctx, s.mcpDeps(), rows, target, from, to)
		}
		tev, tsrc, _ = renderMessagingTargetEvidenceTR(rows, lag, target, rangeS)
	}
	var ev, src string
	var rerr error
	switch {
	case target != "" && !fromText: // sınıflandırıcı hedefi adıyla verdi: yalnız o hedef
		ev, src = tev, tsrc
	default:
		ev, src, rerr = renderMessagingEvidenceTR(truncMessagingHealth(data, guidedDepRows), service, rangeS)
		if target != "" { // router yolu filo görünümünü DÜŞÜRMEZ: hedef önce
			ev, src = depTargetFirstTR(tev, ev), tsrc+" + "+src
		}
	}
	emitGuidedStepResult(emit, nMsg, "messaging_summary", ev, rerr)
	return ev, src, rerr
}

// messagingEvidenceLagNoteTR — v0.10.2457: bu kırılım lag okumaz; lag
// yalnız VictoriaMetrics Kafka istemci metriğinden (messaging_flow /
// get_messaging_health), yoksa ölçülmüyor.
const messagingEvidenceLagNoteTR = "Not: consumer lag bu kırılımda yok — Kafka lag metriği VictoriaMetrics'te varsa messaging_flow verir, yoksa ölçülmüyor; yüksek avg/p95 consumer tarafındaki işleme süresidir.\n"

// renderMessagingEvidenceTR — SAF (bkz. renderDBHealthEvidenceTR).
func renderMessagingEvidenceTR(data mcptools.MessagingHealthData, service string, rangeS int64) (string, string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "Mesajlaşma kırılımı — son %s, tüm servisler.\n", fmtAgoTR(rangeS))
	if service != "" {
		fmt.Fprintf(&b, "Not: soru %s servisini anıyor; bu kırılım TÜM üretici/tüketicileri kapsar — servis-özel detay Messaging sayfasında.\n", service)
	}
	if len(data.Rows) == 0 {
		b.WriteString("Pencerede messaging çağrısı görülmedi (messaging.system'li span yok).\n")
		return b.String(), "messaging MV (boş)", nil
	}
	if data.Truncated {
		fmt.Fprintf(&b, "(%d destination'dan en yoğun %d'u)\n", data.Total, len(data.Rows))
	}
	for _, m := range data.Rows {
		fmt.Fprintf(&b, "- %s/%s · %s · %d mesaj-span · hata %%%.2f · avg %.1fms · p95 %.1fms\n",
			m.System, m.Cluster, m.Destination, m.Calls, m.ErrorRatePct, m.AvgMs, m.P95Ms)
	}
	if data.StoreCapped {
		fmt.Fprintf(&b, "Not: destination okuması tavana (%d) dayandı — liste EKSİK olabilir, sayılar alt sınırdır.\n", data.StoreRowLimit)
	}
	b.WriteString(messagingEvidenceLagNoteTR)
	return b.String(), fmt.Sprintf("messaging MV (%d destination, %s)", data.Total, fmtAgoTR(rangeS)), nil
}
