package opampsrv

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"log"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/open-telemetry/opamp-go/protobufs"
	"github.com/open-telemetry/opamp-go/server/types"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/opamp"
)

// lastSeenBucket — K5: heartbeat yazılmaz; last_seen kova değişince yazılır.
const lastSeenBucket = 5 * time.Minute

// seenBucket — last_seen kovası. Kova sınırı UID'ye göre kaydırılır: ortak
// duvar saati sınırında 5000 ajan aynı heartbeat penceresinde (30 sn) satır
// yazardı (5 dk'da bir ~167 satır/sn patlama); kaydırmayla ~17 satır/sn düzgün.
func seenBucket(uid string, now time.Time) int64 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(uid))
	span := int64(lastSeenBucket / time.Second)
	return (now.Unix() + int64(h.Sum32())%span) / span
}

// connState — tek HTTP isteği ya da tek WS bağlantısı.
type connState struct {
	token     opamp.TokenInfo
	transport string // "ws" | "http"
	proc      string // HeaderProcess; "" = bildirmiyor
	hostID    string // HeaderHostID

	mu          sync.Mutex
	agent       *agentState // WS: bu bağlantıdaki kimlik
	closeReason string
}

func (cs *connState) setCloseReason(r string) {
	cs.mu.Lock()
	if cs.closeReason == "" {
		cs.closeReason = r
	}
	cs.mu.Unlock()
}

// markRejected — bağlantı ilk kez mi reddediliyor (kapanış bir kez kurulur).
func (cs *connState) markRejected() bool {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	first := cs.closeReason != "rejected"
	cs.closeReason = "rejected"
	return first
}

func (cs *connState) agentRef() *agentState {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	return cs.agent
}

// agentState — bir ajanın bellekteki tam satırı; tek yazar bu pod'dur
// (invariant 4). mu mesaj işleme, kapanış ve bekçiyi sıralar.
type agentState struct {
	uid string

	// Kimlik kararı (claim.go). WS'te kurulurken yazılır, sonra değişmez;
	// HTTP'de Server.mu altında değişir.
	conn      types.Connection // WS bağlantısı; HTTP'de nil
	proc      string
	hostID    string
	claimedAt time.Time
	takeovers int    // aynı sürecin üst üste devralma sayısı
	prevProc  string // HTTP: önceki süreç
	cloneProc string // HTTP: klon olduğu anlaşılan süreç

	mu         sync.Mutex
	gone       bool // kimlik başka bağlantıya geçti: satıra yazılmaz
	left       bool // AgentDisconnect geldi
	carried    bool // satır devralınan bağlantıdan geldi, CH'de bağlı görünüyor
	msgs       uint64
	needConfig time.Time // kayıt anı: bundan eski katman görüntüsü ajanın konfigini değiştirmez (staleLocked)
	token      opamp.TokenInfo
	row        chstore.OpampAgentRow
	loaded     bool // CH anahtar okuması yapıldı
	registered bool // bu bağlantıda (HTTP: bu pod'da) kayıtlı
	rejected   bool
	lastMsg    time.Time
	lastBucket int64

	// Remote config gönderimi (bağlantı / pod ömrü; config.go).
	sentHash string
	sentAt   time.Time
	sends    int

	// Kademeli yayılma (rollout.go).
	synced    bool      // bu bağlantıda konfig en az bir kez çözüldü
	hostBody  string    // en son çözülen host katmanı
	undone    string    // en son görülen geri almalar (undoneFor)
	holdUntil time.Time // yeni ayarın bekletildiği an; sıfır = bekleyen yok
}

func (a *agentState) silentFor(now time.Time) time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.lastMsg.IsZero() {
		return 0
	}
	return now.Sub(a.lastMsg)
}

// messages — işlenen mesaj sayısı (vedalaşma hariç); yoklama bununla ölçer.
func (a *agentState) messages() uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.msgs
}

func (a *agentState) reportsHeartbeat() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.registered && a.row.Capabilities&uint64(protobufs.AgentCapabilities_AgentCapabilities_ReportsHeartbeat) != 0
}

func (a *agentState) tokenID() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.token.ID
}

// serverCaps — gözlenen ajana: durum ve efektif konfig kabul edilir; remote
// config teklifi yalnız Coremetry ajanınadır (managedCaps, config.go).
var serverCaps = uint64(protobufs.ServerCapabilities_ServerCapabilities_AcceptsStatus |
	protobufs.ServerCapabilities_ServerCapabilities_AcceptsEffectiveConfig)

