// Package opamp — Coremetry OpAMP sunucusunun saf çekirdeği (dilim 1a).
//
// Tasarım ve sözleşme: docs/agent/opamp-server-design.md (Ortak sözleşme
// S1–S6, K4, K5). Bu paket ağ, ClickHouse ya da opamp-go bağımlılığı
// taşımaz; dinleyici, rol ve opamp-go Attach dilim 1b'nin işidir. Burada
// yalnız tablo testli saf fonksiyonlar ve şema kapısı durur:
//
//   - uid.go          instance UID ayrıştırma (S1)
//   - description.go  AgentDescription → opamp_agents satırı (S2)
//   - health.go       tek UI durumu türetme (S5)
//   - token.go        `cma_` kapsamlı kayıt token'ı doğrulayıcısı (K4)
//   - schema_gate.go  ertelenmiş DDL'de 503 + Retry-After (K5)
package opamp

import (
	"encoding/hex"
	"errors"
	"strings"
)

// InstanceUID — OpAMP instance_uid (16 bayt). Sunucu UID üretmez ve
// değiştirmez (S1); yalnız doğrular ve kanonik metne çevirir.
type InstanceUID [16]byte

var (
	ErrUIDLength = errors.New("opamp: instance_uid 16 bayt olmalı")
	ErrUIDZero   = errors.New("opamp: instance_uid sıfır olamaz")
	ErrUIDText   = errors.New("opamp: instance_uid kanonik 36 karakterlik UUID metni olmalı")
)

// ParseInstanceUID — protobuf'tan gelen ham bayt. Uzunluk 16 değilse ya da
// hepsi sıfırsa reddedilir. UUIDv7 SHOULD'dur (spec X1): başka sürüm kabul
// edilir, V7() ile ayırt edilir.
func ParseInstanceUID(b []byte) (InstanceUID, error) {
	var u InstanceUID
	if len(b) != len(u) {
		return u, ErrUIDLength
	}
	copy(u[:], b)
	if u == (InstanceUID{}) {
		return InstanceUID{}, ErrUIDZero
	}
	return u, nil
}

// ParseInstanceUIDText — `service.instance.id` gibi metin biçimi. Yalnız
// kanonik 8-4-4-4-12 biçim kabul edilir; büyük harf küçültülür, baş/son
// boşluk kırpılır.
func ParseInstanceUIDText(s string) (InstanceUID, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return InstanceUID{}, ErrUIDText
	}
	b, err := hex.DecodeString(s[0:8] + s[9:13] + s[14:18] + s[19:23] + s[24:36])
	if err != nil {
		return InstanceUID{}, ErrUIDText
	}
	return ParseInstanceUID(b)
}

// String — kanonik küçük harfli 36 karakterlik metin (opamp_agents anahtarı).
func (u InstanceUID) String() string {
	h := hex.EncodeToString(u[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

// V7 — UUID sürüm alanı 7 mi.
func (u InstanceUID) V7() bool { return u[6]>>4 == 7 }
