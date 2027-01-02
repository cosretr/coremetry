package api

// Kanıt metni ve araç sonuçlarının yanlış okunduğu hâller (tur 3, 4 ve araç
// incelemesi). Her test düzeltilen kalıbı sabitler, tek tek cümleyi değil.

import (
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

func TestEvidenceWritesClockForPastWindow(t *testing.T) {
	ist, err := time.LoadLocation("Europe/Istanbul")
	if err != nil {
		t.Skip("tzdata yok")
	}
	now := time.Date(2027, 1, 2, 0, 0, 0, 0, ist)
	from, to := now.Add(-4*time.Hour), now.Add(-2*time.Hour)
	if got := shiftWindowLineTR(from, to, 7200, ist, "tüm servisler", now); !strings.Contains(got, "geçmiş 2sa (01.01 20:00 → 01.01 22:00") || strings.Contains(got, "son ") {
		t.Errorf("geçmiş pencere: %s", got)
	}
	if got := shiftWindowLineTR(now.Add(-time.Hour), now, 3600, ist, "x", now); !strings.Contains(got, "son 1sa (") {
		t.Errorf("canlı pencere: %s", got)
	}
	// Çözülme ve açılış saatle yazılır; "N önce" kalmaz.
	blk := renderShiftProblemsTR(mcptools.ProblemWindowData{Opened: 1, StillOpen: 1, Rows: []mcptools.ProblemWindowRow{
		{Priority: "P1", Severity: "critical", Service: "orders-api", RuleName: "r", Status: "open", StartedAtNs: from.Add(12 * time.Minute).UnixNano()}}}, to, ist)
	if !strings.Contains(blk, "açılış: 01.01 20:12") || strings.Contains(blk, "önce") || !strings.Contains(blk, "şu an açık") {
		t.Errorf("problem bloğu: %s", blk)
	}
	notes := problemStartNotesTR([]chstore.Problem{{ID: "a", StartedAt: from.UnixNano()}, {ID: "b", StartedAt: to.Add(time.Hour).UnixNano()}, {ID: "c"}}, to, ist)
	if strings.Contains(notes["a"], "SONRA") || !strings.Contains(notes["b"], "SONRA") || notes["c"] != "" {
		t.Errorf("başlangıç notları: %v", notes)
	}
	// Pencere bittikten sonra açılan problem "0sn önce" diye yazılmaz.
	ev := renderProblemsEvidenceTR([]chstore.Problem{{ID: "b", Service: "s", StartedAt: to.Add(time.Hour).UnixNano()}}, "", "", to, problemsTotal{n: 1, known: true}, notes)
	if strings.Contains(ev, "0sn önce") || !strings.Contains(ev, "SONRA") {
		t.Errorf("kanıt: %s", ev)
	}
	dep := renderDeployEvidenceTR([]guidedDeployRef{{Service: "s", Version: "v1", TimeNs: from.UnixNano(), Clock: "01.01 20:00"}}, nil, time.Hour, to)
	if !strings.Contains(dep, "v1 (01.01 20:00)") {
		t.Errorf("deploy: %s", dep)
	}
}

func TestTelemetryNoneNote(t *testing.T) {
	for _, c := range []struct {
		name       string
		known      bool
		near       []string
		fleetEmpty bool
		want       string
	}{
		{"filo boş", true, nil, true, "HİÇBİR servisten trace verisi yok"},
		{"yakın ad", false, []string{"card-service"}, false, "yakın adlar: card-service"},
		{"ad yok", false, nil, false, "yakın ad da bulunamadı"},
		{"gerçekten sessiz", true, nil, false, "servis sessiz"},
	} {
		if got := telemetryNoneNoteTR("kart-servisi", c.known, c.near, c.fleetEmpty); !strings.Contains(got, c.want) {
			t.Errorf("%s: %s", c.name, got)
		}
	}
}

func TestLogDigestInViewerZone(t *testing.T) {
	ist, err := time.LoadLocation("Europe/Istanbul")
	if err != nil {
		t.Skip("tzdata yok")
	}
	d := digestFixture()
	d.loc = ist
	out := renderLogDigestTR(d)
	if strings.Contains(out, "UTC") || !strings.Contains(out, "Europe/Istanbul") || !strings.Contains(out, "örnekte ilk 13:06:00") {
		t.Errorf("özet yerel değil:\n%s", out)
	}
}

func TestSnapNLPreset(t *testing.T) {
	for _, c := range []struct {
		in, want string
		note     bool
	}{
		{"1h", "1h", false}, {"2h", "3h", true}, {"45m", "1h", true}, {"60m", "1h", false}, {"1w", "7d", false},
		{"90d", "30d", true}, {"bugün", "1h", false}, {"", "1h", false}, {"-3h", "1h", false},
	} {
		got, note := snapNLPreset(c.in)
		if got != c.want || (note != "") != c.note {
			t.Errorf("%q: %s %q", c.in, got, note)
		}
	}
}

func TestMCPCallerErrorIsNotAnException(t *testing.T) {
	for class, want := range map[string]bool{
		mcp.ToolErrBadArgs: true, mcp.ToolErrNotFound: true, mcp.ToolErrCancelled: true,
		mcp.ToolErrTimeout: false, mcp.ToolErrInternal: false, "": false,
	} {
		if mcpCallerError(class) != want {
			t.Errorf("%q", class)
		}
	}
}

func TestStateBeyondScreen(t *testing.T) {
	if got := stateBeyondScreen(ChatContext{Service: "a"}, "a"); got.Service != "" {
		t.Error("ekranın yazdığı servis ikinci kez yazılıyor")
	}
	if got := stateBeyondScreen(ChatContext{Service: "a", RangeS: 60}, "a"); got.Service != "a" {
		t.Error("başka alan taşıyan durum kırpıldı")
	}
	if got := stateBeyondScreen(ChatContext{Service: "a"}, "b"); got.Service != "a" {
		t.Error("ekrandan farklı servis kırpıldı")
	}
}
