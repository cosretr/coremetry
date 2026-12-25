package opampclient

import (
	"strings"
	"time"

	"github.com/open-telemetry/opamp-go/protobufs"

	"github.com/cilcenk/coremetry/hostagent/internal/supervisor"
)

// settle — a restarted Collector counts as healthy again after this long.
// Without it a crash loop would flip healthy/unhealthy on every restart.
const settle = 30 * time.Second

const maxErrLen = 500

// status is the comparable part of a health report: only a change is sent.
type status struct {
	healthy   bool
	text      string
	lastError string
	startedAt time.Time
}

// statusOf — SAF: supervisor snapshot → health (contract S5).
func statusOf(st supervisor.State, now time.Time) status {
	out := status{startedAt: st.StartedAt, lastError: st.LastError}
	if len(out.lastError) > maxErrLen {
		out.lastError = out.lastError[:maxErrLen]
	}
	// protobuf refuses a string with half a character: nothing would be sent.
	out.lastError = strings.ToValidUTF8(out.lastError, "")
	switch {
	case st.Running && (st.Starts <= 1 && st.LastError == "" || now.Sub(st.StartedAt) >= settle):
		out.healthy, out.text, out.lastError = true, "running", ""
	case st.Running:
		out.text = "restarted"
	case st.Refused:
		out.text = "start refused"
	case st.LastError != "":
		out.text = "restarting"
	default:
		out.text = "starting"
	}
	return out
}

// health renders the report: the agent (root) and the Collector it
// supervises as one component. The agent itself is up whenever it reports,
// so the root follows the Collector.
func (s status) health(agentStart, now time.Time) *protobufs.ComponentHealth {
	col := &protobufs.ComponentHealth{
		Healthy: s.healthy, Status: s.text, LastError: s.lastError, StatusTimeUnixNano: unixNano(now),
	}
	if !s.startedAt.IsZero() {
		col.StartTimeUnixNano = unixNano(s.startedAt)
	}
	root := &protobufs.ComponentHealth{
		Healthy: s.healthy, Status: "collector " + s.text, StatusTimeUnixNano: unixNano(now), StartTimeUnixNano: unixNano(agentStart),
		ComponentHealthMap: map[string]*protobufs.ComponentHealth{pkgCollector: col},
	}
	if s.lastError != "" {
		root.LastError = "collector: " + s.lastError
	}
	return root
}

func unixNano(t time.Time) uint64 { return uint64(max(t.UnixNano(), 0)) }
