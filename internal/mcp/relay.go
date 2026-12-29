package mcp

// relay.go — eski HTTP+SSE yolunun çok pod'lu hali (operatör 2026-12-29: MCP
// istemcisi ara ara "HTTP 404: unknown session" alıyordu). SSE akışı onu açan
// pod'da durur, istemcinin POST'u başka pod'a düşebilir. O pod isteği kendisi
// çalıştırır, yanıtı akışın sahibine Redis pub/sub ile yollar. Redis yoksa tek
// pod varsayılır ve davranış eskisi gibidir.
//
// Oturum kimliği tahmin edilemez (128 bit) ve POST kendi kimliğiyle yetkilenir;
// başka pod'da çalışması yetkiyi değiştirmez. notifications/cancelled başka
// pod'a düşerse isteği bulamaz ve yok sayılır (cancel.go: spec izin verir).

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"time"
)

// Relay — cache.Cache'in kullanılan kısmı.
type Relay interface {
	Get(ctx context.Context, key string) ([]byte, bool, error)
	Set(ctx context.Context, key string, value []byte, ttl time.Duration) error
	Del(ctx context.Context, key string) error
	Publish(ctx context.Context, channel string, msg []byte) error
	Subscribe(ctx context.Context, channel string) (<-chan []byte, error)
}

const (
	sessionKeyPrefix  = "mcp:session:"     // akış açık mı
	sessionChanPrefix = "mcp:session-out:" // akışa giden yanıtlar
	// sessionKeyTTL — kalp atışı (15 sn) tazeler; pod ölünce oturum bu sürede düşer.
	sessionKeyTTL = time.Minute
	relayTimeout  = 2 * time.Second
)

// SetRelay — sunucu istek almadan önce bir kez çağrılır.
func (s *Server) SetRelay(r Relay) { s.relay = r }

// relayOpen, akışın ömrü boyunca başka pod'lardan gelecek yanıtları dinler.
// nil kanal = yalnız bu pod.
func (s *Server) relayOpen(ctx context.Context, id string) <-chan []byte {
	if s.relay == nil {
		return nil
	}
	in, err := s.relay.Subscribe(ctx, sessionChanPrefix+id)
	if err != nil {
		log.Printf("[mcp] session=%s yalnız bu pod'da: %v", id, err)
		return nil
	}
	s.relayTouch(ctx, id)
	return in
}

func (s *Server) relayTouch(ctx context.Context, id string) {
	ctx, cancel := context.WithTimeout(ctx, relayTimeout)
	defer cancel()
	if err := s.relay.Set(ctx, sessionKeyPrefix+id, []byte("1"), sessionKeyTTL); err != nil {
		log.Printf("[mcp] session=%s kaydedilemedi: %v", id, err)
	}
}

func (s *Server) relayClose(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), relayTimeout)
	defer cancel()
	_ = s.relay.Del(ctx, sessionKeyPrefix+id) // TTL nasılsa düşürür
}

// relayKnows — akış başka bir pod'da açık mı.
func (s *Server) relayKnows(ctx context.Context, id string) bool {
	if s.relay == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, relayTimeout)
	defer cancel()
	_, ok, err := s.relay.Get(ctx, sessionKeyPrefix+id)
	if err != nil {
		log.Printf("[mcp] session=%s sorulamadı: %v", id, err)
	}
	return ok && err == nil
}

// handleRemote — akışı başka pod'da olan isteği burada çalıştırır.
func (s *Server) handleRemote(w http.ResponseWriter, r *http.Request, id string, req *Request) {
	sess := &session{id: id}
	if req.IsNotification() {
		s.dispatchNotification(r.Context(), sess, req)
		w.WriteHeader(http.StatusAccepted)
		return
	}
	raw, err := json.Marshal(s.dispatch(r.Context(), sess, req))
	if err != nil {
		log.Printf("[mcp] marshal response: %v", err)
		http.Error(w, "internal encode error", http.StatusInternalServerError)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), relayTimeout)
	defer cancel()
	if err := s.relay.Publish(ctx, sessionChanPrefix+id, raw); err != nil {
		log.Printf("[mcp] session=%s yanıt iletilemedi (%s): %v", id, req.Method, err)
		http.Error(w, "response could not be delivered", http.StatusBadGateway)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}
