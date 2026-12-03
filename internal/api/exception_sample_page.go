package api

// exception_sample_page.go — v0.10.2529 (operatör: "İsterse tüm traceleri
// görebilmeli kullanıcı; sample traces yeterli olmuyor bazen yeni gelen
// tracelerle.").
//
//   GET /api/exception-groups/{fp}/samples-page?before=&beforeId=&limit=&traced=1
//
// Hata grubu detayındaki "tümü" çekmecesinin ucu: grubun oluşumları en
// yeniden geriye, keyset imleciyle (chstore/exception_sample_page.go). Neden
// `/samples`'a parametre DEĞİL: o uç kartın, Explain kanıt tazelemesinin ve
// CoSRE okuyucusunun sözleşmesi (zarf + 100 tavanı) ve serveCached'siz; bu uç
// her imleç için ayrı, kısa ömürlü önbellek girdisi basar.
//
// Rol kapısı YOK — salt-okunur drill-down, viewer görmeli (exception_pods.go
// duruşu). serveCached 15 s: ilk sayfa (imleçsiz) "yeni gelenler"in sayfasıdır,
// global ↻ onu yeniden ister; kısa TTL bayatlığı 15 sn'ye bağlar. Anahtar TÜM
// girdileri hash'ler (fp, before, beforeId, limit, traced — v0.5.187); limit
// anahtardan ÖNCE kelepçelenir. Tempo yoklaması kartla aynı (en çok 10 id).

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func init() {
	registerRoutesExtra("exception-sample-page", (*Server).registerExceptionSamplePageRoutes)
}

func (s *Server) registerExceptionSamplePageRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/exception-groups/{fp}/samples-page", s.getExceptionGroupSamplePage)
}

// excSamplePageTTL — ilk sayfanın bayatlık sınırı (eski sayfalar da aynı TTL).
const excSamplePageTTL = 15 * time.Second

// excSamplePageQuery — çözülmüş + kelepçelenmiş girdiler.
type excSamplePageQuery struct {
	FP     string
	Cursor chstore.ExceptionSampleCursor
	Limit  int
	Traced bool
}

// parseExcSamplePageQuery — SAF: sorgu dizgesi → girdi. before negatif /
// sayı değilse, Oracle grubunda beforeId UInt64 değilse hata (400).
// traced varsayılan AÇIK (operatör trace arıyor); yalnız traced=0 kapatır.
func parseExcSamplePageQuery(fp string, q map[string][]string) (excSamplePageQuery, error) {
	get := func(k string) string {
		if v := q[k]; len(v) > 0 {
			return strings.TrimSpace(v[0])
		}
		return ""
	}
	out := excSamplePageQuery{FP: strings.TrimSpace(fp), Traced: get("traced") != "0"}
	if out.FP == "" {
		return out, errors.New("fingerprint gerekli")
	}
	n, _ := strconv.Atoi(get("limit"))
	out.Limit = chstore.ClampExSamplePageLimit(n)
	if b := get("before"); b != "" {
		t, err := strconv.ParseInt(b, 10, 64)
		if err != nil || t < 0 {
			return out, errors.New("before unix ns olmalı")
		}
		out.Cursor.Time = t
	}
	if out.Cursor.Time > 0 {
		out.Cursor.ID = get("beforeId")
		if out.Cursor.ID != "" && chstore.IsOracleGroup(out.FP) {
			if _, err := strconv.ParseUint(out.Cursor.ID, 10, 64); err != nil {
				return out, errors.New("beforeId geçersiz")
			}
		}
	}
	return out, nil
}

// excSamplePageKey — SAF: hash-all-inputs anahtarı; alanlar 0 baytla ayrılır.
func excSamplePageKey(in excSamplePageQuery) string {
	h := fnv.New64a()
	for _, p := range []string{
		"fp=" + in.FP,
		"before=" + strconv.FormatInt(in.Cursor.Time, 10),
		"id=" + in.Cursor.ID,
		"limit=" + strconv.Itoa(in.Limit),
		"traced=" + strconv.FormatBool(in.Traced),
	} {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return fmt.Sprintf("exc-sample-page:v1:%x", h.Sum64())
}

func (s *Server) getExceptionGroupSamplePage(w http.ResponseWriter, r *http.Request) {
	in, err := parseExcSamplePageQuery(r.PathValue("fp"), r.URL.Query())
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.serveCached(w, r, excSamplePageKey(in), excSamplePageTTL, func(ctx context.Context) (any, error) {
		page, err := s.store.GetExceptionGroupSamplePage(ctx, in.FP, in.Cursor, in.Limit, in.Traced)
		if err != nil {
			if errors.Is(err, chstore.ErrBadCursor) {
				return nil, fmt.Errorf("%w: %v", errBadRequest, err)
			}
			return nil, err
		}
		if page.Samples == nil {
			page.Samples = []chstore.ExceptionSample{}
		}
		// Kartla aynı Tempo kararı (CH'de yok → Tempo'da ara; en çok 10 id).
		page.Samples = s.withTempoSampleTraces(ctx, chstore.ExceptionSamples{Samples: page.Samples}).Samples
		return page, nil
	})
}
