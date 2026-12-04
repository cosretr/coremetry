package api

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func bigJSON() []byte {
	return []byte(`{"spans":[` + strings.Repeat(`{"name":"ItemProcessor.process","serviceName":"batch-job"},`, 200) + `{}]}`)
}

func serveGz(t *testing.T, h http.HandlerFunc, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	gzipHandler(h).ServeHTTP(rec, req)
	return rec
}

func gzReq(method, path, ae string) *http.Request {
	r := httptest.NewRequest(method, path, nil)
	if ae != "" {
		r.Header.Set("Accept-Encoding", ae)
	}
	return r
}

func gunzip(t *testing.T, b []byte) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func jsonHandler(body []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(body)
	}
}

func TestGzipJSONRoundTrip(t *testing.T) {
	body := bigJSON()
	rec := serveGz(t, jsonHandler(body), gzReq("GET", "/api/traces/x", "gzip, deflate, br"))
	if rec.Header().Get("Content-Encoding") != "gzip" || rec.Header().Get("Vary") != "Accept-Encoding" || rec.Header().Get("Content-Length") != "" {
		t.Fatalf("başlıklar: %v", rec.Header())
	}
	if got := gunzip(t, rec.Body.Bytes()); !bytes.Equal(got, body) {
		t.Fatal("çözülünce bayt aynı olmalı")
	}
	if rec.Body.Len() >= len(body)/5 {
		t.Errorf("sıkışma zayıf: %d → %d", len(body), rec.Body.Len())
	}
	// Parça parça yazım da aynı sonucu verir (eşik tamponu).
	rec2 := serveGz(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusAccepted)
		for i := 0; i < len(body); i += 100 {
			end := min(i+100, len(body))
			w.Write(body[i:end])
		}
	}, gzReq("GET", "/x", "gzip"))
	if rec2.Code != http.StatusAccepted || !bytes.Equal(gunzip(t, rec2.Body.Bytes()), body) {
		t.Fatalf("parçalı: code=%d", rec2.Code)
	}
}

func TestGzipSkips(t *testing.T) {
	body := bigJSON()
	cases := []struct {
		name string
		h    http.HandlerFunc
		req  *http.Request
	}{
		{"Accept-Encoding yok", jsonHandler(body), gzReq("GET", "/x", "")},
		{"q=0", jsonHandler(body), gzReq("GET", "/x", "gzip;q=0, br")},
		{"küçük gövde", jsonHandler([]byte(`{"ok":true}`)), gzReq("GET", "/x", "gzip")},
		{"HEAD", jsonHandler(body), gzReq("HEAD", "/x", "gzip")},
		{"Range", jsonHandler(body), func() *http.Request { r := gzReq("GET", "/x", "gzip"); r.Header.Set("Range", "bytes=0-10"); return r }()},
		{"Upgrade", jsonHandler(body), func() *http.Request { r := gzReq("GET", "/x", "gzip"); r.Header.Set("Upgrade", "websocket"); return r }()},
		{"zaten kodlanmış", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Encoding", "br")
			w.Write(body)
		}, gzReq("GET", "/x", "gzip")},
		{"CSV dışa aktarım", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/csv; charset=utf-8")
			w.Write(body)
		}, gzReq("GET", "/x", "gzip")},
		{"ikili", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/x-protobuf")
			w.Write(body)
		}, gzReq("GET", "/x", "gzip")},
		{"304", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotModified)
		}, gzReq("GET", "/x", "gzip")},
		{"204", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }, gzReq("GET", "/x", "gzip")},
	}
	for _, c := range cases {
		rec := serveGz(t, c.h, c.req)
		if ce := rec.Header().Get("Content-Encoding"); ce == "gzip" {
			t.Errorf("%s: sıkıştırılmamalı", c.name)
		}
		if c.name == "küçük gövde" && rec.Body.String() != `{"ok":true}` {
			t.Errorf("küçük gövde aynen: %q", rec.Body.String())
		}
	}
}

// Çift sıkıştırma yok: iç içe iki katman tek gzip üretir.
func TestGzipNoDoubleCompression(t *testing.T) {
	body := bigJSON()
	rec := httptest.NewRecorder()
	gzipHandler(gzipHandler(jsonHandler(body))).ServeHTTP(rec, gzReq("GET", "/x", "gzip"))
	if !bytes.Equal(gunzip(t, rec.Body.Bytes()), body) {
		t.Fatal("tek çözme ile gövde geri gelmeli")
	}
}

