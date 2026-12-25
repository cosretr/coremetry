package promapi

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// v0.10.2710 — tavanı aşan gövde kesilip "decode" hatası oluyordu; neden adıyla döner.
func TestDoNamesTheBodyLimit(t *testing.T) {
	for _, tc := range []struct {
		size    int
		wantErr bool
	}{{MaxBodyBytes, false}, {MaxBodyBytes + 1, true}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write(bytes.Repeat([]byte("x"), tc.size))
		}))
		body, err := Do(context.Background(), Request{Label: "vm", BaseURL: srv.URL, Path: "/"})
		srv.Close()
		if tc.wantErr != (err != nil) {
			t.Fatalf("size %d: err = %v", tc.size, err)
		}
		if tc.wantErr && !strings.Contains(err.Error(), "larger than 8 MiB") {
			t.Fatalf("err = %v", err)
		}
		if !tc.wantErr && len(body) != tc.size {
			t.Fatalf("body cut: %d", len(body))
		}
	}
}
