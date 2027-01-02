package copilot

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
