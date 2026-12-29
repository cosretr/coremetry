package chstore

// db_table_usage.go — bir TABLO adının geçtiği sorgular: hangi servis, hangi
// veritabanı, kaç çağrı, hangi bağlantı ve kullanıcı (MCP find_db_table_usage).
//
// İki okuma, ikisi de sınırlı:
//  1. db_statement_summary_5m — tablo adı sorgu METNİNDE tam sözcük olarak
//     aranır (JOIN'deki ikinci tablo da bulunur; db.sql.table yalnız birini
//     taşır). Ham spans agregasyonu yok; çağrı sayıları buradan gelir.
//  2. ham spans — YALNIZ 1. adımın örnek trace kimlikleri + servis + sorgu
//     kimliği + pencere ile. Bağlantı dizesi ve kullanıcı MV'de yok; örnek
//     çağrılardan okunur, yani liste eksik olabilir (çağıran bunu söyler).

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	dbTableUsageRowCap      = 2000 // (servis, veritabanı, sorgu) satırı
	dbTableUsageTraceCap    = 300  // bağlantı okumasına giden örnek trace
	dbTableUsagePerApp      = 10   // (servis, veritabanı) başına örnek trace
	dbTableUsageConnRowsCap = 1000
)

// ErrDBTableUsageUnavailable — sorgu özeti (db_stmt_hash) bu kurulumda yok.
var ErrDBTableUsageUnavailable = errors.New("sorgu özeti (db_statement_summary_5m) bu kurulumda yok")

type DBTableUsageQuery struct {
	Table    string // TABLO ya da ŞEMA.TABLO; büyük/küçük harf duyarsız
	DBSystem string // boş = hepsi
	Service  string // boş = hepsi
	From, To time.Time
}

// DBTableConnection — örnek çağrılarda görülen bir bağlantı.
type DBTableConnection struct {
	ConnectionString string
	User             string
	DBName           string
	Server           string
	SampledSpans     uint64
}

type DBTableApp struct {
	Service, DBSystem, DBName string
	Calls, Errors             uint64
	TotalMs                   float64
	Statements                int
	Connections               []DBTableConnection
}

type DBTableStatement struct {
	Hash      string
	Statement string // '?' ile normalize
	Calls     uint64
	Errors    uint64
	TotalMs   float64
	Services  []string
}

type DBTableUsage struct {
	Apps       []DBTableApp       // çağrı sayısına göre, çoktan aza
	Statements []DBTableStatement // çağrı sayısına göre, çoktan aza
	// Truncated — satır tavanı doldu: toplamlar alt sınırdır.
	Truncated bool
	// ConnectionsUnread — örnek trace kolonu yok; bağlantı bilgisi okunamadı.
	ConnectionsUnread bool
}

// dbTablePattern — SAF: tablo adını tam sözcük olarak arayan RE2 deseni.
// Oracle adındaki $ ve # sözcük sayılır (ORDERS, ORDERS$ARC'a uymaz); şemalı
// yazımda parçalar tırnaklı olabilir ("APP"."ORDERS").
func dbTablePattern(table string) string {
	parts := strings.Split(table, ".")
	for i, p := range parts {
		parts[i] = regexp.QuoteMeta(strings.Trim(strings.TrimSpace(p), "\"`[]"))
	}
	const word = `[^A-Za-z0-9_$#]`
	return `(?i)(^|` + word + `)` + strings.Join(parts, "[\"`\\]]?\\s*\\.\\s*[\"`\\[]?") + `(` + word + `|$)`
}

func dbTableUsageSQL(where, exemplar string) string {
	// Takma adlar kolon adlarıyla çakışmaz (code 184, v0.8.362).
	return `
		SELECT db_system AS sys, db_name AS dbn, service_name AS svc, stmt_hash AS h,
		       anyMerge(sample_stmt_state)            AS stmt,
		       countMerge(span_count_state)           AS calls,
		       countIfMerge(error_count_state)        AS errs,
		       sumMerge(duration_sum_state) / 1e6     AS total_ms,
		       ` + exemplar + ` AS ex
		FROM db_statement_summary_5m
		` + where + `
		GROUP BY sys, dbn, svc, h
		HAVING match(stmt, ?)
		ORDER BY calls DESC
		LIMIT ?
		SETTINGS max_execution_time = 12`
}

