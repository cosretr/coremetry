package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/devops"
	"github.com/cilcenk/coremetry/internal/stackparse"
)

// copilot_code.go — "Kodu da incele" (v0.9.831).
//
// Explain uçlarına opsiyonel `{"includeCode": true}` gövdesi geldiğinde
// bu dosya devreye girer: stacktrace → frame'ler → servis→depo çözümü →
// kaynak penceresi → prompt'a KOD BAĞLAMI bloğu. Sonra çağrı, kod
// gövdesini ai_calls kaydından MASKELEYEN sarmalayıcıdan geçer.
//
// Varsayılan KAPALI ve geriye uyumlu: gövdesiz POST (bugünkü tüm
// çağrılar) bayt-bayt eski prompt'u ve eski davranışı alır.

// explainOptions — Explain uçlarının opsiyonel gövdesi.
type explainOptions struct {
	IncludeCode bool `json:"includeCode"`
	// Tz / TzOffsetMin (v0.10.745) — tarayıcının saat dilimi, sohbet
	// bağlamındaki çiftin aynısı (copilot_chat.go). Kanıttaki mutlak
	// damgalar bu dilimde yazılır; yoksa UTC (etiketli). Gövdede ya da
	// sorgu dizesinde (insight GET ucu gövde taşımaz) gelebilir.
	Tz          string `json:"tz"`
	TzOffsetMin int    `json:"tzOffsetMin"`
}

// location — dilimi çözer: IANA adı (DST doğru) > sabit ofset > UTC.
// chatLocationNamed'in şekil kapısı geçersiz adı sessizce ofsete düşürür.
func (o explainOptions) location() *time.Location {
	return chatLocationNamed(o.Tz, o.TzOffsetMin)
}

// decodeExplainOptions — gövdeyi okur. BOŞ GÖVDE GEÇERLİDİR: bu uçlar
// v0.9.408'den beri gövdesiz POST alıyor ve her mevcut çağıran öyle
// çağırıyor. Bozuk JSON de sessizce varsayılana düşer — bir açıklama
// isteğini gövde ayrıştırma hatasıyla 400'lemek, opsiyonel bir
// zenginleştirme uğruna çalışan bir yüzeyi kırmak olurdu.
func decodeExplainOptions(r *http.Request) explainOptions {
	var o explainOptions
	if r == nil {
		return o
	}
	if r.Body != nil {
		// 4KB yeter: gövdede bir bayrak + dilim çifti var.
		b, err := io.ReadAll(io.LimitReader(r.Body, 4096))
		if err == nil && len(strings.TrimSpace(string(b))) > 0 {
			_ = json.Unmarshal(b, &o)
		}
	}
	// v0.10.745 — sorgu dizesi yalnız gövdenin BOŞ bıraktığını doldurur
	// (gövde yazan çağıran kazanır); insight GET ucu yalnız buradan gelir.
	q := r.URL.Query()
	if o.Tz == "" {
		o.Tz = strings.TrimSpace(q.Get("tz"))
	}
	if o.TzOffsetMin == 0 {
		if n, err := strconv.Atoi(strings.TrimSpace(q.Get("tzOffsetMin"))); err == nil {
			o.TzOffsetMin = n
		}
	}
	return o
}

