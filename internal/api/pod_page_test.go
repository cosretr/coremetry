package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
	"github.com/cilcenk/coremetry/internal/thanos"
)

func podPageGet(t *testing.T, s *Server, path string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	s.registerPodPageRoutes(mux)
	// Yöntemsiz: gerçek kayıt api.go'da; bu yalnız testin kendi mux'ı (audit CHECK 7 test dosyalarını da sayar).
	mux.HandleFunc("/api/clusters/pods", s.getClusterPods)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestGetPodMemoryTrendCachedOnce(t *testing.T) {
	f := newTPMFake(t, func(_, q string) (int, string) {
		if !strings.Contains(q, `namespace="shop",pod="api-1"`) {
			t.Errorf("sorgu: %s", q)
		}
		return 200, strings.Replace(podChartsBody, "%s", "", 1)
	})
	s, _ := newTPMServer(t, f)
	for i := 0; i < 2; i++ {
		rec := podPageGet(t, s, "/api/clusters/pods/memory-trend?cluster="+url.QueryEscape(tpmCluster)+"&namespace=shop&pod=api-1")
		var got thanos.PodMemoryTrend
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != 200 || got.Kind != thanos.PodMemoryUnknown || got.Reason != "gone" {
			t.Fatalf("code=%d got=%+v err=%v", rec.Code, got, err)
		}
	}
	if ranges, instant := f.calls(); ranges != 1 || instant != 0 {
		t.Fatalf("tek aralık sorgusu: range=%d instant=%d", ranges, instant)
	}
}

func TestPodMemoryTrendKey(t *testing.T) {
	l := chstore.DefaultMLMemLeak().TrendLimits()
	base := podMemoryTrendKey("d1", "shop", "api-1", l)
	other := l
	other.MinGrowthPct++
	for name, k := range map[string]string{
		"cluster": podMemoryTrendKey("d2", "shop", "api-1", l), "namespace": podMemoryTrendKey("d1", "shop2", "api-1", l),
		"pod": podMemoryTrendKey("d1", "shop", "api-2", l), "eşik": podMemoryTrendKey("d1", "shop", "api-1", other),
	} {
		if k == base {
			t.Errorf("%s anahtarı değiştirmeli", name)
		}
	}
}

func TestGetPodNetwork(t *testing.T) {
	f := newTPMFake(t, func(_, _ string) (int, string) {
		return 200, strings.Replace(podChartsBody, "%s", `{"metric":{"dir":"in"},"values":[[1790496000,"9"]]}`, 1)
	})
	s, _ := newTPMServer(t, f)
	rec := podPageGet(t, s, fmt.Sprintf("/api/clusters/pods/network?cluster=%s&namespace=shop&pod=api-1&from=%d&to=%d", url.QueryEscape(tpmCluster), tpmFromNs, tpmToNs))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"name":"in"`) {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body)
	}
}

// Envanter yokken karşılaştırma da yok; boş yanıt hata değildir ve Thanos'a gidilmez.
func TestGetPodSiblingsMemoryUnknownWorkload(t *testing.T) {
	f := newTPMFake(t, podChartsOK)
	s, _ := newTPMServer(t, f)
	rec := podPageGet(t, s, "/api/clusters/pods/siblings-memory?cluster="+url.QueryEscape(tpmCluster)+"&namespace=shop&pod=api-1")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"avg":[]`) {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body)
	}
	if ranges, _ := f.calls(); ranges != 0 {
		t.Fatalf("range = %d", ranges)
	}
}

type fakePodLister struct {
	named []entity.ResolvedPod
	all   []entity.ResolvedPod
	query entity.PodQuery
	err   error
}

func (f *fakePodLister) PodsNamed(context.Context, string, []string, time.Time) ([]entity.ResolvedPod, error) {
	return f.named, f.err
}
func (f *fakePodLister) Pods(_ context.Context, _ string, q entity.PodQuery, _ time.Time) ([]entity.ResolvedPod, error) {
	f.query = q
	return f.all, nil
}

func TestPodSiblings(t *testing.T) {
	const pod, wl = "api-5c8c4bbdf8-vd4b7", "wl:c1/shop/Deployment/api"
	withWL := func(ns, name, workload string) entity.ResolvedPod {
		p := resolved("c1", ns, name, "")
		p.Workload = workload
		return p
	}
	l := &fakePodLister{named: []entity.ResolvedPod{withWL("other", pod, "wl:c1/other/Deployment/api"), withWL("shop", pod, wl)},
		all: []entity.ResolvedPod{withWL("shop", pod, wl), withWL("shop", "api-5c8c4bbdf8-aaaaa", wl)}}
	name, names, err := podSiblings(context.Background(), l, "c1", "shop", pod, time.Time{})
	if err != nil || name != "api" || !reflect.DeepEqual(names, []string{"api-5c8c4bbdf8-aaaaa"}) {
		t.Fatalf("name=%q names=%v err=%v", name, names, err)
	}
	if l.query.Namespace != "shop" || l.query.Workload != wl {
		t.Fatalf("aynı namespace ve iş yükü sorulmalı: %+v", l.query)
	}
	if _, names, err := podSiblings(context.Background(), &fakePodLister{err: errors.New("down")}, "c1", "shop", pod, time.Time{}); err == nil || names != nil {
		t.Fatal("okunamayan envanter hata olmalı, boş liste değil")
	}
}

// /api/clusters/pods?pod= her sorguda tek pod'u ister; anahtar listeninkinden ayrı.
func TestGetClusterPodsExactPod(t *testing.T) {
	const pod = "api-5c8c4bbdf8-vd4b7"
	f := newTPMFake(t, func(_, q string) (int, string) {
		exact := strings.Contains(q, `pod=~"`+pod+`"`)
		res := ""
		if exact && strings.Contains(q, "container_") {
			res = `{"metric":{"namespace":"shop","pod":"` + pod + `"},"value":[1790496000,"1"]}`
		}
		return 200, `{"status":"success","data":{"resultType":"vector","result":[` + res + `]}}`
	})
	s, _ := newTPMServer(t, f)
	base := "/api/clusters/pods?cluster=" + url.QueryEscape(tpmCluster)
	if rec := podPageGet(t, s, base); rec.Code != 200 || strings.Contains(rec.Body.String(), pod) {
		t.Fatalf("liste: code=%d body=%s", rec.Code, rec.Body)
	}
	if rec := podPageGet(t, s, base+"&pod="+pod); rec.Code != 200 || !strings.Contains(rec.Body.String(), pod) {
		t.Fatalf("tek pod: code=%d body=%s", rec.Code, rec.Body)
	}
	if rec := podPageGet(t, s, base+"&pod="+strings.Repeat("a", 254)); rec.Code != http.StatusBadRequest {
		t.Fatalf("uzun ad: code=%d", rec.Code)
	}
}
