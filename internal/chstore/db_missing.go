package chstore

// db_missing.go — uygulama veritabanında olmayan bir tabloyu / kolonu sorguluyor
// (operatör isteği 2027-01-01: "Java'dan Oracle table not found gibi";
// ORA-00942 …). Yeniden denemek düzeltmez: eksik kurulum betiği, yanlış şema ya
// da eksik yetki. Okuma ve sayım app_oom.go ile ortak.

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	RuleDBMissing     = "exception:db-object-missing"
	DBMissingMetric   = "exception.db_object_missing"
	DBMissingRuleName = "Veritabanında olmayan nesne sorgulanıyor"
)

var dbMissingKindTR = map[string]string{"table": "tablo", "column": "kolon", "sequence": "sequence", "procedure": "prosedür"}

// dbMissingCodes — hata kimliği → nesne türü. Oracle kodu dilden bağımsızdır;
// SQL Server ve PostgreSQL'de kimlik metnin kendisi; tırnak
// şart (Oracle sürücüsünün "Invalid column name"i sonuç kümesi etiketidir).
var dbMissingCodes = [...]struct{ code, kind string }{
	{"ORA-00942", "table"}, {"ORA-00904", "column"}, {"ORA-02289", "sequence"}, {"ORA-04043", "procedure"}, {"PLS-00201", "procedure"},
	{"Invalid object name '", "table"}, {"Invalid column name '", "column"}, {"ERROR: relation ", "table"},
}

var (
	// Hatayı veritabanı katmanı atmış olmalı: çağrılan servisin yanıt metninde
	// geçen ORA kodu bu servisin hatası değildir.
	dbExcTypeRe  = regexp.MustCompile(`(?i)(sql|oracle|jdbc|hibernate|persistence|dataaccess|servletexception)`)
	dbRemoteRe   = regexp.MustCompile(`(?:Http(?:Server|Client)ErrorException|FeignException|WebClientResponseException|StatusRuntimeException|RestClientException)`)
	pgMissingRe  = regexp.MustCompile(`^"[^"]+" does not exist`)
	dbCommaRe    = regexp.MustCompile(`(?i)\bfrom\s+[\w$#."]+(?:\s+(?:as\s+)?[\w$#]+)?\s*,`)
	dbQuotedRe   = regexp.MustCompile(`^[^'"]{0,40}?((?:"[^"]+"\.)*"[^"]+"|'[^']+')`)
	dbStmtTblRe  = regexp.MustCompile(`(?i)\b(?:from|join|into|update)\s+((?:"?[\w$#]+"?\.)?"?[A-Za-z_][\w$#]*"?)`)
	dbObjectName = regexp.MustCompile(`^[\w$#.]{1,128}$`)
)

var dbMissingSpec = excSpec{
	cond: `multiSearchAny(%M, [` + dbMissingNeedles() + `])`,
	match: func(typ, msg, _, stmt string) (string, string, bool) {
		return DBMissingObject(typ, msg, stmt)
	},
}

func dbMissingNeedles() string {
	var out []string
	for _, c := range dbMissingCodes {
		out = append(out, "'"+strings.ReplaceAll(c.code, "'", `\'`)+"'")
	}
	return strings.Join(out, ", ")
}