// buildCodeContext — servis + stacktrace'ten kaynak pencereleri.
//
// FAIL-OPEN her adımda: devops yok, katalogda depo yok, konvansiyon
// tutmadı, dosya ağaçta yok — hepsi boş bağlam + Reason. Açıklama
// yine üretilir, yalnızca kodsuz.
//
// v0.9.1241 — FetchCode'a VARAMAYAN çıkışlar da sayılır. Sayaç
// "operatör kod istedi" anını ölçmeli; yalnız işin devops paketine
// kadar gelebilen kısmını ölçerse, en sık çıkmazlar (stack yok, depo
// çözülemedi) isabet oranının dışında kalır ve oran olduğundan iyi
// görünür. TEK sayılmayan dal s.devops==nil: sayaçlar Service'e ait,
// Service yoksa sayacak yer de yok — ve o hâlde ölçülecek bir
// entegrasyon zaten yoktur.
//
// version (v0.10.1044, operatör: "Kod, dalın ucundan değil çalışan
// sürümden okunsun") — stack'i basan servisin olay anındaki çalışan sürümü
// (anomaly.StackServiceVersion; trace explain ve exception explain elindeki
// span'lerden seçer, ek okuma yok). FetchCodeAt onu frame linklerinin
// VersionRef eşlemesiyle commit'e bağlar; boşsa ya da ref yoksa dal ucu.
func (s *Server) buildCodeContext(ctx context.Context, service, stack, version string) devops.CodeContext {
	if s.devops == nil {
		// Sayaç YOK (Service yok), ama SINIF var: v0.9.1243'ten beri
		// sınıf tek bir çağrının kaydına da yazılıyor ve o kayıt
		// Service'ten bağımsız. "Sayılmıyorsa adı da olmasın" demek,
		// maskeli kopyada bu hâli "sebep bilinmiyor" diye göstermek
		// olurdu — oysa sebep tam olarak biliniyor.
		return devops.CodeContext{
			Reason:  "kod entegrasyonu yapılandırılmamış",
			Outcome: devops.CodeUnconfigured,
		}
	}
	// v0.10.1451 — R1 localOnly (karar 8): kod yalnız yerel profile gider;
	// yerel profil yoksa kod HİÇ çekilmez, model ve panel dürüst gerekçeyi görür.
	if !s.localOnlyAvailable(ctx) {
		return devops.CodeContext{Reason: localOnlyClosedReason, Outcome: devops.CodeUnconfigured}
	}
	if strings.TrimSpace(stack) == "" {
		const reason = "bu kayıtta stacktrace yok"
		s.devops.RecordCodeOutcome(devops.CodeNoStack, reason)
		return devops.CodeContext{Reason: reason, Outcome: devops.CodeNoStack}
	}
	// Katalog pini önce: elle girilen depo konvansiyonu EZER.
	repoPin := ""
	if service != "" && s.store != nil {
		md, err := s.store.GetServiceMetadataStrict(ctx, service)
		mdRepo := ""
		if md != nil {
			mdRepo = md.Repository
		}
		pin, abort := pinReadDecision(mdRepo, md != nil, err)
		if abort != "" {
			s.devops.RecordCodeOutcome(devops.CodeCatalogError, abort)
			return devops.CodeContext{Reason: abort, Outcome: devops.CodeCatalogError}
		}
		repoPin = pin
	}
	res := devops.ResolveRepo(service, repoPin, s.devops.ResolveConfig())
	if res.Repo == "" {
		reason := res.Reason
		if reason == "" {
			reason = "servis için depo çözülemedi"
		}
		s.devops.RecordCodeOutcome(devops.CodeRepoUnresolved, reason)
		return devops.CodeContext{Reason: reason, Source: res.Source, Outcome: devops.CodeRepoUnresolved}
	}
	// v0.9.1183 — res.Project, proje ÖNERİSİ: pinin kendi taşıdığı proje
	// (v0.9.1240) ya da servis önekinden türetilen ad (svc-… → SVC).
	// FetchCode onu yalnız ayardaki Project boşken kullanır; öneri boşsa
	// içindeki Reason çıkmazı üç kaynak üzerinden anlatır.
	// v0.10.73 — HATA METNİNİN ANDIĞI KAYNAK DOSYALAR da aday.
	//
	// Frame'ler yalnız .java veriyor; bir sorgu hatasında asıl kanıt
	// çoğu zaman mapper XML'i ya da SQL parçasıdır. Adaylar HAM stack
	// metninden çıkarılıyor (ParseJava frame olmayan satırları atıyor,
	// oysa mesaj tam orada).
	// errTokens (v0.10.100, operatör-raporlu "Aslında kod var"): hata
	// kodunun kendisi dil-bağımsız arama anahtarıdır — zincir başka
	// dildeki bir servise indiğinde (.cs fırlatıcı) frame-türevi arama
	// yapısal olarak ıskalar, token araması bulur.
	// v0.10.1047 (mono-repo) — HAM servis adı da gider: `{service}`'li sürüm
	// deseni onu frame linkleriyle aynı yerde (resolveRevision) soyar.
	cc := s.devops.FetchCodeAt(ctx, res.Repo, res.Project,
		stackparse.ParseJava(stack), stackparse.ResourceRefs(stack),
		stackparse.ErrorCodeTokens(stack), service, version)
	// v0.10.2683 — uygulama çerçevesi yok ama yığın bir birikim deseni
	// taşıyor: servisin deposunda OLASI yer aranır. Sayaç ARTMAZ (istek
	// no-stack olarak sayıldı; operasyon yolunun emsali).
	if cc.Empty() && cc.Outcome == devops.CodeNoStack {
		if p, ok := devops.MatchStackPattern(stack); ok {
			pc := s.devops.FetchPatternCode(ctx, devops.PatternCodeRequest{
				Repo: res.Repo, Hint: res.Project, Service: service, Version: version, Pattern: p})
			if pc.BrowseURL == "" {
				pc.BrowseURL = cc.BrowseURL
			}
			cc = pc
		}
	}
	cc.Source = res.Source
	return cc
}

