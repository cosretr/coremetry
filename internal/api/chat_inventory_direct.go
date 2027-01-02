package api

// chat_inventory_direct.go — açık envanter sorusu kaynak sormadan envanterden
// cevaplanır (operatör 2027-01-02: "açıkça envanterle ilgiliyse doğrudan bak,
// belirsizse sor"; v0.10.1942 kuralını yalnız bu durumda daraltır). Açık soru:
// sunucu, IP ya da yüklü tablonun kendine özgü bir sütun adı geçiyor ve
// telemetri sözü yok. Öteki kaynaklar cevabın altında çip olarak kalır.
// Yalnız v2; v1 ve belirsiz soru aynen.

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
)

const routeInventoryDirect = "doc_inventory_direct"

var (
	inventoryIPRe = regexp.MustCompile(`\b\d{1,3}(\.\d{1,3}){3}\b`)
	// inventorySharedCols — telemetride ve katalogda da karşılığı olan sütunlar
	// tek başına envanter sorusu saydırmaz.
	inventorySharedCols = []string{"ekip", "takim", "team", "sahip", "sorumlu", "owner", "servis", "service", "uygulama", "application", "app",
		"veritabani", "database", "db", "ortam", "env", "environment", "namespace", "cluster", "node", "pod", "ad", "adi", "name", "kodu", "kod",
		"durum", "status", "aciklama", "not", "tarih", "url", "host", "endpoint", "surum", "version", "grup", "sistemi", "sistem", "bilgi"}
	inventoryResourceWords = []string{"cpu", "bellek", "memory", "ram", "disk"}
	// inventoryStateWords — sunucunun şu anki hâli ya da başına gelen olay:
	// canlı ölçüm sorusu. Pod ve node Kubernetes'in, tablonun değil.
	inventoryStateWords = []string{"nasil", "durum", "sorun", "dolu", "dolm", "doldu", "kullanim", "yuzde", "ayakta", "kapali", "erisil",
		"restart", "reboot", "yeniden", "basladi", "baslat", "kapan", "kapat", "coktu", "coken", "cokm", "dustu", "down", "uptime", "calismiyor", "baglan", "trafik",
		"pod", "node", "container", "konteyner", "kubernetes", "k8s"}
	// inventoryStatePhrases — aynı anlamda iki sözcük.
	inventoryStatePhrases = []string{"cevap ver", "yanit ver", "calisiyor mu"}
)

// inventoryDirectAsk — SAF: soru açıkça envanter sorusu mu. cols yalnız sunucu
// sözü ve IP yokken, soru bir ad da taşıyorsa okunur.
func inventoryDirectAsk(q string, now time.Time, cols func() []string) bool {
	norm := normalizeGuidedMsg(q)
	toks := guidedTokens(norm)
	if len(toks) < 2 || len(toks) > 24 || namedSourceKind(q) != "" || explicitTelemetryAsk(q) || pastedErrorAsk(q) || smallTalkAsk(q) ||
		hasHowToShape(toks) || telemetryDefinitionShape(norm) || strings.ContainsAny(q, "%\n") {
		return false
	}
	words := docWords(q)
	if docAnyStem(words, inventoryStateWords) {
		return false
	}
	for _, p := range inventoryStatePhrases {
		if strings.Contains(strings.Join(words, " "), p) {
			return false
		}
	}
	bounds, _ := docBounds(q, now)
	if docAnyStem(words, inventoryResourceWords) && len(bounds) == 0 {
		return false
	}
	var own []string // sorudaki sütun sözcükleri
	if !docAnyStem(words, []string{"sunucu", "vserver", "server"}) && !inventoryIPRe.MatchString(q) {
		if !namesIdentifier(q) && !hasStrongRowNeedle(q) {
			return false
		}
		if own = inventoryColumnWords(words, cols()); len(own) == 0 {
			return false
		}
	}
	// Ortak sütun adları ("veritabanı", "servis") ve sınırı verilmiş kaynak
	// sütunu ("CPU'su 8'den fazla") burada telemetri sözü değildir.
	rest := toks[:0:0]
	for _, t := range toks {
		w := docWords(t)
		if len(w) > 0 && (docAnyStem(w[:1], inventorySharedCols) || docAnyStem(w[:1], inventoryResourceWords) || containsStr(own, w[0])) {
			continue
		}
		rest = append(rest, t)
	}
	return !hasTelemetryVocab(strings.Join(rest, " "), rest)
}

// docAnyStem — SAF: sözcüklerden biri bu köklerden biriyle başlıyor mu (2
// harfli kökler tam eşleşir).
func docAnyStem(words, stems []string) bool {
	for _, w := range words {
		for _, s := range stems {
			if w == s || len(s) > 2 && strings.HasPrefix(w, s) {
				return true
			}
		}
	}
	return false
}

// inventoryColumnWords — SAF: soruda geçen, tabloya özgü sütun sözcükleri.
func inventoryColumnWords(words, cols []string) []string {
	var out []string
	for _, c := range cols {
		for _, h := range docWords(c) {
			if len(h) < 4 || docAnyStem([]string{h}, inventorySharedCols) || docAnyStem([]string{h}, inventoryResourceWords) {
				continue
			}
			for _, w := range words {
				if docWordIs(w, h) && !containsStr(out, w) {
					out = append(out, w)
				}
			}
		}
	}
	return out
}

