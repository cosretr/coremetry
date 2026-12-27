package notify

import (
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// Anons maili listenin P1'ini okur: Kronik'e ayrılan grup hâlâ akıyor ve 500'ü
// geçmiş olsa da mail üretmez.
func TestAnnounceMailFollowsLadder(t *testing.T) {
	g := chstore.ExceptionGroup{Fingerprint: "fp", Occurrences: 90000}
	for prio, want := range map[string]bool{"P1": true, "P2": false, "P3": false} {
		e := &ExceptionNotifier{prio: func(chstore.ExceptionGroup) (string, string) { return prio, "" }}
		if got := e.ladderP1(g); got != want {
			t.Errorf("%s: %v", prio, got)
		}
	}
	if !(&ExceptionNotifier{}).ladderP1(g) {
		t.Error("merdiven bağlı değilken eski davranış korunmadı")
	}
	if !strings.Contains(mustRead(t, "exception_notifier.go"), "!isP1ExceptionCandidate(g, gnow) || !e.ladderP1(g)") {
		t.Error("anons yolu merdivene sormuyor")
	}
}
