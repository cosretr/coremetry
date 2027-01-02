package api

// explain_trace_flow.go — v0.10.2511 (zincir biçimi, operatör onaylı düzen
// 2026-11-30): kartın "NE OLDU" bölümü. Satırları KOD üretir — sunucunun
// zaten hesapladığı hata zinciri (tracechain.Of) ya da kritik yol
// (tracechain.CriticalPath) span'lerinden; model satır yazmaz.
//
// Kural: en çok traceFlowMax satır, çağrı sırasıyla (kök önce). Her satır
// "çağıran → çağrılan", işlem / uç, sonuç (HTTP / gRPC kodu ya da durum) ve
// süre. Bir CLIENT span'i ile onun çağrılan taraftaki SERVER span'i tek satır
// olur. Hatanın kaynağı (zincirin ilk halkası) işaretlenir. Hata yoksa satırlar
// kritik yolun kökten en büyük paylı adıma kadarki span'leridir. En büyük paylı
// adım ayrıca Slowest'ta; UI onu yalnız yavaşlık / zaman aşımında ya da pay
// ≥%50 iken gösterir.
//
// v0.10.2519 (operatör-bildirimli, prod'un ilk gerçek cevapları):
//   - Satır metni: çağrılan BİR kez (çözülmüş servis adı, yoksa host); işlem
//     metot + TAM yol (host yok, ok yok). Sunucu normal uzunlukta kesmez (kart
//     sarar); yalnız traceFlowOpRunes'u aşan metin ORTADAN kesilir ki yolun
//     sonu okunsun. Giriş satırı ve en yavaş adım satırı da aynı kural.
//   - İstek başarısızken (kök hata ya da HTTP ≥ 400) hata zinciri yoksa
//     (çocuk span'lerin hiçbiri hatalı değil) kritik yoldaki en derin
//     BAŞARISIZ span hatanın kaynağı olarak işaretlenir; onun kritik yoldaki
//     tek baskın (süresinin ≥ yarısı) çağrısı başarılıysa o satıra
//     okUnderFail notu düşer ve modelin kanıtına tek satır girer
//     (traceOkUnderFailLine).

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/tracechain"
)

const (
	traceFlowMax      = 5
	traceFlowOpRunes  = 160 // v0.10.2519 — 80 → 160; aşan metin ortadan kesilir
	traceFlowSvcRunes = 160 // v0.10.2523 — 48 → 160; aşan ad ortadan kesilir (kart sarar)
)

// traceEvFlow — NE OLDU satırı (FE TraceEvidenceFlow).
type traceEvFlow struct {
	SpanID    string  `json:"spanId"`
	From      string  `json:"from,omitempty"` // çağıran servis ("" = dış istemci)
	To        string  `json:"to,omitempty"`   // çağrılan servis / host ("" = aynı servisin iç adımı)
	Op        string  `json:"op"`             // işlem / uç
	Result    string  `json:"result"`         // "HTTP 500" | "gRPC 14" | "hata" | "OK"
	Failed    bool    `json:"failed"`
	DurMs     float64 `json:"durMs"`
	ErrOrigin bool    `json:"errOrigin,omitempty"` // hatanın kaynağı
	Skip      int     `json:"skip,omitempty"`      // bu satırdan önce atlanan ara satır
	// OkUnderFail — v0.10.2519: bu çağrı başarılı döndü ama onu yapan istek
	// (ErrOrigin satırı) hata döndü; UI satıra sessiz not düşer.
	OkUnderFail bool `json:"okUnderFail,omitempty"`
	// Others — satırın çağıranının ana yolda olmayan çağrıları; Attempt — kaçıncı
	// deneme (yalnız başka hatalı denemesi varsa). explain_trace_branches.go.
	Others  *traceEvOthers `json:"others,omitempty"`
	Attempt int            `json:"attempt,omitempty"`
	// covers — v0.10.2523: satırın kapsadığı span'ler (birleşik CLIENT→SERVER
	// satırında ikisi); en yavaş adım zincirdeki satırını bununla bulur.
	covers []string
}

// traceEvSlowest — en büyük paylı adım.
type traceEvSlowest struct {
	traceEvFlow
	SharePct int `json:"sharePct"`
}