func (s *Server) onMessage(ctx context.Context, cs *connState, c types.Connection, m *protobufs.AgentToServer) *protobufs.ServerToAgent {
	s.stats.Messages.Add(1)
	now := s.now()
	uid, err := opamp.ParseInstanceUID(m.GetInstanceUid())
	if err != nil {
		return s.reject(ctx, cs, c, nil, "invalid_instance_uid", err.Error(), now)
	}
	key := uid.String()
	if cs.transport == "http" && s.verifier.Closed(cs.token.ID, now) && !s.known(key) && !s.refused.allow(cs.token.ID, now) {
		s.stats.RejectedBusy.Add(1) // WS'te aynı sınır onConnecting'dedir
		return &protobufs.ServerToAgent{InstanceUid: m.GetInstanceUid(), ErrorResponse: &protobufs.ServerErrorResponse{
			Type: protobufs.ServerErrorResponseType_ServerErrorResponseType_Unavailable, ErrorMessage: "package_closed"}}
	}

	var a *agentState
	var cl claimed
	if cs.transport == "ws" {
		a, cl = s.claimWS(cs, c, key)
	} else {
		a, cl = s.claimHTTP(cs, key)
	}
	now = s.now() // yoklama beklemiş olabilir
	switch cl {
	case claimStale:
		return nil
	case claimClone:
		return s.cloneReply(ctx, key, cs.proc, now)
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.gone {
		return nil
	}
	if m.GetAgentDisconnect() != nil {
		a.left = true
	} else {
		a.left = false
		a.msgs++
	}
	if a.rejected {
		return s.reject(ctx, cs, c, a, "", "", now)
	}
	// HTTP ajanı uzun süre sonra döndüyse (ya da süpürücü kapattıysa) yeniden kayıt.
	if cs.transport == "http" && a.registered && now.Sub(a.lastMsg) > lastSeenBucket+3*s.opt.HTTPPoll {
		a.registered = false
	}
	a.token = cs.token
	a.lastMsg = now
	resp := &protobufs.ServerToAgent{InstanceUid: m.GetInstanceUid(), Capabilities: serverCaps}

	if !a.registered && m.GetAgentDescription() == nil {
		// Bu pod ajanın tam durumunu bilmiyor (HTTP pod atlaması ya da kısmi
		// ilk mesaj): yazmadan önce tam durumu iste.
		resp.Flags |= uint64(protobufs.ServerToAgentFlags_ServerToAgentFlags_ReportFullState)
		return resp
	}
	// Bağlantı kabulünden sonra da kapanmış olabilir: her mesajda sorulur.
	closed := a.row.TokenID != cs.token.ID && s.verifier.Closed(cs.token.ID, now)
	if !a.loaded {
		prior, ok, err := s.store.LoadOpampAgent(ctx, key)
		if err != nil && closed { // kayıtlı mı bilinmiyor: ajan yeniden dener
			return s.reject(ctx, cs, c, a, "package_closed", "", now)
		}
		if err != nil {
			log.Printf("[opamp] %s önceki satır okunamadı: %v", key, err)
			a.row.Health = -1
		} else if ok {
			a.row = prior
			if prior.Connected && prior.Transport == "ws" && prior.Pod != "" && prior.Pod != s.opt.PodID && a.proc != "" {
				s.announceClaim(a, now)
			}
		} else {
			a.row.Health = -1 // henüz rapor yok
		}
		a.loaded = true
	}
	if closed && a.row.TokenID != cs.token.ID {
		s.refused.note(cs.token.ID, now)
		s.stats.RejectedAuth.Add(1)
		return s.reject(ctx, cs, c, a, "package_closed", "kurulum paketinin süresi dolmuş ya da iptal edilmiş", now)
	}

	changed := false
	if d := m.GetAgentDescription(); d != nil {
		mapped, issues := opamp.MapDescription(uid, toDescription(d))
		if opamp.Blocking(issues) {
			s.stats.RejectedScope.Add(1)
			return s.reject(ctx, cs, c, a, "invalid_description", issueCodes(issues), now)
		}
		if err := opamp.CheckScope(cs.token, mapped.Env, mapped.Fleet); err != nil {
			s.stats.RejectedScope.Add(1)
			return s.reject(ctx, cs, c, a, "scope_mismatch", err.Error(), now)
		}
		if mapped.DescriptionJSON != a.row.DescriptionJSON {
			if a.registered || a.row.DescriptionJSON != "" {
				s.w.event(chstore.OpampAgentEvent{Time: now, InstanceUID: key, Kind: "description", Pod: s.opt.PodID,
					DetailJSON: detail(map[string]any{"issues": issueCodes(issues)})})
			}
			applyDescription(&a.row, mapped)
			changed = true
		}
	}
	if caps := m.GetCapabilities(); caps != 0 && caps != a.row.Capabilities {
		a.row.Capabilities = caps
		changed = true
	}
	if h := m.GetHealth(); h != nil {
		healthy := h.GetHealthy()
		col := opamp.HealthColumn(&healthy)
		if hj, err := protojson.Marshal(h); err == nil {
			// Veri akışı değişince hemen yazılır: "Sunucu ekle" bunu bekler.
			changed = changed || opamp.ParseDelivery(string(hj)).State != opamp.ParseDelivery(a.row.HealthJSON).State
			a.row.HealthJSON = string(hj) // zaman damgaları her raporda değişir; yalnız sonraki yazımla gider
		}
		if col != a.row.Health || h.GetLastError() != a.row.LastError {
			if a.registered || a.row.Health != -1 {
				s.w.event(chstore.OpampAgentEvent{Time: now, InstanceUID: key, Kind: "health", Pod: s.opt.PodID,
					DetailJSON: detail(map[string]any{"healthy": healthy, "last_error": h.GetLastError()})})
			}
			a.row.Health, a.row.LastError = col, h.GetLastError()
			changed = true
		}
	}
	if ec := m.GetEffectiveConfig(); ec != nil {
		if hash := s.effectiveHash(ec); hash != a.row.EffectiveHash {
			a.row.EffectiveHash = hash
			changed = true
		}
	}
	if rcs := m.GetRemoteConfigStatus(); rcs != nil {
		st, applied := configStatus(rcs.GetStatus()), hex.EncodeToString(rcs.GetLastRemoteConfigHash())
		if string(st) != a.row.ConfigStatus || applied != a.row.AppliedHash {
			s.w.event(chstore.OpampAgentEvent{Time: now, InstanceUID: key, Kind: "config_status", Pod: s.opt.PodID,
				DetailJSON: detail(map[string]any{"status": st, "hash": applied, "error": rcs.GetErrorMessage()})})
			a.row.ConfigStatus, a.row.AppliedHash, a.row.ConfigStatusAt = string(st), applied, now
			changed = true
		}
	}

	joined := !a.registered
	if joined {
		a.registered = true
		a.synced = false // yeniden bağlanan ajanın ilk ayarı beklemez
		a.needConfig = time.Now()
		if a.row.FirstSeen.IsZero() || a.row.FirstSeen.Unix() <= 0 {
			a.row.FirstSeen = now
		}
		priorConnected := a.row.Connected
		a.row.InstanceUID = key
		a.row.Connected, a.row.Forgotten = true, false
		a.row.Pod, a.row.Transport, a.row.TokenID = s.opt.PodID, cs.transport, cs.token.ID
		if !priorConnected || cs.transport == "ws" {
			s.w.event(chstore.OpampAgentEvent{Time: now, InstanceUID: key, Kind: "connected", Pod: s.opt.PodID,
				DetailJSON: detail(map[string]any{"transport": cs.transport, "token_id": cs.token.ID, "replaced": a.carried})})
		}
		changed = true
	}
	if m.GetAgentDisconnect() != nil {
		a.row.Connected = false
		a.registered = false
		s.w.event(chstore.OpampAgentEvent{Time: now, InstanceUID: key, Kind: "disconnected", Pod: s.opt.PodID,
			DetailJSON: detail(map[string]any{"reason": "agent_disconnect"})})
		cs.setCloseReason("agent_disconnect_written")
		changed = true
	}
	if b := seenBucket(key, now); b != a.lastBucket {
		a.lastBucket = b
		changed = true
	}
	if a.registered && opamp.ManagedAgent(a.row.AgentKind, a.row.Capabilities) {
		resp.Capabilities = managedCaps
		rc, ch := s.offerLocked(a, now)
		resp.RemoteConfig = rc
		if joined && a.staleLocked(s.config.Load()) {
			s.waits.add("", 0) // döngü hemen yeniden okur ve iter (HTTP: sonraki poll)
		}
		changed = changed || ch
	}
	if changed {
		a.row.LastSeen = now
		s.w.row(a.row)
	}
	return resp
}

// reject — bağlantıyı ServerErrorResponse ile kapatır; satır yazılmaz,
// bağlantı başına tek "rejected" olayı düşer. a kilitli olabilir (çağıran tutar).
func (s *Server) reject(ctx context.Context, cs *connState, c types.Connection, a *agentState, code, msg string, now time.Time) *protobufs.ServerToAgent {
	resp := &protobufs.ServerToAgent{ErrorResponse: &protobufs.ServerErrorResponse{
		Type:         protobufs.ServerErrorResponseType_ServerErrorResponseType_BadRequest,
		ErrorMessage: strings.TrimSpace(code + ": " + msg),
	}}
	if a != nil {
		resp.InstanceUid = uidBytes(a.uid)
		due := a.uid
		if code == "package_closed" && a.row.InstanceUID == "" {
			due = cs.token.ID // satırı olmayan UID uydurma olabilir: paket başına tek olay
		}
		if !a.rejected && code != "" && s.rejectEventDue(due, now) {
			s.w.event(chstore.OpampAgentEvent{Time: now, InstanceUID: a.uid, Kind: "rejected", Pod: s.opt.PodID,
				DetailJSON: detail(map[string]any{"code": code, "error": msg, "token_id": cs.token.ID})})
		}
		if cs.transport == "ws" {
			a.rejected = true
		}
	}
	if cs.transport != "ws" {
		// HTTP durumu burada silinmez (a.mu tutulurken s.mu alınmaz — bekçi
		// ters sırada kilitler); kayıtsız kalır, bekçi 10 dk sonra budar.
		return resp
	}
	// Hemen kapatılırsa opamp-go istemcisi geri çekilmeden yeniden bağlanır
	// (gerçek Collector'da ~10 ms'lik döngü ölçüldü) ve kabul kovasını tüketir.
	// Bağlantı rejectHold boyunca açık tutulur; gelen her mesaja aynı hata.
	if cs.markRejected() {
		_ = c.Send(ctx, resp)
		time.AfterFunc(s.opt.RejectHold, func() { _ = c.Disconnect() })
		return nil
	}
	return resp
}

// onClose — WS bağlantısı kapandı. Kimliğin sahibi bu bağlantıysa satır
// connected=0 ile yazılır ve "disconnected" olayı düşer.
func (s *Server) onClose(cs *connState, c types.Connection) {
	s.stats.Disconnects.Add(1)
	now := s.now()
	a := cs.agentRef()
	s.mu.Lock()
	delete(s.conns, c)
	owner := a != nil && s.byUID[a.uid] == a
	if owner {
		delete(s.byUID, a.uid)
	}
	s.mu.Unlock()
	if !owner {
		return
	}
	cs.mu.Lock()
	reason := cs.closeReason
	cs.mu.Unlock()
	if reason == "" {
		reason = "connection_closed"
	}
	if reason == "agent_disconnect_written" || (reason == "rejected" && !a.carriedRow()) {
		return
	}
	s.markClosed(a, reason, now)
}

func (a *agentState) carriedRow() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.carried
}

