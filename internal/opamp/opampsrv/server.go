// Package opampsrv — Coremetry OpAMP sunucusunun ağ katmanı (dilim 1b).
//
// Tasarım: docs/agent/opamp-server-design.md K1–K5, sözleşme S1–S5.
// Saf çekirdek (description eşleme, sağlık, `cma_` doğrulayıcı, şema kapısı)
// internal/opamp'tadır; bu paket opamp-go `server.Attach` işleyicisini kendi
// `:4320` dinleyicimize takar ve şunları yapar:
//
//   - OnConnecting: kapanış / token yükü / `cma_` doğrulama / pod başına
//     bağlantı tavanı ve kabul hızı (503 + Retry-After, K2).
//   - OnMessage: AgentDescription → opamp_agents satırı (1a eşlemesi), token
//     kapsamı (env, fleet), sağlık, efektif konfig hash'i, RemoteConfigStatus,
//     yalnız değişiklik olayları (opamp_agent_events).
//   - OnConnectionClose: bağlantının sahibi pod satırı connected=0 yazar.
//   - Redis pub/sub (`coremetry:<db>:opamp`): token iptali → ≤ 1 sn'de kopma.
//   - Pod kirası (`opamp:<db>:pod:<id>`, TTL 30 sn) + lider kilitli süpürücü:
//     kirası düşen pod'un WS ajanları ve sessiz HTTP ajanları çevrimdışı.
//
// Remote config (dilim 2a, config.go) YALNIZ Coremetry ajanına gider
// (operatör kararı 1: Collector'ların konfigi GitOps'ta kalır, OpAMP gözler).
package opampsrv

import (
	"context"
	"log"
	"math/rand/v2"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/open-telemetry/opamp-go/protobufs"
	opampserver "github.com/open-telemetry/opamp-go/server"
	"github.com/open-telemetry/opamp-go/server/types"

	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/opamp"
)

// Path — OpAMP protokol ucu (spec varsayılanı, X1).
const Path = "/v1/opamp"

// HeaderInstall — kurulumdan ÖNCEki yoklama (hostagent/internal/probe): kimlik
// taşımaz, satır yazılmaz; kapanmış paket burada 403 alır.
const HeaderInstall = "Coremetry-Agent-Install"

// Store — sunucunun ClickHouse yüzeyi (chstore.Store bunu karşılar).
type Store interface {
	ConfigStore
	LayerWriter
	LoadOpampAgents(ctx context.Context, uids []string) (map[string]chstore.OpampAgentRow, error)
	OpampTablesReady(ctx context.Context) (bool, error)
	ActiveOpampTokens(ctx context.Context) ([]chstore.OpampToken, error)
	LoadOpampAgent(ctx context.Context, uid string) (chstore.OpampAgentRow, bool, error)
	InsertOpampAgents(ctx context.Context, rows []chstore.OpampAgentRow) error
	InsertOpampEvents(ctx context.Context, evs []chstore.OpampAgentEvent) error
	InsertOpampBlobs(ctx context.Context, blobs []chstore.OpampConfigBlob) error
	OpampConnectedPods(ctx context.Context) ([]string, error)
	OpampMarkOffline(ctx context.Context, pods []string, httpBefore time.Time, reason string) (int, error)
	OpampMarkForgotten(ctx context.Context, before time.Time) (int, error)
	InsertProfile(ctx context.Context, p *chstore.Profile) error // profile.go
}

// ForgetAfter — S1: çevrimdışı satır bu süre görülmezse forgotten olur
// (listede varsayılan gizli; yeniden bağlanan ajan satırı geri açar).
const ForgetAfter = 7 * 24 * time.Hour

// forgetEvery — forgotten taraması süpürücü tik'inden seyrek koşar (7 günlük
// eşik için saatlik çözünürlük yeter; her 10 sn'de FINAL sayımı gereksiz).
const forgetEvery = time.Hour

// Leader — süpürücünün lider kilidi (cache.LeaderHolder).
type Leader interface{ IsLeader() bool }

