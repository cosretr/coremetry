package api

// business_codes.go — v0.10.2514 (operatör kararı 2026-11-30: "kanal ve
// fonksiyon kodu için kod → ad sözlüğü; ekran ve CoSRE çıplak kod yerine
// 'MOB · Mobil' desin").
//
// Sözlüğün kendisi internal/bizcodes'ta (system_settings `business_codes`
// blobu, bellek içi O(1) dizin, 20.000 kayıt / 3 MiB tavanı). Bu dosya
// yalnız HTTP yüzeyi; api.go BÜYÜMEZ (TestApiGoDoesNotGrow), kayıt init()'te.
//
//   GET    /api/business-codes/resolve?c=channel:MOB&c=function:FN1024   tüm roller
//   GET    /api/settings/business-codes?q=&kind=&offset=&limit=          tüm roller (viewer GÖRÜR, salt-okunur)
//   POST   /api/settings/business-codes                                  admin — tek kayıt ekle
//   PUT    /api/settings/business-codes                                  admin — tek kayıt düzenle (orig + yeni)
//   DELETE /api/settings/business-codes?kind=&code=                      admin — tek kayıt sil
//   POST   /api/settings/business-codes/import                           admin — toplu içe aktarma (dryRun = önizleme)
//
// Neden serveCached YOK: okuma bellek içi haritadan (çizim / istek başına
// sorgu yok); Redis turu cevaptan pahalı olurdu. resolve ucu ETag taşır
// (sözlük sürümü + istenen küme özeti) → tarayıcı 304 alır. Kod yolda
// (`/{code}`) taşınmaz: kodda `/` olabilir; tek kayıt kimliği gövdede /
// sorguda.
//
// Çok pod: yazım bu pod'da canlı takas + publishConfigReload("business-codes")
// (cache.go reloadConfigOnSignal) → öteki pod'lar <50 ms'de LoadPersisted;
// sinyal kaçarsa ayar yenileyici (main.go cfgRefresh, 30 s) yakalar.
//
// Audit: her yazım `business_codes.<eylem>`; ayrıntı yalnız sayılar ve tür
// (ad / not / yapıştırılan metin YAZILMAZ).

import (
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"net/http"
	"sort"
	"strings"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/bizcodes"
)

func init() { registerRoutesExtra("business_codes", (*Server).registerBusinessCodeRoutes) }

func (s *Server) registerBusinessCodeRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/business-codes/resolve", s.resolveBusinessCodes)
	mux.HandleFunc("GET /api/settings/business-codes", s.listBusinessCodes)
	mux.Handle("POST /api/settings/business-codes",
		auth.RequireRole(auth.RoleAdmin, http.HandlerFunc(s.createBusinessCode)))
	mux.Handle("PUT /api/settings/business-codes",
		auth.RequireRole(auth.RoleAdmin, http.HandlerFunc(s.updateBusinessCode)))
	mux.Handle("DELETE /api/settings/business-codes",
		auth.RequireRole(auth.RoleAdmin, http.HandlerFunc(s.deleteBusinessCode)))
	mux.Handle("POST /api/settings/business-codes/import",
		auth.RequireRole(auth.RoleAdmin, http.HandlerFunc(s.importBusinessCodes)))
}

// Testler takas eder (aiThinkingStoreOf emsali).
var (
	bizCodesSvc     = bizcodes.Default
	bizCodesStoreOf = func(s *Server) bizcodes.Store {
		if s == nil || s.store == nil {
			return nil // nil arayüz tuzağı: *chstore.Store(nil) döndürme
		}
		return s.store
	}
)

const (
	bizResolveMax     = 100 // tek istekte en çok çift
	bizListMaxLimit   = 200
	bizListDefLimit   = 50
	bizImportMaxBytes = 8 << 20 // ham gövde (metin + JSON kaçışları)
	bizPreviewMax     = 500     // önizlemede dönen satır (hatalılar önce)
	bizConfigSignal   = "business-codes"
)

// parseBizPair — SAF: "channel:MOB" → Key (kod ':' içerebilir; ilk ':' böler).
func parseBizPair(s string) (bizcodes.Key, bool) {
	kind, code, ok := strings.Cut(s, ":")
	if !ok {
		return bizcodes.Key{}, false
	}
	k, kok := bizcodes.ParseKind(kind)
	code = strings.TrimSpace(code)
	if !kok || code == "" || len(code) > 4*bizcodes.MaxCodeRunes {
		return bizcodes.Key{}, false
	}
	return bizcodes.Key{Kind: k, Code: code}, true
}

// bizResolveETag — SAF: sözlük sürümü + istenen kümenin sıralı özeti.
func bizResolveETag(updatedAt int64, keys []bizcodes.Key) string {
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = string(k.Kind) + "\x00" + k.Code
	}
	sort.Strings(parts)
	h := fnv.New64a()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{1})
	}
	return fmt.Sprintf(`"bc-%x-%x"`, updatedAt, h.Sum64())
}

