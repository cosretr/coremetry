package chstore

import (
	"os"
	"strings"
	"testing"
)

// v0.9.45 — operator-reported: /services listesinde rozetlerin çoğu
// görünmüyordu. İki kök neden pinlenir:
//
//  1. runtimeAttrCond, badge'in render şartını oluşturan ÜÇ attribute'un
//     üçünü de içermeli (formatRuntime: language > runtime name > SDK
//     version). Koşuldan biri düşerse o alanla render olan rozetler
//     için "attribute'lu son span" seçimi bozulur ve karışık-resource
//     servislerde rozet piyangosu geri gelir.
//  2. Batch ve tekil sorgular AYNI koşul sabitini kullanmalı — iki yol
//     ayrışırsa /services listesi ile servis detayı farklı rozet
//     gösterir (aynı bug'ın sinsi hali).
func TestRuntimeAttrCondCoversBadgeFields(t *testing.T) {
	for _, key := range []string{
		"telemetry.sdk.language",
		"process.runtime.name",
		"telemetry.sdk.version",
	} {
		if !strings.Contains(runtimeAttrCond, "'"+key+"'") {
			t.Errorf("runtimeAttrCond %q anahtarını kapsamıyor — rozet render şartıyla ayrıştı", key)
		}
	}
	if !strings.Contains(runtimeAttrCond, "has(res_keys,") {
		t.Error("runtimeAttrCond has(res_keys, …) formunda değil")
	}
}

// v0.10.2495 — sürüm taşıyan resource önceliği: toplu sorgu (sürüm var mı,
// zaman) ikilisine göre seçer, tekil sorgu önce sürüm koşuluyla dener.
// İki yol aynı sabiti kullanır.
func TestRuntimeVersionCondPreferred(t *testing.T) {
	for _, key := range []string{"process.runtime.version", "process.runtime.description"} {
		if !strings.Contains(runtimeVersionCond, "'"+key+"'") {
			t.Errorf("runtimeVersionCond %q anahtarını kapsamıyor", key)
		}
	}
	src, err := os.ReadFile("runtime.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	if n := strings.Count(s, "(toUInt8(%[2]s), time), %[1]s)"); n != 2 {
		t.Errorf("toplu sorgu keys ve vals için (sürüm, zaman) önceliğini kullanmalı; %d bulundu", n)
	}
	if !strings.Contains(s, "[]string{runtimeVersionCond, runtimeAttrCond}") {
		t.Error("tekil sorgu önce sürüm koşulunu denemeli")
	}
}
