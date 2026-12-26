package chstore

// cluster_rule.go — Explore'un cluster adı kuralı (explore-ab S3,
// docs/frontend/explore-ab-plan.md "Cluster adı kuralı").
//
//  1. Span'de açık cluster adı varsa o (`cluster` kolonu; kolon yoksa altı
//     yazımlı türetme, clusterDeriveExpr).
//  2. Boşsa ortam adı BİLİNEN adlarla karşılaştırılır: düz ad, `prod-` + ad ve
//     ad + `-prod` aynı cluster'dır.
//  3. Tireden bölünmez, önek ve sonek tahmin edilmez: tam metin eşitliği.
//  4. Kalan her şey (örneğin yalnız `prod`) boş değer: "cluster belli değil".
//
// Dolu kolona DOKUNULMAZ: `prod-` önekli gelse bile (operatöre ayrıca sorulur).
//
// Kural bir SANAL ANAHTARDIR: bölme (groupKeyExpr), süzgeç (spansSQL) ve
// /traces bağlantısı aynı anahtarı, yani aynı ifadeyi kullanır. `cluster` ve
// iki kaynak yazımı Explore dışında eskisi gibi düz kolona iner; Explore
// istekleri anahtarı API katmanında çevirir (api/cluster_rule.go).
//
// Ad listesi paket düzeyinde (clusterColReady emsali: FilterExpr.SQL saf,
// Store'u görmez). Boşsa ifade düz cluster kolonudur; sorgu hiç düşmez.

import (
	"fmt"
	"hash/fnv"
	"sort"
	"strings"
	"sync/atomic"
)

// ClusterRuleKey — FE lib/clusterRule.ts CLUSTER_RULE_KEY.
const ClusterRuleKey = "cluster.resolved"

const (
	maxKnownClusters     = 200
	maxKnownClusterBytes = 6 << 10 // sorguya üç kez, bölme + süzgeçte ayrı girer
)

type knownClusterSet struct {
	names  []string
	digest string
}

var knownClusters atomic.Pointer[knownClusterSet]

// SetKnownClusters — bilinen adlar, ÖNEM sırasıyla (cluster kaydı önce):
// sınır aşılırsa sondakiler düşer.
func SetKnownClusters(names []string) {
	seen := map[string]bool{}
	out := make([]string, 0, len(names))
	size := 0
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n == "" || seen[n] {
			continue
		}
		if len(out) == maxKnownClusters || size+len(n) > maxKnownClusterBytes {
			break
		}
		seen[n] = true
		size += len(n)
		out = append(out, n)
	}
	sort.Strings(out)
	set := &knownClusterSet{names: out}
	if len(out) > 0 {
		h := fnv.New64a()
		for _, n := range out {
			_, _ = h.Write([]byte(n))
			_, _ = h.Write([]byte{0})
		}
		set.digest = fmt.Sprintf("%x", h.Sum64())
	}
	knownClusters.Store(set)
}

func knownClusterNames() []string {
	if set := knownClusters.Load(); set != nil {
		return set.names
	}
	return nil
}

// KnownClustersDigest — önbellek anahtarı payı; boş küme "".
func KnownClustersDigest() string {
	if set := knownClusters.Load(); set != nil {
		return set.digest
	}
	return ""
}

// clusterRuleExpr — kuralın TEK ifadesi. Adlar bağlanır, metne gömülmez.
func clusterRuleExpr(alias string) (string, []any) {
	cluster, env := qualCol(alias, clusterColExpr), qualCol(alias, "deploy_env")
	if !clusterColReady.Load() {
		cluster = qualArr(alias, clusterDeriveExpr)
	}
	names := knownClusterNames()
	if len(names) == 0 {
		return cluster, nil
	}
	bare := "substring(" + env + ", 1, length(" + env + ") - 5)" // `-prod` atılmış
	return "multiIf(" + cluster + " != '', toString(" + cluster + "), " +
		env + " IN (?), toString(" + env + "), " +
		"startsWith(" + env + ", 'prod-') AND substring(" + env + ", 6) IN (?), substring(" + env + ", 6), " +
		"endsWith(" + env + ", '-prod') AND " + bare + " IN (?), " + bare + ", '')", []any{names, names, names}
}

// clusterRuleFilterSQL — kural anahtarının süzgeci; op zaten normalize.
func clusterRuleFilterSQL(alias, op string, vs []string) (string, []any, error) {
	if !allowedOps[op] {
		return "", nil, fmt.Errorf("invalid operator %q", op)
	}
	lhs, args := clusterRuleExpr(alias)
	switch op {
	case "EXISTS":
		return "(" + lhs + " != '')", args, nil
	case "NOT EXISTS":
		return "NOT (" + lhs + " != '')", args, nil
	}
	return compareSQL(op, lhs, args, "", "", vs)
}

// isClusterKey — kuralın yerine geçtiği üç yazım (süzgeçte `cluster` kolonuna
// inenlerle aynı, cluster_filter_col.go).
func isClusterKey(k string) bool {
	if k == "cluster" {
		return true
	}
	for _, r := range clusterResourceKeys {
		if k == "resource."+r {
			return true
		}
	}
	return false
}

// ClusterRuleGroupBy — cluster anahtarlarını kural anahtarına çevirir; sıra ve
// uzunluk korunur (FE sütunları konumla eşler). ok=false: değişen yok.
func ClusterRuleGroupBy(keys []string) (out []string, ok bool) {
	out = append([]string(nil), keys...)
	for i, k := range out {
		if isClusterKey(k) {
			out[i], ok = ClusterRuleKey, true
		}
	}
	return out, ok
}

// ClusterRuleFilters — aynısı süzgeç listesi için; girdi değişmez.
func ClusterRuleFilters(fs []FilterExpr) (out []FilterExpr, ok bool) {
	out = append([]FilterExpr(nil), fs...)
	for i := range out {
		if isClusterKey(out[i].Key) {
			out[i].Key, ok = ClusterRuleKey, true
		}
	}
	return out, ok
}

// ClusterRuleGroup — aynısı AND/OR grubu için; girdi değişmez.
func ClusterRuleGroup(g *FilterGroup) (out *FilterGroup, ok bool) {
	if g == nil {
		return nil, false
	}
	c := *g
	c.Filters, ok = ClusterRuleFilters(g.Filters)
	c.Groups = append([]FilterGroup(nil), g.Groups...)
	for i := range c.Groups {
		if sub, changed := ClusterRuleGroup(&c.Groups[i]); changed {
			c.Groups[i], ok = *sub, true
		}
	}
	return &c, ok
}
