package api

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/tracechain"
)

// explain_trace_branches_test.go — durakların öteki çağrıları ve hatalı kollar (operatör onayı 2027-01-02).

// brSvc — giriş span'i.
func brSvc(id, parent, svc, op string, start, dur int64, http uint16) chstore.SpanRow {
	sp := czSpan(id, parent, svc, op, "server", start, dur, nil)
	sp.HTTPStatus = http
	if http >= 500 {
		sp.StatusCode = "error"
	}
	return sp
}

// brCall — CLIENT span'i; 4xx'te de durumu hata (HTTP istemcilerinin çoğu böyle yazar).
func brCall(id, parent, svc, peer, op string, start, dur int64, http uint16) chstore.SpanRow {
	sp := czSpan(id, parent, svc, op, "client", start, dur, map[string]string{"peer.service": peer})
	sp.HTTPStatus = http
	if http >= 400 {
		sp.StatusCode = "error"
	}
	return sp
}

func brGRPC(sp chstore.SpanRow, code string) chstore.SpanRow {
	sp.Attributes["rpc.grpc.status_code"] = code
	if code != "0" {
		sp.StatusCode = "error"
	}
	return sp
}

func brTargets(ts []traceEvTarget) string {
	var out []string
	for _, t := range ts {
		s := fmt.Sprintf("%s %s %s %g", t.To, t.Op, t.Result, t.MaxMs)
		if t.Count > 1 {
			s += fmt.Sprintf(" ×%d", t.Count)
		}
		if !t.OK {
			s += " !"
		}
		out = append(out, strings.Join(strings.Fields(s), " "))
	}
	return strings.Join(out, ", ")
}

// brShow — okunur özet: her satır "hedef[ aN][ (ok/gri/hatalı[:ad] hedefler[ +n])]", ardından "| kol", "| +kalan".
func brShow(spans []chstore.SpanRow) string {
	rows, _, br := buildTraceFlow(spans, tracechain.Of(spans), traceCriticalPathOf(spans))
	var out []string
	at := map[string]string{}
	for _, r := range rows {
		s := r.To
		at[r.SpanID] = r.From
		if r.Attempt > 0 {
			s += fmt.Sprintf(" a%d", r.Attempt)
		}
		if o := r.Others; o != nil {
			s += fmt.Sprintf(" (%d/%d/%d", o.Calls, o.Client, o.Failed)
			if o.FailedTo != "" {
				s += ":" + o.FailedTo
			}
			if len(o.Targets) > 0 {
				s += " " + brTargets(o.Targets)
			}
			if o.More > 0 {
				s += fmt.Sprintf(" +%d", o.More)
			}
			s += ")"
		}
		out = append(out, s)
	}
	for _, a := range br.Arms {
		s := "| "
		if a.FromSpanID == "" {
			s += "?"
		} else if at[a.FromSpanID] != a.Row.From {
			s += "YANLIŞ DURAK "
		}
		out = append(out, s+a.Row.From+">"+brTargets([]traceEvTarget{{To: a.Row.To, Op: a.Row.Op, Result: a.Row.Result, Count: a.Count, MaxMs: a.MaxMs, OK: true}}))
	}
	if br.More != nil {
		out = append(out, fmt.Sprintf("| +%d %s", br.More.Calls, brTargets(br.More.Targets)))
	}
	return strings.Join(strings.Fields(strings.Join(out, " ")), " ")
}

// brBase — istemci → shop (500) → pay → bank (504, kaynak); ek çağrılar shop'un (r) ve pay'in (p2) altına eklenir.
func brBase(extra ...chstore.SpanRow) []chstore.SpanRow {
	return append([]chstore.SpanRow{
		brSvc("r", "", "shop", "POST /orders", 0, 3000, 500),
		brCall("p1", "r", "shop", "pay", "POST /pay", 100, 2800, 500),
		brSvc("p2", "p1", "pay", "POST /pay", 110, 2780, 500),
		brCall("b1", "p2", "pay", "bank", "POST /auth", 1000, 1800, 504),
	}, extra...)
}

