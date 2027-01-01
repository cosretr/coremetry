import { useEffect, useState } from 'react';
import { Spinner } from '@/components/Spinner';
import { api } from '@/lib/api';
import { fmtNum, timeRangeToNs, fmtPct, fmtFixed, fmtMs } from '@/lib/utils';
import type { TimeRange, MySQLMetrics } from '@/lib/types';
import {
  Stat, GaugeStat, OracleMetricDrillModal, TopSQLSection,
  PanelHeader, PanelErr, SubHeader,
  type OracleDrill, DegradedBand, rangeSig } from './shared';

// MySQLPanel — drill-down for one MySQL/MariaDB instance.
// Split out of the DependenciesTable monolith (v0.8.252 refactor)
// verbatim.
export function MySQLPanel({ instance, system, range, onZoom, onZoomReset }: {
  instance: string; range: TimeRange;
  /** Trace süzgecinin db.system değeri (mysql / mariadb); varsayılanı yok, mariadb sessizce mysql sayılmasın. */
  system: string;
  onZoom?: (fromUnixSec: number, toUnixSec: number) => void;
  onZoomReset?: () => void;
}) {
  const [data, setData] = useState<MySQLMetrics | null | undefined>(undefined);
  const [drill, setDrill] = useState<OracleDrill | null>(null);
  // 2026-12-18 (D7): tikte (aynı içerikli yeni range) veri kalır; geç gelen
  // eski yanıt yenisini ezmez. Gerçek değişimde eskisi gibi Spinner.
  const sig = rangeSig(range);
  useEffect(() => { setData(undefined); }, [instance, sig]);
  useEffect(() => {
    let live = true;
    const { from, to } = timeRangeToNs(range);
    api.mysqlMetrics(instance, from, to)
      .then(r => { if (live) setData(r ?? null); })
      .catch(() => { if (live) setData(null); });
    return () => { live = false; };
  }, [instance, range]);
  return (
    <div style={{
      marginTop: 6, marginBottom: 14, padding: 12, borderRadius: 6,
      background: 'rgba(0,117,143,0.05)',
      border: '1px solid rgba(33,160,160,0.25)',
    }}>
      <PanelHeader engineLabel="MySQL receiver" instance={instance} range={range}
        status={data?.status} color="#21a0a0" />
      {data === undefined && <Spinner />}
      {data === null && <PanelErr />}
      {data && (
        <>
          <DegradedBand reason={data.degradedReason} />
          <div style={{
            display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(140px, 1fr))',
            gap: 8, marginBottom: 12,
          }}>
            <GaugeStat label="Connections"
              usage={data.connections.usage} limit={data.connections.limit} forecast={data.connections.forecast}
              onClick={() => setDrill({ metric: 'mysql.connection.count', label: 'Connections' })} />
            <Stat label="Threads connected" value={fmtNum(data.threads.connected)}
              sub={`${fmtNum(data.threads.running)} running`}
              onClick={() => setDrill({ metric: 'mysql.threads', label: 'Threads' })} />
            <Stat label="Questions/s" value={fmtNum(data.questionsPerSec)}
              onClick={() => setDrill({ metric: 'mysql.questions', label: 'Questions', unit: '/s' })} />
            <Stat label="Slow queries/s" value={fmtFixed(data.slowQueriesPerSec, 2)}
              tone={data.slowQueriesPerSec > 1 ? 'err' : data.slowQueriesPerSec > 0.1 ? 'warn' : 'ok'}
              onClick={() => setDrill({ metric: 'mysql.slow_queries', label: 'Slow queries', unit: '/s' })} />
            <Stat label="Row-lock waits/s" value={fmtFixed(data.rowLockWaitsPerSec, 2)}
              tone={data.rowLockWaitsPerSec > 1 ? 'err' : data.rowLockWaitsPerSec > 0.2 ? 'warn' : 'ok'}
              onClick={() => setDrill({ metric: 'mysql.row_locks', label: 'Row-lock waits', unit: '/s' })} />
            <Stat label="Row-lock time" value={fmtMs(data.rowLockTimeSec * 1000)}
              tone={data.rowLockTimeSec > 1 ? 'warn' : undefined}
              onClick={() => setDrill({ metric: 'mysql.locks.time', label: 'Row-lock time', unit: 's' })} />
            <Stat label="Opened tables/s" value={fmtFixed(data.openedTablesPerSec, 2)}
              tone={data.openedTablesPerSec > 1 ? 'warn' : undefined}
              onClick={() => setDrill({ metric: 'mysql.opened_resources.table', label: 'Opened tables', unit: '/s' })} />
            <Stat label="Buffer pool usage" value={fmtPct(data.bufferPool.usagePct, 1)}
              sub={`${fmtPct(data.bufferPool.dirtyPct, 1)} dirty`}
              tone={data.bufferPool.usagePct >= 95 ? 'warn' : 'ok'}
              onClick={() => setDrill({ metric: 'mysql.buffer_pool.pages.data', label: 'Buffer pool pages' })} />
            <Stat label="Tmp disk tables/s" value={fmtFixed(data.tmpDiskTablesPerSec, 2)}
              tone={data.tmpDiskTablesPerSec > 1 ? 'warn' : undefined}
              onClick={() => setDrill({ metric: 'mysql.tmp_resources.disk', label: 'Tmp disk tables', unit: '/s' })} />
            <Stat label="Inserts/s" value={fmtNum(data.rowOps.insertPerSec)}
              onClick={() => setDrill({ metric: 'mysql.row_operations.insert', label: 'Inserts', unit: '/s' })} />
            <Stat label="Updates/s" value={fmtNum(data.rowOps.updatePerSec)}
              onClick={() => setDrill({ metric: 'mysql.row_operations.update', label: 'Updates', unit: '/s' })} />
            <Stat label="Deletes/s" value={fmtNum(data.rowOps.deletePerSec)}
              onClick={() => setDrill({ metric: 'mysql.row_operations.delete', label: 'Deletes', unit: '/s' })} />
            <Stat label="Selects/s" value={fmtNum(data.rowOps.selectPerSec)}
              onClick={() => setDrill({ metric: 'mysql.row_operations.select', label: 'Selects', unit: '/s' })} />
            <Stat label="Replica delay" value={fmtMs(data.replicaDelaySec * 1000)}
              tone={data.replicaDelaySec > 10 ? 'err'
                  : data.replicaDelaySec > 2 ? 'warn' : 'ok'}
              onClick={() => setDrill({ metric: 'mysql.replica.time_behind_source', label: 'Replica delay', unit: 's' })} />
            <Stat label="Threads created/s" value={fmtNum(data.threads.createdPerSec)}
              tone={data.threads.createdPerSec > 1 ? 'warn' : undefined}
              onClick={() => setDrill({ metric: 'mysql.threads.created', label: 'Threads created', unit: '/s' })} />
          </div>
          <div>
            <SubHeader label="Handlers (index efficiency proxy)" />
            <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6 }}>
              <HandlerChip label="read_first" v={data.handlers.readFirstPerSec} />
              <HandlerChip label="read_key" v={data.handlers.readKeyPerSec} />
              <HandlerChip label="read_next" v={data.handlers.readNextPerSec} />
              <HandlerChip label="read_rnd_next" v={data.handlers.readRndNextPerSec}
                warn={data.handlers.readRndNextPerSec > data.handlers.readKeyPerSec} />
              <HandlerChip label="write" v={data.handlers.writePerSec} />
            </div>
            {data.handlers.readRndNextPerSec > data.handlers.readKeyPerSec && (
              <div style={{ fontSize: 11, color: 'var(--warn)', marginTop: 6 }}>
                read_rnd_next exceeds read_key — full-table scans dominating index reads.
                Check for missing indexes or stale query plans.
              </div>
            )}
          </div>

          <div style={{ marginTop: 12 }}>
            <TopSQLSection rows={data.topSQL} system={system} range={range}
              hint="Enable performance_schema statement instrumentation + the receiver's statement scrape to populate." />
          </div>
        </>
      )}
      {drill && (
        <OracleMetricDrillModal drill={drill} range={range} instance={instance} engine="mysql" onClose={() => setDrill(null)} onZoom={onZoom} onZoomReset={onZoomReset} />
      )}
    </div>
  );
}

function HandlerChip({ label, v, warn }: { label: string; v: number; warn?: boolean }) {
  return (
    <span style={{
      fontSize: 11, padding: '3px 8px', borderRadius: 3,
      background: warn ? 'color-mix(in srgb, var(--warn) 15%, transparent)' : 'var(--bg3)',
      color: warn ? 'var(--warn)' : 'var(--text2)',
      fontFamily: 'var(--font-mono)',
    }}>
      {label} <span style={{ opacity: 0.7 }}>{fmtNum(v)}/s</span>
    </span>
  );
}
