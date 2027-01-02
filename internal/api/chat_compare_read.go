package api

// chat_compare_read.go — sunucunun seçtiği kıyasın (pencere + taban) servis
// dışındaki öznelerde okunması: operasyon / uç nokta ön okumasının tabanı ve
// veritabanı ile kuyruğun iki pencereli hükmü.
//
// Ön okumalar tabanı hep "önceki eşit pencere" alıyordu; veritabanı sorusunda
// kıyası model kuruyor, aracın tanımadığı at_iso sessizce yutuluyor ve aynı
// pencere iki dönem diye anlatılıyordu.

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

// Az çağrılı taban: oran ve yüzdelik bu kadar örnekle hüküm taşımaz.
const (
	thinBaseMin   = 30  // bunun altında her zaman
	thinBaseCalls = 300 // bunun altında ve şimdikinin onda birinden azken
)

// thinBase — SAF: taban pencere hüküm için az mı.
func thinBase(base, cur uint64) bool {
	return base < thinBaseMin || base < thinBaseCalls && base*10 < cur
}

// baseNoteTR — SAF: tabanın kullanılamama nedeni ("" = kıyaslanabilir).
// Okunamadı, çağrı yok ve az çağrı üç ayrı durumdur.
func baseNoteTR(name string, read bool, base, cur uint64) string {
	switch {
	case !read:
		return "Kıyas dönemi (" + name + ") okunamadı; artış ya da azalış hükmü verilemez."
	case base == 0:
		return "Kıyas döneminde (" + name + ") hiç çağrı yok; değeri sıfır değildir, artış ya da azalış hükmü verilemez."
	case thinBase(base, cur):
		return fmt.Sprintf("Taban (%s) yalnız %s çağrı, bu pencere %s; hata oranı ve gecikme için hüküm verilemez.", name, fmtTRCount(base), fmtTRCount(cur))
	}
	return ""
}

// turnCompare — turun sunucuca seçilmiş kıyası.
type turnCompare struct {
	Baseline string      // "" = kıyas sorulmadı
	BaseWin  stateWindow // soruda yazılan taban penceresi (sıfır = yalnız kayma)
}

// compare — nil-güvenli.
func (t *chatStateTurn) compare() turnCompare {
	if t == nil {
		return turnCompare{}
	}
	return turnCompare{Baseline: t.res.CompareBaseline, BaseWin: t.res.BaseWin}
}

// window — SAF: [from, to) penceresinin taban dönemi. ok=false → taban bir
// zaman kayması değil (deploy, kıyas yok); çağıran kendi varsayılanını kullanır.
func (c turnCompare) window(from, to time.Time, loc *time.Location) (bf, bt time.Time, label string, ok bool) {
	loc = chatLocOr(loc)
	if c.BaseWin.RangeS > 0 && c.BaseWin.ToMs > 0 {
		bt = time.UnixMilli(c.BaseWin.ToMs)
		return bt.Add(-time.Duration(c.BaseWin.RangeS) * time.Second), bt, c.BaseWin.Label, true
	}
	shift := time.Duration(0)
	switch c.Baseline {
	case "yesterday":
		shift, label = 24*time.Hour, "dün aynı saatler"
	case "last_week":
		shift, label = 7*24*time.Hour, "geçen hafta aynı saatler"
	case "previous":
		shift, label = to.Sub(from), "önceki eşit pencere"
	default:
		d, isShift := compareShift(c.Baseline)
		if !isShift {
			return from, to, "", false
		}
		shift = d
	}
	bf, bt = from.Add(-shift), to.Add(-shift)
	if bt.After(from) { // pencere kaymadan uzun: dönemler üst üste binmesin
		bt, label = from, ""
	}
	if label == "" {
		label = clockLabel(bf, bt, loc)
	}
	return bf, bt, label, true
}

