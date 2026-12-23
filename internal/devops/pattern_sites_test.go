package devops

import (
	"strings"
	"testing"
)

const chainFrame = "\tat java.base/java.util.function.Consumer.lambda$andThen$0(Consumer.java:65)\n"

func soeStack(frame string, n int) string {
	return "java.lang.StackOverflowError: null\n" + strings.Repeat(frame, n)
}

func TestMatchStackPattern(t *testing.T) {
	fn := "\tat java.base/java.util.function.Function.lambda$andThen$1(Function.java:88)\n"
	or := "\tat java.base/java.util.function.Predicate.lambda$or$2(Predicate.java:101)\n"
	for _, tt := range []struct{ name, stack, want string }{
		{"consumer zinciri", soeStack(chainFrame, 873), "consumer-andthen"},
		{"function zinciri", soeStack(fn, 200), "function-andthen"},
		{"predicate or aranmaz", soeStack(or, 200), ""},
		{"SOE değil", "java.lang.IllegalStateException: x\n" + strings.Repeat(chainFrame, 873), ""},
		{"kısa zincir", soeStack(chainFrame, 5), ""},
		{"uygulama özyinelemesi", soeStack("\tat com.acme.Tree.walk(Tree.java:9)\n", 500), ""},
		{"boş", "", ""},
	} {
		p, ok := MatchStackPattern(tt.stack)
		if p.ID != tt.want || ok != (tt.want != "") {
			t.Errorf("%s: %q %v", tt.name, p.ID, ok)
		}
		if len(p.Searches) > 2 {
			t.Errorf("%s: %d arama, tavan 2", tt.name, len(p.Searches))
		}
	}
}

// clientSrc — tek gövdeli servis sınıfı; body çağrı metodunun içi.
func clientSrc(classAnno, fields, method string) string {
	return "package com.acme.orders;\n\nimport org.springframework.web.client.RestClient;\n\n" + classAnno +
		"\npublic class OrderClient {\n\n" + fields + "\n\n" + method + "\n}\n"
}

