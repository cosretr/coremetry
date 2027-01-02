package api

// chat_source_code.go — v0.10.1050 (operatör: "Sohbet kod okuyabilsin: takip
// soruları bugün kod okuyamıyor."): read_source_code aracının api yarısı.
//
// AI panelinde açıklamadan sonra SOHBET'te sorulan "bu metodun devamında ne
// var?", "X sınıfına da bak" sorularına sohbetin kod okuma yolu yoktu; tek kod
// okuyucusu explain'in buildCodeContext'iydi (copilot_code.go). Araç
// mcptools/source_code.go'da, DevOps zinciri devops/source_read.go'da; bu
// dosya ikisinin arasındaki SUNUCU kararlarını tutar.
//
// ── NEREDE SUNULUR (güvenlik incelemesi, v0.10.1050; v0.10.1461 R2) ───────
//
//   - Panel takibinde: trace/span öznesi → serbest döngü (yalnız YERLİ
//     araçlar); v0.10.1053 — exception öznesi → çekmecenin TEK araçlı döngüsü
//     (yalnız bu araç; chat_exception_followup.go). (Değişmedi.)
//   - v0.10.1461 — bağımsız sohbette YALNIZ açık KOD TURUNDA (composer "Kod"
//     hapı; chat_code_turn.go): o turda dış MCP araçları HİÇ kurulmaz, tur
//     yalnız yerel (localOnly) profile gider, kapsam ekrandaki servis + araç
//     sonucunun döndürdüğü servisler, tur başına copilot.code_turn audit'i.
//     Hap kapalıyken bağımsız döngüde kod aracı (read_source_code, search_code)
//     YOK. Neden: bağımsız döngüde onaysız dış MCP araçları var; OTLP ingest
//     kimliksiz, yani ekilmiş bir log satırı modeli bir dosyayı okuyup kodunu
//     bir dış aracın argümanına koymaya yönlendirebilirdi — kod turu o aracı
//     katalogdan çıkararak kapatır (TestInjectedLogLineCannotExfiltrateCode).
//   - Tarihçe: v0.10.1209 örtük bir yol açmıştı (search_code sunuluyor ve dış
//     MCP yapılandırılmamışsa read_source_code da); v0.10.1461 onu açık hapla
//     değiştirdi — tek yol, tek test kümesi.
//   - YALNIZ oturum kullanıcısına: cmk_ API token'ı da /api/copilot/chat'e
//     girer (claims UserID "token:<id>"); ek modelden AYNEN alıntı istediği
//     için "MCP sunucusunda yok" sözleşmesi token'la dolanılırdı. Token ve
//     kimliksiz çağrı ROLDEN BAĞIMSIZ dışarıda (sourceCodeCallerAllowed).
//   - YALNIZ DevOps bağlıyken (Deps.SourceCode nil → ChatToolList düşürür).
//     Rol kapısı aracın kendi MinRole'ü (mcptools.SourceCodeMinRole,
//     toolsForRole) — viewer düzeyi: viewer, editor ve admin görür.
//   Sunulmadığında katalog ve döngü prompt'u bayt bayt eski (pinli).
//
// ── NEYE ERİŞİR ────────────────────────────────────────────────────────────
//
//   - Servis sohbetin trace ÖZNESİNDE geçmeli (öznenin span'leri alışveriş
//     başına BİR kez okunur — sürüm türetimiyle aynı okuma). Telemetri gönderen
//     herkes bir servis adı "yaratabilir" ve ad konvansiyonu onu projedeki
//     HERHANGİ bir depoya çevirirdi; "telemetride bir yerde var" sınır değildir,
//     "operatörün baktığı trace'in parçası" sınırdır. Trace okunamazsa dürüst ıska.
//     v0.10.2293 — "trace'in parçası" = span'i olan servisler + trace'in bir
//     span'inin BİREBİR peer.service hedefi (traceCalledServices; sürümü
//     bilinmez → dal ucu). Sınır zayıflamadı: trace'e span ekleyebilen biri
//     o span'in service.name'ini zaten seçebiliyordu; aynı span'in adlandırdığı
//     çağrı hedefi aynı güven düzeyidir. http host / db / messaging / span adı
//     hedefi servis SAYILMAZ (host → servis eşlemesi ad sezgisi ister; entity
//     modelinin calls kenarı host'u saklamaz, katlamayı sonek kırpan
//     ExtPeerResolveCandidates yapar) — sınır sezgiyle genişletilmez.
//     v0.10.2294 — üçüncü yol: AYNI alışverişte search_code o servisin
//     deposunu çözdüyse (outcome ok / no_hits — kod turunun kuralı,
//     scopeServicesFrom) servis alışverişin geri kalanında dal ucundan
//     okunur (withTraceSearchScope). Trace takibinde kapsamı YALNIZ
//     search_code besler (list_services / resolve_entity / ... değil).
//     Neden kabul: servis bir ARAÇ SONUCUNDAN gelir, model metninden değil;
//     döngünün kataloğu yalnız yerli salt-okur araçlar (dış MCP / onaylı
//     yazan araç yok — TestTraceFollowUpCatalogNativeOnlyWithCodeTools), yani
//     okunan kod dış araca taşınamaz; search_code o depodan eşleşen
//     satırları aynı kullanıcıya zaten döndürdü. Turlar arası taşınmaz;
//     trace okunamazsa yine dürüst ıska (üç yol da denenmez). search_code
//     kendisi trace takibinde sınırsız (değişmedi).
//     v0.10.1053 — exception öznesinde sınır daha dar: YALNIZ grubun servisi ve
//     explain'in stack'ini basan servis (örnek trace'teki öteki servisler DEĞİL);
//     sürüm o stack'i veren olaydan (sourceExceptionScope).
//   - Depo YALNIZ katalog pini / ad konvansiyonu (buildCodeContext ile aynı
//     pinReadDecision + ResolveRepo). Sürümü model SEÇEMEZ: öznenin span'lerinden
//     explain'in yardımcısıyla (anomaly.StackVersion) ya da dal sırası.
//   - "Kod tarayıcıya gitmez" (copilot_code.go) — modelin kendi cevabı DIŞINDA:
//     step-result önizlemesi yalnız referans (mcptools.SourceCodeReference),
//     ai_calls örneği maskeli özet (mcptools.SourceCodeLogSummary), takip
//     cevabının sayı denetimi kanıtı yalnız referans satırı
//     (mcptools.SourceCodeRefLine). Span'lere ve audit satırına zaten yalnız
//     ad/argüman/bayt gider (chat_span.go, mcp_observe.go).

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/cilcenk/coremetry/internal/anomaly"
	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/devops"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcptools"
	"github.com/cilcenk/coremetry/internal/tracechain"
)

