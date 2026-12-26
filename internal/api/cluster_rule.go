package api

// cluster_rule.go — Explore'un cluster adı kuralının HTTP tarafı (explore-ab
// S3; kural ve ifade chstore/cluster_rule.go).
//
// Explore isteği `clusterRule=1` taşır; burada `cluster`,
// `resource.k8s.cluster.name` ve `resource.openshift.cluster.name` tek sanal
// anahtara (cluster.resolved) çevrilir: bölme, süzgeç, DSL ve grup birlikte.
// Handler'lar kuralı bilmez. Bayrak taşımayan istek bayt bayt aynıdır.
// /traces bağlantısı anahtarı doğrudan taşır (FE sourceHref.ts).

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	clusterRuleTTL     = 5 * time.Minute
	clusterRuleRetry   = 30 * time.Second
	clusterRuleMaxWait = 2 * time.Second
)

// clusterRuleKeyTag — SAF: önbellek anahtarı payı. Bilinen adlar cevabı
// değiştirir, o yüzden anahtara özetleri girer (v0.5.187).
func clusterRuleKeyTag(text ...string) string {
	for _, t := range text {
		if strings.Contains(t, chstore.ClusterRuleKey) {
			return ":cr=" + chstore.KnownClustersDigest()
		}
	}
	return ""
}

// rewriteClusterRule — cluster anahtarlarını yerinde çevirir, bayrağı siler.
// Çözülemeyen değer olduğu gibi kalır; hatasını handler verir.
func rewriteClusterRule(q url.Values) {
	q.Del("clusterRule")
	if gb, ok := chstore.ClusterRuleGroupBy(splitNonEmpty(q.Get("groupBy"), ',')); ok {
		q.Set("groupBy", strings.Join(gb, ","))
	}
	for _, p := range [][2]string{{"filters", "dsl"}, {"selFilters", "selDsl"}, {"aFilters", ""}, {"bFilters", ""}} {
		fs, err := parseFiltersAndDSL(q.Get(p[0]), q.Get(p[1]))
		if err != nil {
			continue
		}
		// DSL metni yeniden yazılmaz: yan tümceleri süzgece katılır (handler da
		// ikisini AND'ler).
		if fs, ok := chstore.ClusterRuleFilters(fs); ok {
			if b, err := json.Marshal(fs); err == nil {
				q.Set(p[0], string(b))
				q.Del(p[1])
			}
		}
	}
	if g, err := parseFilterGroup(q.Get("filterGroup")); err == nil {
		if g, ok := chstore.ClusterRuleGroup(g); ok {
			if b, err := json.Marshal(g); err == nil {
				q.Set("filterGroup", string(b))
			}
		}
	}
}

// clusterRuleLoader — bilinen adları okur ve chstore'a verir. İlk istek en çok
// maxWait bekler; sonrası arka planda tazelenir. Okunamazsa önceki liste, o da
// yoksa yalnız cluster kaydı kalır.
type clusterRuleLoader struct {
	registry func() []string
	fetch    func(context.Context) ([]string, error)
	set      func([]string)
	now      func() time.Time
	maxWait  time.Duration

	mu     sync.Mutex
	next   time.Time // bundan önce yeniden okunmaz
	loaded bool      // en az bir başarılı okuma
	busy   chan struct{}
}

func (l *clusterRuleLoader) clock() time.Time {
	if l.now != nil {
		return l.now()
	}
	return time.Now()
}

func (l *clusterRuleLoader) ensure(ctx context.Context) {
	l.mu.Lock()
	if l.busy == nil && !l.clock().Before(l.next) {
		l.busy = make(chan struct{})
		go l.load(l.busy)
	}
	busy, loaded, wait := l.busy, l.loaded, l.maxWait
	l.mu.Unlock()
	if busy == nil || loaded {
		return
	}
	if wait <= 0 {
		wait = clusterRuleMaxWait
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-busy:
	case <-t.C:
	case <-ctx.Done():
	}
}

// wait — testler: süren okuma bitsin.
func (l *clusterRuleLoader) wait() {
	l.mu.Lock()
	busy := l.busy
	l.mu.Unlock()
	if busy != nil {
		<-busy
	}
}

func (l *clusterRuleLoader) load(done chan struct{}) {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	var names []string
	if l.registry != nil {
		names = l.registry()
	}
	seen, err := l.fetch(ctx)
	l.mu.Lock()
	defer l.mu.Unlock()
	switch {
	case err == nil:
		l.set(append(names, seen...))
		l.loaded, l.next = true, l.clock().Add(clusterRuleTTL)
	default:
		log.Printf("[cluster-rule] görülen cluster adları okunamadı: %v", err)
		if !l.loaded {
			l.set(names)
		}
		l.next = l.clock().Add(clusterRuleRetry)
	}
	l.busy = nil
	close(done)
}

func (l *clusterRuleLoader) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.RawQuery, "clusterRule=1") {
			q := r.URL.Query()
			rewriteClusterRule(q)
			u := *r.URL
			u.RawQuery = q.Encode()
			r.URL = &u // yerinde: mux'un yazdığı r.Pattern'i dıştaki ölçüm okur
		}
		if strings.Contains(r.URL.RawQuery, chstore.ClusterRuleKey) {
			l.ensure(r.Context())
		}
		next.ServeHTTP(w, r)
	})
}

// clusterRuleNames — Server başına yükleyici (api.go struct'ı büyümez).
var clusterRuleNames sync.Map // *Server → *clusterRuleLoader

func (s *Server) clusterRuleLoader() *clusterRuleLoader {
	if l, ok := clusterRuleNames.Load(s); ok {
		return l.(*clusterRuleLoader)
	}
	l, _ := clusterRuleNames.LoadOrStore(s, &clusterRuleLoader{
		registry: func() []string {
			var out []string
			for _, c := range s.thanos.CurrentSettings().Clusters {
				out = append(out, c.SpanClusterKeys()...)
			}
			return out
		},
		fetch: s.observedClusterNames,
		set:   chstore.SetKnownClusters,
	})
	return l.(*clusterRuleLoader)
}

// observedClusterNames — son 1 saatte `cluster` kolonunda görülen adlar; pod'lar
// Redis'teki tek okumayı paylaşır.
func (s *Server) observedClusterNames(ctx context.Context) ([]string, error) {
	body, _, err := s.cachedJSON(ctx, "cluster-rule:names", clusterRuleTTL, false, func(ctx context.Context) (any, error) {
		now := time.Now()
		return s.store.ListClusters(ctx, now.Add(-time.Hour), now)
	})
	if err != nil {
		return nil, err
	}
	var names []string
	return names, json.Unmarshal(body, &names)
}

func (s *Server) withClusterRule(next http.Handler) http.Handler {
	return s.clusterRuleLoader().middleware(next)
}