func TestTraceFlowBranches(t *testing.T) {
	inner := func(id, parent, svc string) chstore.SpanRow {
		return czSpan(id, parent, svc, "work", "internal", 1, 2990, nil)
	}
	db := func(id string, start, dur int64) chstore.SpanRow {
		sp := czSpan(id, "r", "shop", "SELECT items", "client", start, dur, nil)
		sp.DBSystem = "postgresql"
		return sp
	}
	kind := func(sp chstore.SpanRow, k string) chstore.SpanRow { sp.Kind = k; return sp }
	attrs := func(sp chstore.SpanRow, kv ...string) chstore.SpanRow {
		sp.Attributes = map[string]string{}
		for i := 0; i < len(kv); i += 2 {
			sp.Attributes[kv[i]] = kv[i+1]
		}
		return sp
	}
	peerless := func(sp chstore.SpanRow) chstore.SpanRow { delete(sp.Attributes, "peer.service"); return sp }
	ext := func(http uint16) chstore.SpanRow { // trace'te servisi olmayan dış hedef
		sp := peerless(brCall("x1", "r", "shop", "", "POST", 10, 50, http))
		sp.HTTPMethod, sp.Attributes["url.full"] = "POST", "https://api.stripe.test/v1/charges"
		return sp
	}
	retry := func(at int64) []chstore.SpanRow { // hızlı reddedilen ilk deneme, kardeş SERVER ikincinin
		return []chstore.SpanRow{brSvc("r", "", "shop", "POST /o", 0, 900, 500),
			czFail(brCall("c1", "r", "shop", "bank", "POST /a", 10, 3, 0), 0, "refused"),
			brCall("c2", "r", "shop", "bank", "POST /a", at, 200, 500), brSvc("s2", "r", "bank", "POST /a", at+1, 190, 500),
			czFail(czSpan("i1", "s2", "bank", "work", "internal", at+2, 100, nil), 0, "x")}
	}
	sql := func(id, stmt string, start int64) chstore.SpanRow {
		sp := czFail(czSpan(id, "r", "shop", "SELECT", "client", start, 10, nil), 0, "ORA-1")
		sp.DBSystem, sp.DBStatement = "oracle", stmt
		return sp
	}
	cases := []struct {
		name  string
		spans []chstore.SpanRow
		want  string
	}{
		{"dış hedef 503, ilgisiz kardeş SERVER 200: eşlenmez", brBase(ext(503), brSvc("x2", "r", "price", "GET /p", 20, 20, 200)),
			"shop pay (1/0/1:api.stripe.test price GET /p HTTP 200 20) bank | shop>api.stripe.test POST /v1/charges HTTP 503 50"},
		{"dış hedef 200, ilgisiz kardeş SERVER 200: iki çağrı", brBase(ext(200), brSvc("x2", "r", "price", "GET /p", 20, 20, 200)),
			"shop pay (2/0/0 api.stripe.test POST /v1/charges HTTP 200 50, price GET /p HTTP 200 20) bank"},
		{"dış hedef 200, ilgisiz kardeş SERVER 404: iki çağrı", brBase(ext(200), brSvc("x2", "r", "price", "GET /p", 20, 20, 404)),
			"shop pay (1/1/0 api.stripe.test POST /v1/charges HTTP 200 50, price GET /p HTTP 404 20 !) bank"},
		{"yolu bilinmeyen istemci, sonucu çelişen SERVER: eşlenmez", brBase(
			brCall("x1", "r", "shop", "10.0.0.5", "GET", 10, 38, 503), brSvc("x2", "r", "price", "GET /p", 11, 36, 200)),
			"shop pay (1/0/1:10.0.0.5 price GET /p HTTP 200 36) bank | shop>10.0.0.5 GET HTTP 503 38"},
		{"yolu bilinmeyen istemci, iki farklı aday: eşlenmez", brBase(
			brCall("x1", "r", "shop", "10.0.0.5", "GET", 10, 38, 200), brSvc("x2", "r", "price", "GET /p", 11, 20, 200), brSvc("x3", "r", "stock", "GET /s", 12, 10, 200)),
			"shop pay (3/0/0 10.0.0.5 GET HTTP 200 38, price GET /p HTTP 200 20, stock GET /s HTTP 200 10) bank"},
		{"yolu bilinmeyen eş çağrılar: aday hep aynı, bir kez sayılır", brBase(
			brCall("x1", "r", "shop", "10.0.0.5", "GET", 10, 38, 200), brCall("x2", "r", "shop", "10.0.0.5", "GET", 11, 30, 200),
			brSvc("y1", "r", "price", "GET /p", 12, 20, 200), brSvc("y2", "r", "price", "GET /p", 13, 20, 200)),
			"shop pay (2/0/0 price GET /p HTTP 200 38 ×2) bank"},
		{"yol kalıbı aynı yol sayılır", brBase(
			brCall("x1", "r", "shop", "10.0.0.5", "GET /p/42", 10, 38, 200), brSvc("x2", "r", "price", "GET /p/{id}", 11, 36, 200)),
			"shop pay (1/0/0 price GET /p/{id} HTTP 200 38) bank"},
		{"kardeş SERVER'ların sırası ters: aynı sonuçlu çift", brBase(
			brCall("x1", "r", "shop", "price", "GET /p", 10, 50, 200), brCall("x2", "r", "shop", "price", "GET /p", 11, 60, 503),
			brSvc("y2", "r", "price", "GET /p", 12, 55, 503), brSvc("y1", "r", "price", "GET /p", 13, 40, 200)),
			"shop pay (1/0/1:price price GET /p HTTP 200 50) bank | shop>price GET /p HTTP 503 60"},
		{"reddedilen ilk deneme, kardeş SERVER 10 ms sonra", retry(20), "shop bank a2"},
		{"reddedilen ilk deneme, kardeş SERVER 40 ms sonra", retry(50), "shop bank a2"},
		{"kaynak iç adım: hatalı dış çağrı yine kol, satır yok", []chstore.SpanRow{brSvc("r", "", "shop", "GET /x", 0, 900, 500),
			czFail(czSpan("i1", "r", "shop", "work", "internal", 1, 800, nil), 0, "x"), czFail(czSpan("i2", "i1", "shop", "save", "internal", 2, 700, nil), 0, "x"),
			brCall("c", "r", "shop", "stock", "GET /s", 10, 30, 503), brCall("d", "r", "shop", "price", "GET /p", 10, 20, 200)},
			"shop | shop>stock GET /s HTTP 503 30"},
		{"son durak yalnız giriş satırı: kol durağa bağlanmaz", []chstore.SpanRow{brSvc("r", "", "shop", "GET /x", 0, 900, 500),
			func() chstore.SpanRow {
				sp := brCall("c", "r", "shop", "stock", "GET /s", 10, 30, 503)
				sp.StatusCode = ""
				return sp
			}()},
			"shop | ?shop>stock GET /s HTTP 503 30"},
		{"sonraki denemeler kol değil; ilk deneme en derin", []chstore.SpanRow{brSvc("r", "", "shop", "POST /o", 0, 900, 500),
			brCall("c1", "r", "shop", "bank", "POST /a", 10, 200, 500), brSvc("s1", "c1", "bank", "POST /a", 11, 190, 500),
			czFail(brCall("c2", "r", "shop", "bank", "POST /a", 300, 5, 0), 0, "refused"), czFail(brCall("c3", "r", "shop", "bank", "POST /a", 400, 5, 0), 0, "refused")},
			"shop bank a1"},
		{"farklı SQL'ler deneme değil", []chstore.SpanRow{brSvc("r", "", "shop", "GET /x", 0, 900, 500),
			sql("a", "SELECT * FROM a", 10), sql("b", "SELECT * FROM b", 30), sql("c", "SELECT * FROM c", 50)},
			"shop oracle (0/0/2) | shop>oracle SELECT hata 10 ×2"},
		{"aynı SQL yeniden deneme", []chstore.SpanRow{brSvc("r", "", "shop", "GET /x", 0, 900, 500),
			sql("a", "SELECT * FROM a", 10), sql("b", "SELECT * FROM a", 30)}, "shop oracle a2"},
		{"çağıran 503, karşı taraf 200 ama durumu hata: hatalı", brBase(
			brCall("x1", "r", "shop", "price", "GET /p", 10, 50, 503), czFail(brSvc("x2", "x1", "price", "GET /p", 11, 40, 200), 200, "x")),
			"shop pay (0/0/1:price) bank | shop>price GET /p HTTP 503 50"},
		{"dallanma yok: hiçbir alan dolmaz", brBase(), "shop pay bank"},
		{"bir çağrı hatalı, ötekiler başarılı; uzundan kısaya", brBase(
			brCall("x1", "p2", "pay", "fraud", "POST /s", 200, 12, 200), brCall("x2", "p2", "pay", "limit", "GET /l", 300, 40, 200)),
			"shop pay bank (2/0/0 limit GET /l HTTP 200 40, fraud POST /s HTTP 200 12)"},
		{"iki kol hatalı", brBase(
			brCall("x1", "r", "shop", "price", "GET /p", 10, 38, 200), brCall("x2", "r", "shop", "stock", "POST /r", 20, 64, 500)),
			"shop pay (1/0/1:stock price GET /p HTTP 200 38) bank | shop>stock POST /r HTTP 500 64"},
		{"çağrı ve karşı tarafı (çocuk SERVER) tek çağrı; ad ve işlem karşı taraftan", brBase(
			brCall("x1", "r", "shop", "host-1", "GET", 10, 38, 200), brSvc("x2", "x1", "price", "GET /p", 11, 36, 200)),
			"shop pay (1/0/0 price GET /p HTTP 200 38) bank"},
		{"kardeş SERVER: aynı çağrı iki kez sayılmaz", brBase(
			brCall("x1", "r", "shop", "price", "GET", 10, 38, 200), brSvc("x2", "r", "price", "GET /p", 11, 36, 200)),
			"shop pay (1/0/0 price GET /p HTTP 200 38) bank"},
		{"kardeş SERVER, ana yoldaki çağrının karşı tarafı: kol olmaz", append(brBase(),
			brSvc("b2", "p2", "bank", "POST /auth", 1010, 1780, 504)), "shop pay bank"},
		{"kardeş SERVER'lar adlarıyla eşlenir, başlangıç sırasıyla değil", brBase(
			brCall("x1", "r", "shop", "one", "POST /q", 10, 50, 200), brCall("x2", "r", "shop", "two", "POST /q", 11, 60, 503),
			brSvc("y2", "r", "two", "POST /q", 12, 55, 503), brSvc("y1", "r", "one", "POST /q", 13, 40, 200)),
			"shop pay (1/0/1:two one POST /q HTTP 200 50) bank | shop>two POST /q HTTP 503 60"},
		{"kardeş SERVER, hedef yalnız host", brBase(
			brCall("x1", "r", "shop", "10.0.0.5", "GET", 10, 38, 200), brSvc("x2", "r", "price", "GET /p", 11, 36, 200)),
			"shop pay (1/0/0 price GET /p HTTP 200 38) bank"},
		{"kardeş SERVER veritabanı çağrısıyla eşlenmez", brBase(db("x1", 10, 38), brSvc("x2", "r", "price", "GET /p", 11, 36, 200)),
			"shop pay (2/0/0 postgresql SELECT items OK 38, price GET /p HTTP 200 36) bank"},
		{"iç içe istemci: yalnız dıştaki", brBase(
			brCall("x1", "r", "shop", "s3", "PutObject", 10, 38, 200), brCall("x2", "x1", "shop", "s3-host", "PUT", 11, 36, 200),
			brSvc("x3", "x2", "store", "PUT /o", 12, 30, 200)),
			"shop pay (1/0/0 store PUT /o HTTP 200 38) bank"},
		{"iç adımlardan geçilir; başka servisin span'leri sayılmaz", brBase(
			inner("i1", "r", "shop"), inner("i2", "i1", "shop"), brCall("x1", "i2", "shop", "price", "GET /p", 10, 38, 200),
			brSvc("x2", "x1", "price", "GET /p", 11, 36, 200), brCall("x3", "x2", "price", "deep", "GET /d", 12, 5, 500)),
			"shop pay (1/0/0 price GET /p HTTP 200 38) bank"},
		{"4xx gri: ne başarılı ne kol; istemci span'i hata durumunda", brBase(
			brCall("x1", "p2", "pay", "fraud", "POST /s", 200, 96, 200), brCall("x2", "p2", "pay", "profile", "GET /u", 1300, 12, 404)),
			"shop pay bank (1/1/0 fraud POST /s HTTP 200 96, profile GET /u HTTP 404 12 !)"},
		{"karşı taraf 4xx, çağıran kodsuz hata: gri", brBase(
			czFail(czSpan("x1", "r", "shop", "GET", "client", 10, 9, nil), 0, "x"), brSvc("x2", "x1", "profile", "GET /u", 11, 7, 404)),
			"shop pay (0/1/0 profile GET /u HTTP 404 9 !) bank"},
		{"karşı taraf başarılı, çağıran zaman aşımı: hatalı", brBase(
			czFail(czSpan("x1", "r", "shop", "GET", "client", 10, 9, nil), 0, "timeout"), brSvc("x2", "x1", "price", "GET /p", 11, 30, 0)),
			"shop pay (0/0/1:price) bank | shop>price GET /p hata 9"},
		{"kod başarılı, durum hata: başarılı denmez, kol da olmaz", brBase(
			czFail(czSpan("x1", "r", "shop", "GET /p", "client", 10, 9, map[string]string{"peer.service": "price"}), 200, "body")),
			"shop pay (0/1/0 price GET /p HTTP 200 (hata) 9 !) bank"},
		{"gRPC: 14 kırmızı, 5 gri, 0 başarılı, ad yazımı", brBase(
			brGRPC(brCall("x1", "r", "shop", "a", "Get", 10, 40, 0), "14"), brGRPC(brCall("x2", "r", "shop", "b", "Get", 11, 30, 0), "5"),
			brGRPC(brCall("x3", "r", "shop", "c", "Get", 12, 20, 0), "0"), brGRPC(brCall("x4", "r", "shop", "d", "Get", 13, 10, 0), "ABORTED")),
			"shop pay (1/2/1:a b Get gRPC 5 30 !, c Get gRPC 0 20, d Get gRPC 10 10 !) bank | shop>a Get gRPC 14 40"},
		{"kodsuz hata durumu: kol", brBase(czFail(brCall("x1", "r", "shop", "cache", "GET", 10, 5, 0), 0, "down")),
			"shop pay (0/0/1:cache) bank | shop>cache GET hata 5"},
		{"veritabanı ×N tek ad altında, en uzunu", brBase(db("x1", 10, 3), db("x2", 15, 9), db("x3", 30, 4)),
			"shop pay (3/0/0 postgresql SELECT items OK 9 ×3) bank"},
		{"mesaj gönderimi çağrıdır; tüketicinin hatası göndereni hatalı yapmaz", brBase(
			attrs(kind(brCall("x1", "r", "shop", "", "send", 10, 2, 0), "producer"), "messaging.system", "kafka", "messaging.destination.name", "orders"),
			kind(brSvc("x2", "x1", "mailer", "consume", 50, 9, 500), "consumer")),
			"shop pay (1/0/0 kafka/orders send OK 2) bank"},
		{"yeniden deneme: kol değil, son deneme ana yolda", brBase(
			brCall("b2", "p2", "pay", "bank", "POST /auth", 200, 300, 504), brCall("b3", "p2", "pay", "bank", "POST /auth", 600, 300, 504)),
			"shop pay bank a3"},
		{"yeniden denemede ilk deneme en derin: satır yine son deneme", []chstore.SpanRow{
			brSvc("r", "", "shop", "POST /o", 0, 900, 502),
			brCall("b1", "r", "shop", "bank", "POST /a", 10, 200, 502), brSvc("c1", "b1", "bank", "POST /a", 11, 190, 502),
			brCall("b2", "r", "shop", "bank", "POST /a", 300, 210, 502), brSvc("c2", "b2", "bank", "POST /a", 301, 190, 502),
			brCall("b3", "r", "shop", "bank", "POST /a", 600, 220, 502), brSvc("c3", "b3", "bank", "POST /a", 601, 190, 502)},
			"shop bank a3"},
		{"üst üste binen hatalı çağrılar deneme değil: ×N kol", brBase(
			brCall("b2", "p2", "pay", "bank", "POST /auth", 1100, 300, 502), brCall("b3", "p2", "pay", "bank", "POST /auth", 1150, 200, 502)),
			"shop pay bank (0/0/2) | pay>bank POST /auth HTTP 502 300 ×2"},
		{"işlem farklıysa deneme değil", brBase(brCall("b2", "p2", "pay", "bank", "GET /ping", 1200, 30, 502)),
			"shop pay bank (0/0/1:bank) | pay>bank GET /ping HTTP 502 30"},
		{"çok hatalı kol: en uzun iki, kalanı +N; en çok görülen kod", brBase(
			brCall("x1", "r", "shop", "stock", "POST /r", 10, 118, 500), brCall("x2", "r", "shop", "stock", "POST /r", 11, 90, 503), brCall("x3", "r", "shop", "stock", "POST /r", 12, 80, 503),
			brCall("x4", "r", "shop", "coupon", "POST /c", 13, 74, 503), brCall("x5", "r", "shop", "camp", "GET /c", 14, 52, 500), brCall("x6", "r", "shop", "review", "GET /r", 15, 33, 500),
			brCall("x7", "r", "shop", "cart", "GET /b", 16, 92, 200)),
			"shop pay (1/0/6 cart GET /b HTTP 200 92) bank | shop>stock POST /r HTTP 503 118 ×3 | shop>coupon POST /c HTTP 503 74 | +2 camp GET /c HTTP 500 52 !, review GET /r HTTP 500 33 !"},
		{"çağıranı görünmeyen span sayılmaz", brBase(brCall("x1", "yok", "shop", "price", "GET /p", 10, 38, 500), brCall("x2", "r", "other", "price", "GET /p", 10, 38, 200)),
			"shop pay bank"},
		{"son durağa satır eklenmez", []chstore.SpanRow{brSvc("r", "", "shop", "GET /x", 0, 100, 500), db("x1", 10, 3)}, "shop"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := brShow(c.spans); got != c.want {
				t.Errorf("\n çıktı    %s\n beklenen %s", got, c.want)
			}
		})
	}
}

