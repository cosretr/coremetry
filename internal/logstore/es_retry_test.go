package logstore

// es_retry_test.go — Log Search v2 S1 (karar 3): ES istemcisinin deneme
// politikası ve X-Opaque-Id. Saf karar tablosu + httptest ile gerçek
// go-elasticsearch istemcisi (taşıma, sayaç ve sunucu tarafı sayım).

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/elastic/go-elasticsearch/v8"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/servertiming"
)

// fakeTimeoutErr — net/http'nin başlık zaman aşımı hatasının şekli
// (transport.go timeoutError): net.Error, Timeout() true ve
// errors.Is(err, context.DeadlineExceeded) true.
type fakeTimeoutErr struct{}

func (fakeTimeoutErr) Error() string        { return "net/http: timeout awaiting response headers" }
func (fakeTimeoutErr) Timeout() bool        { return true }
func (fakeTimeoutErr) Temporary() bool      { return true }
func (fakeTimeoutErr) Is(target error) bool { return target == context.DeadlineExceeded }

func TestESRetryDecisionTable(t *testing.T) {
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
	dialTimeout := &net.OpError{Op: "dial", Net: "tcp", Err: fakeTimeoutErr{}}
	reset := &net.OpError{Op: "read", Net: "tcp", Err: os.NewSyscallError("read", syscall.ECONNRESET)}
	cases := []struct {
		name       string
		ctxErr     error
		err        error
		status     int
		class      esAttemptClass
		newSends   int
		legacySend int
	}{
		{"iptal", context.Canceled, context.Canceled, 0, esAttemptCanceled, 1, 4},
		{"iptal, sarılı hata", nil, &net.OpError{Op: "read", Err: context.Canceled}, 0, esAttemptCanceled, 1, 4},
		{"bütçe bitti", context.DeadlineExceeded, context.DeadlineExceeded, 0, esAttemptCanceled, 1, 4},
		{"başlık zaman aşımı", nil, fakeTimeoutErr{}, 0, esAttemptHeaderTimeout, 1, 4},
		{"dial ret", nil, refused, 0, esAttemptDial, 4, 4},
		{"dial zaman aşımı", nil, dialTimeout, 0, esAttemptDial, 4, 4},
		{"dial, iptal edilmiş bağlam", context.Canceled, refused, 0, esAttemptCanceled, 1, 4},
		{"bağlantı sıfırlandı", nil, reset, 0, esAttemptNetOther, 4, 4},
		{"EOF", nil, io.EOF, 0, esAttemptNetOther, 4, 4},
		{"502", nil, nil, 502, esAttemptStatusRetryable, 2, 4},
		{"503", nil, nil, 503, esAttemptStatusRetryable, 2, 4},
		{"504", nil, nil, 504, esAttemptStatusRetryable, 2, 4},
		{"503, iptal edilmiş bağlam", context.Canceled, nil, 503, esAttemptCanceled, 1, 4},
		{"503 denemesi ağ hatasıyla bitti", nil, &esStatusRetryFailedErr{err: reset}, 0, esAttemptStatusRetrySpent, 1, 1},
		{"503 denemesi iptalle bitti", context.Canceled, &esStatusRetryFailedErr{err: context.Canceled}, 0, esAttemptCanceled, 1, 4},
		{"400", nil, nil, 400, esAttemptResponse, 1, 1},
		{"401", nil, nil, 401, esAttemptResponse, 1, 1},
		{"404", nil, nil, 404, esAttemptResponse, 1, 1},
		{"429", nil, nil, 429, esAttemptResponse, 1, 1},
		{"500", nil, nil, 500, esAttemptResponse, 1, 1},
		{"200", nil, nil, 200, esAttemptResponse, 1, 1},
	}
	for _, c := range cases {
		got := classifyESAttempt(c.ctxErr, c.err, c.status)
		if got != c.class {
			t.Errorf("%s: sınıf = %d, beklenen %d", c.name, got, c.class)
			continue
		}
		if n := esMaxSends(got, false); n != c.newSends {
			t.Errorf("%s: yeni politika gönderim = %d, beklenen %d", c.name, n, c.newSends)
		}
		if n := esMaxSends(got, true); n != c.legacySend {
			t.Errorf("%s: eski politika gönderim = %d, beklenen %d", c.name, n, c.legacySend)
		}
	}
}

