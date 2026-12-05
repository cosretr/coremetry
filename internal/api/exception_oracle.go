package api

// exception_oracle.go — v0.10.1092 (operatör: "Oracle hataları Exceptions
// gibi görünsün, hatta Exceptions altında da olabilir.") — api.go BÜYÜMEZ.
//
// Oracle hata tablosu grupları (`ora:` parmak izi, internal/oracle/exgroups.go)
// exception_groups'ta yaşar; bu dosya onların Exceptions yüzeyindeki
// ekleridir:
//
//   - oraclePriorityAt — Oracle grubunun öncelik kuralı (span merdiveninden
//     AYRI; aşağıda). exceptionPriority önce buraya yönlendirir.
//   - SetOracleGroupStats — main.go'nun enjekte ettiği istatistik kaynağı
//     (oracle.GroupStatsCache: kaynak başına TTL'li blob — saatlik toplamlar,
//     kırılım, kapanmış dakika gecikmesi). Öncelik /inbox'ta, Exceptions'ta ve
//     bildirimcide AYNI kaynaktan: "17 dk önce durdu" denmez, saatler aynı.
//   - annotateOracleGroups — liste satırına kaynak adı + kanal kırılımı +
//     etkilenen servisler + saatlik toplamlar.
//   - normalizeOracleFacet — ?oracle=only|exclude (Exceptions "Oracle" çipi).
//     Varsayılan (param yok) Oracle gruplarını İÇERİR.
//   - GET /api/exception-groups/{fp}/oracle — detay paneli (kırılım; Oracle
//     grubu değilse 404). Rol kapısı YOK: liste satırı her role görünür.

import (
	"fmt"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/oracle"
)

func init() { registerRoutesExtra("exception-oracle", (*Server).registerExceptionOracleRoutes) }

func (s *Server) registerExceptionOracleRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/exception-groups/{fp}/oracle", s.getExceptionGroupOracle)
}

const (
	// oracleInfoTopChannels / oracleInfoTopServices — satıra giden kırılım boyu.
	oracleInfoTopChannels = 6
	oracleInfoTopServices = 3
	// oracleP2MinLastHour — Oracle grubunun P2 tabanı (son 1 sa).
	oracleP2MinLastHour = 100
	// oracleBurstFactor — patlama: son 1 sa ≥ bu kat × olağan saat (yoksa önceki 1 sa).
	oracleBurstFactor = 3
	// oracleTypicalMinHours — olağan saatin kullanılması için gereken en az
	// bilinen geçmiş saat; altında önceki 1 sa ile karşılaştırılır.
	oracleTypicalMinHours = 6
)

// OracleGroupStatsFn — main.go enjekte eder (oracle.GroupStatsCache.Stats).
type OracleGroupStatsFn func(g chstore.ExceptionGroup) (oracle.GroupStats, bool)

var oracleStatsFn atomic.Pointer[OracleGroupStatsFn]

// SetOracleGroupStats — boot'ta bir kez (her rolde; bildirimci de buradan okur).
func SetOracleGroupStats(f OracleGroupStatsFn) { oracleStatsFn.Store(&f) }

// oracleGroupStats — kaynak yoksa / enjekte edilmemişse ok=false.
func oracleGroupStats(g chstore.ExceptionGroup) (oracle.GroupStats, bool) {
	if p := oracleStatsFn.Load(); p != nil && *p != nil {
		return (*p)(g)
	}
	return oracle.GroupStats{}, false
}

// oracleHourCounts — Oracle öncelik kuralının saatlik girdileri
// (oracle.GroupStats'tan; oracleHoursFrom).
type oracleHourCounts struct {
	Last, Prev uint64 // son 1 sa / önceki 1 sa
	// Typical — olağan saat: son saat HARİÇ önceki 24 saatin saatlik
	// toplamlarının medyanı (oracle.TypicalHour); Known bilinen saat sayısı.
	Typical uint64
	Known   int
}

// oracleHoursFrom — SAF: istatistik → öncelik girdisi (liste, Exceptions ve
// bildirimci exceptionPriority üzerinden AYNI girdiyi görür).
func oracleHoursFrom(st oracle.GroupStats) oracleHourCounts {
	return oracleHourCounts{Last: st.LastHour, Prev: st.PrevHour, Typical: st.TypicalHour, Known: st.TypicalKnown}
}

// oracleBurstRef — SAF: patlama karşılaştırmasının referans saati. ≥
// oracleTypicalMinHours bilinen saatte olağan saat, yoksa önceki 1 sa
// (typical=false: geçiş dönemi / yeni kaynak / kesinti sonrası).
func oracleBurstRef(h oracleHourCounts) (ref uint64, typical bool) {
	if h.Known >= oracleTypicalMinHours {
		return h.Typical, true
	}
	return h.Prev, false
}

