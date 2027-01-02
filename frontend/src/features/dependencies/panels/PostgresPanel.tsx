import { useEffect, useState } from 'react';
import { rowActivation } from '@/lib/a11y'; // v0.10.455 (dış denetim D3 dilim 3)
import { Spinner } from '@/components/Spinner';
import { api } from '@/lib/api';
import { fmtNum, timeRangeToNs, fmtPct, fmtFixed, fmtMs } from '@/lib/utils';
import { useLang } from '@/lib/i18n';
import { bytes } from '@/lib/format/bytes';
import type { TimeRange, PostgresMetrics } from '@/lib/types';
import { useDataTable, DataTableHead, DataTableColgroup, DataTableCell, type ColumnDef } from '@/components/ui/DataTable';

// v0.9.873 (tutarlılık denetimi BT15) — sabit `sizeBytes desc` sıralaması
// primitife devredildi; artık aynı sıra VARSAYILAN, ama Backends veya
// Rollbacks/s'e göre sıralamak da mümkün (bir PG kümesinde "hangi veritabanı
// rollback üretiyor" sorusu boyuta göre sıralı listede kayboluyordu).
type PGDatabase = PostgresMetrics['databases'][number];

// mT8 (v0.9.907) — motor MARKA rengi, tema token'ı değil: bir PostgreSQL
// panelinin mavisi temaya göre değişmemeli (Dalga 4 kapsam sınırı bunu
// bilinçli istisna sayıyor). Sızıntı rengin kendisi DEĞİLDİ; zemin ve
// kenarlık tint'lerinin ondan TÜREMEYİP ayrı ayrı yazılmış olmasıydı —
// üç literal, biri değişince diğer ikisi sessizce ayrışıyordu.
const PG_BRAND = '#5b8fb9';

// v0.10.943 (tablo standardı dilim 3) — ad kimlik hücresi (mono + cell-strong,
// 11px düştü); sayılar arayüz fontunda (S2).
const PG_DB_COLS: ColumnDef<PGDatabase>[] = [
  { id: 'name',      label: 'Name',         sortValue: d => d.name,            naturalDir: 'asc', flex: true, mono: true },
  { id: 'size',      label: 'Size',         sortValue: d => d.sizeBytes,       numeric: true, width: 100 },
  { id: 'backends',  label: 'Backends',     sortValue: d => d.backendCount,    numeric: true, width: 110 },
  { id: 'commits',   label: 'Commits/s',    sortValue: d => d.commitsPerSec,   numeric: true, width: 115 },
  { id: 'rollbacks', label: 'Rollbacks/s',  sortValue: d => d.rollbacksPerSec, numeric: true, width: 125 },
];
import {
  Stat, GaugeStat, OracleMetricDrillModal, TopSQLSection,
  PanelHeader, PanelErr, SubHeader, fmtBytes,
  type OracleDrill, DegradedBand, rangeSig } from './shared';

