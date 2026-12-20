package logstore

// es_severity.go — ES seviye çözümü (operatör ölçümü 2026-12-20, prod Kibana
// ES|QL, app-* üzerinde ~25k log/sn, 183 takım):
//   - seviye beş yerde: `level`, `Level`, `log.level`, `LogLevel` (metin) ve
//     sayısal `level_value` (Java logback ölçeği: 40000 ERROR … 5000 TRACE);
//   - birçok takımda seviye alanı HİÇ yok; Java uygulamalarında hata işareti
//     boş olmayan üst düzey `throwable` dizgesi (ERROR sayan takım 22 → 78);
//   - logların ~%20'si açılmamış: tüm JSON kaydı `message` içinde dizge
//     (düzeltme log hattının işi) — bunlar "hata yok" değil "seviye bilinmiyor".
//     Açılmamış gövdede throwable regex / wildcard ile ARANMAZ (prod hacminde
//     pahalı); kapsam notu bunları söyler.
//
// Operatör kararı (2026-12-20): ayar girmeden çalışsın. Bu yüzden prod
// biçimleri YERLEŞİK varsayılan: `Level` / `LogLevel` metin adayları,
// `level_value` logback ölçekli sayısal yoklama, `throwable` hata işareti.
// Alan bir indekste yoksa ES'te hiçbir şey eşlemez (hatasız) — varsayılanlar
// o kurulumlarda zararsız. Üç ayar (logstore_es blob'u `fields` nesnesi) yalnız
// EK / geçersiz kılma: severityFields (ek metin alanları), severityNumScale
// (yapılandırılmış SeverityNo'nun ölçeği), errorMarkerFields (ek işaret
// alanları; "-" yerleşik `throwable`'ı kapatır).
//
// Tüm yüzeyler (şerit histogramı, "yalnız hatalar" araması, takım son-log
// kontrolü, CoSRE log araçları, briefing log kalemi) severitySpecFor →
// severityBandClause / severityMinBandClause üzerinden AYNI tanımı kullanır;
// yüzey başına kopya yok.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"

	"github.com/elastic/go-elasticsearch/v8/esapi"
)

// Sayısal seviye ölçekleri.
const (
	SeverityScaleOTel    = "otel"
	SeverityScaleLogback = "logback"
	SeverityScaleSyslog  = "syslog"

	// SeverityFieldsMax — severityFields ayarında en çok ek metin alanı.
	SeverityFieldsMax = 8
	// ErrorMarkerFieldsMax — errorMarkerFields ayarında en çok ek alan.
	ErrorMarkerFieldsMax = 4

	// UnknownSeverityNoteThreshold — kapsamdaki logların bu payı ya da
	// fazlası seviyesizse "hata logu yok" denmez (CoSRE notu, briefing).
	UnknownSeverityNoteThreshold = 0.5

	// severityCoverageTimeout — kapsam okumasının yumuşak ES zaman aşımı.
	severityCoverageTimeout = "3s"
	// severityCoverageTerminateAfter — shard başına belge tavanı (oran
	// için yeterli; tam tarama değil).
	severityCoverageTerminateAfter = 50000
)

// defaultSeverityTextFields — yapılandırılmış SeverityTx'ten SONRA yoklanan
// yerleşik metin alanları. `Level` / `LogLevel` prod biçimi (2026-12-20);
// ES alan adları büyük-küçük harf duyarlı, o yüzden ayrı ayrı.
var defaultSeverityTextFields = []string{"level", "log.level", "severity_text", "severity", "Level", "LogLevel"}

// severityNumProbe — bir sayısal seviye alanı ve ölçeği.
type severityNumProbe struct {
	Field string
	Scale string
}

// builtinSeverityNumProbes — yapılandırılmış SeverityNo'ya EK yerleşik
// sayısal yoklamalar (prod: logback `level_value`).
var builtinSeverityNumProbes = []severityNumProbe{{Field: "level_value", Scale: SeverityScaleLogback}}

// defaultErrorMarkerFields — boş olmayan değeri belgeyi ERROR yapan yerleşik
// alanlar (prod: Java `throwable`).
var defaultErrorMarkerFields = []string{"throwable"}

