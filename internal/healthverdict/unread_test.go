package healthverdict

import (
	"slices"
	"testing"
)

// 2027-01-01 — açık Problem okuması düşünce servis "Sağlıklı" çıkmaz.
func TestService_UnreadOpenProblems(t *testing.T) {
	red := RED{Spans: 1000}
	ok, _, _ := Service(red, red, nil, OpenProblems{}, 0)
	label, reasons, _ := Service(red, red, nil, OpenProblems{Unread: true}, 0)
	if label == ok || !slices.Contains(reasons, "açık Problem'ler okunamadı") {
		t.Errorf("okundu=%q okunamadı=%q %v", ok, label, reasons)
	}
	if got, _, _ := Service(red, red, nil, OpenProblems{Total: 1, Severe: 1, Unread: true}, 0); got != LabelCrit {
		t.Errorf("okunan ağır Problem hükmü düşürülmez: %q", got)
	}
}
