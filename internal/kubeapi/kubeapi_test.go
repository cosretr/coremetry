package kubeapi

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"
)

const testToken = "test-token-value"

func newClient(t *testing.T, url string, edit ...func(*Target)) *Client {
	t.Helper()
	tg := Target{ClusterID: "c-0001", Name: "test-a", URL: url, Token: testToken}
	for _, f := range edit {
		f(&tg)
	}
	c, err := New(tg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func serve(t *testing.T, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return s
}

// plain — hata cluster adını taşır, token'ı ve adresi taşımaz.
func plain(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("hata bekleniyordu")
	}
	if s := err.Error(); !strings.Contains(s, "test-a") || strings.Contains(s, testToken) || strings.Contains(s, "http://") {
		t.Fatalf("hata metni: %q", s)
	}
}

func discard(Event) error { return nil }

func TestNewRejects(t *testing.T) {
	ok := Target{Name: "test-a", URL: "https://api.test:6443", Token: testToken}
	for name, edit := range map[string]func(*Target){
		"boş url":     func(x *Target) { x.URL = "" },
		"şemasız":     func(x *Target) { x.URL = "api.test:6443" },
		"kullanıcılı": func(x *Target) { x.URL = "https://u:sekret@api.test" },
		"sorgulu":     func(x *Target) { x.URL = "https://api.test?a=sekret" },
		"bozuk":       func(x *Target) { x.URL = "https://u:sekret@api.test:port" },
		"boş token":   func(x *Target) { x.Token = " " },
		"satırlı":     func(x *Target) { x.Token = "sekret\nx" },
		"PEM olmayan": func(x *Target) { x.CACert = "sekret" },
	} {
		tg := ok
		edit(&tg)
		if _, err := New(tg); err == nil || strings.Contains(err.Error(), "sekret") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := New(ok); err != nil {
		t.Fatal(err)
	}
}

func TestListEventsPaginates(t *testing.T) {
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/v1/events" || q.Get("limit") != "500" || r.Header.Get("Authorization") != "Bearer "+testToken {
			t.Errorf("istek: %s", r.URL)
		}
		switch q.Get("continue") {
		case "":
			fmt.Fprint(w, `{"kind":"EventList","metadata":{"resourceVersion":"100","continue":"p/2+="},"items":[{"metadata":{"uid":"a"}},{"metadata":{"uid":"b"}}]}`)
		case "p/2+=":
			fmt.Fprint(w, `{"metadata":{"resourceVersion":"101"},"items":[{"metadata":{"uid":"c"}}]}`)
		default:
			t.Errorf("continue: %q", q.Get("continue"))
		}
	})
	var got []string
	rv, err := newClient(t, s.URL+"/").ListEvents(context.Background(), func(es []Event) error {
		for _, e := range es {
			got = append(got, e.UID)
		}
		return nil
	})
	if err != nil || rv != "100" || strings.Join(got, "") != "abc" {
		t.Fatalf("rv=%q got=%v err=%v", rv, got, err)
	}

	stop := errors.New("dur")
	if _, err := newClient(t, s.URL).ListEvents(context.Background(), func([]Event) error { return stop }); !errors.Is(err, stop) {
		t.Fatalf("geri çağrı hatası: %v", err)
	}
}

func TestListEventsExpiredContinue(t *testing.T) {
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("continue") != "" {
			w.WriteHeader(http.StatusGone)
			return
		}
		fmt.Fprint(w, `{"metadata":{"resourceVersion":"1","continue":"x"}}`)
	})
	_, err := newClient(t, s.URL).ListEvents(context.Background(), func([]Event) error { return nil })
	plain(t, err)
	if !errors.Is(err, ErrGone) {
		t.Fatal(err)
	}
}