// ServeContent (gömülü varlık yolu) Content-Length kurar: sıkışınca düşer.
func TestGzipServeContentAsset(t *testing.T) {
	js := bytes.Repeat([]byte("export const x = function(){ return 42; };\n"), 200)
	rec := serveGz(t, func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "index-abc.js", time.Time{}, bytes.NewReader(js))
	}, gzReq("GET", "/assets/index-abc.js", "gzip"))
	if rec.Header().Get("Content-Encoding") != "gzip" || rec.Header().Get("Content-Length") != "" {
		t.Fatalf("varlık sıkışmalı, Content-Length düşmeli: %v", rec.Header())
	}
	if !bytes.Equal(gunzip(t, rec.Body.Bytes()), js) {
		t.Fatal("varlık bayt aynı")
	}
}

// SSE: sıkışmaz ve Flush ilk olayı handler bitmeden istemciye ulaştırır.
func TestGzipSSEStreamsUncompressed(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(gzipHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		fl, ok := w.(http.Flusher)
		if !ok {
			t.Error("Flusher korunmalı")
			return
		}
		fl.Flush()
		io.WriteString(w, "data: "+strings.Repeat("x", 3000)+"\n\n")
		fl.Flush()
		<-release
	})))
	defer srv.Close()
	defer close(release)
	req, _ := http.NewRequest("GET", srv.URL, nil)
	req.Header.Set("Accept-Encoding", "gzip")
	tr := &http.Transport{DisableCompression: true}
	resp, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.Header.Get("Content-Encoding") != "" {
		t.Fatal("SSE sıkıştırılmamalı")
	}
	done := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(resp.Body).ReadString('\n')
		done <- line
	}()
	select {
	case line := <-done:
		if !strings.HasPrefix(line, "data: x") {
			t.Fatalf("ilk satır %q", line)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Flush olayı handler bitmeden ulaştırmadı")
	}
}

// Sıkıştırılan JSON akışında da Flush veriyi teller (gzip senkron bloğu).
func TestGzipFlushWhileCompressing(t *testing.T) {
	release := make(chan struct{})
	first := bigJSON()
	srv := httptest.NewServer(gzipHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(first)
		w.(http.Flusher).Flush()
		<-release
	})))
	defer srv.Close()
	defer close(release)
	req, _ := http.NewRequest("GET", srv.URL, nil)
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := (&http.Transport{DisableCompression: true}).RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.Header.Get("Content-Encoding") != "gzip" {
		t.Fatal("JSON sıkışmalı")
	}
	got := make(chan int, 1)
	go func() {
		zr, err := gzip.NewReader(resp.Body)
		if err != nil {
			got <- -1
			return
		}
		buf := make([]byte, len(first))
		n, _ := io.ReadFull(zr, buf)
		got <- n
	}()
	select {
	case n := <-got:
		if n != len(first) {
			t.Fatalf("okunan %d", n)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("sıkıştırılmış Flush teslim etmedi")
	}
}

func TestGzipKillSwitch(t *testing.T) {
	t.Setenv("COREMETRY_HTTP_GZIP", "off")
	rec := serveGz(t, jsonHandler(bigJSON()), gzReq("GET", "/x", "gzip"))
	if rec.Header().Get("Content-Encoding") != "" {
		t.Fatal("kapatma düğmesi")
	}
	for v, want := range map[string]bool{"": true, "on": true, "off": false, "0": false, "FALSE": false} {
		if gzipEnabled(v) != want {
			t.Errorf("gzipEnabled(%q)", v)
		}
	}
}

// Zincir: gzip otel'in İÇİNDE, cors / auth'un DIŞINDA (http_gzip.go başı).
func TestGzipChainPlacement(t *testing.T) {
	b, err := os.ReadFile("api.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "otelServerHandler(gzipHandler(s.cors.middleware(") {
		t.Fatal("gzip zincirde otel ile cors arasında olmalı")
	}
}

// Bütün SSE yayıncıları içerik türünü text/event-stream kurar → izin
// listesinde değil → sarmalanmaz (sohbet, CoSRE v2 UI akışı, /api/events,
// MCP, canlı log kuyruğu).
func TestGzipSSEEmittersExcluded(t *testing.T) {
	if gzipCompressibleType("text/event-stream") || gzipCompressibleType("text/event-stream; charset=utf-8") || gzipCompressibleType("text/csv") {
		t.Fatal("akış türleri izin listesinde olmamalı")
	}
	for _, f := range []string{"../sse/sse.go", "../ai/agent/blocks/emitter.go", "../cosre/uistream/emitter.go", "../mcp/mcp.go", "api_logs.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), `"text/event-stream"`) {
			t.Errorf("%s: SSE içerik türü kurulmuyor — gzip kararı değişebilir", f)
		}
	}
}