// Yavaş ama hatasız istekte de durak satırı dolar; 12 çağrı tavanı aşmaz, fazlası sayılır ve 4xx yerini korur.
func TestTraceFlowBranchesFanOut(t *testing.T) {
	spans := []chstore.SpanRow{brSvc("r", "", "shop", "GET /b", 0, 4000, 200), brCall("m", "r", "shop", "rate", "POST /s", 10, 3900, 200)}
	for i := range 11 {
		spans = append(spans, brCall(fmt.Sprintf("x%d", i), "r", "shop", fmt.Sprintf("svc-%d", i), "GET /v", 20, int64(100-i), 200))
	}
	rows, _, br := buildTraceFlow(spans, tracechain.Of(spans), traceCriticalPathOf(spans))
	o := rows[1].Others
	if o == nil || o.Calls != 11 || o.MaxMs != 100 || len(o.Targets) != 11 || o.More != 0 || o.Targets[0].To != "svc-0" || br.Arms != nil {
		t.Fatalf("12 çağrı: %+v", o)
	}
	for i := 11; i < 30; i++ {
		spans = append(spans, brCall(fmt.Sprintf("x%d", i), "r", "shop", fmt.Sprintf("svc-%d", i), "GET /v", 20, int64(100-i), 200))
	}
	g := brCall("g", "r", "shop", "profile", "GET /u", 20, 1, 404)
	g.StatusCode = ""
	spans = append(spans, g)
	rows, _, _ = buildTraceFlow(spans, tracechain.Of(spans), traceCriticalPathOf(spans))
	o = rows[1].Others
	if o.Calls != 30 || o.Client != 1 || len(o.Targets) != traceTargetsMax || o.More != 19 || o.Targets[11].To != "profile" {
		t.Fatalf("tavan: %+v", o)
	}
}

