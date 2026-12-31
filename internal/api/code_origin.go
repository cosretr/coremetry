package api

// code_origin.go — 2026-12-30: span ayrıntısındaki "Kod yeri" satırı.
//
//	GET  /api/devops/code-link      → {configured}: "Kodu aç" çizilsin mi (ağ yok)
//	POST /api/devops/code-link      → span'in kod yeri: depodaki link ve satırlar (yalnız tıklanınca)
//	POST /api/devops/stack-origin   → stack izinin ilk uygulama çerçevesi (ağ yok)
//
// NEDEN stack-frames ucu değil: o uç yalnız dosya + satır taşıyan JVM
// frame'lerini bağlar, bağlantı kurulu değilken künye de dönmez. OTel `code.*`
// öznitelikleri çoğu zaman satır taşımaz, .NET izi de orada ayrıştırılmaz.
// Zincir yine tek: devops.ResolveCodeOrigin aynı depo / dal / sürüm çözümünü
// çağırır; çerçeve seçimi stackparse'ta (önyüzde ikinci ayrıştırıcı yok).
//
// stack-frames ile AYNI duruş: rol kapısı yok (salt okuma, viewer görür), audit
// satırı yok (yazma yok). Sonuç önbelleğe alınmaz: depo ağacı devops paketinde
// 10 dk önbellekli, geçici bir DevOps hatası ise saklanmamalı.
//
// 2026-12-31 (operatör kararı): cevap hatanın satırını ve ±1 komşusunu taşır,
// dosyanın tamamını asla. İSTEMCİ YOL SEÇEMEZ: gövde yalnız trace ve span
// kimliğidir; servis, sürüm, dosya ve satır kayıtlı span'den çözülür. Önyüz
// etiketi aynı kuralla kurar (lib/codeOrigin.ts; ortak tablo codeOriginCases.json).

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/devops"
	"github.com/cilcenk/coremetry/internal/stackparse"
)

func init() { registerRoutesExtra("code_origin", (*Server).registerCodeOriginRoutes) }

func (s *Server) registerCodeOriginRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/devops/code-link", s.getCodeLinkStatus)
	mux.HandleFunc("POST /api/devops/code-link", s.postCodeLink)
	mux.HandleFunc("POST /api/devops/stack-origin", s.postStackOrigin)
}

const codeLinkMaxBody = 1 << 10

// codeLinkInput — YALNIZ kimlik; yol, satır, servis ya da sürüm alanı eklenmez.
type codeLinkInput struct {
	TraceID string `json:"traceId"`
	SpanID  string `json:"spanId"`
}

const (
	codeLinkNoSpan     = "span-not-found"
	codeLinkNoLocation = "no-location"
)

// codeLinkResponse — künye, link ve en çok üç kod satırı (alan seti test pinli).
type codeLinkResponse struct {
	// Outcome — devops.CodeOutcome; cümleyi önyüz izleyicinin dilinde kurar.
	Outcome string `json:"outcome"`
	URL     string `json:"url"`
	Path    string `json:"path"`
	Repo    string `json:"repo"`
	Branch  string `json:"branch"`
	// Version boş = çalışan sürüm bilinmiyor. Commit dolu = link o sürümün
	// commit'ine; boş = dalın son hâline gider.
	Version string `json:"version"`
	Commit  string `json:"commit"`
	// Uncertain — dosyanın tam yolu doğrulanamadı. Capped — depo eksik okundu.
	Uncertain bool   `json:"uncertain"`
	Capped    bool   `json:"capped"`
	Reason    string `json:"reason"`
	// Code null ise NoCode nedeni taşır (devops.NoCode*).
	Code   *codeLinkCode `json:"code"`
	NoCode string        `json:"noCode"`
}

type codeLinkCode struct {
	From  int      `json:"from"`
	Line  int      `json:"line"`
	Lines []string `json:"lines"`
}

func codeLinkPayload(l devops.CodeOriginLink) codeLinkResponse {
	out := codeLinkResponse{
		Outcome: string(l.Outcome), URL: l.URL, Path: l.Path,
		Repo: l.Repo, Branch: l.Branch, Reason: l.Reason,
		Uncertain: l.Uncertain, Capped: l.Capped, NoCode: l.NoCode,
	}
	if c := l.Code; c != nil {
		out.Code = &codeLinkCode{From: c.From, Line: c.Line, Lines: c.Lines}
	}
	if rv := l.Revision; rv != nil {
		out.Version = rv.Version
		if rv.Verified {
			out.Commit = rv.SHA
		}
	}
	return out
}

