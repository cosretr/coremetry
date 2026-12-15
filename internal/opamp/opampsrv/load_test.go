//go:build opampload

// Yük üreteci — dilim 1b kabulü (5000 sahte ajan tek pod'da) ve 1c'nin
// rollout ölçümü için. Sunucu AYRI süreçte koşar (ölçüm onun RSS / CPU'su):
//
//	OPAMP_LOAD_URL=ws://localhost:4320/v1/opamp OPAMP_LOAD_TOKEN=cma_… \
//	OPAMP_LOAD_AGENTS=5000 OPAMP_LOAD_HOLD=3m OPAMP_LOAD_ENV=local-dev \
//	go test -tags opampload -run TestOpampLoad -timeout 30m -v ./internal/opamp/opampsrv/
//
// Her ajan opamp-go WS istemcisidir: benzersiz UUIDv7, S2 öznitelikleri,
// sağlık, 30 sn heartbeat, ortak efektif konfig. Bağlanma 503 + Retry-After
// ile frenlenirse istemcinin kendi geri çekilmesi devrededir.
package opampsrv

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/open-telemetry/opamp-go/client"
	ctypes "github.com/open-telemetry/opamp-go/client/types"
	"github.com/open-telemetry/opamp-go/protobufs"
)

func TestOpampLoad(t *testing.T) {
	url, token := os.Getenv("OPAMP_LOAD_URL"), os.Getenv("OPAMP_LOAD_TOKEN")
	if url == "" || token == "" {
		t.Skip("OPAMP_LOAD_URL / OPAMP_LOAD_TOKEN yok")
	}
	n, _ := strconv.Atoi(os.Getenv("OPAMP_LOAD_AGENTS"))
	if n <= 0 {
		n = 5000
	}
	hold, err := time.ParseDuration(os.Getenv("OPAMP_LOAD_HOLD"))
	if err != nil {
		hold = 3 * time.Minute
	}
	env := os.Getenv("OPAMP_LOAD_ENV")
	if env == "" {
		env = "local-dev"
	}
	hb := 30 * time.Second
	effective := &protobufs.EffectiveConfig{ConfigMap: &protobufs.AgentConfigMap{ConfigMap: map[string]*protobufs.AgentConfigObject{
		"": {Body: []byte("receivers:\n  otlp: {}\nexporters:\n  debug: {}\n"), ContentType: "text/yaml"},
	}}}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var connected atomic.Int64
	start := time.Now()
	clients := make([]client.OpAMPClient, 0, n)
	for i := 0; i < n; i++ {
		uid, _ := uuid.NewV7()
		c := client.NewWebSocket(nil)
		d := agentDescription(uid, env)
		for _, kvp := range d.NonIdentifyingAttributes {
			if kvp.Key == "host.name" {
				kvp.Value = &protobufs.AnyValue{Value: &protobufs.AnyValue_StringValue{StringValue: fmt.Sprintf("load-host-%05d", i)}}
			}
			if kvp.Key == "host.id" {
				kvp.Value = &protobufs.AnyValue{Value: &protobufs.AnyValue_StringValue{StringValue: fmt.Sprintf("load-hid-%05d", i)}}
			}
		}
		if err := c.SetAgentDescription(d); err != nil {
			t.Fatal(err)
		}
		_ = c.SetHealth(&protobufs.ComponentHealth{Healthy: true})
		var once sync.Once
		err := c.Start(ctx, ctypes.StartSettings{
			OpAMPServerURL: url,
			Header:         http.Header{"Authorization": []string{"Bearer " + token}},
			InstanceUid:    ctypes.InstanceUid(uid),
			Capabilities: protobufs.AgentCapabilities_AgentCapabilities_ReportsStatus |
				protobufs.AgentCapabilities_AgentCapabilities_ReportsHealth |
				protobufs.AgentCapabilities_AgentCapabilities_ReportsEffectiveConfig |
				protobufs.AgentCapabilities_AgentCapabilities_ReportsHeartbeat,
			HeartbeatInterval: &hb,
			Callbacks: ctypes.Callbacks{
				OnConnect:          func(context.Context) { once.Do(func() { connected.Add(1) }) },
				GetEffectiveConfig: func(context.Context) (*protobufs.EffectiveConfig, error) { return effective, nil },
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		clients = append(clients, c)
	}
	t.Logf("%d istemci başlatıldı (%s)", n, time.Since(start).Round(time.Millisecond))
	for connected.Load() < int64(n) {
		if time.Since(start) > 10*time.Minute {
			t.Fatalf("10 dk'da yalnız %d/%d bağlandı", connected.Load(), n)
		}
		time.Sleep(time.Second)
	}
	t.Logf("RAMP_DONE %d/%d bağlı, %s", connected.Load(), n, time.Since(start).Round(time.Second))
	time.Sleep(hold)
	t.Logf("HOLD_DONE %s", time.Since(start).Round(time.Second))
	stop := time.Now()
	var wg sync.WaitGroup
	for _, c := range clients {
		wg.Add(1)
		go func(c client.OpAMPClient) {
			defer wg.Done()
			sctx, scancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer scancel()
			_ = c.Stop(sctx)
		}(c)
	}
	wg.Wait()
	t.Logf("STOP_DONE %d istemci %s'de durdu", n, time.Since(stop).Round(time.Millisecond))
}
