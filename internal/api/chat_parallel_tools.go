package api

// chat_parallel_tools.go — v0.10.2493 (docs/audit/cosre-convergence-audit.md
// C6, karar K2 a): aynı model turundaki salt-okur yerli araç çağrıları
// eşzamanlı yürür; görünen her şey ÇAĞRI SIRASINDA kalır.
//
// Yöntem — handler düzeyinde ön-yürütme. Döngü (copilot_chat.go) çağrıları
// bugünkü gibi sırayla işler: çip, Executor.Call (iptal → bilinmeyen → tekrar
// muhafızı → kapsam → onay → span → bütçe → JSON → audit), step-result,
// bloklar, bütçe, konuşmaya eklenen sonuç. Değişen tek şey: turun başında
// uygun çağrıların HAM handler'ı arka planda (en çok parallelToolsMax) başlar;
// Executor sırası gelen çağrıda handler'a ulaştığında sarmalayıcı
// (prefetchHandler) hazır sonucu bekleyip verir. Executor handler'a başka
// baytla ulaşırsa (kapsam argümanı değiştirdi) ya da hiç ulaşmazsa (kayıt,
// tekrar, kapsam reddi, iptal) ön sonuç kullanılmaz; doğruluk tahmine bağlı
// değil, tahmin yalnız boşa okuma maliyeti.
//
// emit tek goroutine kuralı: arka plan goroutine'leri emit ETMEZ; emit eden
// sarmalayıcılar (kod okuması, bileşik araç ilerlemesi) ya bu sarmalayıcının
// DIŞINDA kalır (Executor akışında, koordinatörde) ya da araç uygun sayılmaz.
//
// Uygunluk kuralı (en basit güvenli kural): turda ≥2 çağrı ve HER çağrı
// parallelToolEligible ise tur eşzamanlı; tek bir uygunsuz çağrı (dış MCP,
// onay-kapılı, bağlam aracı, bileşik kanıt aracı, kod aracı, bilinmeyen ad),
// bekleyen onay ya da açık kapsam kapısı turu BÜTÜNÜYLE sıralı bırakır.

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	agenttools "github.com/cilcenk/coremetry/internal/ai/agent/tools"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// parallelToolsMax — K2 (a): aynı anda en çok 4 handler.
const parallelToolsMax = 4

// parallelToolEligible — SAF: yerli, onaysız, durum yazmayan, emit etmeyen araç.
func parallelToolEligible(name string, schemas map[string]map[string]any, external, gated map[string]bool) bool {
	if _, native := schemas[name]; !native || external[name] || gated[name] {
		return false
	}
	// read_stored_result (C5) alışveriş deposunu okur; deponun yazımı ve
	// tahliyesi sıralı döngüde (srs.clampForLoop) olur — erken okuma sıralı
	// koşudan farklı sonuç verebilir, o yüzden ön-yürütülmez.
	return !mcptools.ConversationStateTools[name] && !mcptools.IsCompositeEvidenceTool(name) && !isCodeReadTool(name) &&
		name != mcptools.ReadStoredResultToolName &&
		name != mcptools.LoadSkillToolName // v0.10.2501 — load_skill'i döngü sıralı gövdede cevaplar
}

// parallelCand — plan girdisi (bir çağrı).
type parallelCand struct {
	Key      string // tekrar muhafızı anahtarı (ad + kanonik argüman)
	Eligible bool
	Served   bool // kayıttan karşılanacak (handler koşmaz)
	Repeated bool // önceki turlarda görüldü (handler koşmaz)
}

// parallelPlan — SAF: ön-yürütülecek çağrı indeksleri (çağrı sırasıyla).
// nil → tur sıralı. Turda ikinci kopya ön-yürütülmez: Executor onu bugünkü
// gibi tekrar muhafızıyla karşılar.
func parallelPlan(cs []parallelCand) []int {
	if len(cs) < 2 {
		return nil
	}
	for _, c := range cs {
		if !c.Eligible {
			return nil
		}
	}
	var idx []int
	seen := map[string]bool{}
	for i, c := range cs {
		if c.Served || c.Repeated || seen[c.Key] {
			continue
		}
		seen[c.Key] = true
		idx = append(idx, i)
	}
	if len(idx) < 2 {
		return nil
	}
	return idx
}

// parallelToolsOn — ayar (cosre_conversation.parallelTools). Konuşma kipi
// eval koşusunda araçlar sahte ve çağrı kaydı sıraya bağlı → sıralı.
func parallelToolsOn(evm *chatEvalMode) bool {
	return chstore.CurrentCosreConversation().ParallelTools && (evm == nil || evm.Conversation == nil)
}