// sevNumRange — bir bandın sayısal aralığı; Open* tarafı sınırsız.
type sevNumRange struct {
	Gte, Lte         int
	OpenGte, OpenLte bool
}

func sevRange(lo, hi int) sevNumRange { return sevNumRange{Gte: lo, Lte: hi} }
func sevAtLeast(lo int) sevNumRange   { return sevNumRange{Gte: lo, OpenLte: true} }
func sevAtMost(hi int) sevNumRange    { return sevNumRange{Lte: hi, OpenGte: true} }

// severityNumScales — ÖLÇEK × BANT tek tablo (SAF). Bandı olmayan ölçek
// (syslog TRACE) o bant için sayısal yan tümce üretmez.
//   - otel: severity_number 1–24 (ERROR 17–24 … TRACE 1–4).
//   - logback: ERROR ≥40000, WARN 30000–39999, INFO 20000–29999,
//     DEBUG 10000–19999, TRACE <10000.
//   - syslog: 0–3 ERROR (emerg/alert/crit/err), 4 WARN, 5–6 INFO, 7 DEBUG.
var severityNumScales = map[string]map[string]sevNumRange{
	SeverityScaleOTel: {
		"ERROR": sevRange(17, 24), "WARN": sevRange(13, 16), "INFO": sevRange(9, 12),
		"DEBUG": sevRange(5, 8), "TRACE": sevRange(1, 4),
	},
	SeverityScaleLogback: {
		"ERROR": sevAtLeast(40000), "WARN": sevRange(30000, 39999), "INFO": sevRange(20000, 29999),
		"DEBUG": sevRange(10000, 19999), "TRACE": sevAtMost(9999),
	},
	SeverityScaleSyslog: {
		"ERROR": sevRange(0, 3), "WARN": sevRange(4, 4), "INFO": sevRange(5, 6), "DEBUG": sevRange(7, 7),
	},
}

// NormalizeSeverityScale — SAF: ayar değeri → kanonik ölçek. Boş = "" (otel
// demek; saklanan biçim boş kalır). Bilinmeyen değer hata (400).
func NormalizeSeverityScale(raw string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return "", nil
	}
	if _, ok := severityNumScales[v]; !ok {
		return "", fmt.Errorf("severityNumScale must be one of: otel, logback, syslog (got %q)", raw)
	}
	return v, nil
}

// severityScaleOf — boş / geçersiz → otel.
func severityScaleOf(raw string) string {
	if v, err := NormalizeSeverityScale(raw); err == nil && v != "" {
		return v
	}
	return SeverityScaleOTel
}

// severityNumRangeClause — SAF: bir aralığın ES range yan tümcesi.
func severityNumRangeClause(field string, r sevNumRange) map[string]any {
	b := map[string]any{}
	if !r.OpenGte {
		b["gte"] = r.Gte
	}
	if !r.OpenLte {
		b["lte"] = r.Lte
	}
	return map[string]any{"range": map[string]any{field: b}}
}

// severityBandOfNumber — SAF: ölçekte sayının bandı ("" = hiçbiri).
func severityBandOfNumber(scale string, n int) string {
	for _, b := range severityBands {
		r, ok := severityNumScales[scale][b.Name]
		if !ok {
			continue
		}
		if (r.OpenGte || n >= r.Gte) && (r.OpenLte || n <= r.Lte) {
			return b.Name
		}
	}
	return ""
}

