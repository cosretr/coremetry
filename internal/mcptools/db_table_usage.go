package mcptools

// db_table_usage.go — operatör isteği 2026-12-29: "db.system=oracle ve tablo
// adıyla geldiğimde bağlantı dizesini, veritabanı adını, kullanıcıyı, hangi
// uygulamalarda geçtiğini ve kaç kez çağrıldığını alayım." Okuma
// chstore.DBTableUsage (db_statement_summary_5m + örnek trace'ler).
//
// Yalnız DIŞ MCP istemcilerine (externalOnlyTools): isteyen dış ajan; sohbetin
// kompakt kataloğunda yer yok.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcp"
)

const (
	dbTableDefaultRangeS = 3600
	dbTableMinRangeS     = 300
	dbTableMaxRangeS     = 86400
	dbTableTimeout       = 18 * time.Second // MCP'nin 20 sn çağrı bütçesinin altında
	dbTableStmtRunes     = 400
	dbTableNameMax       = 128
	dbTableMaxConns      = 10
)

type dbTableUsageArgs struct {
	Table    string `json:"table"`
	DBSystem string `json:"db_system,omitempty"`
	Service  string `json:"service,omitempty"`
	RangeS   int    `json:"range_s,omitempty"`
	Limit    int    `json:"limit,omitempty"`
}

type dbTableConnRow struct {
	ConnectionString string `json:"db_connection_string,omitempty"`
	User             string `json:"db_user,omitempty"`
	DBName           string `json:"db_name,omitempty"`
	Server           string `json:"server,omitempty"`
	SampledCalls     uint64 `json:"sampled_calls"`
}

type dbTableAppRow struct {
	Service      string           `json:"service"`
	DBSystem     string           `json:"db_system"`
	DBName       string           `json:"db_name"`
	Calls        uint64           `json:"call_count"`
	Errors       uint64           `json:"error_count"`
	AvgMs        float64          `json:"avg_ms"`
	Statements   int              `json:"statement_count"`
	Connections  []dbTableConnRow `json:"connections"`
	MoreConnects bool             `json:"more_connections,omitempty"`
}

type dbTableStmtRow struct {
	Statement string   `json:"statement"`
	Hash      string   `json:"statement_hash"`
	Calls     uint64   `json:"call_count"`
	Errors    uint64   `json:"error_count"`
	AvgMs     float64  `json:"avg_ms"`
	Services  []string `json:"services"`
}

// normalizeDBTableArgs — SAF (tablo testli).
func normalizeDBTableArgs(a dbTableUsageArgs) (chstore.DBTableUsageQuery, int, int, error) {
	table := strings.TrimSpace(a.Table)
	if strings.Trim(table, " .\"`[]") == "" {
		return chstore.DBTableUsageQuery{}, 0, 0, errors.New("table gerekli (TABLO ya da SEMA.TABLO)")
	}
	if utf8.RuneCountInString(table) > dbTableNameMax || strings.ContainsAny(table, "\n\r;") {
		return chstore.DBTableUsageQuery{}, 0, 0, errors.New("table yalnız bir tablo adı olmalı (TABLO ya da SEMA.TABLO), sorgu metni değil")
	}
	rangeS := a.RangeS
	switch {
	case rangeS <= 0:
		rangeS = dbTableDefaultRangeS
	case rangeS < dbTableMinRangeS:
		rangeS = dbTableMinRangeS
	case rangeS > dbTableMaxRangeS:
		rangeS = dbTableMaxRangeS
	}
	return chstore.DBTableUsageQuery{
		Table: table, DBSystem: strings.ToLower(strings.TrimSpace(a.DBSystem)), Service: strings.TrimSpace(a.Service),
	}, rangeS, clampLimit(a.Limit, 20, 100), nil
}

func dbTableAvgMs(totalMs float64, calls uint64) float64 {
	if calls == 0 {
		return 0
	}
	return float64(int64(totalMs/float64(calls)*100+0.5)) / 100
}