// redCompareLineTR — SAF: "<özne>: hata oranı %0,58 → %1,10 (arttı), p95 …".
// İlk değer eski dönem. Taban kullanılamıyorsa yalnız şimdiki değerler ve neden.
func redCompareLineTR(name, baseLabel string, baseRead bool, base, cur chstore.OpRED) string {
	if cur.Calls == 0 {
		return name + ": bu pencerede çağrı yok; sağlıklı ya da bozuk denemez."
	}
	if note := baseNoteTR(baseLabel, baseRead, base.Calls, cur.Calls); note != "" {
		return fmt.Sprintf("%s: %s çağrı, hata oranı %s, p95 %s. %s", name, fmtTRCount(cur.Calls), fmtTRErrRate(cur), endpointDurTR(cur.P95Ms), note)
	}
	dir := func(a, b float64) string {
		switch {
		case b-a > 0.1*max(a, b):
			return "arttı"
		case a-b > 0.1*max(a, b):
			return "azaldı"
		}
		return "hemen hemen aynı"
	}
	errDir := dir(base.ErrorRate(), cur.ErrorRate())
	if endpointErrUnchanged(cur.ErrorRate(), base.ErrorRate()) {
		errDir = "hemen hemen aynı"
	}
	parts := []string{"hata oranı " + fmtTRErrRate(base) + " → " + fmtTRErrRate(cur) + " (" + errDir + ")"}
	for _, x := range []struct {
		n    string
		a, b float64
	}{{"p50", base.P50Ms, cur.P50Ms}, {"p95", base.P95Ms, cur.P95Ms}, {"p99", base.P99Ms, cur.P99Ms}} {
		if x.a > 0 && x.b > 0 {
			parts = append(parts, x.n+" "+endpointDurTR(x.a)+" → "+endpointDurTR(x.b)+" ("+dir(x.a, x.b)+")")
		}
	}
	return fmt.Sprintf("%s: %s. Çağrı %s → %s, hatalı %s → %s.", name, strings.Join(parts, "; "),
		fmtTRCount(base.Calls), fmtTRCount(cur.Calls), fmtTRCount(base.Errors), fmtTRCount(cur.Errors))
}

// ── veritabanı ───────────────────────────────────────────────────────

const (
	dbCompareCallID = "loop-first-dbcompare-id"
	dbCompareShown  = 3 // aynı ada uyan en çok bu kadar veritabanı
)

// dbCompareReadFn — test dikişi (nil → gerçek okuma).
var dbCompareReadFn func(ctx context.Context, from, to time.Time) (mcptools.DBHealthData, error)

func dbRowKey(r mcptools.DBHealthRow) string {
	return mcptools.DBTarget{System: r.System, Instance: r.Instance, DBName: r.DBName}.String()
}

func dbRowRED(r mcptools.DBHealthRow) chstore.OpRED {
	return chstore.OpRED{Calls: r.Calls, Errors: r.Errors, P50Ms: r.P50Ms, P95Ms: r.P95Ms, P99Ms: r.P99Ms, AvgMs: r.AvgMs, Measured: true}
}

// dbCompareRows — SAF: kıyaslanacak veritabanları, çok çağrılan önce. Soruda
// yazılan ad (sonra tür) yener; yoksa sayfanın / konuşmanın hedefi.
func dbCompareRows(q, target string, rows []mcptools.DBHealthRow) (name string, out []mcptools.DBHealthRow) {
	pick := func(name string, match func(mcptools.DBHealthRow) bool) (string, []mcptools.DBHealthRow) {
		seen := map[string]bool{}
		var hit []mcptools.DBHealthRow
		for _, r := range rows {
			if k := dbRowKey(r); !seen[k] && match(r) {
				seen[k] = true
				hit = append(hit, r)
			}
		}
		slices.SortStableFunc(hit, func(a, b mcptools.DBHealthRow) int { return cmp.Compare(b.Calls, a.Calls) })
		return name, hit
	}
	for _, r := range rows {
		if r.DBName != "default" && dbNameInText(q, r.DBName) {
			return pick(r.DBName, func(x mcptools.DBHealthRow) bool { return strings.EqualFold(x.DBName, r.DBName) })
		}
	}
	systems := []string{}
	for _, r := range rows {
		if !slices.Contains(systems, r.System) {
			systems = append(systems, r.System)
		}
	}
	if sys := dbSystemInText(strings.NewReplacer("'", " ", "’", " ").Replace(q), systems); sys != "" {
		return pick(sys, func(x mcptools.DBHealthRow) bool { return x.System == sys })
	}
	if target == "" {
		return "", nil
	}
	if ts := mcptools.MatchDBTargets(rows, target); len(ts) > 0 {
		return pick(target, func(x mcptools.DBHealthRow) bool {
			return slices.ContainsFunc(ts, func(t mcptools.DBTarget) bool {
				return x.System == t.System && x.Instance == t.Instance && (t.DBName == "" || t.DBName == x.DBName)
			})
		})
	}
	return pick(target, func(x mcptools.DBHealthRow) bool { return strings.EqualFold(x.System, target) })
}