// pinReadDecision — katalog okumasının ÜÇ hâli → (pin, iptal nedeni).
// Saf; tablo-testli. v0.9.1236.
//
// Ayrım neden bu kadar önemli: bu yolda FAIL-OPEN'ın yönü değişiyor.
// Her yerde "kod gelmezse açıklama yine üretilsin" doğrudur, çünkü en
// kötü sonuç eksik kanıttır. Burada değil — operatör bir depo PİNLEDİ,
// yani konvansiyonun VAR OLAN ama YANLIŞ bir depoya çözüldüğünü zaten
// biliyor. Pin okunamadığında konvansiyona düşmek, tam da operatörün
// kapattığı hataya geri açmak ve BAŞKA bir uygulamanın kaynağını
// "kanıt" diye modele ve ekrana koymak demektir. Eksik kanıt kurtarılır,
// yanlış kanıt kurtarılamaz — o yüzden bu tek adım fail-CLOSED.
//
// Üç hâl BİLİNÇLİ olarak ayrı: (a) hata → iptal, (b) satır yok →
// konvansiyon (servis henüz küratörlenmemiş, normal), (c) satır var ama
// repository boş → konvansiyon (operatör diğer alanları doldurmuş,
// depoyu bilerek boş bırakmış). (b) ile (c) aynı sonuca çıkar ama aynı
// şey değildir; birleştirmek, ileride biri değişince ötekini de sessizce
// taşırdı.
func pinReadDecision(repo string, found bool, err error) (pin, abort string) {
	if err != nil {
		// Hata METNİ taşınmıyor: bu dize operatör ekranına ve AI
		// yüzeyine gidiyor, CH hatası ise bağlantı dizesini (parola
		// dahil) içerebilir. Teşhis sunucu loglarında duruyor.
		return "", "servis kataloğu okunamadı — yanlış depoya düşmemek için kod bağlamı atlandı"
	}
	if !found {
		return "", ""
	}
	return strings.TrimSpace(repo), ""
}

// codeContextPayload — yanıtın `code` alanı: hangi depodan hangi dosyanın
// hangi aralığı okundu. Pencerelerin tamamı tarayıcıya gitmez; cevabın andığı
// satırlar (±4) 2026-12-17 operatör kararıyla cevap METNİNDE gösterilir
// (finishCodeAnswer).
type codeContextPayload struct {
	Repo   string           `json:"repo,omitempty"`
	Branch string           `json:"branch,omitempty"`
	Source string           `json:"source,omitempty"` // pin | convention
	Files  []codeFileRefDTO `json:"files,omitempty"`
	Reason string           `json:"reason,omitempty"`
	// BrowseURL (v0.10.60) — operatörün tarayıcıda açabileceği depo linki.
	// Depo bir TAHMİNE dayanabiliyor (konvansiyon); operatörün tahmini
	// doğrulamasının tek yolu linke bakmak.
	BrowseURL string `json:"browseUrl,omitempty"`
	// Version / Commit (v0.10.1044) — kod ÇALIŞAN SÜRÜMÜN commit'inden
	// okunduysa o sürüm ve commit; boş = kod Branch'in ucundan. Kaynak
	// satırı bunu "1.4.2 (çalışan sürüm)" / "release (dal)" diye ayırır.
	// Sürüm bilinip ref bulunamadıysa ikisi de boş, neden Reason'da.
	Version string `json:"version,omitempty"`
	Commit  string `json:"commit,omitempty"`
	// Operation / OperationSource / OtherOperations / OperationLookup
	// (v0.10.1330) — stack yokken kod trace'in ANA operasyonundan arandıysa:
	// operasyon kodu, kaynağı (oracle | span), okunmayan diğer operasyonlar ve
	// aramanın hâli (ok | off = Code Search kapalı | failed). Yalnız trace explain.
	Operation       string   `json:"operation,omitempty"`
	OperationSource string   `json:"operationSource,omitempty"`
	OtherOperations []string `json:"otherOperations,omitempty"`
	OperationLookup string   `json:"operationLookup,omitempty"`
	// OperationCandidates (v0.10.1349) — kesin operasyon yokken fonksiyon kodu
	// sözlüğünden DENENEN aday operasyonlar (≤2; OperationSource
	// "function-code"). OperationLookup ayrıca "none" olabilir.
	OperationCandidates []string `json:"operationCandidates,omitempty"`
}

