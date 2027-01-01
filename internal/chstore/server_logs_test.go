package chstore

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"

	"github.com/cilcenk/coremetry/internal/config"
	"github.com/cilcenk/coremetry/migrations"
)

// withServerLogs — paket atomiğini kurar, test sonunda geri alır.
func withServerLogs(t *testing.T, st *ServerLogsState) {
	t.Helper()
	prev := serverLogsCur.Load()
	serverLogsCur.Store(st)
	t.Cleanup(func() { serverLogsCur.Store(prev) })
}

func TestServerLogsRegisteredDayOne(t *testing.T) {
	if tableDDLByName(canonicalTables(30, 30, 7), ServerLogsTable) != serverLogsDDL {
		t.Fatal("server_logs boot kataloğunda yok")
	}
	if !highVolumeTables[ServerLogsTable] || !tablesWithoutTraceID[ServerLogsTable] ||
		defaultShardPolicy[ServerLogsTable] != "cityHash64(host_name)" {
		t.Error("üç küme kaydı eksik")
	}
	if !slices.Contains(telemetryPurgeTables, ServerLogsTable) {
		t.Error("telemetri silme listesinde yok")
	}
	// Operatörün trace_id'li küresel shard anahtarı bütün olayları tek shard'a yığmamalı.
	s := &Store{cfg: config.CHConfig{ClusterName: "c", ShardKey: "cityHash64(trace_id)"}}
	if got := s.shardKeyFor(ServerLogsTable); got != "rand()" {
		t.Errorf("trace_id shard anahtarı → %q, want rand()", got)
	}
	single := (&Store{}).adaptDDL(serverLogsDDL)
	if len(single) != 1 || single[0] != serverLogsDDL {
		t.Error("tek düğümde DDL değişmeden geçmeli")
	}
	rest := withoutOptionalTableDDL(canonicalTables(30, 30, 7))
	if len(rest) != len(canonicalTables(30, 30, 7))-2 || tableDDLByName(rest, K8sEventsTable) != "" || tableDDLByName(rest, ServerLogsTable) != "" || tableDDLByName(rest, "logs") == "" {
		t.Error("withoutOptionalTableDDL yalnız iki isteğe bağlı tabloyu çıkarmalı")
	}
}

// 0018'i elle koşan operatör boot'un kuracağı tabloyla AYNISINI almalı.
func TestServerLogsMigrationMatchesBoot(t *testing.T) {
	raw, err := migrations.AllSQL.ReadFile("0018_server_logs.sql")
	if err != nil {
		t.Fatal(err)
	}
	norm := func(q string) string {
		q = strings.ReplaceAll(sqlNormalize(q), "`", "")
		q = strings.NewReplacer("( ", "(", " )", ")").Replace(q)
		return strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(q), ";"))
	}
	var got []string
	for _, q := range strings.Split(sqlNormalize(string(raw)), ";") {
		if q = norm(q); q != "" {
			got = append(got, q)
		}
	}
	s := &Store{cfg: config.CHConfig{ClusterName: "uptrace_all"}}
	want := s.adaptDDL(serverLogsDDL)
	if len(got) != 2 || len(want) != 2 {
		t.Fatalf("ifade sayısı: dosya %d, boot %d", len(got), len(want))
	}
	for i := range want {
		if w := norm(want[i]); got[i] != w {
			t.Errorf("ifade %d ayrıştı:\n dosya: %s\n  boot: %s", i, got[i], w)
		}
	}
}

