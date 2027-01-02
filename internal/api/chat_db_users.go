package api

// chat_db_users.go — top_errors breakdown=db_users: veritabanına hangi
// kullanıcılar bağlanıyor, hangisi hangi hatayı ilk / son ne zaman aldı.
//
// Sohbet turu (2027-01): "hangi kullanıcılar bağlanıyor" sorusu servis
// listesiyle, "kullanıcı en son ne zaman hata aldı" log aramasıyla cevaplandı;
// sohbette db.user okuyan araç yoktu. Okuma chstore.DBUserActivity (sınırlı);
// "okunamadı", "uygulama adı göndermiyor" ve "çağrı yok" ayrı yazılır.

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

const (
	lfAnswerDBUsers lfAnswerKind = "db_users"
	dbUsersView                  = "db_users"
	dbUsersBudget                = 30 * time.Second
	dbUsersShown                 = 8
	dbUsersMaxBytes              = 1900
	dbUsersTTL                   = 60 * time.Second
	// dbUsersSeedRangeS — pencere yazılmamış soruda: "en son ne zaman" bir saatlik soru değildir.
	dbUsersSeedRangeS = 86400
)

// dbUsersAsk — db_users argümanları.
type dbUsersAsk struct{ Database, User string }

// lfPlanDBUsers — SAF: ok=false → db_users çağrısı değil.
func lfPlanDBUsers(svc string, a mcptools.LFTopErrorsArgs) (lfCall, error, bool) {
	ask := dbUsersAsk{Database: strings.TrimSpace(a.Database), User: strings.TrimSpace(a.DBUser)}
	bd := strings.TrimSpace(a.Breakdown)
	if bd != dbUsersView && (bd != "" || ask == (dbUsersAsk{})) {
		return lfCall{}, nil, false
	}
	if ask == (dbUsersAsk{}) && svc == "" {
		return lfCall{}, lfBadArgs("db_users için database, db_user ve service boş", "kullanıcının andığı veritabanını database'e ya da kullanıcı adını db_user'a yaz"), true
	}
	return lfCall{View: dbUsersView, Answer: lfAnswerDBUsers, RangeS: int64(mcptools.LFRangeS(a.RangeS)), DBUsers: ask,
		Route: guidedRoute{Intent: guidedTopErrorOps, Service: svc}}, nil, true
}

var (
	// dbUserNameRe — "APP_USER" biçimli ad; dbUserSaidRe — "scott kullanıcısı".
	// Hata adları da (PAYMENT_TIMEOUT) bu biçimdedir: dbUserUpperName.
	dbUserNameRe = regexp.MustCompile(`(?:^|[\s"'(])([A-Z][A-Z0-9]*(?:_[A-Z0-9]+)+)`)
	// Adın hemen ardı ve önü.
	dbUserAfterRe  = regexp.MustCompile(`(?i)^["']?\s+(?:kullanıcısı|kullanicisi|kullanıcı|kullanici|user\b)`)
	dbUserBeforeRe = regexp.MustCompile(`(?i)(?:kullanıcısı|kullanicisi|kullanıcı|kullanici|user)\s+(?:adı\s+)?["'(]?$`)
	dbUserErrAfter = regexp.MustCompile(`(?i)^["']?\s+(?:hatası|hatasi|hataları|hatalari|hatasın|error|exception|kodu|mesaj|alıyor|aliyor|alın|alin|aldı|aldi|veriyor|dönüyor|donuyor|görüyor|goruyor|fırlat|firlat)`)
	dbUserErrName  = regexp.MustCompile(`(?:^|_)(?:TIMEOUT|TIMEDOUT|FAILED|FAILURE|FAIL|ERROR|ERR|EXCEPTION|DENIED|REFUSED|REJECTED|DECLINED|EXPIRED|INVALID|UNAVAILABLE|EXCEEDED|NOT_FOUND|UNAUTHORIZED|FORBIDDEN|BLOCKED|LOCKED)$`)
	dbUserSaidRe   = regexp.MustCompile(`([A-Za-z][A-Za-z0-9_$#]{2,})\s+(?:kullanıcısı|kullanicisi|user\b)`)
	dbUserStop     = setOf("hangi", "database", "which", "the", "son", "bir", "every", "her", "db", "same", "this")
)

