package api

import (
	"fmt"
	"sort"
	"strings"
)

// Kademe · rota — değerlendirme raporunda "klasik" yazan vakayı hangi
// kademenin (guided, niyet, wiki …) ve hangi rotanın cevapladığı. Veri
// zaten saklı: ajan izinde ve konuşma turlarında Tier / Route. Alanı
// olmayan eski koşu "—" yazar.

// evalTierRouteTopN — rapor başlığındaki klasik yol dökümünün sınırı.
const evalTierRouteTopN = 8

// evalTierRouteOf — SAF: tek bir kademe + rota → "kademe · rota" ("" = yok).
func evalTierRouteOf(tier, route string) string {
	switch {
	case tier != "" && route != "":
		return tier + " · " + route
	case tier != "":
		return tier
	}
	return route
}

// evalCaseTierRoutes — SAF: vakanın tekil kademe · rota değerleri, ilk
// görülme sırasıyla (ajan vakası tek değer; konuşma vakası tur başına).
func evalCaseTierRoutes(c evalCaseResult) []string {
	if c.Agent != nil {
		if v := evalTierRouteOf(c.Agent.Tier, c.Agent.Route); v != "" {
			return []string{v}
		}
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, t := range c.Turns {
		v := evalTierRouteOf(t.Tier, t.Route)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

// evalTierRouteCell — SAF: rapor hücresi; çok değer sırayla "→" ile.
func evalTierRouteCell(c evalCaseResult) string {
	vs := evalCaseTierRoutes(c)
	if len(vs) == 0 {
		return "—"
	}
	return strings.Join(vs, " → ")
}

// evalTierRouteBreakdown — SAF: klasik yoldan cevaplanan vakaların kademe ·
// rota sayımı, çoktan aza (eşitte ada göre); ilk evalTierRouteTopN, kalan
// "diğer". Klasik vaka ya da alanı yoksa "".
func evalTierRouteBreakdown(cases []evalCaseResult) string {
	counts := map[string]int{}
	for _, c := range cases {
		if evalCasePath(c) != evalPathLegacy {
			continue
		}
		if vs := evalCaseTierRoutes(c); len(vs) > 0 {
			counts[strings.Join(vs, " → ")]++
		}
	}
	if len(counts) == 0 {
		return ""
	}
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if counts[keys[i]] != counts[keys[j]] {
			return counts[keys[i]] > counts[keys[j]]
		}
		return keys[i] < keys[j]
	})
	parts := make([]string, 0, evalTierRouteTopN+1)
	rest := 0
	for i, k := range keys {
		if i < evalTierRouteTopN {
			parts = append(parts, fmt.Sprintf("%s %d", k, counts[k]))
		} else {
			rest += counts[k]
		}
	}
	if rest > 0 {
		parts = append(parts, fmt.Sprintf("diğer %d", rest))
	}
	return strings.Join(parts, ", ")
}
