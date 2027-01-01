package problemdetect

// early.go — ağır arızada bir sonraki dakikanın erken okunması (§2.2a). Veri payı
// 2 dakikadır; iki dakikası ağır bozuk servisin üçüncü dakikası 1 dakikalık payla
// sorulur. Gelen sayı eksik olabilir: yalnız ihlal kanıtıdır, çerçeveye yazılmaz,
// "temiz" demez. Dakika başına en çok bir istek, o da yalnız şüpheli varken.

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/ml"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemcore/detect"
)

const (
	earlyServices = 40 // sorguya giren servis; fazlasında en çok hatalılar
	earlyFloor    = 30 // iki dakikada başarısız istek: P1 ölçüsünün altı aranmaz
)

func (r *run) earlyMinute() []job {
	d := r.d
	last, prev := d.frames[r.end], d.frames[r.end-minuteSec]
	if last == nil || prev == nil {
		return nil
	}
	failed := map[string]float64{}
	for _, f := range d.present(true) {
		for svc, n := range last.er[f.idx].m {
			if n += prev.er[f.idx].m[svc]; n >= earlyFloor {
				failed[svc] = max(failed[svc], n)
			}
		}
	}
	if len(failed) == 0 {
		return nil
	}
	want := map[int][]string{}
	var names []string
	hours := d.baseHours(r.hour())
	views := d.views(r.end)
	for i := range views {
		v := &views[i]
		ep := d.eps[svcKey(v.svc, pc.MErr)]
		if failed[v.svc] == 0 || ep != nil && ep.open && !ep.past {
			continue
		}
		for _, fam := range d.arms(v) {
			if x, _, _, ok := d.errReading(v, fam, r, hours, false); ok && detect.Suspect(pc.MErr, x.ring, x.v, x.pool) {
				want[fam] = append(want[fam], v.svc)
				names = append(names, v.svc)
			}
		}
	}
	slices.Sort(names)
	names = slices.Compact(names)
	if len(names) > earlyServices {
		slices.SortStableFunc(names, func(a, b string) int { return cmp.Compare(failed[b], failed[a]) })
		names = names[:earlyServices]
	}
	var q []string
	var fams []*family
	for _, f := range d.present(true) {
		var in []string
		for _, s := range want[f.idx] {
			if slices.Contains(names, s) {
				in = append(in, regexp.QuoteMeta(s))
			}
		}
		if len(in) == 0 {
			continue
		}
		fams = append(fams, f)
		only := ml.MatchRe(f.svc, strings.Join(in, "|"))
		for tag, sel := range map[string]string{f.tag(): ml.REDCountSel(f.pin, only), f.tag() + "h": ml.REDCountSel(f.pin, only, ml.MatchRe(f.status, f.pin.ServerErr))} {
			q = append(q, tagged(fmt.Sprintf("sum by (%s) (increase(%s))", f.svc, window(sel, minuteSec, 0)), tag))
		}
	}
	if len(q) == 0 {
		return nil
	}
	slices.Sort(q)
	return []job{r.queryAt(r.end+minuteSec, "erken dakika", strings.Join(q, " or "), func(rows map[string][]chstore.SpanMetricSeries, err error) bool {
		if err != nil {
			return false // okunamadı: olağan yol sürer
		}
		d.early = map[seriesKey]detect.Sample{}
		for _, f := range fams {
			bad := values(rows[f.tag()+"h"], f.svc)
			for svc, n := range values(rows[f.tag()], f.svc) {
				if n > 0 {
					b := min(bad[svc], n)
					d.early[seriesKey{f.idx, svc}] = detect.Sample{Value: b / n, Load: n, Failed: b, OK: true}
				}
			}
		}
		return false
	})}
}
