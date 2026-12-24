package api

// external.go — /external giden çağrı (dış bağımlılık) uçları.
//
// v0.8.446 (Wave 3 / A1): liste + çekmece, topology_edges_5m'den.
// v0.10.2669 (External / giden çağrı audit'i Dilim 3,
// docs/audit/external-outbound-audit.md; operatör kararları 2026-12-20 soru
// 1 ve 3): üç uç outbound_summary_{1m,5m} MV'lerinden okur (Dilim 2), kavram
// ve SQL internal/chstore/outbound_read.go.
//
//	GET /api/external?from=&to=&env=&scope=&q=&view=grouped
//	GET /api/external/group?group=&from=&to=&env=&scope=
//	GET /api/external/group/paths?group=&from=&to=&env=&scope=&q=&method=&sort=&order=&limit=&offset=&path=
//	GET /api/external/host?host=&from=&to=&env=&scope=
//	GET /api/external/host/paths?host=&from=&to=&env=&scope=&q=&method=&sort=&order=&limit=&offset=&path=
//
// Kaynak: pencere ≤ 6 sa ve 1m tablo pencere başını kapsıyorsa 1m, aksi 5m
// (v0.10.2673: host detayının TRENDİ ≤ 1 sa ve başı son 24 sa içinde ise
// outbound_summary_10s'ten 10 sn; yanıtta trendSource / trendBucketSec);
// MV pencere başını hiç kapsamıyorsa (geri dolum yok) bugünkü okuma — liste
// ve detay topology_edges_5m, yollar ham spans (≤ 6 sa). Yanıt `source`
// alanıyla söyler. scope: external (varsayılan; bugünkü /api/external
// kümesi) | all (MV'deki her giden host).
//
// YANIT SÖZLEŞMESİ: v0.10.2671 (Dilim 4, operatör kararı 2026-12-20) —
// liste TEK biçimde döner: zarf (hosts, source, bucketSec, sparkStepSec,
// envIgnored, scopeIgnored). Dilim 3'ün çıplak dizi yolu ve ?envelope=
// parametresi FE zarfa geçtiği commit'te kaldırıldı (geri uyumluluk şimi
// yok; tek tüketici /external sayfasıydı). Detay nesnesi çekmece alanlarını
// taşımayı sürdürür (topoloji düğüm kartı /api/external/host okuyor).
// Yol sayfası ?method= ile metoda süzülür (satırlar + ?path= odak trendi).
//
// NEDEN kendi dosyasında + registerRoutesExtra: api.go büyümez
// (TestApiGoDoesNotGrow). v0.10.2669 aile kaydı api.go'dan buraya taşındı
// (bölünmüş kayıt kalmasın), taban bir satır indi.
//
// Rol kapısı YOK — salt okunur; küresel auth middleware kimliksizi 401
// yapar, viewer görür. Yazma yok → audit yok. serveCached 30 sn; anahtar
// TÜM girdileri FNV ile taşır (v0.5.187) + okuma planı (tablo, MV/geri
// dönüş) + pencere kovası: plan kapsama probundan gelir ve aynı pencere
// için değişebilir (MV yeni doldu) — anahtarda olmasa eski kaynağın yükü
// 30 sn boyunca yeni planın slotunda servis edilirdi.

import (
	"context"
	"fmt"
	"hash/fnv"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func init() { registerRoutesExtra("external", (*Server).registerExternalRoutes) }

func (s *Server) registerExternalRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/external", s.getExternalHosts)
	mux.HandleFunc("GET /api/external/group", s.getExternalGroup)
	mux.HandleFunc("GET /api/external/group/paths", s.getExternalGroupPaths)
	mux.HandleFunc("GET /api/external/host", s.getExternalHostDetail)
	mux.HandleFunc("GET /api/external/host/paths", s.getExternalHostPaths)
}