// Options — ayarlar. Sıfır alanlar Defaults() ile dolar.
type Options struct {
	PodID string // bağlantının sahibi pod (kira anahtarı, satırın pod sütunu)
	DB    string // CH veritabanı adı: kanal ve anahtar ad alanı (ortamlar karışmaz)

	MaxConns    int           // pod başına WS bağlantı tavanı (K2, 5000)
	AcceptRate  float64       // saniyede yeni WS bağlantısı (K2, 50)
	AcceptBurst int           // kova kapasitesi
	DrainSpread time.Duration // SIGTERM'de bağlantıların kapatılma penceresi (K2, 30 sn)

	Heartbeat    time.Duration // S3 önerisi 30 sn; WS sessizlik eşiği 3×
	HTTPPoll     time.Duration // HTTP poll aralığı varsayımı (X1, 30 sn)
	FlushEvery   time.Duration // CH toplu yazım aralığı
	TokenRefresh time.Duration // doğrulayıcı tazeleme (K4, 30 sn)
	LeaseTTL     time.Duration // pod kirası TTL'i (K3, 30 sn)
	LeaseEvery   time.Duration // kira yenileme
	SweepEvery   time.Duration // süpürücü / bekçi aralığı
	ConfigEvery  time.Duration // katman okuma + uzlaştırma (K3: ≤ 60 sn yakınsama)
	ConfigSpread time.Duration // ortam / fleet yayınının ajanlara yayıldığı süre (60 sn); < 0 → yayılma yok
	ProbeWait    time.Duration // aynı UID: eski bağlantının yoklamaya yanıt süresi (claim.go)
	RejectHold   time.Duration // reddedilen WS'nin açık tutulma süresi (yeniden bağlanma döngüsü freni)
}

// Defaults — sıfır alanları tasarım değerleriyle doldurur.
func (o Options) Defaults() Options {
	def := func(d *time.Duration, v time.Duration) {
		if *d <= 0 {
			*d = v
		}
	}
	if o.MaxConns <= 0 {
		o.MaxConns = 5000
	}
	if o.AcceptRate <= 0 {
		o.AcceptRate = 50
	}
	if o.AcceptBurst <= 0 {
		o.AcceptBurst = int(o.AcceptRate)
	}
	if o.DrainSpread < 0 {
		o.DrainSpread = 0
	}
	def(&o.Heartbeat, opamp.DefaultHeartbeat)
	def(&o.HTTPPoll, 30*time.Second)
	def(&o.FlushEvery, 200*time.Millisecond)
	def(&o.TokenRefresh, 30*time.Second)
	def(&o.LeaseTTL, 30*time.Second)
	def(&o.LeaseEvery, 10*time.Second)
	def(&o.SweepEvery, 10*time.Second)
	def(&o.ConfigEvery, 30*time.Second) // 30 + HTTP poll 30 = 60 sn
	if o.ConfigSpread == 0 {
		o.ConfigSpread = time.Minute
	}
	o.ConfigSpread = max(o.ConfigSpread, 0)
	def(&o.ProbeWait, 10*time.Second)
	def(&o.RejectHold, time.Minute)
	return o
}

// Channel — pod'lar arası bildirim kanalı (K3: CH veritabanı adı içerir).
func Channel(db string) string { return "coremetry:" + db + ":opamp" }

// LeaseKey — pod kirası anahtarı (K3).
func LeaseKey(db, pod string) string { return "opamp:" + db + ":pod:" + pod }

// SweeperLockKey — süpürücü lider kilidi; veritabanı adıyla, paylaşılan
// Redis'te iki ortamın süpürücüsü birbirini kilitlemesin.
func SweeperLockKey(db string) string { return "coremetry:lock:opamp-sweeper:" + db }

// notice — kanal mesajı.
type notice struct {
	Kind     string `json:"kind"` // "revoke" | "tokens" | "config" | "claim" | "clone"
	TokenID  string `json:"token_id,omitempty"`
	LayerID  string `json:"layer_id,omitempty"`
	Revision uint32 `json:"rev,omitempty"`

	// claim / clone (claim.go): kimliği alan bağlantı.
	UID    string `json:"uid,omitempty"`
	Proc   string `json:"proc,omitempty"`
	HostID string `json:"host_id,omitempty"`
	Pod    string `json:"pod,omitempty"`
	At     int64  `json:"at,omitempty"` // unix ns
}

// PublishRevoke — token iptalinden SONRA (CH'ye tombstone yazıldıktan sonra)
// çağrılır; her opamp pod'u doğrulayıcısını tazeler ve o token'ın
// bağlantılarını düşürür. 1d'nin token API'si kullanır.
func PublishRevoke(ctx context.Context, c cache.Cache, db, tokenID string) error {
	return publish(ctx, c, db, notice{Kind: "revoke", TokenID: tokenID})
}