// dbCompareTarget — SAF: soru bir veritabanının iki dönemini mi soruyor; ok ise
// target sayfanın ya da konuşmanın veritabanı ("" = yalnız soruda yazılan ad).
func dbCompareTarget(in subjectPrefetchIn) (target string, ok bool) {
	if in.Blocked || in.Baseline == "" || in.Baseline == "deploy" || in.Offered == nil || !in.Offered(dbHealthToolName) {
		return "", false
	}
	toks := guidedTokens(normalizeGuidedMsg(in.Question))
	if hasHowToShape(toks) || hasLogSignal(toks) || hasDeploySignal(toks) || hasOperationWord(toks) || smallTalkAsk(in.Question) || pastedErrorAsk(in.Question) ||
		productSlowAsk(in.Question) || in.Service != "" && dbNameInText(in.Question, in.Service) ||
		tokenHasPrefix(toks, "hangi", "sorgu", "ifade", "tablo", "trace", "kuyru", "topic", "kim", "çağır", "kullanıcı", "grafi", "çiz", "servis", "takım", "ekip", "alarm") {
		return "", false
	}
	for _, f := range []*chatFocus{in.PageFocus, in.Focus} {
		if f == nil || f.Kind != focusDatabase {
			continue
		}
		if hasDBSignal(toks) || dbNameInText(in.Question, f.Name) || pageSubjectAsk(in.Question, in.Baseline) {
			return cmp.Or(f.ID, f.Name), true
		}
	}
	return "", hasDBSignal(toks)
}

// dbCompareText — SAF: iki dönemin sunucu cümlesi ("" = eşleşen veritabanı yok).
// baseErr: taban okunamadı; bu "çağrı yok" değildir.
func dbCompareText(q, target, curLabel, baseLabel string, cur, base mcptools.DBHealthData, baseErr error) (name, text string) {
	union := append(slices.Clone(cur.Rows), base.Rows...)
	name, hits := dbCompareRows(q, target, union)
	if len(hits) == 0 {
		return "", ""
	}
	byKey := func(d mcptools.DBHealthData) map[string]chstore.OpRED {
		m := map[string]chstore.OpRED{}
		for _, r := range d.Rows {
			m[dbRowKey(r)] = dbRowRED(r)
		}
		return m
	}
	cm, bm := byKey(cur), byKey(base)
	var b strings.Builder
	fmt.Fprintf(&b, "Veritabanı kıyası. Eski dönem: %s. Yeni dönem: %s. İki dönemi de sunucu ölçtü; aynı kıyas için araç çağırma, yönü ve sayıları aynen yaz.\n", baseLabel, curLabel)
	for i, r := range hits {
		if i == dbCompareShown {
			fmt.Fprintf(&b, "Aynı ada uyan %d veritabanı daha var; burada yok.\n", len(hits)-i)
			break
		}
		k := dbRowKey(r)
		c, cok := cm[k]
		p, pok := bm[k]
		if !cok && (cur.Truncated || cur.StoreCapped) {
			b.WriteString(k + ": bu dönemin listesi kesildi, bu veritabanı okunamadı; çağrı yok denemez.\n")
			continue
		}
		read := baseErr == nil && (pok || !base.Truncated && !base.StoreCapped)
		b.WriteString(redCompareLineTR(k, baseLabel, read, p, c) + "\n")
	}
	return name, b.String()
}

