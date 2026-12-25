package api

// /hosts tür + pod sunucusu (operatör 2026-12-25): yalnız bildirilen değer,
// düşen bölüm yanıtı kırmaz, okuma aralıkla büyümez.

import (
	"context"
	"errors"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
)

// fakeKindSource — eşzamanlı okumaya dayanıklı sahte metrik kaynağı.
type fakeKindSource struct {
	metricSource
	exists  map[string]bool
	keys    map[string][]string
	queryFn func(ctx context.Context, f chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error)

	mu      sync.Mutex
	filters []chstore.MetricQueryFilter
}

func (f *fakeKindSource) Name() string { return "vm" }
func (f *fakeKindSource) MetricExists(_ context.Context, name string) (bool, error) {
	return f.exists[name], nil
}
func (f *fakeKindSource) MetricAttrKeys(_ context.Context, metric, _ string, _ time.Duration) ([]string, error) {
	return f.keys[metric], nil
}
func (f *fakeKindSource) QueryMetric(ctx context.Context, q chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) {
	f.mu.Lock()
	f.filters = append(f.filters, q)
	f.mu.Unlock()
	return f.queryFn(ctx, q)
}

const jvmCPU = "jvm.cpu.recent_utilization"

func kindSource(fn func(ctx context.Context, f chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error)) *fakeKindSource {
	return &fakeKindSource{
		exists:  map[string]bool{chstore.HostSysMemUse: true, jvmCPU: true},
		keys:    map[string][]string{chstore.HostSysMemUse: {"host_name", "state", "os_type"}},
		queryFn: fn,
	}
}

func resolved(cid, ns, name, node string) entity.ResolvedPod {
	return entity.ResolvedPod{ClusterID: cid, Namespace: ns, Name: name, Node: node}
}

func kindOf(out *HostKinds, host string) HostKind {
	for _, k := range out.Hosts {
		if k.Host == host {
			return k
		}
	}
	return HostKind{}
}

var kindClusters = []hostCluster{{ID: "c1", Name: "cluster-a"}, {ID: "c2", Name: "cluster-b"}}

func TestBuildHostKinds(t *testing.T) {
	resetHostSysPlans()
	defer resetHostSysPlans()
	src := kindSource(func(_ context.Context, q chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) {
		switch {
		case q.Name == chstore.HostSysMemUse:
			return []chstore.SpanMetricSeries{
				sysSer(stackT0, 1, "win-01", "windows", ""),
				sysSer(stackT0, 1, "vm-01", "linux", ""),
				sysSer(stackT0, 1, "windows-rhel-jboss-01", "", ""),
			}, nil
		case len(q.Filters) == 0:
			return []chstore.SpanMetricSeries{
				sysSer(stackT0, 1, "vm-01", "linux", "Linux 4.18.0-513.el8.x86_64"),
				sysSer(stackT0, 1, "app-01", "linux", "Linux 5.14.0-362.el9.x86_64"),
			}, nil
		case q.Filters[0].Key == "process.command_args":
			return []chstore.SpanMetricSeries{sysSer(stackT0, 1, "vm-01"), sysSer(stackT0, 1, "eap-7d9f8b6c5-x2k9p")}, nil
		}
		return nil, nil
	})
	d := hostKindsDeps{
		src: src, clusters: kindClusters,
		pods: func(_ context.Context, cid string) ([]entity.ResolvedPod, error) {
			if cid == "c1" {
				return []entity.ResolvedPod{resolved("c1", "shop", "eap-7d9f8b6c5-x2k9p", "worker-1"), resolved("c1", "shop", "db-0", "worker-1")}, nil
			}
			return []entity.ResolvedPod{resolved("c2", "shop", "db-0", "worker-1")}, nil
		},
		agents: func(context.Context) ([]chstore.HostOS, error) {
			return []chstore.HostOS{
				{Host: "vm-01", Type: "linux", Text: "Red Hat Enterprise Linux 8.9 (Ootpa)"},
				{Host: "win-01", Type: "linux", Text: "başka makine"}, // tür çelişiyor → metrik kazanır
				{Host: "listede-yok", Type: "linux"},
			}, nil
		},
	}
	hosts := []string{"win-01", "vm-01", "app-01", "eap-7d9f8b6c5-x2k9p", "db-0", "windows-rhel-jboss-01"}
	out := buildHostKinds(context.Background(), d, hosts, stackT0)
	if len(out.Missing) != 0 {
		t.Fatalf("missing %+v", out.Missing)
	}
	for _, want := range []HostKind{
		{Host: "win-01", OSType: "windows"},
		// iki tür birden: RHEL (ajan kaydı) + JBoss (kendi başlatma komutu)
		{Host: "vm-01", OSType: "linux", OSText: "Red Hat Enterprise Linux 8.9 (Ootpa)", Middleware: []string{"jboss"}},
		{Host: "app-01", OSType: "linux", OSText: "Linux 5.14.0-362.el9.x86_64"},
		{Host: "eap-7d9f8b6c5-x2k9p", PodMatches: 1, Middleware: []string{"jboss"},
			Pod: &HostPodRef{ClusterID: "c1", Cluster: "cluster-a", Namespace: "shop", Name: "eap-7d9f8b6c5-x2k9p", Node: "worker-1"}},
		// aynı ad iki cluster'da: pod olduğu kesin, yeri değil
		{Host: "db-0", PodMatches: 2},
	} {
		if got := kindOf(out, want.Host); !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %+v\nwant %+v", want.Host, got, want)
		}
	}
	// Adı tür söyleyen ama öznitelik bildirmeyen host tür ALMAZ; listede olmayan eklenmez.
	if len(out.Hosts) != 5 {
		t.Errorf("hosts %+v", out.Hosts)
	}
	// Host düzeyi okuma çözülmüş etiketle, süreç okuması host.name ile; hepsi son 5 dk.
	for _, f := range src.filters {
		if f.To.Sub(f.From) != hostsRecentWindow || f.StepSeconds != 300 {
			t.Errorf("pencere %s..%s step %d", f.From, f.To, f.StepSeconds)
		}
		if want := map[bool]string{true: "host_name", false: "host.name"}[f.Name == chstore.HostSysMemUse]; f.GroupBy[0] != want {
			t.Errorf("%s host anahtarı %s, want %s", f.Name, f.GroupBy[0], want)
		}
	}
	if len(src.filters) != 5 {
		t.Errorf("sorgu sayısı %d, want 5 (bellek + JVM + 3 JBoss)", len(src.filters))
	}
}

