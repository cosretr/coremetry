package api

// services_tech.go — v0.10.2618 (operatör 2026-12-07: "Service alanında .NET,
// Java, Python gibi teknolojisine göre filtrelensin"). /api/services ve
// /api/services-metric-rank ?tech=java,dotnet → servis adı izin listesi.
//
// Dil, servisin span resource'undaki telemetry.sdk.language (runtime rozetiyle
// aynı kaynak: serviceRuntimesMerged). Süzgeç diğer süzgeçler gibi SUNUCUDA:
// sayfalama eşleşen servislerde yürür, sayfa sonradan gizlenmez. Önce son
// birleşik anlık görüntü (Services sayfası rozet için zaten okutur), yoksa
// taze tarama.

import (
	"context"
	"net/url"
	"sort"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	servicesTechMax    = 8  // en çok seçili teknoloji
	servicesTechLenMax = 24 // tek değerin üst sınırı
)

// servicesTech — SAF: ?tech= virgüllü listesi; küçük harf, tekil, sıralı.
func servicesTech(q url.Values) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range strings.Split(q.Get("tech"), ",") {
		v = strings.ToLower(strings.TrimSpace(v))
		if v == "" || len(v) > servicesTechLenMax || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
		if len(out) == servicesTechMax {
			break
		}
	}
	sort.Strings(out)
	return out
}

// servicesTechKey — SAF: önbellek anahtarının ek parçası ("" = süzgeç yok).
func servicesTechKey(q url.Values) string {
	t := servicesTech(q)
	if len(t) == 0 {
		return ""
	}
	return ":tech=" + strings.Join(t, ",")
}

// techAllowlist — SAF: dili tech kümesinde olan servisler; hasBase ise base ile
// kesişim. Sıralı.
func techAllowlist(rts map[string]chstore.ServiceRuntime, tech, base []string, hasBase bool) []string {
	want := map[string]bool{}
	for _, t := range tech {
		want[t] = true
	}
	match := func(name string) bool {
		rt, ok := rts[name]
		return ok && want[strings.ToLower(strings.TrimSpace(rt.Language))]
	}
	out := []string{}
	if hasBase {
		for _, n := range base {
			if match(n) {
				out = append(out, n)
			}
		}
	} else {
		for n := range rts {
			if match(n) {
				out = append(out, n)
			}
		}
	}
	sort.Strings(out)
	return out
}

func (s *Server) servicesTechAllowlist(ctx context.Context, tech, base []string, hasBase bool) ([]string, bool, error) {
	rts := s.svcRuntimes.snapshot()
	if rts == nil {
		var err error
		if rts, err = s.serviceRuntimesMerged(ctx); err != nil {
			return nil, true, err
		}
	}
	return techAllowlist(rts, tech, base, hasBase), true, nil
}
