package opampsrv

import (
	"context"
	"crypto/sha256"
	"log"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/open-telemetry/opamp-go/protobufs"
	"github.com/open-telemetry/opamp-go/server/types"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/opamp"
)

// claim.go — S1: bir instance UID'nin sahibi hangi bağlantı. Karar tablosu
// docs/agent/opamp-server-design.md S1'dedir; buradaki judge onun kodudur.
//
// Aradaki aracı (NetScaler, OpenShift Route) bağlantıyı sessizce düşürebilir:
// sunucu eski bağlantıyı açık görürken aynı ajan yeniden bağlanır. Ajan bu
// yüzden her isteğe süreç kimliğini ve makine kimliğini başlık olarak koyar;
// ilk mesajda description bulunmayabilir (opamp-go aynı oturumda yeniden
// bağlanınca boş mesaj yollar), başlık ise iki taşımada da karardan önce gelir.

const (
	// HeaderProcess — ajan sürecinin rasgele kimliği (süreç ömrü boyunca sabit).
	HeaderProcess = "Coremetry-Agent-Process"
	// HeaderHostID — S2 host.id (Windows: MachineGuid).
	HeaderHostID = "Coremetry-Host-Id"

	// maxTakeovers — aynı süreç kimliği takeoverWindow'dan sık aralıklarla
	// bu kadar kez üst üste devralırsa eski bağlantı yoklanır: çalışırken
	// (bellekle) kopyalanan iki makine sonsuza dek birbirini düşürmesin.
	maxTakeovers   = 3
	takeoverWindow = 2 * time.Minute
)

// headerID — başlık değeri; aşırı uzun değer yok sayılır (kimlik yok gibi).
func headerID(r *http.Request, name string) string {
	if v := r.Header.Get(name); len(v) <= 128 {
		return v
	}
	return ""
}

type verdict int

const (
	verdictTake  verdict = iota // yeni bağlantı kimliği devralır
	verdictClone                // başka makine / süreç: yeni UID
	verdictProbe                // belirsiz: eski bağlantı yoklanır
)

// judge — aynı UID'yi isteyen (proc, hostID), kimliğin WS sahibi o'ya karşı.
func (s *Server) judge(proc, hostID string, o *agentState, now time.Time) verdict {
	o.mu.Lock()
	left, last, oHost := o.left, o.lastMsg, o.hostID
	if oHost == "" {
		oHost = o.row.HostID
	}
	o.mu.Unlock()
	switch {
	case left, !last.IsZero() && now.Sub(last) > s.opt.Heartbeat:
		return verdictTake // vedalaştı ya da yarı açık
	case proc != "" && proc == o.proc:
		if o.takeovers < maxTakeovers {
			return verdictTake
		}
		return verdictProbe
	case hostID != "" && oHost != "" && hostID != oHost:
		return verdictClone
	}
	// Kimlik bildirmeyen istemci de buraya düşer (v0.10.2698–2700 ajanı, düz
	// Collector): eski bağlantı yaşıyorsa klondur, yaşamıyorsa kendi sessizce
	// kopmuş bağlantısıdır.
	return verdictProbe
}

// probe — eski bağlantıdan tam durum ister; ProbeWait içinde yanıt gelirse
// karşı taraf yaşıyordur. Çağıran kilit tutmaz.
func (s *Server) probe(o *agentState) bool {
	before := o.messages()
	go func() {
		_ = o.conn.Send(context.Background(), &protobufs.ServerToAgent{InstanceUid: uidBytes(o.uid), Capabilities: serverCaps,
			Flags: uint64(protobufs.ServerToAgentFlags_ServerToAgentFlags_ReportFullState)})
	}()
	t := time.NewTicker(20 * time.Millisecond)
	defer t.Stop()
	end := time.After(s.opt.ProbeWait)
	for {
		select {
		case <-end:
			return false
		case <-t.C:
		}
		if o.messages() > before {
			return true
		}
		s.mu.Lock()
		owner := s.byUID[o.uid] == o
		s.mu.Unlock()
		if !owner {
			return false // bu arada kapandı ya da devredildi
		}
	}
}

// retireLocked — s.mu tutulurken: o artık kimliğin sahibi değildir. Geç gelen
// mesajı ve geç kapanışı satıra dokunmaz. Dönen satır yenisine taşınır (CH'ye
// henüz yazılmamış değişiklikler kaybolmasın).
func (s *Server) retireLocked(o *agentState) (row chstore.OpampAgentRow, loaded bool) {
	if s.byUID[o.uid] == o {
		delete(s.byUID, o.uid)
	}
	if s.http[o.uid] == o {
		delete(s.http, o.uid)
	}
	o.mu.Lock()
	o.gone = true
	row, loaded = o.row, o.loaded
	o.mu.Unlock()
	if o.conn != nil {
		go func() { _ = o.conn.Disconnect() }()
	}
	return row, loaded
}

