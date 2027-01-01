package api

// messaging_env.go — 2026-12-19 (Messaging tur 4, M12): /api/messaging?env=
// dalı. /databases'in env yolunun ikizi (api_databases.go getDatabases):
// messaging_summary_5m'de deploy_env boyutu yok, liste ham spans'ten okunur
// (chstore.GetMessagingEnv: ağırlıklı, yarı açık, LIMIT, max_execution_time),
// zarf Source="raw" ilan eder. Kıyas (prior) aynı ham yoldan, birebir aynı
// süre geri (dbListPriorWindow env dalı), aynı iki kapı (ufuk + canlılık).
// Anahtar env'i taşır; env yokken bu dosyaya hiç girilmez.

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"
)

// messagingCacheKey — SAF: /api/messaging önbellek anahtarı. env boşken
// bugünkü iki anahtarın BİREBİR aynısı (api.go'daki ısıtma döngüsü
// "messaging:v2:"+bucket yazar); env doluyken anahtar env'i ve kıyası taşır.
func messagingCacheKey(bucket, env string, compare bool) string {
	switch {
	case env != "":
		return fmt.Sprintf("messaging:v2:env=%s:cmp=%v:%s", env, compare, bucket)
	case compare:
		return "messaging:v2:cmp:" + bucket
	default:
		return "messaging:v2:" + bucket
	}
}

func (s *Server) getMessagingEnv(w http.ResponseWriter, r *http.Request, from, to time.Time, env string, compare bool) {
	s.serveCached(w, r, messagingCacheKey(cacheBucket(from, to), env, compare), 30*time.Second, func(ctx context.Context) (any, error) {
		ov, err := s.store.GetMessagingEnv(ctx, from, to, env)
		if err != nil {
			return nil, err
		}
		if !compare || len(ov.Rows) == 0 {
			return ov, nil
		}
		pFrom, pTo := dbListPriorWindow(from, to, env)
		now := time.Now()
		if !s.store.MessagingRawPriorReadable(ctx, pFrom, pTo, now, ov.SpanHorizonDays) {
			return ov, nil
		}
		priorRows, err := s.store.GetMessagingEnvRollup(ctx, pFrom, pTo, env)
		if err != nil {
			log.Printf("[compare] önceki dönem okunamadı: %v", err)
			ov.PriorFailed = true
			return uncacheable(ov), nil
		}
		mergeMessagingPrior(ov.Rows, priorRows, dbListPriorScale(from, to, now, env))
		return ov, nil
	})
}
