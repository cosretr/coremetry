package opampsrv

// profile.go — "coremetry-agent profile … -send": bir IIS havuzunun CPU profili
// (pprof, gzip) ajanın yönetim adresine gelir ve `profiles` tablosuna yazılır.
//
// Yol bilerek /v1/opamp'ın ALTINDA: mevcut Route / Ingress yolu önektir, chart
// ve ağ ayarı değişmez. Kimlik ajanın kendi token'ıdır; ayrıca ajan listede
// kayıtlı, token'ın ortamında olmalıdır. Sunucu adı istekten değil o kayıttan
// alınır. Profil elle gönderilir (sürekli akış yok), bu yüzden tek satırlık yazım.

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/google/pprof/profile"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/opamp"
)

// ProfilePath — ajan sözleşmesi (hostagent/internal/opampclient/profile.go).
const ProfilePath = Path + "/profiles"

const (
	// HeaderUID — ajanın opamp instance uid'si.
	HeaderUID = "Coremetry-Agent-Uid"
	// HeaderService, HeaderPool — yüzde kodlu UTF-8 (havuz adı Türkçe olabilir).
	HeaderService = "Coremetry-Profile-Service"
	HeaderPool    = "Coremetry-Profile-Pool"
	// HeaderStart, HeaderDuration — unix ns / ns.
	HeaderStart    = "Coremetry-Profile-Start"
	HeaderDuration = "Coremetry-Profile-Duration"

	maxProfileBody = 8 << 20  // gzip'li gövde; aşan kesilmez, 413
	maxProfileRaw  = 64 << 20 // açılmış hâli
	maxProfileLong = 2 * time.Minute
	// maxProfileAge — ajanın saati bozuksa satır bugünkü listeye düşmez;
	// saklama süresinden eski kayıt da hemen silinirdi.
	maxProfileAge = 24 * time.Hour
	// profileSlots — pod başına aynı anda okunan profil.
	profileSlots = 4
)

func (s *Server) profileError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	if status == http.StatusServiceUnavailable {
		w.Header().Set("Retry-After", "10")
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
}

func (s *Server) receiveProfile(w http.ResponseWriter, r *http.Request) {
	if s.draining.Load() || !s.tokensLoaded.Load() {
		s.profileError(w, http.StatusServiceUnavailable, "not_ready")
		return
	}
	info, err := s.verifier.Verify(r.Header.Get("Authorization"), s.now())
	if err != nil {
		s.stats.RejectedAuth.Add(1)
		s.profileError(w, http.StatusUnauthorized, "token")
		return
	}
	select {
	case s.profiles <- struct{}{}:
		defer func() { <-s.profiles }()
	default:
		s.stats.RejectedBusy.Add(1)
		s.profileError(w, http.StatusServiceUnavailable, "busy")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	row, status, code := s.profileAgent(ctx, r.Header.Get(HeaderUID), info)
	if code != "" {
		s.profileError(w, status, code)
		return
	}
	p, code := profileMeta(r.Header, s.now())
	if code != "" {
		s.profileError(w, http.StatusBadRequest, code)
		return
	}
	// Dinleyicinin genel okuma süresi yoktur (WebSocket); yavaş gövde yer tutmasın.
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(30 * time.Second))
	body, err := io.ReadAll(io.LimitReader(r.Body, maxProfileBody+1))
	if err != nil {
		s.profileError(w, http.StatusBadRequest, "body")
		return
	}
	if len(body) > maxProfileBody {
		s.profileError(w, http.StatusRequestEntityTooLarge, "too_big")
		return
	}
	n, err := profileSamples(body)
	if err != nil {
		s.profileError(w, http.StatusBadRequest, "not_pprof")
		return
	}
	var id [16]byte
	_, _ = rand.Read(id[:])
	p.ProfileID, p.HostName, p.ProfileType = hex.EncodeToString(id[:]), row.HostName, "cpu"
	p.PprofData, p.SampleCount = body, uint32(n)
	p.LabelsKeys = append(p.LabelsKeys, "deployment.environment.name", "source")
	p.LabelsValues = append(p.LabelsValues, info.ScopeEnv, "coremetry-windows-agent")
	if err := s.store.InsertProfile(ctx, p); err != nil {
		log.Printf("[opamp] profil yazılamadı (%s): %v", row.InstanceUID, err)
		s.profileError(w, http.StatusServiceUnavailable, "store")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"profileId": p.ProfileID})
}

// profileAgent — profili gönderen kayıtlı ajan. code "" = kabul.
func (s *Server) profileAgent(ctx context.Context, uid string, info opamp.TokenInfo) (row chstore.OpampAgentRow, status int, code string) {
	if len(uid) > 64 || uid == "" {
		return row, http.StatusForbidden, "agent"
	}
	row, ok, err := s.store.LoadOpampAgent(ctx, uid)
	switch {
	case err != nil:
		return row, http.StatusServiceUnavailable, "store"
	case !ok, row.Env != info.ScopeEnv:
		return row, http.StatusForbidden, "agent"
	case info.Closed && row.TokenID != info.ID:
		// Kapanmış paket yalnız kendi eklediği sunucular için geçerlidir.
		return row, http.StatusForbidden, "agent"
	}
	return row, 0, ""
}

// profileMeta — SAF: başlıklar → satırın alanları.
func profileMeta(h http.Header, now time.Time) (*chstore.Profile, string) {
	text := func(name string) (string, bool) {
		v, err := url.QueryUnescape(h.Get(name))
		return v, err == nil && v != "" && len(v) <= 512 && utf8.ValidString(v)
	}
	service, ok := text(HeaderService)
	pool, ok2 := text(HeaderPool)
	if !ok || !ok2 {
		return nil, "name"
	}
	start, err := strconv.ParseInt(h.Get(HeaderStart), 10, 64)
	at := time.Unix(0, start).UTC()
	if err != nil || at.Before(now.Add(-maxProfileAge)) || at.After(now.Add(maxProfileAge)) {
		return nil, "clock"
	}
	dur, err := strconv.ParseInt(h.Get(HeaderDuration), 10, 64)
	if err != nil || dur <= 0 || time.Duration(dur) > maxProfileLong {
		return nil, "duration"
	}
	return &chstore.Profile{ServiceName: service, StartTime: at, DurationNs: dur,
		LabelsKeys: []string{"iis.app_pool"}, LabelsValues: []string{pool}}, ""
}

// profileSamples — gövde gerçekten pprof mu; açılmış boyu sınırlıdır (küçük bir
// gzip belleği dolduramasın).
func profileSamples(body []byte) (int, error) {
	zr, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	raw, err := io.ReadAll(io.LimitReader(zr, maxProfileRaw+1))
	if err != nil {
		return 0, err
	}
	if len(raw) > maxProfileRaw {
		return 0, io.ErrShortBuffer
	}
	p, err := profile.ParseUncompressed(raw)
	if err != nil {
		return 0, err
	}
	return len(p.Sample), p.CheckValid()
}
