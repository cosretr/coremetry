package problemcore

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// measureName — ölçünün düz adı; neden cümlelerinde geçer.
func measureName(m string) string {
	switch m {
	case MErr:
		return "hata oranı"
	case MMedian, MP90:
		return "yanıt süresi"
	case MDepErr:
		return "çağrı hatası"
	case MDepLat:
		return "çağrı süresi"
	case MLag:
		return "bekleyen kayıt"
	case MLagCut:
		return "kuyruk okuması"
	case MDBMissing:
		return "olmayan veritabanı nesnesi"
	case MOOM, MAppOOM:
		return "bellek yetersizliği"
	case MNodeCPU:
		return "node'da işlemci yetersizliği"
	case MNodeMem:
		return "node'da bellek yetersizliği"
	case MThrottle:
		return "işlemci sınırına takılma"
	case MGC:
		return "bellek temizliği (GC) duraklaması"
	case MHeap:
		return "belleğin dolması"
	case MPool:
		return "bağlantı havuzunun dolması"
	case MThreads:
		return "iş parçacıklarının tükenmesi"
	case MDisk:
		return "disk doluluğu"
	case MSourceCut:
		return "izleme kesildi"
	case MCrash:
		return "yeniden başlama"
	}
	return "ölçülen değer"
}

// Num — trNum'un dışa açık adı.
func Num(v float64) string { return trNum(v) }

// trNum — en çok bir ondalıklı, virgüllü sayı.
func trNum(v float64) string {
	if math.Abs(v) >= 100 {
		v = math.Round(v)
	}
	s := strings.Replace(strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64), ".", ",", 1)
	for i := len(s) - 3; i > 0 && !strings.Contains(s, ","); i -= 3 {
		if s[i-1] >= '0' && s[i-1] <= '9' {
			s = s[:i] + "." + s[i:]
		}
	}
	return s
}

// numThe — sayının okunuşuna göre iyelik eki: %23'ü, %15'i, %6'sı, %40'ı.
func numThe(s string) string {
	ones := [10]string{"ı", "i", "si", "ü", "ü", "i", "sı", "si", "i", "u"}
	tens := [10]string{"", "u", "si", "u", "ı", "si", "ı", "i", "i", "ı"}
	n := len(s)
	if n == 0 || s[n-1] < '0' || s[n-1] > '9' {
		return "i"
	}
	switch last := s[n-1] - '0'; {
	case last != 0 || n == 1 || strings.Contains(s, ","):
		return ones[last]
	case s[n-2] != '0':
		return tens[(s[n-2]-'0')%10]
	}
	return "ü" // yüz
}

func percent(v float64) (string, string) { return trNum(v * 100), "%" }

func peak(e *Event) float64 {
	if e.Peak > 0 {
		return e.Peak
	}
	return e.Observed
}

// share — "%23'ü"; ölçülmemişse "".
func share(v float64) string {
	if v <= 0 {
		return ""
	}
	if v >= 0.10 { // başlıkta tam sayı, ayrıntıda ondalıklı
		v = math.Round(v*100) / 100
	}
	n, _ := percent(min(v, 1))
	if n == "0" {
		return ""
	}
	return "%" + n + "'" + numThe(n)
}

// subject — cümlenin öznesi: "orders", "orders servisinde GET /pay",
// "orders-7f pod'u".
func subject(e *Event) string {
	name := shortName(e.Entity)
	svc := ""
	if e.Service != "" {
		svc = shortName(e.Service)
	}
	switch e.Kind {
	case "endpoint":
		if svc == "" {
			return name
		}
		if ep := strings.TrimLeft(strings.TrimPrefix(name, svc), "|:# "); ep != "" {
			return svc + " servisinde " + ep
		}
		return svc
	case "pod":
		return name + " pod'u"
	case "node":
		return name + " node'u"
	case "host":
		return name + " sunucusu"
	case "db", "ext":
		return name
	case "queue":
		return queueTopic(name) + " kuyruğu"
	}
	if svc != "" {
		return svc
	}
	return name
}

// queueTopic — "tüketici/topic" adından topic.
func queueTopic(name string) string { return name[strings.IndexByte(name, '/')+1:] }

func consumer(e *Event) string {
	if e.Service != "" {
		return shortName(e.Service)
	}
	c, _, _ := strings.Cut(shortName(e.Entity), "/")
	return c
}