func TestESOpaqueID(t *testing.T) {
	cases := map[string]string{
		"":                            esOpaqueIDDefault,
		"   ":                         esOpaqueIDDefault,
		"route:POST /api/logs/search": "route:POST /api/logs/search",
		"  worker:es-meter  ":         "worker:es-meter",
		"route:GET /api/logs/ğ":       "route:GET /api/logs/",
		"ğüş":                         esOpaqueIDDefault,
		"route:\x00GET\x7f /api/logs": "route:GET /api/logs",
	}
	for in, want := range cases {
		if got := esOpaqueID(in); got != want {
			t.Errorf("esOpaqueID(%q) = %q, beklenen %q", in, got, want)
		}
	}
	if got := esOpaqueID("route:" + strings.Repeat("a", 300)); len(got) != esSurfaceMaxLen {
		t.Errorf("uzunluk tavanı = %d, beklenen %d", len(got), esSurfaceMaxLen)
	}
}

// esStubDrop — taklitte "yanıt yok, bağlantı kopar" durumu.
const esStubDrop = -1

// esPolicyStub — httptest ES taklidi. Kök (Info) 200 + ürün başlığı;
// _search davranışı teste göre. Sunucuya ULAŞAN her _search sayılır.
type esPolicyStub struct {
	mu       sync.Mutex
	statuses []int // sırayla; biterse son değer
	block    bool  // istemci bağlantıyı bırakana kadar yanıt verme
	opaque   []string
	bodies   []string
	searches atomic.Int32
	arrived  chan struct{}
}

func newESPolicyStub(statuses ...int) *esPolicyStub {
	return &esPolicyStub{statuses: statuses, arrived: make(chan struct{}, 16)}
}

func (st *esPolicyStub) handler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Elastic-Product", "Elasticsearch")
	w.Header().Set("Content-Type", "application/json")
	st.mu.Lock()
	st.opaque = append(st.opaque, r.URL.Path+" "+r.Header.Get(esOpaqueIDHeader))
	st.mu.Unlock()
	if r.URL.Path == "/" {
		_, _ = w.Write([]byte(`{"name":"n1","cluster_name":"c1","version":{"number":"8.13.0"},"tagline":"You Know, for Search"}`))
		return
	}
	if !strings.HasSuffix(r.URL.Path, "/_search") {
		w.WriteHeader(404)
		return
	}
	n := st.searches.Add(1)
	body, _ := io.ReadAll(r.Body)
	st.mu.Lock()
	st.bodies = append(st.bodies, string(body))
	status := 200
	if len(st.statuses) > 0 {
		i := int(n) - 1
		if i >= len(st.statuses) {
			i = len(st.statuses) - 1
		}
		status = st.statuses[i]
	}
	block := st.block
	st.mu.Unlock()
	st.arrived <- struct{}{}
	if status == esStubDrop { // yanıt vermeden bağlantıyı kopar (EOF)
		if hj, ok := w.(http.Hijacker); ok {
			if conn, _, err := hj.Hijack(); err == nil {
				_ = conn.Close()
			}
		}
		return
	}
	if block {
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
		return
	}
	w.WriteHeader(status)
	_, _ = w.Write([]byte(`{"hits":{"total":{"value":0,"relation":"eq"},"hits":[]}}`))
}