// parallelTools — alışveriş düzeyi; nil = kapalı (byName'e dokunulmadı).
type parallelTools struct {
	inner    map[string]mcp.ToolHandler // sarmalayıcının içindeki handler (ön-yürütme bunu koşar)
	schemas  map[string]map[string]any
	external map[string]bool
	gated    map[string]bool
}

// newParallelTools — on=false → nil ve byName aynen (bayt-aynı yol). Açıkken
// uygun araçların handler'ı prefetchHandler ile sarılır; sarmalayıcı ctx'te
// ön sonuç yoksa handler'ı aynen çağırır.
func newParallelTools(on bool, byName map[string]mcp.ToolHandler, schemas map[string]map[string]any, external, gated map[string]bool) *parallelTools {
	if !on {
		return nil
	}
	p := &parallelTools{inner: map[string]mcp.ToolHandler{}, schemas: schemas, external: external, gated: gated}
	for n, h := range byName {
		if h == nil || !parallelToolEligible(n, schemas, external, gated) {
			continue
		}
		p.inner[n] = h
		byName[n] = prefetchHandler(n, h)
	}
	return p
}

type toolFutureKey struct{}

// toolFuture — bir çağrının arka plan yürütmesi. done kapanınca out/err/dur/
// panik alanları sabittir (kanal happens-before sağlar).
type toolFuture struct {
	name  string
	args  json.RawMessage // Executor'ın handler'a vereceği tahmini bayt
	peers int             // turda eşzamanlı yürüyen çağrı sayısı (span özniteliği)
	done  chan struct{}

	out      any
	err      error
	dur      time.Duration
	panicked bool
	panicV   any

	served bool // yalnız koordinatör: sonuç Executor'a verildi
}

