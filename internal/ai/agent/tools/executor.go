// Package tools — v0.10.536 (CoSRE v2 Faz 2.3): tool YÜRÜTME tek yol.
//
// Sohbet döngüsü (api/copilot_chat.go) bilinmeyen ad, tekrar muhafızı,
// zaman bütçesi, JSON'lama, hata sözleşmesi (mcp.ToolErrorJSON), ai.tool
// span'ı ve audit satırını döngü gövdesine elle diziyordu; explain/insight
// yolları tool çağıramıyordu. Executor bu diziyi tek yerde tutar; çağıran
// yalnız Outcome'u yayınlar (çip, kanıt, köprü) ve konuşmaya ekler.
//
// Scope — Faz 2'de KISITSIZ (Unrestricted): G13 (LDAP grup → cluster/
// namespace) kararı gelince Constrain doldurulur; tool argümanı sunucuda
// daraltılır, prompt'a yazılmaz.
package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/mcp"
)

// Handler — mcp.ToolHandler ile aynı imza (sohbet byName haritası).
type Handler = mcp.ToolHandler

// Scope — kullanıcı veri kapsamı; Constrain argümanı daraltır ya da
// çağrıyı reddeder (hata metni modele ToolErrorJSON ile gider).
type Scope interface {
	Constrain(ctx context.Context, name string, args json.RawMessage) (json.RawMessage, error)
}

// Unrestricted — bugünkü davranış: kapsam yok.
type Unrestricted struct{}

func (Unrestricted) Constrain(_ context.Context, _ string, args json.RawMessage) (json.RawMessage, error) {
	return args, nil
}

// Hooks — gözlem kancaları; nil alan = atla.
type Hooks struct {
	// Span — ai.tool span'ı: yürütmeyi sarar, bayt + ok ile kapanır.
	Span func(ctx context.Context, name string, external bool) (context.Context, func(bytes int, isErr bool))
	// Audit — yürütülen her çağrı (başarısız dâhil); yürütülmeyenler (bilinmeyen/tekrar) hariç.
	Audit func(name string, args json.RawMessage, dur time.Duration, err error, bytes int)
	// Approve — agent-core S4: kapsam/şema SONRASI (çalışacak argümanla) insan
	// onayı kararı. nil = bugünkü yol (onay yok). ApprovalAsk → handler
	// ÇAĞRILMAZ, span/audit yok; Outcome{Kind: KindApproval, Args: cargs}.
	Approve func(ctx context.Context, name string, cargs json.RawMessage) ApprovalDecision
}

// ApprovalDecision — Hooks.Approve sonucu.
type ApprovalDecision int

const (
	// ApprovalAllow — onay gerekmez (ya da önceden verildi): çağrı yürür.
	ApprovalAllow ApprovalDecision = iota
	// ApprovalAsk — çağrı durur; döngü operatörden onay ister.
	ApprovalAsk
	// ApprovalDeny — v0.10.2494 (cosre-convergence-audit C7, K5 a): çağrı
	// onay ister ama bu oturumda onay verilemez (rol, v1, ai.toolApproval
	// kapalı). Handler ÇAĞRILMAZ; Outcome{Kind: KindApprovalUnavailable}.
	// Kapalı-başarısız: onaysız yürütme yok.
	ApprovalDeny
)

// ApprovalRequiredJSON — onay bekleyen çağrının modele giden sonucu
// (mcp.ToolErrorJSON alanları). Döngü onay bekleyince modeli yeniden
// çağırmaz; metin geçmişte kalırsa model aracı tekrar denememeli.
const ApprovalRequiredJSON = `{"error":"approval_required","retryable":false,` +
	`"hint":"Bu araç operatör onayı ister; onay kartı operatöre gösterildi. ` +
	`Aynı çağrıyı tekrarlama."}`

// ApprovalUnavailableJSON — v0.10.2494: onay isteyen ama onayı bu oturumda
// verilemeyen çağrının modele giden sonucu (yürütülmedi).
const ApprovalUnavailableJSON = `{"error":"approval_unavailable","retryable":false,` +
	`"hint":"Bu dış araç operatör onayı ister ve bu oturumda onay verilemiyor ` +
	`(CoSRE v2, ai.toolApproval açık ve rol en az editor gerekir). Araç çalıştırılmadı; ` +
	`çağrıyı tekrarlama, operatöre aracın onaysız çalıştırılmadığını söyle."}`