func docTableCols(tables []*docTable) []string {
	var out []string
	for _, t := range tables {
		for _, c := range t.Cols {
			if !containsStr(out, c) {
				out = append(out, c)
			}
		}
	}
	return out
}

// serviceOwnerSeam — test dikişi (nil → katalog).
var serviceOwnerSeam func(ctx context.Context, service string) (*chstore.ServiceMetadata, error)

func (s *Server) serviceOwnerRead(ctx context.Context, service string) (*chstore.ServiceMetadata, error) {
	if serviceOwnerSeam != nil {
		return serviceOwnerSeam(ctx, service)
	}
	if s.store == nil {
		return nil, fmt.Errorf("katalog yok")
	}
	rctx, cancel := context.WithTimeout(ctx, discoverProbeTimeout)
	defer cancel()
	return s.store.GetServiceMetadataStrict(rctx, service)
}

// inventoryNoRowTR — SAF: servis envanterde yok; ekip servis kataloğundan.
func inventoryNoRowTR(service string, asked []string, md *chstore.ServiceMetadata, err error) string {
	out := "Yüklü envanterde " + service + " için satır yok"
	if len(asked) > 0 {
		out += "; bu yüzden " + strings.Join(asked, ", ") + " bilgisini veremiyorum"
	}
	out += ". "
	switch {
	case err != nil:
		return out + "Servis kataloğu da şu an okunamadı."
	case md == nil || (md.OwnerTeam == "" && md.SRETeam == ""):
		return out + "Servis kataloğunda da ekip yazılı değil."
	case md.SRETeam == "":
		return out + "Servis kataloğuna göre sahibi " + md.OwnerTeam + "."
	case md.OwnerTeam == "":
		return out + "Servis kataloğuna göre SRE ekibi " + md.SRETeam + "."
	}
	return out + "Servis kataloğuna göre sahibi " + md.OwnerTeam + ", SRE ekibi " + md.SRETeam + "."
}

// inventoryNoRowsText — satır bulunamayan envanter sorusunun metni; soruda
// katalogdaki bir servis varsa ekibi oradan söylenir ("" = servis yok).
func (s *Server) inventoryNoRowsText(ctx context.Context, q string) string {
	if !cosreV2Marked(ctx) {
		return ""
	}
	svc := extractServiceFullName(normalizeGuidedMsg(q), s.guidedServiceNames(ctx))
	if svc == "" {
		return ""
	}
	var asked []string
	words := docWords(q)
	for _, c := range docTableCols(buildDocTables(s.docTableChunks(ctx, q))) {
		if len(inventoryColumnWords(words, []string{c})) > 0 {
			asked = append(asked, c)
		}
	}
	md, err := s.serviceOwnerRead(ctx, svc)
	return inventoryNoRowTR(svc, asked, md, err)
}

// chatInventoryDirectTier — kaynak sorusundan ÖNCE. handled=false → akış aynen.
func (s *Server) chatInventoryDirectTier(ctx context.Context, emit func(string, any), msgs []copilot.ChatMessage, tc wikiTierContext) (handled, ok bool) {
	if !cosreV2Marked(ctx) || !wikiTierAllowed(tc) || !sourceTurnFrom(ctx).open() || forcedChatSource(ctx) != "" || docsConfirmed(ctx) || !wikiDocsActive(ctx) {
		return false, false
	}
	q := strings.TrimSpace(lastUserText(msgs))
	if !inventoryDirectAsk(q, chatClockNow(ctx, chatStateNow), func() []string { return docTableCols(buildDocTables(s.docTableChunks(ctx, q))) }) {
		return false, false
	}
	rows, vals, text := s.docRowsLookup(ctx, q, true)
	plain := ""
	if len(rows) == 0 && text.Text == "" {
		// Satır yok: yalnız tabloya özgü bir sütun sorulduysa burada kapanır;
		// "sunucu" sözü tek başına telemetri yüzeylerini kapatmaz.
		if len(inventoryColumnWords(docWords(q), docTableCols(buildDocTables(s.docTableChunks(ctx, q))))) > 0 {
			plain = s.inventoryNoRowsText(ctx, q)
		}
		if plain == "" {
			return false, false
		}
	}
	chatExchangeFrom(ctx).noteRoute(routeInventoryDirect)
	emitGuidedContextStep(emit, "envanter sorusu · sunucu, IP ya da tablo sütunu geçiyor, telemetri sözü yok — kaynak sorulmadı")
	alts := sourceAltChips(sourceAskOptions(s.sourceAvail(ctx, q, true)), srcExcel, nil)
	switch {
	case plain != "":
		plainSourceAnswer(emitWithAltSources(emit, alts), plain)
	case len(rows) == 0:
		s.docTextEmit(ctx, emitWithAltSources(emit, alts), text)
	default:
		s.docRowsEmit(withRecordsQuestion(ctx, q), emit, rows, vals, alts)
	}
	return true, true
}

// docNoRowsText — envanter seçilmişken satır çıkmadı.
func (s *Server) docNoRowsText(ctx context.Context, q string) string {
	if t := s.inventoryNoRowsText(ctx, q); t != "" {
		return t
	}
	return docOrEntityNoRowsTR(q)
}
