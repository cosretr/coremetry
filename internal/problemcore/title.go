package problemcore

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

func measureName(m string) string {
	switch m {
	case MErr:
		return "hata oranı"
	case MMedian, MP90:
		return "yanıt süresi"
	case MDepErr:
		return "bağımlılık hatası"
	case MDepLat:
		return "bağımlılık gecikmesi"
	case MLag:
		return "bekleyen kayıt"
	case MLagCut:
		return "tüketici ölçümü kesildi"
	case MOOM:
		return "bellek yetersizliği"
	case MNodeCPU:
		return "node CPU baskısı"
	case MNodeMem:
		return "node bellek baskısı"
	case MThrottle:
		return "CPU kısma"
	case MGC:
		return "GC duraklaması"
	case MHeap:
		return "heap doluluğu"
	case MPool:
		return "bağlantı havuzu doluluğu"
	case MThreads:
		return "thread doluluğu"
	case MDisk:
		return "disk doluluğu"
	case MSourceCut:
		return "izleme kesildi"
	case MCrash:
		return "çökme"
	}
	return m
}

// trNum — en çok bir ondalıklı, virgüllü sayı.
func trNum(v float64) string {
	if math.Abs(v) >= 100 {
		v = math.Round(v)
	}
	s := strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64)
	return strings.Replace(s, ".", ",", 1)
}

// numSuffix — sayının okunuşuna göre ayrılma ('den) ve yönelme ('e) ekleri.
func numSuffix(s string) (from, to string) {
	ones := [10][2]string{{"dan", "a"}, {"den", "e"}, {"den", "ye"}, {"ten", "e"}, {"ten", "e"}, {"ten", "e"}, {"dan", "ya"}, {"den", "ye"}, {"den", "e"}, {"dan", "a"}}
	tens := [10][2]string{{}, {"dan", "a"}, {"den", "ye"}, {"dan", "a"}, {"tan", "a"}, {"den", "ye"}, {"tan", "a"}, {"ten", "e"}, {"den", "e"}, {"dan", "a"}}
	r := [2]string{"den", "e"} // yüz, bin
	if n := len(s); n > 0 {
		last := s[n-1] - '0'
		switch {
		case last > 9:
		case last != 0 || n == 1 || strings.Contains(s, ","):
			r = ones[last]
		case s[n-2] != '0':
			r = tens[(s[n-2]-'0')%10]
		}
	}
	return r[0], r[1]
}

func change(base, cur float64, f func(float64) (string, string)) string {
	c, cu := f(cur)
	_, to := numSuffix(c)
	end := c + "'" + to
	if strings.HasPrefix(cu, "%") {
		end = "%" + end
	} else if cu == "ms" {
		end = c + " ms'ye"
	} else if cu == "sn" {
		end = c + " sn'ye"
	}
	b, bu := f(base)
	if base <= 0 || (b == c && bu == cu) {
		return end + " çıktı"
	}
	from, _ := numSuffix(b)
	start := b + "'" + from
	switch bu {
	case "%":
		start = "%" + start
	case "ms", "sn":
		start = b + " " + bu + "'den"
	}
	return start + " " + end + " çıktı"
}

func percent(v float64) (string, string) { return trNum(v * 100), "%" }

func duration(ms float64) (string, string) {
	if ms >= 1000 {
		return trNum(ms / 1000), "sn"
	}
	return trNum(math.Round(ms)), "ms"
}

func peak(e *Event) float64 {
	if e.Peak > 0 {
		return e.Peak
	}
	return e.Observed
}

func place(e *Event) string {
	name := shortName(e.Entity)
	switch e.Kind {
	case "endpoint":
		ep := name
		if e.Service != "" {
			svc := shortName(e.Service)
			ep = strings.TrimLeft(strings.TrimPrefix(name, svc), "|:# ")
			if ep != "" {
				return svc + " servisinde " + ep
			}
			ep = svc
		}
		return ep + " servisinde"
	case "pod":
		return name + " pod'unda"
	case "workload":
		return name + " iş yükünde"
	case "node":
		return name + " node'unda"
	case "host":
		return name + " sunucusunda"
	case "db":
		return name + " veritabanında"
	case "queue":
		return name + " kuyruğunda"
	case "ext":
		return name + " dış bağımlılığında"
	}
	if e.Service != "" {
		name = shortName(e.Service)
	}
	return name + " servisinde"
}

