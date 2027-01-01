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
		{"java.util.concurrent.ExecutionException", "java.lang.OutOfMemoryError: unable to create new native thread", "", "thread"},
		// Çağrılan servisin Spring yanıtı, çağıranın hatasında.
		{"org.springframework.web.client.HttpServerErrorException$InternalServerError", `500 : "{"message":"Handler dispatch failed; nested exception is java.lang.OutOfMemoryError: Java heap space"}"`, "", ""},
		{"java.util.concurrent.CompletionException", `com.acme.RemoteException: 500 nested exception is java.lang.OutOfMemoryError: Java heap space`, "", ""},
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
	hit := func(trace, pod, ns string, at int64) ExcGroup {
		return ExcGroup{Service: "orders", Traces: []string{trace}, Requests: 1, Count: 1, Key: "k", Pod: pod, Namespace: ns, Kind: "heap", FirstNs: at * sec, LastNs: at * sec}
	}
	for _, c := range []struct {
		name     string
		hits     []ExcGroup
		after    int64
		ok, rep  bool
		sentence string
		key      string
	}{
		{"tek istek, iç içe üç span", []ExcGroup{hit("a", "p1", "ns", 1), hit("a", "p1", "ns", 2), hit("a", "p1", "ns", 3)}, 0, true, false,
			"orders · uygulamanın belleği bitti (heap doldu): son 30 dk'da 1 istekte, 1 pod: p1.", "h.appOomPods"},
		{"ikinci istek", []ExcGroup{hit("a", "p1", "ns", 1), hit("b", "p1", "ns", 2)}, 0, true, true, "", ""},
		{"aynı istek, iki pod", []ExcGroup{hit("a", "p1", "ns", 1), hit("a", "p2", "ns", 2)}, 0, true, true, "", ""},
		{"IIS sunucusu", []ExcGroup{hit("a", "win-01", "", 1)}, 0, true, false,
			"orders · uygulamanın belleği bitti (heap doldu): son 30 dk'da 1 istekte, 1 sunucu: win-01.", "h.appOomHosts"},
		{"yer bilinmiyor", []ExcGroup{hit("", "", "", 1)}, 0, true, false,
			"orders · uygulamanın belleği bitti (heap doldu): son 30 dk'da 1 istekte.", "h.appOom"},
		{"dört pod", []ExcGroup{hit("a", "p1", "n", 1), hit("b", "p2", "n", 1), hit("c", "p3", "n", 1), hit("d", "p4", "n", 1)}, 0, true, true,
			"orders · uygulamanın belleği bitti (heap doldu): son 30 dk'da 4 istekte, 4 pod: p1, p2, p3 +1.", "h.appOomPods"},
		{"önceki Problem'de sayılmış", []ExcGroup{hit("a", "p1", "ns", 1)}, sec, false, false, "", ""},
		{"başka servis", []ExcGroup{{Service: "x", Traces: []string{"a"}, Requests: 1, LastNs: 1}}, 0, false, false, "", ""},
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
	for _, q := range []string{excCandidatesSQL(appOOMSpec), excHitsSQL(appOOMSpec, exFragments(true), true), excHitsSQL(appOOMSpec, exFragments(false), false),
		excCandidatesSQL(dbMissingSpec), excHitsSQL(dbMissingSpec, exFragments(true), true)} {
		if !strings.Contains(q, "LIMIT") || !strings.Contains(q, "max_execution_time") || !strings.Contains(q, ">= ") {
			t.Errorf("sınırsız sorgu: %s", q)
		}
	}
	if q := excHitsSQL(appOOMSpec, exFragments(true), false); strings.Contains(strings.ReplaceAll(strings.ReplaceAll(q, "AS k8s_namespace", ""), "AS k8s_pod", ""), "k8s_") {
		t.Errorf("k8s kolonu olmayan kurulumda okunmaz: %s", q)
	}
}

func TestExcRequestsAndKinds(t *testing.T) {
	g := func(key, pod, kind, obj string, n, reqs uint64, traces ...string) ExcGroup {
		return ExcGroup{Service: "s", Pod: pod, Key: key, Kind: kind, Object: obj, Count: n, Requests: reqs, Traces: traces, FirstNs: 10, LastNs: 20}
	}
	for _, c := range []struct {
		name      string
		gs        []ExcGroup
		after     int64
		reqs      int
		kind, obj string
	}{
		// Aynı istek hem JDBC hem giriş span'inde: bir istek.
		{"iç içe iki hata metni", []ExcGroup{g("a", "p", "k", "", 1, 1, "t1"), g("b", "p", "k", "", 1, 1, "t1")}, 0, 1, "k", ""},
		// Örnekler tam değil: aynı hatanın pod toplamı, iki metin iki kat saymaz.
		{"çok istek", []ExcGroup{g("a", "p1", "k", "", 9, 9000, "t1"), g("a", "p2", "k", "", 9, 1000, "t2"), g("b", "p1", "k", "", 9, 9000, "t1")}, 0, 10000, "k", ""},
		// Tür ile ad aynı hatadan gelir.
		{"iki ayrı hata", []ExcGroup{g("a", "p", "table ORA-00942", "ORDERS", 2, 2, "1", "2"), g("b", "p", "column ORA-00904", "O.STATUS", 3, 1, "3")}, 0, 3, "column ORA-00904", "O.STATUS"},
		{"eşiğin iki yanı", []ExcGroup{g("a", "p", "k", "", 9, 9, "1", "2")}, 15, 1, "k", ""},
	} {
		f, _ := SummarizeAppOOM("s", c.gs, c.after)
		if f.Requests != c.reqs || f.Kind != c.kind || f.Object != c.obj {
			t.Errorf("%s: %+v", c.name, f)
		}
	}
}
