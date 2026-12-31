package api

// explain_profile.go — profil sayfasının "CoSRE'ye sor"u. Yalnız sohbet turu
// (HTTP ucu yok). Sayılar burada hesaplanır; model yalnız yorumlar.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/profileconv"
)

const (
	explainAskProfile = "profile"

	profileTopSelf    = 12  // kendi payına göre metot
	profileTopApp     = 8   // toplam payına göre uygulama metodu
	profilePathFrames = 14  // en ağır yolun gösterilen çerçevesi
	profileNameMax    = 160 // metot adı tavanı (rune)
	profileFewSamples = 100 // altında paylar kabadır
)

func (s *Server) buildProfileExplain(ctx context.Context, id string) (explainBuilt, error) {
	data, meta, err := s.explainReads().GetProfileBytes(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return explainBuilt{}, explainNotFound("profile not found")
	}
	if err != nil {
		return explainBuilt{}, err
	}
	flame, unit, err := profileconv.BuildFlameValued(data, true)
	if err != nil {
		return explainBuilt{}, err
	}
	b := newExplainBuilt(copilot.SystemPromptProfile(), renderProfileExplainTR(meta, flame, unit))
	b.Label, b.Service = meta.ServiceName, meta.ServiceName
	b.Links = []guidedAnswerLink{{Label: "Profili aç", Href: "/profile?id=" + url.QueryEscape(id)}}
	if flame.Value <= 0 {
		b.Unexplained = "Bu profilde örnek yok; yorumlanacak ölçüm bulunmuyor."
	}
	return b, nil
}

var profileOriginTR = map[profileconv.FrameOriginKind]string{
	profileconv.OriginApp: "uygulama", profileconv.OriginLibrary: "kitaplık", profileconv.OriginRuntime: "çalışma zamanı",
}

// renderProfileExplainTR — SAF: alev ağacı → sınırlı kanıt metni.
func renderProfileExplainTR(meta *chstore.ProfileRow, flame *chstore.FlameNode, unit string) string {
	var sb strings.Builder
	total := flame.Value
	pct := func(v int64) string { return profilePct(v, total) }

	fmt.Fprintf(&sb, "PROFİL: servis=%s · tür=%s · pod/sunucu=%s · başlangıç=%s UTC · süre=%s · örnek=%d\n",
		meta.ServiceName, meta.ProfileType, orDash(meta.HostName),
		time.Unix(0, meta.StartTime).UTC().Format("2006-01-02 15:04:05"),
		(time.Duration(meta.DurationMs) * time.Millisecond).String(), meta.SampleCount)
	fmt.Fprintf(&sb, "ÖLÇÜ: %s\n", profileMeasureTR(total, unit))
	if meta.SampleCount > 0 && meta.SampleCount < profileFewSamples {
		fmt.Fprintf(&sb, "NOT: yalnız %d örnek var; paylar kaba.\n", meta.SampleCount)
	}
	if unit != "bytes" {
		k := profileconv.FlameCategoryBreakdown(flame)
		fmt.Fprintf(&sb, "ZAMANIN TÜRÜ: işlem %s · kilit/bekleme %s · G/Ç %s · uyku %s · çöp toplama %s\n",
			pct(k.CPU), pct(k.Lock), pct(k.IO), pct(k.Sleep), pct(k.GC))
	}

	origin, callers := profileSelfByOwner(flame)
	fmt.Fprintf(&sb, "KİMİN KODU (kendi payı): uygulama %s · kitaplık %s · çalışma zamanı %s\n",
		pct(origin[profileconv.OriginApp]), pct(origin[profileconv.OriginLibrary]), pct(origin[profileconv.OriginRuntime]))

	hs := profileconv.FlameToHotspots(flame)
	sort.Slice(hs, func(i, j int) bool {
		if hs[i].Self != hs[j].Self {
			return hs[i].Self > hs[j].Self
		}
		return hs[i].Name < hs[j].Name
	})
	sb.WriteString("EN AĞIR METOTLAR (kendi payı; çağırdıkları hariç):\n")
	for i, h := range hs {
		if i == profileTopSelf || h.Self <= 0 {
			break
		}
		fmt.Fprintf(&sb, "%d. %s — kendi %s, toplam %s [%s]%s\n", i+1, profileName(h.Name), pct(h.Self), pct(h.Total),
			profileOriginTR[profileconv.FrameOrigin(h.Name)], profileCallerTR(h.Name, callers[h.Name], pct))
	}

	sort.Slice(hs, func(i, j int) bool {
		if hs[i].Total != hs[j].Total {
			return hs[i].Total > hs[j].Total
		}
		return hs[i].Name < hs[j].Name
	})
	sb.WriteString("UYGULAMA METOTLARI (toplam payı; çağırdıkları dahil):\n")
	n := 0
	for _, h := range hs {
		if n == profileTopApp {
			break
		}
		if profileconv.FrameOrigin(h.Name) != profileconv.OriginApp {
			continue
		}
		n++
		loc := ""
		if h.File != "" && h.Line > 0 {
			loc = fmt.Sprintf(" (%s:%d)", h.File, h.Line)
		}
		fmt.Fprintf(&sb, "- %s%s — toplam %s, kendi %s\n", profileName(h.Name), loc, pct(h.Total), pct(h.Self))
	}
	if n == 0 {
		sb.WriteString("- yok: profilde uygulama koduna ait çerçeve görülmedi\n")
	}

	sb.WriteString("EN AĞIR ÇAĞRI YOLU (dıştan içe):\n")
	path := profileHeaviestPath(flame)
	if cut := len(path) - profilePathFrames; cut > 0 {
		fmt.Fprintf(&sb, "… (dıştaki %d çerçeve atlandı)\n", cut)
		path = path[cut:]
	}
	for _, f := range path {
		fmt.Fprintf(&sb, "→ %s %s\n", profileName(f.Name), pct(f.Value))
	}
	return sb.String()
}

