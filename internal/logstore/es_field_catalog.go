package logstore

// es_field_catalog.go — Loglar alan listesi (2026-12-31, Discover düzeni
// 3., 10. ve 11. maddeler): indeks eşlemesinin TEK bellek kopyası.
//
// Öncesi: alan listesi, liste sıralaması (es_sort.go) ve alan değerleri aynı
// soruyu ("bu alan ne tipte, hangi yazımla sayılır") ayrı ayrı soruyordu:
// ikisi kendi GetMapping'ini atıyor, alan değerleri ise deneyerek öğreniyordu
// (`f.keyword` boşsa `f`; düz metin alanında ES 400). Şimdi:
//
//   - fieldCatalog: tek GetMapping (son 24 saatin indeksleri), esCatalogTTL
//     süresince saklı, eşzamanlı isteyenler tek isteği paylaşır. Hata
//     SAKLANMAZ: "Yeniden dene" gerçekten yeniden sorar.
//   - ListFieldsBounded + SearchFields + esSortMap aynı kopyayı okur.
//   - alan değerleri kopyaya yalnız BAKAR (peekCatalog), eşlemeyi kendisi asla
//     istemez: kopya yoksa eski iki denemeli yol koşar ve bulduğu yazımı
//     saklar. Yani hiçbir durumda eskisinden çok istek gitmez.

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/elastic/go-elasticsearch/v8/esapi"
	"golang.org/x/sync/singleflight"
)

const (
	esCatalogTTL = 5 * time.Minute
	// esCatalogPeekMax — alan değerleri bu yaşa kadar kopyaya güvenir (yazım
	// kararı indeks şablonu değişince değişir, istek başına değil).
	esCatalogPeekMax = time.Hour
	esCatalogTimeout = 20 * time.Second
	esCatalogWindow  = 24 * time.Hour
	// FieldSearchMax — bir alan aramasının sonuç tavanı.
	FieldSearchMax = 100
	// esSpellingMax — denenerek öğrenilen yazımların tavanı (bellek sınırı).
	esSpellingMax = 512
)

// NoValues sebepleri (FieldStatsResult.NoValues).
const (
	NoValuesText    = "text"    // düz metin alanı: ES üst değer sayamaz
	NoValuesType    = "type"    // tip ya da eşleme ayarı saymaya uygun değil
	NoValuesUnknown = "unknown" // ES reddetti, eşleme elde yok: metin ya da değersiz
)

// esAggVerdict — alanın terms agg yazımı. Field "" = sayılamaz. Mixed =
// indeksler farklı eşlemiş; tek yazım yetmez, iki denemeli yol koşar.
type esAggVerdict struct {
	Field string
	Mixed bool
}

type esFieldCatalog struct {
	at       time.Time
	from     time.Time // eşlemesi okunan pencerenin başı
	paths    []string  // alfabetik, KIRPILMAMIŞ
	types    map[string]string
	agg      map[string]esAggVerdict
	sortable map[string]esSortable
}

type esCatalogCache struct {
	mu  sync.Mutex
	cat *esFieldCatalog
	sf  singleflight.Group
	// spelling — kopya yokken denenerek bulunan yazımlar; anahtar alan +
	// indeksler (aynı ad iki uygulamanın indeksinde farklı eşlenmiş olabilir).
	spelling map[string]esSpelling
}

type esSpelling struct {
	field   string
	expires time.Time
}

func isESTextType(t string) bool {
	switch t {
	case "text", "match_only_text", "annotated_text", "search_as_you_type", "semantic_text":
		return true
	}
	return false
}

// esAggSpelling — SAF: bir alanın eşlemesi → terms agg yazımı. known=false:
// tanınmayan tip, karar verilmez (deneyerek öğrenilir).
func esAggSpelling(path string, m map[string]any) (field string, known bool) {
	t, _ := m["type"].(string)
	if isESTextType(t) {
		if sub := keywordSubfield(m); sub != "" {
			sm := m["fields"].(map[string]any)[sub].(map[string]any)
			if dv, has := sm["doc_values"].(bool); !has || dv {
				return path + "." + sub, true
			}
		}
		if fd, _ := m["fielddata"].(bool); fd {
			return path, true
		}
		return "", true
	}
	switch t {
	case "keyword", "constant_keyword", "wildcard", "version", "flattened", "ip", "boolean",
		"date", "date_nanos", "long", "integer", "short", "byte", "double", "float",
		"half_float", "scaled_float", "unsigned_long", "token_count":
		if dv, has := m["doc_values"].(bool); has && !dv {
			return "", true
		}
		return path, true
	case "geo_point", "geo_shape", "point", "shape", "binary", "completion", "dense_vector",
		"sparse_vector", "rank_feature", "rank_features", "percolator", "histogram",
		"aggregate_metric_double", "integer_range", "float_range", "long_range",
		"double_range", "date_range", "ip_range":
		return "", true
	}
	return "", false
}