// PublishTokens — yeni token yazıldıktan sonra (dilim 1d): her opamp pod'u
// doğrulayıcısını hemen tazeler, yeni token 30 sn'lik tik'i beklemez.
func PublishTokens(ctx context.Context, c cache.Cache, db string) error {
	return publish(ctx, c, db, notice{Kind: "tokens"})
}

// Server — tek pod'un OpAMP sunucusu.
type Server struct {
	opt    Options
	store  Store
	cache  cache.Cache
	leader Leader
	now    func() time.Time

	verifier     *opamp.Verifier
	tokensLoaded atomic.Bool
	gate         *opamp.SchemaGate
	w            *writer
	bucket       *tokenBucket

	handler opampserver.HTTPHandlerFunc
	connCtx opampserver.ConnContext

	mu    sync.Mutex
	conns map[types.Connection]*connState // açık WS bağlantıları
	byUID map[string]*agentState          // bu pod'un sahip olduğu WS ajanları
	http  map[string]*agentState          // bu pod'a son poll eden HTTP ajanları

	rejMu      sync.Mutex
	rejectedAt map[string]time.Time // UID ya da paket → son "rejected" olayı
	refused    refusals             // kapanmış paketlerin geri çevrilen sunucuları

	config   atomic.Pointer[configSnapshot] // yayındaki katmanlar; nil = henüz okunmadı
	waits    configWaits
	profiles chan struct{} // aynı anda okunan profiller (profile.go)

	notices chan notice // Redis'siz süreç içi bildirim (notify.go)

	draining atomic.Bool
	stats    Stats

	lastForget time.Time // yalnız sweepLoop goroutine'i okur/yazar
}

// Stats — yük testi ve selfobs için sayaçlar.
type Stats struct {
	Accepted, RejectedAuth, RejectedBusy, RejectedScope, Duplicates atomic.Int64
	Messages, Disconnects                                           atomic.Int64
}

// New — sunucuyu kurar; Start çağrılana dek bağlantı kabul etmez (token yükü yok).
func New(store Store, c cache.Cache, leader Leader, opt Options) *Server {
	opt = opt.Defaults()
	s := &Server{
		opt: opt, store: store, cache: c, leader: leader, now: time.Now,
		verifier: opamp.NewVerifier(),
		gate:     opamp.NewSchemaGate(store.OpampTablesReady),
		bucket:   newTokenBucket(opt.AcceptRate, opt.AcceptBurst),
		conns:    map[types.Connection]*connState{},
		byUID:    map[string]*agentState{},
		http:     map[string]*agentState{},

		rejectedAt: map[string]time.Time{},
		notices:    make(chan notice, 64),
		profiles:   make(chan struct{}, profileSlots),
		waits:      configWaits{want: map[string]uint32{}, kick: make(chan struct{}, 1)},
	}
	s.w = newWriter(store, opt.FlushEvery)
	srv := opampserver.New(nil)
	h, cc, err := srv.Attach(opampserver.Settings{
		Callbacks: types.Callbacks{OnConnecting: s.onConnecting},
	})
	if err != nil { // Attach bugün hata dönmüyor; dönerse kurulum hatasıdır
		panic("opampsrv: attach: " + err.Error())
	}
	s.handler, s.connCtx = h, cc
	return s
}

// Stats — sayaçlar (salt okunur kullanım).
func (s *Server) Stats() *Stats { return &s.stats }

// WriterStats — CH'ye yazılan satır sayıları.
func (s *Server) WriterStats() (rows, events, errs int64) {
	return s.w.rowsWritten.Load(), s.w.eventsWritten.Load(), s.w.errors.Load()
}

// Handler — `:4320` dinleyicisinin tüm yüzeyi: /v1/opamp (şema kapısı
// arkasında), altında profil alımı ve /livez. Başka yol 404.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle(Path, s.gate.Handler(http.HandlerFunc(s.handler)))
	mux.Handle("POST "+ProfilePath, s.gate.Handler(http.HandlerFunc(s.receiveProfile)))
	mux.HandleFunc("GET /livez", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	return mux
}

// HTTPServer — opamp-go'nun düz HTTP yolu bağlantıyı ConnContext'ten okur.
func (s *Server) HTTPServer(addr string) *http.Server {
	return &http.Server{
		Addr: addr, Handler: s.Handler(), ConnContext: s.connCtx,
		ReadHeaderTimeout: 10 * time.Second,
	}
}

