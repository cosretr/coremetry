package api

// chat_db_health_prefetch.go — tek veritabanının sağlık / hata sorusunda ön
// okuma (döngü-önce sohbeti).
//
// Operatör 2027-01-01: veritabanı sayfasındaki "CoSRE'ye sor" ("{db}
// veritabanının durumu nedir, bir sorun var mı?") 9 araç ve 35 saniye sonra
// "ölçüm tarafında temiz" dedi; sayfa aynı pencerede 1.400 hata gösteriyordu.
// Model veritabanının adını hata mesajlarının metninde aramıştı.
//
// Hata mesajı ön-getirmesinin (chat_error_message_prefetch.go) kardeşi: sunucu
// soruyu tanır, veritabanını sayfa bağlamından ya da katalogdan çözer ve
// get_db_health{database} çağrısını döngüden önce koşar; model hazır kanıtla
// başlar. Pencere sayfanın penceresidir (soruda açık aralık varsa o). Okuma
// hatası tohumlanmaz; kapılar hata mesajı ön-getirmesiyle aynıdır.

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	agenttools "github.com/cilcenk/coremetry/internal/ai/agent/tools"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

const (
	dbHealthToolName       = "get_db_health"
	dbHealthPrefetchCallID = "loop-first-dbhealth-id"
	dbHealthPrefetchRangeS = 3600
	dbHealthPrefetchRunes  = 300
)

// dbHealthOtherAskRe — başka sorular: hangi veritabanı (filo), sorgu / tablo
// listesi, loglar, kim çağırıyor, kıyas ve geçmiş gün.
var dbHealthOtherAskRe = regexp.MustCompile(`hangi\s+(veritaban|db|database)|which\s+(db|database)|(^|\s)(sorgu|ifade|quer|statement|tablo|log|kim|çağır|cagir|kıyas|karşılaştır|compare|dün|geçen|yesterday|slo|kullanıcı|\busers?\b)`)

// dbHealthAskShaped — SAF: soru bir sağlık / hata / sorun sorusu mu.
func dbHealthAskShaped(q string) bool {
	if q = strings.TrimSpace(q); q == "" || utf8.RuneCountInString(q) > dbHealthPrefetchRunes {
		return false
	}
	low := normalizeGuidedMsg(q)
	toks := guidedTokens(low)
	if dbHealthOtherAskRe.MatchString(low) || hasHowToShape(toks) {
		return false
	}
	return hasHealthSignal(toks) || hasErrorSignal(toks) || hasProblemSignal(toks)
}

// dbNameInText — SAF: ad soruda tam sözcük olarak geçiyor mu (harfe duyarsız;
// kesme işaretli ek adın dışında kalır).
func dbNameInText(question, name string) bool {
	if name == "" {
		return false
	}
	q, n := []rune(strings.ToLower(question)), []rune(strings.ToLower(name))
	part := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' }
	for i := 0; i+len(n) <= len(q); i++ {
		if string(q[i:i+len(n)]) == string(n) && (i == 0 || !part(q[i-1])) && (i+len(n) == len(q) || !part(q[i+len(n)])) {
			return true
		}
	}
	return false
}

// dbHealthWiderAskRe — adı geçmeyen soruda sayfadan geniş konu (filo, açık
// problemler, alarmlar).
var dbHealthWiderAskRe = regexp.MustCompile(`(^|\s)(tüm|bütün|genel|ortam|problem|alarm|alert|incident|servis)`)

// dbHealthPageTarget — SAF: soru sayfadaki veritabanını mı soruyor. Adı ya da
// instance'ı geçiyorsa ya da soru başka servis / konu anmıyorsa evet.
func dbHealthPageTarget(question, pageDB, service string) string {
	if pageDB == "" {
		return ""
	}
	t, _ := mcptools.ParseDBTarget(pageDB)
	low := normalizeGuidedMsg(question)
	switch {
	case dbNameInText(question, t.DBName), dbNameInText(question, t.Instance):
		return pageDB
	case service != "" || dbHealthWiderAskRe.MatchString(low):
		return ""
	}
	return pageDB
}