func (s *Server) getCodeLinkStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]bool{"configured": s.devops != nil && s.devops.Configured()})
}

func (s *Server) postCodeLink(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	r.Body = http.MaxBytesReader(w, r.Body, codeLinkMaxBody)
	var in codeLinkInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSONError(w, http.StatusBadRequest, "geçersiz gövde: "+err.Error())
		return
	}
	traceID, ok := normalizeTraceID(in.TraceID)
	spanID := strings.ToLower(strings.TrimSpace(in.SpanID))
	if !ok || len(spanID) != 16 || !isHex(spanID) {
		writeJSONError(w, http.StatusBadRequest, "traceId ve spanId zorunlu")
		return
	}
	if s.devops == nil || !s.devops.Configured() {
		writeJSON(w, codeLinkResponse{Outcome: string(devops.CodeUnconfigured)})
		return
	}
	sp, err := s.codeOriginSpan(r.Context(), traceID, spanID)
	if err != nil {
		writeErr(w, err)
		return
	}
	if sp == nil {
		writeJSON(w, codeLinkResponse{Outcome: codeLinkNoSpan})
		return
	}
	loc, ok := spanCodeLocation(sp, s.devops.Snapshot().AppPrefixes)
	if !ok || sp.ServiceName == "" {
		writeJSON(w, codeLinkResponse{Outcome: codeLinkNoLocation})
		return
	}
	writeJSON(w, codeLinkPayload(s.devops.ResolveCodeOrigin(r.Context(), sp.ServiceName,
		s.devopsPin(r.Context(), sp.ServiceName), loc, devops.RunningVersion(sp.ResourceAttributes))))
}

// codeOriginSpan — kayıtlı span; yoksa nil. Nokta okuması ıskalarsa sayfanın
// kendi çözümü (Tempo, tüm replikalar).
func (s *Server) codeOriginSpan(ctx context.Context, traceID, spanID string) (*chstore.SpanRow, error) {
	var readErr error
	if s.store != nil {
		sp, err := s.store.GetTraceSpan(ctx, traceID, spanID)
		if sp != nil {
			return sp, nil
		}
		readErr = err
	}
	res, err := s.resolveTraceDetail(ctx, traceID, time.Time{})
	if err != nil {
		return nil, err
	}
	for i := range res.Spans {
		if strings.EqualFold(res.Spans[i].SpanID, spanID) {
			return &res.Spans[i], nil
		}
	}
	return nil, readErr
}

// spanCodeLocation — SAF: span'in kod yeri; önce code.* öznitelikleri, yoksa
// exception stack izinin ilk uygulama çerçevesi. Öznitelik satır taşımıyorsa
// (Java ajanı) satır, izdeki AYNI sınıfın çerçevesinden alınır.
func spanCodeLocation(sp *chstore.SpanRow, appPrefixes []string) (devops.CodeLocation, bool) {
	loc, ok := codeLocationFromAttrs(sp.Attributes)
	if ok && loc.Line > 0 {
		return loc, true
	}
	f := stackOrigin(spanStack(sp), appPrefixes)
	if f == nil {
		return loc, ok
	}
	if !ok {
		return devops.CodeLocation{Class: f.Class, File: f.File, Line: f.Line}, f.Class != "" || f.File != ""
	}
	attrCls, _, _ := strings.Cut(loc.Class, "$") // vekil ve iç sınıf aynı dosyada
	stackCls, _, _ := strings.Cut(f.Class, "$")
	if attrCls != "" && attrCls == stackCls {
		loc.Line = f.Line
		if loc.File == "" {
			loc.File = f.File
		}
	}
	return loc, true
}

// spanStack — SAF: SON exception olayının stack izi, yoksa öznitelik
// (codeOrigin.ts spanStack ikizi).
func spanStack(sp *chstore.SpanRow) string {
	evs := spanEventsOf(sp.Events)
	for i := len(evs) - 1; i >= 0; i-- {
		if st := strings.TrimSpace(evs[i].Attrs["exception.stacktrace"]); st != "" && evs[i].Name == "exception" {
			return st
		}
	}
	return firstAttr(sp.Attributes, "exception.stacktrace", "error.stack")
}

