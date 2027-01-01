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
	return bytes.TrimRight(b.Bytes(), "\n"), nil
}
