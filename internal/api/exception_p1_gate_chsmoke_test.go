//go:build chsmoke

package api

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/config"
)

// TestCHSmokeInboxChronic — Kronik ayrımı GERÇEK ClickHouse'ta, listenin kendi
// boru hattında: açık görünüm ve toplam (rozet) Kronik'siz, Kronik görünümü yalnız
// onlar, sayılar tıklanınca gelen satırla aynı; eski kurala dönünce hepsi P1.
func TestCHSmokeInboxChronic(t *testing.T) {
	addr := os.Getenv("CH_SMOKE_ADDR")
	if addr == "" {
		t.Skip("CH_SMOKE_ADDR verilmedi — gerçek CH testi atlanıyor")
	}
	st, err := chstore.New(config.CHConfig{Addr: addr, Database: "default", DialTimeout: "10s"}, config.RetentionConfig{})
	if err != nil {
		t.Fatalf("şema kurulamadı: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if !st.ExceptionP1Tracked() {
		t.Fatal("p1_entry_* kolonları boot'ta görülmedi")
	}
	p1RuleForTest(t, false)
	s := &Server{store: st}

	svc := fmt.Sprintf("smoke-chronic-%d", time.Now().UnixNano())
	group := func(fp, typ string, occ uint64, age time.Duration) chstore.ExceptionGroup {
		g := p1GateGroup(svc+fp, typ, occ, age, 0)
		g.Service, g.Message = svc, "smoke"
		return g
	}
	if err := st.UpsertExceptionGroups(ctx, []chstore.ExceptionGroup{
		group("-old1", "java.io.IOException", 5000, 90*p1tDayDur), group("-old2", "java.io.IOException", 5000, 90*p1tDayDur),
		group("-oldhttp", "503", 5000, 90*p1tDayDur), group("-newhttp", "504", 700, 2*p1tDayDur),
		group("-new", "java.io.IOException", 700, 2*p1tDayDur), group("-small", "java.io.IOException", 50, 40*p1tDayDur),
	}); err != nil {
		t.Fatal(err)
	}
	view := func(status, kinds string) (rows string, body map[string]any) {
		t.Helper()
		q := inboxBadgeQuery("")
		q.Set("status", status)
		q.Set("service", svc)
		if kinds != "" {
			q.Set("kind", kinds)
		}
		_, build := s.inboxView(q)
		raw, err := build(ctx)
		if err != nil {
			t.Fatalf("%s: %v", status, err)
		}
		body = raw.(map[string]any)
		var out []string
		for _, it := range body["items"].([]InboxItem) {
			out = append(out, strings.TrimPrefix(it.ID, "exception:"+svc)+"="+it.Priority)
		}
		return strings.Join(out, " "), body
	}
	rows, body := view("open", "")
	if rows != "-new=P1 -small=P3" || body["total"] != 2 || body["chronicCount"] != 2 {
		t.Errorf("açık: %q toplam %v kronik %v", rows, body["total"], body["chronicCount"])
	}
	rows, body = view(inboxStatusChronic, "")
	if strings.Count(rows, "=P3") != 2 || !strings.Contains(rows, "-old1=") || !strings.Contains(rows, "-old2=") || body["chronicCount"] != 2 {
		t.Errorf("kronik: %q kronik %v", rows, body["chronicCount"])
	}
	if rows, _ = view(inboxStatusChronic, "httperror"); rows != "-oldhttp=P3" {
		t.Errorf("kronik HTTP: %q", rows)
	}
	// Çekilmeyen türün çipi, tür açılınca gelecek satırı sayar.
	n, err := s.skippedKindCount(ctx, chstore.ExceptionGroupFilter{State: "open", Service: svc, HTTPErrors: "only", MinOccurrences: 5}, "open", currentExceptionTriage())
	if err != nil || n != 1 {
		t.Errorf("HTTP çipi açık görünümde %d (%v), beklenen 1", n, err)
	}

	cfg := currentExceptionTriage()
	cfg.P1OldRule = true
	setExceptionTriage(cfg)
	if rows, body = view("open", ""); strings.Count(rows, "=P1") != 3 || body["chronicOn"] != false {
		t.Errorf("eski kural: %q", rows)
	}
}
