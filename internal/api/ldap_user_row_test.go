package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// v1.0.55 — okunamayan users satırı "yok" sayılıyordu: LDAP girişi ikinci satır
// açıp rolü baştan çözüyor, "LDAP'tan kullanıcı ekle" aynı kişiyi çoğaltıyordu.

func stubUserRead(t *testing.T, u *chstore.User, err error) {
	t.Helper()
	old := userByEmail
	userByEmail = func(*Server, context.Context, string) (*chstore.User, error) { return u, err }
	t.Cleanup(func() { userByEmail = old })
}

func TestLdapLoginRow(t *testing.T) {
	row, known := &chstore.User{ID: "u1"}, &chstore.User{ID: "u0"}
	down := errors.New("dial tcp: refused")
	for _, c := range []struct {
		name   string
		known  *chstore.User
		read   *chstore.User
		err    error
		want   *chstore.User
		unread bool
	}{
		{"zaten okunmuş satır yeniden okunmaz", known, nil, down, known, false},
		{"satır var", nil, row, nil, row, false},
		{"gerçekten yok", nil, nil, nil, nil, false},
		{"okunamadı", nil, nil, down, nil, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			stubUserRead(t, c.read, c.err)
			got, err := ldapLoginRow(&Server{}, context.Background(), "a@example.com", c.known)
			if got != c.want || errors.Is(err, errUserUnread) != c.unread || (err != nil) != c.unread {
				t.Fatalf("got %v, %v", got, err)
			}
		})
	}
}

func TestRefuseBlockedLDAP(t *testing.T) {
	old := userLoginBlocked
	t.Cleanup(func() { userLoginBlocked = old })
	for _, c := range []struct {
		err             error
		blocked, unread bool
	}{{nil, false, false}, {errUserBlocked, true, false}, {errors.New("timeout"), false, true}} {
		userLoginBlocked = func(*Server, context.Context, string, string) error { return c.err }
		err := refuseBlockedLDAP(&Server{}, context.Background(), "a@example.com", "a")
		if errors.Is(err, errUserBlocked) != c.blocked || errors.Is(err, errUserUnread) != c.unread {
			t.Errorf("%v → %v", c.err, err)
		}
	}
}

// store nil: okuma düştükten sonra yazmaya kalkarsa test panikler.
func TestUserReadFailureWritesNothing(t *testing.T) {
	stubUserRead(t, nil, errors.New("dial tcp 10.0.0.1:9000: refused"))
	s := &Server{}
	for name, h := range map[string]http.HandlerFunc{"ekle": s.provisionLDAPUser, "giriş": s.login} {
		w := httptest.NewRecorder()
		h(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"email":"a@example.com","role":"viewer","password":"x"}`)))
		if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), userUnreadMsg) || strings.Contains(w.Body.String(), "10.0.0.1") {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
}
