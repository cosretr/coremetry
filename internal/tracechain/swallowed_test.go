package tracechain

// swallowed_test.go — hata kaynağı: çağıranı başarılı dönen hata geri planda.

import (
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func swSpan(id, parent, kind string, startMs, durMs int64, errStatus bool, http uint16, grpc string) chstore.SpanRow {
	sp := gcSpan(id, parent, "siparis-api", "op-"+id, kind, startMs, durMs, errStatus)
	sp.HTTPStatus = http
	if grpc != "" {
		sp.Attributes = map[string]string{"rpc.grpc.status_code": grpc}
	}
	return sp
}

func TestOfSwallowedError(t *testing.T) {
	// root → ok(gRPC 0) → job(gRPC 10, derin) ve root → slow (zaman aşımı, sığ)
	trace := func(mid chstore.SpanRow, rootErr bool, rootHTTP uint16) []chstore.SpanRow {
		return []chstore.SpanRow{
			swSpan("root", "", "server", 0, 4800, rootErr, rootHTTP, ""),
			mid,
			swSpan("job", "mid", "server", 12, 3, true, 0, "10"),
			swSpan("slow", "root", "client", 100, 3010, true, 0, ""),
		}
	}
	mid := func(errStatus bool, http uint16, grpc string) chstore.SpanRow {
		return swSpan("mid", "root", "client", 10, 8, errStatus, http, grpc)
	}
	okStatus := mid(false, 0, "")
	okStatus.StatusCode = "ok"
	newKey := mid(false, 0, "")
	newKey.Attributes = map[string]string{"rpc.response.status_code": "OK"}
	httpAttr := mid(false, 0, "")
	httpAttr.Attributes = map[string]string{"http.response.status_code": "204"}
	cases := []struct {
		name      string
		spans     []chstore.SpanRow
		want      string
		swallowed int
	}{
		{"üst çağrı gRPC 0", trace(mid(false, 0, "0"), true, 500), "slow", 1},
		{"üst çağrı gRPC OK (yeni anahtar)", trace(newKey, true, 500), "slow", 1},
		{"üst çağrı HTTP 200", trace(mid(false, 200, ""), true, 500), "slow", 1},
		{"üst çağrı HTTP 204 attribute", trace(httpAttr, true, 500), "slow", 1},
		{"üst çağrı HTTP 404", trace(mid(false, 404, ""), true, 500), "job", 0},
		{"HTTP 200 ama gRPC 10", trace(mid(false, 200, "10"), true, 500), "job", 0},
		{"gRPC 0 ama durum hata", trace(mid(true, 0, "0"), true, 500), "job", 0},
		{"sonucu bilinmeyen üst çağrı", trace(mid(false, 0, ""), true, 500), "job", 0},
		{"kodsuz ok durumu", trace(okStatus, true, 500), "job", 0},
		// Kökün kendi başarısı her yaprakta ortak: ayırt etmez, ara çağrı ayırır.
		{"kök 200, ara çağrı başarılı", trace(mid(false, 0, "0"), false, 200), "slow", 1},
		{"kök 200, ara çağrı bilinmiyor", trace(mid(false, 0, ""), false, 200), "job", 0},
		{"hepsi yutulmuş → en derin", trace(mid(false, 0, "0"), true, 500)[:3], "job", 0},
		{"kök 200, tek hata", trace(mid(false, 200, ""), false, 200)[:3], "job", 0},
	}
	for _, c := range cases {
		ch := Of(c.spans)
		if got := ch.Origin.Span.SpanID; got != c.want || ch.Swallowed != c.swallowed {
			t.Errorf("%s: kaynak %s yutulan %d; beklenen %s %d", c.name, got, ch.Swallowed, c.want, c.swallowed)
		}
	}

	// Yutulan uç kaybolmaz; blok neden kaynak sayılmadığını söyler.
	ch := Of(cases[0].spans)
	if ch.OtherLeaf != 1 || len(ch.OtherIDs) != 1 || ch.OtherIDs[0] != "job" {
		t.Errorf("öteki uç: %d %v", ch.OtherLeaf, ch.OtherIDs)
	}
	if b := ch.Block(Exception{}); !strings.Contains(b, "(span: job); 1 tanesi başarılı dönen bir çağrının altında") {
		t.Errorf("blok:\n%s", b)
	}

	// Araya hatalı bir adım girse de daha yukarıdaki başarı yutar.
	deep := trace(mid(false, 0, "0"), true, 500)
	deep[2].ParentSpanID = "step"
	deep = append(deep, swSpan("step", "mid", "internal", 11, 5, true, 0, ""))
	if got := Of(deep).Origin.Span.SpanID; got != "slow" {
		t.Errorf("uzak başarılı üst: %s", got)
	}

	// Kökü eksik trace: tepe kök yerine geçer, başarısı ayırt etmez.
	orphan := trace(mid(false, 0, "0"), false, 200)
	orphan[0].ParentSpanID = "missing"
	if got := Of(orphan).Origin.Span.SpanID; got != "slow" {
		t.Errorf("kökü eksik: %s", got)
	}
}

// Açıklanan exception'ın kendisi yutulan uçtaysa zincir ondan kopmaz.
func TestOfExceptionKeepsExplainedLeaf(t *testing.T) {
	job := swSpan("job", "mid", "server", 12, 3, true, 0, "10")
	job.Events = gcExEvent("com.acme.LockException", "row locked")
	spans := []chstore.SpanRow{
		swSpan("root", "", "server", 0, 4800, true, 500, ""),
		swSpan("mid", "root", "client", 10, 8, false, 0, "0"), job,
		swSpan("slow", "root", "client", 100, 3010, true, 0, ""),
	}
	for typ, want := range map[string]string{"com.acme.LockException": "job", "com.acme.Other": "slow", "": "slow"} {
		if got := OfException(spans, typ).Origin.Span.SpanID; got != want {
			t.Errorf("%q: kaynak %s, beklenen %s", typ, got, want)
		}
	}
	spans[2].Events, spans[2].StatusMessage = nil, "ORA-00054: resource busy"
	if got := OfException(spans, "ORA-00054").Origin.Span.SpanID; got != "job" {
		t.Errorf("mesajdaki kod: %s", got)
	}
}

// Bağımsız incelemede bulunan dört biçim: kaynak ilgisiz bir hataya kaymaz.
func TestOfSwallowedShapes(t *testing.T) {
	root := swSpan("root", "", "server", 0, 4800, true, 500, "")
	cache := swSpan("cache", "root", "client", 4000, 1, true, 0, "")
	ex := func(sp chstore.SpanRow, typ string) chstore.SpanRow {
		sp.Events = gcExEvent(typ, "x")
		return sp
	}
	// Başarısız çağrının altında yutulmuş hata: çağrının kendisi aday.
	timeout := []chstore.SpanRow{root,
		swSpan("timeout", "root", "client", 10, 3000, true, 0, ""),
		swSpan("srv", "timeout", "server", 11, 2990, false, 0, ""),
		swSpan("ok", "srv", "client", 12, 5, false, 0, "0"),
		swSpan("job", "ok", "server", 13, 3, true, 0, "10")}
	// Alttaki hatayı saran exception yaprağın üstünde kayıtlı.
	wrapped := []chstore.SpanRow{root,
		swSpan("ok", "root", "client", 10, 8, false, 0, "0"),
		ex(swSpan("svc", "ok", "server", 11, 6, true, 0, ""), "com.acme.OrderException"),
		ex(swSpan("db", "svc", "client", 12, 3, true, 0, ""), "com.acme.SqlTimeout"),
		swSpan("slow", "root", "client", 100, 3010, true, 0, "")}
	// Exception başarılı çağrının üstündeki adımda.
	above := []chstore.SpanRow{root,
		swSpan("slow", "root", "client", 1, 3010, true, 0, ""),
		ex(swSpan("svc", "root", "client", 10, 20, true, 0, ""), "com.acme.OrderException"),
		swSpan("ok", "svc", "client", 11, 8, false, 0, "0"),
		swSpan("job", "ok", "server", 12, 3, true, 0, "10")}
	// Mesajı kabul eden isteğin başarısı tüketicinin hatasını yutmaz.
	async := func(withProducer bool) []chstore.SpanRow {
		parent := "api"
		out := []chstore.SpanRow{swSpan("root", "", "server", 0, 20, false, 200, ""),
			swSpan("api", "root", "server", 1, 10, false, 202, ""), cache}
		if withProducer {
			out, parent = append(out, swSpan("pub", "api", "producer", 2, 2, false, 0, "")), "pub"
		}
		return append(out, swSpan("cons", parent, "consumer", 50, 900, true, 0, ""))
	}
	// gRPC'yi taşıyan HTTP span'i 200 döner; çağrının sonucu üstündeki gRPC kodudur.
	carrier := []chstore.SpanRow{root,
		swSpan("gcli", "root", "client", 10, 50, true, 0, "13"),
		swSpan("h2", "gcli", "client", 11, 48, false, 200, ""),
		swSpan("gsrv", "h2", "server", 12, 40, true, 0, "13"), cache}
	// Tüketicinin KENDİ içindeki başarılı çağrı yine yutar.
	consInner := append(async(true),
		swSpan("cok", "cons", "client", 51, 5, false, 0, "0"),
		swSpan("cjob", "cok", "server", 52, 3, true, 0, "10"))

	for _, c := range []struct {
		name, exType, want string
		spans              []chstore.SpanRow
		other, swallowed   int
	}{
		{"başarısız çağrı, tek başına", "", "timeout", timeout, 1, 1},
		{"başarısız çağrı + ilgisiz hata", "", "timeout", append(append([]chstore.SpanRow{}, timeout...), cache), 2, 1},
		{"saran exception üst halkada", "com.acme.OrderException", "db", wrapped, 1, 0},
		{"exception yok: yutulan geri planda", "", "slow", wrapped, 1, 1},
		{"exception başarılı çağrının üstünde", "com.acme.OrderException", "svc", above, 2, 1},
		{"tüketici, üretici span'iyle", "", "cons", async(true), 1, 0},
		{"tüketici, doğrudan bağlı", "", "cons", async(false), 1, 0},
		{"tüketicinin içinde yutulan", "", "cons", consInner, 2, 1},
		{"gRPC taşıyan HTTP 200", "", "gsrv", carrier, 1, 0},
	} {
		ch := OfException(c.spans, c.exType)
		if got := ch.Origin.Span.SpanID; got != c.want || ch.OtherLeaf != c.other || ch.Swallowed != c.swallowed {
			t.Errorf("%s: kaynak %s öteki %d yutulan %d; beklenen %s %d %d", c.name, got, ch.OtherLeaf, ch.Swallowed, c.want, c.other, c.swallowed)
		}
	}
}
