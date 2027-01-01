package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// Operatör 2027-01-01 — veritabanı sayfasındaki "CoSRE'ye sor" 1.400 hata
// varken "ölçüm tarafında temiz" dedi. Soru artık get_db_health{database} ile
// önden okunur; model hata sayısı ve kırılımla başlar.

const dbAskButton = "SEPET veritabanının durumu nedir, bir sorun var mı? (oracle, ora-1)" // dbDetail.ask.q

func TestDBHealthAskShaped(t *testing.T) {
	for q, want := range map[string]bool{
		dbAskButton: true,
		"SEPET veritabanını açıkla: yük, hata ve gecikme nasıl?": true, // cosre.starter.database.explain
		"bu veritabanında hata var mı?":                          true,
		"SEPET'te neden hata alıyoruz?":                          true,
		"SEPET üzerinde en yavaş sorgular hangileri?":            false, // cosre.starter.database.slow
		"Hangi veritabanı en çok kötüleşti?":                     false,
		"hangi db yavaş, sorun hangisinde?":                      false,
		"SEPET veritabanını kim çağırıyor, sorun var mı?":        false,
		"SEPET veritabanı dün nasıldı?":                          false,
		"SEPET veritabanı loglarında hata var mı?":               false,
		"teşekkürler": false,
		"":            false,
	} {
		if got := dbHealthAskShaped(q); got != want {
			t.Errorf("%q: %v, beklenen %v", q, got, want)
		}
	}
	if _, ok := errMsgAskDetect(dbAskButton, []string{"sepet", "odeme"}, "sepet"); ok {
		t.Error("düğmenin sorusu hata mesajı araması DEĞİL (yanlış boş sonucun kaynağı buydu)")
	}
}

func TestDBHealthPageTarget(t *testing.T) {
	const page = "oracle://ora-1/SEPET"
	for _, c := range []struct{ q, page, service, want string }{
		{dbAskButton, page, "sepet", page}, // servis ile DB aynı adda: DB anılmış
		{"bir sorun var mı?", page, "", page},
		{"ora-1'de hata var mı?", page, "", page},
		{"odeme servisi nasıl?", page, "odeme", ""},
		{"ortamda genel durum nasıl?", page, "", ""},
		{"açık problem var mı?", page, "", ""},
		{"bir sorun var mı?", "", "", ""},
	} {
		if got := dbHealthPageTarget(c.q, c.page, c.service); got != c.want {
			t.Errorf("%q: %q, beklenen %q", c.q, got, c.want)
		}
	}
}

func TestDBHealthTextTarget(t *testing.T) {
	rows := []mcptools.DBHealthRow{
		{System: "oracle", Instance: "ora-1", DBName: "SEPET"}, {System: "oracle", Instance: "ora-2", DBName: "SEPET"},
		{System: "oracle", Instance: "ora-1", DBName: "ODEME"}, {System: "redis", Instance: "cache-1", DBName: "default"},
	}
	for q, want := range map[string]string{
		"ODEME veritabanı nasıl?":                    "oracle://ora-1/ODEME",
		dbAskButton:                                  "oracle://ora-1/SEPET", // instance soruda
		"sepet veritabanında hata var mı?":           "SEPET",                // iki instance: araç adayları listeler
		"SEPET ve ODEME veritabanları nasıl?":        "",
		"stok veritabanı nasıl?":                     "",
		"default veritabanı nasıl?":                  "",
		"SEPETARSIV veritabanı nasıl, sorun var mı?": "",
	} {
		if got := dbHealthTextTarget(q, rows); got != want {
			t.Errorf("%q: %q, beklenen %q", q, got, want)
		}
	}
}

func TestDBHealthPrefetchArgsWindow(t *testing.T) {
	for _, c := range []struct {
		q      string
		range_ int64
		want   int
	}{
		{dbAskButton, 900, 900}, // sayfanın penceresi
		{dbAskButton, 0, 3600},
		{"SEPET veritabanında son 6 saatte hata var mı?", 900, 21600},
		{"SEPET veritabanında son 10 dakikada hata var mı?", 3600, 600},
		{"SEPET veritabanında son 1 günde hata var mı?", 900, 86400},
	} {
		var a mcptools.GetDBHealthArgs
		_ = json.Unmarshal(dbHealthPrefetchArgs(dbHealthPrefetchIn{Question: c.q, RangeS: c.range_}, "oracle://ora-1/SEPET"), &a)
		if a.RangeS != c.want || a.Database != "oracle://ora-1/SEPET" {
			t.Errorf("%q (%d): %+v", c.q, c.range_, a)
		}
	}
}

func dbHealthTestPayload() mcptools.DBTargetHealth {
	to := time.Date(2026, 12, 31, 10, 38, 0, 0, time.UTC)
	from := to.Add(-18 * time.Minute)
	return mcptools.DBTargetHealthPayload(&chstore.DBErrorSummary{
		System: "oracle", Instance: "ora-1", DBName: "SEPET", From: from, To: to, BreakdownFrom: from,
		Calls: 894000, Errors: 1400, ErrorRatePct: 0.1566,
		Prior:   &chstore.DBWindowStat{Calls: 880000, Errors: 1390, ErrorRatePct: 0.158},
		Callers: []chstore.DBErrorCaller{{Service: "sepet", Errors: 1100}, {Service: "odeme", Errors: 300}},
		Breakdown: &chstore.DBErrors{Groups: []chstore.DBErrorGroup{
			{Signature: "ORA-00001", Kind: "code", Count: 900, TopService: "sepet", SampleTraceID: "4bf92f3577b34da6a3ce929d0e0e4736"}}},
	}, 900)
}

