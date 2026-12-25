package opampsrv

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/open-telemetry/opamp-go/protobufs"
	"github.com/open-telemetry/opamp-go/server/types"

	"github.com/cilcenk/coremetry/internal/cache"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/opamp"
)

// config.go — dilim 2a: remote config (tasarım K3, K6, S4).
//
// Her pod yayındaki katmanları bellekte tutar (configSnapshot) ve ajanın
// istenen konfigini kendisi çözer. Üç tetik: pub/sub "config" bildirimi, 30
// sn'lik uzlaştırma tik'i ve ajanın kendi mesajı. Kayıp bildirim, ölen pod ya
// da Redis'siz kurulum en geç bir tik + bir HTTP poll'da (≤ 60 sn) yakınsar.
// İstenen ile uygulananın karşılaştırması bellekteki satırdandır: satırın tek
// yazarı bu poddur, CH'den ajan satırı okunmaz.
//
// Yalnız opamp.ManagedAgent (windows-agent + iki yetenek) konfig alır;
// Collector'lar gözlenir (operatör kararı 1).

const (
	// resendAfter — yanıtsız ya da başka hash bildiren ajana yeniden gönderim
	// aralığı; maxSends — bağlantı başına aynı hash için tavan (eski konfige
	// dönmüş ajanı sürekli yeniden başlatmamak için).
	resendAfter = time.Minute
	maxSends    = 3
	pushWorkers = 16
	// pushTimeout — opamp-go Send'in yazma süresi yok; okumayan ajan kapatılır.
	pushTimeout = 10 * time.Second
	// configRetries — bildirimdeki revizyon henüz okunmadıysa (replika
	// gecikmesi) 500 ms arayla yeniden okuma.
	configRetries = 10
)

// ConfigStore — katmanların okunduğu yüzey (API de aynı yolu kullanır).
type ConfigStore interface {
	OpampConfigTablesReady(ctx context.Context) (bool, error)
	ListOpampConfigLayers(ctx context.Context, activeOnly bool) ([]chstore.OpampConfigLayer, error)
	LoadOpampBlobs(ctx context.Context, hashes []string) (map[string]string, error)
}

// PublishConfig — katman satırı yazıldıktan SONRA: her opamp pod'u katmanları
// yeniden okur ve bağlı ajanlarına iter.
func PublishConfig(ctx context.Context, c cache.Cache, db, layerID string, revision uint32) error {
	return publish(ctx, c, db, notice{Kind: "config", LayerID: layerID, Revision: revision})
}

// LayerFromRow — CH satırı → çözümleme katmanı.
func LayerFromRow(r chstore.OpampConfigLayer, body string) (opamp.Layer, error) {
	l := opamp.Layer{ID: r.ID, Name: r.Name, Scope: opamp.LayerScope(r.Scope), FileKey: r.FileKey, Body: body}
	if err := json.Unmarshal([]byte(r.SelectorJSON), &l.Selector); err != nil {
		return l, fmt.Errorf("katman %s seçicisi okunamadı: %w", r.ID, err)
	}
	return l, nil
}

// ActiveLayers — yayındaki katmanlar gövdeleriyle. Tek gövde bile eksikse hata:
// eksik katmanla çözülen konfig ajanda sessiz bir geri alma olurdu.
func ActiveLayers(ctx context.Context, st ConfigStore, rows []chstore.OpampConfigLayer) ([]opamp.Layer, error) {
	seen := map[string]bool{}
	var hashes []string
	for _, r := range rows {
		if r.Active && !seen[r.BodyHash] {
			seen[r.BodyHash] = true
			hashes = append(hashes, r.BodyHash)
		}
	}
	bodies, err := st.LoadOpampBlobs(ctx, hashes)
	if err != nil {
		return nil, err
	}
	out := make([]opamp.Layer, 0, len(rows))
	for _, r := range rows {
		if !r.Active {
			continue
		}
		body, ok := bodies[r.BodyHash]
		if !ok {
			return nil, fmt.Errorf("katman %s r%d gövdesi bulunamadı", r.ID, r.Revision)
		}
		l, err := LayerFromRow(r, body)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, nil
}

type configSnapshot struct {
	at     time.Time // okumanın başladığı an
	layers []opamp.Layer
	revs   map[string]uint32
	undone map[string]bool // yayındaki revizyonu geri alma olan katmanlar
}

// configWaits — bildirimle gelen, henüz görülmemiş revizyonlar.
type configWaits struct {
	mu   sync.Mutex
	want map[string]uint32
	kick chan struct{}
}

func (w *configWaits) add(layer string, rev uint32) {
	w.mu.Lock()
	if layer != "" && rev > w.want[layer] {
		w.want[layer] = rev
	}
	w.mu.Unlock()
	select {
	case w.kick <- struct{}{}:
	default:
	}
}

// settle — görülen revizyonları düşürür; giveUp hepsini bırakır (uzlaştırma
// tik'i yakalar). true → hâlâ beklenen var.
func (w *configWaits) settle(snap *configSnapshot, giveUp bool) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	for l, rev := range w.want {
		if giveUp || (snap != nil && snap.revs[l] >= rev) {
			delete(w.want, l)
		}
	}
	return len(w.want) > 0
}

