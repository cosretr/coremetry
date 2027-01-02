package mcptools

// attr_discovery.go — v0.10.472 (CoSRE Telemetry Agent Faz 3, F3-1; audit
// G4/G5): describe_attributes + find_attribute_by_value. Kural (audit §6,
// Ek A adım 3): span attribute'una süzgeç koymadan ÖNCE anahtarı keşfet —
// model anahtar UYDURMAZ. "apigateway.example.com" server.address'te mi,
// http.host'ta mı, url.full'un içinde mi: örneklem söyler, prob doğrular.
//
// Dürüstlük: örneklem 5000 span (sample_relative:true, sayılar oran değil
// sıra bilgisi); kesin sayı yalnız kolon/kvh probu varken (basis). Kapsam
// zorunlu (servis / namespace / cluster) — filo geneli dizi taraması yok
// (Traces perf tuzağı). Pencere varsayılan 30 dk, prob ≤ 6 saat.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"sort"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcp"
)

const (
	attrProbeMaxRangeS = 6 * 3600
	// attrProbeMaxKeys — v0.10.488 (Astra #2): 6 → 3 seri prob (her biri 3 s
	// tavanlı count); zaman aşımı sessiz düşmez, probe_timeouts ile ilan edilir.
	attrProbeMaxKeys = 3
	// attrValueMaxRunes / attrSampleMaxTotal — v0.10.488 (Astra #4): modele
	// giden ham değer uzunluğu ve toplam örnek değer sayısı tavanı.
	attrValueMaxRunes  = 160
	attrSampleMaxTotal = 800
)

// capSampleValues — SAF: değer başına rune tavanı ("…" ile) ve toplam tavan.
func capSampleValues(rows []chstore.ServiceAttrRow) ([]chstore.ServiceAttrRow, bool) {
	total, truncated := 0, false
	out := make([]chstore.ServiceAttrRow, 0, len(rows))
	for _, r := range rows {
		var vals []string
		for _, v := range r.SampleValues {
			if total >= attrSampleMaxTotal {
				truncated = true
				break
			}
			if rs := []rune(v); len(rs) > attrValueMaxRunes {
				v = string(rs[:attrValueMaxRunes]) + "…"
				truncated = true
			}
			vals = append(vals, v)
			total++
		}
		r.SampleValues = vals
		out = append(out, r)
	}
	return out, truncated
}

// valueKeyDictionary — bir değerin ŞEKLİNE göre aday anahtarlar (örneklemde
// görünmese de probe edilir): host → adres anahtarları, yol → route/path.
var valueKeyDictionary = []struct {
	shape string
	keys  []string
}{
	{"host", []string{"server.address", "http.host", "net.peer.name", "net.host.name", "url.full", "http.url", "peer.hostname", "server.socket.address"}},
	{"path", []string{"http.route", "url.path", "http.target", "url.full", "http.url"}},
	// v0.10.2356 (investigation-design S2) — IP değeri ayrı şekil: istemci
	// adresi anahtarları (ClientIPKeys, kapalı liste) önce, sonra sunucu adresi.
	// Eskiden "host" sayılırdı ve host sözlüğünde client.address yoktu.
	{"ip", append(append([]string(nil), ClientIPKeys...), "server.address", "server.socket.address")},
}

// valueShape — "ip" (tam IPv4 / IPv6 adresi; v0.10.2356), "host" (nokta
// içeren ad, boşluksuz, / yok), "path" ("/" ile başlar), "other". Saf.
func valueShape(v string) string {
	v = strings.TrimSpace(v)
	if a, err := netip.ParseAddr(v); err == nil && a.Zone() == "" {
		return "ip"
	}
	switch {
	case strings.HasPrefix(v, "/"):
		return "path"
	case strings.Contains(v, ".") && !strings.ContainsAny(v, " /"):
		return "host"
	}
	return "other"
}

func dictionaryKeys(shape string) []string {
	for _, d := range valueKeyDictionary {
		if d.shape == shape {
			return d.keys
		}
	}
	return nil
}

// AttrKeyInfo — describe satırı.
type AttrKeyInfo struct {
	Key          string   `json:"key"`
	Scope        string   `json:"scope"` // span | resource
	Occurrences  uint64   `json:"occurrences"`
	SampleValues []string `json:"sample_values"`
	Column       string   `json:"column,omitempty"` // tipli/terfi kolon (kesin + hızlı süzgeç)
	Indexed      bool     `json:"indexed"`          // kolon ya da kvh bloom
}

func tagKeys(rows []chstore.ServiceAttrRow, kvh bool) []AttrKeyInfo {
	out := make([]AttrKeyInfo, 0, len(rows))
	for _, r := range rows {
		k := AttrKeyInfo{Key: r.Key, Scope: r.Scope, Occurrences: r.Occurrences, SampleValues: r.SampleValues}
		if col, _, ok := chstore.AttrKeyColumn(r.Key); ok {
			k.Column, k.Indexed = col, true
		} else {
			k.Indexed = kvh
		}
		out = append(out, k)
	}
	return out
}