// oraclePriorityAt — SAF: Oracle grubunun önceliği. Operatör yönlendirmesi
// (koordinatör kararı, v0.10.1092): "az ama gerçek P1". Oracle grupları span
// merdiveninin YAPIŞKAN hacim P1'inden ve regressed "açıldıktan sonra ≥N" P1'inden
// MUAF — durgun bir akışın ömür toplamı birkaç saatte her eşiği geçer, grup
// kalıcı P1 olurdu ("kazanılmış P1 düşmez" ilkesinden bilinçli sapma; DECISIONS).
//
// Tarihçe: v0.10.1092 P1 = son 1 sa ≥ 5000 VE (≥ 3 × önceki 1 sa ya da yeni
// grup). v0.10.1803 (operatör 2026-11-05: "30'dan fazla hata olursa P1
// olsun") P1 = son 1 sa > eşik tek başına; patlama / yeni yalnız gerekçeydi.
// Sonuç: 4 Ekim'den beri sabit hızla akan gruplar 62 gün P1 kaldı. Operatör
// 2026-12-05 kararıyla 2026-11-05 talimatı geri alındı: P1 ani artış da ister.
//
//	P1  son 1 sa > oracleP1MinOccurrences (varsayılan 30) VE (patlama ya da
//	    yeni grup — ilk görülme P1 penceresinde). Patlama = son 1 sa ≥ 3 ×
//	    olağan saat (önceki 24 saatin medyanı; < 6 bilinen saatte önceki 1 sa).
//	    Olağan saat 0 iken eşiği aşan her saat patlamadır. Referans 24 sa:
//	    yalnız "önceki saat" ile 10 → 1000/sa sıçrayan olay bir saat sonra
//	    hâlâ 1000'de akarken P2'ye düşerdi.
//	P2  son 1 sa > eşik ama patlama da yeni de değil: "süregelen akış";
//	    grup hızlanınca yeniden P1.
//	P2  son 1 sa ≥ 100 VE (taze — son görülme P1 penceresinde — ya da regressed)
//	    (eşik ≥ 100 seçildiğinde erişilir)
//	P3  "sürekli akış (<etiket>)"
//
// now: kapanmış dakika gecikmesi kadar geriye çekilmiş "şimdi" (çağıran).
// label: v0.10.1108 — grubun kullanıcıya görünen adı (branding
// oracleGroupLabel, varsayılan "Teknik hata"; operatör: "Oracle yazıyor onun
// yerine … Teknik Hata"). Gerekçe metni Exceptions/Inbox P rozetinin ipucu.
func oraclePriorityAt(g chstore.ExceptionGroup, cfg chstore.ExceptionTriageConfig, now time.Time, h oracleHourCounts, label string) (string, string) {
	prio, reason, _ := oraclePriorityAtMsg(g, cfg, now, h, label)
	return prio, reason
}

// oraclePriorityAtMsg — oraclePriorityAt'ın çekirdeği; gerekçenin YANINDA
// metin anahtarı (v0.10.2300 S3). label branding metni → ham argüman.
func oraclePriorityAtMsg(g chstore.ExceptionGroup, cfg chstore.ExceptionTriageConfig, now time.Time, h oracleHourCounts, label string) (string, string, *chstore.StdMsg) {
	cfg = chstore.NormalizeExceptionTriage(cfg)
	thr := uint64(cfg.OracleP1MinOccurrences)
	win := cfg.P1Window()
	fresh := time.Duration(now.UnixNano()-g.LastSeen) <= win
	isNew := time.Duration(now.UnixNano()-g.FirstSeen) <= win
	last, prev := fmtThousands(h.Last), fmtThousands(h.Prev)
	if h.Last > thr {
		ref, typical := oracleBurstRef(h)
		refS, thrS := fmtThousands(ref), fmtThousands(thr)
		switch {
		case h.Last >= oracleBurstFactor*ref && typical:
			return "P1", fmt.Sprintf("%s patlaması: son 1 sa %s > eşik %s (olağan saat %s, ≥%d×)", label, last, thrS, refS, oracleBurstFactor),
				chstore.NewStdMsg("prio.ora.burstTyp", "label", label, "last", last, "thr", thrS, "typ", refS, "f", fmt.Sprintf("%d", oracleBurstFactor))
		case h.Last >= oracleBurstFactor*ref:
			return "P1", fmt.Sprintf("%s patlaması: son 1 sa %s > eşik %s (önceki 1 sa %s, ≥%d×)", label, last, thrS, prev, oracleBurstFactor),
				chstore.NewStdMsg("prio.ora.burst", "label", label, "last", last, "thr", thrS, "prev", prev, "f", fmt.Sprintf("%d", oracleBurstFactor))
		case isNew:
			return "P1", fmt.Sprintf("yeni %s grubu: son 1 sa %s > eşik %s", label, last, thrS),
				chstore.NewStdMsg("prio.ora.new", "label", label, "last", last, "thr", thrS)
		case typical:
			return "P2", fmt.Sprintf("%s: süregelen akış · son 1 sa %s > eşik %s, olağan saat %s", label, last, thrS, refS),
				chstore.NewStdMsg("prio.ora.ongoing", "label", label, "last", last, "thr", thrS, "typ", refS)
		}
		return "P2", fmt.Sprintf("%s: süregelen akış · son 1 sa %s > eşik %s, önceki 1 sa %s", label, last, thrS, prev),
			chstore.NewStdMsg("prio.ora.ongoingPrev", "label", label, "last", last, "thr", thrS, "prev", prev)
	}
	if h.Last >= oracleP2MinLastHour && (fresh || exceptionIsRegressed(g.State)) {
		if exceptionIsRegressed(g.State) {
			return "P2", fmt.Sprintf("regressed · son 1 sa %s", last), chstore.NewStdMsg("prio.ora.regressed", "last", last)
		}
		return "P2", fmt.Sprintf("son 1 sa %s (önceki 1 sa %s)", last, prev), chstore.NewStdMsg("prio.ora.p2", "last", last, "prev", prev)
	}
	return "P3", fmt.Sprintf("sürekli akış (%s) · son 1 sa %s", label, last), chstore.NewStdMsg("prio.ora.steady", "label", label, "last", last)
}

