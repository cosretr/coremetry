package chstore

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

// Span panelinin profil araması: tip süzülür, pod adı eşlenir, pod bilgisi
// yoksa (span'de ya da profilde) eski davranış kalır.
func TestSpanProfileWhere(t *testing.T) {
	a, b := time.Unix(100, 0), time.Unix(101, 0)
	base, baseArgs := spanProfileWhere("svc", a, b, "", nil)
	if strings.Contains(base, "host_name") || strings.Contains(base, "profile_type") || len(baseArgs) != 5 {
		t.Fatalf("pod ve tip yokken süzgeç eklendi: %s", base)
	}
	if got, _ := spanProfileWhere("svc", a, b, "", []string{"", " "}); got != base {
		t.Errorf("boş pod adı süzgeç ekledi: %s", got)
	}
	q, args := spanProfileWhere("svc", a, b, "cpu", []string{"Sunucu-1.ornek.local", "pod-1"})
	if !strings.Contains(q, "profile_type = ?") || !strings.Contains(q, "host_name = ''") || strings.Count(q, "?") != len(args) {
		t.Fatalf("%s / %d argüman", q, len(args))
	}
	want := []string{"sunucu-1.ornek.local", "sunucu-1", "pod-1"}
	if !reflect.DeepEqual(args[len(args)-1], want) || !reflect.DeepEqual(args[len(args)-2], want) {
		t.Errorf("pod adları %v", args[len(args)-1])
	}
	if got := profileHostKeys([]string{"10.1.2.3"}); !reflect.DeepEqual(got, []string{"10.1.2.3"}) {
		t.Errorf("IP kısaltıldı: %v", got)
	}
}
