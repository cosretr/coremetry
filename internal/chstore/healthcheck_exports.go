package chstore

import (
	"context"
	"strings"
)

// healthcheck_exports.go — ClickHouse sağlık kontrolünün (internal/api/
// clickhouse_healthcheck*.go) kullandığı eşik ve varsayılanların dışa açık
// halleri. Değerler burada TANIMLANMAZ: kaynakları tektir.
const (
	ReplicaQueueWarn        = replicaQueueWarn
	DistributedBacklogFloor = distributedBacklogFloor
	DistributedBacklogAlarm = distributedBacklogAlarm
	DiskForecastHorizonDays = diskHistoryMaxDays
)

// DefaultShardPolicy — ortam değişkeni verilmemişken tablo başına shard ifadesi.
func DefaultShardPolicy() map[string]string {
	out := make(map[string]string, len(defaultShardPolicy))
	for k, v := range defaultShardPolicy {
		out[k] = v
	}
	return out
}

// ParseDistributedShardKey — SAF: engine_full'deki Distributed(küme, db, tablo,
// ANAHTAR[, policy]) dördüncü argümanı; yoksa boş.
func ParseDistributedShardKey(engineFull string) string {
	i := strings.Index(engineFull, "Distributed(")
	if i < 0 {
		return ""
	}
	rest := engineFull[i+len("Distributed("):]
	depth, arg, start := 0, 0, 0
	var quote byte
	for j := 0; j < len(rest); j++ {
		c := rest[j]
		if quote != 0 {
			if c == '\\' {
				j++
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '`', '"':
			quote = c
		case '(':
			depth++
		case ',', ')':
			if depth > 0 {
				if c == ')' {
					depth--
				}
				continue
			}
			if arg == 3 {
				return strings.TrimSpace(rest[start:j])
			}
			if c == ')' {
				return ""
			}
			arg, start = arg+1, j+1
		}
	}
	return ""
}

// SpansRetentionInForce — span'lerin yürürlükteki saklama süresi, gün: kayıtlı
// ayar, yoksa kurulum varsayılanı; EnforceRetention ile aynı çözüm (saat birimi
// güne yukarı yuvarlanır). Okunamayan ya da bozuk ayar hatadır, varsayılan değil.
func (s *Store) SpansRetentionInForce(ctx context.Context) (int, error) {
	sp, err := s.GetRetention(ctx)
	if err != nil {
		return 0, err
	}
	return retentionDaysFor(sp.Spans, s.ret.SpansDays)
}

// SpansStorageTable — span parçalarının durduğu tablo (küme kipinde spans_local).
func (s *Store) SpansStorageTable(ctx context.Context) (string, error) {
	return s.resolvedStorageName(ctx, "spans")
}

// InnerTableOwnersByHost — host → `.inner_id.*` tablo → view adı. View uuid'si
// düğümler arasında farklı olabilir, o yüzden harita düğüm başınadır.
func (s *Store) InnerTableOwnersByHost(ctx context.Context) (map[string]map[string]string, error) {
	rows, _, _, err := s.mvInventory(ctx)
	if err != nil {
		return nil, err
	}
	return innerOwnersOfAnswered(rows), nil
}

// innerOwnersOfAnswered — SAF: mvOwnersByHost + cevap veren ama hiç view'ı
// olmayan düğüm (boş harita). Haritada olmayan düğüm okunamamış demektir.
func innerOwnersOfAnswered(rows []mvTableRow) map[string]map[string]string {
	out := mvOwnersByHost(rows)
	for _, r := range rows {
		if out[r.Host] == nil {
			out[r.Host] = map[string]string{}
		}
	}
	return out
}
