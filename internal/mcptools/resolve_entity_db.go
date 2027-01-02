package mcptools

// resolve_entity_db.go — sohbette veritabanı ADI çözümü. Varlık kataloğundaki
// veritabanı düğümleri instance adıdır; operatörün söylediği ad ("SHOPDB")
// yalnız DB özetindedir. Katalogda o ad yalnız bir kuyruğun içinde geçtiğinden
// ("kafka:cdc.shopdb.events") metin kuyruğa çözülüyordu.

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/entity"
)

const resolveDBTimeout = 5 * time.Second

var (
	resolveDBWordRe = regexp.MustCompile(`(?i)(^|\s)(veritaban\p{L}*|database|db)(['’]\p{L}+)?(\s|$)`)
	// resolveDBUserRe — veritabanı kullanıcısı biçimli ad ("APP_USER").
	resolveDBUserRe = regexp.MustCompile(`(^|\s)([A-Z][A-Z0-9]*(?:_[A-Z0-9]+)+)(\s|['’]|$)`)
)

// preferDatabase — SAF: metnin tam adlı veritabanları. "veritabanı" denmişse
// yalnız onlar; denmemişse öteki türlerden yalnız tam ad eşleri yanında kalır.
func preferDatabase(text string, cands []EntityCandidate, rows []DBHealthRow) []EntityCandidate {
	said := resolveDBWordRe.MatchString(text)
	name := strings.TrimSpace(resolveDBWordRe.ReplaceAllString(text, " "))
	if i := strings.IndexAny(name, "'’"); i > 0 {
		name = name[:i]
	}
	if name == "" || strings.EqualFold(name, "default") {
		return cands
	}
	var dbs []EntityCandidate
	for _, t := range MatchDBTargets(rows, name) {
		c := EntityCandidate{Kind: entity.TypeDatabase, Name: t.String(), Score: 100, Match: "exact"}
		dbs = append(dbs, c)
	}
	if len(dbs) == 0 || said {
		if len(dbs) > 0 {
			return dbs
		}
		return cands
	}
	var out []EntityCandidate
	for _, c := range cands {
		if c.Score >= 100 && c.Kind != entity.TypeDatabase {
			out = append(out, c)
		}
	}
	return append(out, dbs...)
}

// resolveDatabases — sohbet: tam servis adına çözülmeyen (ya da "veritabanı"
// diyen) metin için DB özetine bakar. Okunamazsa adaylar aynen kalır.
func resolveDatabases(ctx context.Context, d Deps, text string, cands []EntityCandidate) []EntityCandidate {
	if d.Store == nil || (len(cands) > 0 && cands[0].Score >= 100 && !resolveDBWordRe.MatchString(text)) {
		return cands
	}
	rctx, cancel := context.WithTimeout(ctx, resolveDBTimeout)
	defer cancel()
	from, to := rangeWindow(ctx, 3600)
	data, err := ReadDBHealth(rctx, d, from, to, 0)
	if err != nil {
		return cands
	}
	return preferDatabase(text, cands, data.Rows)
}

const (
	resolveDBHint     = "Bu bir veritabanı: sağlığı için get_db_health database=<ad>, bağlanan kullanıcılar ve hataları için top_errors breakdown=db_users database=<ad>."
	resolveDBUserHint = "Bu ad veritabanı kullanıcısı olabilir: top_errors breakdown=db_users db_user=<ad> ile bak."
)