func (st *esPolicyStub) opaqueFor(prefix string) []string {
	st.mu.Lock()
	defer st.mu.Unlock()
	var out []string
	for _, s := range st.opaque {
		if strings.HasPrefix(s, prefix+" ") {
			out = append(out, strings.TrimPrefix(s, prefix+" "))
		}
	}
	return out
}

// esMeterCountFor — paket sayacında bir yüzeyin toplam istek sayısı.
func esMeterCountFor(surface string) uint64 {
	esRequests.mu.Lock()
	defer esRequests.mu.Unlock()
	var n uint64
	for k, c := range esRequests.cells {
		if k.surface == surface {
			n += c.Count
		}
	}
	return n
}

var meterTagSeq atomic.Int64

// meterTag — paket sayacı süreç geneli: -count>1 koşularında sayımlar
// birikmesin diye her çağrıda benzersiz yüzey etiketi.
func meterTag(t *testing.T) string {
	return fmt.Sprintf("route:TEST %s #%d", t.Name(), meterTagSeq.Add(1))
}

// withLegacyRetry — bayrağı test süresince sabitler.
func withLegacyRetry(t *testing.T, on bool) {
	t.Helper()
	prev := esLegacyRetry
	esLegacyRetry = func() bool { return on }
	t.Cleanup(func() { esLegacyRetry = prev })
}

// newPolicyStoreES — NewES üzerinden (üretim kablolaması) taklide bağlı depo.
func newPolicyStoreES(t *testing.T, st *esPolicyStub, legacy bool) *ESStore {
	t.Helper()
	withLegacyRetry(t, legacy)
	srv := httptest.NewServer(http.HandlerFunc(st.handler))
	t.Cleanup(srv.Close)
	es, err := NewES(ESConfig{Addresses: []string{srv.URL}})
	if err != nil {
		t.Fatalf("NewES: %v", err)
	}
	return es
}

// newPolicyClient — NewES'in taşıma zincirinin aynısı, kısa başlık süresiyle
// (15 sn beklemeden başlık zaman aşımı denemesi için).
func newPolicyClient(t *testing.T, addr string, headerTimeout time.Duration, legacy bool) *elasticsearch.Client {
	t.Helper()
	tr := &http.Transport{
		DialContext:           (&net.Dialer{Timeout: 2 * time.Second}).DialContext,
		ResponseHeaderTimeout: headerTimeout,
	}
	t.Cleanup(tr.CloseIdleConnections)
	cfg := elasticsearch.Config{
		Addresses: []string{addr},
		Transport: esMeterTransport(servertiming.Transport("es", tr)),
	}
	withESRequestPolicy(&cfg, legacy)
	cli, err := elasticsearch.NewClient(cfg)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	return cli
}

func policySearch(ctx context.Context, cli *elasticsearch.Client) (int, error) {
	res, err := cli.Search(
		cli.Search.WithContext(ctx),
		cli.Search.WithIndex("app-*"),
		cli.Search.WithBody(strings.NewReader(`{"size":0,"query":{"match_all":{}}}`)),
	)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body)
	return res.StatusCode, nil
}

func TestESPolicyOpaqueIDHeader(t *testing.T) {
	st := newESPolicyStub(200)
	es := newPolicyStoreES(t, st, false)

	tag := "route:POST /api/logs/search"
	if _, err := policySearch(chstore.WithQueryTag(context.Background(), tag), es.cli); err != nil {
		t.Fatalf("etiketli arama: %v", err)
	}
	if _, err := policySearch(context.Background(), es.cli); err != nil {
		t.Fatalf("etiketsiz arama: %v", err)
	}
	got := st.opaqueFor("/app-*/_search")
	if len(got) != 2 || got[0] != tag || got[1] != esOpaqueIDDefault {
		t.Fatalf("_search X-Opaque-Id = %q, beklenen [%q %q]", got, tag, esOpaqueIDDefault)
	}
	if ping := st.opaqueFor("/"); len(ping) == 0 || ping[0] != esOpaqueIDDefault {
		t.Fatalf("açılış ping'i X-Opaque-Id = %q", ping)
	}
}