// dbUserUpperName — SAF: BÜYÜK_ALT_ÇİZGİLİ sözcüklerden kullanıcı olanı.
// "kullanıcı" sözüne bitişik ad önce gelir; bitişik değilse yalnız veritabanı
// ya da bağlantı sorusunda (dbTalk) ad sayılır. Hata adı kullanıcı değildir.
func dbUserUpperName(q string, dbTalk bool) string {
	loose := ""
	for _, at := range dbUserNameRe.FindAllStringSubmatchIndex(q, -1) {
		name, before, after := q[at[2]:at[3]], q[:at[2]], q[at[3]:]
		switch {
		case dbUserAfterRe.MatchString(after):
			return name
		case dbUserErrAfter.MatchString(after) || dbUserErrName.MatchString(name):
		case dbUserBeforeRe.MatchString(before):
			return name
		case loose == "" && dbTalk:
			loose = name
		}
	}
	return loose
}

// dbUserAsk — SAF: soru veritabanı kullanıcısını mı soruyor; user = soruda yazılan ad.
func dbUserAsk(q string) (user string, ok bool) {
	toks := guidedTokens(normalizeGuidedMsg(q))
	if !tokenHasPrefix(toks, "kullanıcı", "kullanici", "user") || hasHowToShape(toks) || tokenHasPrefix(toks, "tablo", "table") {
		return "", false
	}
	dbTalk := hasDBSignal(toks) || tokenHasPrefix(toks, "bağlan", "baglan", "connect")
	if user = dbUserUpperName(q, dbTalk); user != "" {
		return user, true
	}
	if m := dbUserSaidRe.FindStringSubmatch(q); m != nil && !dbUserStop[strings.ToLower(m[1])] && strings.ToLower(m[1]) != "user" && !dbUserErrName.MatchString(m[1]) {
		user = m[1]
	}
	return user, user != "" || dbTalk
}

// dbUserActivityFn — okuma dikişi (test sahtesi; nil → store).
var dbUserActivityFn func(ctx context.Context, q chstore.DBUserQuery) (chstore.DBUserActivity, error)

// dbUsersWire — önbelleğe yazılan hâl (hata alanları metin olur).
type dbUsersWire struct {
	chstore.DBUserActivity
	CallsErrText, ErrorsErrText string
}

func (s *Server) readDBUsers(ctx context.Context, q chstore.DBUserQuery) (chstore.DBUserActivity, error) {
	if dbUserActivityFn != nil {
		return dbUserActivityFn(ctx, q)
	}
	return s.store.DBUserActivity(ctx, q)
}

// dbTargetRows — veritabanı kataloğu (dbHealthCatalogFn dikişiyle ortak).
func (s *Server) dbTargetRows(ctx context.Context, from, to time.Time) ([]mcptools.DBHealthRow, error) {
	if dbHealthCatalogFn != nil {
		return dbHealthCatalogFn(ctx, from, to)
	}
	if s.store == nil {
		return nil, nil
	}
	rctx, cancel := context.WithTimeout(ctx, depTargetReadTimeout)
	defer cancel()
	data, err := mcptools.ReadDBHealth(rctx, s.mcpDeps(), from, to, 0)
	return data.Rows, err
}