// successorLocked — s.mu tutulurken: o'nun yerine geçen durum; o nil olabilir.
func (s *Server) successorLocked(cs *connState, c types.Connection, key string, o *agentState, now time.Time) *agentState {
	a := &agentState{uid: key, proc: cs.proc, hostID: cs.hostID, claimedAt: now}
	if cs.transport == "ws" {
		a.conn = c
	}
	if o == nil {
		return a
	}
	if cs.proc != "" && cs.proc == o.proc && now.Sub(o.claimedAt) < takeoverWindow {
		a.takeovers = o.takeovers + 1
	}
	a.row, a.loaded = s.retireLocked(o)
	a.carried = a.loaded && a.row.Connected
	return a
}

type claimed int

const (
	claimOwned claimed = iota
	claimClone         // yeni UID verilmeli
	claimStale         // bu bağlantı kimliği devretti: mesaj işlenmez
)

// claimWS — WS bağlantısının kimliğini bağlar. Belirsiz durumda en çok
// ProbeWait bekler (yalnız bu bağlantının okuma goroutine'i).
func (s *Server) claimWS(cs *connState, c types.Connection, key string) (*agentState, claimed) {
	var dead *agentState // yoklamaya yanıt vermeyen sahip
	for {
		now := s.now()
		s.mu.Lock()
		cur := cs.agentRef()
		if cur != nil && cur.uid == key {
			owner := s.byUID[key] == cur
			s.mu.Unlock()
			if !owner {
				return nil, claimStale
			}
			return cur, claimOwned
		}
		other := s.byUID[key]
		if other != nil && other != dead {
			switch s.judge(cs.proc, cs.hostID, other, now) {
			case verdictClone:
				s.mu.Unlock()
				return nil, claimClone
			case verdictProbe:
				s.mu.Unlock()
				if s.probe(other) {
					return nil, claimClone
				}
				dead = other
				continue
			}
		}
		if cur != nil && s.byUID[cur.uid] == cur {
			// Ajan aynı bağlantıda kimlik değiştirdi (ör. new_instance_uid sonrası).
			delete(s.byUID, cur.uid)
			go s.markClosed(cur, "uid_changed", now)
		}
		if other == nil {
			other = s.http[key] // HTTP'den WebSocket'e dönen ajan
		} else if h := s.http[key]; h != nil {
			s.retireLocked(h)
		}
		a := s.successorLocked(cs, c, key, other, now)
		s.byUID[key] = a
		cs.mu.Lock()
		cs.agent = a
		cs.mu.Unlock()
		s.mu.Unlock()
		return a, claimOwned
	}
}

// claimHTTP — HTTP isteğinin durumunu bulur. WS'ten HTTP'ye inen ajan eski WS
// bağlantısını devralır. HTTP sahibi yoklanamaz; iki süreç sırayla sorarsa
// (A, B, A) ikisi de yaşıyordur ve sonra gelen yeni UID alır.
func (s *Server) claimHTTP(cs *connState, key string) (*agentState, claimed) {
	var dead *agentState
	for {
		now := s.now()
		s.mu.Lock()
		ws, v := s.byUID[key], verdictTake
		if ws != nil && ws != dead {
			v = s.judge(cs.proc, cs.hostID, ws, now)
		}
		// Kimlik bildirmeyen istemci yalnız ölü WS'in yerini alır; yaşayanla
		// karşılaştırılmaz (ayrı bir HTTP kaydı olarak kalır).
		if ws != nil && (cs.proc != "" || v == verdictTake) {
			switch v {
			case verdictClone:
				s.mu.Unlock()
				return nil, claimClone
			case verdictProbe:
				s.mu.Unlock()
				if s.probe(ws) {
					return nil, claimClone
				}
				dead = ws
				continue
			}
			s.http[key] = s.successorLocked(cs, nil, key, ws, now)
		}
		a := s.http[key]
		if a == nil {
			a = s.successorLocked(cs, nil, key, nil, now)
			s.http[key] = a
		}
		clone := s.httpCloneLocked(cs, a, now)
		s.mu.Unlock()
		if clone {
			return nil, claimClone
		}
		return a, claimOwned
	}
}

// httpCloneLocked — s.mu tutulurken: HTTP sahibi a'ya karşı cs klon mu.
func (s *Server) httpCloneLocked(cs *connState, a *agentState, now time.Time) bool {
	switch {
	case cs.proc == "" || cs.proc == a.proc:
		return false
	case cs.proc == a.cloneProc:
		return true
	case a.proc == "":
		a.proc, a.hostID = cs.proc, cs.hostID
		return false
	case cs.hostID != "" && a.hostID != "" && cs.hostID != a.hostID && a.silentFor(now) <= 2*s.opt.HTTPPoll:
		return true
	case cs.proc == a.prevProc:
		a.cloneProc, a.prevProc = a.proc, ""
	default: // süreç yeniden başladı
		a.prevProc = a.proc
		a.mu.Lock()
		a.sentHash, a.sends = "", 0
		a.mu.Unlock()
	}
	a.proc, a.hostID = cs.proc, cs.hostID
	// Satır öbür sürecin (klon olabilir) description'ını taşıyor olabilir ve
	// HTTP ajanı yalnız değişeni yollar: tam durum yeniden istenir.
	a.mu.Lock()
	a.registered = false
	a.mu.Unlock()
	return false
}

