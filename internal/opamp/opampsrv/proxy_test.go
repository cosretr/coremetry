package opampsrv

import (
	"encoding/hex"
	"io"
	"net"
	"sync"
	"testing"

	"github.com/open-telemetry/opamp-go/protobufs"
)

// cutProxy — ajan ile sunucu arasındaki aracı (NetScaler, OpenShift Route).
// cut yalnız ajan tarafını kapatır: sunucu kopmayı fark etmez, eski bağlantısı
// açık görünür (prod'daki sessiz kopma).
type cutProxy struct {
	ln     net.Listener
	target string

	mu    sync.Mutex
	pairs []proxyPair
}

type proxyPair struct{ agent, server net.Conn }

func newCutProxy(t *testing.T, target string) *cutProxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &cutProxy{ln: ln, target: target}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			s, err := net.Dial("tcp", target)
			if err != nil {
				_ = c.Close()
				continue
			}
			p.mu.Lock()
			p.pairs = append(p.pairs, proxyPair{c, s})
			p.mu.Unlock()
			go func() { _, _ = io.Copy(s, c) }()                                    // ajan → sunucu; ajan gidince sunucu tarafı AÇIK kalır
			go func() { _, _ = io.Copy(&dropAfterError{w: c}, s); _ = c.Close() }() // sunucu → ajan
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		p.mu.Lock()
		defer p.mu.Unlock()
		for _, x := range p.pairs {
			_ = x.agent.Close()
			_ = x.server.Close()
		}
	})
	return p
}

func (p *cutProxy) url() string { return "http://" + p.ln.Addr().String() }

// cut — şu an açık bağlantıların ajan tarafı kapanır.
func (p *cutProxy) cut() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, x := range p.pairs {
		_ = x.agent.Close()
	}
}

// kill — cut + yeni bağlantı da alınmaz (süreç / makine öldü, sunucu bilmiyor).
func (p *cutProxy) kill() {
	_ = p.ln.Close()
	p.cut()
}

// dropAfterError — ajan gittikten sonra sunucunun yazdıkları yutulur (TCP
// sunucuya hata dönmez).
type dropAfterError struct {
	w    io.Writer
	dead bool
}

func (d *dropAfterError) Write(b []byte) (int, error) {
	if !d.dead {
		if _, err := d.w.Write(b); err != nil {
			d.dead = true
		}
	}
	return len(b), nil
}

// appliedStatus — ajanın diskteki son durumu (yeniden başlayan süreç, klon).
func appliedStatus(hash string) *protobufs.RemoteConfigStatus {
	raw, _ := hex.DecodeString(hash)
	return &protobufs.RemoteConfigStatus{LastRemoteConfigHash: raw, Status: protobufs.RemoteConfigStatuses_RemoteConfigStatuses_APPLIED}
}