// sourceTraceServicesMax — "servis trace'te yok" cevabında modele anılan en
// çok servis sayısı.
const sourceTraceServicesMax = 10

// sourceCodeReaderOrNil — Deps.SourceCode: DevOps bağlı değilse nil (araç
// sohbete sunulmaz). mcpDeps her istekte kurulduğu için bağlantı Ayarlar'dan
// açılıp kapandığında bir sonraki sohbet turu bunu görür.
func (s *Server) sourceCodeReaderOrNil() mcptools.SourceCodeReader {
	if s.devops == nil || !s.devops.Configured() {
		return nil
	}
	return s.readSourceCode
}

// sourceCodeCallerAllowed — SAF: çağıran bir oturum kullanıcısı mı? API
// token'ı (UserID "token:<id>", promqlHistoryDisabledFor emsali) ve kimliksiz
// çağrı DEĞİL.
func sourceCodeCallerAllowed(c *auth.Claims) bool {
	if c == nil {
		return false
	}
	uid := strings.TrimSpace(c.UserID)
	return uid != "" && !strings.HasPrefix(uid, "token:")
}

// sourceCodeToolsFor — SAF: read_source_code bu alışverişte sunulacak mı?
// Değilse ADIYLA düşer — katalog, spec'ler ve prompt eki ondan önce kurulmaz.
// Sunulma: panel takibi (trace/span serbest döngüsü; v0.10.1053 — exception
// çekmecesinin tek araçlı döngüsü de) + oturum kullanıcısı (rol ve DevOps
// kapıları zaten tools'a uygulandı).
//
// v0.10.1461 (R2) — bağımsız sohbette resolvedCode = AÇIK kod turu
// (chat_code_turn.go codeTurnTools); okuma yalnız ekrandaki servis ve AYNI turda
// bir araç sonucunun döndürdüğü servisler (resolvedCodeScope, readSourceCode).
// (v0.10.1209'un "search_code var + dış MCP yok" örtük koşulu kalktı.)
func sourceCodeToolsFor(tools []mcp.Tool, panelFollowUp bool, c *auth.Claims, resolvedCode bool) []mcp.Tool {
	if (panelFollowUp || resolvedCode) && sourceCodeCallerAllowed(c) {
		return tools
	}
	out := make([]mcp.Tool, 0, len(tools))
	for _, t := range tools {
		// v0.10.2540 — repo_overview read_source_code'un kapısını AYNEN paylaşır.
		if t.Name != mcptools.SourceCodeToolName && t.Name != mcptools.RepoOverviewToolName {
			out = append(out, t)
		}
	}
	return out
}