type codeFileRefDTO struct {
	Path     string `json:"path"`
	FromLine int    `json:"fromLine"`
	ToLine   int    `json:"toLine"`
	// Line — frame'in işaret ettiği hata satırı (v0.9.1254): modelin
	// ">>>" ile işaretlendiği satırın numarası. Kod İÇERİĞİ tarayıcıya
	// gitmez (bilinçli); numara, operatörün "model neye baktı"yı
	// içeriksiz görebildiği en küçük dürüst iz.
	Line int `json:"line,omitempty"`
	// v0.10.353 — pencerenin gerçek deposu ve DevOps dosya+satır linki.
	Repo string `json:"repo,omitempty"`
	URL  string `json:"url,omitempty"`
	// Kind (v0.10.1330) — "operation" (operasyonun giriş metodu) | "callee"
	// (onun çağırdığı yönetici metodu); stack penceresinde boş.
	Kind string `json:"kind,omitempty"`
}

// codePayload — CodeContext → wire. requested=false ise nil döner:
// kutuyu işaretlemeyen operatöre "kod yok" diye bir alan göstermek,
// olmayan bir arıza bildirmek olurdu.
func codePayload(cc devops.CodeContext, requested bool) *codeContextPayload {
	if !requested {
		return nil
	}
	p := &codeContextPayload{
		Repo: cc.Repo, Branch: cc.Branch, Source: cc.Source, Reason: cc.Reason,
		BrowseURL: cc.BrowseURL,
	}
	if cc.FromRunningVersion() {
		p.Version, p.Commit = cc.Revision.Version, cc.Revision.SHA
	}
	for _, w := range cc.Windows {
		if w.Pattern { // hata satırı yok; ekrandaki satır aranan çağrınınki
			w.Line = w.CallLine
		}
		p.Files = append(p.Files, codeFileRefDTO{Path: w.Path, FromLine: w.FromLine, ToLine: w.ToLine, Line: w.Line, Repo: w.Repo, URL: w.WebURL, Kind: codeFileKind(w)})
	}
	return p
}

// codeFileKind — v0.10.1330: pencerenin türü (operasyon yolu); stack'te "".
func codeFileKind(w devops.CodeWindow) string {
	switch {
	case w.Pattern:
		return "pattern"
	case w.Callee:
		return "callee"
	case w.Operation:
		return "operation"
	}
	return ""
}

// isContextOverflowErr — sağlayıcı hatası "prompt bağlama sığmadı" mı?
// Saf; tablo-testli.
//
// İki koşul BİRLİKTE aranıyor: 400/413 sınıfı bir ret VE taşmaya işaret
// eden bir ifade. Yalnız "400" yetmez — response_format'ı reddeden bir
// 400 de vardır (copilot.go'daki mevcut JSON-mode merdiveni) ve onu
// taşma sanıp kodu yarıya indirmek yanlış teşhistir: cevap yine
// gelmez, üstüne bir çağrı daha yakılır.
func isContextOverflowErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	if !strings.Contains(msg, "400") && !strings.Contains(msg, "413") {
		return false
	}
	for _, kw := range []string{
		"context length", "context_length", "context window", "maximum context",
		"too long", "too large", "exceed", "token limit", "tokens limit",
		"input length", "prompt is too", "reduce the length",
	} {
		if strings.Contains(msg, kw) {
			return true
		}
	}
	return false
}