// Atlanan adımlardaki kardeş çağrılar gösterilmez; oradaki hatalı kolun durağı boş kalır ("Ayrıca").
func TestTraceFlowBranchesSkippedStop(t *testing.T) {
	spans := []chstore.SpanRow{brSvc("s0", "", "a0", "GET /0", 0, 1000, 500)}
	for i := 1; i <= 7; i++ {
		c, s := fmt.Sprintf("c%d", i), fmt.Sprintf("s%d", i)
		d := int64(1000 - 20*i)
		spans = append(spans, brCall(c, fmt.Sprintf("s%d", i-1), fmt.Sprintf("a%d", i-1), fmt.Sprintf("a%d", i), "GET", int64(i*5), d, 500),
			brSvc(s, c, fmt.Sprintf("a%d", i), fmt.Sprintf("GET /%d", i), int64(i*5+1), d-2, 500))
	}
	spans = append(spans, brCall("x1", "s1", "a1", "cache", "GET k", 30, 5, 200), brCall("x2", "s1", "a1", "stock", "GET /s", 30, 6, 503))
	if got, want := brShow(spans), "a0 a4 a5 a6 a7 | ?a1>stock GET /s HTTP 503 6"; got != want {
		t.Fatalf("\n çıktı    %s\n beklenen %s", got, want)
	}
}