func firstAttr(a map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(a[k]); v != "" {
			return v
		}
	}
	return ""
}

var (
	javaLambdaRe   = regexp.MustCompile(`\$\$Lambda/[^.]+`)
	codeMethodRe   = regexp.MustCompile(`^(.*?)(?:::|\.)+([^.:]+)$`)
	codeNsFollowRe = regexp.MustCompile(`^(?:\.|::|\\)`)
)

// codeLocationFromAttrs — SAF: codeOrigin.ts'teki aynı adlı işlevin ikizi; ikisi
// aynı tabloyla sınanır. Kitaplık sınıfıysa ok=false (servisin kodu değil).
func codeLocationFromAttrs(a map[string]string) (devops.CodeLocation, bool) {
	ns, name := firstAttr(a, "code.namespace"), firstAttr(a, "code.function.name")
	fn := name
	if fn == "" {
		fn = firstAttr(a, "code.function")
	}
	full := ns + fn
	if ns != "" && fn != "" {
		qualified := strings.ContainsAny(name, `.:\/`)
		if name == "" {
			qualified = strings.HasPrefix(fn, ns) && codeNsFollowRe.MatchString(fn[len(ns):])
		}
		full = fn
		if !qualified {
			full = ns + "." + fn
		}
	}
	full = javaLambdaRe.ReplaceAllString(full, "")
	loc := devops.CodeLocation{Class: ns, File: firstAttr(a, "code.file.path", "code.filepath")}
	if (full != "" && stackparse.IsLibraryClass(full)) || (full == "" && loc.File == "") {
		return devops.CodeLocation{}, false
	}
	if n, err := strconv.Atoi(firstAttr(a, "code.line.number", "code.lineno")); err == nil && n > 0 {
		loc.Line = n
	}
	if fn != "" {
		loc.Class = ""
		if m := codeMethodRe.FindStringSubmatch(full); m != nil {
			loc.Class = m[1]
		}
	}
	return loc, true
}

// devopsPin — servis kataloğundaki depo pini; okunamazsa fail-closed (Abort):
// yanlış depoya link vermek, link vermemekten kötü. stack-frames ile ortak.
func (s *Server) devopsPin(ctx context.Context, service string) devops.PinRead {
	var pin devops.PinRead
	if s.store == nil {
		return pin
	}
	md, err := s.store.GetServiceMetadataStrict(ctx, service)
	mdRepo := ""
	if md != nil {
		mdRepo = md.Repository
	}
	pin.Repo, pin.Abort = pinReadDecision(mdRepo, md != nil, err)
	return pin
}

type stackOriginFrame struct {
	Class  string `json:"class"`
	Method string `json:"method"`
	File   string `json:"file"`
	Line   int    `json:"line"`
	// Likely — uygulama öneki ayarlı ama hiçbir çerçeve tutmadı: yer olasıdır.
	Likely bool `json:"likely"`
}

// stackOrigin — SAF: stack izinin ilk uygulama çerçevesi (kök neden bölümü
// önce); yalnız kitaplık çerçevesi varsa ya da iz JavaScript'inse nil.
func stackOrigin(stack string, appPrefixes []string) *stackOriginFrame {
	if stackparse.LooksJavaScript(stack) {
		return nil
	}
	sum := stackparse.SummarizeAppFrames(stack, 1, appPrefixes)
	if len(sum.App) == 0 {
		return nil
	}
	f := sum.App[0]
	prefixed := strings.TrimSpace(strings.Join(appPrefixes, "")) != ""
	return &stackOriginFrame{Class: f.Class, Method: f.Method, File: f.File, Line: f.Line,
		Likely: prefixed && !stackparse.HasAppPrefix(f.Class, appPrefixes)}
}

func (s *Server) postStackOrigin(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, devopsStackMaxBody)
	var in struct {
		Stack string `json:"stack"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSONError(w, http.StatusBadRequest, "geçersiz gövde: "+err.Error())
		return
	}
	var prefixes []string
	if s.devops != nil {
		prefixes = s.devops.Snapshot().AppPrefixes
	}
	writeJSON(w, map[string]*stackOriginFrame{"frame": stackOrigin(in.Stack, prefixes)})
}