func TestListEventsRepeatedContinueStops(t *testing.T) {
	s := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"metadata":{"resourceVersion":"1","continue":"x"}}`)
	})
	_, err := newClient(t, s.URL).ListEvents(context.Background(), func([]Event) error { return nil })
	plain(t, err)
}

func TestHTTPStatusErrors(t *testing.T) {
	for code, want := range map[int]error{401: ErrUnauthorized, 403: ErrForbidden, 410: ErrGone, 500: nil, 429: nil} {
		s := serve(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(code)
			fmt.Fprint(w, `{"message":"`+testToken+`"}`)
		})
		c := newClient(t, s.URL)
		_, lerr := c.ListEvents(context.Background(), func([]Event) error { return nil })
		rv, werr := c.WatchEvents(context.Background(), "7", nil, discard)
		if rv != "7" {
			t.Errorf("%d: rv=%q", code, rv)
		}
		for _, err := range []error{lerr, werr} {
			plain(t, err)
			if !strings.Contains(err.Error(), fmt.Sprint(code)) || (want != nil && !errors.Is(err, want)) {
				t.Errorf("%d: %v", code, err)
			}
		}
	}
}

func TestNonAPIResponse(t *testing.T) {
	s := serve(t, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "<html>giriş</html>") })
	c := newClient(t, s.URL)
	_, err := c.ListEvents(context.Background(), func([]Event) error { return nil })
	plain(t, err)
	_, err = c.WatchEvents(context.Background(), "1", nil, discard)
	plain(t, err)
	if a := c.Check(context.Background()); a.OK || a.Error == "" || a.ErrorCode != CodeAPIError {
		t.Fatalf("%+v", a)
	}
}

func TestWatchStream(t *testing.T) {
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("watch") != "1" || q.Get("allowWatchBookmarks") != "true" || q.Get("timeoutSeconds") != "300" || q.Get("resourceVersion") != "10" {
			t.Errorf("sorgu: %s", r.URL.RawQuery)
		}
		for _, part := range []string{
			`{"type":"ADDED","object":{"metadata":{"uid":"a","resour`, // satır ortadan bölünür
			`ceVersion":"11"},"message":"ş` + "\xc4", "\x9f" + `"}}` + "\n" + `{"type":"MODIFIED",`,
			`"object":{"metadata":{"uid":"b","resourceVersion":"12"}}}` + "\n\n",
			`{"type":"DELETED","object":{"metadata":{"uid":"c","resourceVersion":"13"}}}` + "\n",
			`{"type":"ADDED","object":{"message":"` + strings.Repeat("x", maxLineBytes) + `"}}` + "\n", // atlanır
			`{"type":"ADDED","object":{"metadata":{"uid":"d","resourceVersion":"14"}}}` + "\n",
			`{"type":"BOOKMARK","object":{"kind":"Event","metadata":{"resourceVersion":"20","creationTimestamp":null}}}`, // satır sonu yok
		} {
			fmt.Fprint(w, part)
			w.(http.Flusher).Flush()
			time.Sleep(2 * time.Millisecond)
		}
	})
	var got []string
	rv, err := newClient(t, s.URL).WatchEvents(context.Background(), "10", nil, func(e Event) error {
		got = append(got, e.UID+e.Message)
		return nil
	})
	if err != nil || rv != "20" || strings.Join(got, ",") != "aşğ,b,d" {
		t.Fatalf("rv=%q got=%v err=%v", rv, got, err)
	}
}

func TestWatchErrorObjectAndCallback(t *testing.T) {
	obj := `{"type":"ERROR","object":{"kind":"Status","code":410,"reason":"Expired"}}`
	s := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintln(w, `{"type":"ADDED","object":{"metadata":{"resourceVersion":"11"}}}`)
		fmt.Fprintln(w, obj)
	})
	c := newClient(t, s.URL)
	rv, err := c.WatchEvents(context.Background(), "10", nil, discard)
	plain(t, err)
	if !errors.Is(err, ErrGone) || rv != "11" {
		t.Fatalf("rv=%q err=%v", rv, err)
	}
	// Kabul edilmeyen olay sürümü ilerletmez.
	stop := errors.New("dur")
	if rv, err := c.WatchEvents(context.Background(), "10", nil, func(Event) error { return stop }); !errors.Is(err, stop) || rv != "10" {
		t.Fatalf("rv=%q err=%v", rv, err)
	}
}

func TestWatchBrokenConnectionKeepsVersion(t *testing.T) {
	s := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"type":"ADDED","object":{"metadata":{"resourceVersion":"11"}}}`+"\n"+`{"type":"ADD`)
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	})
	rv, err := newClient(t, s.URL).WatchEvents(context.Background(), "10", nil, discard)
	plain(t, err)
	if rv != "11" {
		t.Fatalf("rv=%q", rv)
	}
}