// traceFlowResult — SAF: span'in sonucu. 4xx tek başına hata sayılmaz (OTel:
// SERVER 4xx'te durum boş); isteğin kendisi 4xx döndüyse ya da onu çağıran istek
// başarısızsa sayılır (traceFlowCallerFailed).
func traceFlowResult(sp chstore.SpanRow, byID map[string]chstore.SpanRow) (string, bool) {
	code := tracechain.SpanFailure(sp).HTTPCode
	failed := sp.StatusCode == "error"
	if code > 0 {
		failed = failed || code >= 500 || (code >= 400 && traceFlowCallerFailed(sp, byID))
		return fmt.Sprintf("HTTP %d", code), failed
	}
	if g := tracechain.SpanAttr(sp, "rpc.grpc.status_code"); g != "" {
		return "gRPC " + g, failed || g != "0"
	}
	if failed {
		return "hata", true
	}
	return "OK", false
}

// traceFlowCallerFailed — SAF: span'i çağıran istek başarısız mı. Sonucu
// bilinen ilk üst span karar verir; kodsuz ara adımlar atlanır. Giriş span'inin
// üstündeki CLIENT / PRODUCER aynı çağrının öteki ucudur, çağıran sayılmaz.
// Üstü olmayan span (ya da üstü trace'te eksik giriş span'i) isteğin kendisidir
// → true; hiçbirinin sonucu bilinmiyorsa false.
func traceFlowCallerFailed(sp chstore.SpanRow, byID map[string]chstore.SpanRow) bool {
	par, ok := byID[sp.ParentSpanID]
	if !ok {
		return sp.ParentSpanID == "" || isEntrySpanKind(sp.Kind)
	}
	if isEntrySpanKind(sp.Kind) && tracechain.KindRank(par.Kind) == 1 {
		if par.ParentSpanID == "" {
			return true
		}
		par, ok = byID[par.ParentSpanID]
	}
	for n := 0; ok && n < tracechain.MaxHops; n++ {
		if g := tracechain.SpanAttr(par, "rpc.grpc.status_code"); traceSpanReqFailed(par) || (g != "" && g != "0") {
			return true
		}
		if tracechain.SpanSucceeded(par) {
			return false
		}
		par, ok = byID[par.ParentSpanID]
	}
	return false
}

// traceSpanReqFailed — SAF (v0.10.2519): istek anlamında başarısız mı
// (durum hata ya da HTTP ≥ 400).
func traceSpanReqFailed(sp chstore.SpanRow) bool {
	return sp.StatusCode == "error" || tracechain.SpanFailure(sp).HTTPCode >= 400
}

// traceFlowPath — SAF: span'in TAM yolu (url.full → url.path → http.target
// sorgusuz → route); yoksa "".
func traceFlowPath(sp chstore.SpanRow) string {
	if _, p := tracechain.URLHostPath(tracechain.SpanAttr(sp, "url.full", "http.url")); p != "" {
		return p
	}
	if p := tracechain.SpanAttr(sp, "url.path"); p != "" {
		return p
	}
	if t := tracechain.SpanAttr(sp, "http.target"); t != "" {
		if i := strings.IndexAny(t, "?#"); i >= 0 {
			t = t[:i]
		}
		if t != "" {
			return t
		}
	}
	return strings.TrimSpace(sp.HTTPRoute)
}

// traceRPCNameRe — "paket.Servis/Metot" ya da "servis/Metot" (baştaki "/" ile de).
// Öznitelik yoksa "/api/transfer" da buna uyar; traceIsRPCName ayırır.
var (
	traceRPCNameRe   = regexp.MustCompile(`^/?([\w.-]+)/(\w+)$`)
	traceRPCMethodRe = regexp.MustCompile(`^/[\w.-]+/[A-Z]\w*$`)
)

// traceIsRPCName — SAF: "/" ile başlayan ad yalnız rpc.* özniteliği ya da
// büyük harfle başlayan metot adı varsa RPC sayılır; yoksa HTTP yoludur.
func traceIsRPCName(sp chstore.SpanRow, name string) bool {
	return !strings.HasPrefix(name, "/") || traceRPCMethodRe.MatchString(name) ||
		tracechain.SpanAttr(sp, "rpc.system", "rpc.system.name", "rpc.service", "rpc.method", "rpc.grpc.status_code", "rpc.response.status_code") != ""
}

