package api

// chat_db_callers.go — CoSRE canlı soru turu (2026-12-19, d3): "Which services
// call the Oracle database and which one is the slowest?" yönlendiricide
// slow_traces'e oturdu, döngü işareti ("and which") onu veto etti, sınıflandırıcı
// none dedi ve soru serbest döngüde 5 model turu / ~200k girdi jetonu / ~98 sn
// sürdü (get_db_health çağıran taşımıyor; model 200 topoloji kenarını süzdü).
// "Oracle'ı hangi servisler çağırıyor?" ise ask_service'e ("hangi servis?")
// düşüyordu.
//
// Şimdi: "DB X'i kim çağırıyor / hangi çağıran en yavaş" şekli db_health
// rotasına gider ve bundle hedefin çağıranlarını TEK sınırlı MV okumasıyla
// (chstore.DBTargetCallers, db_caller_summary_5m) kenar gecikmesine göre
// sıralı verir; en yavaş çağıranı sunucu adlandırır. Şekil SAF ve metin
// üzerindedir; servis adı anılan soru ("orders-api hangi veritabanlarını
// çağırıyor") bu yola girmez (yön ters: servisin bağımlılıkları).

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// dbCallersShown — kanıtta listelenen çağıran sayısı (kalanı sayıyla anılır).
const dbCallersShown = 15

// dbCallersCacheTTL — çağıran okuması kısa önbellek (katalog emsali 60 sn).
const dbCallersCacheTTL = 60 * time.Second

// dbCallersReadTimeout — tek okumanın tavanı; aşılırsa bundle filo/hedef
// görünümüyle devam eder (çağıran bloğu "okunamadı" der).
const dbCallersReadTimeout = 8 * time.Second

// dbCallersAsk — SAF: soru bir bağımlılığın ÇAĞIRANLARINI mı soruyor. İki yol:
// çağıran adı ("çağıranları", "callers") ya da soran + FİİL ("kim / hangi
// servisler / which services" + "çağırıyor / kullanıyor / bağlanıyor / call /
// use"). Yalnız fiil biçimleri: ad biçimleri ("bağlantı", "çağrı",
// "kullanıcı", "erişim") fiil sayılmaz. Hata sorusu ("bağlantı hatası olan
// servisler") bu yola girmez. Katlanmış metin (foldWords) üzerinde.
func dbCallersAsk(question string) bool {
	toks := strings.Fields(foldWords(question))
	if tokenHasPrefix(toks, "hata", "error", "exception", "fail") {
		return false
	}
	callerNoun, verb, asker := false, false, false
	for i, t := range toks {
		switch {
		case strings.HasPrefix(t, "cagiran"), t == "caller", t == "callers":
			callerNoun = true
		case dbCallersVerb(t):
			verb = true
		case t == "kim", t == "kimler", t == "who":
			asker = true
		case t == "hangi" || t == "which" || t == "what":
			if i+1 < len(toks) && dbCallersAskerNoun(toks[i+1]) {
				asker = true
			}
		}
	}
	return callerNoun || (asker && verb)
}

// dbCallersVerbStems — Türkçe fiil kökü + zaman/sıfat-fiil eki (katlanmış):
// "çağırıyor", "çağırır", "kullanıyor", "kullanan(lar)", "bağlanıyor",
// "bağlanan", "erişiyor", "erişen". Ad biçimleri (bağlantı, çağrı, kullanıcı,
// erişim) bu öneklerin hiçbiriyle başlamaz.
var dbCallersVerbStems = []string{"cagiriyor", "cagirir", "cagirmis", "kullaniyor", "kullanan", "kullanir",
	"kullanmis", "baglaniyor", "baglanan", "baglanir", "erisiyor", "erisen", "erisir"}

// dbCallersVerbWords — İngilizce fiil biçimleri (tam jeton).
var dbCallersVerbWords = map[string]bool{"call": true, "calls": true, "calling": true, "called": true,
	"use": true, "uses": true, "using": true, "connect": true, "connects": true, "connecting": true}

