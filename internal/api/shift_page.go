package api

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
)

// shift_page.go — /shift vardiya özeti yüzeyinin backend'i (v0.9.1071,
// Faz 3.2; mockup operatör-onaylı: üç tablo + tek ✨, liste-üstü KPI
// yok). Vardiya devri bugün 4 sayfa gezilerek yapılıyordu; buradaki tek
// GET üç bloğu birden verir. Tüm okumalar bounded state/MV okumaları —
// spans taraması yok. Pencere RUNG'LU (8h/12h/24h): değer cache
// anahtarına girer, serbest pencere kardinaliteyi patlatırdı (v0.8.270).

// shiftWindows — izinli pencereler (sunucu tek otorite; UI seg'i buna
// birebir).
var shiftWindows = map[string]time.Duration{
	"8h":  8 * time.Hour,
	"12h": 12 * time.Hour,
	"24h": 24 * time.Hour,
}

// shiftWindow — rung çözümü (saf). Bilinmeyen/boş → 12h varsayılan.
func shiftWindow(raw string) (string, time.Duration) {
	if d, ok := shiftWindows[raw]; ok {
		return raw, d
	}
	return "12h", shiftWindows["12h"]
}

// shiftChangeCap — vardiya değişim gruplarının her birinin gösterim tavanı.
const shiftChangeCap = 10

// shiftChangeGroups — v0.10.1090 (saf). "En çok kötüleşen" tablosu yönsüz
// skorla sıralı ilk 10'u basıyordu; hatası %76.8 → %0'a inen servis
// "kötüleşen" diye listeleniyordu (v0.10.1063'ün kök-neden manşetindeki
// hatanın vardiya yüzü). Yön scoreChangedService'in Direction'ı:
//   - worse → Worsened
//   - lost  → Lost ("trafik kesildi" — ne iyileşme ne kötüleşme, ayrı olay)
//   - better / quieter → Improved ("iyileşen / trafiği azalan")
//   - unknown / boş → HİÇBİR grup: yönü okunamayan satıra iki başlıktan
//     birini yapıştırmak yalan olurdu (NaN delta; pratikte çok seyrek).
//
// Girdi sırası (skor desc) grup içinde korunur; tavan grup başına.
func shiftChangeGroups(cs []chstore.ChangedService, limit int) (worse, lost, improved []chstore.ChangedService) {
	worse, lost, improved = []chstore.ChangedService{}, []chstore.ChangedService{}, []chstore.ChangedService{}
	add := func(dst []chstore.ChangedService, c chstore.ChangedService) []chstore.ChangedService {
		if len(dst) >= limit {
			return dst
		}
		return append(dst, c)
	}
	for _, c := range cs {
		switch c.Direction {
		case chstore.ChangeWorse:
			worse = add(worse, c)
		case chstore.ChangeLost:
			lost = add(lost, c)
		case chstore.ChangeBetter, chstore.ChangeQuieter:
			improved = add(improved, c)
		}
	}
	return worse, lost, improved
}

// ShiftSummary — GET /api/shift cevabı.
type ShiftSummary struct {
	WindowSec int64 `json:"windowSec"`
	FromNs    int64 `json:"fromNs"`
	ToNs      int64 `json:"toNs"`
	// Problems — pencerede AÇILAN + pencerede ÇÖZÜLEN problemler
	// (öncelik + deploy + kök-neden özeti enriched). Kapananlar da
	// listede: "gece ne kendi kendine düzeldi" sorusu vardiyanın yarısı.
	Problems []chstore.Problem `json:"problems"`
	// Worsened — pencere vs önceki eş-boy pencere RED kıyası
	// (CorrelatedChangesMV; en fazla 10). v0.10.1090: YALNIZ
	// Direction == worse; trafiği kesilenler Lost'ta, iyileşen /
	// sakinleşenler Improved'da (shiftChangeGroups). Eskiden yönsüz skor
	// sırasıyla hepsi "kötüleşen" başlığı altındaydı.
	Worsened []chstore.ChangedService `json:"worsened"`
	Lost     []chstore.ChangedService `json:"lost"`
	Improved []chstore.ChangedService `json:"improved"`
	// NewExceptions — first_seen pencerede olan gruplar (en fazla 20;
	// kesme truncated ile İFŞA edilir).
	NewExceptions      []chstore.ExceptionGroup `json:"newExceptions"`
	NewExceptionsTotal int                      `json:"newExceptionsTotal"`
	// ProblemsTotal (v0.9.1073) — kesme İFŞASI: canlı doğrulama üç
	// pencerede de problems=100 (cap) yakaladı; sessiz kesme "hepsini
	// gördüm" diye okunur (no-silent-caps).
	ProblemsTotal int `json:"problemsTotal"`
	// Failed — okunamayan bölümler: "problems" | "changes" | "exceptions".
	// Boş liste yalnız bölüm burada yoksa "yok" demektir.
	Failed []string `json:"failed,omitempty"`
}

