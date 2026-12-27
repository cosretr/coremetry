package api

// profile_ingest.go — profil alımı; api.go'dan taşındı (TestApiGoDoesNotGrow).
//
//	POST /v1/profiles   pprof ya da collapsed gövde, bilgi başlıklarda
//	POST /ingest        Pyroscope biçimi, bilgi sorgu dizesinde
//
// Java agent /ingest'e multipart içinde gzip'li JFR yollar. JFR burada pprof'a
// çevrilir ve tip başına bir satır yazılır. Ham JFR hiçbir yolda SAKLANMAZ ve
// LOGLANMAZ: JVM argümanlarını düz metin taşır. Bu bir maskeleme değildir,
// profilin kendisi eksiksiz yazılır.
//
// Çevirme istek içinde, kuyruksuz: kuyruk 200 dedikten sonra kaybederdi.
// Agent 429 ve 5xx'i yeniden dener, öteki 4xx'i denemez; bu yüzden kalıcı
// hatalar 400 / 413 / 415, geçici olanlar 429 / 503.

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/jfrconv"
	"github.com/cilcenk/coremetry/internal/profileconv"
)

const (
	maxProfileBody = 64 << 20 // pprof / collapsed
	maxJFRBody     = 4 << 20  // multipart gövde, sıkıştırılmış
	maxJFRBytes    = 16 << 20 // açılmış JFR
	maxJFRParts    = 8
	maxJFRLabels   = 32
	jfrWorkers     = 4
	jfrWait        = 2 * time.Second
)

func init() { registerRoutesExtra("profile-ingest", (*Server).registerProfileIngestRoutes) }

func (s *Server) registerProfileIngestRoutes(mux *http.ServeMux) {
	h := newProfileIngest(
		func(ctx context.Context, p *chstore.Profile) error { return s.store.InsertProfile(ctx, p) },
		func(ctx context.Context, ps []*chstore.Profile) error { return s.store.InsertProfiles(ctx, ps) })
	mux.HandleFunc("POST /v1/profiles", h.v1)
	mux.Handle("POST /ingest", otlpRouteGuard(s.roleIngestOff, http.HandlerFunc(h.pyroscope)))
}

type profileIngest struct {
	insertOne  func(context.Context, *chstore.Profile) error   // pprof / collapsed
	insertMany func(context.Context, []*chstore.Profile) error // bir JFR'ın tipleri
	slots      chan struct{}
	wait       time.Duration
}

func newProfileIngest(one func(context.Context, *chstore.Profile) error, many func(context.Context, []*chstore.Profile) error) *profileIngest {
	return &profileIngest{insertOne: one, insertMany: many, slots: make(chan struct{}, jfrWorkers), wait: jfrWait}
}

// isRawJFR — çıplak ya da gzip'li JFR kaydı.
func isRawJFR(b []byte) bool {
	if z, err := gzip.NewReader(bytes.NewReader(b)); err == nil {
		head := make([]byte, 4)
		n, _ := io.ReadFull(z, head)
		b = head[:n]
	}
	return bytes.HasPrefix(b, []byte("FLR\x00"))
}

// multipartBoundary — gövde multipart mı; öyleyse sınır dizesi (boş olabilir).
func multipartBoundary(r *http.Request) (string, bool) {
	ct := r.Header.Get("Content-Type")
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(ct)), "multipart/") {
		return "", false
	}
	_, params, _ := mime.ParseMediaType(ct)
	return params["boundary"], true
}

const rawJFRRefused = "raw JFR is only accepted as the gzipped \"jfr\" part of a multipart POST /ingest"

// v1 — pprof ya da collapsed gövde olduğu gibi yazılır.
func (h *profileIngest) v1(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxProfileBody))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if _, multi := multipartBoundary(r); multi || isRawJFR(body) {
		http.Error(w, rawJFRRefused, http.StatusUnsupportedMediaType)
		return
	}
	p := &chstore.Profile{ServiceName: r.Header.Get("X-Coremetry-Service"), HostName: r.Header.Get("X-Coremetry-Host"),
		ProfileType: r.Header.Get("X-Coremetry-Profile-Type")}
	if p.ServiceName == "" {
		p.ServiceName = "unknown"
	}
	if p.ProfileType == "" {
		p.ProfileType = "cpu"
	}
	p.DurationNs, _ = strconv.ParseInt(r.Header.Get("X-Coremetry-Duration-Ns"), 10, 64)
	startNs, _ := strconv.ParseInt(r.Header.Get("X-Coremetry-Start-Time-Ns"), 10, 64)
	if startNs == 0 {
		startNs = time.Now().UnixNano()
	}
	p.StartTime = time.Unix(0, startNs).UTC()
	if h.insertRaw(w, r, p, body) {
		writeJSON(w, map[string]string{"profileId": p.ProfileID})
	}
}