func dbCallersVerb(t string) bool {
	if dbCallersVerbWords[t] {
		return true
	}
	for _, p := range dbCallersVerbStems {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	return false
}

// dbCallersCandidate — SAF, MODELSİZ ve OKUMASIZ: çağıran şekli + ucuz bir DB
// ipucu (DB sözcüğü / sistem adı ya da DB adına benzeyen jeton: tamamı büyük
// harf "ORDERSDB", "_" / rakam taşıyan ya da "db" ile biten ad). Katalog
// okuması ve hızlı yol kapısı yalnız bu doğruysa: "bu dashboard'u kim
// kullanıyor" hiçbir şey okutmaz.
func dbCallersCandidate(question string) bool {
	if !dbCallersAsk(question) {
		return false
	}
	if hasDBSignal(guidedTokens(normalizeGuidedMsg(question))) {
		return true
	}
	for _, f := range strings.FieldsFunc(question, func(r rune) bool {
		return !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '\'' || r == '’')
	}) {
		if k := strings.IndexAny(f, "'’"); k >= 0 {
			f = f[:k]
		}
		if dbNameLike(f) {
			return true
		}
	}
	return false
}

// dbNameLike — SAF: jeton bir DB adına benziyor mu (≥3 karakter; tamamı büyük
// harf/rakam/_ ve en az bir harf, ya da "db" ile biten ≥4 karakterlik ad).
func dbNameLike(f string) bool {
	if len([]rune(f)) < 3 {
		return false
	}
	if l := strings.ToLower(f); len(l) >= 4 && strings.HasSuffix(l, "db") {
		return true
	}
	letter := false
	for _, r := range f {
		switch {
		case unicode.IsUpper(r):
			letter = true
		case unicode.IsDigit(r) || r == '_':
		default:
			return false
		}
	}
	return letter
}