// lfDBUsers — top_errors breakdown=db_users.
func (s *Server) lfDBUsers(ctx context.Context, cp *lfRecorder, route guidedRoute, ask dbUsersAsk, from, to time.Time) (bool, error) {
	if s.store == nil && dbUserActivityFn == nil {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, dbUsersBudget)
	defer cancel()
	q := chstore.DBUserQuery{User: ask.User, Service: route.Service, From: from, To: to}
	label := "bütün veritabanları"
	if ask.Database != "" {
		t, direct := mcptools.ParseDBTarget(ask.Database)
		if !direct {
			rows, err := s.dbTargetRows(ctx, from, to)
			if err != nil {
				return false, fmt.Errorf("veritabanı kataloğu okunamadı: %w", err)
			}
			hits := mcptools.MatchDBTargets(rows, ask.Database)
			if len(hits) != 1 {
				var names []string
				for _, h := range hits {
					names = append(names, h.String())
				}
				if len(hits) == 0 {
					for _, r := range rows {
						if n := r.DBName; n != "" && n != "default" && !containsString(names, n) && len(names) < 8 {
							names = append(names, n)
						}
					}
					return false, lfBadArgs(fmt.Sprintf("database=%q bu pencerede görülmedi", ask.Database), "görülen veritabanları: "+strings.Join(names, ", "))
				}
				return false, lfBadArgs(fmt.Sprintf("database=%q birden çok yerde var", ask.Database), "birini tam ver: "+strings.Join(names, ", "))
			}
			t = hits[0]
		}
		q.System, q.Instance, q.DBName = t.System, t.Instance, t.DBName
		if label = t.DBName; label == "" {
			label = t.Instance
		}
	}
	if route.Service != "" {
		label += " · " + route.Service
	}
	n := emitGuidedStep(cp.emit, "db_users", fmt.Sprintf(`{"database":%s,"db_user":%s}`, jsonStr(ask.Database), jsonStr(ask.User)))
	key := "cosre:dbusers:v2:" + fnvStr(q.System, q.Instance, q.DBName, q.User, q.Service, fmt.Sprint(from.Unix()/60), fmt.Sprint(to.Unix()/60))
	raw, _, err := s.cachedJSON(ctx, key, dbUsersTTL, dbUserActivityFn != nil, func(ctx context.Context) (any, error) {
		a, err := s.readDBUsers(ctx, q)
		if err != nil {
			return nil, err
		}
		w := dbUsersWire{DBUserActivity: a}
		if a.CallsErr != nil {
			w.CallsErrText = a.CallsErr.Error()
		}
		if a.ErrorsErr != nil {
			w.ErrorsErrText = a.ErrorsErr.Error()
		}
		w.CallsErr, w.ErrorsErr = nil, nil
		return w, nil
	})
	var w dbUsersWire
	if err == nil {
		err = json.Unmarshal(raw, &w)
	}
	if err != nil {
		emitGuidedStepResult(cp.emit, n, "db_users", "", err)
		cp.text = fmt.Sprintf("Veritabanı kullanıcıları okunamadı (%s): %v. Bu, kullanıcı ya da hata olmadığı anlamına gelmez.", label, err)
		return true, nil
	}
	if w.CallsErrText != "" {
		w.CallsErr = fmt.Errorf("%s", w.CallsErrText)
	}
	if w.ErrorsErrText != "" {
		w.ErrorsErr = fmt.Errorf("%s", w.ErrorsErrText)
	}
	cp.text = renderDBUsersTR(label, ask.User, w.DBUserActivity, from, chatWindowLabel(ctx))
	emitGuidedStepResult(cp.emit, n, "db_users", cp.text, nil)
	return true, nil
}

// dbUserLine — bir kullanıcının iki okumadan birleşen satırı.
type dbUserLine struct {
	name                string
	calls, callErrs     uint64
	inCalls             bool
	errs                uint64
	first, last         int64
	services, topErrors []string
}

// dbUserLines — SAF: çağrı ve hata okumalarının kullanıcıya göre birleşimi.
func dbUserLines(a chstore.DBUserActivity) []dbUserLine {
	byName := map[string]*dbUserLine{}
	var order []*dbUserLine
	get := func(n string) *dbUserLine {
		k := strings.ToLower(n)
		if byName[k] == nil {
			byName[k] = &dbUserLine{name: n}
			order = append(order, byName[k])
		}
		return byName[k]
	}
	for _, u := range a.Users {
		l := get(u.User)
		l.calls, l.callErrs, l.inCalls = l.calls+u.Calls, l.callErrs+u.Errors, true
		l.services = appendUnique(l.services, u.Services...)
	}
	for _, g := range a.Groups {
		l := get(g.User)
		l.errs, l.first, l.last = g.UserErrors, g.UserFirst, g.UserLast
		l.services = appendUnique(l.services, g.Service)
		if len(l.topErrors) < 2 {
			msg := strings.Join(strings.Fields(g.Message), " ")
			if msg == "" {
				msg = "(mesaj yok)"
			}
			l.topErrors = append(l.topErrors, fmt.Sprintf("%q %s kez (%s)", truncateRunes(msg, 70), fmtCountTR(g.Count), g.Service))
		}
	}
	out := make([]dbUserLine, 0, len(order))
	for _, l := range order {
		out = append(out, *l)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].calls > out[j].calls })
	return out
}