// parseFieldList — SAF: virgüllü alan yolu listesi (ParseTeamFields'in
// doğrulaması). allowDash: tek başına "-" öğesi geçerli ve dash=true döner
// ("yerleşikleri kapat"). `.keyword` soneki atılır (iki biçim zaten sorulur).
func parseFieldList(raw, kind string, max int, allowDash bool) (out []string, dash bool, err error) {
	seen := map[string]bool{}
	for _, part := range strings.Split(raw, ",") {
		f := strings.TrimSuffix(strings.TrimSpace(part), ".keyword")
		if f == "" {
			continue
		}
		if allowDash && f == "-" {
			dash = true
			continue
		}
		if len(f) > 256 {
			return nil, false, fmt.Errorf("%s field %q is too long", kind, f[:32]+"…")
		}
		for _, r := range f {
			if unicode.IsSpace(r) || strings.ContainsRune(`*?"':\()[]{}<>!^~/|&=+`, r) {
				return nil, false, fmt.Errorf("%s field %q: a document field path only (no spaces, wildcards or query syntax)", kind, f)
			}
		}
		if seen[f] {
			continue
		}
		seen[f] = true
		out = append(out, f)
	}
	if len(out) > max {
		return nil, false, fmt.Errorf("at most %d %s fields (comma-separated), got %d", max, kind, len(out))
	}
	return out, dash, nil
}

// ParseSeverityFields — SAF: severityFields ayarı → ek metin seviye alanları
// (yerleşik adaylara EKLENİR). Boş → nil, nil.
func ParseSeverityFields(raw string) ([]string, error) {
	out, _, err := parseFieldList(raw, "severity", SeverityFieldsMax, false)
	return out, err
}

// ParseErrorMarkerFields — SAF: errorMarkerFields ayarı → ek işaret alanları;
// noDefaults = listede "-" var (yerleşik `throwable` kapalı).
func ParseErrorMarkerFields(raw string) (fields []string, noDefaults bool, err error) {
	return parseFieldList(raw, "error marker", ErrorMarkerFieldsMax, true)
}

// CanonicalErrorMarkerFields — SAF: saklanan kanonik biçim ("-" önce).
func CanonicalErrorMarkerFields(raw string) (string, error) {
	f, dash, err := ParseErrorMarkerFields(raw)
	if err != nil {
		return "", err
	}
	if dash {
		f = append([]string{"-"}, f...)
	}
	return strings.Join(f, ","), nil
}

