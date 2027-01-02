package mcptools

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// "redis kullanan servisler hangileri": 10 servisin 5'i adsız kalıyordu.
func TestRenderDBCallersNamesTheRest(t *testing.T) {
	rows := func(n int) (out []chstore.DBTargetCaller) {
		for i := 0; i < n; i++ {
			out = append(out, chstore.DBTargetCaller{Service: fmt.Sprintf("svc-%02d", i), Calls: uint64(1000 - i)})
		}
		return
	}
	db := DBTarget{System: "redis", Instance: "redis"}
	ten := renderDBCallersTR(db, rows(10), nil)
	for i := 0; i < 10; i++ {
		if !strings.Contains(ten, fmt.Sprintf("svc-%02d", i)) {
			t.Errorf("svc-%02d yok: %s", i, ten)
		}
	}
	if strings.Contains(ten, "servis daha") {
		t.Errorf("hepsi adlı, sayı gereksiz: %s", ten)
	}
	many := renderDBCallersTR(db, rows(dbTargetTopCallers+dbTargetMoreCallers+7), nil)
	if !strings.Contains(many, " ve 7 servis daha.") {
		t.Errorf("kalan sayısı yanlış: %s", many)
	}
	few := renderDBCallersTR(db, rows(2), nil)
	if strings.Contains(few, "öteki") || strings.Contains(few, "servis daha") {
		t.Errorf("fazla ek: %s", few)
	}
	if got := renderDBCallersTR(db, nil, errors.New("x")); !strings.Contains(got, "okunamadı") {
		t.Errorf("hata: %s", got)
	}
}
