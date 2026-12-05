package chstore

// v0.10.2564 — sürüm = konteyner imaj tag'i (operatör kuralı). Sözleşme:
// service.version hiçbir zaman sürüm olarak çıkmaz; span'de tag yoksa
// rollout_events imajı kullanılır; aynı deploy iki kaynaktan görülürse tek
// satır; tag'i hiçbir kaynaktan bilinmeyen servisin service.version
// değişimi sürümsüz deploy olur.

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

const dmin = int64(time.Minute)

func TestBuildDeploys(t *testing.T) {
	from, to := int64(0), 1000*dmin
	t.Run("service.version anahtarı asla sürüm olarak çıkmaz", func(t *testing.T) {
		rows := []deployRow{{Service: "legacy", Key: "2.1.6.Final-redhat-00001", Tag: "", Ns: 10 * dmin, Spans: 5}}
		out := buildDeploys(rows, nil, nil, from, to)
		if len(out) != 1 || out[0].Version != "" {
			t.Fatalf("tag'siz servis sürümsüz deploy olmalı: %+v", out)
		}
		for _, e := range out {
			if strings.Contains(e.Version, "Final") {
				t.Fatalf("service.version sızdı: %+v", e)
			}
		}
	})
	t.Run("span'de tag yok: rollout_events imajı kullanılır, service.version tetiği düşer", func(t *testing.T) {
		rows := []deployRow{{Service: "legacy", Key: "2.1.6.Final", Tag: "", Ns: 50 * dmin}}
		imgs := map[string]*serviceImages{"legacy": {Known: true, Changes: []imageChange{
			{At: 1 * dmin, Tag: "r41", PrevTag: ""},     // ilk gözlem — deploy değil
			{At: 48 * dmin, Tag: "r42", PrevTag: "r41"}, // gerçek imaj değişimi
		}}}
		out := buildDeploys(rows, nil, imgs, from, to)
		if len(out) != 1 || out[0].Version != "r42" || out[0].FirstSeenNs != 48*dmin || out[0].Source != "rollout" {
			t.Fatalf("rollout imajından tek deploy r42 beklenirdi: %+v", out)
		}
	})
	t.Run("aynı deploy iki kaynaktan: tek satır, span zamanı + sayısı", func(t *testing.T) {
		rows := []deployRow{{Service: "api", Key: "1.4.0", Tag: "1.4.0", Ns: 103 * dmin, Spans: 900}}
		imgs := map[string]*serviceImages{"api": {Known: true, Changes: []imageChange{{At: 100 * dmin, Tag: "1.4.0", PrevTag: "1.3.9"}}}}
		out := buildDeploys(rows, nil, imgs, from, to)
		want := []RecentDeployEntry{{Service: "api", Version: "1.4.0", FirstSeenNs: 103 * dmin, SpanCount: 900}}
		if !reflect.DeepEqual(out, want) {
			t.Fatalf("got %+v want %+v", out, want)
		}
	})
	t.Run("aynı tag uzak zamanda: iki deploy", func(t *testing.T) {
		rows := []deployRow{{Service: "api", Key: "1.4.0", Tag: "1.4.0", Ns: 300 * dmin}}
		imgs := map[string]*serviceImages{"api": {Known: true, Changes: []imageChange{{At: 100 * dmin, Tag: "1.4.0", PrevTag: "1.3.9"}}}}
		if out := buildDeploys(rows, nil, imgs, from, to); len(out) != 2 {
			t.Fatalf("30 dk dışı iki ayrı deploy: %+v", out)
		}
	})
	t.Run("iki cluster'daki rollout: tek satır, erken zaman", func(t *testing.T) {
		imgs := map[string]*serviceImages{"api": {Known: true, Changes: []imageChange{
			{At: 110 * dmin, Tag: "2.0", PrevTag: "1.9"}, {At: 100 * dmin, Tag: "2.0", PrevTag: "1.9"},
		}}}
		out := buildDeploys(nil, nil, imgs, from, to)
		if len(out) != 1 || out[0].FirstSeenNs != 100*dmin {
			t.Fatalf("tek satır, 100. dk: %+v", out)
		}
	})
	t.Run("span tag'i bilinen serviste tag'siz satır (eski MV / tag'siz pod) düşer", func(t *testing.T) {
		rows := []deployRow{
			{Service: "api", Key: "9.9.9", Tag: "", Ns: 20 * dmin},
			{Service: "api", Key: "1.4.0", Tag: "1.4.0", Ns: 30 * dmin},
		}
		out := buildDeploys(rows, nil, nil, from, to)
		if len(out) != 1 || out[0].Version != "1.4.0" {
			t.Fatalf("yalnız tag'li deploy: %+v", out)
		}
	})
	t.Run("olay görüşmeyle eşleşir: olayın zamanı, görüşmenin tag'i", func(t *testing.T) {
		rows := []deployRow{{Service: "api", Key: "1.4.0", Tag: "1.4.0", Ns: 105 * dmin, Spans: 7}}
		evs := []deployEvent{{Service: "api", Ns: 100 * dmin}}
		out := buildDeploys(rows, evs, nil, from, to)
		want := []RecentDeployEntry{{Service: "api", Version: "1.4.0", FirstSeenNs: 100 * dmin, SpanCount: 7, Source: "event"}}
		if !reflect.DeepEqual(out, want) {
			t.Fatalf("got %+v want %+v", out, want)
		}
	})
	t.Run("eşleşmeyen olay sürümsüz deploy", func(t *testing.T) {
		out := buildDeploys(nil, []deployEvent{{Service: "war", Ns: 10 * dmin}}, nil, from, to)
		if len(out) != 1 || out[0].Version != "" || out[0].Source != "event" {
			t.Fatalf("sürümsüz olay deploy'u: %+v", out)
		}
	})
	t.Run("pencere dışı rollout görüşme değildir", func(t *testing.T) {
		imgs := map[string]*serviceImages{"api": {Known: true, Changes: []imageChange{{At: 2000 * dmin, Tag: "2.0", PrevTag: "1.9"}}}}
		if out := buildDeploys(nil, nil, imgs, from, to); len(out) != 0 {
			t.Fatalf("pencere dışı: %+v", out)
		}
	})
	t.Run("sonuç zamana göre artan", func(t *testing.T) {
		rows := []deployRow{
			{Service: "b", Key: "2", Tag: "2", Ns: 50 * dmin},
			{Service: "a", Key: "1", Tag: "1", Ns: 10 * dmin},
		}
		out := buildDeploys(rows, nil, nil, from, to)
		if out[0].Service != "a" || out[1].Service != "b" {
			t.Fatalf("ASC değil: %+v", out)
		}
	})
}