// AttrValueMatch — find_attribute_by_value satırı.
type AttrValueMatch struct {
	Key         string `json:"key"`
	Scope       string `json:"scope"`
	Match       string `json:"match"` // exact | substring
	SampleHits  int    `json:"sample_hits"`
	Confirmed   bool   `json:"confirmed"`
	Count       uint64 `json:"count,omitempty"`
	Basis       string `json:"basis"` // sample | column | kvh
	Column      string `json:"column,omitempty"`
	FilterOp    string `json:"filter_op"` // = | LIKE
	FilterValue string `json:"filter_value"`
}

// MatchSamples — SAF: örneklem satırlarında değeri ara (tam / alt-dize).
func MatchSamples(rows []chstore.ServiceAttrRow, value string) []AttrValueMatch {
	lv := strings.ToLower(strings.TrimSpace(value))
	var out []AttrValueMatch
	for _, r := range rows {
		exact, sub := 0, 0
		for _, v := range r.SampleValues {
			x := strings.ToLower(v)
			switch {
			case x == lv:
				exact++
			case strings.Contains(x, lv):
				sub++
			}
		}
		if exact == 0 && sub == 0 {
			continue
		}
		m := AttrValueMatch{Key: r.Key, Scope: r.Scope, Basis: "sample", FilterValue: value}
		if exact > 0 {
			m.Match, m.SampleHits, m.FilterOp = "exact", exact, "="
		} else {
			m.Match, m.SampleHits, m.FilterOp, m.FilterValue = "substring", sub, "LIKE", value
		}
		if col, _, ok := chstore.AttrKeyColumn(r.Key); ok {
			m.Column = col
		}
		out = append(out, m)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Match != out[j].Match {
			return out[i].Match == "exact"
		}
		return out[i].SampleHits > out[j].SampleHits
	})
	return out
}

type attrScopeArgs struct {
	Service   string `json:"service,omitempty"`
	Namespace string `json:"namespace,omitempty"`
	Cluster   string `json:"cluster,omitempty"`
	RangeS    int    `json:"range_s,omitempty"`
}

func (a attrScopeArgs) scope(d Deps) (chstore.AttrScope, error) {
	sc := chstore.AttrScope{Service: strings.TrimSpace(a.Service), Namespace: strings.TrimSpace(a.Namespace)}
	if c := strings.TrimSpace(a.Cluster); c != "" {
		cs, ok := clustersFor(d, c)
		if !ok || len(cs) == 0 {
			return sc, unknownClusterErr(d, c)
		}
		sc.Clusters = cs[0].SpanValues
		if len(sc.Clusters) == 0 {
			sc.Clusters = []string{cs[0].Name}
		}
	}
	if sc.Service == "" && sc.Namespace == "" && len(sc.Clusters) == 0 {
		return sc, fmt.Errorf("kapsam zorunlu: service, namespace ya da cluster (tüm servislerde attribute taraması yok — önce resolve_entity)")
	}
	return sc, nil
}

func clampProbeRange(rangeS int) int {
	if rangeS <= 0 {
		return 1800
	}
	if rangeS > attrProbeMaxRangeS {
		return attrProbeMaxRangeS
	}
	return rangeS
}

var attrScopeProps = map[string]any{
	"service":   map[string]any{"type": "string", "description": "Exact service.name (from list_services / resolve_entity)."},
	"namespace": map[string]any{"type": "string", "description": "Exact Kubernetes namespace (k8s.namespace.name)."},
	"cluster":   map[string]any{"type": "string", "description": "Remote Cluster id / name / span value (from list_clusters)."},
	"range_s":   map[string]any{"type": "integer", "minimum": 60, "maximum": attrProbeMaxRangeS, "description": "Lookback in seconds. Default 1800, max 21600 (attribute scans are the slow path)."},
}

