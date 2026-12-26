package api

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// clickhouse_healthcheck_filltables.go — "Diski ne dolduruyor"un tablo dökümü:
// sunucu başına en büyük Coremetry tabloları (materialized view'ların gizli
// depoları view ADIYLA) ve ClickHouse'un kendi kayıt tablolarının en eski günü.
// Yalnız system.parts / system.tables üst verisi.

const (
	hcFillTop = 10
	// Özet tablolar Coremetry payının dörtte biriyse cümlede ayrı söylenir.
	hcSummarySharePct = 25.0
	// Kayıt tablosu: kullanılan diskin yirmide biri VE bir aydan uzun geçmiş.
	// Küçük tablo ya da kısa geçmiş disk planını değiştirmez.
	hcLogSharePct = 5.0
	hcLogKeepDays = 30
)

type fillTable struct {
	Host, Table    string
	System         bool
	Bytes, Rows    uint64
	Oldest, Newest string // bölüm; bölünmemişse boş
	OldestDay      string // kayıt tablosu; okunamadıysa boş
	AgeDays        int64
}

// innerOwners — host → gizli tablo → view. Host yoksa o düğümün view listesi
// okunamamıştır: "sahipsiz" denemez.
type innerOwners map[string]map[string]string

const orphanLabel = "sahipsiz özet tablo "

var systemLogRe = regexp.MustCompile(`_log(_\d+)?$`)

// tableLabel — SAF: gizli depo view adıyla anılır.
func (o innerOwners) tableLabel(host, table string) string {
	if name, ok := strings.CutPrefix(table, ".inner."); ok {
		return "özet tablo " + name
	}
	if !strings.HasPrefix(table, ".inner") {
		return table
	}
	views, ok := o[host]
	if !ok {
		return "özet tablo (adı okunamadı) " + table
	}
	if v := views[table]; v != "" {
		return "özet tablo " + v
	}
	return orphanLabel + table
}

func fillTableLine(label string, t fillTable) string {
	s := fmt.Sprintf("%s · %s: %s, %s satır", node(t.Host), label, trBytes(t.Bytes), trCount(t.Rows))
	if t.Oldest == "" {
		return s + ", bölünmemiş"
	}
	return s + ", en eski bölüm " + t.Oldest + ", en yeni " + t.Newest
}

// addFillTables — SAF: dökümü ayrıntıya, iki sonucu cümleye katar.
func addFillTables(c CHCheck, disks []chstore.DiskStat, tables []fillTable, owners innerOwners) CHCheck {
	if c.State == hcUnmeasured {
		return c
	}
	used, _, hosts := hostUsage(disks)
	var split, logText string
	var splitPct float64
	var logBytes uint64
	logs, orphan := 0, false
	for _, h := range hosts {
		var ours, sys []fillTable
		var sum, spans, hidden uint64
		for _, t := range tables {
			switch {
			case t.Host != h:
			case t.System:
				if systemLogRe.MatchString(t.Table) {
					sys = append(sys, t)
				}
			default:
				ours = append(ours, t)
				sum += t.Bytes
				if strings.HasPrefix(t.Table, ".inner") {
					hidden += t.Bytes
				} else if t.Table == "spans" || t.Table == "spans_local" {
					spans += t.Bytes
				}
			}
		}
		bySize := func(x []fillTable) {
			sort.SliceStable(x, func(i, j int) bool { return x[i].Bytes > x[j].Bytes })
		}
		bySize(ours)
		bySize(sys)
		var rest uint64
		for i, t := range ours {
			if i < hcFillTop {
				label := owners.tableLabel(h, t.Table)
				orphan = orphan || strings.HasPrefix(label, orphanLabel)
				c.Details = append(c.Details, fillTableLine(label, t))
			} else {
				rest += t.Bytes
			}
		}
		if n := len(ours) - hcFillTop; n > 0 {
			c.Details = append(c.Details, fmt.Sprintf("%s · diğer %d Coremetry tablosu: toplam %s", node(h), n, trBytes(rest)))
		}
		if sum > 0 {
			if p := float64(hidden) / float64(sum) * 100; p >= hcSummarySharePct && p > splitPct {
				splitPct = p
				split = fmt.Sprintf(" Coremetry'nin %s üzerindeki %s verisinin %s kadarı span, %s kadarı özet tablo (materialized view), kalanı %s.",
					node(h), trBytes(sum), trBytes(spans), trBytes(hidden), trBytes(sum-spans-hidden))
			}
		}
		var parts []string
		for _, t := range sys {
			day := "en eski günü okunamadı"
			if t.OldestDay != "" {
				day = "en eski gün " + t.OldestDay
			}
			parts = append(parts, t.Table+" "+trBytes(t.Bytes)+" ("+day+")")
			if t.OldestDay != "" && t.AgeDays > hcLogKeepDays && used[h] > 0 && float64(t.Bytes)/float64(used[h])*100 > hcLogSharePct {
				logs++
				if t.Bytes > logBytes {
					logBytes = t.Bytes
					logText = fmt.Sprintf(" ClickHouse'un kendi kayıt tablosu %s, %s üzerinde %s yer tutuyor ve %d günlük kayıt saklıyor; Coremetry'nin trace'leri bunun içinde değil, süresini sınırlamak DBA'nın sunucu ayarında vereceği karardır.",
						t.Table, node(h), trBytes(t.Bytes), t.AgeDays)
				}
			}
		}
		if len(parts) > 0 {
			c.Details = append(c.Details, node(h)+" · ClickHouse'un kendi kayıt tabloları: "+strings.Join(parts, "; "))
		}
	}
	if orphan {
		c.Details = append(c.Details, "Sahipsiz: bu sunucuda adıyla eşleşen bir view bulunamadı. Bu, silinebilir demek değildir: tabloyu başka bir view hâlâ dolduruyor olabilir. Elle silmeyin, önce \"Özet tablolar\" bölümünden doğrulayın.")
	}
	c.Sentence += split
	if logs > 0 {
		c.Sentence += logText
		if logs > 1 {
			c.Sentence += fmt.Sprintf(" Aynı durumda %d kayıt tablosu daha var, ayrıntıda yazılı.", logs-1)
		}
		// Yeşil satır kapalı durur; bu bilgi görünmeli.
		hcWorsen(&c, hcInfo)
		if c.Todo == "" {
			c.Todo = fillTodo["system"]
		}
	}
	return c
}