// traceFlowOp — SAF (v0.10.2519): satırın işlem metni — metot + TAM yol;
// yol yoksa span adı, içinden çağrılanın adı / host'u soyulmuş (çağrılan
// satırda bir kez, To'da yazılır).
func traceFlowOp(sp chstore.SpanRow, strip ...string) string {
	method := strings.TrimSpace(sp.HTTPMethod)
	if method == "" {
		method = tracechain.SpanAttr(sp, "http.request.method", "http.method")
	}
	if p := traceFlowPath(sp); p != "" {
		if method != "" {
			return method + " " + p
		}
		return p
	}
	name := strings.TrimSpace(sp.Name)
	// RPC adı "servis/Metot": çağrılan satırda yazılıysa yalnız metot kalır
	// ("/Screen" değil), başka bir servis adı taşıyorsa ad bölünmez.
	if m := traceRPCNameRe.FindStringSubmatch(name); m != nil && method == "" && traceIsRPCName(sp, name) && tracechain.SpanFailure(sp).HTTPCode == 0 {
		for _, s := range strip {
			if s = strings.TrimSpace(s); s != "" && (m[1] == s || strings.HasSuffix(m[1], "."+s)) {
				return m[2]
			}
		}
		return strings.TrimPrefix(name, "/")
	}
	for _, s := range strip {
		if s = strings.TrimSpace(s); s != "" && strings.Contains(name, s) {
			if n := strings.Join(strings.Fields(strings.ReplaceAll(name, s, " ")), " "); n != "" {
				name = n
			}
		}
	}
	return name
}

// traceFlowMid — SAF: tek satır; max rune'u aşarsa ORTADAN kesilir (baş ⅓,
// son ⅔ kalır — yolun sonu okunur).
func traceFlowMid(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= max || max < 3 {
		return s
	}
	head := max / 3
	tail := max - head - 1
	return string(r[:head]) + "…" + string(r[len(r)-tail:])
}

// traceFlowRows — SAF: çağrı sırasındaki span'lerden satırlar. sourceID =
// hatanın kaynağı span'i ("" = yok); okUnderID = başarılı dönen baskın
// alt çağrı (v0.10.2519; "" = yok).
func traceFlowRows(path []chstore.SpanRow, byID map[string]chstore.SpanRow, sourceID, okUnderID string) []traceEvFlow {
	var rows []traceEvFlow
	for i := 0; i < len(path); i++ {
		sp := path[i]
		kind := strings.ToLower(sp.Kind)
		row := traceEvFlow{SpanID: sp.SpanID, DurMs: float64(tracechain.SpanDurNs(sp)) / 1e6}
		target := sp
		switch kind {
		case "client", "producer":
			row.From = sp.ServiceName
			p := tracechain.PeerOf(sp)
			if i+1 < len(path) && path[i+1].ParentSpanID == sp.SpanID && isEntrySpanKind(path[i+1].Kind) {
				// çağrılan tarafın giriş span'i aynı satıra katılır
				callee := path[i+1]
				row.To = callee.ServiceName
				row.Op = traceFlowOp(callee)
				if traceFlowPath(callee) == "" && traceFlowPath(sp) != "" { // çağrılan yol taşımıyorsa çağıranın metot + yolu
					row.Op = traceFlowOp(sp)
				}
				res, failed := traceFlowResult(callee, byID)
				cres, cfailed := traceFlowResult(sp, byID)
				if !failed && cfailed { // çağrılan cevap vermeden düştü (timeout, bağlantı)
					res, failed = cres, cfailed
				}
				row.Result, row.Failed = res, failed
				row.ErrOrigin = callee.SpanID == sourceID || sp.SpanID == sourceID
				row.OkUnderFail = okUnderID != "" && (callee.SpanID == okUnderID || sp.SpanID == okUnderID)
				if callee.SpanID == sourceID {
					row.SpanID = callee.SpanID
				}
				row.covers = []string{sp.SpanID, callee.SpanID}
				i++
				rows = append(rows, row)
				continue
			}
			row.To = p.Target
			row.Op = traceFlowOp(sp, p.Target)
		case "server", "consumer":
			if par, ok := byID[sp.ParentSpanID]; ok && par.ServiceName != sp.ServiceName {
				row.From = par.ServiceName
			}
			row.To = sp.ServiceName
			row.Op = traceFlowOp(sp)
		default:
			row.From = sp.ServiceName
			row.Op = sp.Name
		}
		row.Result, row.Failed = traceFlowResult(target, byID)
		row.ErrOrigin = sp.SpanID == sourceID
		row.OkUnderFail = okUnderID != "" && sp.SpanID == okUnderID
		row.covers = []string{sp.SpanID}
		rows = append(rows, row)
	}
	for i := range rows {
		// v0.10.2523 — ad da işlem metni gibi: 160 rune'a dek tam, ötesi ortadan.
		rows[i].From = traceFlowMid(rows[i].From, traceFlowSvcRunes)
		rows[i].To = traceFlowMid(rows[i].To, traceFlowSvcRunes)
		rows[i].Op = traceFlowMid(rows[i].Op, traceFlowOpRunes)
		if rows[i].ErrOrigin {
			rows[i].Failed = true // kaynak tanım gereği başarısız (ör. kök HTTP 422)
		}
	}
	return rows
}