// copilotExplainCode — kod bağlamlı Explain çağrısı.
//
// İki iş yapıyor, ikisi de burada olmak zorunda:
//
//  1. MASKELEME. Sağlayıcıya TAM prompt (kod dahil) gider; ai_calls
//     kaydına kod bloğu yerine `[kod: repo/dosya:aralık · N satır]`
//     özeti yazılır. Kaynak kod telemetri deposuna yazılmaz.
//  2. TAŞMA YENİDEN DENEMESİ. Bağlam taşması 400'ünde kod bloğu YARIYA
//     indirilip BİR kez yeniden denenir. copilot.go'daki mevcut
//     400-merdivenine (JSON mode / response_format yoklaması)
//     DOKUNULMUYOR — o merdiven parametre reddini çözer, bu katman
//     prompt boyutunu; ikisi farklı sorun ve tek bir yerde
//     birleştirilirse hangi hipotezin denendiği okunamaz hale gelir.
//
// Kod bağlamı boşsa doğrudan kodsuz yola düşer (fail-open) — ama
// SESSİZCE değil: v0.9.1243'ten beri maskeli kayda "[kod alınamadı:
// <sınıf>]" işareti düşer. Bu fonksiyona YALNIZ operatör "Kodu da
// incele"yi işaretlediğinde girilir (iki çağıranın ikisi de
// opts.IncludeCode kapısının arkasında), dolayısıyla işaretin varlığı
// "istendi" demektir ve yokluğu "hiç istenmedi".
func (s *Server) copilotExplainCode(r *http.Request, systemNoCode, systemWithCode, user string, cc devops.CodeContext) (string, error) {
	return s.copilotExplainEvidence(r, systemNoCode, systemWithCode, user, cc, schemaEvidence{})
}

// copilotExplainEvidence (v0.10.115) — copilotExplainCode + ŞEMA bölümü.
// Bütçe sırası (operatör direktifi): kod > şema > SQL (kod penceresi
// içinde) > log. Şema bloğu kod bloğunun ARKASINA eklenir; kod yokken de
// gider (SQLCODE'lu hatada tablo/kolon tanımı kod olmadan da kanıttır).
// Maske: şema bloğu ai_calls kopyasında "[şema: T · N kolon]" özetiyle.
func (s *Server) copilotExplainEvidence(r *http.Request, systemNoCode, systemWithCode, user string, cc devops.CodeContext, se schemaEvidence) (string, error) {
	// v0.10.114 — kod bağlamı span'a gitsin diye isteğe iliştirilir
	// (ai_span.go); sarmalayıcılar ctx'ten okur.
	r = withExplainEvidence(r, cc, se)
	// v0.10.1406 — gövde explainEvidenceRun'da (sohbet ikiziyle ortak); tek
	// çağrı biçimi: copilotExplainMasked (logUser == user → maske yok, yani
	// eski copilotExplain çağrısıyla birebir).
	return explainEvidenceRun(func(system, u, logUser string, sensitive bool) (string, error) {
		if sensitive { // v0.10.1451 — kod bloğu → yalnız yerel profil (karar 8)
			return s.copilotExplainMaskedSensitive(r, system, u, logUser, copilot.SensitiveCode)
		}
		return s.copilotExplainMasked(r, system, u, logUser)
	}, systemNoCode, systemWithCode, user, cc, se)
}

// copilotExplainEvidenceCtx — v0.10.1406 (Tek CoSRE adım 3: sohbette "Kodu da
// incele"): copilotExplainEvidence'ın ctx ikizi. Sohbet turunun *http.Request'i
// /api/copilot/chat'tir — onu geçirmek yüzeyi "chat" yapar ve exchange
// kimliğini kaybettirirdi; ctx yolu sohbet handler'ının kurduğu meta'yı
// (kullanıcı, exchange) taşır, yalnız yüzeyi ezer (explain-…:chat). Maske,
// taşma yarılaması, kod alıntısı genişletmesi BİREBİR aynı gövdeden.
func (s *Server) copilotExplainEvidenceCtx(ctx context.Context, surface, systemNoCode, systemWithCode, user string, cc devops.CodeContext, se schemaEvidence) (string, error) {
	return explainEvidenceRun(func(system, u, logUser string, sensitive bool) (string, error) {
		kind := copilot.SensitiveKind("")
		if sensitive { // v0.10.1451
			kind = copilot.SensitiveCode
		}
		return s.copilotExplainSurfaceMasked(ctx, surface, system, u, logUser, kind)
	}, systemNoCode, systemWithCode, user, cc, se)
}

// explainMaskedCall — tek model çağrısı: gerçek prompt (system, user), ai_calls
// kopyası logUser (== user → maske yok). v0.10.1406. v0.10.1451 — sensitive:
// prompt kod bloğu taşıyor (yalnız explainWithCodeBlock) → localOnly kapısı.
type explainMaskedCall func(system, user, logUser string, sensitive bool) (string, error)

