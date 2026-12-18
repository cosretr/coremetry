package chstore

// service_last_deploy.go — 2026-12-18 (Services listesi "Son deploy"
// sütunu, operatör onaylı mockup services-kolonlar.html).
//
// İki sınırlı okuma, sayfadaki servisler için TEK istekte:
//  1. ServicesWorkloads (rollout_problem_telemetry.go — telemetri okuma
//     havuzu yalnız orada) — servis → iş yükü, GitOps sekmesinin kaynağı
//     (workload_revision_activity_1m; ServiceWorkloads'un çok servisli
//     ikizi, servis başına ServiceWorkloadsMax ile LIMIT BY). Ad eşleştirme
//     yok: bağ span'in kendi kaynak özniteliklerinden yazılan MV satırı.
//  2. LatestRolloutsForWorkloads / LatestRolloutV2ForWorkloads — her iş
//     yükünün pencere içindeki EN SON rollout'u (`LIMIT 1 BY` anahtar);
//     RolloutsForWorkloads / RolloutV2ForWorkloads'un "son satır" kardeşi
//     (onlar 50 iş yükü + 200 satırda keser, sayfanın 50 servisi için
//     son rollout'u kaybedebilirdi).

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/rollout"
)

// ServicesLastDeployMaxServices — tek okumadaki en çok servis (sayfa
// boyutu tavanı, /api/services limit ≤ 500).
const ServicesLastDeployMaxServices = 500

// ServicesLastDeployMaxKeys — son-rollout okumasındaki en çok iş yükü.
const ServicesLastDeployMaxKeys = 1000

func workloadTuples(n int) string {
	tuples := make([]string, n)
	for i := range tuples {
		tuples[i] = "(?, ?, ?)"
	}
	return strings.Join(tuples, ", ")
}

// latestRolloutsForWorkloadsSQL — SAF (v1, workload_rollouts): iş yükü
// başına en son başlayan rollout.
func latestRolloutsForWorkloadsSQL(n int) string {
	return `SELECT ` + rolloutRowCols + ` FROM workload_rollouts FINAL
		WHERE started_at >= toDateTime64(?, 3, 'UTC') AND started_at <= toDateTime64(?, 3, 'UTC')
		  AND (cluster_id, namespace, workload) IN (` + workloadTuples(n) + `)
		ORDER BY started_at DESC, cluster_id, namespace, workload, revision
		LIMIT 1 BY cluster_id, namespace, workload
		LIMIT ` + fmt.Sprint(ServicesLastDeployMaxKeys) + ` SETTINGS max_execution_time = 10`
}

// latestRolloutsV2ForWorkloadsSQL — SAF (v2, rollout_events): aynı kural.
func latestRolloutsV2ForWorkloadsSQL(n int) string {
	return `SELECT ` + rolloutV2EventCols + ` FROM rollout_events FINAL
		WHERE started_at >= toDateTime64(?, 3, 'UTC') AND started_at <= toDateTime64(?, 3, 'UTC')
		  AND (cluster_id, namespace, workload) IN (` + workloadTuples(n) + `)
		ORDER BY started_at DESC, ` + rolloutV2OrderKey + `
		LIMIT 1 BY cluster_id, namespace, workload
		LIMIT ` + fmt.Sprint(ServicesLastDeployMaxKeys) + ` SETTINGS max_execution_time = 10`
}

func workloadKeyArgs(keys []rollout.Key, from, to time.Time) []any {
	args := []any{chDateTime64Arg(from), chDateTime64Arg(to)}
	for _, k := range keys {
		args = append(args, k.ClusterID, k.Namespace, k.Workload)
	}
	return args
}

// LatestRolloutsForWorkloads — v1: iş yükü başına en son rollout.
func (s *Store) LatestRolloutsForWorkloads(ctx context.Context, keys []rollout.Key, from, to time.Time) ([]RolloutRow, error) {
	if len(keys) == 0 {
		return []RolloutRow{}, nil
	}
	if len(keys) > ServicesLastDeployMaxKeys {
		keys = keys[:ServicesLastDeployMaxKeys]
	}
	rows, err := s.conn.Query(ctx, latestRolloutsForWorkloadsSQL(len(keys)), workloadKeyArgs(keys, from, to)...)
	if err != nil {
		return nil, fmt.Errorf("latest rollouts for workloads: %w", err)
	}
	defer rows.Close()
	out := []RolloutRow{}
	for rows.Next() {
		r, upd, err := scanRollout(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, RolloutRow{Rollout: r, UpdatedAt: upd})
	}
	return out, rows.Err()
}

// LatestRolloutV2ForWorkloads — v2: iş yükü başına en son rollout_events satırı.
func (s *Store) LatestRolloutV2ForWorkloads(ctx context.Context, keys []rollout.Key, from, to time.Time) ([]RolloutRow, error) {
	if len(keys) == 0 {
		return []RolloutRow{}, nil
	}
	if len(keys) > ServicesLastDeployMaxKeys {
		keys = keys[:ServicesLastDeployMaxKeys]
	}
	return s.rolloutV2Rows(ctx, "latest for workloads", latestRolloutsV2ForWorkloadsSQL(len(keys)), workloadKeyArgs(keys, from, to)...)
}