// Start — arka plan döngüleri. ctx bitince döngüler durur; yazıcının son
// boşaltması Shutdown'dadır.
func (s *Server) Start(ctx context.Context) {
	s.joinLocal(ctx)
	go s.localLoop(ctx)
	go s.w.run(ctx)
	go s.leaseLoop(ctx)
	go s.tokenLoop(ctx)
	go s.subscribeLoop(ctx)
	go s.sweepLoop(ctx)
	go s.configLoop(ctx)
}

// Shutdown — yeni bağlantı alınmaz; açık WS bağlantıları DrainSpread'e
// rasgele sırayla yayılarak kapatılır (yeniden bağlanma fırtınası komşu
// pod'lara yayılsın, K2); ardından yazıcı son kez boşaltılır.
func (s *Server) Shutdown(ctx context.Context) {
	s.draining.Store(true)
	s.mu.Lock()
	conns := make([]types.Connection, 0, len(s.conns))
	for c, cs := range s.conns {
		cs.setCloseReason("server_shutdown")
		conns = append(conns, c)
	}
	s.mu.Unlock()
	rand.Shuffle(len(conns), func(i, j int) { conns[i], conns[j] = conns[j], conns[i] })
	var gap time.Duration
	if len(conns) > 0 {
		gap = s.opt.DrainSpread / time.Duration(len(conns))
	}
	for _, c := range conns {
		_ = c.Disconnect()
		if gap > 0 {
			select {
			case <-ctx.Done():
				gap = 0
			case <-time.After(gap):
			}
		}
	}
	s.w.close(ctx)
}

// ─── bağlantı kabulü ───

func retryAfter(sec int) map[string]string {
	return map[string]string{"Retry-After": strconv.Itoa(sec)}
}

func (s *Server) onConnecting(r *http.Request) types.ConnectionResponse {
	if s.draining.Load() {
		return types.ConnectionResponse{HTTPStatusCode: http.StatusServiceUnavailable,
			HTTPResponseHeader: retryAfter(1 + rand.IntN(5))}
	}
	if !s.tokensLoaded.Load() {
		return types.ConnectionResponse{HTTPStatusCode: http.StatusServiceUnavailable,
			HTTPResponseHeader: retryAfter(10)}
	}
	now := s.now()
	info, err := s.verifier.Verify(r.Header.Get("Authorization"), now)
	if err != nil {
		s.stats.RejectedAuth.Add(1)
		return types.ConnectionResponse{HTTPStatusCode: http.StatusUnauthorized,
			HTTPResponseHeader: map[string]string{"WWW-Authenticate": `Bearer realm="coremetry-opamp"`}}
	}
	if info.Closed && r.Header.Get(HeaderInstall) != "" {
		return types.ConnectionResponse{HTTPStatusCode: http.StatusForbidden}
	}
	transport := "ws"
	if r.Header.Get("Content-Type") == "application/x-protobuf" {
		transport = "http"
	}
	if transport == "ws" {
		if info.Closed && !s.refused.allow(info.ID, now) {
			s.stats.RejectedBusy.Add(1)
			return types.ConnectionResponse{HTTPStatusCode: http.StatusServiceUnavailable,
				HTTPResponseHeader: retryAfter(5 + rand.IntN(25))}
		}
		s.mu.Lock()
		n := len(s.conns)
		s.mu.Unlock()
		if n >= s.opt.MaxConns {
			s.stats.RejectedBusy.Add(1)
			return types.ConnectionResponse{HTTPStatusCode: http.StatusServiceUnavailable,
				HTTPResponseHeader: retryAfter(30 + rand.IntN(30))}
		}
		if !s.bucket.allow(now) {
			s.stats.RejectedBusy.Add(1)
			return types.ConnectionResponse{HTTPStatusCode: http.StatusServiceUnavailable,
				HTTPResponseHeader: retryAfter(1 + rand.IntN(5))}
		}
	}
	s.stats.Accepted.Add(1)
	cs := &connState{token: info, transport: transport, proc: headerID(r, HeaderProcess), hostID: headerID(r, HeaderHostID)}
	return types.ConnectionResponse{
		Accept: true,
		ConnectionCallbacks: types.ConnectionCallbacks{
			OnConnected: func(_ context.Context, c types.Connection) {
				if cs.transport == "ws" {
					s.mu.Lock()
					s.conns[c] = cs
					s.mu.Unlock()
				}
			},
			OnMessage: func(ctx context.Context, c types.Connection, m *protobufs.AgentToServer) *protobufs.ServerToAgent {
				return s.onMessage(ctx, cs, c, m)
			},
			OnConnectionClose: func(c types.Connection) {
				if cs.transport == "ws" {
					s.onClose(cs, c)
				}
			},
		},
	}
}