func appendUnique(dst []string, vs ...string) []string {
	for _, v := range vs {
		if v != "" && !containsString(dst, v) {
			dst = append(dst, v)
		}
	}
	return dst
}

func firstN(xs []string, n int) string {
	if len(xs) > n {
		return strings.Join(xs[:n], ", ") + fmt.Sprintf(" +%d", len(xs)-n)
	}
	return strings.Join(xs, ", ")
}

// renderDBUsersTR — SAF: modele giden kanıt; sığmazsa kullanıcı satırları sondan düşer.
func renderDBUsersTR(label, user string, a chstore.DBUserActivity, from time.Time, winLabel func(from, to time.Time) string) string {
	out := dbUsersText(label, user, a, from, winLabel, dbUsersShown)
	for n := dbUsersShown - 1; len(out) > dbUsersMaxBytes && n > 0; n-- {
		out = dbUsersText(label, user, a, from, winLabel, n)
	}
	return out
}

func dbUsersText(label, user string, a chstore.DBUserActivity, from time.Time, winLabel func(from, to time.Time) string, shown int) string {
	var b strings.Builder
	win := func(f time.Time) string { return winLabel(f, a.To) }
	fmt.Fprintf(&b, "Veritabanı kullanıcıları: %s, %s.\n", label, win(from))
	if len(a.Services) == 0 {
		b.WriteString("Bu pencerede veritabanına çağrı görülmedi.")
		return b.String()
	}
	fmt.Fprintf(&b, "Bütün kullanıcılar: %s çağrı, %s hatalı; çağıran %d servis.\n", fmtCountTR(a.Calls), fmtCountTR(a.Errors), len(a.Services))
	lines := dbUserLines(a)
	var named []dbUserLine
	var nameless dbUserLine
	var total uint64
	for _, l := range lines {
		total += l.calls
		if l.name == "" {
			nameless = l
		} else {
			named = append(named, l)
		}
	}
	readable := a.CallsErr == nil && a.ErrorsErr == nil
	if a.CallsErr != nil {
		b.WriteString("Kullanıcı başına çağrı sayısı okunamadı (sorgu tamamlanmadı); kimin bağlandığı için hüküm verme.\n")
	}
	if a.ErrorsErr != nil {
		b.WriteString("Kullanıcı başına hatalar okunamadı (sorgu tamamlanmadı); hata olmadığı anlamına gelmez.\n")
	}
	if len(named) == 0 {
		if readable {
			fmt.Fprintf(&b, "Hiçbir çağrıda kullanıcı adı (db.user) yok: uygulama bu bilgiyi göndermiyor, kimin bağlandığı görülemiyor.\nÇağıranlar: %s. Bunlar servis adlarıdır, kullanıcı değildir; öyle sun.\n", firstN(a.Services, 6))
			writeDBUserErrors(&b, nameless, a, from, win)
		}
		return strings.TrimSpace(b.String())
	}
	if user != "" {
		var others []string
		var hit []dbUserLine
		for _, l := range named {
			if strings.EqualFold(l.name, user) {
				hit = append(hit, l)
			} else {
				others = append(others, l.name)
			}
		}
		switch {
		case len(hit) > 0 || !readable:
		case a.ServicesCut:
			fmt.Fprintf(&b, "%s adı okunan %d servisin çağrılarında çıkmadı (çağrılar %s, hatalar %s tarandı); veritabanlarını çağıran başka servisler var ve okunmadı. Bu kullanıcı bağlanmıyor deme. Görülen kullanıcılar: %s.\n", user, len(a.Services), win(a.CallsFrom), win(a.ErrorsFrom), firstN(others, 8))
		default:
			fmt.Fprintf(&b, "%s adıyla çağrı görülmedi (çağrılar %s, hatalar %s tarandı). Görülen kullanıcılar: %s.\n", user, win(a.CallsFrom), win(a.ErrorsFrom), firstN(others, 8))
		}
		named = hit
	}
	if a.CallsErr == nil && a.CallsFrom.After(from.Add(time.Minute)) {
		fmt.Fprintf(&b, "Çağrı sayıları %s içindir (hacim yüksek).\n", win(a.CallsFrom))
	}
	if a.ErrorsErr == nil && a.ErrorsFrom.After(from.Add(time.Minute)) {
		fmt.Fprintf(&b, "Hatalar %s içindir.\n", win(a.ErrorsFrom))
	}
	for i, l := range named {
		if i == shown {
			fmt.Fprintf(&b, "(+%d kullanıcı daha)\n", len(named)-shown)
			break
		}
		switch {
		case a.CallsErr != nil:
			fmt.Fprintf(&b, "- %s:", l.name)
		case !l.inCalls:
			fmt.Fprintf(&b, "- %s: %s çağrısı yok;", l.name, win(a.CallsFrom))
		default:
			fmt.Fprintf(&b, "- %s: %s çağrı, %s hata;", l.name, fmtCountTR(l.calls), fmtCountTR(l.callErrs))
		}
		fmt.Fprintf(&b, " servisler %s.", firstN(l.services, 4))
		writeDBUserErrors(&b, l, a, from, win)
	}
	if nameless.calls > 0 && total > 0 {
		pct := evalLFNum(100 * float64(nameless.calls) / float64(total))
		fmt.Fprintf(&b, "Kullanıcı adı taşımayan çağrıların payı %%%s (uygulama göndermiyor); liste eksik olabilir.\n", pct)
	}
	if a.UsersCut && user == "" {
		b.WriteString("Yalnız en çok çağıran 50 kullanıcı okundu; listede olmayan için yok deme.\n")
	}
	if a.ServicesCut {
		b.WriteString("En çok hata veren 50 servis okundu.\n")
	}
	return strings.TrimSpace(b.String())
}