// Binlerce span: hepsi aynı durağın altında, kardeş SERVER'larla. Hesap karesel olursa saniyeler sürer.
func TestTraceFlowBranchesLarge(t *testing.T) {
	const n = 20000
	spans := brBase()
	for i := range n {
		at := int64(200 + i%2000)
		spans = append(spans, brCall(fmt.Sprintf("x%d", i), "r", "shop", "price", "GET", at, 20, 200), brSvc(fmt.Sprintf("y%d", i), "r", "price", "GET /p", at+1, 18, 200))
	}
	parent := "r"
	for i := range n { // derin iç adım zinciri
		id := fmt.Sprintf("i%d", i)
		spans = append(spans, czSpan(id, parent, "shop", "work", "internal", 1, 2990, nil))
		parent = id
	}
	spans = append(spans, brCall("z", parent, "shop", "deep", "GET /z", 50, 1, 200))
	crit, chain := traceCriticalPathOf(spans), tracechain.Of(spans)
	t0 := time.Now()
	rows, _, _ := buildTraceFlow(spans, chain, crit)
	if d := time.Since(t0); d > 5*time.Second {
		t.Fatalf("%d span %s sürdü", len(spans), d)
	}
	if o := rows[1].Others; o == nil || o.Calls != n+1 || len(o.Targets) != 2 || o.Targets[0].Count != n {
		t.Fatalf("%+v", o)
	}
}

