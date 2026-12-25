package intent

import (
	"crypto/sha256"
	"encoding/hex"
)

// File is one layer of the AgentConfigMap.
type File struct {
	ContentType string
	Body        []byte
}

// Hash — S4 config_hash: sha256 over `key \0 content_type \0 body \0` in key
// order; an empty map hashes to "". Must equal the server's ConfigMapHash
// (golden values in testdata, produced by the server).
func Hash(files map[string]File) string {
	if len(files) == 0 {
		return ""
	}
	h := sha256.New()
	for _, k := range sortedKeys(files) {
		f := files[k]
		h.Write([]byte(k))
		h.Write([]byte{0})
		h.Write([]byte(f.ContentType))
		h.Write([]byte{0})
		h.Write(f.Body)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}
