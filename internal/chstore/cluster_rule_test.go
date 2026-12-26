package chstore

// S3 (docs/frontend/explore-ab-plan.md "Cluster adı kuralı").

import (
	"fmt"
	"strings"
	"testing"
)

func setKnown(t *testing.T, names ...string) {
	t.Helper()
	prev := knownClusters.Load()
	t.Cleanup(func() { knownClusters.Store(prev) })
	SetKnownClusters(names)
}

func TestClusterRuleExpr(t *testing.T) {
	setSplitCols(t, true, nil)
	setKnown(t, "ocp-a", "ocp-b")
	want := "multiIf(cluster != '', toString(cluster), deploy_env IN (?), toString(deploy_env), " +
		"startsWith(deploy_env, 'prod-') AND substring(deploy_env, 6) IN (?), substring(deploy_env, 6), " +
		"endsWith(deploy_env, '-prod') AND substring(deploy_env, 1, length(deploy_env) - 5) IN (?), substring(deploy_env, 1, length(deploy_env) - 5), '')"
	got, args := groupKeyExpr(ClusterRuleKey, true)
	if got != "toString("+want+")" || len(args) != 3 {
		t.Fatalf("bölme = %q %v", got, args)
	}
	for _, a := range args {
		if fmt.Sprint(a) != "[ocp-a ocp-b]" {
			t.Errorf("bağlar = %v", args)
		}
	}
	f, fargs, err := FilterExpr{Key: ClusterRuleKey, Op: "=", Values: []string{"ocp-a"}}.SQL()
	if err != nil || f != want+" = ?" || len(fargs) != 4 || fargs[3] != "ocp-a" {
		t.Errorf("süzgeç = %q %v %v", f, fargs, err)
	}
}

// Ad listesi yoksa ya da okunamadıysa: düz cluster kolonu, hata yok.
func TestClusterRuleWithoutKnownNames(t *testing.T) {
	setSplitCols(t, true, nil)
	setKnown(t)
	if got, args := groupKeyExpr(ClusterRuleKey, true); got != "toString(cluster)" || len(args) != 0 {
		t.Errorf("%q %v", got, args)
	}
	if KnownClustersDigest() != "" {
		t.Error("boş küme özeti boş olmalı")
	}
}

// Kolon yoksa altı yazımlı türetme; alias self-join'de her kolon nitelenir.
func TestClusterRuleNoColumnAndAlias(t *testing.T) {
	setSplitCols(t, false, nil)
	setKnown(t, "ocp-a")
	got, _ := groupKeyExpr(ClusterRuleKey, true)
	if !strings.Contains(got, "res_values[indexOf(res_keys, 'k8s.cluster.name')]") || strings.Contains(got, "(cluster !=") {
		t.Errorf("%q", got)
	}
	for _, ready := range []bool{true, false} {
		clusterColReady.Store(ready)
		f, _, err := FilterExpr{Key: ClusterRuleKey, Op: "=", Values: []string{"x"}}.SQLAliased("c")
		if err != nil {
			t.Fatal(err)
		}
		bare := strings.NewReplacer("c.cluster", "", "c.deploy_env", "", "c.res_values", "", "c.res_keys", "", "c.attr_values", "", "c.attr_keys", "").Replace(f)
		for _, col := range []string{"deploy_env", "res_values", "res_keys", "attr_values", "attr_keys", "(cluster"} {
			if strings.Contains(bare, col) {
				t.Errorf("ready=%v nitelenmemiş %s: %q", ready, col, f)
			}
		}
	}
}

