package vmtest

// routes.go — rota kolları: servis × http_route sayısı, hatası, yüzdelikleri.

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const routeLabel = "http_route"

// Route — servisin bir rotası. Servisin kendi serisinden bağımsızdır.
type Route struct {
	Name string
	At   func(minute time.Time) Minute
}

const (
	byRoute  = `\(service_name, http_route(?:, le)?\)`
	routeSum = `sum by ` + byRoute + ` ` + incPat
	routeTop = `topk\((\d+), topk by \(service_name\) \((\d+), ` + routeSum + `\)\)`
	routeQ   = `histogram_quantiles\("ep_phi", 0\.5, 0\.9, ` + routeSum + `\)`
)

var (
	routeTopRe   = regexp.MustCompile(`^label_set\(` + routeTop + tagPat + `$`)
	routeSumRe   = regexp.MustCompile(`^label_set\(` + routeSum + `(?: > 0)?` + tagPat + `$`)
	routeCountRe = regexp.MustCompile(`^label_set\(count by \(service_name\) \(` + routeSum + ` > 0\)` + tagPat + `$`)
	routeQRe     = regexp.MustCompile(`^label_set\(` + routeQ + `(?: and on \(service_name, http_route\) ` + routeTop + `)?` + tagPat + `$`)
	routeValRe   = regexp.MustCompile(`http_route=~"((?:[^"\\]|\\.)*)"`)
)

type routeHit struct {
	svc, route string
	m          Minute
}

// routeRows — sorgudan rota kollarını ayırır; rest: kalan sorgu. ok false:
// tanınmayan rota kolu.
func (v *VM) routeRows(q string, at int64, services []Service) (rest string, n int, rows []string, ok bool) {
	var keep []string
	for i, arm := range strings.Split(q, " or label_set(") {
		if i > 0 {
			arm = "label_set(" + arm
		}
		if !strings.Contains(arm, routeLabel) {
			keep = append(keep, arm)
			continue
		}
		v.mu.Lock()
		v.seen[fmt.Sprintf("%d|%s", at, arm)]++
		v.mu.Unlock()
		out, known := v.routeArm(arm, at, services)
		if !known {
			return "", 0, nil, false
		}
		n, rows = n+1, append(rows, out...)
	}
	return strings.Join(keep, " or "), n, rows, true
}

func (v *VM) routeArm(arm string, at int64, services []Service) (rows []string, ok bool) {
	num := func(s string) int { x, _ := strconv.Atoi(s); return x }
	row := func(svc, extra, tag string, val float64) {
		rows = append(rows, fmt.Sprintf(`{"metric":{"service_name":%q%s,"cm_q":%q},"value":[%d,"%g"]}`, svc, extra, tag, at, val))
	}
	name := func(r string) string { return fmt.Sprintf(`,%q:%q`, routeLabel, r) }
	if p := routeTopRe.FindStringSubmatch(arm); p != nil {
		for _, h := range topRoutes(v.routeHits(p[3], p[4], p[5], at, services), num(p[2]), num(p[1])) {
			row(h.svc, name(h.route), p[6], h.m.Load)
		}
		return rows, true
	}
	if p := routeCountRe.FindStringSubmatch(arm); p != nil {
		count := map[string]int{}
		for _, h := range v.routeHits(p[1], p[2], p[3], at, services) {
			if h.m.Load > 0 {
				count[h.svc]++
			}
		}
		for svc, c := range count {
			row(svc, "", p[4], float64(c))
		}
		return rows, true
	}
	if p := routeQRe.FindStringSubmatch(arm); p != nil {
		hits := v.routeHits(p[1], p[2], p[3], at, services)
		if p[4] != "" {
			hits = topRoutes(hits, num(p[5]), num(p[4]))
		}
		scale := 1.0
		if uses(p[1], "http") {
			scale = 1.0 / 1000
		}
		for _, h := range hits {
			if h.m.Load > 0 {
				row(h.svc, name(h.route)+`,"ep_phi":"0.5"`, p[9], min(h.m.Ms, clientTop)*scale)
				row(h.svc, name(h.route)+`,"ep_phi":"0.9"`, p[9], min(2*h.m.Ms, clientTop)*scale)
			}
		}
		return rows, true
	}
	if p := topRe.FindStringSubmatch(arm); p != nil {
		scale := 1.0
		if uses(p[1], "http") {
			scale = 1.0 / 1000
		}
		for _, h := range v.routeHits(p[1], p[2], p[3], at, services) {
			row(h.svc, name(h.route), p[4], clientTop*scale)
		}
		return rows, true
	}
	p := routeSumRe.FindStringSubmatch(arm)
	if p == nil {
		return nil, false
	}
	failed := strings.Contains(p[1], "status_code")
	for _, h := range v.routeHits(p[1], p[2], p[3], at, services) {
		if val := h.m.Load; !failed {
			row(h.svc, name(h.route), p[4], val)
		} else if h.m.Failed > 0 {
			row(h.svc, name(h.route), p[4], h.m.Failed)
		}
	}
	return rows, true
}

func (v *VM) routeHits(sel, win, off string, at int64, services []Service) (out []routeHit) {
	w, _ := strconv.ParseInt(win, 10, 64)
	o, _ := strconv.ParseInt(off, 10, 64)
	end := at - o
	for _, s := range services {
		if !uses(sel, s.Family) || !inGroup(sel, s.Name) {
			continue
		}
		for _, r := range s.Routes {
			if !matches(routeValRe, sel, r.Name) {
				continue
			}
			sum, any := Minute{}, false
			step := max(60, w/12)
			for t := end - w; t < end; t += step {
				if m := r.At(time.Unix(t, 0).UTC()); !m.Absent {
					k := float64(step) / 60
					sum.Load, sum.Failed, sum.Ms, any = sum.Load+m.Load*k, sum.Failed+m.Failed*k, max(sum.Ms, m.Ms), true
				}
			}
			if any {
				out = append(out, routeHit{s.Name, r.Name, sum})
			}
		}
	}
	return out
}

func topRoutes(l []routeHit, perSvc, total int) []routeHit {
	sort.SliceStable(l, func(i, j int) bool { return l[i].m.Load > l[j].m.Load })
	var out []routeHit
	n := map[string]int{}
	for _, h := range l {
		if n[h.svc] < perSvc && len(out) < total {
			n[h.svc]++
			out = append(out, h)
		}
	}
	return out
}