func (s *Server) resolveBusinessCodes(w http.ResponseWriter, r *http.Request) {
	raw := r.URL.Query()["c"]
	if len(raw) > bizResolveMax {
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("en çok %d kod çözülür", bizResolveMax))
		return
	}
	keys := make([]bizcodes.Key, 0, len(raw))
	for _, v := range raw {
		k, ok := parseBizPair(v)
		if !ok {
			writeJSONError(w, http.StatusBadRequest, "c biçimi: channel:KOD ya da function:KOD")
			return
		}
		keys = append(keys, k)
	}
	_, _, updatedAt := bizCodesSvc.Stats()
	etag := bizResolveETag(updatedAt, keys)
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, no-cache")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	writeJSON(w, map[string]any{"items": bizCodesSvc.Names(keys)})
}

// bizListResponse — FE lib/types.ts BusinessCodeList.
type bizListResponse struct {
	Items     []bizcodes.Entry `json:"items"`
	Total     int              `json:"total"`
	Offset    int              `json:"offset"`
	Limit     int              `json:"limit"`
	Count     int              `json:"count"`
	Channels  int              `json:"channels"`
	Functions int              `json:"functions"`
	Cap       int              `json:"cap"`
	Bytes     int              `json:"bytes"`
	ByteCap   int              `json:"byteCap"`
	UpdatedAt int64            `json:"updatedAt,omitempty"`
}

func (s *Server) listBusinessCodes(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var kind bizcodes.Kind
	if v := strings.TrimSpace(q.Get("kind")); v != "" {
		k, ok := bizcodes.ParseKind(v)
		if !ok {
			writeJSONError(w, http.StatusBadRequest, "kind: channel ya da function")
			return
		}
		kind = k
	}
	offset := parseInt(q.Get("offset"), 0)
	if offset < 0 {
		offset = 0
	}
	limit := parseInt(q.Get("limit"), bizListDefLimit)
	if limit <= 0 || limit > bizListMaxLimit {
		limit = bizListDefLimit
	}
	items, total := bizCodesSvc.List(q.Get("q"), kind, offset, limit)
	count, bytes, updatedAt := bizCodesSvc.Stats()
	writeJSON(w, bizListResponse{
		Items: items, Total: total, Offset: offset, Limit: limit,
		Count: count, Channels: bizCodesSvc.Count(bizcodes.Channel), Functions: bizCodesSvc.Count(bizcodes.Function),
		Cap: bizcodes.MaxEntries, Bytes: bytes, ByteCap: bizcodes.MaxBlobBytes, UpdatedAt: updatedAt,
	})
}

// bizWriteErr — sözlük hata sınıfı → HTTP durumu.
func bizWriteErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, bizcodes.ErrInvalid), errors.Is(err, bizcodes.ErrCap):
		writeJSONError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, bizcodes.ErrExists):
		writeJSONError(w, http.StatusConflict, err.Error())
	case errors.Is(err, bizcodes.ErrNotFound):
		writeJSONError(w, http.StatusNotFound, err.Error())
	default:
		writeErr(w, err)
	}
}

func (s *Server) bizStore(w http.ResponseWriter) bizcodes.Store {
	st := bizCodesStoreOf(s)
	if st == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "ayar deposu yok")
	}
	return st
}

func bizTarget(e bizcodes.Entry) string { return string(e.Kind) + ":" + e.Code }

func (s *Server) bizAfterWrite(r *http.Request, action, target, details string) {
	count, _, _ := bizCodesSvc.Stats()
	s.audit(r, "business_codes."+action, "business_codes", target, strings.TrimSpace(details+fmt.Sprintf(" total=%d", count)))
	if s.cache != nil {
		s.publishConfigReload(r.Context(), bizConfigSignal)
	}
}

func (s *Server) createBusinessCode(w http.ResponseWriter, r *http.Request) {
	var in bizcodes.Entry
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		writeJSONError(w, http.StatusBadRequest, "geçersiz JSON: "+err.Error())
		return
	}
	st := s.bizStore(w)
	if st == nil {
		return
	}
	e, err := bizCodesSvc.Add(r.Context(), st, in)
	if err != nil {
		bizWriteErr(w, err)
		return
	}
	s.bizAfterWrite(r, "create", bizTarget(e), "kind="+string(e.Kind))
	writeJSON(w, e)
}

func (s *Server) updateBusinessCode(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Orig bizcodes.Key `json:"orig"`
		bizcodes.Entry
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		writeJSONError(w, http.StatusBadRequest, "geçersiz JSON: "+err.Error())
		return
	}
	st := s.bizStore(w)
	if st == nil {
		return
	}
	e, err := bizCodesSvc.Update(r.Context(), st, in.Orig, in.Entry)
	if err != nil {
		bizWriteErr(w, err)
		return
	}
	s.bizAfterWrite(r, "update", bizTarget(e), "kind="+string(e.Kind))
	writeJSON(w, e)
}