// dbHealthTextTarget — SAF: sayfa bağlamı yokken soruda adı geçen veritabanı.
// Aynı ad birden çok instance'ta ise soruda anılan instance seçer; yine
// belirsizse ad döner ve araç adayları listeler. Farklı adlar → "".
func dbHealthTextTarget(question string, rows []mcptools.DBHealthRow) string {
	name := ""
	var hits, onInstance []mcptools.DBTarget
	for _, r := range rows {
		if r.DBName == "default" || !dbNameInText(question, r.DBName) {
			continue
		}
		if name != "" && !strings.EqualFold(name, r.DBName) {
			return ""
		}
		name = r.DBName
		t := mcptools.DBTarget{System: r.System, Instance: r.Instance, DBName: r.DBName}
		hits = append(hits, t)
		if dbNameInText(question, r.Instance) {
			onInstance = append(onInstance, t)
		}
	}
	switch {
	case len(hits) == 1:
		return hits[0].String()
	case len(onInstance) == 1:
		return onInstance[0].String()
	}
	return name
}

// dbHealthPrefetchIn — ön okumanın tur girdileri.
type dbHealthPrefetchIn struct {
	Offered  bool // get_db_health bu turun evreninde
	Blocked  bool // errMsgPrefetchIn.Blocked ile aynı
	Question string
	PageDB   string // sayfa bağlamı: `<sistem>://<instance>[/<db>]`
	Service  string // soruda adı geçen servis
	RangeS   int64  // ekranın penceresi (0 = bilinmiyor)
}

// dbHealthPrefetchArgs — SAF: koşulacak argümanlar.
func dbHealthPrefetchArgs(in dbHealthPrefetchIn, target string) json.RawMessage {
	rangeS := in.RangeS
	if rs, explicit := guidedRangeSExplicit(normalizeGuidedMsg(in.Question)); explicit {
		rangeS = rs
	}
	if rangeS <= 0 {
		rangeS = dbHealthPrefetchRangeS
	}
	args, _ := json.Marshal(mcptools.GetDBHealthArgs{Database: target, RangeS: int(rangeS)})
	return args
}

// dbHealthCatalogFn — katalog okuması dikişi (test sahtesi; nil → gerçek okuma).
var dbHealthCatalogFn func(ctx context.Context, from, to time.Time) ([]mcptools.DBHealthRow, error)

// dbHealthPrefetchTarget — veritabanı: önce sayfa, sonra (soru veritabanı
// diyorsa) soruda geçen katalog adı. Katalog okuması yalnız ikinci yolda.
func (s *Server) dbHealthPrefetchTarget(ctx context.Context, in dbHealthPrefetchIn) string {
	if t := dbHealthPageTarget(in.Question, in.PageDB, in.Service); t != "" {
		return t
	}
	if !hasDBSignal(guidedTokens(normalizeGuidedMsg(in.Question))) {
		return ""
	}
	read := dbHealthCatalogFn
	if read == nil {
		if s.store == nil {
			return ""
		}
		read = func(ctx context.Context, from, to time.Time) ([]mcptools.DBHealthRow, error) {
			data, err := mcptools.ReadDBHealth(ctx, s.mcpDeps(), from, to, 0)
			return data.Rows, err
		}
	}
	rctx, cancel := context.WithTimeout(ctx, depTargetReadTimeout)
	defer cancel()
	from, to := mcptools.LoopFirstWindow(ctx, dbHealthPrefetchRangeS)
	rows, err := read(rctx, from, to)
	if err != nil {
		return ""
	}
	return dbHealthTextTarget(in.Question, rows)
}

// runDBHealthPrefetch — soru eşleşirse get_db_health{database} döngüden önce
// koşar; eşleşmezse ran=false (akış aynen).
func (s *Server) runDBHealthPrefetch(ctx context.Context, emit func(string, any), exec *agenttools.Executor, in dbHealthPrefetchIn, conv []copilot.ChatMessage) pastedIDRun {
	if !in.Offered || in.Blocked || !dbHealthAskShaped(in.Question) {
		return pastedIDRun{}
	}
	target := s.dbHealthPrefetchTarget(ctx, in)
	if target == "" {
		return pastedIDRun{}
	}
	args := dbHealthPrefetchArgs(in, target)
	out := s.runSeededLoopCall(ctx, emit, exec, dbHealthToolName, dbHealthPrefetchCallID, args, conv,
		func(string) bool { return true }) // keep ≠ nil: araç hatası tohumlanmaz
	if len(out.tools) > 0 {
		out.link, out.hasLink = toolCallLink(dbHealthToolName, args, time.Now())
	}
	return out
}