// Outcome.Kind değerleri. v0.10.948 — adlandırıldı: sohbet döngüsü ve trace
// incelemesi yürütülmeyen çağrının NEDENİNİ (step-result skipped) buradan okur.
const (
	KindOK       = "ok"
	KindError    = "error"
	KindUnknown  = "unknown"
	KindRepeated = "repeated"
	KindScope    = "scope"
	// KindCancelled — v0.10.948: ctx çağrıdan ÖNCE bitmişti (istemci iptali ya da
	// alışveriş tavanı); handler hiç çağrılmadı.
	KindCancelled = "cancelled"
	// KindBadArgs — v0.10.1456 (C1): SchemaScope enforce kipinde argüman
	// şemaya uymadı (mcp.ArgIssuesErr); handler çağrılmadı, hak yine düşer.
	// KindScope'tan ayrı: döngü/sohbet muhasebesi "kapsam reddi" ile "model
	// argümanı yanlış yazdı"yı ayırt eder.
	KindBadArgs = "bad_args"
	// KindApproval — agent-core S4: Hooks.Approve onay istedi; handler
	// çağrılmadı. Outcome.Args çalışacak argümandır (onay jetonunun digest'i).
	KindApproval = "approval_required"
	// KindApprovalUnavailable — v0.10.2494: Hooks.Approve ApprovalDeny döndü;
	// handler çağrılmadı (dış MCP aracı onay ister, onay verilemez).
	KindApprovalUnavailable = "approval_unavailable"
)

// Outcome — bir çağrının sonucu.
type Outcome struct {
	// Content — modele giden metin: JSON sonuç, ToolErrorJSON, RepeatedCallJSON ya da UnknownToolJSON.
	Content string
	IsError bool
	// Executed — handler gerçekten koştu (bilinmeyen ad, tekrar, kapsam reddi,
	// iptal: false; süre yazılmaz).
	Executed bool
	// Kind — ok | error | unknown | repeated | scope | cancelled | bad_args | approval_required
	Kind     string
	Duration time.Duration
	Err      error
	// Args — yalnız KindApproval: kapsam/şema sonrası çalışacak argüman
	// (operatörün onaylayacağı ve jetonun bağlandığı bayt).
	Args json.RawMessage
}

type Executor struct {
	byName   map[string]Handler
	external map[string]bool
	seen     map[string]bool
	budget   time.Duration
	hooks    Hooks
	scope    Scope
	// schemas — v0.10.2201: araç adı → InputSchema; sayı-metin düzeltmesi
	// (mcp.CoerceNumericArgs) doğrulama kipinden BAĞIMSIZ uygulanır.
	schemas map[string]map[string]any
	// retryOnce — v0.10.2533 (chat-improvement dilim 5): son yürütmesi
	// yeniden denenebilir hata (ToolError.Retryable) olan özdeş çağrı BİR
	// kez daha yürür. false = bugünkü muhafız (her tekrar reddedilir).
	retryOnce bool
	// retryOK — tekrar anahtarı → bir sonraki özdeş çağrı yürüyebilir;
	// kullanılınca silinir. retried — hakkını kullanmış anahtarlar (ikinci
	// yeniden denenebilir hata yeni hak açmaz).
	retryOK, retried map[string]bool
}

// WithRetryOnce — v0.10.2533: yeniden denenebilir hatadan sonra özdeş
// çağrıya tek yürütme hakkı (cosre_conversation.toolRetry).
func (x *Executor) WithRetryOnce(on bool) *Executor {
	x.retryOnce = on
	return x
}

// retryAllowed — muhafız anahtarının bekleyen yeniden deneme hakkı var mı.
func (x *Executor) retryAllowed(key string) bool {
	return x.retryOnce && x.retryOK[key]
}

// WithSchemas — v0.10.2201: yerli araçların şemaları (dış MCP aracı yok).
func (x *Executor) WithSchemas(schemas map[string]map[string]any) *Executor {
	x.schemas = schemas
	return x
}

type strictArgsKey struct{}

// WithStrictArgs — modelin çağrısında şemada olmayan alan sessizce yutulmaz;
// araç koşmaz, hangi alanın desteklenmediği hata olarak döner. Sunucunun
// kendi kurduğu çağrılar ve v1 bu işareti taşımaz.
func WithStrictArgs(ctx context.Context, on bool) context.Context {
	if !on {
		return ctx
	}
	return context.WithValue(ctx, strictArgsKey{}, true)
}