func TestFindPatternSites(t *testing.T) {
	const field = "    private final RestClient.Builder restClientBuilder;"
	builder := patternSearch{Call: "configureMessageConverters"}
	self := patternSearch{Call: "andThen", SelfAssign: true}
	for _, tt := range []struct {
		name string
		src  string
		q    patternSearch
		want string // "Sınıf.metot:alan"; "" = yer yok
	}{
		{"paylaşılan alan, istek metodu", clientSrc("@Service", field, `    public Order get(String id) {
        RestClient c = restClientBuilder
            .baseUrl("http://x")
            .configureMessageConverters(cv -> cv.add(json()))
            .build();
        return c.get().retrieve().body(Order.class);
    }`), builder, "OrderClient.get:restClientBuilder"},
		{"this ile, zincirde gövdeli lambda", clientSrc("@Component", field, `    Order get(String id) {
        return this.restClientBuilder.defaultHeaders(h -> { h.add("a", "b"); }).configureMessageConverters(this::cv).build().get();
    }`), builder, "OrderClient.get:restClientBuilder"},
		{"if ve lambda içinde", clientSrc("@Component", field, `    void run(List<String> ids) {
        ids.forEach(id -> { if (id != null) { restClientBuilder.configureMessageConverters(x -> {}); } });
    }`), builder, "OrderClient.run:restClientBuilder"},
		{"anotasyonda süslü parantez", clientSrc("@RestController", field, `    @RequestMapping(value = {"a", "b"})
    public Order get() { return restClientBuilder.configureMessageConverters(x -> {}).build(); }`), builder, "OrderClient.get:restClientBuilder"},
		{"clone() taze kopya", clientSrc("@Service", field, `    Order get() { return restClientBuilder.clone().configureMessageConverters(x -> {}).build(); }`), builder, ""},
		{"RestClient.builder() taze", clientSrc("@Service", field, `    Order get() { return RestClient.builder().configureMessageConverters(x -> {}).build(); }`), builder, ""},
		{"yerel değişken", clientSrc("@Service", "", `    Order get() { RestClient.Builder b = make(); b.configureMessageConverters(x -> {}); return null; }`), builder, ""},
		{"yerel değişken alanı gölgeler", clientSrc("@Service", field, `    Order get() { RestClient.Builder restClientBuilder = make(); restClientBuilder.configureMessageConverters(x -> {}); return null; }`), builder, ""},
		{"parametre alanı gölgeler", clientSrc("@Service", field, `    Order get(RestClient.Builder restClientBuilder) { restClientBuilder.configureMessageConverters(x -> {}); return null; }`), builder, ""},
		{"kurucuda bir kez (doğru kod)", clientSrc("@Service", field, `    public OrderClient(RestClient.Builder b) { this.restClientBuilder = b; this.restClientBuilder.configureMessageConverters(x -> {}); }`), builder, ""},
		{"@Bean metodu", clientSrc("@Component", field, `    @Bean
    public RestClient rc() { return restClientBuilder.configureMessageConverters(x -> {}).build(); }`), builder, ""},
		{"@Configuration sınıfı", clientSrc("@Configuration", field, `    RestClient rc() { return restClientBuilder.configureMessageConverters(x -> {}).build(); }`), builder, ""},
		{"@PostConstruct", clientSrc("@Component", field, `    @PostConstruct
    void start() { restClientBuilder.configureMessageConverters(x -> {}); }`), builder, ""},
		{"alan ilklendiricisi", clientSrc("@Component", field+"\n    private final RestClient rc = restClientBuilder.configureMessageConverters(x -> {}).build();", ""), builder, ""},
		{"yalnız yorumda", clientSrc("@Service", field, `    Order get() { /* restClientBuilder.configureMessageConverters(x) */ return null; }`), builder, ""},
		{"alan kendi üstüne yazıyor", clientSrc("@Service", "    private Consumer<Req> hook = r -> {};", `    void handle(Req r) { this.hook = this.hook.andThen(x -> log(x)); hook.accept(r); }`), self, "OrderClient.handle:hook"},
		{"andThen yerelde", clientSrc("@Service", "    private Consumer<Req> hook = r -> {};", `    void handle(Req r) { Consumer<Req> h = hook.andThen(x -> log(x)); h.accept(r); }`), self, ""},
		{"boş kaynak", "", builder, ""},
		{"kapanmamış kaynak", "class A { RestClient.Builder b; void x() { b.configureMessageConverters(", builder, "A.x:b"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := ""
			for _, s := range FindPatternSites(tt.src, tt.q) {
				got += s.Class + "." + s.Method + ":" + s.Field
				if ln := strings.Split(tt.src, "\n")[s.Line-1]; !strings.Contains(ln, tt.q.Call) {
					t.Errorf("satır %d çağrıyı taşımıyor: %q", s.Line, ln)
				}
			}
			if got != tt.want {
				t.Fatalf("got %q, istenen %q", got, tt.want)
			}
		})
	}
}

func TestPatternWindowLongMethodKeepsCall(t *testing.T) {
	pad := strings.Repeat("        step();\n", 100)
	src := clientSrc("@Service", "    private final RestClient.Builder b;", "    Order get() {\n"+pad+"        b.configureMessageConverters(x -> {});\n"+pad+"        return null;\n    }")
	sites := FindPatternSites(src, patternSearch{Call: "configureMessageConverters"})
	if len(sites) != 1 {
		t.Fatalf("%d yer", len(sites))
	}
	w, ok := PatternWindow(src, sites[0])
	if !ok || w.ToLine-w.FromLine+1 != patternWindowMaxLines || !strings.Contains(w.Content, "configureMessageConverters") {
		t.Fatalf("pencere çağrıyı kaybetti: %d-%d", w.FromLine, w.ToLine)
	}
	if !strings.Contains(w.Signature, "RestClient.Builder b") || w.SignatureLine == 0 {
		t.Fatalf("alan bildirimi yok: %q", w.Signature)
	}
}