// dbTableConnSQL — ham okuma; dört daraltıcı da zorunlu.
func dbTableConnSQL(shardSetting string) string {
	return `
		SELECT service_name AS svc, db_system AS sys,
		       coalesce(nullIf(attr_values[indexOf(attr_keys, 'db.name')], ''), 'default') AS dbn,
		       ` + promotedAttrExpr([]string{"db.connection_string", "db.connection.string"}) + ` AS conn,
		       ` + promotedAttrExpr([]string{"db.user", "db.user.name", "db_user"}) + ` AS usr,
		       ` + promotedAttrExpr([]string{"db.name", "db.namespace"}) + ` AS dbreal,
		       ` + promotedAttrExpr([]string{"server.address", "net.peer.name", "net.sock.peer.addr"}) + ` AS host,
		       ` + promotedAttrExpr([]string{"server.port", "net.peer.port"}) + ` AS port,
		       count() AS n
		FROM spans
		WHERE service_name IN (?)
		  AND time >= ? AND time <= ?
		  AND trace_id IN (?)
		  AND db_stmt_hash IN (?)
		GROUP BY svc, sys, dbn, conn, usr, dbreal, host, port
		ORDER BY n DESC
		LIMIT ?
		SETTINGS max_execution_time = 6, ` + shardSetting
}

type dbTableRow struct {
	sys, dbn, svc, stmt, ex string
	hash, calls, errs       uint64
	totalMs                 float64
}

type dbTableAppKey struct{ svc, sys, dbn string }

// foldDBTableRows — SAF: satırları uygulama ve sorgu listelerine toplar;
// bağlantı okuması için örnek trace, servis ve sorgu kimliklerini seçer.
func foldDBTableRows(rows []dbTableRow) (u DBTableUsage, traces, services []string, hashes []uint64) {
	apps, stmts := map[dbTableAppKey]*DBTableApp{}, map[uint64]*DBTableStatement{}
	perApp := map[dbTableAppKey]int{}
	seenT, seenS, seenH, seenHS := map[string]bool{}, map[string]bool{}, map[uint64]bool{}, map[string]bool{}
	for _, r := range rows {
		k := dbTableAppKey{r.svc, r.sys, r.dbn}
		a := apps[k]
		if a == nil {
			a = &DBTableApp{Service: r.svc, DBSystem: r.sys, DBName: r.dbn}
			apps[k] = a
		}
		a.Calls, a.Errors, a.TotalMs, a.Statements = a.Calls+r.calls, a.Errors+r.errs, a.TotalMs+r.totalMs, a.Statements+1
		st := stmts[r.hash]
		if st == nil {
			st = &DBTableStatement{Hash: strconv.FormatUint(r.hash, 10), Statement: NormalizeDBStatement(r.stmt)}
			stmts[r.hash] = st
		}
		st.Calls, st.Errors, st.TotalMs = st.Calls+r.calls, st.Errors+r.errs, st.TotalMs+r.totalMs
		if hs := st.Hash + "\x00" + r.svc; !seenHS[hs] {
			seenHS[hs] = true
			st.Services = append(st.Services, r.svc)
		}
		if r.ex == "" || perApp[k] >= dbTableUsagePerApp || (!seenT[r.ex] && len(traces) >= dbTableUsageTraceCap) {
			continue
		}
		perApp[k]++
		if !seenT[r.ex] {
			seenT[r.ex] = true
			traces = append(traces, r.ex)
		}
		if !seenS[r.svc] {
			seenS[r.svc] = true
			services = append(services, r.svc)
		}
		if !seenH[r.hash] {
			seenH[r.hash] = true
			hashes = append(hashes, r.hash)
		}
	}
	for _, a := range apps {
		u.Apps = append(u.Apps, *a)
	}
	sort.Slice(u.Apps, func(i, j int) bool {
		a, b := u.Apps[i], u.Apps[j]
		if a.Calls != b.Calls {
			return a.Calls > b.Calls
		}
		return a.Service+"\x00"+a.DBSystem+"\x00"+a.DBName < b.Service+"\x00"+b.DBSystem+"\x00"+b.DBName
	})
	for _, s := range stmts {
		u.Statements = append(u.Statements, *s)
	}
	sort.Slice(u.Statements, func(i, j int) bool {
		if u.Statements[i].Calls != u.Statements[j].Calls {
			return u.Statements[i].Calls > u.Statements[j].Calls
		}
		return u.Statements[i].Hash < u.Statements[j].Hash
	})
	return u, traces, services, hashes
}