// normalizeOracleFacet — SAF: yalnız "only" / "exclude"; gerisi "" (ikisi de).
func normalizeOracleFacet(v string) string {
	switch v {
	case "only", "exclude":
		return v
	}
	return ""
}

// oracleGroupInfoFrom — SAF: istatistik → satır bilgisi.
func oracleGroupInfoFrom(g chstore.ExceptionGroup, st oracle.GroupStats, known bool, topServices int) *chstore.OracleGroupInfo {
	info := &chstore.OracleGroupInfo{
		SourceID: st.Source.ID, SourceName: st.Source.Name, Code: g.Type, Operation: g.Message,
		Channels: []chstore.OracleNamedNum{}, Services: []chstore.OracleNamedNum{}, Known: known,
	}
	if !known {
		return info
	}
	info.LagSec = int64(st.Lag / time.Second)
	info.LastHour, info.PrevHour = st.LastHour, st.PrevHour
	b := st.Breakdown
	if b == nil {
		return info
	}
	for i, e := range oracle.SortedBreakdown(b.Channels) {
		if i >= oracleInfoTopChannels {
			break
		}
		info.Channels = append(info.Channels, chstore.OracleNamedNum{Name: e.Name, Count: e.Count})
	}
	svcs := oracle.SortedBreakdown(b.Services)
	info.ServiceCount = len(svcs)
	for i, e := range svcs {
		if topServices > 0 && i >= topServices {
			break
		}
		info.Services = append(info.Services, chstore.OracleNamedNum{Name: e.Name, Count: e.Count})
	}
	return info
}

// annotateOracleGroups — `ora:` satırlarına Oracle bilgisi (enjekte edilen
// istatistik önbelleğinden; kaynak başına TTL'de bir blob okuması). Kaynak
// bulunamazsa (silinmiş) satır yine bilgi alır, Known=false.
func (s *Server) annotateOracleGroups(items []chstore.ExceptionGroup) []chstore.ExceptionGroup {
	for i := range items {
		g := items[i]
		if !chstore.IsOracleGroup(g.Fingerprint) {
			continue
		}
		st, ok := oracleGroupStats(g)
		items[i].Oracle = oracleGroupInfoFrom(g, st, ok, oracleInfoTopServices)
	}
	return items
}

// getExceptionGroupOracle — detay paneli: tüm servis kırılımı (blob zaten
// ≤ 12), kanal kırılımı, kaynak, saatlik toplamlar. Oracle grubu değil / grup
// yok → 404. Önbelleksiz (grup satırı tek okuma; blob TTL'li önbellekte).
func (s *Server) getExceptionGroupOracle(w http.ResponseWriter, r *http.Request) {
	fp := r.PathValue("fp")
	if !chstore.IsOracleGroup(fp) {
		http.Error(w, `{"error":"not an oracle exception group"}`, http.StatusNotFound)
		return
	}
	g, err := s.store.GetExceptionGroup(r.Context(), fp)
	if err != nil {
		writeErr(w, err)
		return
	}
	if g == nil {
		http.Error(w, `{"error":"exception group not found"}`, http.StatusNotFound)
		return
	}
	st, ok := oracleGroupStats(*g)
	writeJSON(w, oracleGroupInfoFrom(*g, st, ok, 0))
}
