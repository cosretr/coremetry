package api

// ldap_user_row.go — LDAP girişi ve "LDAP'tan kullanıcı ekle" mevcut users
// satırını okur. Okunamayan satır "yok" sayılırsa yeni kimlikle ikinci satır
// açılır ve elle verilen rol kaybolur; bu yüzden okuma düşerse hiçbir şey
// yazılmaz, istemciye 503 + userUnreadMsg gider (operatör kararı, 2027-01-01).

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
)

// userUnreadMsg — önyüz bu metni tanır (LoginPage.tsx).
const userUnreadMsg = "account record unreadable, try again"

var errUserUnread = errors.New(userUnreadMsg)

// Test dikişleri: store gerçek bağlantı ister.
var (
	userByEmail = func(s *Server, ctx context.Context, email string) (*chstore.User, error) {
		return s.store.GetUserByEmail(ctx, email)
	}
	userLoginBlocked = func(s *Server, ctx context.Context, email, username string) error {
		return s.refuseBlockedLDAPLogin(ctx, email, username)
	}
)

// refuseBlockedLDAP — engel kontrolü; okunamayan kontrol yanlış parola değildir.
func refuseBlockedLDAP(s *Server, ctx context.Context, email, username string) error {
	err := userLoginBlocked(s, ctx, email, username)
	if err == nil || errors.Is(err, errUserBlocked) {
		return err
	}
	return fmt.Errorf("%w: %w", errUserUnread, err)
}

// ldapLoginRow — girişin mevcut satırı; (nil, nil) yalnız gerçekten satır yoksa.
func ldapLoginRow(s *Server, ctx context.Context, email string, known *chstore.User) (*chstore.User, error) {
	if known != nil {
		return known, nil
	}
	u, err := userByEmail(s, ctx, email)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errUserUnread, err)
	}
	return u, nil
}

// writeUserUnread — ham hata yalnız logda kalır; giriş ucu herkese açık.
func writeUserUnread(w http.ResponseWriter, err error) {
	log.Printf("[auth] user record unreadable: %v", err)
	writeJSONError(w, http.StatusServiceUnavailable, userUnreadMsg)
}

// provisionLDAPUser inserts a row in the users table for an LDAP
// directory entry, with a role chosen by the admin. This is the "pre-
// provision before first login" path — useful when group→role
// mapping isn't enough or you want to grant admin to a single user
// that doesn't belong to the AD admin group.
func (s *Server) provisionLDAPUser(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	body.Email = strings.ToLower(strings.TrimSpace(body.Email))
	if body.Email == "" {
		http.Error(w, "email required", http.StatusBadRequest)
		return
	}
	if !auth.IsValidRole(body.Role) {
		http.Error(w, "role must be admin, editor or viewer", http.StatusBadRequest)
		return
	}
	existing, err := userByEmail(s, r.Context(), body.Email)
	if err != nil {
		writeUserUnread(w, err)
		return
	}
	u := chstore.User{
		Email:        body.Email,
		Role:         body.Role,
		AuthProvider: "ldap",
	}
	if existing != nil {
		// v0.10.1731 — whole-row replace: TÜM satır taşınır (takım, özel rol,
		// foto, dizin kimliği, rol kilidi); önceden yalnız 4 alan taşınıp
		// gerisi siliniyordu. Şifre özeti de kalır (dönüşen yerel hesap).
		u = *existing
		u.Role, u.AuthProvider = body.Role, "ldap"
	} else {
		idBytes := make([]byte, 8)
		_, _ = rand.Read(idBytes)
		u.ID = hex.EncodeToString(idBytes)
	}
	if err := s.store.UpsertUser(r.Context(), u); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.meUsers.clear() // v0.8.519 — /api/auth/me cache'i
	saved, _ := s.store.GetUserByEmail(r.Context(), body.Email)
	if saved == nil {
		saved = &u
	}
	s.audit(r, "user.provision_ldap", "user", u.ID, fmt.Sprintf(`{"email":%q,"role":%q}`, body.Email, body.Role))
	writeJSON(w, saved)
}
