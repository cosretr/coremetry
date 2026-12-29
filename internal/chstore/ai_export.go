package chstore

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// AI dışa aktarım paketi (v0.10.2568) — AI Observability'nin prod verisini
// çevrimdışı inceleme için tek ZIP'te toplar (internal/api/ai_export_bundle.go).
// Tablo şeması sürümden sürüme büyüdüğü için (ai_calls'a 20+ ALTER) sütunlar
// system.columns'tan okunur: sabit SELECT listesi eski kurulumlarda kırılır,
// yeni sütunu da sessizce kaçırırdı. Her satır CH tarafında JSONEachRow
// olarak biçimlenir; Go tarafında tip eşlemesi yok.

// AIExportTable — paketteki bir tablo.
type AIExportTable struct {
	Name    string // CH tablo adı
	TimeCol string // pencere süzgeci sütunu (DateTime64 ya da Date)
	Final   bool   // ReplacingMergeTree: tekilleştirilmiş görünüm
}

// AIExportTables — paketin tablo listesi. Kayıt yeri tek; yeni bir AI tablosu
// buraya eklenmezse pakete girmez (bilerek: her tablo kişisel veri süzgecinden
// geçirilerek eklenir).
var AIExportTables = []AIExportTable{
	{Name: "ai_calls", TimeCol: "created_at"},
	{Name: "ai_feedback", TimeCol: "created_at", Final: true},
	{Name: "cosre_interactions", TimeCol: "created_at"},
	{Name: "cosre_signals", TimeCol: "created_at"},
	{Name: "cosre_answer_quality", TimeCol: "created_at", Final: true},
	{Name: "cosre_answer_grounding", TimeCol: "created_at", Final: true},
	{Name: "cosre_tool_quality", TimeCol: "day", Final: true},
	{Name: "ai_eval_runs", TimeCol: "started_at", Final: true},
}

// AIExportColumn — system.columns satırı.
type AIExportColumn struct{ Name, Type string }

// aiExportSelectSQL — SAF kurucu (test pini). Tüm sütunlar, tam sadakat
// (CLAUDE.md: PII maskeleme yok). false: zaman sütunu yok.
func aiExportSelectSQL(t AIExportTable, cols []AIExportColumn) (string, bool) {
	keep := make([]string, 0, len(cols))
	timeType := ""
	for _, c := range cols {
		if c.Name == t.TimeCol {
			timeType = c.Type
		}
		keep = append(keep, "`"+c.Name+"`")
	}
	if timeType == "" {
		return "", false
	}
	// Prod CH saat dilimi UTC değil: sınırlar açık UTC dönüşümüyle.
	lo := "toDateTime64(?, 9, 'UTC')"
	hi := "toDateTime64(?, 9, 'UTC')"
	if strings.HasPrefix(timeType, "Date") && !strings.HasPrefix(timeType, "DateTime") {
		lo, hi = "toDate("+lo+")", "toDate("+hi+")"
	}
	final := ""
	if t.Final {
		final = " FINAL"
	}
	q := fmt.Sprintf("SELECT formatRowNoNewline('JSONEachRow', %s) FROM %s%s WHERE `%s` >= %s AND `%s` <= %s ORDER BY `%s` LIMIT ? SETTINGS max_execution_time = 25",
		strings.Join(keep, ", "), t.Name, final, t.TimeCol, lo, t.TimeCol, hi, t.TimeCol)
	return q, true
}

// AIExportTableInfo — manifest girdisi.
type AIExportTableInfo struct {
	Table   string `json:"table"`
	Rows    int    `json:"rows"`
	Capped  bool   `json:"capped,omitempty"`
	Missing bool   `json:"missing,omitempty"`
	Error   string `json:"error,omitempty"`
}

// DumpAIExportTable — tabloyu [from, to] penceresinde satır satır fn'e akıtır
// (her satır tek JSON nesnesi, satır sonu yok). Tablo yoksa Missing döner,
// hata değil: eski kurulumda bazı CoSRE tabloları henüz oluşmamış olabilir.
func (s *Store) DumpAIExportTable(ctx context.Context, t AIExportTable, from, to time.Time, limit int, fn func(line string) error) (AIExportTableInfo, error) {
	info := AIExportTableInfo{Table: t.Name}
	rows, err := s.conn.Query(ctx, `SELECT name, type FROM system.columns
		WHERE database = currentDatabase() AND table = ? ORDER BY position`, t.Name)
	if err != nil {
		return info, err
	}
	var cols []AIExportColumn
	for rows.Next() {
		var c AIExportColumn
		if err := rows.Scan(&c.Name, &c.Type); err != nil {
			rows.Close()
			return info, err
		}
		cols = append(cols, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return info, err
	}
	if len(cols) == 0 {
		info.Missing = true
		return info, nil
	}
	q, ok := aiExportSelectSQL(t, cols)
	if !ok {
		info.Missing = true
		return info, nil
	}
	// Pencere GÜNLÜK dilimlerle okunur: istemci ReadTimeout'u 30 s, 30 günlük
	// ai_calls tek sorguda bunu aşabilir. Her dilim kendi 25 s tavanında.
	// Çağıran from'u UTC gece yarısına hizalar: Date sütunlu tabloda (day)
	// her dilim tam bir gün olur. limit+1: tavana takıldığını manifest'e yazmak için.
	for lo := from; lo.Before(to); lo = lo.Add(24 * time.Hour) {
		hi := lo.Add(24 * time.Hour)
		if hi.After(to) {
			hi = to
		}
		if err := s.dumpAIExportSlice(ctx, q, lo, hi, limit-info.Rows+1, &info, fn); err != nil {
			return info, err
		}
		if info.Capped {
			break
		}
	}
	return info, nil
}

func (s *Store) dumpAIExportSlice(ctx context.Context, q string, lo, hi time.Time, n int, info *AIExportTableInfo, fn func(string) error) error {
	data, err := s.conn.Query(ctx, q, chDateTime64Arg(lo), chDateTime64Arg(hi.Add(-time.Nanosecond)), n) // üst sınır dahil: bir ns geri, dilimler çakışmaz
	if err != nil {
		return err
	}
	defer data.Close()
	for data.Next() {
		if n == 1 { // bu satır limit+1'inci
			info.Capped = true
			return nil
		}
		var line string
		if err := data.Scan(&line); err != nil {
			return err
		}
		if err := fn(line); err != nil {
			return err
		}
		info.Rows++
		n--
	}
	return data.Err()
}