// Konumsal kayma koruması: DDL kolon sırası = INSERT listesi = Append sırası,
// ve `logs` ile aynı 13 kolon.
func TestServerLogsColumnOrder(t *testing.T) {
	colRe := regexp.MustCompile(`(?m)^\s+([a-z_]+)\s+(?:String|DateTime64|UInt8|LowCardinality|Array)`)
	cols := func(ddl string) (out []string) {
		for _, m := range colRe.FindAllStringSubmatch(ddl, -1) {
			out = append(out, m[1])
		}
		return out
	}
	if got := cols(serverLogsDDL); !slices.Equal(got, serverLogsColumns) {
		t.Errorf("DDL %v\nINSERT %v", got, serverLogsColumns)
	}
	if got := cols(tableDDLByName(canonicalTables(30, 30, 7), "logs")); !slices.Equal(got, serverLogsColumns) {
		t.Errorf("logs kolonları ayrıştı: %v", got)
	}
	ts := time.Unix(1, 0)
	args := serverLogAppendArgs(&Log{
		TraceID: "trace_id", SpanID: "span_id", Time: ts, SeverityNum: 17, SeverityText: "severity_text",
		Body: "body", ServiceName: "service_name", HostName: "host_name",
		AttrKeys: []string{"attr_keys"}, AttrValues: []string{"attr_values"},
		ResKeys: []string{"res_keys"}, ResValues: []string{"res_values"}, ScopeName: "scope_name",
	})
	if len(args) != len(serverLogsColumns) {
		t.Fatalf("%d değer, %d kolon", len(args), len(serverLogsColumns))
	}
	for i, a := range args {
		switch v := a.(type) {
		case string:
			if v != serverLogsColumns[i] {
				t.Errorf("%d: %q kolonuna %q yazılıyor", i, serverLogsColumns[i], v)
			}
		case []string:
			if v[0] != serverLogsColumns[i] {
				t.Errorf("%d: %q kolonuna %q yazılıyor", i, serverLogsColumns[i], v[0])
			}
		case time.Time:
			if serverLogsColumns[i] != "time" {
				t.Errorf("%d: zaman yanlış kolonda", i)
			}
		case uint8:
			if serverLogsColumns[i] != "severity_num" {
				t.Errorf("%d: severity yanlış kolonda", i)
			}
		}
	}
}

