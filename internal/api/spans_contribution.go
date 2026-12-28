package api

// spans_contribution.go — explore-ab S7 (docs/frontend/explore-ab-plan.md).
//
//	GET /api/spans/contribution?from=&to=
//	    &filters=&dsl=&filterGroup=&aFilters=&bFilters=&clusterRule=1   (/api/spans/compare ile aynı)
//	    &measure=duration|slow    fark kipinde ölçü; varsayılan duration
//	    &before=1                 taraflar zaman: seçilen aralık ile hemen öncesi;
//	                              ölçü duration|count|errors
//
// "Fark nereden geliyor?" paneli: bFilters varsa farka katkı, yoksa yavaş
// isteklerin yoğunlaştığı değerler. Yanıt chstore.SpansContributionResult.
//
// Neden ayrı uç: tablo kullanıcının boyutlarını, panel beş sabit boyutu okur ve
// yalnız düğmeyle açılır; tek uçta birleşse her tablo açılışı bir tarama daha
// öderdi. Rol kapısı YOK: salt okunur (compare duruşu). Yarım liste dönmez.

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const spansContributionPath = "/api/spans/contribution"

func init() { registerRoutesExtra("spans-contribution", (*Server).registerSpansContributionRoutes) }

func (s *Server) registerSpansContributionRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+spansContributionPath, s.spansContribution)
}

var (
	errContributionMeasure = spansCompareErrBody{"measure", "The measure must be duration or slow (with before=1: duration, count or errors).",
		"Ölçü duration ya da slow olmalı (before=1 ile: duration, count ya da errors)."}
	errContributionBefore = spansCompareErrBody{"sides", "The time before cannot be combined with sides A and B.",
		"Hemen öncesiyle karşılaştırma, A ve B taraflarıyla birlikte kullanılamaz."}
	errContributionMemory = spansCompareErrBody{"memory",
		"Memory limit exceeded: this calculation needs more memory than one query may use. Nothing is shown because a partial result would be misleading. Shorten the time range or add a filter.",
		"Bellek sınırı aşıldı: bu hesap, tek sorguya ayrılan bellekten fazlasını istiyor. Eksik sonuç yanıltacağı için hiçbir şey gösterilmiyor. Zaman aralığını kısaltın ya da süzgeç ekleyin."}
	errContributionTimeout = spansCompareErrBody{"timeout",
		"Timeout exceeded: this calculation did not finish in time. Nothing is shown because a partial result would be misleading. Shorten the time range or add a filter.",
		"Süre sınırı aşıldı: bu hesap zamanında bitmedi. Eksik sonuç yanıltacağı için hiçbir şey gösterilmiyor. Zaman aralığını kısaltın ya da süzgeç ekleyin."}
)

// parseSpansContribution — SAF. groupBy yok sayılır: boyutlar sabittir. B yoksa
// ölçü hep slow'dur; aynı cevap iki anahtara bölünmez.
func parseSpansContribution(r *http.Request) (chstore.SpansContributionQuery, *spansCompareErrBody) {
	out := chstore.SpansContributionQuery{Measure: r.URL.Query().Get("measure")}
	q := r.URL.Query()
	q.Del("groupBy")
	u := *r.URL
	u.RawQuery = q.Encode()
	base, bad := parseSpansCompare(&http.Request{URL: &u})
	if bad != nil {
		return out, bad
	}
	out.SpansCompareQuery = base
	if out.Before = q.Get("before") == "1"; out.Before {
		switch {
		case len(out.A)+len(out.B) > 0:
			return out, &errContributionBefore
		case out.Measure == "":
			out.Measure = chstore.ContributionDuration
		case out.Measure != chstore.ContributionDuration && out.Measure != chstore.ContributionCount && out.Measure != chstore.ContributionErrors:
			return out, &errContributionMeasure
		}
		return out, nil
	}
	switch {
	case out.Measure != "" && out.Measure != chstore.ContributionDuration && out.Measure != chstore.ContributionSlow:
		return out, &errContributionMeasure
	case len(out.B) == 0:
		out.Measure = chstore.ContributionSlow
	case out.Measure == "":
		out.Measure = chstore.ContributionDuration
	}
	return out, nil
}

// spansContributionKey — SAF: compare anahtarının bütün girdileri + ölçü, boyut
// listesi ve bilinen cluster adları. Adlar burada HEP girer: cluster boyutu
// istekte cluster geçmese de okunur (serveCached'in kendi payı yalnız metne bakar).
func spansContributionKey(q chstore.SpansContributionQuery, weight chstore.SpansCompareWeight, dims []string, clusters string, now time.Time) string {
	return fmt.Sprintf("spans-contribution:v1:m=%s:d=%s:cr=%s:%s",
		q.Measure, strings.Join(dims, ","), clusters, spansCompareKey(q.SpansCompareQuery, weight, now))
}

func (s *Server) spansContribution(w http.ResponseWriter, r *http.Request) {
	q, bad := parseSpansContribution(r)
	if bad != nil {
		writeSpansCompareBody(w, http.StatusBadRequest, *bad)
		return
	}
	s.clusterRuleLoader().ensure(r.Context())
	key := spansContributionKey(q, s.store.SpansCompareWeightInfo(q.ReadFrom()), s.store.ContributionDims(), chstore.KnownClustersDigest(), time.Now())
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		return s.store.QuerySpansContribution(ctx, q)
	})
}
