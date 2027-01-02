package mcptools

// db_target_health.go — get_db_health'in TEK veritabanı hâli (`database`
// argümanı). Operatör 2027-01-01: "{db} veritabanının durumu nedir, bir sorun
// var mı?" sorusuna sayfa 1.400 hata gösterirken CoSRE "ölçüm tarafında temiz"
// dedi.
//
// Kök neden: aracın yalnız filo satırı vardı (çağrı / hata / gecikme); hangi
// hata, hangi servis, hangi trace ve "bu normal mi" sorularının karşılığı
// yoktu. Model hatayı top_errors contains=<db adı> ile aradı; veritabanının
// adı hata mesajında geçmediği için arama boş döndü.
//
// Yeni araç yerine argüman: küçük modelin araç listesi büyümez, "veritabanı
// sağlığı" tek adreste kalır ve sayfanın bağlamdaki kimliği (`oracle://ora-1/
// SEPET`) olduğu gibi geçirilir. Kanıtı sunucu yazar (hüküm + cümle hazır);
// modelin sayıları birleştirmesi gerekmez.
//
// Okuma: chstore.GetDatabaseErrorSummary (sayfanın kendi okuyucuları).

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/healthverdict"
)

const (
	dbTargetTopErrors     = 5
	dbTargetTopCallers    = 5
	dbTargetSampleRunes   = 200
	dbTargetMaxCandidates = 10
	// dbTargetMinBaseCalls — kıyas penceresinde bu kadar çağrı yoksa oranı
	// kıyaslanmaz.
	dbTargetMinBaseCalls = 100
	// dbTargetRatio — "yüksek" için oran katı; dbTargetMinExtra — ve beklenenden
	// en az bu kadar fazla hata.
	dbTargetRatio    = 1.5
	dbTargetMinExtra = 10
)

// DBTarget — bir veritabanının kimliği. DBName "" = o instance'ın hepsi.
type DBTarget struct{ System, Instance, DBName string }

// String — sayfa bağlamının biçimi (frontend databaseTarget aynası).
func (t DBTarget) String() string {
	s := t.System + "://" + t.Instance
	if t.DBName != "" {
		s += "/" + t.DBName
	}
	return s
}

// ParseDBTarget — SAF: `<sistem>://<instance>[/<db>]`. ok=false: kimlik eksik
// (düz ad ya da instance `*`), katalogda aranmalı.
func ParseDBTarget(raw string) (DBTarget, bool) {
	sys, rest, has := strings.Cut(strings.TrimSpace(raw), "://")
	if !has || sys == "" || rest == "" {
		return DBTarget{}, false
	}
	t := DBTarget{System: sys, Instance: rest}
	if i := strings.LastIndex(rest, "/"); i >= 0 {
		t.Instance, t.DBName = rest[:i], rest[i+1:]
	}
	return t, t.Instance != "" && t.Instance != "*"
}

// dbTargetFromEntity — SAF: resolve_entity'nin verdiği ad (`sistem@instance`,
// başında `db:` olabilir) → `sistem://instance`. "@" katalogdaki bir sistemden
// sonra gelmiyorsa adın kendisindendir, dokunulmaz.
func dbTargetFromEntity(rows []DBHealthRow, raw string) string {
	sys, inst, ok := strings.Cut(strings.TrimPrefix(raw, "db:"), "@")
	if !ok || inst == "" || strings.Contains(raw, "://") {
		return raw
	}
	for _, r := range rows {
		if strings.EqualFold(r.System, sys) {
			return sys + "://" + inst
		}
	}
	return raw
}