func (s *Server) configLoop(ctx context.Context) {
	t := time.NewTicker(s.opt.ConfigEvery)
	defer t.Stop()
	var retry, due <-chan time.Time
	tries := 0
	for {
		if s.gate.Ready(ctx) {
			if err := s.refreshConfig(ctx); err != nil && ctx.Err() == nil {
				log.Printf("[opamp] konfig katmanları okunamadı, eldeki korunuyor: %v", err)
			}
			due = s.pushConfig(ctx)
		}
		retry = nil
		if s.waits.settle(s.config.Load(), tries >= configRetries) {
			tries++
			retry = time.After(500 * time.Millisecond)
		} else {
			tries = 0
		}
	wait:
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				break wait
			case <-s.waits.kick:
				break wait
			case <-retry:
				break wait
			case <-due: // bekletilen ajanlar; katmanlar yeniden okunmaz
				due = s.pushConfig(ctx)
			}
		}
	}
}

// refreshConfig — hata ya da eksik tabloda eldeki görüntü korunur; hiç
// yüklenmemişse hiçbir ajana konfig gönderilmez.
func (s *Server) refreshConfig(ctx context.Context) error {
	at := time.Now()
	ok, err := s.store.OpampConfigTablesReady(ctx)
	if err != nil || !ok {
		return err
	}
	rows, err := s.store.ListOpampConfigLayers(ctx, false)
	if err != nil {
		return err
	}
	layers, err := ActiveLayers(ctx, s.store, rows)
	if err != nil {
		return err
	}
	snap := &configSnapshot{at: at, layers: layers, revs: make(map[string]uint32, len(rows)), undone: map[string]bool{}}
	for _, r := range rows {
		snap.revs[r.ID] = r.Revision
		if r.Active && r.LastAction == RevisionRollback {
			snap.undone[r.ID] = true
		}
	}
	if old := s.config.Load(); old != nil && at.Sub(old.at) < staleKeep {
		for id, rev := range old.revs {
			if snap.revs[id] < rev {
				return fmt.Errorf("stale read: config layer %s is at revision %d, already saw %d; keeping the newer one", id, snap.revs[id], rev)
			}
		}
	}
	s.config.Store(snap)
	return nil
}

// staleKeep — revizyon yalnız artar; gerisi okunduysa geride kalmış bir
// ClickHouse kopyasından okunmuştur ve kapatılmış sunucuyu yeniden açabilir.
// Bu süre boyunca eldeki korunur, sonra (yedekten dönülmüş olabilir) kabul edilir.
const staleKeep = 10 * time.Minute

// pushConfig — bu pod'daki WS ajanlarını uzlaştırır (HTTP ajanı poll'unda
// alır). Dönen kanal bekletilen ilk ajanın sırası gelince ateşlenir; nil =
// bekleyen yok.
func (s *Server) pushConfig(ctx context.Context) <-chan time.Time {
	if s.config.Load() == nil {
		return nil
	}
	var next time.Time
	type link struct {
		c types.Connection
		a *agentState
	}
	s.mu.Lock()
	links := make([]link, 0, len(s.conns))
	for c, cs := range s.conns {
		if a := cs.agentRef(); a != nil {
			links = append(links, link{c, a})
		}
	}
	s.mu.Unlock()
	sem := make(chan struct{}, pushWorkers)
	var wg sync.WaitGroup
	for _, l := range links {
		l.a.mu.Lock()
		rc, changed := s.offerLocked(l.a, s.now())
		if changed {
			s.w.row(l.a.row)
		}
		if h := l.a.holdUntil; !h.IsZero() && (next.IsZero() || h.Before(next)) {
			next = h
		}
		l.a.mu.Unlock()
		if rc == nil {
			continue
		}
		sem <- struct{}{}
		wg.Add(1)
		go func(l link) {
			defer func() { <-sem; wg.Done() }()
			s.sendConfig(ctx, l.c, l.a, rc)
		}(l)
	}
	wg.Wait()
	if next.IsZero() {
		return nil
	}
	return time.After(max(next.Sub(s.now()), holdTick))
}

