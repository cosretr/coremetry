// OpAMP dilim 1a — `cma_` kayıt token'ı doğrulayıcısı
// (docs/agent/opamp-server-design.md K4, operatör kararı 2: kapsamlı token,
// mTLS yok). Sözleşme:
//   - Düz token saklanmaz; yalnız sha256 hex'i (chstore.HashAgentToken ile
//     bit-uyumlu — parite testi aşağıda).
//   - Karşılaştırma sabit zamanlı (crypto/subtle), erken çıkış yok.
//   - `cmk_` (UI/API token'ı) ajan ucunda ASLA kabul edilmez.
//   - Kapsam {env, fleet?}: env zorunlu ve ajanın
//     deployment.environment.name değerine eşit olmalı; fleet doluysa eşit.
package opamp

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// Hash paritesi — token'ı oluşturan taraf (chstore, 1d'de API) ile
// doğrulayan taraf (opamp) aynı algoritmayı kullanmak ZORUNDA.
func TestAgentTokenHashParity(t *testing.T) {
	for _, s := range []string{"cma_0123456789abcdef", "", "cma_ü"} {
		if HashAgentToken(s) != chstore.HashAgentToken(s) {
			t.Fatalf("opamp.HashAgentToken ile chstore.HashAgentToken ayrıştı (%q)", s)
		}
	}
	// cmk_ hash'iyle de aynı algoritma (sha256 hex) — tek desen.
	if HashAgentToken("x") != chstore.HashAPIToken("x") {
		t.Fatal("api_tokens deseninden ayrıştı")
	}
}

func TestNewAgentTokenPlaintext(t *testing.T) {
	a, err := NewAgentTokenPlaintext()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := NewAgentTokenPlaintext()
	if !strings.HasPrefix(a, AgentTokenPrefix) || len(a) != len(AgentTokenPrefix)+64 {
		t.Fatalf("biçim: %q", a)
	}
	if a == b {
		t.Fatal("iki token aynı")
	}
}

func TestVerifierVerify(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	const good = "cma_good0000000000000000000000000000000000000000000000000000000000"
	const revoked = "cma_revk0000000000000000000000000000000000000000000000000000000000"
	const expired = "cma_expd0000000000000000000000000000000000000000000000000000000000"
	const noEnv = "cma_noen0000000000000000000000000000000000000000000000000000000000"
	const future = "cma_futr0000000000000000000000000000000000000000000000000000000000"
	v := NewVerifier()
	v.Load([]TokenRecord{
		{ID: "t1", Name: "prep-windows", Hash: HashAgentToken(good), ScopeEnv: "prep", ScopeFleet: "iis-web"},
		{ID: "t2", Name: "eski", Hash: HashAgentToken(revoked), ScopeEnv: "prep", Revoked: true},
		{ID: "t3", Name: "süreli", Hash: HashAgentToken(expired), ScopeEnv: "prep", ExpiresAt: now.Add(-time.Second)},
		{ID: "t4", Name: "kapsamsız", Hash: HashAgentToken(noEnv), ScopeEnv: ""},
		{ID: "t5", Name: "ileri", Hash: HashAgentToken(future), ScopeEnv: "prep", ExpiresAt: now.Add(time.Hour)},
	})
	cases := []struct {
		name    string
		header  string
		wantID  string
		wantErr error
	}{
		{"geçerli", "Bearer " + good, "t1", nil},
		{"şema küçük harf", "bearer " + good, "t1", nil},
		{"fazladan boşluk", "Bearer   " + good + " ", "t1", nil},
		{"süresi gelecekte", "Bearer " + future, "t5", nil},
		{"başlık yok", "", "", ErrNoToken},
		{"Basic", "Basic Zm9vOmJhcg==", "", ErrNoToken},
		{"yalnız Bearer", "Bearer ", "", ErrNoToken},
		{"cmk_ reddedilir", "Bearer cmk_0123456789abcdef", "", ErrWrongTokenKind},
		{"JWT reddedilir", "Bearer eyJhbGciOiJIUzI1NiJ9.e30.x", "", ErrWrongTokenKind},
		{"bilinmeyen", "Bearer cma_unknown", "", ErrUnknownToken},
		{"iptal", "Bearer " + revoked, "", ErrUnknownToken},
		{"süresi dolmuş", "Bearer " + expired, "", ErrTokenExpired},
		{"kapsamsız kayıt reddedilir", "Bearer " + noEnv, "", ErrTokenScope},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			info, err := v.Verify(c.header, now)
			if !errors.Is(err, c.wantErr) {
				t.Fatalf("err = %v, istenen %v", err, c.wantErr)
			}
			if err == nil && info.ID != c.wantID {
				t.Fatalf("ID = %q, istenen %q", info.ID, c.wantID)
			}
		})
	}
}

