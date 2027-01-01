package chstore

import (
	"strings"
	"testing"
	"time"
)

func TestAppOOMKind(t *testing.T) {
	for _, c := range []struct{ typ, msg, stack, want string }{
		{"java.lang.OutOfMemoryError", "Java heap space", "", "heap"},
		{"OutOfMemoryError", "GC overhead limit exceeded", "", "gc"},
		{"java.lang.OutOfMemoryError", "Metaspace", "", "metaspace"},
		{"java.lang.OutOfMemoryError", "unable to create native thread: possibly out of memory", "", "thread"},
		{"java.lang.OutOfMemoryError", "Direct buffer memory", "", "direct"},
		{"java.lang.OutOfMemoryError", "Cannot reserve 65536 bytes of direct buffer memory", "", "direct"},
		{"java.lang.OutOfMemoryError", "", "", "other"},
		{"jakarta.servlet.ServletException", "Handler dispatch failed: java.lang.OutOfMemoryError: Java heap space", "", "heap"},
		{"org.springframework.web.util.NestedServletException", "Handler dispatch failed; nested exception is java.lang.OutOfMemoryError: Metaspace", "", "metaspace"},
		{"System.OutOfMemoryException", "Exception of type 'System.OutOfMemoryException' was thrown.", "at Orders.Load()", "dotnet"},
		// Bozuk resim dosyası: GDI+ aynı tipi atar.
		{"System.OutOfMemoryException", "Out of memory.", "at System.Drawing.Image.FromFile(String filename)", ""},
		// Çağrılan servisin yanıtında geçen metin bu servisin belleği değildir.
		{"HttpServerErrorException", "500: \"java.lang.OutOfMemoryError: Java heap space\"", "", ""},
		{"com.acme.OutOfMemoryErrorHandlerException", "x", "", ""},
		{"java.lang.StackOverflowError", "", "", ""},
	} {
		if got, ok := AppOOMKind(c.typ, c.msg, c.stack); got != c.want || ok != (c.want != "") {
			t.Errorf("%s %q: %q %v, istenen %q", c.typ, c.msg, got, ok, c.want)
		}
	}
}

func TestAppOOMFactsAndSentence(t *testing.T) {
	sec := int64(time.Second)
	hit := func(trace, pod, ns string, at int64) AppOOMHit {
		return AppOOMHit{Service: "orders", TraceID: trace, Pod: pod, Namespace: ns, Kind: "heap", TimeNs: at * sec}
	}
	for _, c := range []struct {
		name     string
		hits     []AppOOMHit
		after    int64
		ok, rep  bool
		sentence string
		key      string
	}{
		{"tek istek, iç içe üç span", []AppOOMHit{hit("a", "p1", "ns", 1), hit("a", "p1", "ns", 2), hit("a", "p1", "ns", 3)}, 0, true, false,
			"orders · uygulamanın belleği bitti (heap doldu): son 30 dk'da 1 istekte, 1 pod: p1.", "h.appOomPods"},
		{"ikinci istek", []AppOOMHit{hit("a", "p1", "ns", 1), hit("b", "p1", "ns", 2)}, 0, true, true, "", ""},
		{"aynı istek, iki pod", []AppOOMHit{hit("a", "p1", "ns", 1), hit("a", "p2", "ns", 2)}, 0, true, true, "", ""},
		{"IIS sunucusu", []AppOOMHit{hit("a", "win-01", "", 1)}, 0, true, false,
			"orders · uygulamanın belleği bitti (heap doldu): son 30 dk'da 1 istekte, 1 sunucu: win-01.", "h.appOomHosts"},
		{"yer bilinmiyor", []AppOOMHit{hit("", "", "", 1)}, 0, true, false,
			"orders · uygulamanın belleği bitti (heap doldu): son 30 dk'da 1 istekte.", "h.appOom"},
		{"dört pod", []AppOOMHit{hit("a", "p1", "n", 1), hit("b", "p2", "n", 1), hit("c", "p3", "n", 1), hit("d", "p4", "n", 1)}, 0, true, true,
			"orders · uygulamanın belleği bitti (heap doldu): son 30 dk'da 4 istekte, 4 pod: p1, p2, p3 +1.", "h.appOomPods"},
		{"önceki Problem'de sayılmış", []AppOOMHit{hit("a", "p1", "ns", 1)}, sec, false, false, "", ""},
		{"başka servis", []AppOOMHit{{Service: "x", TraceID: "a", TimeNs: 1}}, 0, false, false, "", ""},
	} {
		f, ok := SummarizeAppOOM("orders", c.hits, c.after)
		if ok != c.ok || f.Repeated() != c.rep {
			t.Errorf("%s: ok=%v tekrar=%v %+v", c.name, ok, f.Repeated(), f)
		}
		if c.sentence == "" {
			continue
		}
		if got := AppOOMSentence(f); got != c.sentence {
			t.Errorf("%s: %q", c.name, got)
		}
		// Kapanan ikizin eki başlığı bozmaz.
		for _, tail := range []string{"", MergedIntoNote("anomaly-auto:svc:orders")} {
			if _, m := appOOMHeadline(Problem{Service: "orders", Description: c.sentence + tail}); m == nil || m.K != c.key || m.A["kindK"] != "oomk.heap" {
				t.Errorf("%s%s: anahtar %+v", c.name, tail, m)
			}
		}
	}
}

func TestAppOOMPriority(t *testing.T) {
	cfg := DefaultProblemPriority()
	for sev, want := range map[string]string{"warning": "P2", "critical": "P1"} {
		if got, _ := computePriority(Problem{RuleID: RuleAppOOM, Metric: AppOOMMetric, Severity: sev, Value: 400, Threshold: 2, Status: "open"}, 0, cfg); got != want {
			t.Errorf("%s: %s", sev, got)
		}
	}
}

func TestAppOOMSQLBounded(t *testing.T) {
	for _, q := range []string{appOOMCandidatesSQL, appOOMHitsSQL(exFragments(true), true), appOOMHitsSQL(exFragments(false), false)} {
		if !strings.Contains(q, "LIMIT") || !strings.Contains(q, "max_execution_time") || !strings.Contains(q, ">= ") {
			t.Errorf("sınırsız sorgu: %s", q)
		}
	}
	if q := appOOMHitsSQL(exFragments(true), false); strings.Contains(strings.ReplaceAll(strings.ReplaceAll(q, "AS k8s_namespace", ""), "AS k8s_pod", ""), "k8s_") {
		t.Errorf("k8s kolonu olmayan kurulumda okunmaz: %s", q)
	}
}
