package mcp

// relay_test.go — v1.0.8: iki pod'lu kurulumda eski SSE istemcisi ara ara
// "HTTP 404: unknown session" alıyordu; POST akışı tutmayan pod'a düşünce.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type memRelay struct {
	mu   sync.Mutex
	keys map[string]bool
	subs map[string]chan []byte
	fail error // Subscribe
}

func (m *memRelay) Get(_ context.Context, k string) ([]byte, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return nil, m.keys[k], nil
}
func (m *memRelay) Set(_ context.Context, k string, _ []byte, ttl time.Duration) error {
	if ttl <= 15*time.Second {
		return errors.New("ttl kalp atışından kısa")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.keys[k] = true
	return nil
}
func (m *memRelay) Del(_ context.Context, k string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.keys, k)
	return nil
}
func (m *memRelay) Publish(_ context.Context, c string, msg []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ch := m.subs[c]; ch != nil {
		ch <- msg
	}
	return nil
}
func (m *memRelay) Subscribe(_ context.Context, c string) (<-chan []byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return nil, m.fail
	}
	m.subs[c] = make(chan []byte, 8)
	return m.subs[c], nil
}
func (m *memRelay) open() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.keys)
}

// twoPods — aynı Redis'i paylaşan iki sunucu; akış a'da açılır.
func twoPods(t *testing.T, relay Relay) (b *httptest.Server, endpoint string, data <-chan string, hangUp func()) {
	t.Helper()
	pod := func() *httptest.Server {
		s := New("test", "0")
		s.SetRelay(relay)
		s.RegisterTool(Tool{Name: "echo", Description: "d", InputSchema: map[string]any{"type": "object"},
			Handler: func(context.Context, json.RawMessage) (any, error) { return map[string]any{"ok": "merhaba"}, nil }})
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/mcp/sse", s.HandleSSE)
		mux.HandleFunc("POST /api/mcp/messages", s.HandleMessage)
		srv := httptest.NewServer(mux)
		t.Cleanup(srv.Close)
		return srv
	}
	a := pod()
	b = pod()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, a.URL+"/api/mcp/sse", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	out := make(chan string, 8)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			if d, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				out <- d
			}
		}
	}()
	return b, next(t, out), out, cancel
}

func next(t *testing.T, ch <-chan string) string {
	t.Helper()
	select {
	case s := <-ch:
		return s
	case <-time.After(5 * time.Second):
		t.Fatal("akışa mesaj gelmedi")
		return ""
	}
}

func post(t *testing.T, url, body string) int {
	t.Helper()
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func TestSSEPostOnAnotherPod(t *testing.T) {
	relay := &memRelay{keys: map[string]bool{}, subs: map[string]chan []byte{}}
	b, endpoint, data, hangUp := twoPods(t, relay)
	for _, c := range []struct{ body, want string }{
		{`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","clientInfo":{"name":"c","version":"1"}}}`, `"protocolVersion":"2024-11-05"`},
		{`{"jsonrpc":"2.0","method":"notifications/initialized"}`, ""},
		{`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"echo","arguments":{}}}`, "merhaba"},
	} {
		if code := post(t, b.URL+endpoint, c.body); code != http.StatusAccepted {
			t.Fatalf("durum %d: %s", code, c.body)
		}
		if c.want != "" {
			if got := next(t, data); !strings.Contains(got, c.want) {
				t.Errorf("yanıt %s; beklenen %s", got, c.want)
			}
		}
	}
	// Akış kapanınca oturum her pod'da biter: istemci 404'le yeniden bağlanır.
	hangUp()
	for i := 0; relay.open() > 0; i++ {
		if i > 200 {
			t.Fatal("kapanan oturum kayıtlı kaldı")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if code := post(t, b.URL+endpoint, `{"jsonrpc":"2.0","id":3,"method":"ping"}`); code != http.StatusNotFound {
		t.Errorf("kapanan oturum: %d", code)
	}
}

// Dinlenemeyen oturum öbür pod'lara açık gösterilmez: yanıt kaybolmaktansa 404.
func TestSSERelayUnavailable(t *testing.T) {
	b, endpoint, _, _ := twoPods(t, &memRelay{keys: map[string]bool{}, subs: map[string]chan []byte{}, fail: errors.New("redis yok")})
	if code := post(t, b.URL+endpoint, `{"jsonrpc":"2.0","id":1,"method":"ping"}`); code != http.StatusNotFound {
		t.Errorf("durum %d", code)
	}
}