// walkProperties — SAF: mapping properties → yol → tip ve terms agg yazımı.
// Bütün yaprak tipler listelenir ("_" ile başlayan iç alanlar ve boş
// nesneler hariç); alias hedefinin tipini alır.
func walkProperties(prefix string, props map[string]any, types map[string]string, agg map[string]string) {
	aliases := map[string]string{}
	walkLeaves(prefix, props, types, agg, aliases)
	for name, target := range aliases {
		t, ok := types[target]
		if !ok {
			continue
		}
		types[name] = t
		if a, ok := agg[target]; ok {
			agg[name] = a
		}
	}
}

func walkLeaves(prefix string, props map[string]any, types, agg, aliases map[string]string) {
	for name, raw := range props {
		if name == "" || name[0] == '_' {
			continue
		}
		m, _ := raw.(map[string]any)
		if m == nil {
			continue
		}
		path := name
		if prefix != "" {
			path = prefix + "." + name
		}
		if nested, ok := m["properties"].(map[string]any); ok {
			walkLeaves(path, nested, types, agg, aliases)
			continue
		}
		t, _ := m["type"].(string)
		switch t {
		case "", "object", "nested":
			continue
		case "alias":
			if p, _ := m["path"].(string); p != "" {
				aliases[path] = p
			}
			continue
		}
		types[path] = t
		if f, known := esAggSpelling(path, m); known {
			agg[path] = f
		}
	}
}

// buildFieldCatalog — SAF: indeks → properties haritasından katalog.
// İndeksler ad sırasıyla gezilir: tip çakışmasında sonuç her seferinde aynı.
func buildFieldCatalog(indices map[string]map[string]any) *esFieldCatalog {
	c := &esFieldCatalog{types: map[string]string{}, agg: map[string]esAggVerdict{}, sortable: map[string]esSortable{}}
	names := make([]string, 0, len(indices))
	for n := range indices {
		names = append(names, n)
	}
	sort.Strings(names)
	undecided := map[string]bool{}
	for _, n := range names {
		types, agg := map[string]string{}, map[string]string{}
		walkProperties("", indices[n], types, agg)
		walkSortable("", indices[n], c.sortable)
		for p, t := range types {
			c.types[p] = t
			f, known := agg[p]
			if !known {
				undecided[p] = true
				continue
			}
			if prev, ok := c.agg[p]; ok && prev.Field != f {
				c.agg[p] = esAggVerdict{Mixed: true}
			} else if !ok {
				c.agg[p] = esAggVerdict{Field: f}
			}
		}
	}
	for p := range undecided {
		delete(c.agg, p)
	}
	c.paths = make([]string, 0, len(c.types))
	for p := range c.types {
		c.paths = append(c.paths, p)
	}
	sort.Strings(c.paths)
	return c
}

// verdict — alanın yazım kararı; ok=false: katalog bu alanı bilmiyor.
// `flattened` alanın alt anahtarları eşlemede görünmez ama aynen sayılır.
func (c *esFieldCatalog) verdict(field string) (esAggVerdict, bool) {
	if v, ok := c.agg[field]; ok {
		return v, true
	}
	if _, listed := c.types[field]; listed {
		return esAggVerdict{}, false
	}
	for i := strings.LastIndexByte(field, '.'); i > 0; i = strings.LastIndexByte(field[:i], '.') {
		if c.types[field[:i]] == "flattened" {
			return esAggVerdict{Field: field}, true
		}
	}
	return esAggVerdict{}, false
}

// describe — yol listesinin tipleri ve değeri sayılamayanları.
func (c *esFieldCatalog) describe(paths []string) (types map[string]string, noValues []string) {
	types = make(map[string]string, len(paths))
	for _, p := range paths {
		types[p] = c.types[p]
		if v, ok := c.agg[p]; ok && !v.Mixed && v.Field == "" {
			noValues = append(noValues, p)
		}
	}
	return types, noValues
}

