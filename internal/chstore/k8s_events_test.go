package chstore

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/config"
	"github.com/cilcenk/coremetry/migrations"
)

func TestK8sEventsRegisteredDayOne(t *testing.T) {
	if tableDDLByName(canonicalTables(30, 30, 7), K8sEventsTable) != k8sEventsDDL {
		t.Fatal("k8s_events boot kataloğunda yok")
	}
	if !highVolumeTables[K8sEventsTable] || !tablesWithoutTraceID[K8sEventsTable] ||
		defaultShardPolicy[K8sEventsTable] != "cityHash64(cluster, namespace)" {
		t.Error("üç küme kaydı eksik")
	}
	if !slices.Contains(telemetryPurgeTables, K8sEventsTable) {
		t.Error("telemetri silme listesinde yok")
	}
	if !strings.Contains(k8sEventsDDL, "INTERVAL 14 DAY") {
		t.Error("varsayılan saklama 14 gün olmalı")
	}
}

// 0019'u elle koşan operatör boot'un kuracağı tabloyla AYNISINI almalı.
func TestK8sEventsMigrationMatchesBoot(t *testing.T) {
	raw, err := migrations.AllSQL.ReadFile("0019_k8s_events.sql")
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
	want := (&Store{cfg: config.CHConfig{ClusterName: "uptrace_all"}}).adaptDDL(k8sEventsDDL)
	if len(got) != 2 || len(want) != 2 {
		t.Fatalf("ifade sayısı: dosya %d, boot %d", len(got), len(want))
	}
	for i := range want {
		if w := norm(want[i]); got[i] != w {
			t.Errorf("ifade %d ayrıştı:\n dosya: %s\n  boot: %s", i, got[i], w)
		}
	}
}

// Konumsal kayma koruması: DDL sırası = INSERT listesi = Append sırası.
func TestK8sEventsColumnOrder(t *testing.T) {
	var ddl []string
	for _, m := range regexp.MustCompile(`(?m)^\s+([a-z_]+)\s+(?:String|DateTime64|UInt32|LowCardinality|Array)`).FindAllStringSubmatch(k8sEventsDDL, -1) {
		ddl = append(ddl, m[1])
	}
	if !slices.Equal(ddl, k8sEventsColumns) {
		t.Errorf("DDL %v\nINSERT %v", ddl, k8sEventsColumns)
	}
	args := k8sEventAppendArgs(&K8sEvent{
		Cluster: "cluster", Namespace: "namespace", Kind: "kind", Name: "name", Time: time.Unix(1, 0),
		Type: "type", Reason: "reason", Message: "message", Count: 7, EventUID: "event_uid", ObjectUID: "object_uid",
		Node: "node", Component: "component",
		AttrKeys: []string{"attr_keys"}, AttrValues: []string{"attr_values"}, ResKeys: []string{"res_keys"}, ResValues: []string{"res_values"},
	})
	if len(args) != len(k8sEventsColumns) {
		t.Fatalf("%d değer, %d kolon", len(args), len(k8sEventsColumns))
	}
	for i, a := range args {
		got := ""
		switch v := a.(type) {
		case string:
			got = v
		case []string:
			got = v[0]
		case time.Time:
			got = "time"
		case uint32:
			got = "count"
		}
		if got != k8sEventsColumns[i] {
			t.Errorf("%d: %q kolonuna %q yazılıyor", i, k8sEventsColumns[i], got)
		}
	}
}

func TestParseK8sEvents(t *testing.T) {
	for _, c := range []struct {
		raw         string
		enabled, ok bool
	}{{"", true, true}, {`{"enabled":false}`, false, true}, {`{"enabled":true}`, true, true}, {"{", false, false}} {
		got, ok := parseK8sEvents([]byte(c.raw))
		if got.Enabled != c.enabled || ok != c.ok {
			t.Errorf("%q → %v %v", c.raw, got.Enabled, ok)
		}
	}
}