func TestRolloutImageChange(t *testing.T) {
	c := rolloutImageChange(
		[]string{"docker.io/istio/proxyv2:1.20.1", "registry.example/team/api:1.4.0"},
		[]string{"docker.io/istio/proxyv2:1.20.1", "registry.example/team/api:1.3.9"},
		"api", 5)
	if c.Tag != "1.4.0" || c.PrevTag != "1.3.9" || !c.deploy() {
		t.Fatalf("sidecar elenmeli, uygulama imajı: %+v", c)
	}
	if c := rolloutImageChange([]string{"r/api:latest"}, []string{"r/api:1.0"}, "api", 5); c.Tag != "" || c.deploy() {
		t.Fatalf("yer tutucu tag sürüm değil: %+v", c)
	}
}

func TestDeploysByServiceMap(t *testing.T) {
	got := deploysByServiceMap([]RecentDeployEntry{
		{Service: "a", Version: "v2", FirstSeenNs: 30},
		{Service: "a", Version: "", FirstSeenNs: 10},
		{Service: "b", Version: "x", FirstSeenNs: 1},
	})
	want := map[string][]spanDeploy{"a": {{"", 10}, {"v2", 30}}, "b": {{"x", 1}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v want %+v", got, want)
	}
}

// Sürüm ifadesi YALNIZ imaj tag'i; tespit anahtarı tag → service.version.
func TestVersionExprsImageTagOnly(t *testing.T) {
	for _, bad := range []string{"service.version", "helm.chart.version", "app_kubernetes_io_version", "labels.version"} {
		if strings.Contains(effectiveVersionExpr, bad) {
			t.Errorf("effectiveVersionExpr %q içeriyor — sürüm yalnız imaj tag'i", bad)
		}
		if bad != "service.version" && (strings.Contains(deployKeyExpr, bad) || strings.Contains(deployKeyWhere, bad)) {
			t.Errorf("deployKeyExpr/Where %q içeriyor — label halkaları düştü", bad)
		}
	}
	iTag := strings.Index(deployKeyExpr, "'container.image.tag'")
	iSvc := strings.Index(deployKeyExpr, "'service.version'")
	if iTag < 0 || iSvc < 0 || iTag > iSvc {
		t.Error("tespit anahtarı imaj tag'i → service.version sırasında olmalı")
	}
	ddl := canonicalMVDDL("service_version_5m")
	if !strings.Contains(ddl, "maxSimpleState(") || !strings.Contains(ddl, "AS image_tag") {
		t.Error("service_version_5m image_tag kolonunu yazmalı")
	}
	if !strings.Contains(weightMVDDL(ddl), "AS image_tag") {
		t.Error("ağırlıklı DDL image_tag'i korumalı")
	}
}

func TestSVTagSQLFor(t *testing.T) {
	if got := svTagSQLFor(serviceVersionMVSQL, true); !strings.Contains(got, "max(image_tag)") || strings.Contains(got, svTagSel) {
		t.Error("hazırken image_tag okunmalı")
	}
	if got := svTagSQLFor(serviceVersionMVSQL, false); strings.Contains(got, "image_tag") || strings.Contains(got, svTagSel) {
		t.Error("göç inmeden kolon anılmamalı")
	}
}

func TestSVImageTagDDL(t *testing.T) {
	if got := svImageTagInnerAlter(".inner_id.x", " ON CLUSTER c"); got != "ALTER TABLE `.inner_id.x` ON CLUSTER c ADD COLUMN IF NOT EXISTS image_tag SimpleAggregateFunction(max, String) CODEC(ZSTD(3))" {
		t.Errorf("inner alter: %s", got)
	}
	if got := svImageTagWrapperAlter("service_version_5m", ""); got != "ALTER TABLE service_version_5m ADD COLUMN IF NOT EXISTS image_tag SimpleAggregateFunction(max, String)" {
		t.Errorf("wrapper alter: %s", got)
	}
	if strings.Contains(svImageTagDDL(false), "w_span_count_state") || !strings.Contains(svImageTagDDL(true), "w_span_count_state") {
		t.Error("ağırlıklı biçim yalnız MV ağırlıklıyken")
	}
}

func TestRolloutImageRowsSQLBounded(t *testing.T) {
	for _, q := range []string{rolloutImageRowsSQL(0), rolloutImageRowsSQL(2), workloadsWithImagesSQL(2)} {
		for _, want := range []string{"LIMIT", "max_execution_time", "FINAL"} {
			if !strings.Contains(q, want) {
				t.Errorf("%q eksik: %s", want, q)
			}
		}
	}
	if !strings.Contains(rolloutImageRowsSQL(0), "toDateTime64(?, 3, 'UTC')") {
		t.Error("zaman sınırı açık UTC dönüşümüyle")
	}
}