func TestESPolicyOpaqueIDKeptInLegacy(t *testing.T) {
	st := newESPolicyStub(200)
	es := newPolicyStoreES(t, st, true)
	tag := "worker:s1-legacy"
	if _, err := policySearch(chstore.WithQueryTag(context.Background(), tag), es.cli); err != nil {
		t.Fatalf("arama: %v", err)
	}
	if got := st.opaqueFor("/app-*/_search"); len(got) != 1 || got[0] != tag {
		t.Fatalf("eski politikada X-Opaque-Id = %q", got)
	}
}

func TestESPolicy503SentTwice(t *testing.T) {
	for _, c := range []struct {
		name   string
		legacy bool
		want   int32
	}{{"new", false, 2}, {"legacy", true, 4}} {
		t.Run(c.name, func(t *testing.T) {
			st := newESPolicyStub(503)
			es := newPolicyStoreES(t, st, c.legacy)
			tag := meterTag(t)
			status, err := policySearch(chstore.WithQueryTag(context.Background(), tag), es.cli)
			if err != nil || status != 503 {
				t.Fatalf("status=%d err=%v, beklenen 503", status, err)
			}
			if n := st.searches.Load(); n != c.want {
				t.Fatalf("sunucuya ulaşan _search = %d, beklenen %d", n, c.want)
			}
			if n := esMeterCountFor(tag); n != uint64(c.want) {
				t.Fatalf("sayaç = %d, beklenen %d", n, c.want)
			}
			st.mu.Lock()
			defer st.mu.Unlock()
			for i, b := range st.bodies {
				if b != st.bodies[0] || b == "" {
					t.Fatalf("gönderim %d gövdesi %q, ilk %q", i+1, b, st.bodies[0])
				}
			}
		})
	}
}

func TestESPolicy503ThenOK(t *testing.T) {
	st := newESPolicyStub(503, 200)
	es := newPolicyStoreES(t, st, false)
	status, err := policySearch(context.Background(), es.cli)
	if err != nil || status != 200 {
		t.Fatalf("status=%d err=%v, beklenen 200", status, err)
	}
	if n := st.searches.Load(); n != 2 {
		t.Fatalf("sunucuya ulaşan _search = %d, beklenen 2", n)
	}
}

// 503'ün tek denemesi ağ hatasıyla biterse taşıma o hatayı yeniden denemez;
// yoksa sonraki turda gelen 503 de denenir ve tavan aşılırdı.
func TestESPolicy503ThenDropNotRetriedAgain(t *testing.T) {
	st := newESPolicyStub(503, esStubDrop, 503)
	es := newPolicyStoreES(t, st, false)
	tag := meterTag(t)
	_, err := policySearch(chstore.WithQueryTag(context.Background(), tag), es.cli)
	if err == nil {
		t.Fatal("hata bekleniyordu")
	}
	if n := st.searches.Load(); n != 2 {
		t.Fatalf("sunucuya ulaşan _search = %d, beklenen 2", n)
	}
	if n := esMeterCountFor(tag); n != 2 {
		t.Fatalf("sayaç = %d, beklenen 2", n)
	}
}

func TestESPolicy4xxSentOnce(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		for _, code := range []int{400, 404, 429} {
			st := newESPolicyStub(code)
			es := newPolicyStoreES(t, st, legacy)
			status, err := policySearch(context.Background(), es.cli)
			if err != nil || status != code {
				t.Fatalf("legacy=%v %d: status=%d err=%v", legacy, code, status, err)
			}
			if n := st.searches.Load(); n != 1 {
				t.Fatalf("legacy=%v %d: sunucuya ulaşan _search = %d, beklenen 1", legacy, code, n)
			}
		}
	}
}

