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