// profileSelfByOwner — kendi payının kaynağa dağılımı ve her metodun payının
// hangi en yakın uygulama metodundan geldiği.
func profileSelfByOwner(root *chstore.FlameNode) (map[profileconv.FrameOriginKind]int64, map[string]map[string]int64) {
	origin := map[profileconv.FrameOriginKind]int64{}
	callers := map[string]map[string]int64{}
	var walk func(n *chstore.FlameNode, app string)
	walk = func(n *chstore.FlameNode, app string) {
		o := profileconv.FrameOrigin(n.Name)
		if n.Self > 0 {
			origin[o] += n.Self
			if app != "" {
				if callers[n.Name] == nil {
					callers[n.Name] = map[string]int64{}
				}
				callers[n.Name][app] += n.Self
			}
		}
		if o == profileconv.OriginApp {
			app = n.Name
		}
		for _, c := range n.Children {
			walk(c, app)
		}
	}
	walk(root, "")
	return origin, callers
}

// profileCallerTR — metodu en çok çağıran uygulama metodu ("" = yok).
func profileCallerTR(self string, by map[string]int64, pct func(int64) string) string {
	best, v := "", int64(0)
	for name, x := range by {
		if name != self && (x > v || (x == v && name < best)) {
			best, v = name, x
		}
	}
	if best == "" {
		return ""
	}
	return fmt.Sprintf(" ← %s (%s)", profileName(best), pct(v))
}

func profileHeaviestPath(root *chstore.FlameNode) []*chstore.FlameNode {
	var out []*chstore.FlameNode
	for n := root; len(n.Children) > 0; {
		next := n.Children[0]
		for _, c := range n.Children[1:] {
			if c.Value > next.Value {
				next = c
			}
		}
		out = append(out, next)
		n = next
	}
	return out
}

func profilePct(v, total int64) string {
	if total <= 0 {
		return "—"
	}
	return "%" + strings.Replace(fmt.Sprintf("%.1f", float64(v)*100/float64(total)), ".", ",", 1)
}

func profileMeasureTR(total int64, unit string) string {
	switch unit {
	case "nanoseconds":
		return "süre, toplam " + time.Duration(total).Round(time.Millisecond).String()
	case "bytes":
		return fmt.Sprintf("bellek, toplam %.1f MiB", float64(total)/(1<<20))
	}
	return fmt.Sprintf("örnek sayısı, toplam %d", total)
}

func profileName(s string) string { return clipRunes(s, profileNameMax) }