// resolveErrorMarkers — SAF: yerleşik (dash yoksa) + ek, tekil. Geçersiz
// metin (env'den gelmiş olabilir) yalnız yerleşikleri bırakır.
func resolveErrorMarkers(raw string) []string {
	extra, dash, err := ParseErrorMarkerFields(raw)
	if err != nil {
		extra, dash = nil, false
	}
	var out []string
	seen := map[string]bool{}
	add := func(f string) {
		if f != "" && !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	if !dash {
		for _, f := range defaultErrorMarkerFields {
			add(f)
		}
	}
	for _, f := range extra {
		add(f)
	}
	return out
}

// resolveSeverityNumProbes — SAF: yapılandırılmış SeverityNo (kendi ölçeğiyle)
// önce, sonra yerleşik yoklamalar (aynı alan yapılandırılmışsa atlanır —
// operatörün ölçeği kazanır).
func resolveSeverityNumProbes(severityNo, scale string) []severityNumProbe {
	var out []severityNumProbe
	if severityNo != "" {
		out = append(out, severityNumProbe{Field: severityNo, Scale: severityScaleOf(scale)})
	}
	for _, p := range builtinSeverityNumProbes {
		if p.Field != severityNo {
			out = append(out, p)
		}
	}
	return out
}

// severitySpec — bir bandın ES yan tümcesini kuran her şey.
type severitySpec struct {
	TextFields []string           // keyword adayları, iki yazım (çıplak + .keyword)
	Nums       []severityNumProbe // sayısal yoklamalar (alan × ölçek)
	Markers    []string           // ERROR işaret alanları (boş olmayan değer)
	Body       string             // gövde alanı ("" = gövde JSON'u aranmaz)
}

// severitySpecFor — SAF: alan haritası → spec. Ayarlar boşken yerleşik prod
// biçimleri devrede (dosya başlığı).
func severitySpecFor(m ESFieldMap) severitySpec {
	extra, err := ParseSeverityFields(m.SeverityFields)
	if err != nil {
		extra = nil
	}
	return severitySpec{
		TextFields: severityCandidateKeywordFields(m.SeverityTx, extra...),
		Nums:       resolveSeverityNumProbes(m.SeverityNo, m.SeverityNumScale),
		Markers:    resolveErrorMarkers(m.ErrorMarkerFields),
		Body:       m.Body,
	}
}

// errorMarkerClause — SAF: alan VAR ve boş dizge DEĞİL. İki eşleme biçimi:
// metin+keyword alt-alanında "" keyword'de eşler; düz keyword'de çıplak alan
// eşler; metin alanında "" terimi hiçbir şey eşlemez (zararsız). Nesne
// eşlemeli alan (throwable: {…}) exists ile yakalanır.
func errorMarkerClause(field string) map[string]any {
	return map[string]any{"bool": map[string]any{
		"filter": []any{map[string]any{"exists": map[string]any{"field": field}}},
		"must_not": []any{
			map[string]any{"term": map[string]any{field + ".keyword": ""}},
			map[string]any{"term": map[string]any{field: ""}},
		},
	}}
}

// severityKnownClause — SAF: herhangi bir banda düşen belge (bantların OR'u).
func severityKnownClause(sp severitySpec) map[string]any {
	should := make([]any, 0, len(severityBands))
	for _, b := range severityBands {
		should = append(should, severityBandClause(b, sp))
	}
	return map[string]any{"bool": map[string]any{"should": should, "minimum_should_match": 1}}
}

// buildSeverityCoverageBody — SAF: kapsamdaki bilinen / bilinmeyen seviye
// sayımı. Maliyet bekçileri: size 0, track_total_hits false, yumuşak timeout,
// shard başına terminate_after; iki filter agg (önbelleklenebilir).
func buildSeverityCoverageBody(query any, sp severitySpec) map[string]any {
	known := severityKnownClause(sp)
	return map[string]any{
		"size":             0,
		"query":            query,
		"track_total_hits": false,
		"timeout":          severityCoverageTimeout,
		"terminate_after":  severityCoverageTerminateAfter,
		"aggs": map[string]any{
			"known":   map[string]any{"filter": known},
			"unknown": map[string]any{"filter": map[string]any{"bool": map[string]any{"must_not": []any{known}}}},
		},
	}
}

// SeverityCoverage — kapsamda seviyesi çözülemeyen logların payı.
type SeverityCoverage struct {
	Total   int64   `json:"total"`
	Unknown int64   `json:"unknown"`
	Share   float64 `json:"share"` // Unknown / Total; Total 0 → 0
	Partial bool    `json:"partial,omitempty"`
}

// SeverityCoverageReader — isteğe bağlı yetenek (ES). CoSRE araçları tür
// onayıyla sorar; yeteneği olmayan backend "bilinmiyor" sayılır.
type SeverityCoverageReader interface {
	SeverityCoverage(ctx context.Context, f Filter) (SeverityCoverage, error)
}

// ErrSeverityCoverageUnsupported — backend kapsam okumasını desteklemiyor (CH).
var ErrSeverityCoverageUnsupported = errors.New("severity coverage: backend does not support it")

// SeverityCoverage — ES: f'in kapsamı (seviye süzgeci HARİÇ) için tek sınırlı
// _search (buildSeverityCoverageBody).
func (s *ESStore) SeverityCoverage(ctx context.Context, f Filter) (SeverityCoverage, error) {
	f.SeverityMin, f.SeverityByBand, f.Limit = 0, false, 0
	f, _ = s.applyEnvResolution(ctx, f)
	f.From, f.To = clampWindow(f.From, f.To)
	body, err := json.Marshal(buildSeverityCoverageBody(s.buildQuery(f), severitySpecFor(s.fields)))
	if err != nil {
		return SeverityCoverage{}, err
	}
	idx := s.queryIndices(ctx, f)
	tru := true
	req := esapi.SearchRequest{
		Index: idx, Body: bytes.NewReader(body),
		AllowNoIndices: &tru, IgnoreUnavailable: &tru, RequestCache: &tru,
	}
	res, err := req.Do(ctx, s.cli)
	if err != nil {
		return SeverityCoverage{}, s.recordQueryError("severity coverage", idx, body, 0, fmt.Errorf("ES severity coverage: %w", err))
	}
	defer res.Body.Close()
	if res.IsError() {
		return SeverityCoverage{}, s.recordQueryError("severity coverage", idx, body, res.StatusCode,
			parseESError("severity coverage", res, s.cfg.Index))
	}
	var raw struct {
		esSearchEnvelope
		Aggregations struct {
			Known struct {
				DocCount int64 `json:"doc_count"`
			} `json:"known"`
			Unknown struct {
				DocCount int64 `json:"doc_count"`
			} `json:"unknown"`
		} `json:"aggregations"`
	}
	if err := json.NewDecoder(res.Body).Decode(&raw); err != nil {
		return SeverityCoverage{}, fmt.Errorf("decode ES severity coverage: %w", err)
	}
	c := NewSeverityCoverage(raw.Aggregations.Known.DocCount+raw.Aggregations.Unknown.DocCount, raw.Aggregations.Unknown.DocCount)
	c.Partial = raw.partial()
	return c, nil
}

// SeverityCoverage — canlı backend'e iletim; yetenek yoksa ErrSeverityCoverageUnsupported.
func (s *Switchable) SeverityCoverage(ctx context.Context, f Filter) (SeverityCoverage, error) {
	if r, ok := s.Current().(SeverityCoverageReader); ok {
		return r.SeverityCoverage(ctx, f)
	}
	return SeverityCoverage{}, ErrSeverityCoverageUnsupported
}

// NewSeverityCoverage — SAF: toplam + bilinmeyen → pay.
func NewSeverityCoverage(total, unknown int64) SeverityCoverage {
	c := SeverityCoverage{Total: total, Unknown: unknown}
	if total > 0 {
		c.Share = float64(unknown) / float64(total)
	}
	return c
}

// UnknownSeverityShare — SAF: severity histogramı serilerinden OTHER /
// toplam (pencere boyunca). Seri yoksa 0, 0.
// ES OTHER serisi payı zaten taşıyorsa (gerçek toplama göre) o kazanır.
func UnknownSeverityShare(series []LogSeries) (share float64, total int64) {
	var other int64
	stamped := -1.0
	for _, s := range series {
		if s.Name == "OTHER" && s.UnknownSeverityShare > 0 {
			stamped = s.UnknownSeverityShare
		}
		for _, p := range s.Points {
			total += p.V
			if s.Name == "OTHER" {
				other += p.V
			}
		}
	}
	if stamped >= 0 {
		return stamped, total
	}
	return NewSeverityCoverage(total, other).Share, total
}

// RoundShare — SAF: iki ondalık (tel biçimi).
func RoundShare(v float64) float64 { return math.Round(v*100) / 100 }

// UnknownSeverityNoteTR — SAF: "hata logu yok" denecekken kapsamın en az
// UnknownSeverityNoteThreshold'u seviyesizse modelin "hata yok" dememesi için
// düz Türkçe not; eşik altında "". CoSRE log araçlarının TEK metin kaynağı.
func UnknownSeverityNoteTR(share float64) string {
	if share < UnknownSeverityNoteThreshold {
		return ""
	}
	return "bu kapsamdaki logların %" + strconv.Itoa(int(math.Round(share*100))) +
		"'inde seviye bilgisi yok; hata logu sayılamıyor — log hattında seviye alanı ya da JSON açma eksik olabilir. \"Hata yok\" DEME."
}

// severityTextFallback — SAF: satırda metin seviyesi yokken sayısal
// yoklamalar (ölçeğiyle band adı) ve hata işaretleri (→ "ERROR"); histogram
// bantlarıyla aynı tanım, satır rozeti bantla çelişmesin.
func severityTextFallback(src map[string]any, sp severitySpec) string {
	for _, p := range sp.Nums {
		v := strings.TrimSpace(readPath(src, p.Field))
		if v == "" {
			continue
		}
		n, err := strconv.ParseFloat(v, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			continue
		}
		if b := severityBandOfNumber(p.Scale, int(n)); b != "" {
			return b
		}
	}
	for _, m := range sp.Markers {
		if strings.TrimSpace(readPath(src, m)) != "" {
			return "ERROR"
		}
	}
	return ""
}