// fieldCatalog — saklı katalog; yoksa ya da eskiyse tek GetMapping. İstek
// çağıranın bağlamından ayrıktır: ilk isteyen vazgeçse de bekleyenler düşmez.
func (s *ESStore) fieldCatalog(ctx context.Context) (*esFieldCatalog, error) {
	c := &s.catalog
	c.mu.Lock()
	cat := c.cat
	c.mu.Unlock()
	if cat != nil && time.Since(cat.at) < esCatalogTTL {
		return cat, nil
	}
	ch := c.sf.DoChan("mapping", func() (any, error) {
		fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), esCatalogTimeout)
		defer cancel()
		fresh, err := s.loadFieldCatalog(fctx)
		if err != nil {
			return nil, err
		}
		c.mu.Lock()
		c.cat = fresh
		c.mu.Unlock()
		return fresh, nil
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-ch:
		if r.Err != nil {
			return nil, r.Err
		}
		return r.Val.(*esFieldCatalog), nil
	}
}

// loadFieldCatalog — v0.9.292: çıplak desen değil, son 24 saatin indeksleri;
// bu bir keşif listesi, envanter değil.
func (s *ESStore) loadFieldCatalog(ctx context.Context) (*esFieldCatalog, error) {
	to := time.Now()
	from := to.Add(-esCatalogWindow)
	props := map[string]map[string]any{}
	for _, part := range chunkIndexPath(s.bodyIndices(ctx, Filter{From: from, To: to}), esMaxIndexPath) {
		if err := s.loadMappings(ctx, part, props); err != nil {
			return nil, err
		}
	}
	cat := buildFieldCatalog(props)
	cat.at, cat.from = to, from
	return cat, nil
}