// dbHealthExchange — v2 ucundan tek tur; get_db_health işleyicisi sahte.
func dbHealthExchange(t *testing.T, question string, page map[string]any, h mcp.ToolHandler) lfRun {
	t.Helper()
	setLoopFirst(t, chstore.CosreLoopFirstAll)
	l := newSplitLLM(t, func(_ string, _ int, _ map[string]any) (int, map[string]any) {
		return 200, answerMsg("Son 15 dakikada 1.400 hata var, her zamanki düzeyde.")
	})
	s, _ := splitServer(t, l, nil, false)
	setCosreV2(t, s, true)
	chatLoopHandlerSeam = func(name string, orig mcp.ToolHandler) mcp.ToolHandler {
		if name == dbHealthToolName {
			return h
		}
		return orig
	}
	t.Cleanup(func() { chatLoopHandlerSeam = nil })
	body := map[string]any{"messages": []map[string]any{{"role": "user", "text": question}},
		"context": map[string]any{"rangeS": 900, "page": page, "tz": "Europe/Istanbul"}}
	raw, _ := json.Marshal(body)
	r := httptest.NewRequest(http.MethodPost, "/api/cosre/v2/chat", bytes.NewReader(raw))
	r = r.WithContext(auth.ContextWithClaims(context.Background(), &auth.Claims{UserID: "u1", Email: "u1@example.test", Role: auth.RoleViewer}))
	w := serveV2(s, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	return lfRun{bodies: l.bodies(), stream: w.Body.String()}
}

func TestDBHealthPrefetchSeedsErrors(t *testing.T) {
	var got mcptools.GetDBHealthArgs
	run := dbHealthExchange(t, dbAskButton, map[string]any{"page": "database", "path": "/database", "database": "oracle://ora-1/SEPET"},
		func(_ context.Context, raw json.RawMessage) (any, error) {
			_ = json.Unmarshal(raw, &got)
			return dbHealthTestPayload(), nil
		})
	if got.Database != "oracle://ora-1/SEPET" || got.RangeS != 900 {
		t.Fatalf("ön okuma sayfadaki veritabanını ve pencereyi okumalı: %+v", got)
	}
	if len(run.bodies) != 1 {
		t.Fatalf("tek model çağrısı (cevap) bekleniyordu: %d", len(run.bodies))
	}
	for _, want := range []string{dbHealthPrefetchCallID, "HATA VAR: 1.400 hatalı çağrı", "her zamanki düzeyde", "ORA-00001: 900 kez", "sepet 1.100", "4bf92f3577b34da6a3ce929d0e0e4736"} {
		if !bytes.Contains(run.bodies[0], []byte(want)) {
			t.Errorf("ilk model çağrısı kanıtı taşımalı: %q yok", want)
		}
	}
	if bytes.Contains(run.bodies[0], []byte("Eşleşen hata mesajı yok")) {
		t.Error("hata mesajı araması koşmamalı")
	}
	if !strings.Contains(run.stream, "/database?instance=ora-1") {
		t.Error("cevapta veritabanı sayfasının bağlantısı yok")
	}
}

func TestDBHealthPrefetchReadErrorSeedsNothing(t *testing.T) {
	ran := false
	run := dbHealthExchange(t, dbAskButton, map[string]any{"page": "database", "database": "oracle://ora-1/SEPET"},
		func(context.Context, json.RawMessage) (any, error) {
			ran = true
			return nil, errors.New("code: 159, timeout exceeded")
		})
	if !ran {
		t.Fatal("okuma denenmeliydi")
	}
	if len(run.bodies) == 0 || bytes.Contains(run.bodies[0], []byte(dbHealthPrefetchCallID)) {
		t.Error("okuma hatası tohumlanmamalı")
	}
}

func TestDBHealthPrefetchFromTextWithoutPage(t *testing.T) {
	dbHealthCatalogFn = func(context.Context, time.Time, time.Time) ([]mcptools.DBHealthRow, error) {
		return []mcptools.DBHealthRow{{System: "oracle", Instance: "ora-1", DBName: "SEPET"}}, nil
	}
	t.Cleanup(func() { dbHealthCatalogFn = nil })
	var got mcptools.GetDBHealthArgs
	h := func(_ context.Context, raw json.RawMessage) (any, error) {
		_ = json.Unmarshal(raw, &got)
		return dbHealthTestPayload(), nil
	}
	dbHealthExchange(t, "SEPET veritabanında hata var mı?", map[string]any{"page": "services"}, h)
	if got.Database != "oracle://ora-1/SEPET" {
		t.Errorf("katalogdan çözülmeliydi: %+v", got)
	}
	got = mcptools.GetDBHealthArgs{}
	dbHealthExchange(t, "checkout'ta hata var mı?", map[string]any{"page": "services"}, h)
	if got.Database != "" {
		t.Errorf("veritabanı anmayan soruda koşmamalı: %+v", got)
	}
}