func (s *Server) sendConfig(ctx context.Context, c types.Connection, a *agentState, rc *protobufs.AgentRemoteConfig) {
	done := make(chan error, 1)
	go func() {
		done <- c.Send(ctx, &protobufs.ServerToAgent{InstanceUid: uidBytes(a.uid), Capabilities: managedCaps, RemoteConfig: rc})
	}()
	select {
	case err := <-done:
		if err == nil {
			return
		}
	case <-time.After(pushTimeout):
	}
	// Yazılamayan bağlantı kapatılır: ajan yeniden bağlanınca konfigi alır.
	_ = c.Disconnect()
}

// managedCaps — remote config yalnız Coremetry ajanına teklif edilir.
var managedCaps = serverCaps | uint64(protobufs.ServerCapabilities_ServerCapabilities_OffersRemoteConfig)

// staleLocked — a.mu tutulurken: eldeki katman görüntüsü ajanın kaydından eski
// ve ajanın uyguladığından BAŞKA bir konfig mi veriyor? Ajan başka pod'da
// kapatılmış ya da az önce yeni UID almış olabilir; eski görüntü onu yeniden
// açardı. Uyguladığıyla aynıysa okuma istenmez: pod yeniden başlayınca topluca
// bağlanan ajanlar ClickHouse'u yormaz.
func (a *agentState) staleLocked(snap *configSnapshot) bool {
	if a.row.AppliedHash == "" || (snap != nil && !snap.at.Before(a.needConfig)) {
		return false
	}
	if snap == nil {
		return true
	}
	_, hash := opamp.DesiredConfig(snap.layers, opamp.Target{Env: a.row.Env, Fleet: a.row.Fleet, UID: a.uid}, true)
	return hash != a.row.AppliedHash
}

// offerLocked — a.mu tutulurken: istenen konfig değiştiyse satıra işler,
// gönderilmesi gerekiyorsa mesajı döner. changed → satır yazılmalı.
func (s *Server) offerLocked(a *agentState, now time.Time) (rc *protobufs.AgentRemoteConfig, changed bool) {
	snap := s.config.Load()
	if snap == nil || !a.registered || a.rejected || a.gone || a.staleLocked(snap) || !opamp.ManagedAgent(a.row.AgentKind, a.row.Capabilities) {
		return nil, false
	}
	target := opamp.Target{Env: a.row.Env, Fleet: a.row.Fleet, UID: a.uid}
	files, hash := opamp.DesiredConfig(snap.layers, target,
		a.row.DesiredHash != "" || a.row.AppliedHash != "")
	if s.holdLocked(a, files, hash, snap.undoneFor(target), now) || hash == "" {
		return nil, false
	}
	if hash != a.row.DesiredHash {
		a.row.DesiredHash = hash
		s.w.event(chstore.OpampAgentEvent{Time: now, InstanceUID: a.uid, Kind: "config_desired", Pod: s.opt.PodID,
			DetailJSON: detail(map[string]any{"hash": hash, "layers": fileKeys(files)})})
		changed = true
	}
	if a.sentHash != hash {
		a.sentHash, a.sends = hash, 0
	}
	if a.row.AppliedHash == hash || a.sends >= maxSends || (a.sends > 0 && now.Sub(a.sentAt) < resendAfter) {
		return nil, changed
	}
	raw, err := hex.DecodeString(hash)
	if err != nil {
		return nil, changed
	}
	if a.sends == 0 {
		// Ajan yanıtlayana dek "uyguluyor": eski APPLIED yeni istenen hash'le
		// yan yana "geri döndü" gibi görünürdü (S5).
		a.row.ConfigStatus, a.row.ConfigStatusAt = string(opamp.ConfigApplying), now
		changed = true
	}
	a.sends++
	a.sentAt = now
	m := make(map[string]*protobufs.AgentConfigObject, len(files))
	for k, f := range files {
		m[k] = &protobufs.AgentConfigObject{Body: f.Body, ContentType: f.ContentType}
	}
	return &protobufs.AgentRemoteConfig{Config: &protobufs.AgentConfigMap{ConfigMap: m}, ConfigHash: raw}, changed
}

func fileKeys(files map[string]opamp.ConfigFile) string {
	keys := make([]string, 0, len(files))
	for k := range files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return strings.Join(keys, ",")
}