// writeDBUserErrors — bir kullanıcının ilk / son hatası ve en sık mesajları.
// "Hata almadı" yalnız hata okuması pencerenin tamamını ve bütün grupları
// kapsadıysa yazılır.
func writeDBUserErrors(b *strings.Builder, l dbUserLine, a chstore.DBUserActivity, from time.Time, win func(time.Time) string) {
	switch {
	case a.ErrorsErr != nil:
		b.WriteString("\n")
	case l.errs == 0 && a.GroupsCut:
		b.WriteString(" Hata ayrıntısı okunan listeye girmedi (liste kesildi); son hatasının saati bilinmiyor.\n")
	case l.errs == 0 && l.callErrs > 0:
		fmt.Fprintf(b, " Hata ayrıntısı yalnız %s için okundu ve orada hatası yok; çağrı sayımındaki %s hatanın saati okunmadı, son hatanın saati bilinmiyor.\n", win(a.ErrorsFrom), fmtCountTR(l.callErrs))
	case l.errs == 0 && a.ServicesCut:
		b.WriteString(" Okunan servislerde hatası görülmedi.\n")
	case l.errs == 0 && a.ErrorsFrom.After(from.Add(time.Minute)):
		fmt.Fprintf(b, " %s içinde hata almadı; daha öncesinin hata ayrıntısına bakılmadı.\n", win(a.ErrorsFrom))
	case l.errs == 0:
		b.WriteString(" Bu pencerede hata almadı.\n")
	default:
		fmt.Fprintf(b, " İlk hata %s, son hata %s (toplam %s). En sık: %s.\n", excISO(l.first), excISO(l.last), fmtCountTR(l.errs), strings.Join(l.topErrors, "; "))
	}
}