// cloneReply — klona yeni UID. Eski UID'nin host katmanı kapatma içeriyorsa
// önce yeni UID'ye kopyalanır; kopyalanamazsa UID de verilmez (ajan sonraki
// heartbeat'te yeniden dener): kapalı Collector sessizce açılmaz.
func (s *Server) cloneReply(ctx context.Context, key, proc string, now time.Time) *protobufs.ServerToAgent {
	resp := &protobufs.ServerToAgent{InstanceUid: uidBytes(key), Capabilities: serverCaps}
	next := cloneUID(key, proc)
	inherited, err := s.inheritHostOff(ctx, key, next.String(), now)
	if err != nil {
		log.Printf("[opamp] %s klonuna yeni kimlik verilmedi, host katmanı taşınamadı: %v", key, err)
		return resp
	}
	s.stats.Duplicates.Add(1)
	s.w.event(chstore.OpampAgentEvent{Time: now, InstanceUID: key, Kind: "duplicate_uid", Pod: s.opt.PodID,
		DetailJSON: detail(map[string]any{"new_instance_uid": next.String(), "host_layer_copied": inherited})})
	resp.AgentIdentification = &protobufs.AgentIdentification{NewInstanceUid: next[:]}
	return resp
}

// cloneUID — klonun yeni UID'si (UUIDv7 biçimi). Süreç kimliği biliniyorsa
// belirlenimlidir: yanıt kaybolup ajan yeniden sorarsa aynı UID'yi alır, her
// denemede yeni kimlik ve yeni host katmanı birikmez.
func cloneUID(key, proc string) uuid.UUID {
	old, err := opamp.ParseInstanceUIDText(key)
	if proc == "" || err != nil {
		u, _ := uuid.NewV7()
		return u
	}
	h := sha256.Sum256([]byte(key + "\x00" + proc))
	var u uuid.UUID
	copy(u[:], h[:])
	copy(u[:6], old[:6]) // zaman damgası bölümü
	u[6] = 0x70 | u[6]&0x0f
	u[8] = 0x80 | u[8]&0x3f
	return u
}

// ─── pod'lar arası ───

// announceClaim — ajan burada kaydoldu ama satırı başka pod'da WS ile bağlı
// görünüyor: o pod eski bağlantısını bıraksın (ya da klonu bildirsin). Bildirim
// kaybolursa eski pod'un geç kapanışı writer.closing'de elenir.
func (s *Server) announceClaim(a *agentState, now time.Time) {
	n := notice{Kind: "claim", UID: a.uid, Proc: a.proc, HostID: a.hostID, Pod: s.opt.PodID, At: now.UnixNano()}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := publish(ctx, s.cache, s.opt.DB, n); err != nil {
			log.Printf("[opamp] %s devralma bildirimi: %v", n.UID, err)
		}
	}()
}

// remoteClaim — başka pod'daki bağlantı bu pod'un sahip olduğu UID'yi aldı.
func (s *Server) remoteClaim(ctx context.Context, n notice) {
	if n.Pod == s.opt.PodID || n.Proc == "" {
		return
	}
	s.mu.Lock()
	o := s.byUID[n.UID]
	s.mu.Unlock()
	if o == nil || o.claimedAt.UnixNano() > n.At {
		return
	}
	v := s.judge(n.Proc, n.HostID, o, s.now())
	if v == verdictProbe && s.probe(o) {
		v = verdictClone
	}
	if v != verdictClone {
		s.mu.Lock()
		if s.byUID[n.UID] == o {
			s.retireLocked(o)
		}
		s.mu.Unlock()
		return
	}
	o.mu.Lock()
	if o.registered && !o.gone {
		s.w.row(o.row) // satır yeniden bu pod'u göstersin
	}
	o.mu.Unlock()
	if err := publish(ctx, s.cache, s.opt.DB, notice{Kind: "clone", UID: n.UID, Proc: n.Proc, Pod: n.Pod}); err != nil {
		log.Printf("[opamp] %s klon bildirimi: %v", n.UID, err)
	}
}

// remoteClone — eski pod'daki sahip yaşıyor: buradaki süreç klondur.
func (s *Server) remoteClone(ctx context.Context, n notice) {
	if n.Pod != s.opt.PodID || n.Proc == "" {
		return
	}
	s.mu.Lock()
	if h := s.http[n.UID]; h != nil && h.proc == n.Proc {
		h.cloneProc, h.proc = n.Proc, "" // sonraki poll'unda yeni UID alır
	}
	o := s.byUID[n.UID]
	s.mu.Unlock()
	if o == nil || o.proc != n.Proc {
		return
	}
	resp := s.cloneReply(ctx, n.UID, n.Proc, s.now())
	if resp.AgentIdentification == nil {
		return
	}
	_ = o.conn.Send(ctx, resp)
	// Bundan sonra bu bağlantı eski UID'nin satırına yazmaz; ajan yeni UID ile
	// kendisi yeniden bağlanır.
	s.mu.Lock()
	if s.byUID[n.UID] == o {
		delete(s.byUID, n.UID)
	}
	s.mu.Unlock()
	o.mu.Lock()
	o.gone = true
	o.mu.Unlock()
}
