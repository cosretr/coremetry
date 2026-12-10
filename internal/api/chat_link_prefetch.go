package api

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// v0.10.2623 — yapıştırılan Coremetry bağlantısı (prod dışa aktarımı
// 2026-12-10): kullanıcı /problems?exc=<parmak izi> bağlantısını soruya
// yapıştırdığında döngünün araç listesinde parmak iziyle grup açan araç
// yoktur; model "açamadım" diyordu. Sunucu grubu tek okumayla getirir ve
// isteme ekler (operasyon ön-getirmesinin emsali).

// pastedExcRE — /problems?…exc=<fp>; ana makine adına bakılmaz (yol + parametre).
var pastedExcRE = regexp.MustCompile(`/problems\?(?:[^\s#]*&)?exc=([0-9a-fA-F]{8,64})(?:[&#\s]|$)`)

// pastedExcGroupSeam — test dikişi (nil = depo).
var pastedExcGroupSeam func(ctx context.Context, fp string) (*chstore.ExceptionGroup, error)

const (
	pastedExcTimeout = 2 * time.Second
	pastedExcMsgMax  = 300
	pastedExcSumMax  = 600
	pastedExcTool    = "exception_group"
)

// pastedExceptionFingerprint — SAF: sorudaki Exceptions bağlantısının parmak izi ("" = yok).
func pastedExceptionFingerprint(q string) string {
	m := pastedExcRE.FindStringSubmatch(q)
	if m == nil {
		return ""
	}
	return strings.ToLower(m[1])
}

// pastedExceptionBlockTR — SAF: grubun istem bloğu; g nil = bulunamadı satırı.
func pastedExceptionBlockTR(fp string, g *chstore.ExceptionGroup, loc *time.Location) string {
	var b strings.Builder
	b.WriteString("\nYAPIŞTIRILAN BAĞLANTI (sunucu okudu): kullanıcı bir Exceptions grubunun bağlantısını verdi.\n")
	if g == nil {
		fmt.Fprintf(&b, "- parmak izi `%s` kayıtlı bir Exceptions grubuyla eşleşmedi. Bunu söyle, tahmin yürütme; servis adını ya da hata metnini sor.\n", fp)
		return b.String()
	}
	b.WriteString("Grup aşağıda; cevabı bu kayıttan yaz, bağlantıyı açamadığını söyleme.\n")
	fmt.Fprintf(&b, "- parmak izi: `%s`\n", g.Fingerprint)
	if g.Type != "" {
		fmt.Fprintf(&b, "- tür: %s\n", g.Type)
	}
	if msg := strings.TrimSpace(g.Message); msg != "" {
		fmt.Fprintf(&b, "- mesaj: %s\n", clipRunes(strings.ReplaceAll(msg, "\n", " "), pastedExcMsgMax))
	}
	if g.Service != "" {
		fmt.Fprintf(&b, "- servis: %s\n", g.Service)
	}
	if g.State != "" {
		fmt.Fprintf(&b, "- durum: %s\n", g.State)
	}
	fmt.Fprintf(&b, "- toplam: %d\n", g.Occurrences)
	const layout = "2006-01-02 15:04"
	if g.FirstSeen > 0 {
		fmt.Fprintf(&b, "- ilk görülme: %s\n", time.Unix(0, g.FirstSeen).In(loc).Format(layout))
	}
	if g.LastSeen > 0 {
		fmt.Fprintf(&b, "- son görülme: %s\n", time.Unix(0, g.LastSeen).In(loc).Format(layout))
	}
	if sum := strings.TrimSpace(g.AISummary); sum != "" {
		fmt.Fprintf(&b, "- önceden üretilmiş özet: %s\n", clipRunes(strings.ReplaceAll(sum, "\n", " "), pastedExcSumMax))
	}
	return b.String()
}

// pastedLinkAddendum — sorudaki Exceptions bağlantısını okur; istem eki ve
// "Nasıl cevapladım" adımı. Bağlantı yoksa ya da okuma hata verirse "".
func (s *Server) pastedLinkAddendum(ctx context.Context, emit func(string, any), q string) string {
	fp := pastedExceptionFingerprint(q)
	if fp == "" {
		return ""
	}
	read := pastedExcGroupSeam
	if read == nil {
		if s.store == nil {
			return ""
		}
		read = s.store.GetExceptionGroup
	}
	rctx, cancel := context.WithTimeout(ctx, pastedExcTimeout)
	defer cancel()
	g, err := read(rctx, fp)
	i := emitGuidedStep(emit, pastedExcTool, fmt.Sprintf(`{"fingerprint":%q}`, fp))
	if err != nil {
		emitGuidedStepResult(emit, i, pastedExcTool, "", err)
		return ""
	}
	block := pastedExceptionBlockTR(fp, g, chatLocOr(nil))
	emitGuidedStepResult(emit, i, pastedExcTool, block, nil)
	return block
}