// readSourceCode — mcptools.SourceCodeReader. req argüman kapısından geçti
// (mcptools.validateReadSourceArgs). error yalnız argüman sınıfı (servis
// öznenin kapsamında yok); anlatılabilir her arıza Outcome'da.
func (s *Server) readSourceCode(ctx context.Context, req mcptools.SourceCodeRequest) (mcptools.SourceCodeRead, error) {
	var out mcptools.SourceCodeRead
	if s.devops == nil || !s.devops.Configured() {
		out.Outcome, out.Reason = devops.SourceUnconfigured, "kod entegrasyonu yapılandırılmamış"
		return out, nil
	}
	if !mcptools.ValidSourceService(req.Service) { // biçim kapısı — istekten ÖNCE (savunma; araç da uygular)
		return out, errors.New("service geçersiz (harf/rakamla başlar; yalnız harf, rakam, . _ -)")
	}
	v := s.sourceScopeFor(ctx, req.Service)
	if v.err != nil {
		return out, v.err
	}
	if v.miss != "" {
		out.Outcome, out.Reason = v.miss, v.reason
		return out, nil
	}
	out = s.readScopedSource(ctx, req, v.version, v.basis)
	if t := refTargetFor(ctx, req.Service); t != nil { // 2026-12-19 — referans depo görünür
		out.ScopeBasis = "referans depo: " + t.Label
	}
	return out, nil
}

// sourceScopeVerdict — kod kapsamı kararı (read_source_code ve v0.10.2540
// repo_overview AYNI kararı okur). miss doluysa anlatılabilir ıska; err
// argüman sınıfı (kapsam dışı servis).
type sourceScopeVerdict struct {
	version, basis string
	miss           devops.SourceOutcome
	reason         string
	err            error
}