// NewExecutor — byName yürütme haritası, external köken etiketi (ai.tool
// origin). Bütçe mcp.ToolCallBudget (telle aynı).
func NewExecutor(byName map[string]Handler, external map[string]bool, hooks Hooks) *Executor {
	return &Executor{byName: byName, external: external, seen: map[string]bool{}, budget: mcp.ToolCallBudget, hooks: hooks, scope: Unrestricted{}}
}

// WithScope — kapsam enjeksiyonu (G13); nil = kısıtsız.
func (x *Executor) WithScope(s Scope) *Executor {
	if s != nil {
		x.scope = s
	}
	return x
}

// WithBudget — testler ve ileride yüzey-başına bütçe.
func (x *Executor) WithBudget(d time.Duration) *Executor {
	if d > 0 {
		x.budget = d
	}
	return x
}

// catalog — yürütme haritasının adları (öneri adayları; sıra önemsiz,
// NearestToolNames deterministik sıralar).
func (x *Executor) catalog() []string {
	out := make([]string, 0, len(x.byName))
	for n := range x.byName {
		out = append(out, n)
	}
	return out
}

// Known — ad katalogda mı.
func (x *Executor) Known(name string) bool { _, ok := x.byName[name]; return ok }

// Call — sıra sözleşmesi (chat döngüsünün eski gövdesiyle birebir):
// iptal → bilinmeyen → tekrar muhafızı → kapsam → onay (S4) → span aç → bütçeli
// yürütme → JSON'la / ToolErrorJSON → span kapat(bayt, ok) → audit.
func (x *Executor) Call(ctx context.Context, name string, args json.RawMessage) Outcome {
	// v0.10.948 — İPTAL HER ÇAĞRIDAN ÖNCE. Eskiden bitmiş ctx ile de handler
	// koşuyordu: sürücü "cancelled" ile hızlı düşse de bir span + audit satırı +
	// kısmi CH/ES isteği bırakıyordu ve tur kalan çağrıları sırayla yakıyordu.
	// En başta: tekrar muhafızı yürümeyen çağrıyı "görüldü" diye kaydetmesin.
	if cerr := ctx.Err(); cerr != nil {
		return Outcome{Content: mcp.ToolErrorJSON(cerr), IsError: true, Kind: KindCancelled, Err: cerr}
	}
	h, found := x.byName[name]
	if !found {
		// v0.10.2320 — diğer araç hatalarıyla aynı ToolError biçimi + en yakın
		// adlar YALNIZ bu yürütücünün kataloğundan (alışverişte sunulan adlar;
		// daraltılmış katalogdan düşen araç önerilmez). Tekrar muhafızı ve
		// bütçe sayımı değişmedi: çağrı yine yürütülmez, "görüldü" yazılmaz.
		return Outcome{Content: mcp.UnknownToolJSON(name, mcp.NearestToolNames(name, x.catalog())), IsError: true, Kind: KindUnknown}
	}
	// v0.10.2201 — şema integer/number derken metin gelen sayı ("3600")
	// doğrulamadan ve tekrar muhafızından ÖNCE sayıya çevrilir: yerel
	// modellerin sık hatası bad_args / decode hatası olmasın, "3600" ile
	// 3600 aynı çağrı sayılsın.
	if sc, ok := x.schemas[name]; ok {
		args, _ = mcp.CoerceNumericArgs(sc, args)
	}
	// v0.10.88 — aynı (tool, kanonik argüman) çiftinin ikinci kopyası
	// YÜRÜTÜLMEZ; model ToolErrorJSON alanlarıyla yönlendirilir.
	// v0.10.2533 — yeniden denenebilir hatanın ardından özdeş çağrı bir kez
	// yürür (hak burada harcanır); ikinci tekrar yine reddedilir.
	key := RepeatCallKey(name, args)
	if MarkRepeatedCall(x.seen, name, args) {
		if !x.retryAllowed(key) {
			return Outcome{Content: RepeatedCallJSON, IsError: true, Kind: KindRepeated}
		}
		delete(x.retryOK, key)
		x.retried[key] = true
	}
	if on, _ := ctx.Value(strictArgsKey{}).(bool); on && !x.external[name] {
		if uerr := mcp.ArgIssuesError(name, mcp.UnknownArgs(x.schemas[name], args)); uerr != nil {
			return Outcome{Content: mcp.ToolErrorJSON(uerr), IsError: true, Kind: KindBadArgs, Err: uerr}
		}
	}
	cargs, serr := x.scope.Constrain(ctx, name, args)
	if serr != nil {
		kind := KindScope
		var ae *mcp.ArgIssuesErr
		if errors.As(serr, &ae) {
			kind = KindBadArgs // v0.10.1456 (C1)
		}
		return Outcome{Content: mcp.ToolErrorJSON(serr), IsError: true, Kind: kind, Err: serr}
	}
	// agent-core S4 — ONAY, kapsam/şemadan SONRA: operatör çalışacak
	// argümanı onaylar (model metnini değil); handler, span, audit yok.
	if x.hooks.Approve != nil {
		switch x.hooks.Approve(ctx, name, cargs) {
		case ApprovalAsk:
			return Outcome{Content: ApprovalRequiredJSON, IsError: true, Kind: KindApproval, Args: cargs}
		case ApprovalDeny: // v0.10.2494 — kapalı-başarısız
			return Outcome{Content: ApprovalUnavailableJSON, IsError: true, Kind: KindApprovalUnavailable}
		}
	}
	end := func(int, bool) {}
	if x.hooks.Span != nil {
		ctx, end = x.hooks.Span(ctx, name, x.external[name])
	}
	t0 := time.Now()
	out, herr := runTool(ctx, h, cargs, x.budget)
	dur := time.Since(t0)
	oc := Outcome{Executed: true, Duration: dur, Err: herr, Kind: KindOK}
	if herr != nil {
		// v0.9.1234 — MCP telinin gördüğü sözleşmenin AYNISI (sınıf +
		// tekrar denenebilirlik + Türkçe ipucu + kırpılmış ham metin).
		oc.Content, oc.IsError, oc.Kind = mcp.ToolErrorJSON(herr), true, KindError
		x.noteRetryable(key, herr)
	} else {
		oc.Content = out
	}
	end(len(oc.Content), oc.IsError)
	if x.hooks.Audit != nil {
		x.hooks.Audit(name, cargs, dur, herr, len(oc.Content))
	}
	return oc
}

