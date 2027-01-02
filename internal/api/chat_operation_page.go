package api

// chat_operation_page.go — operasyon kanıtının sohbet ekleri: kıyas
// penceresinin adı, hata mesajlarının sayısı ve örnek trace etiketi.

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
	"github.com/cilcenk/coremetry/internal/sourcestate"
)

const opErrMessagesMax = 6

// prevName — SAF: kıyas penceresinin kanıttaki adı.
func (p *opPrefetch) prevName() string {
	if p.prevLabel != "" {
		return p.prevLabel
	}
	return "önceki eşit pencere"
}

// withPrevLabel — SAF: değişim cümlesinin kıyas adı.
func withPrevLabel(delta, label string) string {
	if label == "" {
		return delta
	}
	delta = strings.Replace(delta, "önceki eşit pencereye göre", label+" ile kıyas", 1)
	return strings.Replace(delta, "önceki pencerede trafik yok", label+" için trafik yok", 1)
}

// opErrMessagesOrUnreadTR — SAF: sorulan hata listesi okunamadıysa bu yazılır;
// satırın hiç olmaması "mesaj yok" diye anlatılıyordu.
func opErrMessagesOrUnreadTR(p chstore.ErrorProfile, err error, loc *time.Location, rangeS int64) string {
	if err != nil {
		return "Hata mesajları okunamadı (" + string(sourcestate.Classify(err)) + "); hangi hataların olduğu bilinmiyor, bunu söyle.\n"
	}
	return opErrMessagesTR(p, loc, rangeS)
}

// opErrMessagesTR — SAF: "hangi hatalar var" sorusunun cevabı; sınıf sınıf
// mesajlar, çoktan aza.
func opErrMessagesTR(p chstore.ErrorProfile, loc *time.Location, rangeS int64) string {
	if p.TotalErrors == 0 {
		return ""
	}
	counts, order := map[string]uint64{}, []string{}
	for _, r := range p.Rows {
		for _, m := range r.Messages {
			if counts[m.Message] == 0 {
				order = append(order, m.Message)
			}
			counts[m.Message] += m.Count
		}
	}
	if len(order) == 0 {
		return ""
	}
	ms := make([]chstore.ErrorMessageCount, 0, len(order))
	for _, k := range order {
		ms = append(ms, chstore.ErrorMessageCount{Message: k, Count: counts[k]})
	}
	sort.SliceStable(ms, func(i, j int) bool { return ms[i].Count > ms[j].Count })
	scope := ""
	if read := int64(p.To.Sub(p.From) / time.Second); loc != nil && rangeS-read >= 60 {
		scope = fmt.Sprintf(" YALNIZ son %s; üstteki toplamlar son %s;", fmtAgoTR(read), fmtAgoTR(rangeS))
	}
	return fmt.Sprintf("Hata mesajları (%s – %s%s,%s toplam %s hatalı span, çoktan aza): %s\n", stampIn(p.From, "15:04", loc), stampIn(p.To, "15:04", loc), zoneTagTR(loc), scope,
		fmtTRCount(p.TotalErrors), mcptools.ErrorMessagesTR(ms, opErrMessagesMax))
}

// opTracesComplete — SAF: trace okumaları pencerenin bütün trace'lerini
// getirdi mi. found'un ilk yarısı hatalılar, ikinci yarısı hepsi.
func opTracesComplete(found [][]chstore.TraceRow, ok []bool) bool {
	for i := len(found) / 2; i < len(found); i++ {
		if !ok[i] || len(found[i]) >= opTraceLimit {
			return false
		}
	}
	return len(found) > 0
}

// sampledDrillLabels — SAF: etiketler örnek kümesini söyler.
func sampledDrillLabels(in []drillCandidate) []drillCandidate {
	out := append([]drillCandidate(nil), in...)
	for i := range out {
		switch out[i].Label {
		case "en yavaş":
			out[i].Label = "örneklerin en yavaşı"
		case "en yavaş hatalı":
			out[i].Label = "örneklerin en yavaş hatalısı"
		default:
			out[i].Label = "örneklerin ikinci en yavaşı"
		}
	}
	return out
}

// rateTR / durTR — SAF: sohbette (loc dolu) tek sayı biçimi; kanıtın geri
// kalanı Türkçe yazarken bu satır İngilizce ondalık taşıyordu.
func (p *opPrefetch) rateTR(v float64) string {
	if p.loc == nil {
		return fmt.Sprintf("%%%.2f", v*100)
	}
	return ratePctTR(v)
}

func (p *opPrefetch) durTR(ms float64) string {
	if p.loc == nil {
		return fmt.Sprintf("%.0f ms", ms)
	}
	return endpointDurTR(ms)
}

// opHistoryShown — sohbette modele giden dilim sayısı; başlangıç ve ortanca
// onsetText'te zaten hesaplı.
const opHistoryShown = 12

// short — SAF: sohbette son dilimler, kalanı sayısıyla; ötekilerde tablo aynen.
func (h *opHistory) short(loc *time.Location) string {
	if h == nil || loc == nil || len(h.Points) <= opHistoryShown {
		return h.table(loc)
	}
	c := *h
	c.Points = h.Points[len(h.Points)-opHistoryShown:]
	return c.table(loc) + fmt.Sprintf("(daha eski %d dilim yazılmadı)\n", len(h.Points)-opHistoryShown)
}
