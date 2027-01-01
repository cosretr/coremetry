package problemexport

import (
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"strings"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func bytesReader(b []byte) io.Reader { return bytes.NewReader(bytes.Clone(b)) }

// Gizli bilgi biçimleri. Hata metni ve adres gibi serbest metinler bunları
// taşıyabilir; yapılı alanlar zaten seçilerek yazılır.
var secrets = []struct {
	re *regexp.Regexp
	to string
}{
	{regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?(?:-----END [A-Z ]*PRIVATE KEY-----|$)`), "[gizli]"},
	{regexp.MustCompile(`://[^/\s:@]*:[^/\s@]+@`), "://[gizli]@"},
	{regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{5,}\.[A-Za-z0-9_-]*(?:\.[A-Za-z0-9_-]*)?`), "[gizli]"},
	{regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{8,}`), "$1 [gizli]"},
	{regexp.MustCompile(`(?i)([A-Za-z0-9_.-]*(?:password|passwd|parola|sifre|şifre|pwd|secret|token|api[_-]?key|access[_-]?key|private[_-]?key|credential)[A-Za-z0-9_.-]*["']?\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s,;&"']+)`), "$1[gizli]"},
	{regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)+`), "[mail]"},
}

var secretKey = regexp.MustCompile(`(?i)password|passwd|parola|sifre|şifre|pwd|secret|token|api[_-]?key|access[_-]?key|private[_-]?key|credential|authorization|cookie`)

// Scrub — SAF: metindeki parola, belirteç, anahtar ve mail adresini çıkarır.
func Scrub(s string) string {
	for _, x := range secrets {
		s = x.re.ReplaceAllString(s, x.to)
	}
	return s
}

// clean — v'nin JSON'u; içindeki her metin Scrub'dan geçer.
func clean(v any) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var x any
	if err := d.Decode(&x); err != nil {
		return nil, err
	}
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(walk(x)); err != nil {
		return nil, err
	}
	return bytes.TrimSpace(b.Bytes()), nil
}

func walk(v any) any {
	switch x := v.(type) {
	case string:
		if strings.HasPrefix(x, "{") || strings.HasPrefix(x, "[") { // kanıt alanı: metin içinde JSON
			if b, err := clean(json.RawMessage(x)); err == nil {
				return string(b)
			}
		}
		return Scrub(x)
	case []any:
		for i := range x {
			x[i] = walk(x[i])
		}
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, y := range x {
			if t, ok := y.(string); ok && t != "" && secretKey.MatchString(k) {
				y = "[gizli]"
			}
			out[Scrub(k)] = walk(y)
		}
		return out
	}
	return v
}

// cleanRow — SAF: kişi, yapay zekâ metni ve dış bağlantılar dışındaki alanlar.
func cleanRow(p chstore.Problem, priority string) Problem {
	return Problem{SendPriority: priority, Problem: chstore.Problem{
		ID: p.ID, RuleID: p.RuleID, RuleName: p.RuleName, Severity: p.Severity, Service: p.Service, Kind: p.Kind,
		Metric: p.Metric, Value: p.Value, Threshold: p.Threshold, Comparator: p.Comparator, Status: p.Status,
		Pod: p.Pod, Description: p.Description, Facts: p.Facts, StartedAt: p.StartedAt, ResolvedAt: p.ResolvedAt,
	}}
}