// DBMissingObject — SAF: hata veritabanında olmayan bir nesneyi mi söylüyor;
// tür, hata kimliği ("table ORA-00942") ve bulunabilirse nesnenin adı. Ad önce
// mesajdan, yoksa sorgudaki TEK tablodan; birden çok tabloda tahmin edilmez.
func DBMissingObject(exType, msg, stmt string) (kind, object string, ok bool) {
	if !dbExcTypeRe.MatchString(exType) || dbRemoteRe.MatchString(msg) {
		return "", "", false
	}
	at := -1
	for _, c := range dbMissingCodes {
		if i := strings.Index(msg, c.code); i >= 0 && (at < 0 || i < at) {
			if strings.HasPrefix(c.code, "ERROR: ") && !pgMissingRe.MatchString(msg[i+len(c.code):]) {
				continue // "already exists"
			}
			at, kind = i, c.kind+" "+strings.TrimPrefix(strings.TrimRight(c.code, " '"), "ERROR: ")
			object = ""
			rest := strings.TrimLeft(strings.TrimPrefix(msg[i:], strings.TrimSuffix(c.code, "'")), ": ")
			if m := dbQuotedRe.FindStringSubmatch(rest); m != nil {
				object = strings.NewReplacer(`"`, "", "'", "").Replace(m[1])
			}
		}
	}
	if at < 0 {
		return "", "", false
	}
	if object == "" && strings.HasPrefix(kind, "table ") && !dbCommaRe.MatchString(stmt) {
		names := map[string]bool{}
		for _, m := range dbStmtTblRe.FindAllStringSubmatch(stmt, 20) {
			names[strings.ToUpper(strings.ReplaceAll(m[1], `"`, ""))] = true
		}
		delete(names, "DUAL")
		if len(names) == 1 {
			for n := range names {
				object = n
			}
		}
	}
	if !dbObjectName.MatchString(object) {
		object = ""
	}
	return kind, object, true
}

// DBMissingSevere — SAF: P1 yalnız istekler bu hatayla düşüyorsa ve tekrar
// ediyorsa. Uygulamanın yuttuğu hata (tablo var mı yoklaması) P2 kalır.
func DBMissingSevere(f AppOOMFacts) bool { return f.EntryRequests >= AppOOMRepeat }

// DBMissingSentence — SAF: Problem açıklaması; dbMissingRe geri okur.
func DBMissingSentence(f AppOOMFacts) string {
	kind, code, _ := strings.Cut(f.Kind, " ")
	s := f.Service + " · veritabanında olmayan " + dbMissingKindTR[kind] + " sorgulanıyor"
	if f.Object != "" {
		s += " [" + f.Object + "]"
	}
	s += " (" + code + "): son " + strconv.Itoa(int(AppOOMWindow.Minutes())) + " dk'da " + strconv.Itoa(f.Requests) + " istekte"
	if f.EntryRequests > 0 {
		s += ", " + strconv.Itoa(f.EntryRequests) + " istek hata aldı"
	}
	return s + "."
}

var dbMissingRe = regexp.MustCompile(`^(.+?) · veritabanında olmayan (tablo|kolon|sequence|prosedür) sorgulanıyor(?: \[([^\]]+)\])? \(([^)]+)\): son ([0-9]+) dk'da ([0-9]+) istekte(?:, ([0-9]+) istek hata aldı)?\.`)

func dbMissingHeadline(p Problem) (string, *StdMsg) {
	m := dbMissingRe.FindStringSubmatch(strings.TrimSpace(StripProblemHold(p.Description)))
	if m == nil {
		return p.Service + ": veritabanında olmayan nesne sorgulanıyor", stdM("h.dbMissingShort", "sp", subjectPrefix(p.Service))
	}
	kind := "table"
	for k, tr := range dbMissingKindTR {
		if tr == m[2] {
			kind = k
		}
	}
	head := p.Service + ": veritabanında olmayan " + m[2] + " sorgulanıyor"
	key := "h.dbMissing"
	args := []any{"sp", subjectPrefix(p.Service), "kindK", "dbk." + kind, "code", m[4], "win", m[5], "n", m[6]}
	if m[3] != "" {
		head += " (" + m[3] + ")"
		key, args = "h.dbMissingObj", append(args, "obj", m[3])
	}
	return head + ", " + m[6] + " istekte", stdM(key, args...)
}

func dbMissingProblemPriority(p Problem) (string, string, *StdMsg, bool) {
	switch {
	case p.RuleID != RuleDBMissing:
		return "", "", nil, false
	case p.Severity == "critical":
		return "P1", "istekler veritabanında olmayan nesne yüzünden hata alıyor", stdM("prio.dbMissingFail"), true
	}
	return "P2", "veritabanında olmayan nesne sorgulanıyor", stdM("prio.dbMissing"), true
}

// FindDBMissing — son penceredeki "olmayan nesne" hataları, servis başına.
func (s *Store) FindDBMissing(ctx context.Context, now time.Time, also []string) (map[string][]ExcGroup, error) {
	return s.findExcHits(ctx, dbMissingSpec, now, also)
}