// Girdi sınırları (anahtara girmeden ÖNCE doğrulanır: sınırsız girdi
// sınırsız ayrı önbellek girdisi basmasın).
const (
	externalEnvMax  = 128
	externalQMax    = 200
	externalHostMax = 512
	externalPathMax = 1024
	// externalMethodMax — HTTP metodu ya da rpc.system; ikisi de kısa.
	externalMethodMax = 32
	// externalGroupMax — "caller:" + servis adı.
	externalGroupMax = 512
)

// externalKeyInput — önbellek anahtarının girdileri. Yeni bir parametre
// eklenirse BURAYA eklenir; externalKey hepsini hash'ler
// (external_key_test.go her alanın anahtarı değiştirdiğini pinler).
type externalKeyInput struct {
	Kind    string // list | grouped | group | group-paths | host | paths
	Host    string
	Path    string
	HasPath bool // ?path= verildi mi ("" = URL'siz yol, odak yok'tan ayrı)
	Env     string
	Scope   chstore.OutboundScope
	Q       string
	Method  string // yalnız paths / group-paths (v0.10.2671)
	Group   string // yalnız group / group-paths (v0.10.2687): caller:<servis> | rest
	Sort    string
	Order   string
	Limit   int
	Offset  int
	Table   string // okuma planı
	MV      bool
	// TrendBucketSec — v0.10.2673: host trendinin kovası (10 / 60 / 300; liste
	// ve yol sayfasında 0). 10s tablo yeni dolduğunda 1m yükü 10 sn slotunda
	// servis edilmesin.
	TrendBucketSec int
	Bucket         string // cacheBucket(from, to)
}

// externalKey — SAF: alanlar NUL ile ayrılı FNV-64a (dbDetailTrendKey
// disiplini); aile öneki sabit ("external") — cache stats ölçü etiketi.
func externalKey(in externalKeyInput) string {
	h := fnv.New64a()
	for _, f := range []string{
		in.Kind, in.Host, in.Path, strconv.FormatBool(in.HasPath), in.Env, string(in.Scope), in.Q,
		in.Method, in.Group, in.Sort, in.Order, strconv.Itoa(in.Limit), strconv.Itoa(in.Offset),
		in.Table, strconv.FormatBool(in.MV), strconv.Itoa(in.TrendBucketSec),
	} {
		h.Write([]byte(f))
		h.Write([]byte{0})
	}
	// v3: v0.10.2671 — liste yükü tek biçim (zarf); eski sürümün çıplak dizi
	// slotu aynı anahtarla okunmasın.
	return fmt.Sprintf("external:v3:%s:%x:%s", in.Kind, h.Sum64(), in.Bucket)
}

// externalCommon — üç ucun ortak girdileri; hata → 400 metni.
type externalCommon struct {
	from, to time.Time
	env, q   string
	scope    chstore.OutboundScope
}

func parseExternalCommon(r *http.Request) (externalCommon, string) {
	qs := r.URL.Query()
	from, to := parseFromTo(r, time.Hour)
	c := externalCommon{from: from, to: to,
		env:   strings.TrimSpace(qs.Get("env")),
		q:     strings.TrimSpace(qs.Get("q")),
		scope: chstore.ParseOutboundScope(qs.Get("scope")),
	}
	if len(c.env) > externalEnvMax {
		return c, fmt.Sprintf("env en çok %d bayt", externalEnvMax)
	}
	if len(c.q) > externalQMax {
		return c, fmt.Sprintf("q en çok %d bayt", externalQMax)
	}
	return c, ""
}

func (c externalCommon) readQuery() chstore.OutboundReadQuery {
	return chstore.OutboundReadQuery{From: c.from, To: c.to, Env: c.env, Scope: c.scope, Q: c.q}
}

// parseExternalHost — host zorunlu, uzunluk sınırlı.
func parseExternalHost(r *http.Request) (string, string) {
	host := strings.TrimSpace(r.URL.Query().Get("host"))
	if host == "" {
		return "", "host required"
	}
	if len(host) > externalHostMax {
		return "", fmt.Sprintf("host en çok %d bayt", externalHostMax)
	}
	return host, ""
}

