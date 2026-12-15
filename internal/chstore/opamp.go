package chstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
)

// opamp.go — OpAMP sunucusu dilim 1a (docs/agent/opamp-server-design.md K5).
//
// DDL'ler store.go `tables` diliminde SATIR İÇİ durur (partition_dedup ve
// dilim yerleşimi taramaları yalnız satır içi dize sabitlerini görür):
//
//	opamp_agents        RMT(version), ORDER BY instance_uid, partition yok
//	opamp_agent_events  MergeTree, PARTITION BY toYYYYMM(time),
//	                    ORDER BY (instance_uid, time), TTL OpampEventRetentionDays
//	opamp_config_blobs  RMT(version), ORDER BY hash (içerik adresli gövde)
//	opamp_agent_tokens  RMT(version), ORDER BY id (api_tokens şekli + kapsam)
//
// Okuma/yazma her zaman OpampTablesReady probe'una bağlıdır: küme kipinde
// DDL ertelenmişse (ddl_defer.go) tablolar birkaç dakika yok olabilir ve
// sunucu o sürede 503 döner (internal/opamp/schema_gate.go).

// OpampEventRetentionDays — opamp_agent_events saklama süresi. Operatör
// kararı 7 (2026-12-15): ≤ 20k ajan tasarım hedefi, olay geçmişi 90 gün.
// Değişirse yalnız bu sabit değişir; mevcut kurulumda tablo TTL'i ayrıca
// `ALTER TABLE … MODIFY TTL` ister (CREATE IF NOT EXISTS var olanı değiştirmez).
const OpampEventRetentionDays = 90

// OpampTables — dilim 1a'nın kurduğu tablolar (probe ve testler için tek liste).
var OpampTables = []string{"opamp_agents", "opamp_agent_events", "opamp_config_blobs", "opamp_agent_tokens"}

// HashAgentToken — `cma_` düz token → saklanan hash (sha256 hex). Token'ı
// oluşturan taraf (1d API) bunu, doğrulayan internal/opamp kendi kopyasını
// kullanır; bit-uyum opamp.TestAgentTokenHashParity ile pinli.
func HashAgentToken(plain string) string {
	h := sha256.Sum256([]byte(plain))
	return hex.EncodeToString(h[:])
}

// OpampTablesReady — dört OpAMP tablosu da var mı (`EXISTS TABLE`).
func (s *Store) OpampTablesReady(ctx context.Context) (bool, error) {
	for _, t := range OpampTables {
		ok, err := s.tableExists(ctx, t)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}