// sourceScopeFor — servis bu alışverişin kod kapsamında mı (exception
// öznesi, kod turu kapsamı, trace öznesi + çağırdığı + search_code)?
// Gövde v0.10.2538'in readSourceCode'undan aynen taşındı.
func (s *Server) sourceScopeFor(ctx context.Context, svc string) sourceScopeVerdict {
	// v0.10.1053 — exception öznesi (chat_exception_followup.go): kapsam ve
	// sürüm explain girdisinden; trace dalına hiç girilmez.
	if ex, _ := ctx.Value(sourceExceptionKey{}).(*sourceExceptionScope); ex != nil {
		version, miss, reason, err := ex.decide(svc)
		if err != nil {
			return sourceScopeVerdict{err: err}
		}
		if miss != "" {
			return sourceScopeVerdict{miss: miss, reason: reason}
		}
		return sourceScopeVerdict{version: version, basis: "sohbet öznesi (exception örneği)"}
	}
	// KAPSAM: servis sohbetin trace öznesinde geçmeli, trace onu birebir
	// peer.service ile çağırmalı (v0.10.2293) ya da bu alışverişte search_code
	// deposunu çözmüş olmalı (v0.10.2294). Trace okunamazsa hiçbiri denenmez.
	sub, _ := ctx.Value(sourceSubjectKey{}).(*sourceSubject)
	if sub == nil {
		// v0.10.1461 (R2) — kod turu: ekrandaki servis ya da aynı turda bir araç
		// sonucunun döndürdüğü servis (chat_resolved_code_scope.go).
		if rs := resolvedCodeScopeFrom(ctx); rs != nil {
			if rs.has(svc) {
				return sourceScopeVerdict{basis: "kod turu: ekrandaki ya da araç sonucuyla çözülen servis (dal ucu)"}
			}
			// 2026-12-19 — kullanıcı AÇIKÇA referans depo istediyse (chat_code_scope_ext.go):
			// kapsamdaki servisin derleme dosyasının işaret ettiği ya da soruda adı geçen depo.
			if t := s.refScopeFor(ctx, svc, rs.list()); t != nil {
				return sourceScopeVerdict{basis: "referans depo (kullanıcı istedi): " + t.Label}
			}
			return sourceScopeVerdict{miss: devops.SourceOutOfScope, reason: "servis bu turda çözülmedi — servis adını ekrandan ya da list_services / resolve_entity / search_code sonucundan alın"}
		}
		return sourceScopeVerdict{miss: devops.SourceOutOfScope, reason: "kod yalnız panelde incelenen trace'in servisleri için okunur — bu sohbette trace öznesi yok"}
	}
	spans := s.subjectSpans(ctx, sub)
	if len(spans) == 0 {
		return sourceScopeVerdict{miss: devops.SourceTraceUnreadable, reason: "trace okunamadı — servis doğrulanamadığı için kod okunmadı"}
	}
	names := traceServiceNames(spans)
	if containsString(names, svc) {
		// Sürüm SUNUCUDA: öznenin span'lerinden (model ref seçemez); yoksa dal.
		return sourceScopeVerdict{version: subjectServiceVersion(spans, svc, sub.spanID), basis: "sohbet öznesi (trace)"}
	}
	// v0.10.2293 — trace'in ÇAĞIRDIĞI servis (birebir peer.service hedefi):
	// trace'te span'i yok, sürüm bilinmez → dal ucu.
	called := traceCalledServices(spans, names)
	if containsString(called, svc) {
		return sourceScopeVerdict{basis: "trace'in çağırdığı servis (dal ucu)"}
	}
	// v0.10.2294 — bu alışverişte search_code deposunu çözdüyse (ok / no_hits;
	// chat_resolved_code_scope.go): sürüm bilinmez → dal ucu.
	if ts := traceSearchScopeFrom(ctx); ts != nil && ts.has(svc) {
		return sourceScopeVerdict{basis: "search_code ile çözülen servis (dal ucu)"}
	}
	return sourceScopeVerdict{err: fmt.Errorf("service %q bu trace'te bulunamadı — kod yalnız trace'teki, trace'in çağırdığı ya da önce search_code ile deposu bulunan servis için okunur: %s", svc, sourceScopeList(names, called))}
}

// sourceScopeList — SAF: ret mesajının okunabilir servis listesi; toplam
// sourceTraceServicesMax ad, önce trace'tekiler.
func sourceScopeList(own, called []string) string {
	if len(own) > sourceTraceServicesMax {
		own = own[:sourceTraceServicesMax]
	}
	if room := sourceTraceServicesMax - len(own); len(called) > room {
		called = called[:room]
	}
	out := "trace'teki: " + strings.Join(own, ", ")
	if len(called) > 0 {
		out += "; çağırdığı: " + strings.Join(called, ", ")
	}
	return out
}

// traceCalledServices — SAF: trace'in span'lerinin BİREBİR peer.service
// hedefleri (tracechain.PeerOf Kind "peer.service"), trace'te kendi span'i
// olanlar (own) hariç; tekil, sıralı. http host / db / messaging / ad
// hedefleri servis SAYILMAZ: host → servis eşlemesi ad sezgisi ister
// (ExtPeerResolveCandidates sonek kırpar) ve sınır sezgiyle genişletilmez.
func traceCalledServices(spans []chstore.SpanRow, own []string) []string {
	seen := map[string]bool{}
	for _, n := range own {
		seen[n] = true
	}
	var out []string
	for _, sp := range spans {
		p := tracechain.PeerOf(sp)
		if p.Kind != "peer.service" || p.Target == "" || seen[p.Target] {
			continue
		}
		seen[p.Target] = true
		out = append(out, p.Target)
	}
	sort.Strings(out)
	return out
}