func (h *profileIngest) insertRaw(w http.ResponseWriter, r *http.Request, p *chstore.Profile, body []byte) bool {
	cnt, _ := profileconv.SampleCount(body)
	p.ProfileID, p.PprofData, p.SampleCount = newID(16), body, uint32(cnt)
	if err := h.insertOne(r.Context(), p); err != nil {
		writeErr(w, err)
		return false
	}
	return true
}

type pyroscopeTag struct{ key, value string }

// splitPyroscopeName — "app{k=v,…}" → "app" ve etiketler, sırası korunur.
func splitPyroscopeName(name string) (string, []pyroscopeTag) {
	app, rest, ok := strings.Cut(name, "{")
	if !ok {
		return app, nil
	}
	var tags []pyroscopeTag
	for _, kv := range strings.Split(strings.TrimSuffix(rest, "}"), ",") {
		k, v, ok := strings.Cut(kv, "=")
		if k = strings.TrimSpace(k); ok && k != "" {
			tags = append(tags, pyroscopeTag{k, strings.Trim(strings.TrimSpace(v), `"`)})
		}
	}
	return app, tags
}

func (h *profileIngest) pyroscope(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	app, tags := splitPyroscopeName(q.Get("name"))
	p := chstore.Profile{HostName: r.Header.Get("X-Coremetry-Host"), StartTime: time.Now().UTC()}
	fromSec, _ := strconv.ParseInt(q.Get("from"), 10, 64)
	untilSec, _ := strconv.ParseInt(q.Get("until"), 10, 64)
	if fromSec != 0 {
		p.StartTime = time.Unix(fromSec, 0).UTC()
	}
	if untilSec > fromSec && fromSec > 0 {
		p.DurationNs = (untilSec - fromSec) * 1e9
	}

	if boundary, multi := multipartBoundary(r); multi {
		p.ServiceName = app // tip JFR'dan gelir: ad noktadan bölünmez
		h.jfr(w, r, p, tags, boundary)
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, maxProfileBody))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if isRawJFR(body) {
		http.Error(w, rawJFRRefused, http.StatusUnsupportedMediaType)
		return
	}
	// Eski istemci: sondaki ".cpu" / ".lock" profil tipidir, yoksa cpu.
	p.ServiceName, p.ProfileType = app, "cpu"
	if dot := strings.LastIndexByte(app, '.'); dot > 0 {
		p.ServiceName, p.ProfileType = app[:dot], app[dot+1:]
	}
	if p.ServiceName == "" {
		p.ServiceName = "unknown"
	}
	for _, t := range tags {
		if p.HostName == "" && (t.key == "host" || t.key == "pyroscope.app.host" || t.key == "instance") {
			p.HostName = t.value
		}
	}
	if h.insertRaw(w, r, &p, body) {
		w.WriteHeader(http.StatusOK) // agent boş 200 bekler
	}
}