func (s *Server) deleteBusinessCode(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	k := bizcodes.Key{Kind: bizcodes.Kind(q.Get("kind")), Code: q.Get("code")}
	st := s.bizStore(w)
	if st == nil {
		return
	}
	if err := bizCodesSvc.Delete(r.Context(), st, k); err != nil {
		bizWriteErr(w, err)
		return
	}
	kind, _ := bizcodes.ParseKind(string(k.Kind))
	s.bizAfterWrite(r, "delete", string(kind)+":"+strings.TrimSpace(k.Code), "kind="+string(kind))
	writeJSON(w, map[string]any{"ok": true})
}

// bizImportInput — toplu içe aktarma isteği.
type bizImportInput struct {
	Text string `json:"text"`
	// Mode — "merge" (varsayılan) ya da "replace" (listede olmayan her kayıt silinir).
	Mode string `json:"mode"`
	// ConfirmReplace — replace için ZORUNLU açık bayrak (UI onay diyaloğu sonrası).
	ConfirmReplace bool `json:"confirmReplace"`
	// SkipInvalid — hatalı satırlar atlanır, geçerliler uygulanır.
	SkipInvalid bool `json:"skipInvalid"`
	// DryRun — yalnız önizleme: ayrıştırma + sayılar, yazım yok.
	DryRun bool `json:"dryRun"`
}

// bizImportResponse — FE lib/types.ts BusinessCodeImportResult.
type bizImportResponse struct {
	Applied   bool                  `json:"applied"`
	Mode      string                `json:"mode"`
	Lines     int                   `json:"lines"`
	Valid     int                   `json:"valid"`
	Invalid   int                   `json:"invalid"`
	Counts    bizcodes.ImportCounts `json:"counts"`
	Preview   []bizcodes.ParsedLine `json:"preview"`
	Truncated bool                  `json:"truncated,omitempty"`
	Error     string                `json:"error,omitempty"`
}

// bizPreview — SAF: hatalı satırlar önce, sonra geçerliler; en çok max satır.
func bizPreview(lines []bizcodes.ParsedLine, max int) ([]bizcodes.ParsedLine, bool) {
	out := make([]bizcodes.ParsedLine, 0, min(len(lines), max))
	for _, l := range lines {
		if l.Error != "" && len(out) < max {
			out = append(out, l)
		}
	}
	for _, l := range lines {
		if l.Error == "" && len(out) < max {
			out = append(out, l)
		}
	}
	return out, len(lines) > max
}

func (s *Server) importBusinessCodes(w http.ResponseWriter, r *http.Request) {
	var in bizImportInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, bizImportMaxBytes)).Decode(&in); err != nil {
		writeJSONError(w, http.StatusBadRequest, "geçersiz JSON ya da gövde çok büyük: "+err.Error())
		return
	}
	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if mode == "" {
		mode = "merge"
	}
	if mode != "merge" && mode != "replace" {
		writeJSONError(w, http.StatusBadRequest, "mode: merge ya da replace")
		return
	}
	if n := bizcodes.CountLines(in.Text); n == 0 {
		writeJSONError(w, http.StatusBadRequest, "içe aktarılacak satır yok")
		return
	} else if n > bizcodes.MaxEntries+1 { // +1: başlık satırı
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("en çok %d satır (gelen %d)", bizcodes.MaxEntries, n))
		return
	}
	replace := mode == "replace"
	lines := bizcodes.ParseImport(in.Text)
	invalid := bizcodes.Invalid(lines)
	preview, truncated := bizPreview(lines, bizPreviewMax)
	resp := bizImportResponse{Mode: mode, Lines: len(lines), Valid: len(lines) - invalid, Invalid: invalid,
		Counts: bizCodesSvc.Plan(lines, replace), Preview: preview, Truncated: truncated}
	if in.DryRun {
		writeJSON(w, resp)
		return
	}
	switch {
	case invalid > 0 && !in.SkipInvalid:
		resp.Error = fmt.Sprintf("%d satır hatalı; hiçbir satır uygulanmadı (hatalıları atlamak için skipInvalid)", invalid)
		writeJSONStatus(w, http.StatusBadRequest, resp)
		return
	case replace && !in.ConfirmReplace:
		resp.Error = fmt.Sprintf("replace mevcut %d kaydı silebilir; confirmReplace gerekli", resp.Counts.Removed)
		writeJSONStatus(w, http.StatusBadRequest, resp)
		return
	case resp.Valid == 0:
		resp.Error = "geçerli satır yok"
		writeJSONStatus(w, http.StatusBadRequest, resp)
		return
	}
	st := s.bizStore(w)
	if st == nil {
		return
	}
	c, err := bizCodesSvc.Import(r.Context(), st, lines, replace)
	if err != nil {
		if errors.Is(err, bizcodes.ErrCap) {
			resp.Error = err.Error()
			writeJSONStatus(w, http.StatusBadRequest, resp)
			return
		}
		bizWriteErr(w, err)
		return
	}
	resp.Applied, resp.Counts = true, c
	s.bizAfterWrite(r, "import", "", fmt.Sprintf("mode=%s lines=%d added=%d updated=%d unchanged=%d removed=%d skipped=%d",
		mode, len(lines), c.Added, c.Updated, c.Unchanged, c.Removed, invalid))
	writeJSON(w, resp)
}
