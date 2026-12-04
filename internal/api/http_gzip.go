package api

// http_gzip.go — v0.10.2546 (operator-reported, prod 2026-12-04): kısmi
// trace yanıtı ~67 MB tele SIKIŞTIRILMADAN çıkıyordu ("68,6 MB transferred /
// 70,3 MB resources"); depoda API için gzip ara katmanı yoktu.
//
// Stdlib compress/gzip, BestSpeed (hız öncelikli; JSON'da oran yine ~%90+),
// yazıcılar sync.Pool'da. Karar YANIT başlıkları yazılırken verilir:
//
//   - istek: `Accept-Encoding` gzip kabul etmiyorsa, HEAD, `Upgrade`
//     (WebSocket) ya da `Range` taşıyorsa → sarmalama YOK (Range: gömülü
//     varlıkların ServeFileFS kısmi yanıtı bozulmasın);
//   - yanıt: durum 1xx / 204 / 206 / 304, zaten `Content-Encoding`'li,
//     içerik türü listede değil (text/event-stream, text/csv, ikili …) ya da
//     gövde gzipMinBytes'tan küçük → olduğu gibi geçer.
//
// AKIŞLAR: SSE (`/api/events`, sohbet, CoSRE v2 UI akışı, MCP, canlı log)
// `text/event-stream` başlığını ilk yazımdan ÖNCE kurar — karar o anda
// "geç" olur ve Flush doğrudan alttaki yazıcıya gider (tamponlama yok).
// CSV dışa aktarımları (ai_exchanges.go satır satır Flush'lar) bilinçli
// dışarıda: değer küçük, akış davranışı riskli.
//
// Önbellek (serveCached / L1 / Redis) SIKIŞTIRILMAMIŞ gövdeyi tutar;
// sıkıştırma yalnız tel üstünde. `Vary: Accept-Encoding` sıkıştırılabilir
// her yanıta eklenir (vekil önbellekleri iki biçimi karıştırmasın).
//
// Zincir: otelServerHandler(gzip(cors(auth(presence(reqTag(mux)))))) —
// otel / http_server_metrics TELDEKİ (sıkışmış) baytları sayar; 401 /
// CORS hata gövdeleri ve gömülü önyüz varlıkları (JS / CSS / HTML) da
// kapsanır. Kapatma: COREMETRY_HTTP_GZIP=off (ya da 0 / false).

import (
	"bufio"
	"compress/gzip"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
)

// gzipMinBytes — bunun altındaki gövde sıkıştırılmaz (bir TCP segmentine
// sığar; başlık + CPU bedeli kazançtan büyük).
const gzipMinBytes = 1400

var gzipPool = sync.Pool{New: func() any {
	zw, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
	return zw
}}

// gzipEnabled — SAF: ortam değeri; boş = açık.
func gzipEnabled(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "off", "0", "false", "no", "disabled":
		return false
	}
	return true
}

// acceptsGzip — SAF: Accept-Encoding gzip'i (q>0) kabul ediyor mu.
func acceptsGzip(h string) bool {
	for _, part := range strings.Split(h, ",") {
		fields := strings.Split(part, ";")
		name := strings.ToLower(strings.TrimSpace(fields[0]))
		if name != "gzip" && name != "*" {
			continue
		}
		q := 1.0
		for _, f := range fields[1:] {
			f = strings.TrimSpace(f)
			if strings.HasPrefix(f, "q=") {
				if v, err := strconv.ParseFloat(strings.TrimPrefix(f, "q="), 64); err == nil {
					q = v
				}
			}
		}
		if q > 0 {
			return true
		}
	}
	return false
}

// gzipCompressibleType — SAF: sıkıştırılacak içerik türleri (izin listesi).
// text/event-stream ve text/csv BİLİNÇLİ yok (akışlar).
func gzipCompressibleType(ct string) bool {
	ct = strings.ToLower(strings.TrimSpace(ct))
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = strings.TrimSpace(ct[:i])
	}
	switch ct {
	case "application/json", "application/problem+json", "application/javascript", "text/javascript",
		"text/css", "text/html", "text/plain", "image/svg+xml", "application/xml", "text/xml",
		"application/manifest+json":
		return true
	}
	return false
}

// gzipHandler — ara katman. Ortam değişkeni kapalıysa next aynen döner.
func gzipHandler(next http.Handler) http.Handler {
	if !gzipEnabled(os.Getenv("COREMETRY_HTTP_GZIP")) {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead || r.Header.Get("Upgrade") != "" || r.Header.Get("Range") != "" ||
			!acceptsGzip(r.Header.Get("Accept-Encoding")) {
			next.ServeHTTP(w, r)
			return
		}
		gw := &gzipResponseWriter{ResponseWriter: w}
		defer gw.finish()
		next.ServeHTTP(gw, r)
	})
}

type gzipState int

const (
	gzUndecided gzipState = iota // başlık yazılmadı ya da uygun, tampon dolmadı
	gzPass                       // olduğu gibi geçer
	gzOn                         // sıkıştırıyor
)