func TestServerLogsStatusFrom(t *testing.T) {
	for _, c := range []struct {
		name                  string
		clustered             bool
		replicas, bare, local uint64
		ready                 bool
		with                  uint64
	}{
		{"tek düğüm, var", false, 1, 1, 0, true, 1},
		{"tek düğüm, yok", false, 1, 0, 0, false, 0},
		{"küme, her replikada", true, 4, 4, 4, true, 4},
		{"küme, bir replikada _local eksik", true, 4, 4, 3, false, 3},
		{"küme, sarmalayıcı eksik", true, 4, 3, 4, false, 3},
		{"replika sayısı okunamadı", true, 0, 0, 0, false, 0},
	} {
		got := serverLogsStatusFrom(c.clustered, c.replicas, c.bare, c.local)
		if got.Ready != c.ready || got.WithTable != c.with || got.Replicas != c.replicas {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	if q := optionalTableStatusSQL(ServerLogsTable, "c", false); strings.Count(q, "clusterAllReplicas('c'") != 2 || !strings.Contains(q, "skip_unavailable_shards = 0") {
		t.Errorf("küme yoklaması bütün replikaları sormalı, erişilemeyeni hata saymalı: %s", q)
	}
	// Bir makinede birden çok ClickHouse: ayrı makine adı değil, replika satırı sayılır.
	if q := optionalTableStatusSQL(ServerLogsTable, "c", false); strings.Contains(q, "hostName()") {
		t.Errorf("hostName() aynı makinedeki replikaları tek sayar: %s", q)
	}
}

// Küme adı boot DDL'inde tırnaklanır ve her ad geçer; yoklama daha dar olamaz.
func TestServerLogsTableStatusClusterNames(t *testing.T) {
	for name, quoted := range map[string]string{
		"prod_ch": "'prod_ch'", "prod-ch": "'prod-ch'", "ch.prod": "'ch.prod'", "2shards": "'2shards'", "a'b": "'a''b'",
	} {
		conn := &srvLogConn{status: [3]uint64{4, 4, 4}}
		st, err := (&Store{conn: conn, cfg: config.CHConfig{ClusterName: name}}).ServerLogsTableStatus(context.Background())
		if err != nil || !st.Ready {
			t.Errorf("%s: %+v, %v", name, st, err)
			continue
		}
		if !strings.Contains(conn.queries[0], "clusterAllReplicas("+quoted+", system.tables)") {
			t.Errorf("%s: %s", name, conn.queries[0])
		}
	}
}

func TestServerLogsNext(t *testing.T) {
	on := ServerLogsSettings{Enabled: true}
	ready := ServerLogsTableStatus{Ready: true}
	boom := errors.New("timeout")
	was := ServerLogsState{Settings: on, TableReady: true}
	for _, c := range []struct {
		name string
		prev ServerLogsState
		c    ServerLogsSettings
		st   ServerLogsTableStatus
		err  error
		want bool
	}{
		{"kapalı, tablo hazır", ServerLogsState{}, ServerLogsSettings{}, ready, nil, false},
		{"açık, tablo hazır", ServerLogsState{}, on, ready, nil, true},
		{"açık, tablo yok", was, on, ServerLogsTableStatus{}, nil, false},
		{"yoklama hatası: son bilinen (hazır) korunur", was, on, ServerLogsTableStatus{}, boom, true},
		{"yoklama hatası: hiç bilinmiyorsa kapalı", ServerLogsState{}, on, ServerLogsTableStatus{}, boom, false},
		{"yoklama hatası: önceki durum kapalıydı", ServerLogsState{TableReady: true}, on, ServerLogsTableStatus{}, boom, false},
		{"açıktan kapalıya", was, ServerLogsSettings{}, ready, nil, false},
	} {
		if got := serverLogsNext(c.prev, c.c, "", c.st, c.err, time.Now()).Routing(); got != c.want {
			t.Errorf("%s: routing=%v", c.name, got)
		}
	}
}

// Doğrulanamayan son an: okuma o ana dek kayıtların `logs`'a gitmiş
// olabileceğini buradan bilir.
func TestServerLogsUnconfirmedAt(t *testing.T) {
	on := ServerLogsSettings{Enabled: true}
	ready := ServerLogsTableStatus{Ready: true}
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	old := now.Add(-time.Hour)
	for _, c := range []struct {
		name string
		prev ServerLogsState
		c    ServerLogsSettings
		st   ServerLogsTableStatus
		err  error
		want time.Time
	}{
		{"hazır", ServerLogsState{}, on, ready, nil, time.Time{}},
		{"eksik replika", ServerLogsState{}, on, ServerLogsTableStatus{}, nil, now},
		{"yoklama hatası, son bilinen hazır", ServerLogsState{Settings: on, TableReady: true}, on, ready, errors.New("x"), now},
		{"yeniden hazır: an korunur", ServerLogsState{Settings: on, UnconfirmedAt: old}, on, ready, nil, old},
		{"kapatıldı", ServerLogsState{Settings: on, UnconfirmedAt: old}, ServerLogsSettings{}, ready, nil, time.Time{}},
		{"yeniden açıldı", ServerLogsState{UnconfirmedAt: old}, on, ready, nil, time.Time{}},
	} {
		if got := serverLogsNext(c.prev, c.c, "", c.st, c.err, now).UnconfirmedAt; !got.Equal(c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	withServerLogs(t, &ServerLogsState{Settings: on, TableReady: true})
	markServerLogsTableMissing(now)
	if st := CurrentServerLogs(); st.TableReady || !st.UnconfirmedAt.Equal(now) {
		t.Errorf("kod 60 sonrası %+v", st)
	}
}

func TestServerLogsSettingHelpers(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"": 3 * 24 * time.Hour, "bozuk": 3 * 24 * time.Hour, "0d": 3 * 24 * time.Hour,
		"30d": 30 * 24 * time.Hour, "48h": 48 * time.Hour,
	} {
		if got := serverLogsRetention(in); got != want {
			t.Errorf("serverLogsRetention(%q) = %s, want %s", in, got, want)
		}
	}
	now := time.Date(2026, 12, 25, 10, 0, 0, 5, time.UTC)
	old := now.Add(-time.Hour)
	for _, c := range []struct {
		name string
		prev ServerLogsSettings
		on   bool
		want time.Time
	}{
		{"kapalı → açık", ServerLogsSettings{}, true, now.Truncate(time.Second)},
		{"açık kalıyor", ServerLogsSettings{Enabled: true, EnabledSince: old}, true, old},
		{"açık → kapalı", ServerLogsSettings{Enabled: true, EnabledSince: old}, false, time.Time{}},
	} {
		if got := serverLogsEnabledSince(c.prev, c.on, now); !got.Equal(c.want) {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	for raw, want := range map[string]bool{"": true, `{"enabled":true}`: true, `{"enabled":false}`: false} {
		if c, ok := parseServerLogs([]byte(raw)); !ok || c.Enabled != want {
			t.Errorf("parseServerLogs(%q) = %v, beklenen %v (kayıt yoksa AÇIK, kayıtlı seçim korunur)", raw, c.Enabled, want)
		}
	}
	if _, ok := parseServerLogs([]byte("{")); ok {
		t.Error("bozuk blob ok=false")
	}
}

func TestServerLogsSQLBounds(t *testing.T) {
	from := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	q, args := serverLogsSQL(ServerLogQuery{Host: "SRV-01", Service: "svc", From: from, To: from.Add(time.Hour), SeverityMin: 17, Limit: 10}, "optimize_skip_unused_shards = 1")
	for _, want := range []string{
		"FROM server_logs WHERE host_name = ? AND time >= toDateTime64(?, 9, 'UTC') AND time <= toDateTime64(?, 9, 'UTC') AND service_name = ? AND severity_num >= ?",
		"ORDER BY time DESC LIMIT ? SETTINGS max_execution_time = 5, optimize_skip_unused_shards = 1",
	} {
		if !strings.Contains(sqlNormalize(q), want) {
			t.Errorf("SQL %q taşımıyor:\n%s", want, sqlNormalize(q))
		}
	}
	if len(args) != 6 || args[0] != "SRV-01" || args[3] != "svc" || args[4] != uint8(17) || args[5] != 10 {
		t.Errorf("args %v", args)
	}
	for _, lim := range []int{0, -1, ServerLogsMaxLimit + 1} {
		if _, a := serverLogsSQL(ServerLogQuery{Host: "h", Limit: lim}, ""); a[len(a)-1] != ServerLogsMaxLimit {
			t.Errorf("limit %d → %v", lim, a[len(a)-1])
		}
	}
	if q, a := serverLogsFirstSQL("h", from, from, "x = 1"); !strings.Contains(q, "ORDER BY time LIMIT 1)") || !strings.Contains(q, "max_execution_time") || len(a) != 3 {
		t.Errorf("varlık sorgusu sınırsız: %s", q)
	}
}

// ── sahte bağlantı ──────────────────────────────────────────────────────────

type srvLogConn struct {
	driver.Conn
	prepErr  map[string]error // INSERT hedefi → PrepareBatch hatası
	sendErr  map[string]error // INSERT hedefi → Send hatası
	execErr  func(q string) error
	status   [3]uint64 // replicas, server_logs, server_logs_local
	probeErr error
	settings map[string]string

	prepared []string
	rows     map[string]int
	execs    []string
	queries  []string
	saved    [][]any
}

var insertTargetRe = regexp.MustCompile(`INSERT INTO (\w+)`)

func (c *srvLogConn) PrepareBatch(_ context.Context, q string, _ ...driver.PrepareBatchOption) (driver.Batch, error) {
	tbl := insertTargetRe.FindStringSubmatch(q)[1]
	c.prepared = append(c.prepared, tbl)
	if err := c.prepErr[tbl]; err != nil {
		return nil, err
	}
	return &srvLogBatch{c: c, tbl: tbl}, nil
}

func (c *srvLogConn) Exec(_ context.Context, q string, _ ...any) error {
	c.execs = append(c.execs, q)
	if c.execErr != nil {
		return c.execErr(q)
	}
	return nil
}

func (c *srvLogConn) Query(_ context.Context, q string, _ ...any) (driver.Rows, error) {
	c.queries = append(c.queries, q)
	return nil, errors.New("sahte: okuma yok")
}

func (c *srvLogConn) QueryRow(_ context.Context, q string, args ...any) driver.Row {
	c.queries = append(c.queries, q)
	switch {
	case strings.Contains(q, "system_settings"):
		if v, ok := c.settings[args[0].(string)]; ok {
			return srvLogRow{vals: []any{v}}
		}
		return srvLogRow{err: errors.New("sql: no rows in result set")}
	case strings.Contains(q, "server_logs_local"):
		if c.probeErr != nil {
			return srvLogRow{err: c.probeErr}
		}
		return srvLogRow{vals: []any{c.status[0], c.status[1], c.status[2]}}
	}
	return srvLogRow{err: errors.New("sahte: beklenmeyen sorgu")}
}

type srvLogRow struct {
	driver.Row
	vals []any
	err  error
}

func (r srvLogRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	for i, d := range dest {
		switch p := d.(type) {
		case *string:
			*p = r.vals[i].(string)
		case *uint64:
			*p = r.vals[i].(uint64)
		default:
			return errors.New("beklenmeyen Scan hedefi")
		}
	}
	return nil
}

type srvLogBatch struct {
	driver.Batch
	c   *srvLogConn
	tbl string
	n   int
}

func (b *srvLogBatch) Append(v ...any) error {
	b.n++
	if b.tbl == "system_settings" {
		b.c.saved = append(b.c.saved, v)
	}
	return nil
}
func (b *srvLogBatch) Send() error {
	if err := b.c.sendErr[b.tbl]; err != nil {
		return err
	}
	if b.c.rows == nil {
		b.c.rows = map[string]int{}
	}
	b.c.rows[b.tbl] += b.n
	return nil
}

func TestInsertServerLogsMissingTableKeepsLogs(t *testing.T) {
	unknown := &clickhouse.Exception{Code: 60, Message: "Table default.server_logs does not exist"}
	noTable := &clickhouse.Exception{Code: 279, Message: "All connection tries failed. Log: \n\nThere is no table `default`.`server_logs_local` on server: ch-2:9000"}
	netDown := &clickhouse.Exception{Code: 279, Message: "All connection tries failed. Log: \n\nCode: 210. DB::NetException: Connection refused (ch-2:9000)"}
	other := &clickhouse.Exception{Code: 241, Message: "memory limit"}
	batch := []*Log{{Body: "a"}, {Body: "b"}}
	for _, c := range []struct {
		name         string
		errs         map[string]error // PrepareBatch
		sendErrs     map[string]error
		wantErr      bool
		wantRows     map[string]int
		wantFallback uint64
		wantRouting  bool
	}{
		{"tablo var", nil, nil, false, map[string]int{"server_logs": 2}, 0, true},
		{"tablo yok → logs", map[string]error{"server_logs": unknown}, nil, false, map[string]int{"logs": 2}, 2, false},
		{"bir shard'da _local yok (Send) → logs", nil, map[string]error{"server_logs": unknown}, false, map[string]int{"logs": 2}, 2, false},
		{"bir shard'da _local yok, bağlantı kurarken görüldü (279) → logs", nil, map[string]error{"server_logs": noTable}, false, map[string]int{"logs": 2}, 2, false},
		{"shard'a ulaşılamadı (279) → yedek yazım yok", nil, map[string]error{"server_logs": netDown}, true, nil, 0, true},
		{"Send'de başka hata → yedek yazım yok", nil, map[string]error{"server_logs": other}, true, nil, 0, true},
		{"tablo yok, logs da düştü → yeniden denenir", map[string]error{"server_logs": unknown, "logs": other}, nil, true, nil, 0, false},
		{"başka hata → yedek yazım yok", map[string]error{"server_logs": other}, nil, true, nil, 0, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			withServerLogs(t, &ServerLogsState{Settings: ServerLogsSettings{Enabled: true}, TableReady: true})
			conn := &srvLogConn{prepErr: c.errs, sendErr: c.sendErrs}
			before := ServerLogsFallbackRows()
			err := (&Store{conn: conn}).InsertServerLogs(context.Background(), batch)
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v", err)
			}
			for _, tbl := range []string{"server_logs", "logs"} {
				if conn.rows[tbl] != c.wantRows[tbl] {
					t.Errorf("%s: %d satır, want %d", tbl, conn.rows[tbl], c.wantRows[tbl])
				}
			}
			if got := ServerLogsFallbackRows() - before; got != c.wantFallback {
				t.Errorf("yedek sayaç %d, want %d", got, c.wantFallback)
			}
			if got := CurrentServerLogs().Routing(); got != c.wantRouting {
				t.Errorf("routing = %v, want %v", got, c.wantRouting)
			}
		})
	}
}

// Tablo hazır değilken kuyrukta kalan partiler server_logs'u denemez: her
// deneme sağlam shard'lara yeniden yazardı. Anahtar kapatıldıysa tablo yerinde,
// kabul edilmiş kayıtlar oraya yazılır.
func TestInsertServerLogsQueuedBatches(t *testing.T) {
	for _, c := range []struct {
		name string
		st   *ServerLogsState
		want string
	}{
		{"tablo hazır değil", &ServerLogsState{Settings: ServerLogsSettings{Enabled: true}}, "logs"},
		{"kapatıldı", &ServerLogsState{}, "server_logs"},
	} {
		withServerLogs(t, c.st)
		conn := &srvLogConn{}
		if err := (&Store{conn: conn}).InsertServerLogs(context.Background(), []*Log{{Body: "a"}}); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(conn.prepared, []string{c.want}) || conn.rows[c.want] != 1 {
			t.Errorf("%s: %v %v", c.name, conn.prepared, conn.rows)
		}
	}
}

// Kapatılmışsa yenileyici yalnız kendi ayarını okur: tablo yoklanmaz.
func TestLoadServerLogsOffProbesNothing(t *testing.T) {
	withServerLogs(t, nil)
	conn := &srvLogConn{settings: map[string]string{ServerLogsKey: `{"enabled":false}`}}
	if err := (&Store{conn: conn}).LoadServerLogs(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(conn.queries) != 1 || !strings.Contains(conn.queries[0], "system_settings") {
		t.Errorf("sorgular %v", conn.queries)
	}
	if CurrentServerLogs().Routing() {
		t.Error("yönlendirme açık")
	}
}

// Hiç ayar yazılmamış kurulum açık gelir: tablo hazırsa yazılır, değilse
// loglar `logs` yolunda kalır.
func TestLoadServerLogsDefaultOn(t *testing.T) {
	for _, withTable := range []uint64{2, 1} {
		withServerLogs(t, nil)
		conn := &srvLogConn{settings: map[string]string{}, status: [3]uint64{2, withTable, withTable}}
		if err := (&Store{conn: conn, cfg: config.CHConfig{ClusterName: "c"}}).LoadServerLogs(context.Background()); err != nil {
			t.Fatal(err)
		}
		if st := CurrentServerLogs(); !st.Settings.Enabled || st.Routing() != (withTable == 2) {
			t.Errorf("%d/2 replikada tablo: %+v", withTable, st)
		}
	}
}

func TestLoadServerLogsOn(t *testing.T) {
	withServerLogs(t, nil)
	reapplied := 0
	prevReapply := serverLogsReapplyRetention
	serverLogsReapplyRetention = func(*Store) { reapplied++ }
	t.Cleanup(func() { serverLogsReapplyRetention = prevReapply })
	conn := &srvLogConn{
		settings: map[string]string{ServerLogsKey: `{"enabled":true}`, ServerLogsRetentionKey: "30d"},
		status:   [3]uint64{4, 4, 3},
	}
	s := &Store{conn: conn, cfg: config.CHConfig{ClusterName: "c"}}
	ctx := context.Background()
	if err := s.LoadServerLogs(ctx); err != nil || CurrentServerLogs().Routing() {
		t.Fatalf("bir replikada tablo eksikken yönlendirme kapalı kalmalı (err %v)", err)
	}
	conn.status[2] = 4
	if err := s.LoadServerLogs(ctx); err != nil || !CurrentServerLogs().Routing() {
		t.Fatalf("tablo her replikada → açık (err %v)", err)
	}
	if err := s.LoadServerLogs(ctx); err != nil || reapplied != 1 {
		t.Errorf("tamamlanan tabloya saklama süresi bir kez uygulanmalı: %d (err %v)", reapplied, err)
	}
	if got := CurrentServerLogs().Retention; got != 30*24*time.Hour {
		t.Errorf("saklama ufku %s", got)
	}
	conn.probeErr = errors.New("timeout")
	if err := s.LoadServerLogs(ctx); err == nil || !CurrentServerLogs().Routing() {
		t.Errorf("yoklama hatası son bilineni bozmamalı (err %v)", err)
	}
	conn.settings[ServerLogsKey] = "{"
	if err := s.LoadServerLogs(ctx); err != nil || !CurrentServerLogs().Routing() {
		t.Errorf("bozuk blob son değeri korumalı (err %v)", err)
	}
}

// Kayıtlı önceki ayar döner (podun kopyası değil).
func TestSaveServerLogsReturnsStoredPrev(t *testing.T) {
	withServerLogs(t, nil) // bu podun kopyası: kapalı
	conn := &srvLogConn{settings: map[string]string{ServerLogsKey: `{"enabled":true,"enabledSince":"2026-12-01T00:00:00Z"}`}}
	prev, saved, err := (&Store{conn: conn}).SaveServerLogs(context.Background(), ServerLogsSettings{})
	if err != nil || !prev.Enabled || saved.Enabled {
		t.Errorf("prev %+v, saved %+v, err %v", prev, saved, err)
	}
}

// server_logs hiçbir replikada ya da birinde yoksa (kod 60; yoklama da
// düşebilir) saklama kaydı tamamlanır: ALTER denenir, değer kaydedilir.
// Başka hata ve başka tablo bugünkü gibi hatadır.
func TestSetRetentionServerLogsTableMissing(t *testing.T) {
	unknown := &clickhouse.Exception{Code: 60, Message: "There was an error on [ch-4:9000]: Table default.server_logs_local does not exist"}
	for _, c := range []struct {
		name    string
		cluster string
		alter   string // hata veren ALTER hedefi
		err     error
		wantErr bool
		saved   []string
	}{
		{"tablo var", "", "", nil, false, []string{"retention.logs=7d", "retention.server_logs=3d"}},
		{"tablo yok", "", "server_logs", unknown, false, []string{"retention.logs=7d", "retention.server_logs=3d"}},
		{"kümede bir replikada yok", "prod-ch", "server_logs_local", unknown, false, []string{"retention.logs=7d", "retention.server_logs=3d"}},
		{"server_logs'ta başka hata", "", "server_logs", &clickhouse.Exception{Code: 241}, true, []string{"retention.logs=7d"}},
		{"logs yok", "", "logs", unknown, true, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			alterRe := regexp.MustCompile("ALTER TABLE `?" + c.alter + "`? ")
			conn := &srvLogConn{probeErr: errors.New("timeout"), execErr: func(q string) error {
				if c.err != nil && alterRe.MatchString(q) {
					return c.err
				}
				return nil
			}}
			s := &Store{conn: conn, cfg: config.CHConfig{ClusterName: c.cluster}}
			err := s.SetRetention(context.Background(), RetentionSpec{Logs: "7d", ServerLogs: "3d"}, "a@example.test")
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v", err)
			}
			keys := []string(nil)
			for _, r := range conn.saved {
				keys = append(keys, r[0].(string)+"="+r[1].(string))
			}
			if !slices.Equal(keys, c.saved) {
				t.Errorf("kaydedilen ayarlar %v, want %v", keys, c.saved)
			}
			if all := strings.Join(conn.execs, "\n"); c.saved != nil && (!strings.Contains(all, "toDate(time) + INTERVAL 7 DAY") || !strings.Contains(all, "toDate(time) + INTERVAL 3 DAY")) {
				t.Errorf("ALTER eksik: %s", all)
			}
		})
	}
}