// traceFlowCap — SAF: en çok traceFlowMax satır; fazlasında kök satırı ve
// kaynağa en yakın son satırlar kalır, atlanan sayı ikinci satırda.
func traceFlowCap(rows []traceEvFlow) []traceEvFlow {
	if len(rows) <= traceFlowMax {
		return rows
	}
	tail := rows[len(rows)-(traceFlowMax-1):]
	out := append([]traceEvFlow{rows[0]}, tail...)
	out[1].Skip = len(rows) - traceFlowMax
	return out
}

// traceOkUnderChild — SAF (v0.10.2519): path[fi]'nin kritik yoldaki tek
// baskın çağrısı (aynı servisin iç adımlarından geçerek ilk CLIENT /
// PRODUCER span'i; süresi path[fi]'nin ≥ yarısı) başarılıysa indeksi, yoksa -1.
// Çağrılanın giriş span'i yolda hemen ardındaysa o da başarılı olmalı.
func traceOkUnderChild(path []chstore.SpanRow, fi int) int {
	f := path[fi]
	for j := fi + 1; j < len(path); j++ {
		sp := path[j]
		if tracechain.KindRank(sp.Kind) == 0 {
			if sp.ServiceName == f.ServiceName && !isEntrySpanKind(sp.Kind) {
				continue
			}
			return -1
		}
		if traceSpanReqFailed(sp) || 2*tracechain.SpanDurNs(sp) < tracechain.SpanDurNs(f) {
			return -1
		}
		if j+1 < len(path) && path[j+1].ParentSpanID == sp.SpanID && isEntrySpanKind(path[j+1].Kind) && traceSpanReqFailed(path[j+1]) {
			return -1
		}
		return j
	}
	return -1
}