// jfr — base'in üstüne tip başına bir satır yazar.
func (h *profileIngest) jfr(w http.ResponseWriter, r *http.Request, base chstore.Profile, tags []pyroscopeTag, boundary string) {
	rec, labels, status, msg := readJFR(r.Body, boundary)
	if status != 0 {
		http.Error(w, msg, status)
		return
	}
	rate, _ := strconv.ParseInt(r.URL.Query().Get("sampleRate"), 10, 64)
	if rate < 1 || rate > 1000 {
		rate = 100 // agent varsayılanı; 0 verilirse CPU değerleri sıfırlanır
	}
	outs, err := h.convert(r.Context(), jfrconv.Input{JFR: rec, Labels: labels, Start: base.StartTime, Duration: time.Duration(base.DurationNs), SampleRate: rate})
	if errors.Is(err, errConvertBusy) {
		w.Header().Set("Retry-After", "5")
		http.Error(w, err.Error(), http.StatusTooManyRequests)
		return
	}
	if errors.Is(err, jfrconv.ErrBadJFR) {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err != nil {
		log.Printf("[profile] jfr conversion could not start: %v", err)
		http.Error(w, "profile conversion unavailable", http.StatusServiceUnavailable)
		return
	}
	if base.ServiceName == "" {
		base.ServiceName = "unknown"
	}
	base.HostName, tags = podFromTags(base.HostName, tags)
	for _, t := range tags {
		base.LabelsKeys, base.LabelsValues = append(base.LabelsKeys, t.key), append(base.LabelsValues, t.value)
	}
	rows := make([]*chstore.Profile, 0, len(outs))
	for _, o := range outs {
		p := base
		p.ProfileID, p.ProfileType, p.PprofData, p.SampleCount = newID(16), o.Type, o.Pprof, o.Samples
		rows = append(rows, &p)
	}
	if len(rows) > 0 {
		if err := h.insertMany(r.Context(), rows); err != nil {
			log.Printf("[profile] insert: %v", err)
			http.Error(w, "profile store unavailable", http.StatusServiceUnavailable)
			return
		}
	}
	w.WriteHeader(http.StatusOK)
}

var errConvertBusy = errors.New("profile conversion is busy, retry later")

// convert — yuva yalnız çevirme boyunca tutulur, ClickHouse yazımında değil.
func (h *profileIngest) convert(ctx context.Context, in jfrconv.Input) ([]jfrconv.Output, error) {
	timer := time.NewTimer(h.wait)
	defer timer.Stop()
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
		return jfrconv.Convert(ctx, in)
	case <-timer.C:
		return nil, errConvertBusy
	case <-ctx.Done():
		return nil, errConvertBusy
	}
}

// podFromTags — pod adı: başlık, sonra pod, host, pyroscope.app.host, instance
// etiketi. Kullanılan etiket düşer, kalanı satırın etiketi olur.
func podFromTags(host string, tags []pyroscopeTag) (string, []pyroscopeTag) {
	for _, key := range []string{"pod", "host", "pyroscope.app.host", "instance"} {
		for i, t := range tags {
			if host == "" && t.key == key && t.value != "" {
				host = t.value
				tags = append(append([]pyroscopeTag(nil), tags[:i]...), tags[i+1:]...)
				break
			}
		}
	}
	return host, tags[:min(len(tags), maxJFRLabels)]
}

// readJFR — multipart içindeki gzip'li "jfr" parçasını (zorunlu) ve "labels"
// parçasını (isteğe bağlı) açar. gzip zorunlu: JFR'da sağlama yok, bozuk baytı
// yalnız gzip'in CRC'si yakalar.
func readJFR(body io.Reader, boundary string) (rec, labels []byte, status int, msg string) {
	fail := func(status int, msg string) ([]byte, []byte, int, string) { return nil, nil, status, msg }
	raw, err := io.ReadAll(io.LimitReader(body, maxJFRBody+1))
	if err != nil {
		return fail(http.StatusBadRequest, "request body could not be read")
	}
	if len(raw) > maxJFRBody {
		// Okunmadan cevap verilirse bağlantı kopar ve agent bunu ağ hatası sayıp yeniden dener.
		_, _ = io.Copy(io.Discard, io.LimitReader(body, maxProfileBody))
		return fail(http.StatusRequestEntityTooLarge, "profile body is too large")
	}
	if boundary == "" {
		return fail(http.StatusBadRequest, "multipart boundary is missing")
	}
	mr := multipart.NewReader(bytes.NewReader(raw), boundary)
	found := false
	for i := 0; i < maxJFRParts; i++ {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fail(http.StatusBadRequest, "multipart body is malformed")
		}
		name := part.FormName()
		if name != "jfr" && name != "labels" {
			continue
		}
		z, err := gzip.NewReader(part)
		if err != nil {
			return fail(http.StatusBadRequest, name+" part is not gzip")
		}
		data, err := io.ReadAll(io.LimitReader(z, maxJFRBytes+1))
		if len(data) > maxJFRBytes {
			return fail(http.StatusRequestEntityTooLarge, name+" part is too large")
		}
		if err != nil {
			return fail(http.StatusBadRequest, name+" part is corrupt")
		}
		if name == "jfr" {
			rec, found = data, true
		} else {
			labels = data
		}
	}
	if !found {
		return fail(http.StatusUnsupportedMediaType, "multipart body has no jfr part")
	}
	return rec, labels, 0, ""
}