// runDBCompare — veritabanı kıyasını sunucu okur: iki pencere, tek hüküm.
// Uymayan soruda ya da okuma düştüğünde ran=false (akış aynen).
func (s *Server) runDBCompare(ctx context.Context, emit func(string, any), in subjectPrefetchIn, conv []copilot.ChatMessage) pastedIDRun {
	target, ok := dbCompareTarget(in)
	cmpr := stateTurnFrom(ctx).compare()
	if !ok || !cosreV2Marked(ctx) {
		return pastedIDRun{}
	}
	if cmpr.Baseline == "" {
		cmpr.Baseline = in.Baseline
	}
	read := dbCompareReadFn
	if read == nil {
		if s.store == nil {
			return pastedIDRun{}
		}
		read = func(ctx context.Context, from, to time.Time) (mcptools.DBHealthData, error) {
			return mcptools.ReadDBHealth(ctx, s.mcpDeps(), from, to, 0)
		}
	}
	_, rangeS := in.scope()
	from, to := mcptools.LoopFirstWindow(ctx, int(rangeS))
	loc := viewerLocFrom(ctx)
	bf, bt, baseLabel, ok := cmpr.window(from, to, loc)
	if !ok {
		return pastedIDRun{}
	}
	rctx, cancel := context.WithTimeout(ctx, depTargetReadTimeout)
	defer cancel()
	t0 := time.Now()
	cur, err := read(rctx, from, to)
	if err != nil {
		return pastedIDRun{}
	}
	base, baseErr := read(rctx, bf, bt)
	if baseErr != nil {
		base = mcptools.DBHealthData{}
	}
	span := func(label string, a, b time.Time) string {
		l := clockLabel(a, b, chatLocOr(loc))
		if label != "" && l != label {
			return label + " (" + l + ")"
		}
		return l
	}
	name, text := dbCompareText(in.Question, target, span("", from, to), span(baseLabel, bf, bt), cur, base, baseErr)
	if text == "" {
		return pastedIDRun{}
	}
	if a, b := int64(bt.Sub(bf)/time.Second), int64(to.Sub(from)/time.Second); a != b {
		text += fmt.Sprintf("Dönemler farklı uzunlukta (%s ve %s); çağrı ve hatalı sayıları doğrudan kıyaslanmaz, onlardan artış ya da azalış çıkarma.\n", fmtAgoTR(a), fmtAgoTR(b))
	}
	if in.Env != "" { // veritabanı özetinde ortam boyutu yok
		text += "Bu sayılar bütün ortamların toplamıdır; " + in.Env + " ortamı ayrılamadı, bunu cevapta söyle.\n"
	}
	args, _ := json.Marshal(mcptools.GetDBHealthArgs{Database: name, RangeS: int(rangeS)})
	stepN := emitStepChipInput(emit, dbHealthToolName, string(args), "", args)
	preview, truncated := chatStepPreview(dbHealthToolName, text, false)
	emit("step-result", map[string]any{"i": stepN, "tool": dbHealthToolName, "ok": true, "preview": preview, "truncated": truncated,
		"bytes": len(text), "durationMs": time.Since(t0).Milliseconds()})
	stateTurnFrom(ctx).noteTool(dbHealthToolName, args, text, false)
	if x := chatExchangeFrom(ctx); x != nil {
		x.verify.addTool(dbHealthToolName, args, text)
		x.noteToolModelView(stepN, text)
	}
	out := pastedIDRun{ran: true, executed: 1, tools: []string{dbHealthToolName}}
	out.link, out.hasLink = toolCallLink(dbHealthToolName, args, time.Now())
	out.conv = append(slices.Clone(conv),
		copilot.ChatMessage{Role: "assistant", ToolCalls: []copilot.ToolCall{{ID: dbCompareCallID, Name: dbHealthToolName, Input: args}}},
		copilot.ChatMessage{Role: "user", ToolResults: []copilot.ToolResult{{CallID: dbCompareCallID, Name: dbHealthToolName, Content: text}}},
	)
	return out
}

// ── filo ─────────────────────────────────────────────────────────────

// fleetWorseAsk — SAF: "en çok kötüleşen servisler": şu anki sıralama değil,
// değişim. byError: ölçü hata oranı.
func fleetWorseAsk(q string) (byError, ok bool) {
	toks := guidedTokens(normalizeGuidedMsg(q))
	if !tokenHasPrefix(toks, "servis") || !tokenHasPrefix(toks, "hangi") && !hasTok(toks, "en") || hasHowToShape(toks) || hasWhySignal(toks) || hasLogSignal(toks) || hasDeploySignal(toks) ||
		namesIdentifier(q) || externalHostsAsk(q) || tokenHasPrefix(toks, "operasyon", "endpoint", "trace", "sorgu", "takım", "ekip", "veritaban", "kuyru", "pod") {
		return false, false
	}
	errAsk := hasErrorSignal(toks)
	worse, rose := false, false
	for _, t := range toks {
		if strings.HasPrefix(t, "kötüleşme") && (strings.HasPrefix(t, "kötüleşmey") || strings.HasPrefix(t, "kötüleşmed")) || strings.HasPrefix(t, "bozulma") || strings.HasPrefix(t, "artma") {
			return false, false // "kötüleşmeyen servisler"
		}
		worse = worse || strings.HasPrefix(t, "kötüleş") || strings.HasPrefix(t, "bozul")
		rose = rose || strings.HasPrefix(t, "artan") || strings.HasPrefix(t, "arttı") || strings.HasPrefix(t, "artmış") || strings.HasPrefix(t, "yüksel")
	}
	return errAsk, worse || errAsk && rose
}
