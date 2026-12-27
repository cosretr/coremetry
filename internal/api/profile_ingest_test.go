package api

// Pyroscope Java agent alımının sözleşmesi (docs/profiling/pyroscope-ingest-audit.md, dilim 1).

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/pprof/profile"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/jfrconv"
	"github.com/cilcenk/coremetry/internal/profileconv"
)

func TestMain(m *testing.M) {
	jfrconv.RunChildIfRequested()
	os.Exit(m.Run())
}

type profileSink struct{ rows []*chstore.Profile }

func (k *profileSink) insert(_ context.Context, ps []*chstore.Profile) error {
	k.rows = append(k.rows, ps...)
	return nil
}

func (k *profileSink) one(ctx context.Context, p *chstore.Profile) error {
	return k.insert(ctx, []*chstore.Profile{p})
}

func testIngest(k *profileSink) *profileIngest { return newProfileIngest(k.one, k.insert) }

func agentBody(t *testing.T) (body []byte, ctype string) {
	t.Helper()
	b, err := os.ReadFile("../jfrconv/testdata/java-agent-2.10.0.multipart")
	if err != nil {
		t.Fatal(err)
	}
	return b, "multipart/form-data; boundary=" + strings.TrimPrefix(string(b[:bytes.IndexByte(b, '\r')]), "--")
}

func ingestURL(name, format string) string {
	return "/ingest?" + url.Values{"name": {name}, "from": {"1800000000"}, "until": {"1800000005"}, "sampleRate": {"100"}, "format": {format}}.Encode()
}

func post(h http.HandlerFunc, target, ctype string, body []byte) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, target, bytes.NewReader(body))
	if ctype != "" {
		r.Header.Set("Content-Type", ctype)
	}
	w := httptest.NewRecorder()
	h(w, r)
	return w
}