// markClosed — kayıtlı ajanın satırını connected=0 yazar. Ajan bu arada başka
// pod'a bağlandıysa yazıcı satırı düşürür (writer.closing).
func (s *Server) markClosed(a *agentState, reason string, now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.gone || (!a.registered && !a.carried) || !a.row.Connected {
		return
	}
	a.registered, a.carried = false, false
	a.row.Connected = false
	a.row.LastSeen = now
	ev := chstore.OpampAgentEvent{Time: now, InstanceUID: a.uid, Kind: "disconnected", Pod: s.opt.PodID,
		DetailJSON: detail(map[string]any{"reason": reason})}
	if reason == "server_shutdown" { // toplu kapanış: bağlantılar canlıydı, denetim gerekmez
		s.w.row(a.row)
		s.w.event(ev)
		return
	}
	s.w.closing(a.row, ev)
}

// effectiveHash — S4 hash'i; gövde içerik adresli tabloya pod başına bir
// kez yazılır (aynı Collector konfigini taşıyan binlerce ajan tek satır).
func (s *Server) effectiveHash(ec *protobufs.EffectiveConfig) string {
	files := map[string]opamp.ConfigFile{}
	for k, f := range ec.GetConfigMap().GetConfigMap() {
		files[k] = opamp.ConfigFile{ContentType: f.GetContentType(), Body: f.GetBody()}
	}
	hash := opamp.ConfigMapHash(files)
	if hash != "" && s.w.blobOnce(hash) {
		body, ct := blobBody(files)
		s.w.blob(chstore.OpampConfigBlob{Hash: hash, ContentType: ct, Body: body})
	}
	return hash
}