// dbTableEnvelope — SAF (tablo testli): chstore sonucu → araç zarfı.
func dbTableEnvelope(q chstore.DBTableUsageQuery, rangeS, limit int, u chstore.DBTableUsage) map[string]any {
	var total, errs uint64
	for _, a := range u.Apps {
		total, errs = total+a.Calls, errs+a.Errors
	}
	apps := make([]dbTableAppRow, 0, min(limit, len(u.Apps)))
	noConn := false
	for i, a := range u.Apps {
		if i >= limit {
			break
		}
		r := dbTableAppRow{Service: a.Service, DBSystem: a.DBSystem, DBName: a.DBName, Calls: a.Calls, Errors: a.Errors,
			AvgMs: dbTableAvgMs(a.TotalMs, a.Calls), Statements: a.Statements, Connections: []dbTableConnRow{}}
		for j, c := range a.Connections {
			if j >= dbTableMaxConns {
				r.MoreConnects = true
				break
			}
			r.Connections = append(r.Connections, dbTableConnRow{ConnectionString: c.ConnectionString, User: c.User,
				DBName: c.DBName, Server: c.Server, SampledCalls: c.SampledSpans})
		}
		noConn = noConn || len(r.Connections) == 0
		apps = append(apps, r)
	}
	stmts := make([]dbTableStmtRow, 0, min(limit, len(u.Statements)))
	for i, s := range u.Statements {
		if i >= limit {
			break
		}
		stmts = append(stmts, dbTableStmtRow{Statement: truncateRunes(s.Statement, dbTableStmtRunes), Hash: s.Hash,
			Calls: s.Calls, Errors: s.Errors, AvgMs: dbTableAvgMs(s.TotalMs, s.Calls), Services: s.Services})
	}
	out := map[string]any{
		"table": q.Table, "db_system": q.DBSystem, "window_s": rangeS,
		"total_call_count": total, "total_error_count": errs,
		"applications": apps, "application_count": len(u.Apps),
		"statements": stmts, "statement_count": len(u.Statements),
		"has_more": len(u.Apps) > limit || len(u.Statements) > limit || u.Truncated,
	}
	notes := []string{}
	if len(u.Apps) == 0 {
		notes = append(notes, "no statement text in this window contains the table name — not proof the table is unused: widen range_s, check db_system, and note that calls whose span carries no statement text (e.g. some stored procedures) are not searchable")
	}
	if u.Truncated {
		notes = append(notes, "row cap reached: counts are a lower bound — pass service or a shorter range_s")
	}
	if u.ConnectionsUnread {
		notes = append(notes, "connection details could not be read on this installation (no exemplar traces in the statement summary)")
	} else if noConn {
		notes = append(notes, "an application with empty connections: its sample traces are no longer stored or not sampled — not proof it has no connection")
	}
	if len(notes) > 0 {
		out["notes"] = notes
	}
	return out
}

func dbTableUsageTool(d Deps) mcp.Tool {
	return mcp.Tool{
		Name:             "find_db_table_usage",
		ShortDescription: "Bir veritabanı TABLOSUNU hangi uygulamalar kullanıyor: bağlantı dizesi, veritabanı adı, kullanıcı, çağrı sayısı ve tabloya dokunan sorgular. Yalnız dış MCP istemcisi için.",
		WhenToUse:        "Which applications touch a database table, with which connection and user, and how many times.",
		WhenNot:          "Fleet-wide database health (get_db_health) or one service's own dependencies (downstream_calls).",
		Description: "Given a table name (and db_system, e.g. oracle), return who uses that table: per application (service, db_name) the call_count, errors, average duration and the " +
			"connections seen (db_connection_string, db_user, db_name, server), plus the SQL statements that touch the table with their own call_count. Both lists are sorted by call_count, highest first. " +
			"Use it for 'which app / connection / user hits table X and how often'. For fleet-wide database health use get_db_health; for one service's dependencies use downstream_calls. " +
			"MATCHING: the name is searched as a whole word, case-insensitively, in the SQL statement text, so a table that only appears in a JOIN is found too; a column or alias with the same name also matches — check `statements`. " +
			"COUNTS come from the 5-minute statement pre-aggregate and cover whole 5-minute buckets, so they can include up to 5 minutes before the requested start. " +
			"They count the spans Coremetry received: if traces are sampled before they reach it, the real number of executions is higher. " +
			"CONNECTIONS are read from a few sample traces per application, so the list can be incomplete; sampled_calls is how many sample calls showed that connection, NOT a call count. " +
			"A field is missing when the application's instrumentation does not send it; never guess it. " +
			"COST: one pre-aggregate read plus a narrow trace lookup. Always pass db_system when known (it prunes the read). Default window 1 hour, max 24 hours.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"table":     map[string]any{"type": "string", "description": "Table name, TABLE or SCHEMA.TABLE (the db.sql.table value). Case-insensitive, no wildcards. Required."},
				"db_system": map[string]any{"type": "string", "description": "db.system value, e.g. oracle, postgresql, mssql. Empty = all, slower."},
				"service":   map[string]any{"type": "string", "description": "Exact service.name to narrow to one application. Empty = all."},
				"range_s":   map[string]any{"type": "integer", "minimum": 0, "maximum": dbTableMaxRangeS, "description": "Lookback seconds, ending now. Default 3600; clamped to [300, 86400]."},
				"limit":     map[string]any{"type": "integer", "minimum": 1, "maximum": 100, "description": "Max applications and max statements. Default 20."},
			},
			"required": []string{"table"},
		},
		MinRole: "", // aynı veri /databases ve trace detayında viewer'a açık
		Handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			var a dbTableUsageArgs
			if len(raw) > 0 {
				if err := json.Unmarshal(raw, &a); err != nil {
					return nil, fmt.Errorf("decode args: %w", err)
				}
			}
			q, rangeS, limit, err := normalizeDBTableArgs(a)
			if err != nil {
				return nil, err
			}
			q.From, q.To = rangeWindow(ctx, rangeS)
			tctx, cancel := context.WithTimeout(ctx, dbTableTimeout)
			defer cancel()
			u, err := d.Store.DBTableUsage(tctx, q)
			if err != nil {
				if tctx.Err() != nil && ctx.Err() == nil {
					return nil, fmt.Errorf("find_db_table_usage timed out after %s — pass db_system / service or a shorter range_s", dbTableTimeout)
				}
				return nil, err
			}
			return dbTableEnvelope(q, rangeS, limit, u), nil
		},
	}
}