// MatchDBTargets — SAF: metnin katalogdaki karşılıkları (harfe duyarsız, tam
// ad). Düz ad DB adı ya da instance olabilir; instance adı o instance'ın bütün
// DB'lerini TEK hedefte toplar.
func MatchDBTargets(rows []DBHealthRow, raw string) []DBTarget {
	raw = dbTargetFromEntity(rows, strings.TrimSpace(raw))
	sys, rest, has := strings.Cut(raw, "://")
	if !has {
		sys, rest = "", raw
	}
	rest = strings.Trim(strings.TrimPrefix(rest, "*"), "/ ")
	if rest == "" {
		return nil
	}
	var out []DBTarget
	seen := map[DBTarget]bool{}
	for _, r := range rows {
		if sys != "" && !strings.EqualFold(sys, r.System) {
			continue
		}
		t := DBTarget{System: r.System, Instance: r.Instance, DBName: r.DBName}
		switch {
		case strings.EqualFold(rest, r.Instance):
			t.DBName = ""
		case strings.EqualFold(rest, r.DBName), strings.EqualFold(rest, r.Instance+"/"+r.DBName):
		default:
			continue
		}
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

// Hata hükümleri (kapalı küme).
const (
	DBErrNoCalls   = "no_calls"      // pencerede çağrı yok: sağlık söylenemez
	DBErrNone      = "no_errors"     // çağrı var, hata yok
	DBErrNormal    = "errors_normal" // hata var, kıyaslanan her dönemin düzeyinde
	DBErrHigher    = "errors_higher" // en az bir döneme göre yüksek
	DBErrLower     = "errors_lower"  // hata var, kıyaslanan her dönemden düşük
	DBErrNoCompare = "errors_no_baseline"
)

// dbBaselineTrend — SAF: oran kıyas dönemine göre +1 yüksek, -1 düşük, 0 aynı.
// ok=false: kıyaslanamaz (dönem okunmadı ya da çağrı az). Yüksek demek için hem
// oran katı hem beklenenden belirgin fazla hata gerekir: 2 hatadan 4'e çıkmak
// artış sayılmaz.
func dbBaselineTrend(s *chstore.DBErrorSummary, b *chstore.DBWindowStat) (int, bool) {
	if b == nil || b.Calls < dbTargetMinBaseCalls || s.Calls == 0 {
		return 0, false
	}
	expected := b.ErrorRatePct / 100 * float64(s.Calls)
	diff := float64(s.Errors) - expected
	margin := math.Max(dbTargetMinExtra, 3*math.Sqrt(expected+1))
	switch {
	case diff >= margin && s.ErrorRatePct >= dbTargetRatio*b.ErrorRatePct:
		return 1, true
	case -diff >= margin && s.ErrorRatePct*dbTargetRatio <= b.ErrorRatePct:
		return -1, true
	}
	return 0, true
}

// dbErrorVerdict — SAF: hüküm + Türkçe cümle.
func dbErrorVerdict(s *chstore.DBErrorSummary) (string, string) {
	switch {
	case s.Calls == 0:
		return DBErrNoCalls, "bu aralıkta bu veritabanına çağrı görülmedi; sağlıklı olduğu söylenemez."
	case s.Errors == 0:
		return DBErrNone, "bu aralıkta hatalı çağrı yok."
	}
	prior, okP := dbBaselineTrend(s, s.Prior)
	day, okD := dbBaselineTrend(s, s.DayAgo)
	switch {
	case !okP && !okD:
		return DBErrNoCompare, "hata var; her zamanki düzeyle kıyaslanamadı (önceki dönem okunamadı ya da çağrısı az)."
	case okP && prior > 0 && okD && day <= 0:
		return DBErrHigher, "hata oranı önceki pencereye göre yükseldi, ama dün aynı saatteki düzeyi aşmıyor."
	case okP && prior > 0:
		return DBErrHigher, "hata oranı normalin üstünde; bu pencerede yükseldi."
	case okD && day > 0 && okP:
		return DBErrHigher, "hata oranı dün aynı saate göre yüksek; önceki pencerede de bu düzeydeydi, yani artış daha önce başladı."
	case okD && day > 0:
		return DBErrHigher, "hata oranı dün aynı saate göre yüksek."
	case (!okP || prior < 0) && (!okD || day < 0):
		return DBErrLower, "hata var ama her zamankinden az."
	}
	return DBErrNormal, "hata var ama her zamanki düzeyde."
}

// Gecikme hükümleri (kapalı küme).
const (
	DBLatNormal    = "latency_normal"
	DBLatHigher    = "latency_higher"
	DBLatLower     = "latency_lower"
	DBLatNoCompare = "latency_no_baseline"
)

// dbLatencyTrend — SAF: p95 kıyas dönemine göre +1 yüksek, -1 düşük, 0 benzer.
func dbLatencyTrend(s *chstore.DBErrorSummary, b *chstore.DBWindowStat) (int, bool) {
	if b == nil || b.Calls < dbTargetMinBaseCalls || s.Calls < dbTargetMinBaseCalls || b.P95Ms <= 0 || s.P95Ms <= 0 {
		return 0, false
	}
	if math.Abs(s.P95Ms-b.P95Ms) < healthverdict.LatWarnDeltaMs { // 0,5 → 0,9 ms iki kat değil gürültüdür
		return 0, true
	}
	switch {
	case s.P95Ms >= dbTargetRatio*b.P95Ms:
		return 1, true
	case s.P95Ms*dbTargetRatio <= b.P95Ms:
		return -1, true
	}
	return 0, true
}

// dbLatencyVerdict — SAF: p95 hükmü + Türkçe cümle. "330'a 299, yavaşlamış"
// hükmünü model veriyordu; dün aynı saat 384 iken. İki kıyas ters düşüyorsa
// cümle ikisini de söyler.
func dbLatencyVerdict(s *chstore.DBErrorSummary) (string, string) {
	prior, okP := dbLatencyTrend(s, s.Prior)
	day, okD := dbLatencyTrend(s, s.DayAgo)
	if !okP && !okD {
		return DBLatNoCompare, "p95 kıyaslanamadı (kıyas dönemi okunamadı ya da çağrı az); yavaşladı ya da hızlandı denemez."
	}
	word := func(t int, base float64) string {
		if t == 0 && (s.P95Ms >= dbTargetRatio*base || s.P95Ms*dbTargetRatio <= base) {
			return "farkı " + dbMsTR(healthverdict.LatWarnDeltaMs) + " ms'den az, belirgin sayılmaz"
		}
		return map[int]string{1: "belirgin yüksek", -1: "belirgin düşük", 0: "benzer düzeyde"}[t]
	}
	var parts []string
	if okP {
		parts = append(parts, "önceki eşit pencereye göre "+word(prior, s.Prior.P95Ms)+" ("+dbMsTR(s.Prior.P95Ms)+" → "+dbMsTR(s.P95Ms)+" ms)")
	}
	if okD {
		parts = append(parts, "dün aynı saate göre "+word(day, s.DayAgo.P95Ms)+" ("+dbMsTR(s.DayAgo.P95Ms)+" → "+dbMsTR(s.P95Ms)+" ms)")
	}
	line := "p95 " + strings.Join(parts, ", ")
	switch {
	case okP && okD && (prior > 0) != (day > 0):
		line += "; iki kıyas ters düşüyor, ikisini de söyle"
	case okP && okD && s.P95Ms > s.Prior.P95Ms && s.P95Ms < s.DayAgo.P95Ms:
		line += "; küçük artış var ama dün aynı saatin altında, yavaşlama denemez"
	}
	switch {
	case prior > 0 || day > 0:
		return DBLatHigher, line + "."
	case prior < 0 || day < 0:
		return DBLatLower, line + "."
	}
	return DBLatNormal, line + "."
}

// DBTargetHealth — aracın tek veritabanı gövdesi. Evidence modele giden hazır
// kanıttır; sayı alanları adım satırı ve ekran için ayrıca durur.
type DBTargetHealth struct {
	AboutNetwork   string  `json:"about_network"` // filo listesiyle aynı not; "veritabanı mı ağ mı" sorusu buraya gelir
	Database       string  `json:"database"`
	WindowS        int     `json:"window_s"`
	FromISO        string  `json:"from_iso"`
	ToISO          string  `json:"to_iso"`
	Calls          uint64  `json:"calls"`
	Errors         uint64  `json:"errors"`
	ErrorRatePct   float64 `json:"error_rate_pct"`
	P95Ms          float64 `json:"p95_ms"`
	Verdict        string  `json:"verdict"`
	LatencyVerdict string  `json:"latency_verdict"`
	Evidence       string  `json:"evidence"`
}

// DBTargetHealthPayload — SAF: özet → gövde.
func DBTargetHealthPayload(s *chstore.DBErrorSummary, windowS int) DBTargetHealth {
	t := DBTarget{System: s.System, Instance: s.Instance, DBName: s.DBName}
	verdict, _ := dbErrorVerdict(s)
	latency, _ := dbLatencyVerdict(s)
	return DBTargetHealth{
		AboutNetwork: networkNotMeasuredNote,
		Database:     t.String(), WindowS: windowS, FromISO: dbISO(s.From), ToISO: dbISO(s.To),
		Calls: s.Calls, Errors: s.Errors, ErrorRatePct: mcpFloat(s.ErrorRatePct), P95Ms: mcpFloat(s.P95Ms),
		Verdict: verdict, LatencyVerdict: latency, Evidence: RenderDBTargetHealthTR(s),
	}
}

func dbISO(t time.Time) string { return t.UTC().Format("2006-01-02T15:04Z") }

// RenderDBTargetHealthTR — SAF: kanıt metni. Hata varsa İLK satır hata
// sayısıdır; okunamayan parça "okunamadı" yazar.
func RenderDBTargetHealthTR(s *chstore.DBErrorSummary) string {
	var b strings.Builder
	t := DBTarget{System: s.System, Instance: s.Instance, DBName: s.DBName}
	verdict, sentence := dbErrorVerdict(s)
	fmt.Fprintf(&b, "Veritabanı %s, okunan aralık %s – %s (5 dakikalık kovalar).\n", t, dbISO(s.From), dbISO(s.To))
	switch verdict {
	case DBErrNoCalls:
		b.WriteString("Sonuç: " + sentence + "\n")
		return b.String()
	case DBErrNone:
		fmt.Fprintf(&b, "%s çağrı, 0 hata.\n", trCount(s.Calls))
	default:
		fmt.Fprintf(&b, "HATA VAR: %s hatalı çağrı, %s çağrının %%%s'i.\n", trCount(s.Errors), trCount(s.Calls), dbPctTR(s.ErrorRatePct))
	}
	b.WriteString("Sonuç: " + sentence + "\n")
	fmt.Fprintf(&b, "Kıyas: önceki eşit pencerede %s; 24 saat önce aynı aralıkta %s.\n", dbBaseTR(s.Prior), dbBaseTR(s.DayAgo))
	if s.Errors > 0 {
		writeDBErrorBreakdownTR(&b, s)
	}
	fmt.Fprintf(&b, "Gecikme (çağıran taraftan): ortalama %s ms, p95 %s ms, p99 %s ms.\n", dbMsTR(s.AvgMs), dbMsTR(s.P95Ms), dbMsTR(s.P99Ms))
	_, latency := dbLatencyVerdict(s)
	b.WriteString("Gecikme hükmü (sunucu verdi, değiştirme): " + latency + "\n")
	if s.Errors > 0 {
		b.WriteString("Cevap kuralı: hata sayısını, oranı, kıyası, en sık hatayı ve en çok hata veren servisi söyle. Hata olduğu için \"hata yok\" ya da \"temiz\" yazma.\n")
	}
	return b.String()
}

func writeDBErrorBreakdownTR(b *strings.Builder, s *chstore.DBErrorSummary) {
	scope := ""
	if s.BreakdownFrom.After(s.From) {
		scope = fmt.Sprintf(" (yalnız %s – %s arası; uzun pencerede hata türleri son 1 saatten okunur)", dbISO(s.BreakdownFrom), dbISO(s.To))
	}
	switch {
	case s.Breakdown == nil:
		b.WriteString("Hata türleri okunamadı (hata olmadığı anlamına gelmez).\n")
	case len(s.Breakdown.Groups) == 0:
		if scope == "" { // sayaç hata gösteriyor, span kaydı yok: kayıt eksik, hata değil
			b.WriteString("Hata türleri: hatalı çağrıların span kaydı bulunamadı; tür ve örnek verilemiyor.\n")
		} else {
			b.WriteString("Hata türleri" + scope + ": bu bölümde hatalı çağrı kaydı yok, sayılan hatalar daha erken.\n")
		}
	default:
		b.WriteString("En sık hatalar" + scope + ":\n")
		for i, g := range s.Breakdown.Groups {
			if i == dbTargetTopErrors {
				fmt.Fprintf(b, "- ve %d hata türü daha.\n", len(s.Breakdown.Groups)-i)
				break
			}
			sig := g.Signature
			if sig == "" {
				sig = "mesajsız hata"
			}
			fmt.Fprintf(b, "%d. %s: %s kez, en çok %s servisinden.", i+1, sig, trCount(g.Count), g.TopService)
			if sample := clipDBSample(g.Sample); sample != "" && sample != sig {
				b.WriteString(" Mesaj: \"" + sample + "\".")
			}
			if g.SampleTraceID != "" {
				b.WriteString(" Örnek trace: " + g.SampleTraceID + ".")
			}
			b.WriteString("\n")
		}
	}
	switch {
	case s.CallersErr != nil:
		b.WriteString("Hata veren servisler okunamadı.\n")
	case len(s.Callers) > 0:
		parts := make([]string, 0, dbTargetTopCallers)
		for i, c := range s.Callers {
			if i == dbTargetTopCallers {
				break
			}
			parts = append(parts, fmt.Sprintf("%s %s", c.Service, trCount(c.Errors)))
		}
		line := "En çok hata veren servisler: " + strings.Join(parts, ", ")
		if more := len(s.Callers) - len(parts); more > 0 {
			line += fmt.Sprintf(" ve %d servis daha", more)
		}
		b.WriteString(line + ".\n")
	}
}

// clipDBSample — SAF: tek satır, tavanlı mesaj örneği (içerik aynen).
func clipDBSample(s string) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) > dbTargetSampleRunes {
		return string(r[:dbTargetSampleRunes]) + "…"
	}
	return string(r)
}

