package evaluator

import (
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestClipRunes(t *testing.T) {
	tr := strings.Repeat("ş", 100) // 200 bayt, 100 harf: eskiden çökerdi
	if clipRunes(tr, 160) != tr || clipRunes(tr, 99) != strings.Repeat("ş", 99)+"…" || clipRunes("", 5) != "" {
		t.Fatal("kısaltma yanlış")
	}
	if !strings.Contains(fatalExcDescription(chstore.FatalException{Service: "orders", Type: "java.net.UnknownHostException", Message: tr}), tr) {
		t.Fatal("hedef metni kayboldu")
	}
}
