package promapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// v0.10.2720 — callers split a read only on our own size limits, and no error
// text carries the base URL (it may hold a user name and a password).
func TestErrTooLargeIsTyped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bad" {
			w.WriteHeader(422)
			return
		}
		_, _ = w.Write(make([]byte, MaxBodyBytes+1))
	}))
	defer srv.Close()
	_, err := Do(context.Background(), Request{BaseURL: srv.URL, Path: "/big", Label: "victoriametrics"})
	if !errors.Is(err, ErrTooLarge) || err.Error() != "victoriametrics: response larger than 8 MiB, narrow the query" {
		t.Fatalf("%v", err)
	}
	if _, err := Do(context.Background(), Request{BaseURL: srv.URL, Path: "/bad"}); err == nil || errors.Is(err, ErrTooLarge) {
		t.Fatalf("%v", err)
	}
	if err := TooManySeries("", 7); !errors.Is(err, ErrTooLarge) || !strings.Contains(err.Error(), "more than 7 series") {
		t.Fatalf("%v", err)
	}
}

func TestErrorsCarryNoURL(t *testing.T) {
	for _, base := range []string{"http://reader:hunter2@127.0.0.1:1", "http://reader:hunter2@bad host:1"} {
		_, err := Do(context.Background(), Request{BaseURL: base, Path: "/api/v1/query"})
		if err == nil || strings.Contains(err.Error(), "hunter2") || strings.Contains(err.Error(), "reader") {
			t.Errorf("%v", err)
		}
	}
}
