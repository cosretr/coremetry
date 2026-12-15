package opamp

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
)

// ConfigFile — AgentConfigMap'teki tek dosya (anahtar → gövde).
type ConfigFile struct {
	ContentType string
	Body        []byte
}

// ConfigMapHash — S4: sha256(anahtar sırasıyla `key \0 content_type \0 body \0`).
// Sıra sözlük sırasıdır (supervisor birleştirme sırası, X7). Boş map → "".
// Dilim 1b bunu ajanın bildirdiği EffectiveConfig için (effective_hash),
// 2a desired config_hash için kullanır.
func ConfigMapHash(m map[string]ConfigFile) string {
	if len(m) == 0 {
		return ""
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	h := sha256.New()
	for _, k := range keys {
		f := m[k]
		h.Write([]byte(k))
		h.Write([]byte{0})
		h.Write([]byte(f.ContentType))
		h.Write([]byte{0})
		h.Write(f.Body)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}