func TestClusterRuleOps(t *testing.T) {
	setSplitCols(t, true, nil)
	setKnown(t, "ocp-a")
	for _, c := range []struct {
		op   string
		vals []string
		tail string
		n    int
	}{
		{"!=", []string{"a"}, " != ?", 4}, {"IN", []string{"a", "b"}, " IN (?,?)", 5},
		{"NOT IN", []string{"a"}, " NOT IN (?)", 4}, {"LIKE", []string{"a"}, " LIKE ?", 4},
		{OpNotHas, []string{"a"}, " NOT IN (?)", 4},
		{"EXISTS", nil, " != '')", 3}, {"NOT EXISTS", nil, " != '')", 3},
	} {
		sql, args, err := FilterExpr{Key: ClusterRuleKey, Op: c.op, Values: c.vals}.SQL()
		if err != nil || !strings.HasSuffix(sql, c.tail) || len(args) != c.n || strings.Count(sql, "?") != c.n {
			t.Errorf("%s: %q %v %v", c.op, sql, args, err)
		}
	}
}

func TestSetKnownClusters(t *testing.T) {
	setKnown(t, " b ", "a", "", "b")
	d := KnownClustersDigest()
	if got := strings.Join(knownClusterNames(), ","); got != "a,b" {
		t.Errorf("adlar = %q", got)
	}
	SetKnownClusters([]string{"a", "b"})
	if KnownClustersDigest() != d {
		t.Error("sıra özeti değiştirmemeli")
	}
	SetKnownClusters([]string{"a", "c"})
	if KnownClustersDigest() == d {
		t.Error("aynı sayıda farklı ad aynı özeti verdi")
	}
	SetKnownClusters([]string{"ab"})
	x := KnownClustersDigest()
	SetKnownClusters([]string{"a", "b"})
	if KnownClustersDigest() == x {
		t.Error("ayraç yok")
	}
	// Sınır: önce gelen (kayıt) adları kalır.
	many := make([]string, 1000)
	for i := range many {
		many[i] = fmt.Sprintf("c-%04d", i)
	}
	SetKnownClusters(append([]string{"zz-kayit"}, many...))
	names := knownClusterNames()
	if len(names) != maxKnownClusters || names[len(names)-1] != "zz-kayit" {
		t.Errorf("%d ad, son %q", len(names), names[len(names)-1])
	}
}

// Servis kapsamıyla birlikte cluster, servisin KENDİ span'inin kimliğidir: trace'in
// başka bir servisindeki cluster listeyi genişletmez (düz `cluster` ile aynı).
func TestClusterRuleChipIsSpanIdentity(t *testing.T) {
	if traceScopedChipKey(ClusterRuleKey) || traceScopedChipKey("cluster") {
		t.Error("cluster çipi trace düzeyine kaydı")
	}
}

func TestToClusterRule(t *testing.T) {
	gb, ok := ClusterRuleGroupBy([]string{"service.name", "cluster", "resource.k8s.cluster.name"})
	// İkisi aynı boyut: tek sütun değil, konum korunur (FE sütun sayısı bekler).
	if !ok || strings.Join(gb, ",") != "service.name,"+ClusterRuleKey+","+ClusterRuleKey {
		t.Errorf("groupBy = %v %v", gb, ok)
	}
	if _, ok := ClusterRuleGroupBy([]string{"service.name", "resource.cluster"}); ok {
		t.Error("cluster anahtarı yokken değişti")
	}
	in := []FilterExpr{{Key: "resource.openshift.cluster.name", Op: "=", Values: []string{"a"}}}
	out, ok := ClusterRuleFilters(in)
	if !ok || out[0].Key != ClusterRuleKey || in[0].Key != "resource.openshift.cluster.name" {
		t.Errorf("filters = %v (girdi %v)", out, in)
	}
	g := &FilterGroup{Join: "OR", Filters: []FilterExpr{{Key: "x", Op: "=", Values: []string{"1"}}},
		Groups: []FilterGroup{{Filters: in}}}
	if og, ok := ClusterRuleGroup(g); !ok || og.Groups[0].Filters[0].Key != ClusterRuleKey || g.Groups[0].Filters[0].Key == ClusterRuleKey {
		t.Errorf("group = %v", og)
	}
}