func TestESPolicyCancelSentOnce(t *testing.T) {
	for _, c := range []struct {
		name      string
		legacy    bool
		wantMeter uint64
	}{{"new", false, 1}, {"legacy", true, 4}} {
		t.Run(c.name, func(t *testing.T) {
			st := newESPolicyStub(200)
			st.block = true
			es := newPolicyStoreES(t, st, c.legacy)
			tag := meterTag(t)
			ctx, cancel := context.WithCancel(chstore.WithQueryTag(context.Background(), tag))
			defer cancel()
			go func() {
				<-st.arrived
				cancel()
			}()
			_, err := policySearch(ctx, es.cli)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("err = %v, beklenen context.Canceled", err)
			}
			if n := st.searches.Load(); n != 1 {
				t.Fatalf("sunucuya ulaşan _search = %d, beklenen 1", n)
			}
			if n := esMeterCountFor(tag); n != c.wantMeter {
				t.Fatalf("sayaç = %d, beklenen %d", n, c.wantMeter)
			}
		})
	}
}

func TestESPolicyHeaderTimeoutNotRetried(t *testing.T) {
	for _, c := range []struct {
		name   string
		legacy bool
		want   int32
	}{{"new", false, 1}, {"legacy", true, 4}} {
		t.Run(c.name, func(t *testing.T) {
			st := newESPolicyStub(200)
			st.block = true
			srv := httptest.NewServer(http.HandlerFunc(st.handler))
			t.Cleanup(srv.Close)
			cli := newPolicyClient(t, srv.URL, 150*time.Millisecond, c.legacy)
			tag := meterTag(t)
			_, err := policySearch(chstore.WithQueryTag(context.Background(), tag), cli)
			var ne net.Error
			if !errors.As(err, &ne) || !ne.Timeout() {
				t.Fatalf("err = %v, beklenen başlık zaman aşımı", err)
			}
			if n := st.searches.Load(); n != c.want {
				t.Fatalf("sunucuya ulaşan _search = %d, beklenen %d", n, c.want)
			}
			if n := esMeterCountFor(tag); n != uint64(c.want) {
				t.Fatalf("sayaç = %d, beklenen %d", n, c.want)
			}
		})
	}
}

// Dial hatası belgede karara bağlı değil: iki politikada da bugünkü 1 + 3.
func TestESPolicyDialErrorUnchanged(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := "http://" + ln.Addr().String()
	_ = ln.Close() // kapalı port → bağlantı reddi
	for _, legacy := range []bool{false, true} {
		cli := newPolicyClient(t, addr, time.Second, legacy)
		tag := meterTag(t) + map[bool]string{false: " new", true: " legacy"}[legacy]
		_, err := policySearch(chstore.WithQueryTag(context.Background(), tag), cli)
		var op *net.OpError
		if !errors.As(err, &op) || op.Op != "dial" {
			t.Fatalf("legacy=%v: err = %v, beklenen dial hatası", legacy, err)
		}
		if n := esMeterCountFor(tag); n != 4 {
			t.Fatalf("legacy=%v: sayaç = %d, beklenen 4", legacy, n)
		}
	}
}

// RoundTripper sözleşmesi: özgün istek değişmez (başlık kopyaya yazılır).
func TestESPolicyRTDoesNotMutateRequest(t *testing.T) {
	var seen string
	rt := &esPolicyRT{base: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		seen = r.Header.Get(esOpaqueIDHeader)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(nil))}, nil
	})}
	req, _ := http.NewRequestWithContext(chstore.WithQueryTag(context.Background(), "worker:x"), "GET", "http://es.invalid/", nil)
	if _, err := rt.RoundTrip(req); err != nil {
		t.Fatal(err)
	}
	if seen != "worker:x" {
		t.Fatalf("gönderilen X-Opaque-Id = %q", seen)
	}
	if req.Header.Get(esOpaqueIDHeader) != "" {
		t.Fatal("özgün isteğin başlığı değişti")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