// getExternalHosts — /external listesi: dış hedef başına bir satır.
func (s *Server) getExternalHosts(w http.ResponseWriter, r *http.Request) {
	c, bad := parseExternalCommon(r)
	if bad != "" {
		writeJSONError(w, http.StatusBadRequest, bad)
		return
	}
	plan := s.store.OutboundPlan(r.Context(), c.from, c.to)
	// v0.10.2687 — ?view=grouped: tek servisin çağırdığı küçük hedefler o
	// servisin satırında toplanır. Başka her değer düz liste.
	kind, read := "list", s.store.GetOutboundHosts
	if r.URL.Query().Get("view") == "grouped" {
		kind, read = "grouped", s.store.GetOutboundHostsGrouped
	}
	key := externalKey(externalKeyInput{Kind: kind, Env: c.env, Scope: c.scope, Q: c.q,
		Table: plan.Table, MV: plan.MV, Bucket: cacheBucket(c.from, c.to)})
	s.serveCached(w, r, key, 30*time.Second, func(ctx context.Context) (any, error) {
		return read(ctx, plan, c.readQuery())
	})
}

// getExternalGroup — açılan grubun hedefleri (yalnız grup açılınca istenir).
func (s *Server) getExternalGroup(w http.ResponseWriter, r *http.Request) {
	group := r.URL.Query().Get("group")
	if len(group) > externalGroupMax || !chstore.ValidOutboundGroupKey(group) {
		writeJSONError(w, http.StatusBadRequest, "group geçersiz")
		return
	}
	c, bad := parseExternalCommon(r)
	if bad != "" {
		writeJSONError(w, http.StatusBadRequest, bad)
		return
	}
	c.q = "" // aramada uyan hedefler listenin kendi yanıtında
	plan := s.store.OutboundPlan(r.Context(), c.from, c.to)
	key := externalKey(externalKeyInput{Kind: "group", Group: group, Env: c.env, Scope: c.scope,
		Table: plan.Table, MV: plan.MV, Bucket: cacheBucket(c.from, c.to)})
	s.serveCached(w, r, key, 30*time.Second, func(ctx context.Context) (any, error) {
		return s.store.GetOutboundGroupHosts(ctx, plan, group, c.readQuery())
	})
}

// getExternalHostDetail — host detayı: RED karoları, trend (10s/1m/5m),
// çağıranlar, ilk 10 yol. Bugünkü çekmece alanları korunur.
func (s *Server) getExternalHostDetail(w http.ResponseWriter, r *http.Request) {
	host, bad := parseExternalHost(r)
	if bad != "" {
		writeJSONError(w, http.StatusBadRequest, bad)
		return
	}
	c, bad := parseExternalCommon(r)
	if bad != "" {
		writeJSONError(w, http.StatusBadRequest, bad)
		return
	}
	c.q = "" // detayda arama yok — anahtar da taşımasın
	// v0.10.2673 — detay planı trend kademesini de taşır (≤ 1 sa canlı → 10 sn).
	plan := s.store.OutboundHostPlan(r.Context(), c.from, c.to)
	key := externalKey(externalKeyInput{Kind: "host", Host: host, Env: c.env, Scope: c.scope,
		Table: plan.Table, MV: plan.MV, TrendBucketSec: plan.TrendGrain().BucketSec, Bucket: cacheBucket(c.from, c.to)})
	s.serveCached(w, r, key, 30*time.Second, func(ctx context.Context) (any, error) {
		return s.store.GetOutboundHostDetail(ctx, plan, host, c.readQuery())
	})
}

