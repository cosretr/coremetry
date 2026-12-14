package ml

// svc_error_source.go — svc_error_rate'in spanmetrics kolu.
//
// Operatör raporu (2026-12-15, prod): bir Java BFF servisinde ~10 dk'lık
// patlama — saatte ~2,1K trace'in ~700'ü hatalı ("Read timed out"), ortalama
// gecikme 1,7 s — Problem açmadı. Neden: svc_error_rate oranı yalnız servisin
// İLK RED ailesinden (HTTP sunucu histogramı, 5xx) okuyordu; downstream'i zaman
// aşımına düşen ama 200 / 4xx dönen (ya da 5xx'i histograma yazılmayan) servis
// dedektöre ~%0 görünür. Aynı servisin giriş span'leri (SERVER | CONSUMER)
// collector spanmetrics connector'ında STATUS_CODE_ERROR sayılır — bu sayım
// ÖRNEKLEMEDEN ÖNCE yapılır (kuyruk örneklemesi şişirmesi yok).
//
// KURAL: dakika başına iki kol, her kol KENDİ 5 dk mevsimsel tabanıyla aynı
// etki kuralından (impactFailureRate, 3/5 dk, ≥ 10 istek/dk) geçer:
//   - birincil: servisin ilk ailesi (bugünkü yol; HTTP 5xx / gRPC durum kodu);
//   - spanmetrics: connector giriş-span hata oranı — YALNIZ kovayı başka bir
//     aile aldığında ayrı seride (`*|svc_sm_count`, `*|svc_sm_err_ratio`);
//     servisin tek ailesi spanmetrics ise birincil kol zaten odur.
// İkisinden İHLAL EDEN ve gözlenen oranı DAHA YÜKSEK olan olayı sürer (aynı
// olay kimliği, aynı `anomaly-auto:svc:<servis>` Problem satırı, aynı yoklama).
// Kol başına ayrı taban: el-ile-yakalanan istisnaları giriş span'inde ERROR
// yazan servisin kalıcı yüksek spanmetrics oranı HTTP tabanıyla kıyaslanmaz.
// Kanıtta `errSource` (http5xx | grpcStatus | spanmetrics) olayı süren kolu söyler.
//
// SORGU: EK SORGU YOK. spanmetrics ailesi keşfedildiyse 5 dk anlık ve 1 dk
// aralık sorguları zaten aile döngüsünde atılıyor (svcImpactFetch); bugüne
// dek satırları "ilk aile kazanır" kuralıyla düşüyordu. Yeni: ml_series'e
// servis başına en çok 2 ek satır / kova (kardinalite ≤ 4 × servis).
// Taban geçmiş doldurma (baseline_backfill.go) aynı svcAgg.emit'i kullanır.

import (
	"strings"

	"github.com/cilcenk/coremetry/internal/anomaly"
	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	// svcMeasureSMCount / svcMeasureSMRatio — spanmetrics kolunun servis serisi.
	svcMeasureSMCount = "svc_sm_count"
	svcMeasureSMRatio = "svc_sm_err_ratio"
	// errSourceKey — olay kanıtında oranı süren kol.
	errSourceKey         = "errSource"
	errSourceSpanmetrics = "spanmetrics"
	errSourceHTTP        = "http5xx"
	errSourceGRPC        = "grpcStatus"
	spanmetricsFamilyID  = "spanmetrics"
)

// smFamIdx — spanmetrics ailesinin pin sırası (yoksa −1).
var smFamIdx = func() int {
	for i, p := range anomaly.REDFamilyPins() {
		if p.ID == spanmetricsFamilyID {
			return i
		}
	}
	return -1
}()

// errSourceOf — SAF: aile sırası → kanıt etiketi.
func errSourceOf(famIdx int) string {
	pins := anomaly.REDFamilyPins()
	if famIdx < 0 || famIdx >= len(pins) {
		return ""
	}
	switch id := pins[famIdx].ID; {
	case id == spanmetricsFamilyID:
		return errSourceSpanmetrics
	case strings.HasPrefix(id, "grpc"):
		return errSourceGRPC
	default:
		return errSourceHTTP
	}
}

// svcSMSamples — servisin spanmetrics kolu örnekleri; kol bu pencerede hiç
// yoksa ok=false (karar bugünküyle aynı kalır).
func svcSMSamples(minute map[string]map[int64]float64, svc string, end int64) ([]impactSample, bool) {
	if len(minute[chstore.MLSeriesKey(svc, tracePart(svcRoute, svcMeasureSMCount))]) == 0 {
		return nil, false
	}
	return svcImpactSamplesOf(minute, svc, svcMeasureSMCount, svcMeasureSMRatio, end), true
}

// svcErrPickAlt — SAF: spanmetrics kolu olayı mı sürer? Kol olay yazıyorsa ve
// birincil yazmıyorsa ya da kolun gözlenen oranı daha yüksekse.
func svcErrPickAlt(prim, alt svcImpactVerdict) bool {
	if !alt.Emit {
		return false
	}
	return !prim.Emit || alt.Observed > prim.Observed
}

// svcErrAltDriven — SAF: olayı spanmetrics kolu mu sürdü (kanıttaki ölçü).
func svcErrAltDriven(ev chstore.MLEvent) bool {
	return ev.Detector == detSvcErrorRate && evStr(evidenceMap(ev.Evidence), "measure") == svcMeasureSMRatio
}
