package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestWaitMaintNotices(t *testing.T) {
	closed, expired := make(chan struct{}), make(chan time.Time, 1)
	close(closed)
	if !waitMaintNotices(nil, nil) || !waitMaintNotices(closed, nil) {
		t.Error("döngü yok ya da bitti: beklenmemeli")
	}
	expired <- time.Now()
	if waitMaintNotices(make(chan struct{}), expired) {
		t.Error("süre doldu: false beklenir")
	}
	// Kapanış döngüyü bekler: kaydı kapatılmış mesaj yarıda kalmasın.
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	stop, wait := strings.Index(s, `log.Println("Shutting down gracefully...")`), strings.Index(s, "if !waitMaintNotices(maintDone, maintBudget)")
	if stop < 0 || wait < stop || !strings.Contains(s, "defer close(maintDone)") {
		t.Error("main kapanışta bakım bildirimi döngüsünü beklemiyor")
	}
}
