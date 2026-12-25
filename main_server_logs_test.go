package main

import (
	"os"
	"strings"
	"testing"
)

// server_logs kablolaması: ayar StartGRPC'den ÖNCE yüklenir (yoksa ilk
// kayıtlar `logs`'a gider), tüketici ingest rolünde başlar ve kapanışta
// pipeCancel'dan SONRA beklenir (yoksa her deploy'da son parti kaybolur).
func TestServerLogsWiring(t *testing.T) {
	b, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	at := func(s string) int {
		i := strings.Index(src, s)
		if i < 0 || strings.Count(src, s) != 1 {
			t.Fatalf("%q main.go'da tam bir kez geçmeli", s)
		}
		return i
	}
	order := []int{
		at("serverLogConsumer.Start(pipeCtx)"),
		at("ing.SetServerLogs(serverLogConsumer)"),
		at("store.LoadServerLogs(ctx)"),
		at(`cfgRefresh.Add("server-logs", store.LoadServerLogs)`),
		at("otlp.StartGRPC("),
		at("\n\tpipeCancel()"),
		at("serverLogConsumer.Stop()"),
	}
	for i := 1; i < len(order); i++ {
		if order[i] < order[i-1] {
			t.Fatalf("sıra bozuk: %d. adım öncekinden önce", i)
		}
	}
}