// dbCallersAskerNoun — "hangi ___" sorusunun öznesi bir uygulama mı.
func dbCallersAskerNoun(t string) bool {
	for _, p := range []string{"servis", "service", "uygulama", "app", "client", "istemci"} {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	return false
}

// dbCallersRoute — SAF (router dalı): soruda servis adı yok, DB işareti var ve
// şekil çağıran sorusu → db_health. Servis anılan soru ters yöndür (servisin
// bağımlılıkları; service_topology) ve bu dala girmez.
func dbCallersRoute(raw string, toks []string, svc, env string) (guidedRoute, bool) {
	if svc != "" || !dbSystemToken(toks) || hasMessagingSignal(toks) || !dbCallersAsk(raw) {
		return guidedRoute{}, false
	}
	return guidedRoute{Intent: guidedDBHealth, Env: env}, true
}

// dbSystemToken — SAF: soruda bir DB SİSTEMİ adı var mı (hasDBSignal'in ad
// kısmı). Genel "db / veritabanı" sözcüğü hedef anmaz: "hangi servisler
// veritabanını çağırıyor" hedefsizdir, bu dala girmez (katalog dalı adı arar).
func dbSystemToken(toks []string) bool {
	return tokenHasPrefix(toks, "postgres", "mysql", "oracle", "mongo", "redis", "cassandra", "mssql")
}

// dbCallersCatalogRoute — katalog dalı: DB işareti taşımayan ama katalogdaki
// bir DB adını anan çağıran sorusu ("ORDERSDB'yi kim kullanıyor?"). Yalnız
// router bir şey bulamadıysa ya da servis sorduysa uygulanır. dbNames TEMBEL:
// ucuz kapılar (dbCallersCandidate, servis adı, rota) geçmeden çağrılmaz.
func dbCallersCatalogRoute(route guidedRoute, raw string, svcInText bool, dbNames func() []string) (guidedRoute, bool) {
	if svcInText || !dbCallersCandidate(raw) {
		return route, false
	}
	if route.Intent != guidedNone && route.Intent != guidedAskService && route.Intent != guidedFindEntity &&
		(route.Intent != guidedDBHealth || route.DepTarget != "") {
		return route, false
	}
	t := depTargetInText(raw, dbNames())
	if t == "" {
		return route, false
	}
	return guidedRoute{Intent: guidedDBHealth, Env: route.Env, DepTarget: t}, true
}

// dbCallersTarget — bundle'ın çağıran hedefi: alan + katalogdaki tam değer +
// eşleşen satırların sistemleri (önek budaması).
type dbCallersTarget struct {
	Field   chstore.DBTargetField
	Value   string
	Systems []string
}

// resolveDBCallersTarget — SAF: hedef sırası sınıflandırıcı hedefi → metindeki
// DB adı → instance → sistem adı ("oracle", "postgres" → postgresql). Hiçbiri
// tek bir değere oturmazsa ok=false (bundle eski görünümde kalır).
func resolveDBCallersTarget(question, routeTarget string, rows []mcptools.DBHealthRow) (dbCallersTarget, bool) {
	pick := func(field chstore.DBTargetField, value string) (dbCallersTarget, bool) {
		var systems []string
		seen := map[string]bool{}
		for _, r := range rows {
			var v string
			switch field {
			case chstore.DBTargetName:
				v = r.DBName
			case chstore.DBTargetInstance:
				v = r.Instance
			default:
				v = r.System
			}
			if strings.EqualFold(v, value) && !seen[r.System] {
				seen[r.System] = true
				systems = append(systems, r.System)
				value = v // katalogdaki tam yazım (bind eşitliği harfe duyarlı)
			}
		}
		if len(systems) == 0 {
			return dbCallersTarget{}, false
		}
		sort.Strings(systems)
		return dbCallersTarget{Field: field, Value: value, Systems: systems}, true
	}
	if routeTarget != "" {
		if t, ok := pick(chstore.DBTargetName, routeTarget); ok {
			return t, true
		}
		if t, ok := pick(chstore.DBTargetInstance, routeTarget); ok {
			return t, true
		}
	}
	if n := depTargetInText(question, dbNameTargets(rows)); n != "" {
		return pick(chstore.DBTargetName, n)
	}
	var instances, systems []string
	seenI, seenS := map[string]bool{}, map[string]bool{}
	for _, r := range rows {
		if r.Instance != "" && !seenI[r.Instance] {
			seenI[r.Instance] = true
			instances = append(instances, r.Instance)
		}
		if r.System != "" && !seenS[r.System] {
			seenS[r.System] = true
			systems = append(systems, r.System)
		}
	}
	if n := depTargetInText(question, instances); n != "" {
		return pick(chstore.DBTargetInstance, n)
	}
	if sys := dbSystemInText(question, systems); sys != "" {
		return pick(chstore.DBTargetSystem, sys)
	}
	return dbCallersTarget{}, false
}

// dbSystemInText — SAF: soruda tek bir DB sisteminin adı (tam jeton ya da en
// az 5 harflik önek: "postgres" → postgresql, "mongo" → mongodb). Birden çok
// sistem anıldıysa "".
func dbSystemInText(question string, systems []string) string {
	toks := strings.Fields(foldWords(question))
	found := ""
	for _, sys := range systems {
		ls := strings.ToLower(sys)
		hit := false
		for _, t := range toks {
			if t == ls || (len(t) >= 5 && strings.HasPrefix(ls, t)) {
				hit = true
				break
			}
		}
		if !hit {
			continue
		}
		if found != "" && found != sys {
			return ""
		}
		found = sys
	}
	return found
}

// dbCallersCacheKey — SAF: TÜM girdiler hash'te (alan, değer, sıralı sistemler,
// dakikaya oturan pencere).
func dbCallersCacheKey(t dbCallersTarget, from, to time.Time) string {
	return "copilot:dbcallers:v1:" + fnvStr(string(t.Field), t.Value, strings.Join(t.Systems, "\x00"),
		fmt.Sprint(from.Unix()/60), fmt.Sprint(to.Unix()/60))
}

// dbCallersCached — önbellek zarfı.
type dbCallersCached struct {
	Rows   []chstore.DBTargetCaller `json:"rows"`
	Capped bool                     `json:"capped"`
}

// readDBCallers — tek sınırlı MV okuması (+ 60 sn önbellek).
func (s *Server) readDBCallers(ctx context.Context, t dbCallersTarget, from, to time.Time) ([]chstore.DBTargetCaller, bool, error) {
	key := dbCallersCacheKey(t, from, to)
	if s.cache != nil {
		if b, ok, _ := s.cache.Get(ctx, key); ok && len(b) > 0 {
			var c dbCallersCached
			if json.Unmarshal(b, &c) == nil {
				return c.Rows, c.Capped, nil
			}
		}
	}
	if s.store == nil {
		return nil, false, fmt.Errorf("store yok")
	}
	rctx, cancel := context.WithTimeout(ctx, dbCallersReadTimeout)
	defer cancel()
	rows, capped, err := s.store.DBTargetCallers(rctx, from, to, t.Field, t.Value, t.Systems)
	if err != nil {
		return nil, false, err
	}
	if s.cache != nil {
		if b, err := json.Marshal(dbCallersCached{Rows: rows, Capped: capped}); err == nil {
			_ = s.cache.Set(ctx, key, b, dbCallersCacheTTL)
		}
	}
	return rows, capped, nil
}

// dbCallersByLatency — SAF: çağıranlar kenar p95'ine göre azalan (eşitte avg,
// sonra ad). Girdi değişmez.
func dbCallersByLatency(rows []chstore.DBTargetCaller) []chstore.DBTargetCaller {
	out := append([]chstore.DBTargetCaller(nil), rows...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].P95Ms != out[j].P95Ms {
			return out[i].P95Ms > out[j].P95Ms
		}
		if out[i].AvgMs != out[j].AvgMs {
			return out[i].AvgMs > out[j].AvgMs
		}
		return out[i].Service < out[j].Service
	})
	return out
}