// explainEvidenceRun — v0.10.1406: copilotExplainEvidence'ın gövdesi (v0.10.115
// davranışı aynen), çağrı biçiminden bağımsız — HTTP düğmesi istekle, sohbet
// turu ctx ile çağırır.
func explainEvidenceRun(call explainMaskedCall, systemNoCode, systemWithCode, user string, cc devops.CodeContext, se schemaEvidence) (string, error) {
	block := cc.PromptBlock()
	if block == "" {
		// v0.10.112 — KOD İSTENDİ, ÇÖZÜLEMEDİ → modele SÖYLENİR (operatör
		// direktifi 2026-08-28; v0.9.1243'ün tersine, gerekçe
		// CodeContext.MissingBlock'ta). System prompt kodlu varyant kalır:
		// "kaynak çözülemedi" kuralı orada. Kayıt kopyası eskisi gibi
		// yalnız ıska işaretini taşır — blok kod içermediği için maskeye
		// gerek yok, ama kaydın sözleşmesi "[kod alınamadı: sınıf]".
		return explainMissingCode(call, systemWithCode, user, cc, se)
	}
	out, err := explainWithCodeBlock(call, systemWithCode, user, block+se.Block, cc.LogSummary()+se.Summary)
	if err == nil {
		// v0.10.544 — kod alıntıları ±1 satır bağlam + vurgu (pencereden).
		return finishCodeAnswer(out, cc), nil
	}
	if !isContextOverflowErr(err) {
		return out, err
	}
	half := cc.Halved()
	hb := half.PromptBlock()
	if hb == "" || hb == block {
		// Küçültecek bir şey kalmadı: kodsuz dene, cevapsız bırakma.
		// Kod BURADA vardı ama prompt'a sığmadı — taksonomideki bir
		// çıkmaz değil, o yüzden sınıf değil gerekçe yazılıyor. Kayda
		// "ıska" demek yine de doğru: bu SATIRIN prompt'unda kod yok.
		// v0.10.112 — model de öğrenir: pencereler düşürülür, gerekçe
		// MissingBlock'la gider (kodsuz system prompt: bağlam zaten dar).
		dropped := devops.CodeContext{Repo: cc.Repo, Reason: "bağlam taşması — kod bloğu prompt'a sığmadı"}
		return explainNoCode(call, systemNoCode, user+dropped.MissingBlock()+se.Block,
			devops.FormatCodeMissNote("", "bağlam taşması — kod bloğu prompt'a sığmadı")+se.Summary)
	}
	out, err = explainWithCodeBlock(call, systemWithCode, user, hb+se.Block, half.LogSummary()+se.Summary)
	if err == nil {
		out = finishCodeAnswer(out, half)
	}
	return out, err
}

// explainMissingCode (v0.10.112) — kod istendi, çözülemedi: gerçek
// prompt = kodlu system + user + MissingBlock (kod yok, yalnız gerekçe);
// kayıt kopyası = user + "[kod alınamadı: sınıf]" (v0.9.1243 sözleşmesi
// aynen — /ai "hiç istenmedi"den ayırt edebilsin).
func explainMissingCode(call explainMaskedCall, systemWithCode, user string, cc devops.CodeContext, se schemaEvidence) (string, error) {
	return call(systemWithCode, user+cc.MissingBlock()+se.Block, user+cc.LogMissSummary()+se.Summary, false)
}

// mapperBlocks — kod bağlamındaki statement/kaynak pencerelerinin
// içeriği (şema hedefi çıkarımı için, appschema.TargetsOf satır
// öneklerini/XML'i soyar). Saf.
func mapperBlocks(cc devops.CodeContext) []string {
	var out []string
	for _, w := range cc.Windows {
		if w.Resource && w.Content != "" {
			out = append(out, w.Content)
		}
	}
	return out
}

// explainNoCode — kodsuz çağrı + maskeli kayda ıska işareti.
//
// v0.10.112 öncesi gerekçe ("modele 'kod alınamadı' demek olmayan kanıt
// hakkında konuşmaya davetiye") yalnız kayıt için geçerli kaldı; gerçek
// prompt'a ne gideceğine çağıran karar verir (MissingBlock).
// v0.10.1406 — missNote boşsa logUser = user (maske yok; eski copilotExplain).
func explainNoCode(call explainMaskedCall, system, user, missNote string) (string, error) {
	if missNote == "" {
		return call(system, user, user, false)
	}
	return call(system, user, user+missNote, false)
}

// explainWithCodeBlock — tek çağrı: gerçek prompt = user + block,
// log kopyası = user + summary.
func explainWithCodeBlock(call explainMaskedCall, system, user, block, summary string) (string, error) {
	full := user + block
	return call(system, full, devops.MaskCodeInPrompt(full, block, summary), true)
}