// PostgresPanel — drill-down for one Postgres instance, mirrors
// OraclePanel's shape (status badge + KPI tiles + per-DB table).
// Tile clicks open the same metric-chart modal used by Oracle.
export function PostgresPanel({ instance, range, onZoom, onZoomReset }: {
  instance: string; range: TimeRange;
  onZoom?: (fromUnixSec: number, toUnixSec: number) => void;
  onZoomReset?: () => void;
}) {
  const lang = useLang();
  const [data, setData] = useState<PostgresMetrics | null | undefined>(undefined);
  const [drill, setDrill] = useState<OracleDrill | null>(null);
  // 2026-12-18 (D7): tikte (aynı içerikli yeni range) veri kalır; geç gelen
  // eski yanıt yenisini ezmez. Gerçek değişimde eskisi gibi Spinner.
  const sig = rangeSig(range);
  useEffect(() => { setData(undefined); }, [instance, sig]);
  useEffect(() => {
    let live = true;
    const { from, to } = timeRangeToNs(range);
    api.postgresMetrics(instance, from, to)
      .then(r => { if (live) setData(r ?? null); })
      .catch(() => { if (live) setData(null); });
    return () => { live = false; };
  }, [instance, range]);
  const dbDt = useDataTable<PGDatabase>({
    storageKey: 'deps-postgres-databases', columns: PG_DB_COLS,
    rows: data?.databases ?? [],
    initialSort: { id: 'size', dir: 'desc' },
  });
  return (
    <div style={{
      marginTop: 6, marginBottom: 14, padding: 12, borderRadius: 6,
      background: `color-mix(in srgb, ${PG_BRAND} 5%, transparent)`,
      border: `1px solid color-mix(in srgb, ${PG_BRAND} 25%, transparent)`,
    }}>
      <PanelHeader engineLabel="PostgreSQL receiver" instance={instance}
        status={data?.status} color={PG_BRAND} range={range} />
      {data === undefined && <Spinner />}
      {data === null && <PanelErr />}
      {data && (
        <>
          <DegradedBand reason={data.degradedReason} />
          <div style={{
            display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(140px, 1fr))',
            gap: 8, marginBottom: 12,
          }}>
            <GaugeStat label="Backends"
              usage={data.backends.usage} limit={data.backends.limit} forecast={data.backends.forecast}
              onClick={() => setDrill({ metric: 'postgresql.backends', label: 'Backends' })} />
            <Stat label="Commits/s" value={fmtNum(data.commitsPerSec)}
              onClick={() => setDrill({ metric: 'postgresql.commits', label: 'Commits', unit: '/s' })} />
            <Stat label="Rollbacks/s" value={fmtNum(data.rollbacksPerSec)}
              tone={data.rollbacksPerSec > data.commitsPerSec * 0.05 ? 'warn' : undefined}
              onClick={() => setDrill({ metric: 'postgresql.rollbacks', label: 'Rollbacks', unit: '/s' })} />
            <Stat label="Deadlocks/s" value={fmtFixed(data.deadlocksPerSec, 3)}
              tone={data.deadlocksPerSec > 0.1 ? 'err' : data.deadlocksPerSec > 0 ? 'warn' : 'ok'}
              onClick={() => setDrill({ metric: 'postgresql.deadlocks', label: 'Deadlocks', unit: '/s' })} />
            <Stat label="Cache hit" value={fmtPct(data.cacheHitPct, 1)}
              tone={data.cacheHitPct < 95 ? 'warn' : 'ok'}
              onClick={() => setDrill({ metric: 'postgresql.blocks_hit', label: 'Cache hits vs reads' })} />
            <Stat label="Blocks read/s" value={fmtNum(data.blocksReadPerSec)}
              onClick={() => setDrill({ metric: 'postgresql.blocks_read', label: 'Blocks read', unit: '/s' })} />
            <Stat label="Temp files/s" value={fmtFixed(data.tempFilesPerSec, 2)}
              tone={data.tempFilesPerSec > 1 ? 'warn' : undefined}
              onClick={() => setDrill({ metric: 'postgresql.temp_files', label: 'Temp files', unit: '/s' })} />
            <Stat label="WAL lag" value={bytes(data.walLagBytes, lang)}
              tone={data.walLagBytes > 64 * 1024 * 1024 ? 'warn' : 'ok'}
              onClick={() => setDrill({ metric: 'postgresql.wal.lag', label: 'WAL lag', unit: 'bytes' })} />
            <Stat label="Replication delay" value={fmtMs(data.replicationDelaySec * 1000)}
              tone={data.replicationDelaySec > 10 ? 'err'
                  : data.replicationDelaySec > 2 ? 'warn' : 'ok'}
              onClick={() => setDrill({ metric: 'postgresql.replication.data_delay', label: 'Replication delay', unit: 's' })} />
            <Stat label="Bgwriter alloc/s" value={fmtNum(data.bgwriter.buffersAllocatedPerSec)}
              onClick={() => setDrill({ metric: 'postgresql.bgwriter.buffers.allocated', label: 'Bgwriter buffers allocated', unit: '/s' })} />
            <Stat label="Buffers by backend/s" value={fmtNum(data.bgwriter.buffersBackendPerSec)}
              tone={data.bgwriter.buffersBackendPerSec > data.bgwriter.buffersCheckpointPerSec ? 'warn' : undefined}
              onClick={() => setDrill({ metric: 'postgresql.bgwriter.buffers.writes', label: 'Buffers written by backend', unit: '/s' })} />
            <Stat label="Temp bytes/s" value={fmtBytes(data.tempBytesPerSec)}
              tone={data.tempBytesPerSec > 0 ? 'warn' : undefined}
              onClick={() => setDrill({ metric: 'postgresql.temp.io', label: 'Temp bytes', unit: 'B' })} />
            <Stat label="WAL age" value={fmtMs(data.walAgeSec * 1000)}
              tone={data.walAgeSec > 300 ? 'warn' : 'ok'}
              onClick={() => setDrill({ metric: 'postgresql.wal.age', label: 'WAL age', unit: 's' })} />
          </div>

          {/* v0.10.967 — dtNoState: durum satırı yok — bölüm yalnız veritabanı varken
              çizilir (kendini gizleme, tarif §2); yükleniyor / hata panelin tek
              yanıtına ait (Spinner / PanelErr, yukarıda). */}
          {data.databases.length > 0 && (
            <div style={{ marginBottom: 12 }}>
              <SubHeader label={`Databases (${data.databases.length})`} />
              <div className="table-wrap is-scroll" style={{ maxHeight: 240 }}>
                <table {...dbDt.tableProps}>
                  <DataTableColgroup dt={dbDt} />
                  <DataTableHead dt={dbDt} />
                  <tbody>
                    {dbDt.sortedRows.map(d => (
                      <tr key={d.name}
                        {...rowActivation(() => setDrill({
                          metric: 'postgresql.database.size',
                          label: `Database · ${d.name}`,
                          unit: 'bytes',
                          filters: [{ k: 'database', op: '=', v: [d.name] }],
                        }))}>
                        <DataTableCell dt={dbDt} col="name" row={d} value={d.name} className="cell-strong" />
                        <DataTableCell dt={dbDt} col="size" row={d} value={bytes(d.sizeBytes, lang)} />
                        <DataTableCell dt={dbDt} col="backends" row={d} value={fmtNum(d.backendCount)} />
                        <DataTableCell dt={dbDt} col="commits" row={d} value={fmtNum(d.commitsPerSec)} />
                        <DataTableCell dt={dbDt} col="rollbacks" row={d} value={fmtNum(d.rollbacksPerSec)} />
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
          )}

          {data.locks.length > 0 && (
            <div style={{ marginBottom: 12 }}>
              <SubHeader label="Locks by mode" />
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6 }}>
                {data.locks.map(l => (
                  <span key={l.mode} style={{
                    fontSize: 11, padding: '3px 8px', borderRadius: 3,
                    background: 'var(--bg3)', color: 'var(--text2)',
                    fontFamily: 'var(--font-mono)',
                  }}>
                    {l.mode} <span style={{ color: 'var(--text3)' }}>{fmtNum(l.count)}</span>
                  </span>
                ))}
              </div>
            </div>
          )}

          <TopSQLSection rows={data.topSQL} system="postgresql" range={range}
            hint="Enable the pg_stat_statements extension + the receiver's statement scrape to populate." />
        </>
      )}
      {drill && (
        <OracleMetricDrillModal drill={drill} range={range} instance={instance} engine="postgresql" onClose={() => setDrill(null)} onZoom={onZoom} onZoomReset={onZoomReset} />
      )}
    </div>
  );
}