// Denemelerin sonucu farklıysa çizgi zincirin seçtiği denemede kalır: özet, kimlik ve modele giden blok onu anlatır.
func TestTraceFlowBranchesRetryKeepsChainOrigin(t *testing.T) {
	for _, c := range []struct {
		second uint16
		want   string
	}{{500, "c2"}, {503, "c1"}} {
		spans := []chstore.SpanRow{brSvc("r", "", "shop", "POST /o", 0, 900, 500),
			brCall("c1", "r", "shop", "bank", "POST /a", 10, 200, 500), brCall("c2", "r", "shop", "bank", "POST /a", 300, 200, c.second)}
		rows, _, br := buildTraceFlow(spans, tracechain.Of(spans), traceCriticalPathOf(spans))
		if last := rows[len(rows)-1]; last.SpanID != c.want || !last.ErrOrigin || br.Arms != nil {
			t.Errorf("2. deneme %d: %+v, kollar %+v", c.second, last, br.Arms)
		}
	}
}

// Atlanan adımlardan aynı servise geri dönülüyorsa ikinci geçişin çağrıları ilk durağa bağlanmaz.
func TestTraceFlowBranchesSkippedReturn(t *testing.T) {
	spans := []chstore.SpanRow{brSvc("g1", "", "gw", "GET /", 0, 1000, 500)}
	parent, svc := "g1", "gw"
	for i, to := range []string{"orders", "gw", "pay", "c1", "c2", "c3"} {
		c, s := fmt.Sprintf("c%d", i), fmt.Sprintf("s%d", i)
		at, d := int64(i*5+5), int64(980-20*i)
		spans = append(spans, brCall(c, parent, svc, to, "GET", at, d, 500), brSvc(s, c, to, "GET /"+to, at+1, d-2, 500))
		parent, svc = s, to
	}
	spans = append(spans, brCall("x1", "s1", "gw", "cache-api", "GET /k", 30, 5, 200), brCall("x2", "s1", "gw", "audit-api", "GET /a", 30, 6, 500))
	if got, want := brShow(spans), "gw pay c1 c2 c3 | ?gw>audit-api GET /a HTTP 500 6"; got != want {
		t.Errorf("\n çıktı    %s\n beklenen %s", got, want)
	}
	// Atlananlar aynı durağın iç adımlarıysa satır ve kol durakta kalır.
	spans, parent = []chstore.SpanRow{brSvc("r", "", "gw", "GET /", 0, 1000, 500)}, "r"
	for i := range 6 {
		id := fmt.Sprintf("i%d", i)
		spans = append(spans, czFail(czSpan(id, parent, "gw", "work", "internal", int64(i+1), int64(990-i), nil), 0, "x"))
		parent = id
	}
	spans = append(spans, brCall("c", parent, "gw", "pay", "GET /p", 20, 900, 500),
		brCall("x1", "r", "gw", "cache-api", "GET /k", 30, 5, 200), brCall("x2", "r", "gw", "audit-api", "GET /a", 30, 6, 500))
	if got, want := brShow(spans), "gw (1/0/1:audit-api cache-api GET /k HTTP 200 5) pay | gw>audit-api GET /a HTTP 500 6"; got != want {
		t.Errorf("\n çıktı    %s\n beklenen %s", got, want)
	}
}

// Yolu bilinmeyen çok sayıda eş zamanlı çağrı: gevşek eşleme de doğrusal.
func TestTraceFlowBranchesLargeLoose(t *testing.T) {
	const n = 20000
	spans := brBase()
	for i := range n {
		at := int64(200 + i%2000)
		spans = append(spans, brCall(fmt.Sprintf("x%d", i), "r", "shop", "10.0.0.5", "GET", at, 20, 200), brSvc(fmt.Sprintf("y%d", i), "r", "price", "GET /p", at+1, 18, 200),
			brCall(fmt.Sprintf("z%d", i), "r", "shop", fmt.Sprintf("10.1.0.%d", i), "POST", at, 20, 200), brSvc(fmt.Sprintf("w%d", i), "r", "stock", fmt.Sprintf("PUT /s%d", i), at+1, 18, 200))
	}
	crit, chain := traceCriticalPathOf(spans), tracechain.Of(spans)
	t0 := time.Now()
	rows, _, _ := buildTraceFlow(spans, chain, crit)
	if d := time.Since(t0); d > 5*time.Second {
		t.Fatalf("%d span %s sürdü", len(spans), d)
	}
	if rows[1].Others == nil {
		t.Fatal("öteki çağrılar yok")
	}
}