// noteRetryable — v0.10.2533: yürüyen çağrı yeniden denenebilir hatayla
// döndüyse ve anahtar hakkını kullanmadıysa bir sonraki özdeş çağrıya hak.
func (x *Executor) noteRetryable(key string, herr error) {
	if !x.retryOnce || x.retried[key] || !mcp.ClassifyToolError(herr).Retryable {
		return
	}
	if x.retryOK == nil {
		x.retryOK, x.retried = map[string]bool{}, map[string]bool{}
	}
	x.retryOK[key] = true
}

// runTool — bütçeli yürütme + JSON'lama (v0.10.401: telle aynı bütçe).
func runTool(ctx context.Context, h Handler, args json.RawMessage, budget time.Duration) (string, error) {
	tctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	out, err := h(tctx, args)
	if err != nil {
		return "", err
	}
	b, merr := mcp.MarshalResult(out) // `&` ve `>` modele kaçışsız gider
	if merr != nil {
		return "", merr
	}
	return string(b), nil
}

// ── tekrar muhafızı (v0.10.88, chat_mcp_bridge.go'dan taşındı) ────────────

// RepeatedCallJSON — muhafızın modele verdiği sonuç; mcp.ToolErrorJSON
// alanları (error/retryable/hint): model iki hata biçimi görmesin.
const RepeatedCallJSON = `{"error":"repeated_call","retryable":false,` +
	`"hint":"Bu tool bu argümanlarla bu konuşmada zaten çağrıldı; sonucu yukarıdaki ` +
	`turda duruyor. Farklı argüman dene (aralığı genişlet, filtreyi değiştir) ya da ` +
	`eldeki veriyle cevap ver."}`

// MarkRepeatedCall — kaydeder; aynı (tool, kanonik argüman) çiftinin ikinci
// ve sonraki kopyalarında true. Anahtar kanonik: JSON anahtar sırası
// değişse de aynı çağrı; çözülemeyen argüman ham hâliyle anahtarlanır.
func MarkRepeatedCall(seen map[string]bool, name string, raw json.RawMessage) bool {
	key := RepeatCallKey(name, raw)
	if seen[key] {
		return true
	}
	seen[key] = true
	return false
}

// RepeatCallKey — muhafız anahtarı (ad + kanonik argüman); testler için dışa açık.
func RepeatCallKey(name string, raw json.RawMessage) string {
	var v any
	if len(raw) > 0 && json.Unmarshal(raw, &v) == nil {
		if b, err := json.Marshal(v); err == nil {
			return name + "\x00" + string(b)
		}
	}
	return name + "\x00" + strings.TrimSpace(string(raw))
}
