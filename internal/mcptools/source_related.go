package mcptools

// source_related.go — read_source_code sonucunda pencerenin kullandığı proje
// içi sınıfların kısa tanımları (devops/source_related.go okur). Zarfın kalan
// yerine girer: asıl pencere bunun için daralmaz. Kod alanları tarayıcı ve
// kayıt görünümlerine girmez (sourceCodeRefView yalnız yol + satır okur).

import (
	"context"
	"encoding/json"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/cilcenk/coremetry/internal/devops"
	"github.com/cilcenk/coremetry/internal/promptfmt"
)

type relatedCode struct {
	Path     string `json:"path"`
	FromLine int    `json:"from_line"`
	ToLine   int    `json:"to_line"`
	Code     string `json:"code"`
}

// addRelatedCode — bağlı sınıfları maxRunes'ı (ve varsa derin kod bütçesinin
// kalanını) aşmadan ekler; sığmayanı adıyla söyler.
func addRelatedCode(ctx context.Context, res *sourceCodeResult, sr SourceCodeRead, maxRunes int) {
	if sr.Outcome != devops.SourceOK || res.Code == "" {
		return
	}
	res.RelatedNote = sr.RelatedNote
	left, capped := SourceCodeRuneCap(ctx)
	left -= utf8.RuneCountInString(res.Code)
	var dropped []string
	for _, r := range sr.Related {
		c := relatedCode{Path: r.Path, FromLine: r.FromLine, ToLine: r.ToLine, Code: promptfmt.FenceSafe(r.Content)}
		n := utf8.RuneCountInString(c.Code)
		res.Related = append(res.Related, c)
		if b, err := json.Marshal(res); err != nil || utf8.RuneCount(b) > maxRunes-sourceNoteReserve || (capped && n > left) {
			res.Related = res.Related[:len(res.Related)-1]
			dropped = append(dropped, path.Base(r.Path))
			continue
		}
		left -= n
	}
	if len(dropped) > 0 {
		note := "sonuca sığmadı, gerekirse ayrıca oku: " + strings.Join(dropped, ", ")
		if res.RelatedNote != "" {
			note = res.RelatedNote + " · " + note
		}
		res.RelatedNote = note
	}
	if b, err := json.Marshal(res); err != nil || utf8.RuneCount(b) > maxRunes {
		res.RelatedNote = "" // asıl pencere notun önünde
	}
}

// SourceCodeRelatedLines — SAF: bağlı sınıflardan modele verilen satır
// numaraları (dosya:satır denetiminin kanıtı).
func SourceCodeRelatedLines(content string) []int {
	var v struct {
		Related []relatedCode `json:"related"`
	}
	if json.Unmarshal([]byte(content), &v) != nil {
		return nil
	}
	var out []int
	for _, r := range v.Related {
		for _, ln := range strings.Split(r.Code, "\n") {
			if i := strings.Index(ln, "| "); i > 0 {
				if n, err := strconv.Atoi(ln[:i]); err == nil {
					out = append(out, n)
				}
			}
		}
	}
	return out
}