type gzipResponseWriter struct {
	http.ResponseWriter
	state       gzipState
	code        int  // bekletilen durum kodu (0 = yazılmadı)
	headerReady bool // WriteHeader çağrıldı ve uygun bulundu (bekliyor)
	buf         []byte
	zw          *gzip.Writer
}

// decideHeader — başlık anında karar: uygun değilse geç.
func (g *gzipResponseWriter) decideHeader(code int) {
	h := g.Header()
	if code < 200 || code == http.StatusNoContent || code == http.StatusPartialContent ||
		code == http.StatusNotModified || h.Get("Content-Encoding") != "" ||
		!gzipCompressibleType(h.Get("Content-Type")) {
		g.state = gzPass
		g.ResponseWriter.WriteHeader(code)
		return
	}
	// Sıkıştırılabilir tür: vekiller iki biçimi karıştırmasın.
	h.Add("Vary", "Accept-Encoding")
	if cl := h.Get("Content-Length"); cl != "" {
		if n, err := strconv.Atoi(cl); err == nil && n < gzipMinBytes {
			g.state = gzPass
			g.ResponseWriter.WriteHeader(code)
			return
		}
	}
	g.code, g.headerReady = code, true
}

func (g *gzipResponseWriter) WriteHeader(code int) {
	if g.state != gzUndecided || g.headerReady {
		return // çift WriteHeader: stdlib davranışı gibi yok sayılır
	}
	if code >= 100 && code < 200 && code != http.StatusSwitchingProtocols {
		g.ResponseWriter.WriteHeader(code) // 103 Early Hints vb. ara yanıt
		return
	}
	g.decideHeader(code)
}

func (g *gzipResponseWriter) Write(b []byte) (int, error) {
	if g.state == gzUndecided && !g.headerReady {
		if g.Header().Get("Content-Type") == "" {
			// stdlib içerik türünü koklayacaktı; kokladığını biz de koklarız.
			g.Header().Set("Content-Type", http.DetectContentType(b))
		}
		g.decideHeader(http.StatusOK)
	}
	switch g.state {
	case gzPass:
		return g.ResponseWriter.Write(b)
	case gzOn:
		return g.zw.Write(b)
	}
	g.buf = append(g.buf, b...)
	if len(g.buf) >= gzipMinBytes {
		if err := g.startGzip(); err != nil {
			return 0, err
		}
	}
	return len(b), nil
}

// startGzip — tampon eşiği geçti: başlıkları kur, tamponu sıkıştırarak yaz.
func (g *gzipResponseWriter) startGzip() error {
	h := g.Header()
	h.Del("Content-Length")
	h.Set("Content-Encoding", "gzip")
	if et := h.Get("ETag"); et != "" && !strings.HasPrefix(et, "W/") {
		h.Set("ETag", "W/"+et) // gövde baytı değişti: güçlü ETag zayıflar
	}
	g.ResponseWriter.WriteHeader(g.code)
	zw := gzipPool.Get().(*gzip.Writer)
	zw.Reset(g.ResponseWriter)
	g.zw, g.state = zw, gzOn
	buf := g.buf
	g.buf = nil
	_, err := zw.Write(buf)
	return err
}

// flushPlain — karar verilmemiş küçük gövde: olduğu gibi yaz.
func (g *gzipResponseWriter) flushPlain() {
	g.state = gzPass
	g.ResponseWriter.WriteHeader(g.code)
	if len(g.buf) > 0 {
		_, _ = g.ResponseWriter.Write(g.buf)
		g.buf = nil
	}
}

// Flush — akış: sıkıştırıyorsa gzip bloğunu bitirip alttakini Flush'lar;
// bekleyen küçük gövde sıkıştırılmadan gönderilir (akış kendini belli etti).
func (g *gzipResponseWriter) Flush() {
	switch {
	case g.state == gzOn:
		_ = g.zw.Flush()
	case g.state == gzUndecided && g.headerReady:
		g.flushPlain()
	case g.state == gzUndecided:
		g.state = gzPass // hiç yazılmamış: alttaki Flush başlığı 200 ile yazar
	}
	if f, ok := g.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// finish — istek sonu: bekleyen gövdeyi yaz ya da gzip'i kapat.
func (g *gzipResponseWriter) finish() {
	switch g.state {
	case gzOn:
		_ = g.zw.Close()
		g.zw.Reset(io.Discard)
		gzipPool.Put(g.zw)
		g.zw = nil
	case gzUndecided:
		if g.headerReady {
			g.flushPlain()
		}
	}
}

func (g *gzipResponseWriter) Unwrap() http.ResponseWriter { return g.ResponseWriter }

// Hijack — Upgrade istekleri zaten sarmalanmaz; yine de alttaki destekliyorsa geçir.
func (g *gzipResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if hj, ok := g.ResponseWriter.(http.Hijacker); ok {
		return hj.Hijack()
	}
	return nil, nil, errors.New("gzip: hijack desteklenmiyor")
}