func inflated(t *testing.T, b []byte) []byte {
	t.Helper()
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestIngestJFRWritesOneRowPerType(t *testing.T) {
	body, ct := agentBody(t)
	k := &profileSink{}
	if w := post(testIngest(k).pyroscope, ingestURL("orders.api{env=test,pod=ornek-pod-1,host=dugum-1}", "jfr"), ct, body); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	byType := map[string]*chstore.Profile{}
	for _, p := range k.rows {
		byType[p.ProfileType] = p
		if p.HostName != "ornek-pod-1" || p.StartTime.Unix() != 1800000000 || p.DurationNs != 5e9 || p.SampleCount == 0 || p.ProfileID == "" {
			t.Errorf("%s satırı eksik: %+v", p.ProfileType, *p)
		}
		if strings.Join(p.LabelsKeys, ",") != "env,host" || strings.Join(p.LabelsValues, ",") != "test,dugum-1" {
			t.Errorf("etiketler %v %v", p.LabelsKeys, p.LabelsValues)
		}
		if bytes.Contains(inflated(t, p.PprofData), []byte("SENTINEL_JVM_ARG")) {
			t.Errorf("%s satırı JVM argümanı taşıyor", p.ProfileType)
		}
	}
	if len(k.rows) != 3 || byType["cpu"] == nil || byType["alloc"] == nil || byType["lock"] == nil {
		t.Fatalf("cpu, alloc, lock birer satır olmalı: %d satır", len(k.rows))
	}
	flame, err := profileconv.BuildFlameAuto(byType["cpu"].PprofData)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range profileconv.FlameToHotspots(flame) {
		if h.Name == "com/ornek/Hesap.agirDongu" && h.Self > 0 {
			return
		}
	}
	t.Error("CPU profilinde sıcak metot görünmüyor")
}

func TestIngestServiceName(t *testing.T) {
	body, ct := agentBody(t)
	for _, c := range []struct{ name, ctype, service, ptype string }{
		{"orders.api{}", ct, "orders.api", ""},
		{"orders.cpu{}", ct, "orders.cpu", ""},
		{"app.cpu{host=a}", "", "app", "cpu"},
		{"app", "", "app", "cpu"},
	} {
		k := &profileSink{}
		b := body
		if c.ctype == "" {
			b = goPprof(t)
		}
		if w := post(testIngest(k).pyroscope, ingestURL(c.name, "x"), c.ctype, b); w.Code != 200 || len(k.rows) == 0 {
			t.Fatalf("%s: %d, %d satır", c.name, w.Code, len(k.rows))
		}
		for _, p := range k.rows {
			if p.ServiceName != c.service || (c.ptype != "" && p.ProfileType != c.ptype) {
				t.Errorf("%s → %s / %s", c.name, p.ServiceName, p.ProfileType)
			}
		}
	}
}

func gz(b []byte) []byte {
	var z bytes.Buffer
	w := gzip.NewWriter(&z)
	_, _ = w.Write(b)
	_ = w.Close()
	return z.Bytes()
}

func jfrForm(part string, data []byte) ([]byte, string) {
	var b bytes.Buffer
	m := multipart.NewWriter(&b)
	p, _ := m.CreateFormFile(part, part)
	_, _ = p.Write(data)
	_ = m.Close()
	return b.Bytes(), m.FormDataContentType()
}

// Agent 429 ve 5xx'i yeniden dener; kalıcı hatada ikisi de dönmemeli.
func TestIngestRejectsBadBodies(t *testing.T) {
	good, goodCT := agentBody(t)
	jfr := inflatedPart(t, good, goodCT)
	flipped := gz(jfr)
	flipped[len(flipped)/2] ^= 0xff
	type tc struct {
		body []byte
		ct   string
		want int
	}
	form := func(part string, d []byte, want int) tc { b, ct := jfrForm(part, d); return tc{b, ct, want} }
	for name, c := range map[string]tc{
		"bozuk jfr":       form("jfr", gz([]byte(strings.Repeat("jfr degil ", 50))), 400),
		"boş jfr":         form("jfr", gz(nil), 400),
		"kesik gzip":      form("jfr", gz(jfr)[:2000], 400),
		"bozuk bayt":      form("jfr", flipped, 400),
		"gzip değil":      form("jfr", jfr, 400),
		"kesik multipart": {good[:len(good)/2], goodCT, 400},
		"sınırsız başlık": {good, "multipart/form-data", 400},
		"açılınca büyük":  form("jfr", gz(make([]byte, maxJFRBytes+1)), 413),
		"büyük gövde":     form("jfr", make([]byte, maxJFRBody), 413),
		"jfr parçası yok": form("profile", gz(jfr), 415),
		"ham jfr":         {jfr, "", 415},
		"gzip'li ham jfr": {gz(jfr), "", 415},
	} {
		t.Run(name, func(t *testing.T) {
			k := &profileSink{}
			w := post(testIngest(k).pyroscope, ingestURL("orders.api{}", "jfr"), c.ct, c.body)
			if w.Code != c.want || len(k.rows) != 0 {
				t.Fatalf("kod %d (beklenen %d), %d satır", w.Code, c.want, len(k.rows))
			}
			if strings.Contains(w.Body.String(), "SENTINEL") {
				t.Error("yanıt gövdeden parça taşıyor")
			}
		})
	}
}

func inflatedPart(t *testing.T, body []byte, ct string) []byte {
	t.Helper()
	_, bd, _ := strings.Cut(ct, "boundary=")
	p, err := multipart.NewReader(bytes.NewReader(body), bd).NextPart()
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(p)
	if err != nil {
		t.Fatal(err)
	}
	return inflated(t, b)
}

// Gövde okunmadan 413 dönülürse bağlantı kopar; agent bunu ağ hatası sayıp yeniden dener.
func TestIngestOversizeReachesClientAsStatus(t *testing.T) {
	k := &profileSink{}
	srv := httptest.NewServer(http.HandlerFunc(testIngest(k).pyroscope))
	defer srv.Close()
	b, ct := jfrForm("jfr", make([]byte, 24<<20))
	resp, err := http.Post(srv.URL+ingestURL("orders.api{}", "jfr"), ct, bytes.NewReader(b))
	if err != nil {
		t.Fatalf("istemci durum kodu yerine ağ hatası gördü: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != 413 || len(k.rows) != 0 {
		t.Fatalf("kod %d, %d satır", resp.StatusCode, len(k.rows))
	}
}

func TestIngestBusyAndStoreErrorsAreRetryable(t *testing.T) {
	body, ct := agentBody(t)
	k := &profileSink{}
	h := testIngest(k)
	h.wait = time.Millisecond
	for i := 0; i < cap(h.slots); i++ {
		h.slots <- struct{}{}
	}
	if w := post(h.pyroscope, ingestURL("orders.api{}", "jfr"), ct, body); w.Code != 429 || w.Header().Get("Retry-After") == "" {
		t.Errorf("dolu: %d", w.Code)
	}
	h = newProfileIngest(k.one, func(context.Context, []*chstore.Profile) error { return errors.New("db") })
	if w := post(h.pyroscope, ingestURL("orders.api{}", "jfr"), ct, body); w.Code != 503 {
		t.Errorf("depo hatası: %d", w.Code)
	}
}

func goPprof(t *testing.T) []byte {
	t.Helper()
	fn := &profile.Function{ID: 1, Name: "main.work"}
	loc := &profile.Location{ID: 1, Line: []profile.Line{{Function: fn}}}
	p := &profile.Profile{SampleType: []*profile.ValueType{{Type: "samples", Unit: "count"}},
		Sample: []*profile.Sample{{Location: []*profile.Location{loc}, Value: []int64{7}}}, Location: []*profile.Location{loc}, Function: []*profile.Function{fn}}
	var b bytes.Buffer
	if err := p.Write(&b); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestV1ProfilesUnchanged(t *testing.T) {
	collapsed := []byte("main;work 3\nmain;idle 2\n")
	for name, body := range map[string][]byte{"pprof": goPprof(t), "collapsed": collapsed} {
		k := &profileSink{}
		r := httptest.NewRequest(http.MethodPost, "/v1/profiles", bytes.NewReader(body))
		for h, v := range map[string]string{"Service": "app.cpu", "Host": "a", "Profile-Type": "heap", "Duration-Ns": "5", "Start-Time-Ns": "9"} {
			r.Header.Set("X-Coremetry-"+h, v)
		}
		w := httptest.NewRecorder()
		testIngest(k).v1(w, r)
		if w.Code != 200 || len(k.rows) != 1 || !strings.Contains(w.Body.String(), "profileId") {
			t.Fatalf("%s: %d, %d satır", name, w.Code, len(k.rows))
		}
		p := k.rows[0]
		if !bytes.Equal(p.PprofData, body) || p.ServiceName != "app.cpu" || p.HostName != "a" || p.ProfileType != "heap" || p.DurationNs != 5 || p.StartTime.UnixNano() != 9 {
			t.Errorf("%s satırı değişti: %+v", name, *p)
		}
	}
	good, ct := agentBody(t)
	for name, c := range map[string]struct {
		b  []byte
		ct string
	}{"multipart": {good, ct}, "ham jfr": {inflatedPart(t, good, ct), ""}} {
		k := &profileSink{}
		if w := post(testIngest(k).v1, "/v1/profiles", c.ct, c.b); w.Code != 415 || len(k.rows) != 0 {
			t.Errorf("%s: %d, %d satır", name, w.Code, len(k.rows))
		}
	}
}

func TestIngestNeedsIngestRole(t *testing.T) {
	s := &Server{}
	s.SetRoles(false, true)
	mux := http.NewServeMux()
	s.registerProfileIngestRoutes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/ingest", nil))
	if w.Code != http.StatusNotImplemented {
		t.Fatalf("api pod'u /ingest'e %d döndü", w.Code)
	}
}