// shiftSections — getShiftSummary'nin okuma sayısı: hepsi düşerse uç hata döner.
const shiftSections = 3

// getShiftSummary — GET /api/shift?w=8h|12h|24h. Viewer-görünür salt
// okuma; 60s cache (rung'lu anahtar — operatörler pencereyi paylaşır).
func (s *Server) getShiftSummary(w http.ResponseWriter, r *http.Request) {
	rung, dur := shiftWindow(r.URL.Query().Get("w"))
	key := "shift:w=" + rung
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		to := time.Now()
		from := to.Add(-dur)
		out := ShiftSummary{
			WindowSec:     int64(dur.Seconds()),
			FromNs:        from.UnixNano(),
			ToNs:          to.UnixNano(),
			Problems:      []chstore.Problem{},
			Worsened:      []chstore.ChangedService{},
			Lost:          []chstore.ChangedService{},
			Improved:      []chstore.ChangedService{},
			NewExceptions: []chstore.ExceptionGroup{},
		}

		fails := newReadFailures("shift")

		// 1. Pencere problemleri — guided bundle'ın aynı okuması.
		probs, err := s.store.ListProblemWindowEvents(ctx, "", from, to)
		if !fails.note("problems", err) {
			probs = s.enrichProblemsForRead(ctx, probs)
			sort.SliceStable(probs, func(i, j int) bool { return probs[i].StartedAt > probs[j].StartedAt })
			out.ProblemsTotal = len(probs)
			if len(probs) > 100 {
				probs = probs[:100]
			}
			out.Problems = probs
		}

		// 2. Değişenler — baseline = önceki eş-boy pencere (at=from).
		// v0.10.1090 — 50'lik havuz (aynı sorgu, tavan Go'da), YÖNE göre
		// gruplanır, tavan grup başına SONRA: yönsüz skorla ilk 10'u
		// iyileşenler doldurup gerçek kötüleşeni kesmesin.
		cs, err := s.store.GetCorrelatedChangesMVTop(ctx, from, int(dur.Seconds()), int(dur.Seconds()), chstore.ChangedServicesMarkPool)
		if !fails.note("changes", err) {
			out.Worsened, out.Lost, out.Improved = shiftChangeGroups(cs, shiftChangeCap)
		}

		// 3. Pencerede doğan exception grupları. first_seen filtresi
		// SQL'de yok (bilinen sınır) — aktif-pencere ön-süzgeci + Go'da
		// first_seen; kesme dürüstçe ifşa.
		groups, err := s.store.ListExceptionGroups(ctx, chstore.ExceptionGroupFilter{
			ActiveFromNs: from.UnixNano(), ActiveToNs: to.UnixNano(),
			Sort: "first_seen", Dir: "desc", Limit: 200,
		})
		if !fails.note("exceptions", err) {
			var born []chstore.ExceptionGroup
			for _, g := range groups {
				if g.FirstSeen >= from.UnixNano() {
					born = append(born, g)
				}
			}
			sort.SliceStable(born, func(i, j int) bool { return born[i].Occurrences > born[j].Occurrences })
			out.NewExceptionsTotal = len(born)
			if len(born) > 20 {
				born = born[:20]
			}
			out.NewExceptions = born
		}
		out.Failed = fails.list()
		if len(out.Failed) == shiftSections {
			return nil, err // hiçbir bölüm okunamadı: boş vardiya sayfası değil, hata
		}
		return fails.wrap(out), nil
	})
}

// explainShift — POST /api/copilot/explain-shift?w=… Tek-atış vardiya
// anlatımı: guided'ın hazır kanıt paketi (v0.9.416) + odaklı sistem
// prompt'u. FAB'a doğru cümleyi yazma şartı kalkıyor — sayfadaki ✨
// düğmesi buraya gelir. copilotExplain sarmalayıcısı /ai atıfını yazar.
func (s *Server) explainShift(w http.ResponseWriter, r *http.Request) {
	// 503 ön-kapısı ROUTE'ta: requireCopilot (ai_routes.go, v0.9.1118).
	rung, dur := shiftWindow(r.URL.Query().Get("w"))
	to := time.Now()
	from := to.Add(-dur)
	evidence, _, err := s.guidedShiftSummaryBundle(r.Context(), func(string, any) {}, "", from, to, int64(dur.Seconds()), decodeExplainOptions(r).location()) // v0.10.758 — tarayıcı dilimi (explainInit) > sunucu varsayılanı
	if err != nil {
		writeErr(w, fmt.Errorf("shift bundle: %w", err))
		return
	}
	r, xid := withExchange(r)
	out, err := s.copilotExplain(r, copilot.SystemPromptShiftSummary(), evidence)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, map[string]any{"explanation": out, "exchangeId": xid, "window": rung})
}