// blobBody — tek dosyalı map gövdenin kendisi; çok dosyalı map anahtar
// sırasıyla JSON {key: {content_type, body}}.
func blobBody(files map[string]opamp.ConfigFile) (string, string) {
	if len(files) == 1 {
		for _, f := range files {
			return string(f.Body), f.ContentType
		}
	}
	type file struct {
		ContentType string `json:"content_type"`
		Body        string `json:"body"`
	}
	out := make(map[string]file, len(files))
	for k, f := range files {
		out[k] = file{f.ContentType, string(f.Body)}
	}
	b, _ := json.Marshal(out)
	return string(b), "application/json+configmap"
}

func applyDescription(r *chstore.OpampAgentRow, d opamp.AgentDescriptionRow) {
	r.ServiceName, r.ServiceVersion, r.AgentKind = d.ServiceName, d.ServiceVersion, d.AgentKind
	r.Env, r.Fleet, r.HostName, r.HostID = d.Env, d.Fleet, d.HostName, d.HostID
	r.K8sCluster, r.K8sNamespace, r.K8sPod, r.K8sPodUID = d.K8sCluster, d.K8sNamespace, d.K8sPod, d.K8sPodUID
	r.DescriptionJSON = d.DescriptionJSON
	r.PackagesJSON = ""
	if len(d.Packages) > 0 {
		b, _ := json.Marshal(d.Packages)
		r.PackagesJSON = string(b)
	}
}