func sentence(e *Event) string {
	where := place(e)
	switch {
	case e.Label != "" && strings.HasPrefix(e.Entity, "fleet:"):
		return e.Label
	case e.Label != "":
		return where + " " + e.Label
	case e.Class == ClsMonitor:
		if e.Cluster != "" {
			return "İzleme kesildi: " + shortName(e.Entity) + ", " + e.Cluster
		}
		return "İzleme kesildi: " + shortName(e.Entity)
	case e.Measure == MWorkloadDown:
		return where + " hazır pod yok"
	case e.Measure == MNodeNotReady:
		return shortName(e.Entity) + " node'u hazır değil"
	case e.Measure == MNameErr:
		return where + " bir bağımlılığın adını çözemiyor"
	case e.Measure == MHostService:
		return where + " servis durdu"
	case e.Measure == MOOM && e.Class == ClsError:
		return where + " pod'lar bellek yetersizliğinden yeniden başlıyor"
	case e.Measure == MOOM:
		return where + " bir pod bellek yetersizliğinden kapandı"
	case e.Measure == MCrash:
		return where + " çökme tekrarlanıyor"
	case e.Measure == MDisk:
		return where + " disk dolmak üzere"
	case e.Class == ClsUnavail:
		return shortName(e.Entity) + " erişilemiyor"
	case isDep(e):
		t := e.Target
		if t == "" {
			t = e.TargetRaw
		}
		verb := " çağrıları yavaşladı"
		if e.Measure == MDepErr {
			verb = " çağrıları hata veriyor"
		}
		return where + " " + shortName(t) + verb
	case e.Measure == MDepErr: // hedefin çağıranlardan doğan olayı
		return shortName(e.Entity) + " çağrıları hata veriyor"
	case e.Measure == MDepLat:
		return shortName(e.Entity) + " çağrıları yavaşladı"
	case e.Measure == MErr:
		return where + " hata oranı " + change(e.Base, peak(e), percent)
	case e.Measure == MMedian || e.Measure == MP90:
		return where + " yanıt süresi " + change(e.Base, peak(e), duration)
	case e.Measure == MLag:
		return where + " bekleyen kayıt birikiyor"
	case e.Measure == MLagCut:
		return where + " tüketici ölçümü kesildi, kayıt bekliyor"
	}
	return where + " " + measureName(e.Measure) + " eşiği aştı"
}

// Title — düz cümle: kökte ne oldu, kaç servis etkileniyor.
func Title(p *Problem, evs []*Event) string {
	if len(evs) == 0 {
		return p.Title
	}
	root := p.Root.Entity
	v := newView(newTopoCache(nil), DefaultConfig(), evs)
	var main, first *Event
	better := func(a, b *Event) bool { // a, b'den daha iyi özne mi
		switch {
		case b == nil:
			return true
		case opens(a) != opens(b):
			return opens(a)
		case a.Class != b.Class:
			return a.Class < b.Class
		case isDep(a) != isDep(b):
			return !isDep(a)
		case a.StartNs != b.StartNs:
			return a.StartNs < b.StartNs
		}
		return a.ID < b.ID
	}
	services := map[string]bool{}
	callers := map[string]bool{}
	depErr := false
	for _, e := range evs {
		if better(e, first) {
			first = e
		}
		if (e.Entity == root || (e.Kind == "endpoint" && v.caller(e) == root)) && e.Class != ClsInfo && better(e, main) {
			main = e
		}
		if isSymptom(e) && (e.Kind == "service" || e.Kind == "endpoint") {
			services[v.caller(e)] = true
		}
		if isDep(e) && e.Target == root {
			callers[v.caller(e)] = true
			depErr = depErr || e.Measure == MDepErr
		}
	}
	delete(services, root)
	out := ""
	cluster := ""
	derived := main == nil || (main.Kind != "service" && (main.Measure == MDepErr || main.Measure == MDepLat) && !isDep(main))
	switch {
	case root != "" && derived && len(callers) > 0:
		kind := map[string]string{"db": "veritabanı", "ext": "dış bağımlılık", "queue": "kuyruk"}[kindOf(root)]
		if kind == "" {
			kind = "servis"
		}
		if len(callers) > 1 {
			out = "Ortak " + kind + " "
		} else {
			out = strings.ToUpper(kind[:1]) + kind[1:] + " "
		}
		out += shortName(root)
		if depErr {
			out += " hata veriyor"
		} else {
			out += " yavaşladı"
		}
	case main != nil:
		out, cluster = sentence(main), main.Cluster
	default:
		out, cluster = sentence(first), first.Cluster
	}
	if cluster != "" && !strings.Contains(out, cluster) {
		out += " (" + cluster + ")"
	}
	if n := len(services); n > 0 {
		more := ""
		if kindOf(root) == "service" {
			more = " daha"
		}
		out += fmt.Sprintf(", %d servis%s etkileniyor", n, more)
	}
	if p.Root.Rule == KDeploy {
		out += ", deploy sonrası"
	}
	return out
}
