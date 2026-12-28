//go:build windows && integration

package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/collector/pdata/ptrace"
)

// Do traces join? A caller outside IIS (this test) calls an application in one
// pool (64 bit), which calls a page and a WCF service in another pool (32 bit)
// and a service that is not on this server. All of it must be one trace
// without a gap.

// The caller's side of the W3C header, "traceparent: 00-<trace>-<span>-<flags>".
const (
	joinCaller  = "00f067aa0ba902b7"
	joinTrace   = "4bf92f3577b34da6a3ce929d0e0e4736" // recorded by the caller
	joinDropped = "5cf92f3577b34da6a3ce929d0e0e4736" // the caller says: not recorded
	joinOutside = "127.0.0.1:14320"                  // the service elsewhere
)

var joinTraces = []string{joinTrace, joinDropped}

const joinContract = `[System.ServiceModel.ServiceContract(Name = "IEcho", Namespace = "urn:coremetry:it")]
public interface IEcho { [System.ServiceModel.OperationContract] string Say(string what); }
`

// joinPage makes one call of each kind: HttpWebRequest and WCF to the other
// pool, HttpClient, from another thread, to the service elsewhere.
const joinPage = `<%%@ Page Language="C#" %%>
<%%@ Assembly Name="System.Net.Http, Version=4.0.0.0, Culture=neutral, PublicKeyToken=b03f5f7f11d50a3a" %%>
<%%@ Assembly Name="System.ServiceModel, Version=4.0.0.0, Culture=neutral, PublicKeyToken=b77a5c561934e089" %%>
<script runat="server">
%[3]s
</script>
<%%
using (var r = System.Net.WebRequest.Create("%[1]s").GetResponse()) { }
using (var c = new System.Net.Http.HttpClient())
  Response.Write(System.Threading.Tasks.Task.Run(() => c.GetStringAsync("http://%[2]s/")).Result);
var f = new System.ServiceModel.ChannelFactory<IEcho>(new System.ServiceModel.BasicHttpBinding(), new System.ServiceModel.EndpointAddress("%[4]s"));
Response.Write("|" + f.CreateChannel().Say("wcf"));
f.Close(); %%>`

const joinService = `<%@ ServiceHost Language="C#" Service="Echo" %>
` + joinContract + `public class Echo : IEcho { public string Say(string what) { return what + " answered"; } }
`

func (w *iisIT) joinPages() {
	w.t.Helper()
	dir := func(pool string) string { return filepath.Join(w.base, "www", strings.ReplaceAll(pool, " ", "-")) }
	service := strings.Replace(w.url(pay), "default.aspx", "echo.svc", 1)
	writeFile(w.t, filepath.Join(dir(pay), "echo.svc"), joinService)
	writeFile(w.t, filepath.Join(dir(orders), "join.aspx"), fmt.Sprintf(joinPage, w.url(pay), joinOutside, joinContract, service))
}

// joinSpan is what is needed of a span to follow a trace.
type joinSpan struct {
	service, scope, name, id, parent string
	kind                             ptrace.SpanKind
}

func (s *traceSink) keep(service string, rs ptrace.ResourceSpans) {
	for _, ss := range rs.ScopeSpans().All() {
		for _, sp := range ss.Spans().All() {
			if id := sp.TraceID().String(); slices.Contains(joinTraces, id) {
				s.spans[id] = append(s.spans[id], joinSpan{service, ss.Scope().Name(), sp.Name(), sp.SpanID().String(), sp.ParentSpanID().String(), sp.Kind()})
			}
			if service == sqlService {
				s.sql = append(s.sql, newSQLStep(rs, ss.Scope().Name(), sp))
			}
		}
	}
}

func (s *traceSink) of(trace string) []joinSpan {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.spans[trace])
}

// outside is the service that is not on this server, say a Java one: it keeps
// the trace headers it gets.
type outside struct {
	mu  sync.Mutex
	got []string
}

func (w *iisIT) startOutside() *outside {
	w.t.Helper()
	o := &outside{}
	l, err := net.Listen("tcp", joinOutside)
	if err != nil {
		w.t.Fatal(err)
	}
	hs := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		o.mu.Lock()
		o.got = append(o.got, r.Header.Get("traceparent"))
		o.mu.Unlock()
		_, _ = io.WriteString(rw, "outside")
	})}
	go func() { _ = hs.Serve(l) }()
	w.t.Cleanup(func() { _ = hs.Close() })
	return o
}

