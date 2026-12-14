package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// v0.10.2632 — operator-reported: "Purge all telemetry data" answered
// "gateway timeout". The purge ran inside the POST for minutes; the gateway
// cut the request, the result was lost and a second click started a second
// run. Pinned here: the POST answers while the run is still in flight, a
// second POST reports that run instead of starting another, and the result
// is read from the status endpoint.

func purgeTestReset(t *testing.T) {
	t.Helper()
	old, oldGrace := purgeRunFn, purgeStartGrace
	purgeStartGrace = 20 * time.Millisecond
	purgeLocal.Lock()
	purgeLocal.st = purgeStatus{}
	purgeLocal.Unlock()
	t.Cleanup(func() {
		purgeRunFn, purgeStartGrace = old, oldGrace
		purgeLocal.Lock()
		purgeLocal.st = purgeStatus{}
		purgeLocal.Unlock()
	})
}

func purgeTestCall(t *testing.T, h http.HandlerFunc, method string) (int, purgeStatus) {
	t.Helper()
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(method, "/api/admin/purge-telemetry", nil))
	var st purgeStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return rec.Code, st
}

func TestPurgeStartDoesNotWaitForTheRun(t *testing.T) {
	purgeTestReset(t)
	release := make(chan struct{})
	stepped := make(chan struct{})
	runs := 0
	purgeRunFn = func(_ *Server, _ context.Context, onStep func(done, total int)) (chstore.PurgeResult, error) {
		runs++
		onStep(3, 10)
		close(stepped)
		<-release
		onStep(10, 10)
		return chstore.PurgeResult{TablesPurged: []string{"t1", "t2"}, Errors: []string{"t3: boom"}}, nil
	}
	s := &Server{}

	// The POST returns although the run is blocked.
	answered := make(chan struct{})
	var code int
	var st purgeStatus
	go func() {
		code, st = purgeTestCall(t, s.purgeTelemetry, http.MethodPost)
		close(answered)
	}()
	select {
	case <-answered:
	case <-time.After(5 * time.Second):
		t.Fatal("POST waited for the purge run — it must answer at once")
	}
	if code != http.StatusAccepted || st.State != purgeRunning {
		t.Fatalf("start: code=%d state=%q, want 202 running", code, st.State)
	}

	<-stepped
	if _, got := purgeTestCall(t, s.purgeTelemetryStatus, http.MethodGet); got.State != purgeRunning || got.Done != 3 || got.Total != 10 {
		t.Fatalf("status mid-run = %+v, want running 3/10", got)
	}
	// A second click reports the run in flight; it does not start another.
	if code2, again := purgeTestCall(t, s.purgeTelemetry, http.MethodPost); code2 != http.StatusAccepted || again.State != purgeRunning || again.StartedAt != st.StartedAt {
		t.Fatalf("second POST = %d %+v, want the same running run", code2, again)
	}

	close(release)
	deadline := time.Now().Add(5 * time.Second)
	var end purgeStatus
	for {
		_, end = purgeTestCall(t, s.purgeTelemetryStatus, http.MethodGet)
		if end.State == purgeDone || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if end.State != purgeDone || end.Result == nil || len(end.Result.TablesPurged) != 2 || len(end.Result.Errors) != 1 || end.FinishedAt == 0 {
		t.Fatalf("final status = %+v (result %+v), want done with the run's result", end, end.Result)
	}
	if runs != 1 {
		t.Fatalf("runs = %d, want 1", runs)
	}

	// After the end a new run may start; one that ends within the grace
	// answers with its result in the same round trip.
	purgeRunFn = func(_ *Server, _ context.Context, _ func(done, total int)) (chstore.PurgeResult, error) {
		runs++
		return chstore.PurgeResult{}, nil
	}
	purgeStartGrace = 5 * time.Second
	code3, next := purgeTestCall(t, s.purgeTelemetry, http.MethodPost)
	if code3 != http.StatusOK || next.State != purgeDone || next.StartedAt == st.StartedAt || next.Result == nil || next.Result.TablesPurged == nil {
		t.Fatalf("quick run = %d %+v, want 200 done with a non-nil table list from a new run", code3, next)
	}
	if runs != 2 {
		t.Fatalf("runs = %d, want 2", runs)
	}
}

func TestPurgeStatusView(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	ns := func(d time.Duration) int64 { return now.Add(-d).UnixNano() }
	cases := []struct {
		name string
		in   purgeStatus
		want string
	}{
		{"never ran", purgeStatus{}, purgeIdle},
		{"running, fresh heartbeat", purgeStatus{State: purgeRunning, UpdatedAt: ns(20 * time.Second)}, purgeRunning},
		{"running, heartbeat at the limit", purgeStatus{State: purgeRunning, UpdatedAt: ns(purgeStaleAfter)}, purgeRunning},
		{"running, pod gone", purgeStatus{State: purgeRunning, UpdatedAt: ns(purgeStaleAfter + time.Second)}, purgeInterrupted},
		{"done stays done however old", purgeStatus{State: purgeDone, UpdatedAt: ns(48 * time.Hour)}, purgeDone},
	}
	for _, c := range cases {
		if got := purgeStatusView(c.in, now).State; got != c.want {
			t.Errorf("%s: state = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestPurgeNewer(t *testing.T) {
	local := purgeStatus{State: purgeDone, UpdatedAt: 10}
	shared := purgeStatus{State: purgeRunning, UpdatedAt: 20}
	if got := purgeNewer(local, shared); got.State != purgeRunning {
		t.Errorf("later shared heartbeat must win, got %q", got.State)
	}
	if got := purgeNewer(shared, local); got.State != purgeRunning {
		t.Errorf("later local heartbeat must win, got %q", got.State)
	}
	if got := purgeNewer(local, purgeStatus{}); got.State != purgeDone {
		t.Errorf("empty shared copy must not hide the local one, got %q", got.State)
	}
}