func withProps(extra map[string]any) map[string]any {
	m := map[string]any{}
	for k, v := range attrScopeProps {
		m[k] = v
	}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

// ─── describe_attributes ───────────────────────────────────────

type describeAttrsArgs struct {
	attrScopeArgs
	Top     int `json:"top,omitempty"`
	Samples int `json:"samples,omitempty"`
}

func describeAttributesTool(d Deps) mcp.Tool {
	return mcp.Tool{
		Name:             "describe_attributes",
		ShortDescription: "Kapsamdaki (servis/namespace/cluster) span+resource attribute anahtarları, örnek değerleri, hangisinin tipli/terfi kolonu ya da indeksi var. Süzgeçten ÖNCE zorunlu.",
		WhenToUse:        "Listing the real attribute keys of a scope before filtering traces on one.",
		WhenNot:          "Finding which key holds a known value; use find_attribute_by_value.",
		Description: "Discover which span and resource attribute keys a scope (service, namespace or cluster; at least one required) actually emits, with occurrence counts and a few sample " +
			"values per key, plus whether each key maps to a typed/promoted column or the attribute hash index (`indexed`). MANDATORY before filtering search_traces on any attribute " +
			"key: never invent a key — if it is not in this list, it does not exist in this scope's recent spans. Counts are SAMPLE-relative (5000 recent spans), for ranking only. " +
			"Prefer `column`/`indexed` keys for filters; a non-indexed key over a wide window is the known slow path.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": withProps(map[string]any{
				"top":     map[string]any{"type": "integer", "minimum": 1, "maximum": 200, "description": "Keys per scope (span / resource). Default 50."},
				"samples": map[string]any{"type": "integer", "minimum": 1, "maximum": 50, "description": "Sample values per key. Default 10."},
			}),
		},
		MinRole: "",
		Handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			var a describeAttrsArgs
			if len(raw) > 0 {
				if err := json.Unmarshal(raw, &a); err != nil {
					return nil, fmt.Errorf("decode args: %w", err)
				}
			}
			if ChatReadsOn(ctx) && strings.TrimSpace(a.Service+a.Namespace+a.Cluster) == "" {
				return fleetAttributes(ctx, d, a)
			}
			sc, err := a.scope(d)
			if err != nil {
				return nil, err
			}
			from, to := rangeWindow(ctx, clampProbeRange(a.RangeS))
			rows, err := d.Store.GetScopedAttrs(ctx, sc, from, to, a.Top, a.Samples)
			if err != nil {
				return nil, err
			}
			rows, capped := capSampleValues(rows)
			keys := tagKeys(rows, chstore.AttrIndexAvailable())
			res := map[string]any{
				"scope": map[string]any{"service": sc.Service, "namespace": sc.Namespace, "clusters": sc.Clusters},
				"keys":  keys, "count": len(keys), "window_s": int(to.Sub(from).Seconds()),
				"sample_relative": true, "sample_spans": chstore.ScopedAttrsInnerLimit, "sample_order": sc.SampleOrder(),
				"values_capped": capped, "attr_index": chstore.AttrIndexAvailable(),
			}
			if len(keys) == 0 {
				res["hint"] = "Bu kapsamda pencerede span yok ya da attribute taşımıyor — pencereyi büyüt (≤6 saat) ya da kapsamı doğrula (resolve_entity)."
			}
			return res, nil
		},
	}
}

// fleetAttributes — kapsamsız soru ("hangi alanlara göre arayabilirim"): filo
// taranmaz, en yoğun birkaç servisin örneklemi okunur ve bu söylenir.
func fleetAttributes(ctx context.Context, d Deps, a describeAttrsArgs) (any, error) {
	from, to := rangeWindow(ctx, clampProbeRange(a.RangeS))
	svcs, _, err := readServices(WithChatReadHints(ctx, "", 0), d, from, to, "", "", attrFleetServices)
	if err != nil {
		return nil, err
	}
	var (
		sets  [][]chstore.ServiceAttrRow
		names []string
	)
	for _, s := range svcs {
		rows, err := d.Store.GetScopedAttrs(ctx, chstore.AttrScope{Service: s.Name}, from, to, a.Top, a.Samples)
		if err != nil {
			continue // okunamayan servis nota girmez
		}
		sets, names = append(sets, rows), append(names, s.Name)
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("attribute örneklemi okunamadı; bir servis adıyla yeniden dene")
	}
	rows, capped := capSampleValues(mergeScopedAttrs(sets, clampLimit(a.Top, 50, 200)))
	keys := tagKeys(rows, chstore.AttrIndexAvailable())
	return map[string]any{
		"services_read": names, "keys": keys, "count": len(keys), "window_s": int(to.Sub(from).Seconds()),
		"sample_relative": true, "sample_spans": chstore.ScopedAttrsInnerLimit, "values_capped": capped,
		"note": "Yalnız en çok çağrı alan " + fmt.Sprint(len(names)) + " servisin (" + strings.Join(names, ", ") + ") son span örneklemi; öteki servislerde başka alanlar olabilir. Bunu söyle.",
	}, nil
}

// ─── find_attribute_by_value ───────────────────────────────────

type findAttrByValueArgs struct {
	attrScopeArgs
	Value string `json:"value"`
}