// sentence — olayın düz cümlesi: ne oldu. Sayının normali ve en yükseği
// başlıkta değil, satırın kendi alanındadır (problemengine/row.go).
func sentence(e *Event) string {
	who := subject(e)
	switch {
	case e.Label != "" && strings.HasPrefix(e.Entity, "fleet:"):
		return e.Label
	case e.Label != "":
		return who + ": " + e.Label
	case e.Class == ClsMonitor:
		if e.Cluster != "" {
			return shortName(e.Entity) + " izlenemiyor, " + e.Cluster
		}
		return shortName(e.Entity) + " izlenemiyor"
	case e.Measure == MWorkloadDown:
		return who + " çalışmıyor, hazır pod yok"
	case e.Measure == MNodeNotReady:
		return who + " çalışmıyor"
	case e.Measure == MNameErr:
		return who + " çağırdığı bir adresi bulamıyor"
	case e.Measure == MHostService:
		return shortName(e.Entity) + " sunucusunda bir servis durdu"
	case e.Measure == MDBMissing:
		return who + " veritabanında olmayan bir nesneyi sorguluyor"
	case e.Measure == MAppOOM:
		return who + " uygulamasının belleği bitti"
	case e.Measure == MOOM && e.Class == ClsError:
		return who + " pod'ları belleği yetmediği için yeniden başlıyor"
	case e.Measure == MOOM:
		return who + " servisinin bir pod'u belleği yetmediği için kapandı"
	case e.Measure == MCrash && e.Kind == "host":
		return shortName(e.Entity) + " sunucusunda uygulama havuzu sürekli kapanıyor"
	case e.Measure == MCrash:
		return who + " pod'ları sürekli yeniden başlıyor"
	case e.Measure == MDisk:
		return shortName(e.Entity) + " sunucusunda disk dolmak üzere"
	case e.Class == ClsUnavail:
		return who + " yanıt vermiyor"
	case isDep(e):
		t := e.Target
		if t == "" {
			t = e.TargetRaw
		}
		verb := " çağrıları yavaşladı"
		if e.Measure == MDepErr {
			verb = " çağrıları hata veriyor"
		}
		return shortName(e.Service) + " servisinde " + shortName(t) + verb
	case e.Measure == MDepErr: // hedefin çağıranlardan doğan olayı
		return who + " hata veriyor"
	case e.Measure == MErr:
		n := share(peak(e))
		switch {
		case n == "":
			return who + " hata veriyor"
		case e.Kind == "pod":
			return who + "na gelen isteklerin " + n + " hata veriyor"
		}
		return who + " isteklerinin " + n + " hata veriyor"
	case e.Measure == MLag:
		return consumer(e) + " kuyruğa yetişemiyor"
	case e.Measure == MLagCut:
		return consumer(e) + " kuyruktan okumuyor olabilir"
	case e.Class == ClsSlow:
		return who + " yavaşladı"
	case e.Class == ClsError:
		return who + " hata veriyor"
	}
	if s := resourceSays[e.Measure]; s != "" {
		return who + " " + s
	}
	return who + " normalin dışında"
}

// resourceSays — kaynak baskısının cümlesi; özne önde.
var resourceSays = map[string]string{
	MNodeCPU:  "işlemcisi yetmiyor",
	MNodeMem:  "belleği yetmiyor",
	MThrottle: "işlemci sınırına takılıyor",
	MGC:       "bellek temizliği yüzünden duraklıyor",
	MHeap:     "belleği dolmak üzere",
	MPool:     "bağlantı havuzu dolu",
	MThreads:  "iş parçacıkları tükeniyor",
}

// PastTitle — SAF: kapanan Problemin başlığı geçmiş zamanda.
func PastTitle(t string) string {
	return strings.NewReplacer("hata veriyor", "hata verdi", "etkileniyor", "etkilendi", "yetişemiyor", "yetişemedi",
		"yeniden başlıyor", "yeniden başladı", "çalışmıyor", "çalışmadı", "yanıt vermiyor", "yanıt vermedi",
		"bulamıyor", "bulamadı", "yetmiyor", "yetmedi", "takılıyor", "takıldı", "duraklıyor", "durakladı",
		"okumuyor olabilir", "okumamış olabilir", "izlenemiyor", "izlenemedi", "sürekli kapanıyor", "sürekli kapandı",
		"dolmak üzere", "dolmak üzereydi", "tükeniyor", "tükendi", "havuzu dolu", "havuzu doldu", "normalin dışında", "normalin dışındaydı").Replace(t)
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
		out = shortName(root)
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
	return out
}