func TestK8sEventsNext(t *testing.T) {
	on, day := K8sEventsSettings{Enabled: true}, 24*time.Hour
	ready := K8sEventsState{Settings: on, TableReady: true}
	probeErr := errors.New("zaman aşımı")
	for _, c := range []struct {
		name      string
		prev      K8sEventsState
		set       K8sEventsSettings
		retention string
		st        ServerLogsTableStatus
		err       error
		despite   bool
		want      bool
		wantRet   time.Duration
	}{
		{"hazır", K8sEventsState{}, on, "", ServerLogsTableStatus{Ready: true}, nil, false, true, 14 * day},
		{"tablo eksik", ready, on, "30d", ServerLogsTableStatus{}, nil, false, false, 30 * day},
		{"yoklama hatası son değeri korur", ready, on, "36h", ServerLogsTableStatus{}, probeErr, false, true, 36 * time.Hour},
		{"ilk yoklama hatası", K8sEventsState{Settings: on}, on, "", ServerLogsTableStatus{}, probeErr, false, false, 14 * day},
		{"ilk yoklama hatası, tablo kullanılabilir", K8sEventsState{Settings: on}, on, "", ServerLogsTableStatus{}, probeErr, true, true, 14 * day},
		{"kapalı", ready, K8sEventsSettings{}, "", ServerLogsTableStatus{Ready: true}, nil, false, false, 14 * day},
	} {
		got := k8sEventsNext(c.prev, c.set, c.retention, c.st, c.err, c.despite)
		if got.TableReady != c.want || got.Retention != c.wantRet || got.Settings != c.set {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

// Bir replika kapalıyken yeni pod okumayı kapalı tutmaz; "tablo yok" cevabı ise
// kesindir ve yazma denemesine bakılmaz.
func TestK8sEventsReadyDespiteUnreachableReplica(t *testing.T) {
	bad := errors.New("x")
	for _, c := range []struct {
		name  string
		st    ServerLogsTableStatus
		stErr error
		rwErr error
		want  bool
	}{
		{"cevap verenlerde var, kullanılabiliyor", ServerLogsTableStatus{Ready: true, Replicas: 1, WithTable: 1}, nil, nil, true},
		{"cevap veren replikada yok", ServerLogsTableStatus{Replicas: 2, WithTable: 1}, nil, nil, false},
		{"ikinci yoklama da düştü, kullanılabiliyor", ServerLogsTableStatus{}, bad, nil, true},
		{"okunamıyor ya da yazılamıyor", ServerLogsTableStatus{Ready: true, Replicas: 1, WithTable: 1}, nil, bad, false},
	} {
		if got := k8sEventsReadyDespite(func() (ServerLogsTableStatus, error) { return c.st, c.stErr }, func() error { return c.rwErr }); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	if q := optionalTableStatusSQL(K8sEventsTable, "c", true); !strings.Contains(q, "skip_unavailable_shards = 1") {
		t.Errorf("kapalı replika atlanmalı:\n%s", q)
	}
}

func TestOptionalTableStatusSQLNamesItsTable(t *testing.T) {
	q := optionalTableStatusSQL(K8sEventsTable, "c-1", false)
	if strings.Contains(q, "server_logs") || strings.Count(q, "'k8s_events'") != 2 || strings.Count(q, "'k8s_events_local'") != 2 {
		t.Errorf("yoklama yanlış tabloya bakıyor:\n%s", q)
	}
}

// Kapalıyken tabloyu yoklamaz: conn nil
// olan Store'da yoklama panik olurdu.
func TestApplyK8sEventsOffProbesNothing(t *testing.T) {
	prev := k8sEventsCur.Load()
	t.Cleanup(func() { k8sEventsCur.Store(prev) })
	ctx := WithSettingsSnapshot(context.Background(), NewSettingsSnapshot(map[string][]byte{K8sEventsRetentionKey: []byte("2d")}))
	if err := (&Store{}).applyK8sEvents(ctx, K8sEventsSettings{}); err != nil {
		t.Fatal(err)
	}
	if st := CurrentK8sEvents(); st.Settings.Enabled || st.TableReady || st.Retention != 2*24*time.Hour {
		t.Errorf("durum %+v", st)
	}
}

// Okumalar: cluster eşitliği, zaman sınırı, süre tavanı; takma ad kolonu gölgelemez.
func TestK8sEventsReadSQLPins(t *testing.T) {
	for name, q := range map[string]string{"en yeni": k8sEventsNewestSQL, "nesne": k8sObjectEventsSQL} {
		for _, want := range []string{"WHERE cluster = ?", "time >= toDateTime64(?, 9, 'UTC')", "time <= toDateTime64(?, 9, 'UTC')", "LIMIT", "max_execution_time"} {
			if !strings.Contains(q, want) {
				t.Errorf("%s: %q yok", name, want)
			}
		}
		if regexp.MustCompile(`(?i) AS (count|time|type|reason|message)\b`).MatchString(q) {
			t.Errorf("%s: takma ad kolon adını gölgeliyor", name)
		}
	}
	for _, want := range []string{"namespace = ? AND name = ? AND kind = ?", "GROUP BY event_uid", "max(count), max(time)"} {
		if !strings.Contains(k8sObjectEventsSQL, want) {
			t.Errorf("nesne okuması: %q yok", want)
		}
	}
}