// loadMappings — bir indeks parçasının mapping'ini props'a ekler.
func (s *ESStore) loadMappings(ctx context.Context, indices []string, props map[string]map[string]any) error {
	// Listelendikten sonra silinen tek indeks bütün kataloğu düşürmesin.
	tru := true
	res, err := esapi.IndicesGetMappingRequest{Index: indices, AllowNoIndices: &tru, IgnoreUnavailable: &tru}.Do(ctx, s.cli)
	if err != nil {
		return fmt.Errorf("ES get mapping: %w", err)
	}
	defer res.Body.Close()
	if res.IsError() {
		// 401/403 tipli döner (sourcestate.ErrUnauthorized, v0.10.944).
		return parseESError("get mapping", res, s.cfg.Index)
	}
	var body map[string]struct {
		Mappings struct {
			Properties map[string]any `json:"properties"`
		} `json:"mappings"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return fmt.Errorf("ES get mapping: %w", err)
	}
	for n, idx := range body {
		props[n] = idx.Mappings.Properties
	}
	return nil
}

// peekCatalog — elde varsa katalog; ASLA istek atmaz.
func (s *ESStore) peekCatalog() *esFieldCatalog {
	s.catalog.mu.Lock()
	defer s.catalog.mu.Unlock()
	if c := s.catalog.cat; c != nil && time.Since(c.at) < esCatalogPeekMax {
		return c
	}
	return nil
}

func esSpellingKey(field string, idx []string) string {
	return field + "\x00" + strings.Join(idx, ",")
}

func (s *ESStore) learnedSpelling(key string) (string, bool) {
	s.catalog.mu.Lock()
	defer s.catalog.mu.Unlock()
	v, ok := s.catalog.spelling[key]
	return v.field, ok && time.Now().Before(v.expires)
}

func (s *ESStore) learnSpelling(key, field string) {
	s.catalog.mu.Lock()
	defer s.catalog.mu.Unlock()
	if s.catalog.spelling == nil || len(s.catalog.spelling) >= esSpellingMax {
		s.catalog.spelling = map[string]esSpelling{}
	}
	s.catalog.spelling[key] = esSpelling{field: field, expires: time.Now().Add(groupFieldTTL)}
}

// isNotAggregatableErr — ES "bu alanda terms agg koşmaz" reddi mi (metin
// alanı, doc_values'u kapalı alan, desteklenmeyen tip).
func isNotAggregatableErr(err error) bool {
	if err == nil {
		return false
	}
	m := strings.ToLower(err.Error())
	return strings.Contains(m, "fielddata") || strings.Contains(m, "not supported for aggregation") ||
		strings.Contains(m, "text fields are not optimised")
}

// fieldStatsResolved — alan değerleri için doğru yazımı seçip `try`ı en az
// kez çağırır: karar eldeyse 1 (metin alanında 0), değilse eskisi gibi en çok 2.
func (s *ESStore) fieldStatsResolved(f Filter, field string, idx []string, try func(string) (*FieldStatsResult, error)) (*FieldStatsResult, error) {
	if strings.HasSuffix(field, ".keyword") {
		return try(field)
	}
	keyword := field + ".keyword"
	mixed := false
	if cat := s.peekCatalog(); cat != nil {
		if v, ok := cat.verdict(field); ok && !v.Mixed {
			if v.Field == "" {
				reason := NoValuesType
				if isESTextType(cat.types[field]) {
					reason = NoValuesText
				}
				return &FieldStatsResult{Field: field, Values: []FieldValueCount{}, NoValues: reason}, nil
			}
			res, err := try(v.Field)
			if !f.From.Before(cat.from) || (err == nil && len(res.Values) > 0) || (err != nil && !isNotAggregatableErr(err)) {
				return res, err
			}
			// Pencere, eşlemesi okunan günden eski: o günün indeksleri alanı
			// öteki yazımla eşlemiş olabilir. Bir kez o denenir (eski tavan: 2).
			alt := keyword
			if v.Field != field {
				alt = field
			}
			altRes, altErr := try(alt)
			if altErr != nil && isNotAggregatableErr(altErr) && err == nil {
				return res, nil
			}
			return altRes, altErr
		} else if ok {
			mixed = true
		}
	}
	// Anahtar DAR listeden: desene düşen pencereler aynı anahtarı paylaşmasın.
	key := esSpellingKey(field, idx)
	if sp, ok := s.learnedSpelling(key); ok && !mixed {
		return try(sp)
	}
	res, err := try(keyword)
	if err != nil {
		return nil, err
	}
	if len(res.Values) > 0 {
		s.learnSpelling(key, keyword)
		return res, nil
	}
	bare, err := try(field)
	if isNotAggregatableErr(err) {
		res.NoValues = NoValuesUnknown
		return res, nil
	}
	if err == nil && len(bare.Values) > 0 {
		s.learnSpelling(key, field)
	}
	return bare, err
}

// FieldSearchResult — alan adı araması (GET /api/logs/fields/search).
type FieldSearchResult struct {
	Fields []string `json:"fields"`
	// Matched — eşleşen yol sayısı, FieldSearchMax kırpmasından önce.
	Matched  int               `json:"matched"`
	Types    map[string]string `json:"types"`
	NoValues []string          `json:"noValues,omitempty"`
}

// FieldSearcher — isteğe bağlı backend yeteneği: kırpılmamış alan listesinde
// arama. CH uygulamaz (listesi zaten kırpılmış önek değil).
type FieldSearcher interface {
	SearchFields(ctx context.Context, q string, limit int) (FieldSearchResult, error)
}

// SearchFields — saklı katalogda arama; belge aranmaz, katalog elde yoksa bir
// GetMapping.
func (s *ESStore) SearchFields(ctx context.Context, q string, limit int) (FieldSearchResult, error) {
	cat, err := s.fieldCatalog(ctx)
	if err != nil {
		return FieldSearchResult{}, err
	}
	hits := searchFieldPaths(cat.paths, q)
	matched := len(hits)
	if limit <= 0 || limit > FieldSearchMax {
		limit = FieldSearchMax
	}
	if matched > limit {
		hits = hits[:limit]
	}
	types, noValues := cat.describe(hits)
	return FieldSearchResult{Fields: hits, Matched: matched, Types: types, NoValues: noValues}, nil
}

// searchFieldPaths — SAF: harf duyarsız alt dize. Sıra: tam ad, yolun ya da
// son parçasının başı, kalanlar; her grup alfabetik (paths sıralı gelir).
func searchFieldPaths(paths []string, q string) []string {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return []string{}
	}
	var groups [3][]string
	for _, p := range paths {
		l := strings.ToLower(p)
		if !strings.Contains(l, q) {
			continue
		}
		leaf := l[strings.LastIndexByte(l, '.')+1:]
		g := 2
		switch {
		case l == q || leaf == q:
			g = 0
		case strings.HasPrefix(l, q) || strings.HasPrefix(leaf, q):
			g = 1
		}
		groups[g] = append(groups[g], p)
	}
	out := make([]string, 0, len(groups[0])+len(groups[1])+len(groups[2]))
	for _, g := range groups {
		out = append(out, g...)
	}
	return out
}