func toDescription(d *protobufs.AgentDescription) opamp.Description {
	conv := func(kvs []*protobufs.KeyValue) map[string]string {
		m := make(map[string]string, len(kvs))
		for _, kv := range kvs {
			m[kv.GetKey()] = anyString(kv.GetValue())
		}
		return m
	}
	return opamp.Description{Identifying: conv(d.GetIdentifyingAttributes()), NonIdentifying: conv(d.GetNonIdentifyingAttributes())}
}

// anyString — AnyValue'nun metin hali (öznitelikler olduğu gibi saklanır).
func anyString(v *protobufs.AnyValue) string {
	switch x := v.GetValue().(type) {
	case *protobufs.AnyValue_StringValue:
		return x.StringValue
	case *protobufs.AnyValue_IntValue:
		return strconv.FormatInt(x.IntValue, 10)
	case *protobufs.AnyValue_BoolValue:
		return strconv.FormatBool(x.BoolValue)
	case *protobufs.AnyValue_DoubleValue:
		return strconv.FormatFloat(x.DoubleValue, 'g', -1, 64)
	case nil:
		return ""
	default:
		b, _ := protojson.Marshal(v)
		return string(b)
	}
}

func configStatus(s protobufs.RemoteConfigStatuses) opamp.ConfigStatus {
	switch s {
	case protobufs.RemoteConfigStatuses_RemoteConfigStatuses_APPLIED:
		return opamp.ConfigApplied
	case protobufs.RemoteConfigStatuses_RemoteConfigStatuses_APPLYING:
		return opamp.ConfigApplying
	case protobufs.RemoteConfigStatuses_RemoteConfigStatuses_FAILED:
		return opamp.ConfigFailed
	default:
		return opamp.ConfigUnset
	}
}

func issueCodes(is []opamp.Issue) string {
	out := make([]string, 0, len(is))
	for _, i := range is {
		out = append(out, i.Code+":"+i.Key)
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

func detail(m map[string]any) string {
	b, err := json.Marshal(m)
	if err != nil {
		return fmt.Sprintf(`{"error":%q}`, err.Error())
	}
	return string(b)
}

func uidBytes(s string) []byte {
	u, err := opamp.ParseInstanceUIDText(s)
	if err != nil {
		return nil
	}
	return u[:]
}

// rejectEventDue — reddedilen ajan geri çekilmeyle yeniden bağlanır; olay
// tablosuna anahtar (UID ya da paket) başına 10 dk'da en çok bir "rejected"
// satırı düşer.
func (s *Server) rejectEventDue(uid string, now time.Time) bool {
	s.rejMu.Lock()
	defer s.rejMu.Unlock()
	if last, ok := s.rejectedAt[uid]; ok && now.Sub(last) < rejectEventEvery {
		return false
	}
	if len(s.rejectedAt) >= 20_000 {
		for k, t := range s.rejectedAt {
			if now.Sub(t) >= rejectEventEvery {
				delete(s.rejectedAt, k)
			}
		}
	}
	s.rejectedAt[uid] = now
	return true
}

const rejectEventEvery = 10 * time.Minute
