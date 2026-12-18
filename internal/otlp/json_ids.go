package otlp

// json_ids.go — OTLP/JSON gövdesinin çözümü (2026-12-18).
//
// OTLP/JSON, protobuf JSON eşlemesinden İKİ yerde ayrılır (OTLP şartnamesi
// "JSON Protobuf Encoding"):
//  1. trace_id / span_id alanları base64 DEĞİL, HEX metindir.
//  2. Alıcı bilmediği alan adını yok sayar.
//
// Önceki hâl düz protojson.Unmarshal'dı: 32 karakterlik hex trace kimliği
// base64 sayılıp 24 bayta çözülüyor ve 48 karakter olarak saklanıyordu (span
// kimliği 16 → 24). Sonuç: JSON yollayan her göndericinin (tarayıcı SDK'sı)
// span'leri kendi içinde tutarlı ama arka uç span'leriyle AYRI trace'te;
// traceparent ile gelen parent_id hiçbir span'e denk gelmiyordu.
//
// Geriye uyum: kimliği base64 yollayan gönderici bozulmaz. İki yazım uzunlukla
// ayrışır — 16 baytlık trace kimliği hex'te 32, base64'te 24 karakter; 8
// baytlık span kimliği hex'te 16, base64'te 12. Yalnız tam o uzunlukta ve
// bütünüyle hex olan değer çevrilir.

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// otlpJSONIDKeys — hex taşıyan alan adları → bayt uzunluğu. protojson iki
// yazımı da kabul ettiği için (lowerCamelCase + proto adı) ikisi de sayılır.
var otlpJSONIDKeys = map[string]int{
	"traceId": 16, "trace_id": 16,
	"spanId": 8, "span_id": 8,
	"parentSpanId": 8, "parent_span_id": 8,
}

// unmarshalOTLPJSON — OTLP/JSON gövdesini msg'ye çözer (hex kimlik + bilinmeyen
// alanı yok say). Gövde JSON değilse protojson'ın kendi hatası döner.
func unmarshalOTLPJSON(body []byte, msg proto.Message) error {
	return protojson.UnmarshalOptions{DiscardUnknown: true}.Unmarshal(otlpJSONHexIDs(body), msg)
}

// otlpJSONHexIDs — SAF: gövdedeki hex kimlikleri protojson'ın beklediği
// base64'e çevirir. Çözülemeyen ya da kimlik taşımayan gövde AYNEN döner.
// Sayılar json.Number olarak taşınır (2^53'ü aşan *UnixNano yuvarlanmaz).
func otlpJSONHexIDs(body []byte) []byte {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var root any
	if err := dec.Decode(&root); err != nil {
		return body
	}
	if !otlpJSONRewriteIDs(root) {
		return body
	}
	out, err := json.Marshal(root)
	if err != nil {
		return body
	}
	return out
}

// otlpJSONRewriteIDs — ağacı yerinde gezer; en az bir kimlik çevrildiyse true.
func otlpJSONRewriteIDs(v any) bool {
	changed := false
	switch t := v.(type) {
	case map[string]any:
		for k, child := range t {
			if n, ok := otlpJSONIDKeys[k]; ok {
				if s, isStr := child.(string); isStr && len(s) == 2*n {
					if raw, err := hex.DecodeString(s); err == nil {
						t[k] = base64.StdEncoding.EncodeToString(raw)
						changed = true
					}
				}
				continue
			}
			if otlpJSONRewriteIDs(child) {
				changed = true
			}
		}
	case []any:
		for _, child := range t {
			if otlpJSONRewriteIDs(child) {
				changed = true
			}
		}
	}
	return changed
}