// Yüklenmemiş doğrulayıcı her şeyi reddeder (boot'ta tazeleme gelmeden
// bağlanan ajan içeri sızmaz).
func TestVerifierEmptyRejects(t *testing.T) {
	v := NewVerifier()
	if _, err := v.Verify("Bearer cma_x", time.Now()); !errors.Is(err, ErrUnknownToken) {
		t.Fatalf("err = %v", err)
	}
}

func TestCheckScope(t *testing.T) {
	cases := []struct {
		name    string
		scope   TokenInfo
		env     string
		fleet   string
		wantErr error
	}{
		{"env eşit, fleet kapsamı yok", TokenInfo{ScopeEnv: "prep"}, "prep", "iis-web", nil},
		{"env eşit, fleet yok", TokenInfo{ScopeEnv: "prep"}, "prep", "", nil},
		{"env farklı", TokenInfo{ScopeEnv: "prep"}, "prod", "", ErrScopeEnv},
		{"env büyük/küçük harf farkı reddedilir", TokenInfo{ScopeEnv: "prep"}, "Prep", "", ErrScopeEnv},
		{"ajan env yok", TokenInfo{ScopeEnv: "prep"}, "", "", ErrScopeEnv},
		{"kapsam env boş", TokenInfo{ScopeEnv: ""}, "", "", ErrScopeEnv},
		{"fleet kapsamı eşit", TokenInfo{ScopeEnv: "prep", ScopeFleet: "iis-web"}, "prep", "iis-web", nil},
		{"fleet kapsamı farklı", TokenInfo{ScopeEnv: "prep", ScopeFleet: "iis-web"}, "prep", "batch", ErrScopeFleet},
		{"fleet kapsamı var, ajan fleet yok", TokenInfo{ScopeEnv: "prep", ScopeFleet: "iis-web"}, "prep", "", ErrScopeFleet},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := CheckScope(c.scope, c.env, c.fleet); !errors.Is(err, c.wantErr) {
				t.Fatalf("err = %v, istenen %v", err, c.wantErr)
			}
		})
	}
}

type fakeSource struct {
	recs []TokenRecord
	err  error
}

func (f *fakeSource) ActiveAgentTokens(context.Context) ([]TokenRecord, error) { return f.recs, f.err }

// Tazeleme: kaynak hata verirse eldeki küme korunur (geçici CH hatası
// bağlı ajanları düşürmez); başarılı tazeleme iptali uygular.
func TestVerifierRefresh(t *testing.T) {
	const tok = "cma_refresh"
	src := &fakeSource{recs: []TokenRecord{{ID: "t1", Hash: HashAgentToken(tok), ScopeEnv: "prep"}}}
	v := NewVerifier()
	if err := v.Refresh(context.Background(), src); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Verify("Bearer "+tok, time.Now()); err != nil {
		t.Fatalf("tazeleme sonrası geçerli olmalı: %v", err)
	}
	src.err = errors.New("ch down")
	if err := v.Refresh(context.Background(), src); err == nil {
		t.Fatal("kaynak hatası döndürülmeli")
	}
	if _, err := v.Verify("Bearer "+tok, time.Now()); err != nil {
		t.Fatalf("kaynak hatasında eldeki küme korunmalı: %v", err)
	}
	src.err = nil
	src.recs = []TokenRecord{{ID: "t1", Hash: HashAgentToken(tok), ScopeEnv: "prep", Revoked: true}}
	_ = v.Refresh(context.Background(), src)
	if _, err := v.Verify("Bearer "+tok, time.Now()); !errors.Is(err, ErrUnknownToken) {
		t.Fatalf("iptal tazelemeyle uygulanmalı: %v", err)
	}
}

// TestVerifierActive — dilim 1b: açık bağlantının token'ı tazelemeden sonra
// hâlâ geçerli mi (iptal / süre dolumu / bilinmeyen).
func TestVerifierActive(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	v := NewVerifier()
	v.Load([]TokenRecord{
		{ID: "live", Hash: "h1", ScopeEnv: "prep"},
		{ID: "exp", Hash: "h2", ScopeEnv: "prep", ExpiresAt: now},
		{ID: "future", Hash: "h3", ScopeEnv: "prep", ExpiresAt: now.Add(time.Hour)},
		{ID: "rev", Hash: "h4", ScopeEnv: "prep", Revoked: true},
	})
	for id, want := range map[string]bool{"live": true, "exp": false, "future": true, "rev": false, "yok": false} {
		if got := v.Active(id, now); got != want {
			t.Errorf("Active(%q) = %v, beklenen %v", id, got, want)
		}
	}
}