// Yavaş cluster yalnız kendi pod'larını düşürür; öteki cluster ve öteki
// bölümler tam gelir, yanıt bütçeyi aşmaz.
func TestBuildHostKindsSlowAndFailedSources(t *testing.T) {
	resetHostSysPlans()
	defer resetHostSysPlans()
	src := kindSource(func(_ context.Context, q chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) {
		if q.Name == chstore.HostSysMemUse {
			return []chstore.SpanMetricSeries{sysSer(stackT0, 1, "win-01", "windows", "")}, nil
		}
		return nil, errors.New("too many series")
	})
	d := hostKindsDeps{
		src: src, clusters: kindClusters,
		pods: func(ctx context.Context, cid string) ([]entity.ResolvedPod, error) {
			if cid == "c2" {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return []entity.ResolvedPod{resolved("c1", "shop", "web-7d9f8b6c5-x2k9p", "worker-1"), resolved("c1", "shop", "db-0", "worker-2")}, nil
		},
		agents: func(context.Context) ([]chstore.HostOS, error) { return nil, errors.New("ch down") },
	}
	start := time.Now()
	out := buildHostKinds(context.Background(), d, []string{"win-01", "web-7d9f8b6c5-x2k9p", "db-0"}, stackT0)
	if el := time.Since(start); el > hostKindsPodBudget+3*time.Second {
		t.Fatalf("yavaş cluster yanıtı bekletti: %s", el)
	}
	want := []HostKindsGap{{Source: "agents", Reason: "error"}, {Source: "jboss", Reason: "error"}, {Source: "os", Reason: "error"},
		{Source: "pods", Cluster: "cluster-b", Reason: "timeout"}}
	if !reflect.DeepEqual(out.Missing, want) {
		t.Fatalf("missing %+v", out.Missing)
	}
	if k := kindOf(out, "win-01"); k.OSType != "windows" {
		t.Errorf("win-01 %+v", k)
	}
	if k := kindOf(out, "web-7d9f8b6c5-x2k9p"); k.Pod == nil || k.Pod.Node != "worker-1" {
		t.Errorf("sağlam cluster'ın pod'u: %+v", k)
	}
	// Sıra numaralı ad okunamayan cluster'da da olabilir: yer yazılmaz.
	if k := kindOf(out, "db-0"); k.PodMatches != 1 || k.Pod != nil {
		t.Errorf("db-0 %+v", k)
	}
}

// Thanos ve OpAMP hiç yokken de uç çalışır.
func TestBuildHostKindsNoSources(t *testing.T) {
	resetHostSysPlans()
	defer resetHostSysPlans()
	src := &fakeKindSource{queryFn: func(context.Context, chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) {
		return nil, errors.New("sorgu atılmamalı")
	}}
	out := buildHostKinds(context.Background(), hostKindsDeps{src: src}, []string{"h"}, stackT0)
	if out.Hosts == nil || len(out.Hosts) != 0 || out.Missing == nil || len(out.Missing) != 0 {
		t.Fatalf("%+v", out)
	}
}

func TestPodHostname(t *testing.T) {
	long := strings.Repeat("a", 62) + "-7d9f8b6c5-x2k9p"
	for in, want := range map[string]string{"web-0": "web-0", long: strings.Repeat("a", 62)} {
		if got := podHostname(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
	idx := &hostPodIndex{byHost: map[string][]HostPodRef{}}
	if n, ref := idx.match("yok"); n != 0 || ref != nil {
		t.Errorf("eşleşmeyen: %d %v", n, ref)
	}
}

func TestFoldHostOS(t *testing.T) {
	later := stackT0.Add(time.Minute)
	got := foldHostOS([][]chstore.SpanMetricSeries{
		{sysSer(stackT0, 1, "a", "windows", ""), sysSer(stackT0, 1, "shared", "linux", ""), sysSer(stackT0, 1, "shared", "windows", ""), sysSer(stackT0, 1, "", "linux", "")},
		{sysSer(stackT0, 1, "a", "linux", "x"), sysSer(stackT0, 1, "b", "linux", "eski"), sysSer(later, 1, "b", "linux", "yeni"), sysSer(stackT0, 1, "c", "", "")},
	})
	want := map[string]chstore.HostOS{"a": {Host: "a", Type: "windows"}, "b": {Host: "b", Type: "linux", Text: "yeni"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
}

func TestJBossEvidence(t *testing.T) {
	cmd, eng := regexp.MustCompile(`^(?:`+jbossCommandRe+`)$`), regexp.MustCompile(`^(?:`+jbossEngineRe+`)$`)
	for in, want := range map[string]bool{
		`["/usr/bin/java","-D[Standalone]","-Xmx2g"]`:                        true,
		`java -D[Server:node-1] -Xmx1g`:                                      true,
		`java -jar /opt/eap/jboss-modules.jar -mp /opt/eap/modules`:          true,
		`java -Dorg.jboss.boot.log.file=/opt/eap/server.log`:                 true,
		`java -Dorg.jboss.logging.provider=slf4j -jar app.jar`:               false,
		`java -jar /srv/jboss-reports/app.jar`:                               false,
		`java -Dspring.application.name=wildfly-client -jar /app/client.jar`: false,
	} {
		if cmd.MatchString(in) != want {
			t.Errorf("komut %q: want %v", in, want)
		}
	}
	for in, want := range map[string]bool{"WildFly": true, "JBoss EAP": true, "Tomcat": false} {
		if eng.MatchString(in) != want {
			t.Errorf("webengine %q: want %v", in, want)
		}
	}
}

func TestHostKindsKey(t *testing.T) {
	from, to := stackT0.Add(-time.Hour), stackT0
	base := hostKindsKey("vm", kindClusters, from, to)
	rev := slices.Clone(kindClusters)
	slices.Reverse(rev)
	if hostKindsKey("vm", rev, from, to) != base {
		t.Error("cluster sırası anahtarı değiştirmemeli")
	}
	for name, k := range map[string]string{
		"kaynak":  hostKindsKey("ch", kindClusters, from, to),
		"küme":    hostKindsKey("vm", kindClusters[:1], from, to),
		"digest":  hostKindsKey("vm", []hostCluster{{ID: "c1", Name: "cluster-a", digest: "x"}, kindClusters[1]}, from, to),
		"pencere": hostKindsKey("vm", kindClusters, from, to.Add(time.Hour)),
	} {
		if k == base {
			t.Errorf("%s anahtarı değiştirmeli", name)
		}
	}
}