func dbBaseTR(b *chstore.DBWindowStat) string {
	switch {
	case b == nil:
		return "okunamadı"
	case b.Calls < dbTargetMinBaseCalls:
		return fmt.Sprintf("yalnız %d çağrı var, oran kıyaslanmaz", b.Calls)
	}
	out := fmt.Sprintf("%%%s (%s çağrı, %s hata", dbPctTR(b.ErrorRatePct), trCount(b.Calls), trCount(b.Errors))
	if b.P95Ms > 0 {
		out += ", p95 " + dbMsTR(b.P95Ms) + " ms"
	}
	return out + ")"
}

// dbPctTR — SAF: sıfır olmayan oran asla "0" görünmez.
func dbPctTR(v float64) string {
	switch {
	case v <= 0:
		return "0"
	case v < 0.001:
		return "0,001'den az"
	case v < 1:
		return strings.ReplaceAll(fmt.Sprintf("%.3f", v), ".", ",")
	}
	return strings.ReplaceAll(fmt.Sprintf("%.2f", v), ".", ",")
}

func dbMsTR(v float64) string { return strings.ReplaceAll(fmt.Sprintf("%.1f", v), ".", ",") }

// trCount — SAF: binlik ayırıcılı sayı ("1.400").
func trCount(n uint64) string {
	s := fmt.Sprintf("%d", n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	return s
}

// dbTargetReads — okuma dikişleri (test sahtesi).
type dbTargetReads struct {
	summary func(ctx context.Context, t DBTarget, from, to time.Time) (*chstore.DBErrorSummary, error)
	catalog func(ctx context.Context, from, to time.Time) ([]DBHealthRow, error)
	// callers / slow — "kim çağırıyor" ve "en yavaş sorgu hangisi" (nil = okunmaz).
	callers func(ctx context.Context, t DBTarget, from, to time.Time) ([]chstore.DBTargetCaller, error)
	slow    func(ctx context.Context, t DBTarget, from, to time.Time) ([]chstore.SlowQueryRow, error)
}

const (
	dbTargetSlowQueries = 5
	dbTargetStmtRunes   = 240
	// dbTargetExtraTimeout — iki ek okumanın ortak tavanı; aşılırsa satır
	// "okunamadı" der, sağlık cevabı beklemez.
	dbTargetExtraTimeout = 8 * time.Second
)

// withExtras — sağlık gövdesine çağıranlar ve en yavaş sorgular.
func (rd dbTargetReads) withExtras(ctx context.Context, h DBTargetHealth, t DBTarget, from, to time.Time) DBTargetHealth {
	if h.Calls == 0 || (rd.callers == nil && rd.slow == nil) {
		return h
	}
	ctx, cancel := context.WithTimeout(ctx, dbTargetExtraTimeout)
	defer cancel()
	var (
		wg           sync.WaitGroup
		callers      []chstore.DBTargetCaller
		slow         []chstore.SlowQueryRow
		cErr, slwErr error
	)
	if rd.callers != nil {
		wg.Add(1)
		go func() { defer wg.Done(); callers, cErr = rd.callers(ctx, t, from, to) }()
	}
	if rd.slow != nil {
		wg.Add(1)
		go func() { defer wg.Done(); slow, slwErr = rd.slow(ctx, t, from, to) }()
	}
	wg.Wait()
	if rd.callers != nil {
		h.Evidence += renderDBCallersTR(t, callers, cErr)
	}
	if rd.slow != nil {
		h.Evidence += renderDBSlowQueriesTR(t, slow, slwErr)
	}
	return h
}

// dbTargetMoreCallers — sayısı yazılmayan çağıranlardan en çok kaçının adı
// yazılır: "hangi servisler kullanıyor" sorusu ad ister.
const dbTargetMoreCallers = 20

// renderDBCallersTR — SAF: çağıran servisler, çağrı sayısına göre.
func renderDBCallersTR(t DBTarget, rows []chstore.DBTargetCaller, err error) string {
	switch {
	case err != nil:
		return "Çağıran servisler okunamadı.\n"
	case len(rows) == 0:
		return "Çağıran servis kaydı yok.\n"
	}
	in := append([]chstore.DBTargetCaller(nil), rows...)
	sort.SliceStable(in, func(i, j int) bool { return in[i].Calls > in[j].Calls })
	parts := make([]string, 0, dbTargetTopCallers)
	for i, c := range in {
		if i == dbTargetTopCallers {
			break
		}
		parts = append(parts, fmt.Sprintf("%s %s çağrı (%s hata, p95 %s ms)", c.Service, trCount(c.Calls), trCount(c.Errors), dbMsTR(c.P95Ms)))
	}
	line := "Çağıran servisler" + dbNameScopeTR(t) + ", en çok çağırandan: " + strings.Join(parts, ", ")
	rest := in[len(parts):]
	names := make([]string, 0, len(rest))
	for _, c := range rest[:min(len(rest), dbTargetMoreCallers)] {
		names = append(names, c.Service)
	}
	if len(names) > 0 {
		line += "; öteki çağıranlar: " + strings.Join(names, ", ")
	}
	if more := len(rest) - len(names); more > 0 {
		line += fmt.Sprintf(" ve %d servis daha", more)
	}
	return line + ".\n"
}

// renderDBSlowQueriesTR — SAF: p95'e göre en yavaş sorgular.
func renderDBSlowQueriesTR(t DBTarget, rows []chstore.SlowQueryRow, err error) string {
	switch {
	case err != nil:
		return "En yavaş sorgular okunamadı.\n"
	case len(rows) == 0:
		return "Sorgu metni kaydı yok; en yavaş sorgu söylenemez.\n"
	}
	var b strings.Builder
	b.WriteString("En yavaş sorgular" + dbNameScopeTR(t) + ", p95'e göre:\n")
	for i, r := range rows {
		if i == dbTargetSlowQueries {
			break
		}
		stmt := []rune(strings.Join(strings.Fields(r.Statement), " "))
		text := string(stmt)
		if len(stmt) > dbTargetStmtRunes {
			text = string(stmt[:dbTargetStmtRunes]) + "…"
		}
		fmt.Fprintf(&b, "%d. %s — p95 %s ms, ortalama %s ms, %s çağrı, %s servisinden.\n", i+1, text, dbMsTR(r.P95Ms), dbMsTR(r.AvgMs), trCount(uint64(max(r.Count, 0))), r.Service)
	}
	b.WriteString("Kilit beklemesi burada ÖLÇÜLMEZ; uzun süren sorgu kilit kanıtı değildir.")
	if strings.Contains(strings.ToLower(t.System), "oracle") {
		b.WriteString(" Oracle'da düz SELECT satır kilidi almaz, yazanı bekletmez.")
	}
	b.WriteString("\n")
	return b.String()
}

// dbNameScopeTR — bu iki okuma instance ayırmaz; ad başka instance'ta da varsa
// sayı hepsini kapsar. Cümle bunu söyler.
func dbNameScopeTR(t DBTarget) string {
	if t.DBName == "" {
		return " (" + t.Instance + ")"
	}
	return " (" + t.DBName + " adlı veritabanı, bütün instance'ları)"
}

func (d Deps) dbTargetReads() dbTargetReads {
	return dbTargetReads{
		summary: func(ctx context.Context, t DBTarget, from, to time.Time) (*chstore.DBErrorSummary, error) {
			return d.Store.GetDatabaseErrorSummary(ctx, t.System, t.Instance, t.DBName, from, to)
		},
		catalog: func(ctx context.Context, from, to time.Time) ([]DBHealthRow, error) {
			data, err := ReadDBHealth(ctx, d, from, to, 0)
			return data.Rows, err
		},
		callers: func(ctx context.Context, t DBTarget, from, to time.Time) ([]chstore.DBTargetCaller, error) {
			field, val := chstore.DBTargetName, t.DBName
			if val == "" {
				field, val = chstore.DBTargetInstance, t.Instance
			}
			rows, _, err := d.Store.DBTargetCallers(ctx, from, to, field, val, []string{t.System})
			return rows, err
		},
		slow: func(ctx context.Context, t DBTarget, from, to time.Time) ([]chstore.SlowQueryRow, error) {
			if t.DBName == "" {
				return nil, nil // sorgu özeti instance taşımaz: sistemin tamamını bu instance diye sunma
			}
			page, err := d.Store.GetDBStatements(ctx, from, to, t.System, t.DBName, "", "", dbTargetSlowQueries, 0,
				chstore.DBStatementsSort{Key: "p95Ms", Desc: true})
			return page.Rows, err
		},
	}
}

// ReadDBTargetHealth — ad → kimlik → okuma → gövde. Tam kimlikte katalog
// okunmaz; kimlik eksikse ya da çağrı bulunmadıysa (yazım farkı) katalogda
// aranır. Birden çok eşte adaylar döner, seçim yapılmaz.
func ReadDBTargetHealth(ctx context.Context, d Deps, raw string, windowS int, from, to time.Time) (any, error) {
	return readDBTarget(ctx, d.dbTargetReads(), raw, windowS, from, to)
}

func readDBTarget(ctx context.Context, rd dbTargetReads, raw string, windowS int, from, to time.Time) (any, error) {
	t, full := ParseDBTarget(raw)
	var sum *chstore.DBErrorSummary
	if full {
		var err error
		if sum, err = rd.summary(ctx, t, from, to); err != nil {
			return nil, err
		}
		if sum.Calls > 0 {
			return rd.withExtras(ctx, DBTargetHealthPayload(sum, windowS), t, from, to), nil
		}
	}
	rows, err := rd.catalog(ctx, from, to)
	if err != nil {
		if sum != nil { // çağrısız özet: ek okuma yok
			return DBTargetHealthPayload(sum, windowS), nil
		}
		return nil, err
	}
	matches := MatchDBTargets(rows, raw)
	switch {
	case len(matches) == 1 && matches[0] != t:
		if sum, err = rd.summary(ctx, matches[0], from, to); err != nil {
			return nil, err
		}
		return rd.withExtras(ctx, DBTargetHealthPayload(sum, windowS), matches[0], from, to), nil
	case len(matches) > 1:
		return dbTargetCandidates(rows, matches, raw), nil
	case sum != nil:
		return DBTargetHealthPayload(sum, windowS), nil
	}
	return map[string]any{
		"found": false, "database": raw, "window_s": windowS,
		"note": "Bu aralıkta bu adla çağrı alan veritabanı yok. Sağlıklı olduğu söylenemez; adı ya da zaman aralığını sor.",
	}, nil
}

// dbTargetCandidates — SAF: aynı ada uyan birden çok veritabanı, kendi
// sayılarıyla (en çok çağrı alan önce; rows zaten sıralı).
func dbTargetCandidates(rows []DBHealthRow, matches []DBTarget, raw string) map[string]any {
	want := map[DBTarget]bool{}
	for _, m := range matches {
		want[m] = true
	}
	var out []map[string]any
	for _, r := range rows {
		t := DBTarget{System: r.System, Instance: r.Instance, DBName: r.DBName}
		if !want[t] && !want[DBTarget{System: r.System, Instance: r.Instance}] {
			continue
		}
		if len(out) == dbTargetMaxCandidates {
			break
		}
		out = append(out, map[string]any{"name": t.String(), "calls": r.Calls, "errors": r.Errors, "error_rate_pct": mcpFloat(r.ErrorRatePct)})
	}
	return map[string]any{
		"about_network": networkNotMeasuredNote,
		"database":      raw, "candidates": out,
		"note": "Bu ad birden çok veritabanına uyuyor. Sayıları adaylara göre ayrı söyle ya da hangisi olduğunu sor; ayrıntı için name değerini `database` olarak ver.",
	}
}
