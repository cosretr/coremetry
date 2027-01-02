package mcp

import (
	"bytes"
	"encoding/json"
)

// MarshalResult — araç sonucunun modele giden JSON'u. HTML kaçışı kapalı:
// `\u0026` / `\u003e` bağlantıyı ve metni modele bozuk gösteriyordu
// (sonuç HTML'e gömülmez, JSON metni olarak taşınır).
func MarshalResult(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return unescapeHTMLSeq(bytes.TrimRight(b.Bytes(), "\n")), nil
}

// unescapeHTMLSeq — SAF: içeriden hazır JSON (önbellek gövdesi, kendi
// MarshalJSON'u olan tip) kaçışlı gelebilir; `\u0026`, `\u003c`, `\u003e`
// karaktere döner. Kaçışlı ters bölü (`\\u0026`) metindir, dokunulmaz.
func unescapeHTMLSeq(b []byte) []byte {
	if !bytes.Contains(b, []byte(`\u00`)) {
		return b
	}
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); i++ {
		if b[i] != '\\' || i+1 >= len(b) {
			out = append(out, b[i])
			continue
		}
		if i+6 <= len(b) {
			switch string(b[i : i+6]) {
			case `\u0026`:
				out, i = append(out, '&'), i+5
				continue
			case `\u003c`, `\u003C`:
				out, i = append(out, '<'), i+5
				continue
			case `\u003e`, `\u003E`:
				out, i = append(out, '>'), i+5
				continue
			}
		}
		out, i = append(out, b[i], b[i+1]), i+1
	}
	return out
}