// buildTraceFlow — SAF: NE OLDU satırları + en büyük paylı adım + durakların
// öteki çağrıları (satırda) ve hatalı kollar.
func buildTraceFlow(spans []chstore.SpanRow, chain tracechain.Chain, crit tracechain.CriticalPath) ([]traceEvFlow, *traceEvSlowest, traceFlowBranches) {
	if len(spans) == 0 {
		return nil, nil, traceFlowBranches{}
	}
	byID := make(map[string]chstore.SpanRow, len(spans))
	for _, sp := range spans {
		byID[sp.SpanID] = sp
	}
	root := traceRootSpan(spans)
	reqFailed := traceSpanReqFailed(root)
	idx := newTraceCallIndex(spans)
	var path []chstore.SpanRow
	sourceID, okUnderID := "", ""
	if chain.OK && len(chain.Hops) > 0 {
		for i := len(chain.Hops) - 1; i >= 0; i-- { // kök → kaynak
			path = append(path, chain.Hops[i].Span)
		}
		path = idx.lastTry(path)
		sourceID = path[len(path)-1].SpanID
	} else if crit.OK && len(crit.Steps) > 0 {
		var full []chstore.SpanRow
		for _, st := range crit.Steps {
			if sp, ok := byID[st.SpanID]; ok {
				full = append(full, sp)
			}
		}
		last := len(full) - 1
		if crit.Top >= 0 && crit.Top < len(crit.Steps) {
			last = min(crit.Top, last)
		}
		if reqFailed { // v0.10.2519 — zincir yok ama istek başarısız
			fi := -1
			for i, sp := range full {
				if traceSpanReqFailed(sp) {
					fi = i
				}
			}
			if fi >= 0 {
				sourceID = full[fi].SpanID
				last = max(last, fi)
				if ci := traceOkUnderChild(full, fi); ci >= 0 {
					okUnderID = full[ci].SpanID
					end := ci
					if ci+1 < len(full) && full[ci+1].ParentSpanID == full[ci].SpanID && isEntrySpanKind(full[ci+1].Kind) {
						end = ci + 1
					}
					last = max(last, end)
				}
			}
		}
		// v0.10.2523 — en yavaş adım zincir satırı olsun (ayrı ek satır değil).
		if si := traceSlowestIdx(crit, root.SpanID); si >= 0 && si < len(full) && full[si].SpanID == crit.Steps[si].SpanID {
			end := si
			if si+1 < len(full) && full[si+1].ParentSpanID == full[si].SpanID && isEntrySpanKind(full[si+1].Kind) {
				end = si + 1
			}
			last = max(last, end)
		}
		if last >= 0 {
			path = full[:last+1]
		}
	}
	if len(path) == 0 {
		path = []chstore.SpanRow{root}
		if reqFailed && sourceID == "" {
			sourceID = root.SpanID
		}
	}
	rows := traceFlowCap(traceFlowRows(path, byID, sourceID, okUnderID))
	br := idx.branches(path, rows)
	var slow *traceEvSlowest
	if si := traceSlowestIdx(crit, root.SpanID); si >= 0 && len(crit.Steps) >= traceCritMinSteps {
		top := crit.Steps[si]
		if sp, ok := byID[top.SpanID]; ok {
			r := traceFlowRows([]chstore.SpanRow{sp}, byID, sourceID, "")
			if len(r) == 1 {
				slow = &traceEvSlowest{traceEvFlow: r[0], SharePct: int(top.Share*100 + 0.5)}
				// zincirde bu adımın satırı varsa UI ONU etiketler (kimlik o satırınki).
				for _, row := range rows {
					if containsStr(row.covers, top.SpanID) {
						slow.SpanID = row.SpanID
						break
					}
				}
				for _, a := range br.Arms {
					if containsStr(a.Row.covers, top.SpanID) {
						slow.SpanID = a.Row.SpanID
					}
				}
			}
		}
	}
	return rows, slow, br
}

// traceSlowestIdx — SAF (v0.10.2523, operatör-bildirimli: isteğin kendi giriş
// span'i "en yavaş adım" diye son satırda çıktı). En yavaş adım kritik yolda
// ÖZ süresi (SelfOnPathNs) en büyük dış çağrı ya da yaprak adımdır: CLIENT /
// PRODUCER (DB dahil) ya da çocuksuz iç adım. Kök ve giriş span'leri (SERVER /
// CONSUMER) asla. Yoksa -1.
func traceSlowestIdx(crit tracechain.CriticalPath, rootID string) int {
	if !crit.OK {
		return -1
	}
	best := -1
	for i, st := range crit.Steps {
		if i == 0 || st.SpanID == rootID || st.SpanID == crit.RootSpanID || isEntrySpanKind(st.Kind) {
			continue
		}
		if tracechain.KindRank(st.Kind) == 0 && st.HasChildren {
			continue
		}
		if best < 0 || st.SelfOnPathNs > crit.Steps[best].SelfOnPathNs {
			best = i
		}
	}
	return best
}

// traceOkUnderFailHead — modelin kanıtına giren satırın sabit başı.
const traceOkUnderFailHead = "ALT ÇAĞRI BAŞARILI, ÜST İSTEK HATALI:"

// traceOkUnderFailLine — SAF (v0.10.2519): okUnderFail satırı varsa modelin
// kanıtına giren tek satır ("\n\n" ile biter); yoksa "".
// "ALT ÇAĞRI BAŞARILI, ÜST İSTEK HATALI: core-api POST /x HTTP 200 · bff POST /y HTTP 422"
func traceOkUnderFailLine(rows []traceEvFlow) string {
	var child, origin *traceEvFlow
	for i := range rows {
		switch {
		case rows[i].OkUnderFail && child == nil:
			child = &rows[i]
		case rows[i].ErrOrigin && origin == nil:
			origin = &rows[i]
		}
	}
	if child == nil || origin == nil {
		return ""
	}
	who := func(r *traceEvFlow) string {
		s := r.To
		if s == "" {
			s = r.From
		}
		return strings.TrimSpace(strings.Join(strings.Fields(s+" "+r.Op+" "+r.Result), " "))
	}
	return traceOkUnderFailHead + " " + who(child) + " · " + who(origin) + "\n\n"
}