// ─── döngüler ───

func (s *Server) leaseLoop(ctx context.Context) {
	t := time.NewTicker(s.opt.LeaseEvery)
	defer t.Stop()
	for {
		if err := s.cache.Set(ctx, LeaseKey(s.opt.DB, s.opt.PodID), []byte("1"), s.opt.LeaseTTL); err != nil && ctx.Err() == nil {
			log.Printf("[opamp] pod kirası yazılamadı: %v", err)
		}
		select {
		case <-ctx.Done():
			// Düzenli kapanışta kira hemen düşer: süpürücü beklemez.
			dctx, cancel := context.WithTimeout(context.Background(), time.Second)
			_ = s.cache.Del(dctx, LeaseKey(s.opt.DB, s.opt.PodID))
			cancel()
			return
		case <-t.C:
		}
	}
}

// tokenLoop — ilk yükte önce bu pod adıyla kalmış eski satırları çevrimdışı
// yapar (aynı adla yeniden başlayan süreç), sonra bağlantı kabulünü açar.
func (s *Server) tokenLoop(ctx context.Context) {
	for {
		wait := s.opt.TokenRefresh
		if !s.tokensLoaded.Load() {
			wait = 2 * time.Second
			if s.gate.Ready(ctx) && s.refreshTokens(ctx) == nil {
				if _, err := s.store.OpampMarkOffline(ctx, []string{s.opt.PodID}, time.Time{}, "pod_restart"); err != nil {
					log.Printf("[opamp] eski pod satırları kapatılamadı: %v", err)
				}
				s.tokensLoaded.Store(true)
				log.Printf("[opamp] token'lar yüklendi, bağlantı kabulü açık (pod=%s)", s.opt.PodID)
				wait = s.opt.TokenRefresh
			}
		} else if err := s.refreshTokens(ctx); err != nil && ctx.Err() == nil {
			log.Printf("[opamp] token tazeleme: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func (s *Server) refreshTokens(ctx context.Context) error {
	toks, err := s.store.ActiveOpampTokens(ctx)
	if err != nil {
		return err
	}
	recs := make([]opamp.TokenRecord, 0, len(toks))
	for _, t := range toks {
		recs = append(recs, opamp.TokenRecord{ID: t.ID, Name: t.Name, Hash: t.TokenHash,
			ScopeEnv: t.ScopeEnv, ScopeFleet: t.ScopeFleet, ExpiresAt: t.ExpiresAt, Revoked: t.Revoked})
	}
	s.verifier.Load(recs)
	s.enforceTokens()
	return nil
}

// enforceTokens — geçerliliğini yitirmiş token'la açık bağlantıları düşürür.
// Kapanmış paketin eklenmiş sunucuları kalır.
func (s *Server) enforceTokens() {
	now := s.now()
	var drop []types.Connection
	var httpGone []*agentState
	s.mu.Lock()
	for c, cs := range s.conns {
		if !s.verifier.Active(cs.token.ID, now) {
			cs.setCloseReason("token_revoked")
			drop = append(drop, c)
		} else if cs.agentRef() == nil && s.verifier.Closed(cs.token.ID, now) {
			// Hiç mesaj göndermemiş bağlantı: kapanmış pakette yer tutmasın.
			cs.setCloseReason("package_closed")
			drop = append(drop, c)
			s.refused.note(cs.token.ID, now)
		}
	}
	for uid, a := range s.http {
		if !s.verifier.Active(a.tokenID(), now) {
			delete(s.http, uid)
			httpGone = append(httpGone, a)
		}
	}
	s.mu.Unlock()
	for _, c := range drop {
		_ = c.Disconnect()
	}
	for _, a := range httpGone {
		s.markClosed(a, "token_revoked", now)
	}
}

// sweepLoop — her pod: WS sessizlik bekçisi ve HTTP durum budaması. Lider:
// kirası düşen pod'ların WS ajanları ve sessiz HTTP ajanları çevrimdışı.
func (s *Server) sweepLoop(ctx context.Context) {
	t := time.NewTicker(s.opt.SweepEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		s.watchdog()
		if s.leader != nil && s.leader.IsLeader() && s.gate.Ready(ctx) {
			if err := s.sweep(ctx); err != nil && ctx.Err() == nil {
				log.Printf("[opamp] süpürücü: %v", err)
			}
		}
	}
}

// watchdog — heartbeat bildiren WS ajanı 3×heartbeat sessiz kaldıysa
// bağlantı yarı açık sayılır ve kapatılır; 10 dk poll etmeyen HTTP ajanının
// pod-yerel durumu bırakılır.
func (s *Server) watchdog() {
	now := s.now()
	var drop []types.Connection
	s.mu.Lock()
	for c, cs := range s.conns {
		a := cs.agentRef()
		if a == nil {
			continue
		}
		if a.silentFor(now) > 3*s.opt.Heartbeat && a.reportsHeartbeat() {
			cs.setCloseReason("heartbeat_timeout")
			drop = append(drop, c)
		}
	}
	for uid, a := range s.http {
		if a.silentFor(now) > 10*time.Minute {
			delete(s.http, uid)
		}
	}
	s.mu.Unlock()
	for _, c := range drop {
		_ = c.Disconnect()
	}
}

// sweep — lider işi (K3).
func (s *Server) sweep(ctx context.Context) error {
	pods, err := s.store.OpampConnectedPods(ctx)
	if err != nil {
		return err
	}
	dead, err := s.deadPods(ctx, pods)
	if err != nil {
		return err
	}
	if len(dead) > 0 {
		n, err := s.store.OpampMarkOffline(ctx, dead, time.Time{}, "pod_lease_expired")
		if err != nil {
			return err
		}
		if n > 0 {
			log.Printf("[opamp] süpürücü: kirası düşen %d pod, %d ajan çevrimdışı", len(dead), n)
		}
	}
	// HTTP: last_seen 5 dk'lık kovayla yazılır (K5) → eşik kova + 3×poll.
	before := s.now().Add(-lastSeenBucket - 3*s.opt.HTTPPoll)
	if _, err = s.store.OpampMarkOffline(ctx, nil, before, "http_poll_timeout"); err != nil {
		return err
	}
	return s.forget(ctx)
}

// forget — S1 (dilim 1d): 7 gündür görülmeyen bağlantısız satırlar
// forgotten. Saatte bir; hata olursa bir sonraki tik yeniden dener.
func (s *Server) forget(ctx context.Context) error {
	now := s.now()
	if !s.lastForget.IsZero() && now.Sub(s.lastForget) < forgetEvery {
		return nil
	}
	n, err := s.store.OpampMarkForgotten(ctx, now.Add(-ForgetAfter))
	if err != nil {
		return err
	}
	s.lastForget = now
	if n > 0 {
		log.Printf("[opamp] süpürücü: %d ajan %s görülmedi, forgotten", n, ForgetAfter)
	}
	return nil
}

// deadPods — kirası olmayan pod'lar. Kendi pod'umuz her zaman canlıdır
// (Redis'siz tek pod'da Noop MGet hep boş döner).
func (s *Server) deadPods(ctx context.Context, pods []string) ([]string, error) {
	var others []string
	for _, p := range pods {
		if p != s.opt.PodID {
			others = append(others, p)
		}
	}
	if len(others) == 0 {
		return nil, nil
	}
	keys := make([]string, len(others))
	for i, p := range others {
		keys[i] = LeaseKey(s.opt.DB, p)
	}
	vals, err := s.cache.MGet(ctx, keys)
	if err != nil {
		return nil, err
	}
	var dead []string
	for i, p := range others {
		if i >= len(vals) || vals[i] == nil {
			dead = append(dead, p)
		}
	}
	return dead, nil
}

// ─── token kovası ───

type tokenBucket struct {
	mu     sync.Mutex
	rate   float64
	burst  float64
	tokens float64
	last   time.Time
}

func newTokenBucket(rate float64, burst int) *tokenBucket {
	return &tokenBucket{rate: rate, burst: float64(burst), tokens: float64(burst)}
}

func (b *tokenBucket) allow(now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.last.IsZero() {
		b.tokens += now.Sub(b.last).Seconds() * b.rate
		if b.tokens > b.burst {
			b.tokens = b.burst
		}
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}
