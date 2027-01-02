package copilot

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	aiprov "github.com/cilcenk/coremetry/internal/ai/provider"
)

// Operatör bildirimi (2027-01-02): trace açıklaması cümle ortasında kesiliyor,
// "CoSRE bu cevabı tamamlayamadı" çıkıyordu.
func TestStreamTextCutMidAnswerRetriesOnce(t *testing.T) {
	const part = `data: {"choices":[{"delta":{"content":"KARAR: istek sırasında "}}]}` + "\n\n"
	drop := func(w http.ResponseWriter) { // gövde bitmeden bağlantı kapanır
		w.(http.Flusher).Flush()
		c, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = c.Close()
		}
	}
	for name, tc := range map[string]struct {
		tail     string
		drop     bool
		retryOK  bool
		want     string
		wantErr  bool
		buffered int
	}{
		"bağlantı koptu":              {drop: true, retryOK: true, want: "tam cevap", buffered: 1},
		"bitiş işaretsiz son":         {retryOK: true, want: "tam cevap", buffered: 1},
		"akış içi hata olayı":         {tail: `data: {"error":{"message":"engine died"}}` + "\n\ndata: [DONE]\n\n", retryOK: true, want: "tam cevap", buffered: 1},
		"tekrar da düştü":             {drop: true, wantErr: true, buffered: 1},
		"düzgün biten":                {tail: `data: {"choices":[{"delta":{},"finish_reason":"stop"}]}` + "\n\n", want: "KARAR: istek sırasında", buffered: 0},
		"yalnız [DONE] ile biten":     {tail: "data: [DONE]\n\n", want: "KARAR: istek sırasında", buffered: 0},
		"token tavanında biten cevap": {tail: `data: {"choices":[{"delta":{},"finish_reason":"length"}]}` + "\n\n", want: "KARAR: istek sırasında", buffered: 0},
	} {
		t.Run(name, func(t *testing.T) {
			buffered := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				if requestWantsStream(t, b) {
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = io.WriteString(w, part+tc.tail)
					if tc.drop {
						drop(w)
					}
					return
				}
				buffered++
				if !tc.retryOK {
					w.WriteHeader(http.StatusBadGateway)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"tam cevap"},"finish_reason":"stop"}]}`)
			}))
			defer srv.Close()
			s := New("openai", "", "test-model")
			s.Configure("openai", "", "test-model", srv.URL, false, true)
			out, err := s.StreamText(context.Background(), "sys", "user", func(string) {})
			if (err != nil) != tc.wantErr || strings.TrimSpace(out) != tc.want || buffered != tc.buffered {
				t.Fatalf("out=%q err=%v buffered=%d; want %q err=%v buffered=%d", out, err, buffered, tc.want, tc.wantErr, tc.buffered)
			}
			if tc.wantErr && !strings.Contains(err.Error(), "stream read:") {
				t.Fatalf("ilk kopma hatası dönmeliydi: %v", err)
			}
		})
	}
}

// Bitiş işareti göndermeyen geçit: her çağrı ikiye katlanmaz, tekrar düşerse metin kaybolmaz.
// Tekrar kotaya takılırsa kesici kurulur.
func TestStreamTextNoEndMarkerAndRetryErrors(t *testing.T) {
	var body string
	var drop bool
	var status, stream, buffered int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if requestWantsStream(t, b) {
			stream++
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, body)
			if drop {
				w.(http.Flusher).Flush()
				if c, _, err := w.(http.Hijacker).Hijack(); err == nil {
					_ = c.Close()
				}
			}
			return
		}
		buffered++
		w.WriteHeader(status)
		_, _ = io.WriteString(w, "no")
	}))
	defer srv.Close()
	fresh := func() *Service {
		stream, buffered = 0, 0
		s := New("openai", "", "test-model")
		s.Configure("openai", "", "test-model", srv.URL, false, true)
		return s
	}
	body, status = `data: {"choices":[{"delta":{"content":"eksiksiz cevap."}}]}`+"\n\n", http.StatusBadGateway
	s := fresh()
	for i := 0; i < 6; i++ {
		if out, err := s.StreamText(context.Background(), "sys", "user", nil); err != nil || out != "eksiksiz cevap." {
			t.Fatalf("%d: out=%q err=%v", i, out, err)
		}
	}
	if stream != 6 || buffered != streamNoEndLimit-1 {
		t.Fatalf("stream=%d buffered=%d; tekrar %d kezle sınırlı olmalı", stream, buffered, streamNoEndLimit-1)
	}

	drop, status = true, http.StatusTooManyRequests
	s = fresh()
	if _, err := s.StreamText(context.Background(), "sys", "user", nil); err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("tekrarın kota hatası görünmeli: %v", err)
	}
	if !s.QuotaBackoffActive() {
		t.Fatal("kota kesicisi kurulmalı")
	}
}

func TestStreamCutRetryable(t *testing.T) {
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	for _, tc := range []struct {
		ctx  context.Context
		err  error
		want bool
	}{
		{context.Background(), nil, false},
		{context.Background(), io.ErrUnexpectedEOF, true},
		{context.Background(), aiprov.ErrStreamCut, true},
		{context.Background(), context.DeadlineExceeded, false},
		{context.Background(), errors.New("model returned empty content"), false},
		{gone, io.ErrUnexpectedEOF, false},
	} {
		if got := streamCutRetryable(tc.ctx, tc.err); got != tc.want {
			t.Errorf("%v: got %v", tc.err, got)
		}
	}
}

// Kopmanın biçimi sayılmaz: HTTP/2 geçidinin akış sıfırlaması (INTERNAL_ERROR)
// "unexpected EOF" demez ama cevap yine yarımdır. Süre sınırı ise tekrar edilmez.
func TestStreamTextHTTP2ResetRetriesOnce(t *testing.T) {
	stream, buffered := 0, 0
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if requestWantsStream(t, b) {
			stream++
			if r.ProtoMajor != 2 {
				t.Errorf("HTTP/2 bekleniyordu: %s", r.Proto)
			}
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"content":"KARAR: istek sırasında "}}]}`+"\n\n")
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}
		buffered++
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"tam cevap"},"finish_reason":"stop"}]}`)
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()
	resp, err := aiprov.StreamOpenAI(context.Background(), aiprov.Config{BaseURL: srv.URL, Model: "m", HTTPClient: srv.Client()},
		aiprov.Request{System: "sys", User: "user", MaxTokens: 16}, nil)
	if err == nil || !streamCutRetryable(context.Background(), err) {
		t.Fatalf("yarım cevap yeniden denenmeli: resp=%+v err=%v", resp, err)
	}
	if !strings.Contains(err.Error(), "stream read:") {
		t.Fatalf("asıl hata metni korunmalı: %v", err)
	}
	if stream != 1 || buffered != 0 {
		t.Fatalf("stream=%d buffered=%d", stream, buffered)
	}
}

// Okuma süresi dolan akış kopma işareti taşısa da yeniden denenmez.
func TestStreamReadTimeoutIsNotRetried(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"content":"KARAR: "}}]}`+"\n\n")
		w.(http.Flusher).Flush()
		<-release
	}))
	defer srv.Close()
	defer close(release)
	_, err := aiprov.StreamOpenAI(context.Background(), aiprov.Config{BaseURL: srv.URL, Model: "m", HTTPClient: &http.Client{Timeout: 200 * time.Millisecond}},
		aiprov.Request{System: "sys", User: "user", MaxTokens: 16}, nil)
	if err == nil || streamCutRetryable(context.Background(), err) {
		t.Fatalf("süre sınırı tekrar edilmemeli: %v", err)
	}
}