func TestWatchHanging(t *testing.T) {
	started := make(chan struct{}, 2)
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.(http.Flusher).Flush()
		started <- struct{}{}
		<-r.Context().Done()
	})
	c := newClient(t, s.URL)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := c.WatchEvents(ctx, "10", nil, discard)
		done <- err
	}()
	<-started
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("iptal izlemeyi bitirmedi")
	}

	// Sunucu süresinde kapatmazsa biz keseriz.
	c.watchLimit = 50 * time.Millisecond
	_, err := c.WatchEvents(context.Background(), "10", nil, discard)
	plain(t, err)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestRedirectDoesNotLeakToken(t *testing.T) {
	var hits atomic.Int32
	other := serve(t, func(http.ResponseWriter, *http.Request) { hits.Add(1) })
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusFound)
	})
	c := newClient(t, s.URL)
	_, err := c.ListEvents(context.Background(), func([]Event) error { return nil })
	plain(t, err)
	_, err = c.WatchEvents(context.Background(), "1", nil, discard)
	plain(t, err)
	c.Check(context.Background())
	if hits.Load() != 0 {
		t.Fatalf("yönlendirme izlendi: %d istek", hits.Load())
	}
}

func TestTLS(t *testing.T) {
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"metadata":{"resourceVersion":"5"}}`)
	}))
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.StartTLS()
	defer s.Close()
	list := func(edit func(*Target)) error {
		_, err := newClient(t, s.URL, edit).ListEvents(context.Background(), func([]Event) error { return nil })
		return err
	}
	ca := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.Certificate().Raw}))
	if err := list(func(x *Target) { x.CACert = ca }); err != nil {
		t.Fatalf("özel CA: %v", err)
	}
	if err := list(func(x *Target) { x.Insecure = true }); err != nil {
		t.Fatalf("doğrulamasız: %v", err)
	}
	err := list(func(*Target) {})
	plain(t, err)
	if !strings.Contains(err.Error(), "CA sertifikasını ekleyin") || strings.Contains(err.Error(), "x509") {
		t.Fatalf("bilinmeyen CA: %v", err)
	}
	// TLS portuna düz HTTP ve tersi.
	p := serve(t, func(http.ResponseWriter, *http.Request) {})
	_, err = newClient(t, strings.Replace(p.URL, "http:", "https:", 1)).ListEvents(context.Background(), nil)
	plain(t, err)
	if !strings.Contains(err.Error(), "TLS konuşmuyor") {
		t.Fatal(err)
	}
}

func TestConnectionRefusedIsPlain(t *testing.T) {
	s := httptest.NewServer(http.NotFoundHandler())
	s.Close()
	_, err := newClient(t, s.URL).ListEvents(context.Background(), nil)
	plain(t, err)
	if code, _ := CodeOf(err); code != CodeRefused {
		t.Fatalf("%s: %v", code, err)
	}
}

// Sunucuya ulaşılan hatalar (sertifika, TLS olmayan port) "ulaşılamıyor" kodu almaz;
// her ağ hatasının kendi kodu vardır.
func TestConnectionErrorCodes(t *testing.T) {
	start := func(edit func(*httptest.Server)) (*httptest.Server, string) {
		s := httptest.NewUnstartedServer(http.NotFoundHandler())
		s.Config.ErrorLog = log.New(io.Discard, "", 0)
		edit(s)
		s.StartTLS()
		t.Cleanup(s.Close)
		return s, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.Certificate().Raw}))
	}
	good, goodCA := start(func(*httptest.Server) {})
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-48 * time.Hour), NotAfter: time.Now().Add(-24 * time.Hour),
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	old, oldCA := start(func(s *httptest.Server) {
		s.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	})
	plainHTTP := serve(t, func(http.ResponseWriter, *http.Request) {})
	silent, err := net.Listen("tcp", "127.0.0.1:0") // bağlantıyı alır, hiç yanıt vermez
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	for _, c := range []struct{ want, url, ca string }{
		{CodeCertHost, strings.Replace(good.URL, "127.0.0.1", "localhost", 1), goodCA},
		{CodeCertExpired, old.URL, oldCA},
		{CodeUnknownCA, good.URL, ""},
		{CodeNotTLS, strings.Replace(plainHTTP.URL, "http:", "https:", 1), ""},
		{CodeTimeout, "https://" + silent.Addr().String(), ""},
		{CodeRefused, strings.Replace(closed.URL, "http:", "https:", 1), ""},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		if c.want == CodeTimeout {
			cancel()
			ctx, cancel = context.WithTimeout(context.Background(), 100*time.Millisecond)
		}
		a := newClient(t, c.url, func(x *Target) { x.CACert = c.ca }).Check(ctx)
		cancel()
		if a.ErrorCode != c.want || a.Status != 0 {
			t.Errorf("%s: %+v", c.want, a)
		}
	}

	c := newClient(t, "https://api.test:6443")
	dns := &net.DNSError{Err: "no such host", Name: "api.test", IsNotFound: true}
	slow := &net.DNSError{Err: "i/o timeout", Name: "api.test", IsTimeout: true}
	refused := os.NewSyscallError("connect", syscall.ECONNREFUSED)
	for _, x := range []struct {
		err  error
		want string
	}{
		{&net.OpError{Op: "dial", Err: dns}, CodeDNS},
		{&net.OpError{Op: "dial", Err: slow}, CodeDNS},
		{&net.OpError{Op: "dial", Err: os.NewSyscallError("connect", syscall.EHOSTUNREACH)}, CodeUnreachable},
		// Proxy'nin arızası API sunucusuna yazılmaz.
		{&net.OpError{Op: "proxyconnect", Err: &net.OpError{Op: "dial", Err: refused}}, CodeUnreachable},
		{&net.OpError{Op: "proxyconnect", Err: &net.OpError{Op: "dial", Err: dns}}, CodeUnreachable},
	} {
		err := c.netErr(context.Background(), &url.Error{Op: "Get", URL: "https://api.test:6443", Err: x.err})
		if code, _ := CodeOf(err); code != x.want {
			t.Errorf("%v: %s, istenen %s", x.err, code, x.want)
		}
	}
}

func TestNewErrorCodes(t *testing.T) {
	for want, tg := range map[string]Target{
		CodeBadToken: {URL: "https://api.test:6443", Token: "Bearer x"},
		CodeBadCA:    {URL: "https://api.test:6443", Token: testToken, CACert: "PEM değil"},
	} {
		_, err := New(tg)
		if code, _ := CodeOf(err); code != want {
			t.Errorf("%s: %v (%s)", want, err, code)
		}
	}
}

func TestEventMapping(t *testing.T) {
	at := func(s string) time.Time { return parseTime("2027-01-01T" + s + "Z") }
	for _, tc := range []struct {
		name, in string
		want     Event
	}{
		{"boş", `{}`, Event{Count: 1}},
		{"null alanlar", `{"metadata":{"creationTimestamp":"2027-01-01T10:00:00Z"},"firstTimestamp":null,"lastTimestamp":null,"eventTime":null,"series":null,"source":{},"count":null}`,
			Event{Count: 1, First: at("10:00:00"), Last: at("10:00:00")}},
		{"klasik", `{"metadata":{"uid":"u","resourceVersion":"9","namespace":"shop","creationTimestamp":"2027-01-01T10:00:00Z"},
			"involvedObject":{"kind":"Pod","namespace":"shop","name":"web-1","uid":"o"},"type":"Warning","reason":"BackOff","message":"m",
			"source":{"component":"kubelet","host":"node-1"},"reportingComponent":"yedek","count":7,
			"firstTimestamp":"2027-01-01T10:00:00Z","lastTimestamp":"2027-01-01T10:30:00Z"}`,
			Event{UID: "u", ResourceVersion: "9", Namespace: "shop", Kind: "Pod", Name: "web-1", ObjectUID: "o", Type: "Warning", Reason: "BackOff",
				Message: "m", Component: "kubelet", Node: "node-1", Count: 7, First: at("10:00:00"), Last: at("10:30:00")}},
		{"seri", `{"reportingComponent":"scheduler","eventTime":"2027-01-01T10:00:00.250000Z","count":1,
			"series":{"count":12,"lastObservedTime":"2027-01-01T11:00:00.500000Z"}}`,
			Event{Component: "scheduler", Count: 12, First: at("10:00:00.25"), Last: at("11:00:00.5")}},
		{"bozuk zaman, taşan sayı", `{"lastTimestamp":"dün","eventTime":"2027-01-01T10:00:00Z","count":9999999999}`,
			Event{Count: 1<<32 - 1, First: at("10:00:00"), Last: at("10:00:00")}},
	} {
		var w wireEvent
		if err := json.Unmarshal([]byte(tc.in), &w); err != nil {
			t.Fatal(err)
		}
		if got := w.event(); got != tc.want {
			t.Errorf("%s:\n got %+v\nwant %+v", tc.name, got, tc.want)
		}
	}
}

func TestMessageCutOnRune(t *testing.T) {
	got := cutMessage("x" + strings.Repeat("ş", maxMessage))
	if len(got) != maxMessage-1 || !utf8.ValidString(got) {
		t.Fatalf("len=%d valid=%v", len(got), utf8.ValidString(got))
	}
	if s := strings.Repeat("a", maxMessage); cutMessage(s) != s {
		t.Fatal("sınırdaki mesaj kesildi")
	}
}

// Yalnız olaylar sınanır: okunmayan kaynak için yetki istenmez.
func TestCheckOnlyEvents(t *testing.T) {
	for status, want := range map[int]string{200: "", 401: CodeTokenExpired, 403: CodeNoPermission, 404: CodeAPIError, 302: CodeRedirect, 429: CodeAPIError, 503: CodeAPIError} {
		var paths []string
		s := serve(t, func(w http.ResponseWriter, r *http.Request) {
			paths = append(paths, r.URL.String())
			w.WriteHeader(status)
			fmt.Fprint(w, `{"kind":"EventList","items":[]}`)
		})
		a := newClient(t, s.URL).Check(context.Background())
		if a.Resource != "events" || a.OK != (status == 200) || a.Status != status || a.ErrorCode != want || a.OK != (a.Error == "") {
			t.Errorf("%d: %+v", status, a)
		}
		if strings.Join(paths, " ") != "/api/v1/events?limit=1" {
			t.Errorf("istekler: %v", paths)
		}
	}
}

// Yarıda kesilen bağlantının hatası (read tcp IP:port->IP:port) adres taşımaz.
func TestNetErrorsCarryNoAddress(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_ = c.(*net.TCPConn).SetLinger(0) // RST
			_, _ = c.Read(make([]byte, 1))
			_ = c.Close()
		}
	}()
	errs := []error{}
	for _, scheme := range []string{"http://", "https://"} {
		_, err := newClient(t, scheme+l.Addr().String()).ListEvents(context.Background(), nil)
		errs = append(errs, err)
	}
	c, peer := newClient(t, "https://api.test:6443"), &net.TCPAddr{IP: net.IPv4(10, 1, 2, 3), Port: 6443}
	for _, op := range []string{"read", "write", "dial", "proxyconnect", "remote error"} {
		inner := &net.OpError{Op: "dial", Net: "tcp", Addr: peer, Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
		errs = append(errs, c.netErr(context.Background(), &url.Error{Op: "Get", URL: "https://10.1.2.3:6443", Err: &net.OpError{Op: op, Net: "tcp", Source: peer, Addr: peer, Err: inner}}))
	}
	errs = append(errs, c.netErr(context.Background(), errors.New("10.1.2.3:6443 tanınmayan hata")))
	for _, err := range errs {
		plain(t, err)
		if code, _ := CodeOf(err); (code != CodeUnreachable && code != CodeRefused) || strings.Contains(err.Error(), "127.0.0.1") || strings.Contains(err.Error(), "6443") || strings.Contains(err.Error(), "10.1.2.3") {
			t.Errorf("%q (%s)", err, code)
		}
	}
}

// Yalnız yer imi "buraya kadar her şey geldi" der; 200 ve olay satırı demez.
func TestWatchReportsBookmark(t *testing.T) {
	s := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintln(w, `{"type":"ADDED","object":{"metadata":{"resourceVersion":"11"}}}`)
		fmt.Fprintln(w, `{"type":"BOOKMARK","object":{"metadata":{"resourceVersion":"12"}}}`)
	})
	var got []bool
	if _, err := newClient(t, s.URL).WatchEvents(context.Background(), "10", func(current bool) { got = append(got, current) }, discard); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(got) != "[false false true]" {
		t.Fatal(got)
	}
}