// readScopedSource — kapsamdan GEÇMİŞ servisin depo çözümü ve okuması (iki
// öznenin ortak kuyruğu). version sunucunun öznesinden ("" → dal); basis
// okunan ref çalışan sürümse "neden bu ref" cevabı.
func (s *Server) readScopedSource(ctx context.Context, req mcptools.SourceCodeRequest, version, basis string) mcptools.SourceCodeRead {
	var out mcptools.SourceCodeRead
	svc := req.Service
	res, miss, why := s.sourceRepoFor(ctx, svc)
	out.RepoSource = res.Source
	if miss != "" {
		out.Outcome, out.Reason = miss, why
		return out
	}
	// v0.10.1563 — kullanıcı başına git çağrı sınırı (chat_source_rate.go);
	// yalnız depo çözüldükten sonra sayılır.
	if ok, retry := s.sourceRateAllow(ctx, sourceRateRead); !ok {
		out.Outcome, out.Reason = devops.SourceRateLimited, sourceRateReason(sourceRateRead, retry)
		return out
	}
	sr := devops.SourceRequest{
		Repo: res.Repo, Hint: res.Project, Service: svc,
		File: req.File, Line: req.Line, Context: req.ContextLines, Version: version,
	}
	if cosreV2Marked(ctx) { // pencerenin kullandığı sınıflar da okunur (devops/source_related.go)
		sr.Related = devops.SourceRelatedMax
		sr.AllowRelated = func() bool {
			ok, _ := s.sourceRateAllow(ctx, sourceRateRead)
			return ok
		}
	}
	out.SourceRead = s.devops.ReadSource(ctx, sr)
	if out.Version != "" {
		out.VersionBasis = basis
	}
	return out
}

// sourceRepoFor — kapsamdan GEÇMİŞ servisin deposu: katalog pini
// (buildCodeContext ile AYNI karar; fail-closed: pin okunamazsa konvansiyona
// düşülmez, yanlış depodan kod okunmaz) → ResolveRepo. Ağ yok. miss doluysa
// depo yok (catalog_error | repo_unresolved) ve why gerekçe.
func (s *Server) sourceRepoFor(ctx context.Context, svc string) (devops.RepoResolution, devops.SourceOutcome, string) {
	// v0.10.2542 — kod turunun sunucu-çözümlü hedefi (chat_code_target.go):
	// kod araması adayında depo + proje doğrudan (pin / konvansiyon yok).
	if t := refTargetFor(ctx, svc); t != nil { // 2026-12-19 — açılmış referans depo (chat_code_scope_ext.go)
		return refResolution(t), "", ""
	}
	tgt := codeTargetFor(ctx, svc)
	if tgt != nil && tgt.Repo != "" && tgt.Service == "" {
		return codeTargetResolution(tgt, devops.RepoResolution{}), "", ""
	}
	pin := ""
	if s.store != nil {
		md, err := s.store.GetServiceMetadataStrict(ctx, svc)
		mdRepo := ""
		if md != nil {
			mdRepo = md.Repository
		}
		p, abort := pinReadDecision(mdRepo, md != nil, err)
		if abort != "" {
			return devops.RepoResolution{}, devops.SourceCatalogError, abort
		}
		pin = p
	}
	res := devops.ResolveRepo(svc, pin, s.devops.ResolveConfig())
	if res.Repo == "" {
		reason := res.Reason
		if reason == "" {
			reason = "servis için depo çözülemedi"
		}
		return res, devops.SourceRepoUnresolved, reason
	}
	return codeTargetResolution(tgt, res), "", "" // v0.10.2542 — seçilen proje (yalnız bu konuşma)
}