// take — sonucu bekler; Executor'ın ctx'i (iptal / bütçe) önce biterse bugünkü
// gibi ctx hatası. Handler panik ettiyse panik koordinatörde yeniden atılır
// (bugün Executor.Call içinden yükselen panikle aynı yer).
func (f *toolFuture) take(ctx context.Context) (any, error) {
	select {
	case <-f.done:
	default:
		select {
		case <-f.done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	f.served = true
	trace.SpanFromContext(ctx).SetAttributes( // ai.tool span'ı (Executor açtı)
		attribute.Int("coremetry.ai.tool.parallel", f.peers),
		attribute.Int64("coremetry.ai.tool.prefetch_ms", f.dur.Milliseconds()))
	if f.panicked {
		panic(f.panicV)
	}
	return f.out, f.err
}

func prefetchHandler(name string, h mcp.ToolHandler) mcp.ToolHandler {
	return func(ctx context.Context, args json.RawMessage) (any, error) {
		if f, _ := ctx.Value(toolFutureKey{}).(*toolFuture); f != nil && !f.served && f.name == name && bytes.Equal(f.args, args) {
			return f.take(ctx)
		}
		return h(ctx, args)
	}
}

// parallelTurnIn — turun girdisi.
type parallelTurnIn struct {
	Run     []copilot.ToolCall
	ArgsOf  func(copilot.ToolCall) (json.RawMessage, mcptools.ScopeApplied) // döngünün argüman kurucusu (aynı fonksiyon)
	Exec    *agenttools.Executor
	Served  func(name string, cargs []byte) bool // kayıttan karşılanır mı (SAF)
	Blocked bool                                 // bekleyen onay ya da açık kapsam kapısı
}

// parallelTurn — bir turun ön-yürütmesi; nil = sıralı (bugünkü yol).
type parallelTurn struct {
	cargs   []json.RawMessage
	applied []mcptools.ScopeApplied
	futs    []*toolFuture // Run indeksiyle; nil = ön-yürütülmedi
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

// parallelBlockedByScope — S1 kapsam kapısı açıkken kapı kararı yan etkili
// (gölge sayımı); tur sıralı kalır.
func parallelBlockedByScope(p *v2LoopPlan) bool { return p != nil && p.Gate != nil }

// start — koordinatörde çağrılır. ctx, döngünün Executor'a verdiği ctx ile
// aynı değerleri taşır (kanıt ölçeği). Ön-yürütme çağrı sırasıyla başlar.
func (p *parallelTools) start(ctx context.Context, in parallelTurnIn) *parallelTurn {
	if p == nil || in.Blocked || len(in.Run) < 2 || in.Exec == nil || ctx.Err() != nil {
		return nil
	}
	for _, tc := range in.Run {
		if !parallelToolEligible(tc.Name, p.schemas, p.external, p.gated) {
			return nil // ad tek başına yeter: argüman kurulmadan sıralı
		}
	}
	t := &parallelTurn{cargs: make([]json.RawMessage, len(in.Run)), applied: make([]mcptools.ScopeApplied, len(in.Run)), futs: make([]*toolFuture, len(in.Run))}
	cs := make([]parallelCand, len(in.Run))
	norm := make([]json.RawMessage, len(in.Run))
	for k, tc := range in.Run {
		t.cargs[k], t.applied[k] = in.ArgsOf(tc)
		norm[k] = in.Exec.NormalizeArgs(tc.Name, t.cargs[k])
		cs[k] = parallelCand{Key: agenttools.RepeatCallKey(tc.Name, norm[k]), Eligible: p.inner[tc.Name] != nil,
			Served: in.Served != nil && in.Served(tc.Name, t.cargs[k]), Repeated: in.Exec.WouldRepeat(tc.Name, t.cargs[k])}
	}
	idx := parallelPlan(cs)
	if idx == nil {
		return nil // döngü argümanı kendisi kurar (bugünkü yol)
	}
	budget := in.Exec.Budget()
	pctx, cancel := context.WithCancel(ctx)
	t.cancel = cancel
	order := make([]*toolFuture, 0, len(idx))
	for _, k := range idx {
		f := &toolFuture{name: in.Run[k].Name, args: norm[k], peers: len(idx), done: make(chan struct{})}
		t.futs[k] = f
		order = append(order, f)
	}
	sem := make(chan struct{}, parallelToolsMax)
	t.wg.Add(1)
	go func() { // dağıtıcı: çağrı sırasıyla, en çok parallelToolsMax eşzamanlı
		defer t.wg.Done()
		for _, f := range order {
			select {
			case sem <- struct{}{}:
			case <-pctx.Done():
				f.err = pctx.Err() // Executor iptali kendisi görür; bu sonuç alınmaz
				close(f.done)
				continue
			}
			t.wg.Add(1)
			go t.run(pctx, f, p.inner[f.name], budget, sem)
		}
	}()
	return t
}

func (t *parallelTurn) run(ctx context.Context, f *toolFuture, h mcp.ToolHandler, budget time.Duration, sem chan struct{}) {
	defer t.wg.Done()
	defer func() { <-sem }()
	defer close(f.done)
	defer func() {
		if r := recover(); r != nil {
			f.panicked, f.panicV = true, r
			log.Printf("[chat] eşzamanlı araç panik etti (%s): %v", f.name, r)
		}
	}()
	hctx, hcancel := context.WithTimeout(ctx, budget) // runTool ile aynı bütçe
	defer hcancel()
	t0 := time.Now()
	f.out, f.err = h(hctx, f.args)
	f.dur = time.Since(t0)
}

// loopToolArgs — döngünün argüman kurucusunun (copilot_chat.go: applyScreenContext
// + applyUserScope) ön-yürütme kopyası. İkisi ayrışırsa Executor handler'a başka
// baytla ulaşır ve sarmalayıcı handler'ı sırayla koşar: yanlış değil, yalnız yavaş.
func loopToolArgs(tc copilot.ToolCall, schemas map[string]map[string]any, sc toolScreenScope, v2p *v2LoopPlan, now time.Time) (json.RawMessage, mcptools.ScopeApplied) {
	cargs, applied := applyScreenContext(tc.Name, tc.Input, schemas[tc.Name], sc, now)
	if v2p != nil {
		cargs, _ = applyUserScope(tc.Name, cargs, schemas[tc.Name], v2p.Scope)
	}
	return cargs, applied
}

// argsFor — eşzamanlı turda ön-yürütmenin kurduğu argüman (çip, muhafız ve
// handler aynı baytı görür); sıralı turda döngünün kurduğu aynen.
func (t *parallelTurn) argsFor(k int, cargs json.RawMessage, applied mcptools.ScopeApplied) (json.RawMessage, mcptools.ScopeApplied) {
	if t != nil && k < len(t.cargs) {
		return t.cargs[k], t.applied[k]
	}
	return cargs, applied
}

func (t *parallelTurn) future(k int) *toolFuture {
	if t == nil || k >= len(t.futs) {
		return nil
	}
	return t.futs[k]
}

// withFuture — k. çağrının ön sonucu ctx'te; Executor.Call handler'a bu ctx'ten
// türeyen ctx'i verir, sarmalayıcı oradan okur.
func (t *parallelTurn) withFuture(ctx context.Context, k int) context.Context {
	if f := t.future(k); f != nil {
		return context.WithValue(ctx, toolFutureKey{}, f)
	}
	return ctx
}

// realDuration — ön sonuç kullanıldıysa süre handler'ın gerçek süresi (bekleme değil).
func (t *parallelTurn) realDuration(k int, oc agenttools.Outcome) agenttools.Outcome {
	if f := t.future(k); f != nil && f.served && oc.Executed {
		oc.Duration = f.dur
	}
	return oc
}

// close — tur sonu: kullanılmayan ön-yürütmeler iptal, goroutine'ler beklenir
// (alışverişten taşan handler yok).
func (t *parallelTurn) close() {
	if t == nil {
		return
	}
	t.cancel()
	t.wg.Wait()
}
