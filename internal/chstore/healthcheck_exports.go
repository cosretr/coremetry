package chstore

import "strings"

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
