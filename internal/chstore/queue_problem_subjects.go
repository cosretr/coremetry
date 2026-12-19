package chstore

// queue_problem_subjects.go — 2026-12-19 (Messaging tur 4, M5): /messaging
// listesinin Problem kolonu için terfi etmiş anomali olayının KUYRUK öznesi.
//
// Kuyruk öznesi Problem satırına iki biçimde iner (evaluator
// anomaly_subject_group.go subjectSingleCandidate):
//   - span tabanlı özne (anomaly/subjects_ch.go): sahip = kimlik, yani
//     Problem.Service doğrudan QueueSubjectID ("queue:kafka@orders.created");
//   - Kafka lag (anomaly/subjects_kafka_lag.go): sahip TÜKETİCİ SERVİS,
//     Problem.Service servis adı; kuyruk kimliği yalnız olayın subject_id
//     kolonunda. rule_id = PromotedAnomalyRulePrefix + olay kimliği.
//
// Bu okuma ikinci biçimi çözer: verilen olay kimliklerinden subject_kind =
// 'queue' olanların subject_id'si. Ad eşleştirmesi yok; kimlik olayın kendi
// kolonundan. anomaly_events küçük bir durum tablosu; kimlik eşitliği PK
// üzerinde, LIMIT + max_execution_time yine de var.

import "context"

// queueSubjectsOfEventsSQL — SAF metin. Bağlar: kimlik dizisi, özne türü.
const queueSubjectsOfEventsSQL = `
		SELECT id, subject_id
		FROM anomaly_events FINAL
		WHERE id IN (?) AND subject_kind = ?
		LIMIT 2000
		SETTINGS max_execution_time = 5`

// QueueSubjectsOfAnomalyEvents — olay kimliği → kuyruk öznesi kimliği. Özne
// kolonları yoksa (ertelenmiş DDL) ya da kimlik yoksa boş harita.
func (s *Store) QueueSubjectsOfAnomalyEvents(ctx context.Context, ids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 || !s.reprobeAnomalySubjectCols(ctx) {
		return out, nil
	}
	if len(ids) > ProblemScanCeiling {
		ids = ids[:ProblemScanCeiling]
	}
	rows, err := s.conn.Query(ctx, queueSubjectsOfEventsSQL, ids, AnomalySubjectQueue)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, sid string
		if err := rows.Scan(&id, &sid); err != nil {
			return nil, err
		}
		if sid != "" {
			out[id] = sid
		}
	}
	return out, rows.Err()
}