// traceServiceNames — SAF: span'lerdeki servis adları (tekil, sıralı).
func traceServiceNames(spans []chstore.SpanRow) []string {
	seen := map[string]bool{}
	var out []string
	for _, sp := range spans {
		if n := sp.ServiceName; n != "" && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

func containsString(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// sourceSubject — sohbetin trace öznesi (alışveriş ctx'inde); span'ler
// TEMBEL ve alışveriş başına EN ÇOK BİR KEZ okunur (kapsam + sürüm aynı okuma).
type sourceSubject struct {
	traceID, spanID string
	once            sync.Once
	spans           []chstore.SpanRow
}

type sourceSubjectKey struct{}

// withSourceSubject — trace takibinin öznesini araç ctx'ine bağlar (boş id → ctx aynen).
func withSourceSubject(ctx context.Context, traceID, spanID string) context.Context {
	if strings.TrimSpace(traceID) == "" {
		return ctx
	}
	return context.WithValue(ctx, sourceSubjectKey{}, &sourceSubject{traceID: traceID, spanID: spanID})
}

// subjectSpans — öznenin span'leri (bir kez okunur; okunamazsa boş).
func (s *Server) subjectSpans(ctx context.Context, sub *sourceSubject) []chstore.SpanRow {
	sub.once.Do(func() { sub.spans = s.sourceSubjectSpans(ctx, sub.traceID) })
	return sub.spans
}

// sourceSubjectSpans — explain'in trace okuması (resolveTraceSpans: Tempo önce,
// sonra CH). Store'suz sunucu (yalnız testler) Tempo'yla sınırlı.
func (s *Server) sourceSubjectSpans(ctx context.Context, traceID string) []chstore.SpanRow {
	if s.store == nil {
		if s.tempo != nil && s.tempo.Configured() {
			if spans, err := s.tempo.LookupTrace(ctx, traceID); err == nil {
				return spans
			}
		}
		return nil
	}
	spans, _, err := s.resolveTraceSpans(ctx, traceID)
	if err != nil {
		return nil
	}
	return spans
}

// subjectServiceVersion — SAF: explain'in sürüm yardımcısı (anomaly.StackVersion,
// v0.10.1044). Odak span İSTENEN servise aitse önce onun sürümü (canary dersi:
// çoğunluk patlayan sürümü kaybeder), değilse o servisin span'lerinde çoğunluk.
func subjectServiceVersion(spans []chstore.SpanRow, service, spanID string) string {
	focus := ""
	for _, sp := range spans {
		if sp.SpanID == spanID && sp.ServiceName == service {
			focus = spanID
			break
		}
	}
	return anomaly.StackVersion(spans, service, focus, nil)
}

// chatSourceCodePromptTR — read_source_code bu turun kataloğundaysa döngü
// prompt'una giren kısa ek; değilse "" ve döngü prompt'u bayt bayt eskisi.
func chatSourceCodePromptTR(tools []mcp.Tool) string {
	if !hasTool(tools, mcptools.SourceCodeToolName) {
		return ""
	}
	if hasTool(tools, mcptools.RepoOverviewToolName) { // v0.10.2540 — yoksa ek bayt bayt eski
		return copilot.SourceCodeChatAddendum() + "\n\n" + copilot.RepoOverviewAddendum() + "\n\n"
	}
	return copilot.SourceCodeChatAddendum() + "\n\n"
}

// chatStepPreview — step-result önizlemesi. read_source_code'un başarılı
// sonucu YALNIZ referans olarak tele çıkar (yol:aralık · ref; kod satırı YOK —
// "kod tarayıcıya gitmez"); hata sonucu (argüman hatası, ToolErrorJSON — kod
// taşımaz) ve diğer araçlar bugünkü 4 KB kırpmasından geçer.
func chatStepPreview(tool, content string, isErr bool) (string, bool) {
	if tool == mcptools.SourceCodeToolName && !isErr {
		ref, _ := clipStepPreview(mcptools.SourceCodeReference(content))
		return ref, false
	}
	if tool == mcptools.RepoOverviewToolName && !isErr { // v0.10.2540 — yalnız künye
		ref, _ := clipStepPreview(mcptools.RepoOverviewReference(content))
		return ref, false
	}
	return clipStepPreview(content)
}

// chatFollowUpEvidence — trace takibinin sayı denetimi kanıtına giren çıktı:
// read_source_code için YALNIZ referans satırı (koddaki sabitler ve satır
// numaraları uydurulmuş bir sayıyı temellendirmesin); diğer araçlar aynen.
func chatFollowUpEvidence(tool, content string) string {
	if tool == mcptools.SourceCodeToolName {
		return mcptools.SourceCodeRefLine(content)
	}
	if tool == mcptools.RepoOverviewToolName { // v0.10.2540 — sayılar kanıt olmasın: yalnız künye
		return mcptools.RepoOverviewRefLine(content)
	}
	return content
}

// chatCodeReadSummary — yürütülen read_source_code çağrısının ai_calls özeti
// (maskeli; kod yok). Başka araç ya da hata → "".
func chatCodeReadSummary(tool, content string, isErr bool) string {
	if tool != mcptools.SourceCodeToolName || isErr {
		return ""
	}
	return mcptools.SourceCodeLogSummary(content)
}

// chatPromptSample — ai_calls prompt örneği: operatörün son mesajı + (varsa)
// okunan kodun MASKELİ özetleri; explain yolunun "[kod: …]" sözleşmesinin
// sohbet ikizi. Kod okunmadıysa bayt bayt eski örnek.
func chatPromptSample(user string, codeReads []string) string {
	if len(codeReads) == 0 {
		return user
	}
	return user + "\n\n" + strings.Join(codeReads, "\n")
}