// dbCallersTargetLabel — SAF: hedefin okunur adı.
func dbCallersTargetLabel(t dbCallersTarget) string {
	switch t.Field {
	case chstore.DBTargetSystem:
		return t.Value + " (sistemin tüm veritabanları)"
	case chstore.DBTargetInstance:
		return t.Value + " (instance)"
	}
	return t.Value
}

// dbCallersMinCalls — en yavaş adlandırmasının hacim tabanı: max(10, toplam
// çağrının %1'i). Altındaki çağıranın p95'i birkaç isteğe dayanır (1 çağrılık
// aykırı değer 50 bin çağrılık servisi geçmesin); listelenir ama "düşük hacim"
// işaretlenir ve en yavaş diye anılmaz.
func dbCallersMinCalls(rows []chstore.DBTargetCaller) uint64 {
	var total uint64
	for _, r := range rows {
		total += r.Calls
	}
	floor := total / 100
	if floor < 10 {
		floor = 10
	}
	return floor
}

// renderDBCallersEvidenceTR — SAF: hedefin çağıranları, kenar gecikmesine göre
// sıralı (önce hacim tabanını geçenler); en yavaş çağıranı sunucu adlandırır.
func renderDBCallersEvidenceTR(t dbCallersTarget, rows []chstore.DBTargetCaller, capped bool, readErr error, rangeS int64) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Veritabanı çağıranları — %s, son %s (db_caller_summary_5m; gecikme çağıran servisin DB span'inde, havuz beklemesi dahil).\n",
		dbCallersTargetLabel(t), fmtAgoTR(rangeS))
	if readErr != nil {
		b.WriteString("Çağıran kırılımı okunamadı — çağıran adı ya da gecikme UYDURMA; bunu açıkça yaz.\n")
		return b.String()
	}
	if len(rows) == 0 {
		b.WriteString("Pencerede bu hedefi çağıran servis görülmedi.\n")
		return b.String()
	}
	floor := dbCallersMinCalls(rows)
	var main, low []chstore.DBTargetCaller
	for _, c := range dbCallersByLatency(rows) {
		if c.Calls >= floor {
			main = append(main, c)
		} else {
			low = append(low, c)
		}
	}
	fmt.Fprintf(&b, "%d çağıran servis; kenar p95'ine göre azalan (hacim tabanı %d çağrı; altındakiler sonda, \"düşük hacim\"):\n", len(rows), floor)
	sorted := append(append([]chstore.DBTargetCaller(nil), main...), low...)
	shown := sorted
	if len(shown) > dbCallersShown {
		shown = shown[:dbCallersShown]
	}
	for i, c := range shown {
		rate := 0.0
		if c.Calls > 0 {
			rate = float64(c.Errors) / float64(c.Calls) * 100
		}
		mark := ""
		if i >= len(main) {
			mark = " · düşük hacim"
		}
		fmt.Fprintf(&b, "- %s · %d çağrı · %d hata (%%%.2f) · avg %.1fms · p50 %.1fms · p95 %.1fms · p99 %.1fms%s\n",
			c.Service, c.Calls, c.Errors, rate, c.AvgMs, c.P50Ms, c.P95Ms, c.P99Ms, mark)
	}
	if rest := len(sorted) - len(shown); rest > 0 {
		fmt.Fprintf(&b, "(+%d çağıran daha, listede yok)\n", rest)
	}
	if len(main) == 0 {
		fmt.Fprintf(&b, "Hiçbir çağıran hacim tabanını (%d çağrı) geçmedi — en yavaş çağıranı ADLANDIRMA; örneklerin az olduğunu söyle.\n", floor)
	} else {
		slow := main[0]
		fmt.Fprintf(&b, "EN YAVAŞ ÇAĞIRAN (kenar p95, hacim tabanını geçenler arasında): %s — p95 %.1fms, avg %.1fms, %d çağrı.\n", slow.Service, slow.P95Ms, slow.AvgMs, slow.Calls)
		byAvg := append([]chstore.DBTargetCaller(nil), main...)
		sort.SliceStable(byAvg, func(i, j int) bool { return byAvg[i].AvgMs > byAvg[j].AvgMs })
		if byAvg[0].Service != slow.Service {
			fmt.Fprintf(&b, "Ortalamaya göre en yavaş ise %s (avg %.1fms) — ikisini de söyle.\n", byAvg[0].Service, byAvg[0].AvgMs)
		}
		if len(low) > 0 {
			b.WriteString("\"düşük hacim\" işaretli çağıranları en yavaş diye ANMA (p95'leri birkaç isteğe dayanır).\n")
		}
	}
	if capped {
		b.WriteString("Not: çağıran okuması tavana dayandı — liste en yoğun servislerle sınırlı.\n")
	}
	return b.String()
}

