package api

// ai_evalset_pod_bind.go — v0.10.2593: eval vakasının fikstür pod'unu canlı
// bir pod'a bağlar (servis bağlamasının — evalBindCase, v0.10.1476 — pod
// ikizi).
//
// Prod eval ev-mxbqr8i9-e2f4: 13 pod vakası ("kasa-api-7d9f8-x2k4p pod'unda ne
// oluyor") prod entity modelinde olmayan fikstür adını soruyordu; model "pod
// bulunamadı" deyip araç çağırmadan bitiriyor, vaka kalıyordu. Kural: vakanın
// pod'u (expectArgs pod=… ve ekranın pod'u) entity modelinde DOĞRULANAMIYORSA
// koşunun bağlama hedefi servisin canlı pod'larına sırayla eşlenir; soru metni,
// ekran ve beklenen argüman aynı eşlemeyle yazılır, puanlama da aynısını kurar.
// Canlı pod yoksa (entity modeli yok, yerel test) vaka eskisi gibi koşar.

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"time"
)

// evalCasePods — SAF: vakanın fikstür pod adları (ekranın pod'u, beklenen pod
// argümanları, sorudaki pod biçimli jetonlar; küçük harf, tekil, ilk görülme
// sırası).
func evalCasePods(c evalCase) []string {
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		p = strings.ToLower(strings.TrimSpace(p))
		if p != "" && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	if c.Page != nil {
		add(c.Page.Pod)
	}
	for _, e := range c.Expect.ExpectArgs {
		add(e.Args["pod"])
	}
	// Sorudaki pod adı biçimli her jeton (iki pod'lu karşılaştırma vakası).
	for _, t := range guidedTokens(normalizeGuidedMsg(c.User)) {
		add(podNameToken([]string{t}))
	}
	return out
}

// evalBindPods — SAF: fikstür pod'ları → canlı pod'lar, sırayla (canlı
// pod'lar sıralı; fikstürden fazla pod gerekmez). Canlı küme fikstürden
// küçükse nil döner (bağlama yapılmaz).
func evalBindPods(fixture, live []string) map[string]string {
	if len(fixture) == 0 {
		return nil
	}
	if len(live) < len(fixture) {
		return nil
	}
	l := append([]string(nil), live...)
	sort.Strings(l)
	out := make(map[string]string, len(fixture))
	for i, p := range fixture {
		out[p] = l[i]
	}
	return out
}

// evalApplyPodBinds — SAF: vakayı pod eşlemesiyle yeniden yazar. Soru
// metninde büyük harfle yazılmış pod büyük harfle değişir (vakanın ölçtüğü
// yazım korunur).
func evalApplyPodBinds(c evalCase, binds map[string]string) evalCase {
	if len(binds) == 0 {
		return c
	}
	for from, to := range binds {
		re := regexp.MustCompile(`(?i)` + regexp.QuoteMeta(from))
		c.User = re.ReplaceAllStringFunc(c.User, func(m string) string {
			if m == strings.ToUpper(m) {
				return strings.ToUpper(to)
			}
			return to
		})
	}
	if c.Page != nil {
		if to, ok := binds[strings.ToLower(c.Page.Pod)]; ok {
			pg := *c.Page
			pg.Pod = to
			c.Page = &pg
		}
	}
	if len(c.Expect.ExpectArgs) > 0 {
		args := make([]evalArgExpect, len(c.Expect.ExpectArgs))
		for i, e := range c.Expect.ExpectArgs {
			m := make(map[string]string, len(e.Args))
			for k, v := range e.Args {
				if to, ok := binds[strings.ToLower(v)]; ok && k == "pod" {
					v = to
				}
				m[k] = v
			}
			args[i] = evalArgExpect{Tools: e.Tools, Args: m}
		}
		c.Expect.ExpectArgs = args
	}
	return c
}

// evalLivePodsSeam — test dikişi: servisin canlı pod adları (entity modeli,
// "şimdi"). Cluster yoksa ya da okunamazsa nil.
var evalLivePodsSeam = func(ctx context.Context, s *Server, service string) []string {
	if s == nil || s.thanos == nil || service == "" {
		return nil
	}
	cids := s.entityClusterIDs()
	if len(cids) == 0 {
		return nil
	}
	qctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	set, err := s.entityResolver().ServicePods(qctx, service, cids, time.Time{})
	if err != nil {
		return nil
	}
	var out []string
	for _, p := range set.Pods {
		out = append(out, p.Name)
	}
	return out
}

// evalPodLiveSeam — test dikişi: pod entity modelinde var mı.
var evalPodLiveSeam = func(ctx context.Context, s *Server, pod string) bool {
	ok, _ := chatQuestionPodVerify(ctx, s, pod)
	return ok
}

// evalPodBindKeys — SAF: eşlemenin fikstür adları, sıralı (iz metni kararlı).
func evalPodBindKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
