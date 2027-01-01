package loginsummary

// topology.go — siluet seçimi, katman sınıflaması, tuzlu düğüm kimliği
// (audit §5.4). Hepsi SAF; ad yalnız sunucuda kullanılır, cevaba yalnız
// tuzlu özet (ve "isimli" kipte ad) çıkar.

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"math"
	"regexp"
	"sort"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	// topoMaxNodes — siluetin düğüm tavanı: 300 servis + 60 veritabanı.
	// v0.10.1934 (operatör, mockup karşılaştırması: "360"): 180 → 360; prod 1300
	// servisin ~%25'i görünür (önceden ~%11).
	topoMaxNodes = 360
	// topoMaxStars — v0.10.1937: adsız servis yıldızı tavanı (cevapta ~10 B/yıldız;
	// test 4000, prod 1300 servis).
	topoMaxStars = 5000
	// topoWindowS — okuma penceresi (15 dk; son kova geç yazılırsa siluet boşalmasın).
	topoWindowS = 900
)

var (
	gwNameRe  = regexp.MustCompile(`(^|[-_.])(gw|gateway|ingress|edge|apigw)([-_.]|$)`)
	bffNameRe = regexp.MustCompile(`(^|[-_.])bff([-_.]|$)`)
	// sysNameRe — veritabanında cevaba çıkabilecek sistem adı (redis, oracle…).
	sysNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,23}$`)
	// dbLabelRe — v0.10.1931: veritabanı ADI (db.name'in ilk parçası, küçük
	// harf; ör. ordersdb1). Nokta YOK: host/alan adı bu kalıptan geçemez.
	dbLabelRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_$-]{0,31}$`)
	// topicRe — kuyruk konusu (orders.events gibi). Boşluk, @, : ve / yok —
	// host:port ya da URL konu kılığında geçemez.
	topicRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,95}$`)
	// topicWordRe — konu adını sözcüklere ayırır (. _ - ve küçük→BÜYÜK harf sınırı).
	topicWordRe = regexp.MustCompile(`[A-Z]*[a-z0-9]+|[A-Z0-9]+`)
	// notLogRe — içinde "log" geçen ama günlük kaydı olmayan TAM sözcükler.
	// Parça eşleşmesi olmaz: "AuditLogOutbox" içindeki "logout" iş sözcüğü değildir.
	notLogRe = regexp.MustCompile(`^([a-z0-9]*(catalog|katalog|dialog|diyalog)s?|logins?|logouts?|logon|logoff|logistics?|technology)$`)
	// queueSysRe — konu değil mesajlaşma sistemi adı (konusu bilinmeyen kuyruk;
	// eski sürümün anlık görüntüsünde düğüm adı olarak bulunur).
	queueSysRe = regexp.MustCompile(`(?i)^(queue|kafka|rabbitmq|activemq|artemis|jms|ibmmq|nats|pulsar|rocketmq|servicebus|eventhubs|gcp_pubsub|aws_sqs|sqs|sns)$`)
	digitsRe   = regexp.MustCompile(`^[0-9]+$`)
)

// SilNode — siluet düğümü. Key: kimlik girdisi (servis adı ya da tam çocuk
// kimliği, ör. db:oracle@host — YALNIZ özetlenir, asla çıkmaz). Name: gösterim
// adı (servis adı ya da yalnız sistem adı). Calls: skor (giren+çıkan çağrı).
type SilNode struct {
	Key           string
	Name          string
	Backend       bool // db: / queue:
	Queue         bool // queue: (ayrı katman)
	Calls         uint64
	InDeg, OutDeg int
}

// SilEdge — siluet kenarı (uçlar SilNode.Key).
type SilEdge struct {
	From, To string
	Calls    uint64
}

// Silhouette — seçilmiş alt grafik.
type Silhouette struct {
	Nodes []SilNode
	Edges []SilEdge
}

// backendName — db: / queue: kimliğinden cevaba çıkabilecek ad. Host /
// instance ASLA çıkmaz. db: sistem adı (veritabanı adı sonradan NameDatabases
// ile gelir), güvenli değilse "db". queue: yalnız `queue:<sistem>:<konu>` →
// konu adı; konusu bilinmeyen (`queue:kafka`, `queue:kafka@host`) ya da
// showTopic'ten geçmeyen kuyruk çizilmez (ok=false).
func backendName(id string) (name string, queue, ok bool) {
	kind, rest := chstore.TopologyNodeIdentity(id)
	switch kind {
	case chstore.NodeKindDB:
		if at := strings.Index(rest, "@"); at > 0 {
			if sys := strings.ToLower(rest[:at]); sysNameRe.MatchString(sys) {
				return sys, false, true
			}
		}
		return "db", false, true
	case chstore.NodeKindQueue:
		if colon := strings.Index(rest, ":"); colon > 0 {
			if topic := rest[colon+1:]; showTopic(topic) {
				return topic, true, true
			}
		}
	}
	return "", false, false
}

// showTopic — SAF. Konu giriş ekranında görünebilir mi: güvenli kalıpta, sistem
// adı değil ve adında "log" geçmiyor (operatör 2026-12-31: "Kafka operasyon
// mesajı gözüksün ama log geçiyorsa olmasın"). notLogRe sözcükleri log sayılmaz.
// Kafka altyapısının kendi konuları (yan yana "kafka" ve "core" sözcükleri; ör.
// acme.kafka.core.cache.invalidate) da çıkmaz (operatör 2027-01-01).
func showTopic(name string) bool {
	if !topicRe.MatchString(name) || queueSysRe.MatchString(name) {
		return false
	}
	prev := ""
	for _, w := range topicWordRe.FindAllString(name, -1) {
		w = strings.ToLower(w)
		if strings.Contains(w, "log") && !notLogRe.MatchString(w) || prev == "kafka" && w == "core" {
			return false
		}
		prev = w
	}
	return true
}

// dbLabel — SAF. db.name değerinden gösterilecek veritabanı adı: ilk nokta
// parçası, küçük harf (ORDERSDB1.ACME.LOCAL → ordersdb1). Kalıba uymayan ya da
// yalnız rakam (IP parçası) → "".
func dbLabel(raw string) string {
	s := strings.TrimSpace(raw)
	if i := strings.Index(s, "."); i >= 0 {
		s = s[:i]
	}
	s = strings.ToLower(s)
	if !dbLabelRe.MatchString(s) || digitsRe.MatchString(s) {
		return ""
	}
	return s
}

// DatabaseKeys — siluetteki veritabanı düğümlerinin `<db_system>@<instance>`
// anahtarları (ad sorgusu yalnız bunları sorar; boşsa sorgu atlanır).
func (s Silhouette) DatabaseKeys() []string {
	var out []string
	for _, n := range s.Nodes {
		if n.Backend && !n.Queue {
			if _, rest := chstore.TopologyNodeIdentity(n.Key); rest != "" {
				out = append(out, rest)
			}
		}
	}
	return out
}

// NameDatabases — SAF. v0.10.1931 (operatör: "database'lerin isimleri
// gözüksün, host adresi değil"): db düğümünün adı sistem adı yerine
// veritabanı adı olur. names anahtarı `<db_system>@<instance>` — topoloji
// kimliğinin önekten sonraki kısmıyla birebir (chstore.LoginDBNames).
// Adı olmayan ya da kalıba uymayan düğüm sistem adında kalır.
func NameDatabases(sil *Silhouette, names map[string]string) {
	for i := range sil.Nodes {
		n := &sil.Nodes[i]
		if !n.Backend || n.Queue {
			continue
		}
		if _, rest := chstore.TopologyNodeIdentity(n.Key); rest != "" {
			if l := dbLabel(names[rest]); l != "" {
				n.Name = l
			}
		}
	}
}

// PickSilhouette — SAF. 1) ucu `ext:` ya da gösterilmeyen kuyruk olan kenarlar atılır; 2) servis skoru =
// servis↔servis kenarlarında giren+çıkan çağrı, ilk (maxNodes-maxNodes/6)
// servis; 3) bu servislere bağlı db: / queue: düğümlerinden çağrıya göre ilk
// maxNodes/6; 4) iki ucu da seçili kenarlardan ağırlığa göre ilk 1,5×maxNodes
// (v0.10.1934: 2× idi; 360 düğümde 540 kenar — en zayıf bağlar zaten görünmüyordu,
// kare başına çizgi maliyeti sınırlı kalır).
func PickSilhouette(edges []chstore.ServiceTopologyEdge, maxNodes int) Silhouette {
	if maxNodes <= 0 {
		maxNodes = topoMaxNodes
	}
	dbCap := maxNodes / 6
	svcCap := maxNodes - dbCap

	type agg struct {
		calls   uint64
		in, out int
	}
	svc := map[string]*agg{}
	touch := func(m map[string]*agg, k string) *agg {
		a := m[k]
		if a == nil {
			a = &agg{}
			m[k] = a
		}
		return a
	}
	type rawEdge struct {
		from, to string
		backend  bool // servis → db / konu
		consume  bool // konu → servis
		calls    uint64
	}
	var kept []rawEdge
	fed := map[string]int{} // gösterilmeyen kuyruktan beslenen servis → kenar sayısı
	for _, e := range edges {
		p, c := e.ParentService, e.ChildNode
		if p == "" || c == "" || p == c || e.Calls == 0 {
			continue
		}
		if isDroppedNode(p) || isDroppedNode(c) || e.NodeKind == chstore.NodeKindExternal {
			continue
		}
		if kind, _ := chstore.TopologyNodeIdentity(p); kind != "" {
			// konu → tüketici kenarı (topology_edges_5m'de konu EBEVEYN): konu
			// servis sayılmaz. Tüketicinin bir çağıranı olduğu, konu gösterilmese
			// de bilinir (TierOf gateway saymasın).
			if kind != chstore.NodeKindQueue {
				continue
			}
			if ck, _ := chstore.TopologyNodeIdentity(c); ck != "" {
				continue
			}
			if _, _, ok := backendName(p); !ok {
				fed[c]++
				continue
			}
			kept = append(kept, rawEdge{from: p, to: c, consume: true, calls: e.Calls})
			a := touch(svc, c)
			a.in++
			a.calls += e.Calls
			continue
		}
		if _, isQueue, isBackend := backendName(c); isBackend {
			kept = append(kept, rawEdge{from: p, to: c, backend: true, calls: e.Calls})
			a := touch(svc, p)
			if isQueue {
				a.calls += e.Calls // yalnız Kafka ile konuşan servis de sıralamaya girsin
			} else {
				a.out++
			}
			continue
		}
		if kind, _ := chstore.TopologyNodeIdentity(c); kind != "" {
			continue // tanınan ama çizilmeyen önek (gösterilmeyen konu, node: …)
		}
		kept = append(kept, rawEdge{from: p, to: c, calls: e.Calls})
		ap, ac := touch(svc, p), touch(svc, c)
		ap.calls += e.Calls
		ac.calls += e.Calls
		ap.out++
		ac.in++
	}

	// servisler: skora göre ilk svcCap (eşitlikte ada göre — deterministik)
	svcNames := make([]string, 0, len(svc))
	for k := range svc {
		svcNames = append(svcNames, k)
	}
	sort.Slice(svcNames, func(i, j int) bool {
		a, b := svc[svcNames[i]], svc[svcNames[j]]
		if a.calls != b.calls {
			return a.calls > b.calls
		}
		return svcNames[i] < svcNames[j]
	})
	if len(svcNames) > svcCap {
		svcNames = svcNames[:svcCap]
	}
	selSvc := map[string]bool{}
	for _, n := range svcNames {
		selSvc[n] = true
	}

	// db/konu: yalnız seçili bir servise bağlı olanlar, çağrıya göre ilk dbCap
	attached := map[string]uint64{}
	for _, e := range kept {
		if e.backend && selSvc[e.from] {
			attached[e.to] += e.calls
		} else if e.consume && selSvc[e.to] {
			attached[e.from] += e.calls
		}
	}
	bkKeys := make([]string, 0, len(attached))
	for k := range attached {
		bkKeys = append(bkKeys, k)
	}
	sort.Slice(bkKeys, func(i, j int) bool {
		if attached[bkKeys[i]] != attached[bkKeys[j]] {
			return attached[bkKeys[i]] > attached[bkKeys[j]]
		}
		return bkKeys[i] < bkKeys[j]
	})
	// Konular en çok üçte bir yer alır: yoğun mesajlaşma veritabanlarını dışarı itmesin.
	selBk := map[string]bool{}
	pickBk := func(queue bool, max int) {
		for _, k := range bkKeys {
			if _, q, _ := backendName(k); q == queue && max > 0 {
				selBk[k] = true
				max--
			}
		}
	}
	pickBk(true, dbCap/3)
	pickBk(false, dbCap-len(selBk))

	var out Silhouette
	for _, n := range svcNames {
		a := svc[n]
		out.Nodes = append(out.Nodes, SilNode{Key: n, Name: n, Calls: a.calls, InDeg: a.in + fed[n], OutDeg: a.out})
	}
	for _, k := range bkKeys {
		if !selBk[k] {
			continue
		}
		name, queue, _ := backendName(k)
		out.Nodes = append(out.Nodes, SilNode{Key: k, Name: name, Backend: true, Queue: queue, Calls: attached[k]})
	}

	// kenarlar: iki ucu da seçili, ağırlığa göre ilk 1,5×maxNodes (aynı çift birleşir)
	pair := map[[2]string]uint64{}
	for _, e := range kept {
		okFrom := (!e.consume && selSvc[e.from]) || (e.consume && selBk[e.from])
		okTo := (!e.backend && selSvc[e.to]) || (e.backend && selBk[e.to])
		if okFrom && okTo {
			pair[[2]string{e.from, e.to}] += e.calls
		}
	}
	for k, c := range pair {
		out.Edges = append(out.Edges, SilEdge{From: k[0], To: k[1], Calls: c})
	}
	sort.Slice(out.Edges, func(i, j int) bool {
		a, b := out.Edges[i], out.Edges[j]
		if a.Calls != b.Calls {
			return a.Calls > b.Calls
		}
		if a.From != b.From {
			return a.From < b.From
		}
		return a.To < b.To
	})
	if edgeCap := maxNodes * 3 / 2; len(out.Edges) > edgeCap {
		out.Edges = out.Edges[:edgeCap]
	}
	return out
}

// isDroppedNode — cevaba HİÇBİR kipte girmeyen düğüm önekleri.
func isDroppedNode(id string) bool {
	return strings.HasPrefix(id, "ext:") || strings.HasPrefix(id, "node:")
}

// TierOf — SAF; yalnız katman çıkar, kural adı sunucuda kullanır. Sırayla:
// veritabanı → db; ad gw kalıbı → gw; ad bff kalıbı → bff; servis çağıranı
// yok ve çıkış ≥ 3 → gw; diğer → svc.
func TierOf(name string, backend bool, inDeg, outDeg int) string {
	switch {
	case backend:
		return TierDB
	case gwNameRe.MatchString(name):
		return TierGateway
	case bffNameRe.MatchString(name):
		return TierBFF
	case inDeg == 0 && outDeg >= 3:
		return TierGateway
	default:
		return TierService
	}
}

// NewSalt — 16 rastgele bayt (hex). Yalnız ilk kurulumda üretilir; sonra
// anlık görüntüyle taşınır (id'ler tur ve lider değişiminde sabit kalır).
func NewSalt() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// rand başarısızlığı pratikte yok; sabit olmayan yedek (zaman) kullanma.
		panic("loginsummary: crypto/rand: " + err.Error())
	}
	return hex.EncodeToString(b[:])
}

// NodeID — hex(sha256(tuz‖anahtar))[:10]. Tuz gizli olduğundan servis adı
// sözlüğüyle çözülemez.
func NodeID(salt, key string) string {
	h := sha256.Sum256([]byte(salt + "\x00" + key))
	return hex.EncodeToString(h[:])[:10]
}

// round2 — iki hane, [0,1] aralığına sıkıştırılmış.
func round2(x float64) float64 {
	if math.IsNaN(x) || x < 0 {
		return 0
	}
	if x > 1 {
		x = 1
	}
	return math.Round(x*100) / 100
}

// BuildTopology — siluet → anlık görüntü topolojisi: tuzlu id, katman,
// log1p-normalize ağırlık (mutlak çağrı sayısı YOK).
func BuildTopology(sil Silhouette, salt string) *SnapTopology {
	if len(sil.Nodes) == 0 {
		return nil
	}
	var maxNode, maxEdge uint64
	for _, n := range sil.Nodes {
		if n.Calls > maxNode {
			maxNode = n.Calls
		}
	}
	for _, e := range sil.Edges {
		if e.Calls > maxEdge {
			maxEdge = e.Calls
		}
	}
	norm := func(c, max uint64) float64 {
		if max == 0 {
			return 0
		}
		return round2(math.Log1p(float64(c)) / math.Log1p(float64(max)))
	}
	t := &SnapTopology{WindowS: topoWindowS}
	for _, n := range sil.Nodes {
		tier := TierOf(n.Name, n.Backend, n.InDeg, n.OutDeg)
		if n.Queue {
			tier = TierQueue
		}
		t.Nodes = append(t.Nodes, SnapNode{
			ID: NodeID(salt, n.Key), Name: n.Name,
			Tier: tier, Weight: norm(n.Calls, maxNode),
		})
	}
	for _, e := range sil.Edges {
		t.Edges = append(t.Edges, Edge{From: NodeID(salt, e.From), To: NodeID(salt, e.To), Weight: norm(e.Calls, maxEdge)})
	}
	return t
}

// BuildStars — SAF. v0.10.1937 (operatör: "tüm servisleri gösterelim"):
// siluete girmeyen her servis için adsız bir yıldız. volumes: servis → son
// pencerede span sayısı. Yoğunluk = log1p(span) / log1p(en büyük span, siluet
// dahil) — mutlak sayı çıkmaz. Near: ham topoloji kenarlarında bu servisle en
// çok çağrı alışverişi olan SEÇİLİ düğümün sil.Nodes dizini; yoksa -1.
// Coremetry'nin kendi servisleri (coremetry-*) ve ext:/node: düşer. Sıra:
// yoğunluk azalan, eşitlikte ada göre (deterministik); en çok max.
func BuildStars(sil Silhouette, edges []chstore.ServiceTopologyEdge, volumes map[string]uint64, max int) []SnapStar {
	if len(volumes) == 0 || max <= 0 {
		return nil
	}
	idx := make(map[string]int, len(sil.Nodes))
	for i, n := range sil.Nodes {
		idx[n.Key] = i
	}
	var top uint64
	for _, v := range volumes {
		if v > top {
			top = v
		}
	}
	type cand struct {
		name string
		v    uint64
	}
	var cands []cand
	for name, v := range volumes {
		if v == 0 || name == "" || isDroppedNode(name) || strings.HasPrefix(name, "coremetry-") {
			continue
		}
		if kind, _ := chstore.TopologyNodeIdentity(name); kind != "" {
			continue
		}
		if _, linked := idx[name]; linked {
			continue
		}
		cands = append(cands, cand{name, v})
	}
	if len(cands) == 0 {
		return nil
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].v != cands[j].v {
			return cands[i].v > cands[j].v
		}
		return cands[i].name < cands[j].name
	})
	if len(cands) > max {
		cands = cands[:max]
	}
	// en yakın seçili komşu: iki yönde de en çok çağrı
	want := make(map[string]bool, len(cands))
	for _, c := range cands {
		want[c.name] = true
	}
	type best struct {
		near  int
		calls uint64
	}
	nb := map[string]best{}
	consider := func(svc, other string, calls uint64) {
		if !want[svc] {
			return
		}
		i, ok := idx[other]
		if !ok {
			return
		}
		cur, seen := nb[svc]
		if !seen || calls > cur.calls || (calls == cur.calls && i < cur.near) {
			nb[svc] = best{i, calls}
		}
	}
	for _, e := range edges {
		consider(e.ParentService, e.ChildNode, e.Calls)
		consider(e.ChildNode, e.ParentService, e.Calls)
	}
	out := make([]SnapStar, 0, len(cands))
	for _, c := range cands {
		near := -1
		if b, ok := nb[c.name]; ok {
			near = b.near
		}
		w := 0.0
		if top > 0 {
			w = round2(math.Log1p(float64(c.v)) / math.Log1p(float64(top)))
		}
		out = append(out, SnapStar{W: w, Near: near, Name: c.name})
	}
	return out
}