// dbCallersUnresolvedNoteTR — SAF: çağıran sorusunun hedefi katalogda
// bulunamadı VE katalog okuması tavana dayandı → sessiz düşüş yerine söylenir
// (hedef listenin dışında kalmış olabilir). Tavan yoksa "".
func dbCallersUnresolvedNoteTR(storeCapped bool, rowLimit int) string {
	if !storeCapped {
		return ""
	}
	return fmt.Sprintf("Not: soru bir veritabanının çağıranlarını soruyor ama hedef DB kataloğunda bulunamadı; katalog okuması tavana (%d satır) dayandı — hedef listenin dışında kalmış olabilir. \"Böyle bir DB yok\" DEME; aşağıdaki tüm servisler görünümü yalnız bağlamdır.\n", rowLimit)
}

// guidedDBCallersEvidence — bundle kancası: soru çağıran şekliyse ve hedef
// çözülürse (çağıran kanıtı, kaynak, true). Aksi hâlde ok=false: bundle eski
// görünümünde kalır; note doluysa (hedef yok + katalog tavanlı) bundle onu
// kanıtın başına koyar.
func (s *Server) guidedDBCallersEvidence(ctx context.Context, data mcptools.DBHealthData, routeTarget, question string, from, to time.Time, rangeS int64) (ev, src string, ok bool, note string) {
	if !dbCallersAsk(question) {
		return "", "", false, ""
	}
	t, ok := resolveDBCallersTarget(question, routeTarget, data.Rows)
	if !ok {
		return "", "", false, dbCallersUnresolvedNoteTR(data.StoreCapped, data.StoreRowLimit)
	}
	rows, capped, err := s.readDBCallers(ctx, t, from, to)
	ev = renderDBCallersEvidenceTR(t, rows, capped, err, rangeS)
	var target []mcptools.DBHealthRow
	switch t.Field {
	case chstore.DBTargetSystem:
		for _, r := range data.Rows {
			if r.System == t.Value {
				target = append(target, r)
			}
		}
	default:
		target = dbTargetRows(data.Rows, t.Value)
	}
	if dev, _, _ := renderDBTargetEvidenceTR(target, t.Value, rangeS); dev != "" {
		ev += "\nHEDEFİN KENDİ SATIRLARI (bağlam):\n" + dev
	}
	return ev, fmt.Sprintf("db_caller_summary_5m MV (%s çağıranları, %s) + db_summary_5m", t.Value, fmtAgoTR(rangeS)), true, ""
}
