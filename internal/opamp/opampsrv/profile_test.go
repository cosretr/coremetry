package opampsrv

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/pprof/profile"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/opamp"
)

const profUID = "0190a5c0-0000-7000-8000-000000000001"

func onePprof(t *testing.T) []byte {
	t.Helper()
	fn := &profile.Function{ID: 1, Name: "Shop.Cart.Total"}
	loc := &profile.Location{ID: 1, Line: []profile.Line{{Function: fn}}}
	p := &profile.Profile{SampleType: []*profile.ValueType{{Type: "samples", Unit: "count"}}, Function: []*profile.Function{fn},
		Location: []*profile.Location{loc}, Sample: []*profile.Sample{{Location: []*profile.Location{loc}, Value: []int64{7}}}}
	var b bytes.Buffer
	if err := p.Write(&b); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func gz(t *testing.T, b []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	_, _ = w.Write(b)
	_ = w.Close()
	return out.Bytes()
}

func TestReceiveProfile(t *testing.T) {
	h := newHarness(t, Options{})
	h.waitFor("token'lar", h.srv.tokensLoaded.Load)
	expired := time.Now().Add(-time.Hour)
	const pkgToken = "cma_00000000000000000000000000000000000000000000000000000000000000bb"
	h.srv.verifier.Load([]opamp.TokenRecord{
		{ID: "tok1", Hash: opamp.HashAgentToken(testToken), ScopeEnv: testEnv},
		{ID: opamp.PackageTokenPrefix + "1", Hash: opamp.HashAgentToken(pkgToken), ScopeEnv: testEnv, ExpiresAt: expired},
	})
	h.store.mu.Lock()
	h.store.rows[profUID] = chstore.OpampAgentRow{InstanceUID: profUID, HostName: "WEB01", Env: testEnv, TokenID: "tok1"}
	h.store.rows["other-env"] = chstore.OpampAgentRow{InstanceUID: "other-env", HostName: "WEB02", Env: "baska", TokenID: "tok1"}
	h.store.rows["of-package"] = chstore.OpampAgentRow{InstanceUID: "of-package", HostName: "WEB03", Env: testEnv, TokenID: opamp.PackageTokenPrefix + "1"}
	h.store.mu.Unlock()
	good := onePprof(t)
	start := time.Now().Add(-10 * time.Second)

	for _, c := range []struct {
		name   string
		header map[string]string
		body   []byte
		status int
		code   string
	}{
		{"kabul", nil, good, 200, ""},
		{"süresi dolmuş paketin kendi sunucusu", map[string]string{"Authorization": "Bearer " + pkgToken, HeaderUID: "of-package"}, good, 200, ""},
		{"süresi dolmuş paketle başka sunucu", map[string]string{"Authorization": "Bearer " + pkgToken}, good, 403, "agent"},
		{"token yok", map[string]string{"Authorization": ""}, good, 401, "token"},
		{"yanlış token", map[string]string{"Authorization": "Bearer cma_ffff"}, good, 401, "token"},
		{"tanınmayan ajan", map[string]string{HeaderUID: "yok"}, good, 403, "agent"},
		{"ajan kimliği yok", map[string]string{HeaderUID: ""}, good, 403, "agent"},
		{"başka ortamın ajanı", map[string]string{HeaderUID: "other-env"}, good, 403, "agent"},
		{"servis adı yok", map[string]string{HeaderService: ""}, good, 400, "name"},
		{"saat bozuk", map[string]string{HeaderStart: "1"}, good, 400, "clock"},
		{"süre yok", map[string]string{HeaderDuration: "0"}, good, 400, "duration"},
		{"pprof değil", nil, []byte("merhaba"), 400, "not_pprof"},
		{"gzip ama pprof değil", nil, gz(t, []byte("merhaba")), 400, "not_pprof"},
		{"açılınca dev", nil, gz(t, make([]byte, maxProfileRaw+1)), 400, "not_pprof"},
		{"çok büyük gövde", nil, make([]byte, maxProfileBody+1), 413, "too_big"},
	} {
		h.store.mu.Lock()
		h.store.profs = nil
		h.store.mu.Unlock()
		req, _ := http.NewRequest(http.MethodPost, h.hs.URL+ProfilePath, bytes.NewReader(c.body))
		for k, v := range map[string]string{"Authorization": "Bearer " + testToken, HeaderUID: profUID, HeaderService: "orders",
			HeaderPool: "Sipari%C5%9F+Havuzu", HeaderStart: strconv.FormatInt(start.UnixNano(), 10), HeaderDuration: "10000000000"} {
			req.Header.Set(k, v)
		}
		for k, v := range c.header {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		var b bytes.Buffer
		_, _ = b.ReadFrom(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != c.status || !strings.Contains(b.String(), c.code) {
			t.Errorf("%s: %d %s, beklenen %d %q", c.name, resp.StatusCode, b.String(), c.status, c.code)
		}
		h.store.mu.Lock()
		profs := h.store.profs
		h.store.mu.Unlock()
		if c.status != 200 {
			if len(profs) != 0 {
				t.Errorf("%s: reddedilen profil yazıldı", c.name)
			}
			continue
		}
		if len(profs) != 1 {
			t.Fatalf("%s: %d satır", c.name, len(profs))
		}
		p := profs[0]
		if p.ServiceName != "orders" || p.ProfileType != "cpu" || p.SampleCount != 1 || p.DurationNs != 1e10 || !p.StartTime.Equal(start) ||
			!bytes.Equal(p.PprofData, good) || len(p.ProfileID) != 32 || p.LabelsValues[0] != "Sipariş Havuzu" || p.LabelsValues[1] != testEnv ||
			len(p.LabelsKeys) != len(p.LabelsValues) || !strings.HasPrefix(p.HostName, "WEB0") {
			t.Errorf("%s: satır %+v", c.name, p)
		}
	}
}

// Ajan ayrı modüldedir: adlar iki yanda aynı kalmalı.
func TestProfileContractWithAgent(t *testing.T) {
	b, err := os.ReadFile("../../../hostagent/internal/opampclient/profile.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{HeaderUID, HeaderService, HeaderPool, HeaderStart, HeaderDuration, strings.TrimPrefix(ProfilePath, Path)} {
		if !strings.Contains(string(b), `"`+name+`"`) {
			t.Errorf("ajan %q göndermiyor", name)
		}
	}
	for _, code := range []string{"token", "agent", "too_big", "not_pprof", "clock", "busy", "not_ready", "store"} {
		if !strings.Contains(string(b), `"`+code+`":`) {
			t.Errorf("ajan %q kodunu açıklamıyor", code)
		}
	}
}