// callJoin sends one request with the caller's header and returns what the
// service elsewhere got for it.
func (w *iisIT) callJoin(o *outside, trace, flags string) (header []string) {
	w.t.Helper()
	req, err := http.NewRequest(http.MethodGet, strings.Replace(w.url(orders), "default.aspx", "join.aspx", 1), nil)
	if err != nil {
		w.t.Fatal(err)
	}
	req.Header.Set("traceparent", "00-"+trace+"-"+joinCaller+"-"+flags)
	resp, err := (&http.Client{Timeout: 90 * time.Second}).Do(req)
	if err != nil {
		w.t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(string(b)) != "outside|wcf answered" {
		w.t.Fatalf("join.aspx: %s\n%s", resp.Status, b)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	got := o.got
	o.got = nil
	if len(got) != 1 {
		w.t.Fatalf("the service outside was called %d times: %q", len(got), got)
	}
	return strings.Split(got[0], "-")
}

func (w *iisIT) joins(sink *traceSink) {
	w.t.Helper()
	o := w.startOutside()

	// A caller that does not record: the ID is passed on, and so is its word.
	// First, so that its spans, if there were any, are here before the others.
	if h := w.callJoin(o, joinDropped, "00"); len(h) != 4 || h[1] != joinDropped || h[3] != "00" {
		w.t.Errorf("not recorded by the caller: traceparent to the service outside is %q", h)
	}

	h := w.callJoin(o, joinTrace, "01")
	if len(h) != 4 || h[1] != joinTrace || h[3] != "01" {
		w.t.Fatalf("traceparent to the service outside is %q, want trace %s", h, joinTrace)
	}
	gap := ""
	for end := time.Now().Add(90 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Second) {
		if gap = joinGap(sink.of(joinTrace), h[2]); gap == "" {
			break
		}
	}
	for _, s := range sink.of(joinTrace) {
		w.t.Logf("span %s ← %s  %-9s %-8s %s [%s]", s.id, s.parent, s.service, s.kind, s.name, s.scope)
	}
	if gap != "" {
		w.t.Errorf("the traces do not join: %s", gap)
	}
	if n := len(sink.of(joinDropped)); n > 0 {
		w.t.Errorf("%d spans of a trace the caller does not record", n)
	}
}

// joinGap says what is missing for one trace without a gap, "" = nothing.
// outsideParent is the span the service elsewhere was told as its parent.
func joinGap(spans []joinSpan, outsideParent string) string {
	byID := map[string]joinSpan{}
	for _, s := range spans {
		byID[s.id] = s
	}
	fromCaller, page, wcf := 0, false, false
	for _, s := range spans {
		p, known := byID[s.parent]
		switch {
		case s.parent == joinCaller:
			fromCaller++
			if s.service != "itorders" || s.kind != ptrace.SpanKindServer {
				return fmt.Sprintf("%s of %s hangs on the caller", s.name, s.service)
			}
		case !known:
			return fmt.Sprintf("the parent %q of %s (%s) is not in the trace", s.parent, s.name, s.service)
		case s.service == "it-pay" && p.service == "itorders":
			if s.kind != ptrace.SpanKindServer || p.kind != ptrace.SpanKindClient {
				return fmt.Sprintf("%s (%s) → %s (%s) is no call", p.name, p.kind, s.name, s.kind)
			}
			page = true
		}
		wcf = wcf || s.service == "it-pay" && s.kind == ptrace.SpanKindServer && strings.HasSuffix(s.scope, ".Wcf")
	}
	switch out, ok := byID[outsideParent]; {
	case fromCaller != 1:
		return fmt.Sprintf("%d spans hang on the caller, want 1", fromCaller)
	case !page:
		return "no span of the other pool"
	case !wcf:
		return "no span of the WCF service"
	case !ok || out.service != "itorders" || out.kind != ptrace.SpanKindClient:
		return "the service outside got a parent that is not the call to it"
	}
	return ""
}
