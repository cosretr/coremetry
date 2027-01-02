package anomaly

// exception_dependency_test.go — gerçek küçük model denemesinin (2027-01-02)
// iki exception hatası: grup sayacını 24 saatlik hata sayısı sanması ve
// bağımlılığın 503'ü için deploy'un URL'yi bozduğunu kurgulaması.

import (
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/tracechain"
)

func TestDependencyFailed(t *testing.T) {
	chain := func(kind string, code int) tracechain.Chain {
		return tracechain.Chain{OK: true, Origin: tracechain.Hop{Span: chstore.SpanRow{Kind: kind}, Fail: tracechain.Failure{HTTPCode: code}}}
	}
	for _, c := range []struct {
		name  string
		chain tracechain.Chain
		msg   string
		want  bool
	}{
		{"requests mesajı, istemci span'i yok", chain("server", 500), "503 Server Error: Service Unavailable for url: /v1/score", true},
		{"spring webclient", tracechain.Chain{}, "502 Bad Gateway from GET http://partner.example.test/v1", true},
		{"spring resttemplate", tracechain.Chain{}, `500 Internal Server Error on POST request for "http://partner.example.test"`, true},
		{"feign", tracechain.Chain{}, "[503 Service Unavailable] during [GET] to [http://partner.example.test]", true},
		{"istemci çağrısı 503", chain("client", 503), "boom", true},
		{"istemci çağrısı 400", chain("client", 400), "400 Client Error: Bad Request for url: /v1", false},
		{"kodsuz istemci (SQL hatası)", chain("client", 0), "ORA-00942: table or view does not exist", false},
		{"yerel hata", chain("server", 500), "Cannot invoke \"Order.getId()\" because order is null", false},
		{"kod olmayan sayı", tracechain.Chain{}, "expected 512 bytes from header", false},
	} {
		if got := dependencyFailed(c.chain, c.msg); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestExceptionDeployBlock(t *testing.T) {
	parts := []string{"v1 (grubun başlangıcından 30 dk ÖNCE)"}
	dep, own := exceptionDeployBlock(parts, true), exceptionDeployBlock(parts, false)
	const head = "\n\nAynı servisin yakın DEPLOY'ları: [v1 (grubun başlangıcından 30 dk ÖNCE)]\n"
	if !strings.HasPrefix(dep, head) || !strings.HasPrefix(own, head) {
		t.Fatalf("deploy kanıtı iki durumda da durmalı:\n%s\n%s", dep, own)
	}
	if strings.Contains(dep, "öne al") || !strings.Contains(dep, "DEPLOY HÜKMÜ (sunucu)") {
		t.Errorf("bağımlılık hatasında deploy öne itilmemeli:\n%s", dep)
	}
	if !strings.HasSuffix(own, "o deploy'u kök neden adayı olarak öne al.") {
		t.Errorf("yerel hatada yönerge aynı kalmalı:\n%s", own)
	}
	if exceptionDeployBlock(nil, true) != "" {
		t.Error("deploy yoksa blok yok")
	}
}

func TestExceptionCountsNamedApart(t *testing.T) {
	tr := ExceptionTrend{Total: 208, Last24: 208, Peak: 6, PeakAtNs: time.Date(2027, 1, 1, 8, 16, 0, 0, time.UTC).UnixNano(), Buckets: 118}
	g := &chstore.ExceptionGroup{Type: "HTTPError", Message: "x", Service: "orders-api", Occurrences: 28}
	p := assembleExceptionPrompt(g, time.UTC, tr.PromptLine(time.UTC), "", "", "", "", "")
	for _, w := range []string{"ham hata kaydı son 24 saatte 208", "occurrences=28 ise yalnız bu grup kaydının kendi sayacıdır, 24 saatlik sayı DEĞİLDİR"} {
		if !strings.Contains(p, w) {
			t.Errorf("%q yok:\n%s", w, p)
		}
	}
}