// DBTableUsage — tablo adının geçtiği sorguların uygulama, bağlantı ve çağrı dökümü.
func (s *Store) DBTableUsage(ctx context.Context, q DBTableUsageQuery) (DBTableUsage, error) {
	if !s.hasDBStmtHashCol {
		return DBTableUsage{}, ErrDBTableUsageUnavailable
	}
	bucketStart := q.From.Truncate(5 * time.Minute)
	wc := slowQueriesMVWhere(bucketStart, q.To, q.DBSystem, "", q.Service)
	exemplar := "''"
	if s.hasDBStmtExemplarCols {
		exemplar = "argMaxMerge(slow_exemplar_state)"
	}
	sql := s.weighSQL(dbTableUsageSQL(wc.sql(), exemplar), bucketStart, "db_statement_summary_5m")
	rows, err := s.telemetryReadConn().Query(ctx, sql, append(wc.args, dbTablePattern(q.Table), dbTableUsageRowCap)...)
	if err != nil {
		return DBTableUsage{}, fmt.Errorf("db table usage: %w", err)
	}
	defer rows.Close()
	var list []dbTableRow
	for rows.Next() {
		var r dbTableRow
		if err := rows.Scan(&r.sys, &r.dbn, &r.svc, &r.hash, &r.stmt, &r.calls, &r.errs, &r.totalMs, &r.ex); err != nil {
			return DBTableUsage{}, err
		}
		r.totalMs = safeF(&r.totalMs)
		list = append(list, r)
	}
	// Yarıda kesilen sorgu "bu tabloyu kimse kullanmıyor" gibi görünmesin.
	if err := rows.Err(); err != nil {
		return DBTableUsage{}, fmt.Errorf("db table usage: %w", err)
	}
	u, traces, services, hashes := foldDBTableRows(list)
	u.Truncated = len(list) >= dbTableUsageRowCap
	u.ConnectionsUnread = !s.hasDBStmtExemplarCols
	if len(traces) == 0 {
		return u, nil
	}
	conns, err := s.dbTableConnections(ctx, bucketStart, q.To, traces, services, hashes)
	if err != nil {
		return DBTableUsage{}, err
	}
	for i := range u.Apps {
		a := &u.Apps[i]
		a.Connections = conns[dbTableAppKey{a.Service, a.DBSystem, a.DBName}]
	}
	return u, nil
}

// joinDBServer — SAF: bazı SDK'lar server.address'e portu da yazar.
func joinDBServer(host, port string) string {
	if host == "" || port == "" || strings.HasSuffix(host, ":"+port) {
		return host
	}
	return host + ":" + port
}

func (s *Store) dbTableConnections(ctx context.Context, from, to time.Time, traces, services []string, hashes []uint64) (map[dbTableAppKey][]DBTableConnection, error) {
	rows, err := s.telemetryReadConn().Query(ctx, dbTableConnSQL(s.shardSkipSetting()),
		services, from, to, traces, hashes, dbTableUsageConnRowsCap)
	if err != nil {
		return nil, fmt.Errorf("db table connections: %w", err)
	}
	defer rows.Close()
	out := map[dbTableAppKey][]DBTableConnection{}
	for rows.Next() {
		var k dbTableAppKey
		var c DBTableConnection
		var port string
		if err := rows.Scan(&k.svc, &k.sys, &k.dbn, &c.ConnectionString, &c.User, &c.DBName, &c.Server, &port, &c.SampledSpans); err != nil {
			return nil, err
		}
		c.Server = joinDBServer(c.Server, port)
		out[k] = append(out[k], c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("db table connections: %w", err)
	}
	return out, nil
}