// ── Okuma ───────────────────────────────────────────────────────────

// hcFillTablesSQL — düğüm × tablo. Gün, zaman üst verisi boş (1970) kalan
// parçalarda sayılmaz.
func hcFillTablesSQL(cluster string) string {
	return `
		WITH minIf(if(toYear(min_date) > 1970, min_date, toDate(min_time)),
		           toYear(min_date) > 1970 OR toYear(min_time) > 1970) AS day
		SELECT hostName() AS host, database = 'system' AS sys, table,
		       sum(bytes_on_disk) AS bytes, sum(rows) AS row_count,
		       min(partition) AS oldest, max(partition) AS newest,
		       if(toYear(day) > 1970, toString(day), '') AS oldest_day,
		       toInt64(dateDiff('day', day, today())) AS age_days
		FROM ` + chMeasureSource(cluster, "system.parts") + `
		WHERE active AND (database = ? OR database = 'system')
		GROUP BY host, sys, table
		ORDER BY bytes DESC
		LIMIT 20000
		SETTINGS max_execution_time = 8`
}

// readFillTables — dökümü okur ve hükme katar. Döküm okunamazsa hüküm yeşil
// kalmaz; yalnız view adları okunamazsa tablolar ham adıyla listelenir.
func (s *Server) readFillTables(ctx context.Context, e hcEnv, c CHCheck, disks []chstore.DiskStat) CHCheck {
	q := hcFillTablesSQL(e.cluster)
	var tables []fillTable
	err := s.scanRows(ctx, q, []any{e.db}, func(scan func(...any) error) error {
		var t fillTable
		var sys uint8
		if err := scan(&t.Host, &sys, &t.Table, &t.Bytes, &t.Rows, &t.Oldest, &t.Newest, &t.OldestDay, &t.AgeDays); err != nil {
			return err
		}
		t.System = sys == 1
		if t.Oldest == "tuple()" {
			t.Oldest, t.Newest = "", ""
		}
		tables = append(tables, t)
		return nil
	})
	if err != nil {
		if c.State == hcOK || c.State == hcInfo {
			c.State = hcUnmeasured
			c.Sentence += " Tabloların tek tek boyu ölçülemedi."
			c.Todo = "Kontrolü yeniden çalıştırın; sürerse ayrıntıdaki hatayı DBA ile paylaşın."
		}
		c.Details = append(c.Details, "Tabloların tek tek boyu okunamadı: "+shortErr(err))
		return c
	}
	owners, oerr := s.store.InnerTableOwnersByHost(ctx)
	if oerr != nil {
		owners = nil
	}
	c = addFillTables(c, disks, tables, owners)
	if oerr != nil {
		c.Details = append(c.Details, "Özet tabloların view adları okunamadı: "+shortErr(oerr))
	}
	c.SQL = append(c.SQL, hcSQL(q))
	return c
}
