import { Link } from 'react-router';
import { useReplicaHealth } from '@/lib/queries';
import { replicaSummary, issueTexts, shardReplicaLabel, type ReplicaHealth } from '@/lib/replicaHealth';
import { SectionHeader } from './shared';

// ReplicaHealthPanel — System › Overview "ClickHouse replicas" (operatör
// isteği 2026-12-18: bir replikada sorun varsa Overview'da da görünsün).
// Kaynak GET /api/system/replica-health (30 s cache, ucuz: system.clusters +
// system.replicas). Sağlıklı hâl tek sessiz satır, renksiz; sorunlu hâlde
// yalnız etkilenen host'lar listelenir, renk yalnız sapan değerde. Admin dışı
// rol sunucudan daraltılmış yanıt alır (sayılar, host adı yok) ve aynı
// özeti görür — boş değil.
export function ReplicaHealthPanel() {
  const q = useReplicaHealth();
  if (q.isLoading) return null; // sayfanın diğer bölümleri gibi: yüklenirken yer kaplamaz
  return <ReplicaHealthView data={q.isError ? null : q.data ?? null} />;
}

export function ReplicaHealthView({ data }: { data: ReplicaHealth | null }) {
  const summary = data
    ? replicaSummary(data)
    : 'Replica state could not be read: the replica status request failed';
  const state = data?.state ?? 'unknown';
  const affected = data?.hosts.filter(h => h.state !== 'ok') ?? [];
  const full = !!data && !data.limited;
  return (
    <section className="rh-card" data-replica-state={state}>
      {/* i18n-exempt: System screens are not translated (operator 2026-11-17) */}
      <SectionHeader title="ClickHouse replicas"
        sub="Live from system.replicas on every host of the cluster · refreshes every 30s" />
      <div className="rh-line">
        <span className={state === 'attention' ? 'rh-summary cell-err' : state === 'unknown' ? 'rh-summary cell-warn' : 'rh-summary'}>
          {summary}
        </span>
        {full && state !== 'single_node' && (
          <>{/* i18n-exempt: System screens are not translated (operator 2026-11-17) */}
          <Link className="rh-link" to="/system/clickhouse">Details on the ClickHouse page →</Link></>
        )}
      </div>
      {full && affected.length > 0 && (
        // Ham <table> meşru: ≤ küme host sayısı kadar sabit satır, sıralanmaz,
        // tıklanmaz (tablo standardı "sabit ≤10 satır" kipi); sıra sunucuda
        // shard/replika numarasına göre.
        <table className="rh-table">
          <thead>
            {/* i18n-exempt: System screens are not translated (operator 2026-11-17) */}
            <tr><th>Host</th><th>Shard / replica</th><th>What is wrong</th></tr>
          </thead>
          <tbody>
            {affected.map(h => (
              <tr key={`${h.host}/${h.shard}/${h.replica}`}>
                <td className="mono">{h.host}</td>
                <td className="cell-muted">{shardReplicaLabel(h)}</td>
                <td>
                  {issueTexts(h).map((t, i) => (
                    <span key={t.text}>{i > 0 && <span className="cell-faint"> · </span>}<span className={t.tone}>{t.text}</span></span>
                  ))}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  );
}