func findAttributeByValueTool(d Deps) mcp.Tool {
	return mcp.Tool{
		Name:             "find_attribute_by_value",
		ShortDescription: "Bir değer (host, yol, kod) kapsamda HANGİ attribute anahtar(lar)ında geçiyor: örneklem + kolon/kvh probu; süzgeç için anahtar+op verir. Anahtar tahmin etme, bunu çağır.",
		WhenToUse:        "Finding which attribute key carries a value the user quoted.",
		WhenNot:          "Listing all keys of a scope; use describe_attributes.",
		Description: "Given a value the operator quoted (a host like apigateway.example.com, a path like /payment/3dsecure, a code), find which attribute keys carry it in the scope: " +
			"the scope's sampled keys are searched for exact and substring hits, keys typical for the value's shape (server.address / http.host / net.peer.name / url.full for hosts; " +
			"http.route / url.path / http.target for paths) are probed too, and every candidate with a typed/promoted column or the hash index gets an exact count (`confirmed`, `basis`). " +
			"Use the returned `filter_op` + `filter_value` per key in search_traces; when several keys match, search each key and merge — and say which keys you used. " +
			"Substring hits (a host inside url.full) are sample-only evidence: report them as such.",
		InputSchema: map[string]any{
			"type":       "object",
			"properties": withProps(map[string]any{"value": map[string]any{"type": "string", "description": "The value verbatim (case-insensitive)."}}),
			"required":   []string{"value"},
		},
		MinRole: "",
		Handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			var a findAttrByValueArgs
			if len(raw) > 0 {
				if err := json.Unmarshal(raw, &a); err != nil {
					return nil, fmt.Errorf("decode args: %w", err)
				}
			}
			value := strings.TrimSpace(a.Value)
			if len(value) < 2 {
				return nil, fmt.Errorf("value zorunlu (≥2 karakter)")
			}
			sc, err := a.scope(d)
			if err != nil {
				return nil, err
			}
			from, to := rangeWindow(ctx, clampProbeRange(a.RangeS))
			rows, err := d.Store.FindScopedAttrs(ctx, sc, from, to, 100, 20, value)
			if err != nil {
				return nil, err
			}
			// Kırpma YOK: örnekler yalnız eşleştirmede kullanılır, modele gitmez
			// (toplam değer tavanı aranan değeri taşıyan anahtarı düşürüyordu).
			matches := MatchSamples(rows, value)
			shape := valueShape(value)
			seen := map[string]bool{}
			for _, m := range matches {
				seen[m.Key] = true
			}
			for _, k := range dictionaryKeys(shape) {
				if !seen[k] {
					matches = append(matches, AttrValueMatch{Key: k, Scope: "span", Match: "dictionary", Basis: "sample", FilterOp: "=", FilterValue: value})
					seen[k] = true
				}
			}
			// Kesin prob: ilk N aday (kolon ya da kvh); yalnız tam eşleşme anlamlı.
			// v0.10.488 (Astra #2): zaman aşımı/hata SESSİZ düşmez — probe_timeouts.
			probed := 0
			var probeTimeouts []string
			for i := range matches {
				if probed >= attrProbeMaxKeys || matches[i].Match == "substring" {
					continue
				}
				count, basis, perr := d.Store.AttrValueProbe(ctx, sc, matches[i].Key, value, from, to)
				if basis == chstore.ProbeNone {
					continue
				}
				probed++
				if perr != nil {
					probeTimeouts = append(probeTimeouts, matches[i].Key)
					matches[i].Basis = "probe_failed"
					continue
				}
				matches[i].Basis, matches[i].Count, matches[i].Confirmed = basis, count, count > 0
				if col, _, ok := chstore.AttrKeyColumn(matches[i].Key); ok {
					matches[i].Column = col
				}
			}
			// Sözlük adayı hiçbir yerde görülmediyse (örneklem yok, prob 0/yok) düşür.
			kept := matches[:0]
			for _, m := range matches {
				if m.Match == "dictionary" && !m.Confirmed {
					continue
				}
				kept = append(kept, m)
			}
			res := map[string]any{
				"value": value, "shape": shape, "matches": kept, "count": len(kept),
				"window_s": int(to.Sub(from).Seconds()), "sample_spans": chstore.ScopedAttrsInnerLimit, "sample_order": sc.SampleOrder(),
				"attr_index": chstore.AttrIndexAvailable(),
			}
			if len(probeTimeouts) > 0 {
				res["probe_timeouts"] = probeTimeouts
				res["probe_hint"] = "Bu anahtarlarda kesin sayım zaman aşımına uğradı (3 s); örneklem kanıtı geçerli, pencereyi daralt."
			}
			if len(kept) == 0 {
				res["hint"] = "Değer bu kapsamın örnekleminde ve probe edilen anahtarlarda yok — kapsamı/pencereyi doğrula; değeri farklı bir yazımla (kısaltma, alt-dize) dene; anahtar UYDURMA."
			}
			return res, nil
		},
	}
}