// getExternalHostPaths — sunucu sayfalı yol tablosu (+ ?path= odak trendi).
func (s *Server) getExternalHostPaths(w http.ResponseWriter, r *http.Request) {
	host, bad := parseExternalHost(r)
	if bad != "" {
		writeJSONError(w, http.StatusBadRequest, bad)
		return
	}
	c, bad := parseExternalCommon(r)
	if bad != "" {
		writeJSONError(w, http.StatusBadRequest, bad)
		return
	}
	pq, bad := parseExternalPaths(r, chstore.ParseOutboundPathsSort)
	if bad != "" {
		writeJSONError(w, http.StatusBadRequest, bad)
		return
	}
	plan := s.store.OutboundPlan(r.Context(), c.from, c.to)
	key := externalKey(pq.key(externalKeyInput{Kind: "paths", Host: host, Env: c.env, Scope: c.scope, Q: c.q,
		Table: plan.Table, MV: plan.MV, Bucket: cacheBucket(c.from, c.to)}))
	s.serveCached(w, r, key, 30*time.Second, func(ctx context.Context) (any, error) {
		rq := c.readQuery()
		rq.Method = pq.method
		return s.store.GetOutboundHostPaths(ctx, plan, host, rq, pq.sort, pq.limit, pq.offset, pq.focus)
	})
}

// getExternalGroupPaths — v0.10.2689: grubun bütün hedeflerindeki yollar
// (+ ?path=: o yolun çağrıldığı hedefler).
func (s *Server) getExternalGroupPaths(w http.ResponseWriter, r *http.Request) {
	group := r.URL.Query().Get("group")
	if len(group) > externalGroupMax || !chstore.ValidOutboundGroupKey(group) {
		writeJSONError(w, http.StatusBadRequest, "group geçersiz")
		return
	}
	c, bad := parseExternalCommon(r)
	if bad != "" {
		writeJSONError(w, http.StatusBadRequest, bad)
		return
	}
	pq, bad := parseExternalPaths(r, chstore.ParseOutboundGroupPathsSort)
	if bad != "" {
		writeJSONError(w, http.StatusBadRequest, bad)
		return
	}
	plan := s.store.OutboundPlan(r.Context(), c.from, c.to)
	key := externalKey(pq.key(externalKeyInput{Kind: "group-paths", Group: group, Env: c.env, Scope: c.scope, Q: c.q,
		Table: plan.Table, MV: plan.MV, Bucket: cacheBucket(c.from, c.to)}))
	s.serveCached(w, r, key, 30*time.Second, func(ctx context.Context) (any, error) {
		rq := c.readQuery()
		rq.Method = pq.method
		return s.store.GetOutboundGroupPaths(ctx, plan, group, rq, pq.sort, pq.limit, pq.offset, pq.focus)
	})
}

// externalPathsQuery — iki yol tablosunun (host, grup) ortak girdileri.
type externalPathsQuery struct {
	focus         *string // ?path=; nil = odak yok ("" = URL'siz yol)
	method        string
	sort          chstore.OutboundPathsSort
	limit, offset int
}

func parseExternalPaths(r *http.Request, parseSort func(key, order string) chstore.OutboundPathsSort) (externalPathsQuery, string) {
	qs := r.URL.Query()
	q := externalPathsQuery{method: strings.TrimSpace(qs.Get("method")), sort: parseSort(qs.Get("sort"), qs.Get("order"))}
	if qs.Has("path") {
		path := qs.Get("path")
		if len(path) > externalPathMax {
			return q, fmt.Sprintf("path en çok %d bayt", externalPathMax)
		}
		q.focus = &path
	}
	if len(q.method) > externalMethodMax {
		return q, fmt.Sprintf("method en çok %d bayt", externalMethodMax)
	}
	// Clamp anahtarın ÖNÜNDE (crafted ?limit= sınırsız ayrı girdi basmasın).
	q.limit, q.offset = chstore.ClampOutboundPaging(parseInt(qs.Get("limit"), 50), parseInt(qs.Get("offset"), 0), 50)
	return q, ""
}

// key — ortak girdileri önbellek anahtarına yazar.
func (q externalPathsQuery) key(in externalKeyInput) externalKeyInput {
	if q.focus != nil {
		in.Path, in.HasPath = *q.focus, true
	}
	in.Method, in.Sort, in.Order, in.Limit, in.Offset = q.method, q.sort.Key, "asc", q.limit, q.offset
	if q.sort.Desc {
		in.Order = "desc"
	}
	return in
}
