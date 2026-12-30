import { useEffect, useState } from 'react';
import { Spinner } from '@/components/Spinner';
import { Chip } from '@/components/ui/Chip';
import { api } from '@/lib/api';
import { fmtNum, timeRangeToNs, fmtPct, fmtFixed } from '@/lib/utils';
import { useLang } from '@/lib/i18n';
import { bytes } from '@/lib/format/bytes';
import type { TimeRange, RedisMetrics } from '@/lib/types';
import {
  Stat, OracleMetricDrillModal,
  PanelHeader, PanelErr, SubHeader, fmtBytes, fmtDuration,
  type OracleDrill, DegradedBand, rangeSig } from './shared';

// RedisPanel — drill-down for one Redis instance.
// Split out of the DependenciesTable monolith (v0.8.252 refactor)
// verbatim.
export function RedisPanel({ instance, range, onZoom, onZoomReset }: {
  instance: string; range: TimeRange;
  onZoom?: (fromUnixSec: number, toUnixSec: number) => void;
  onZoomReset?: () => void;
}) {
  const lang = useLang();
  const [data, setData] = useState<RedisMetrics | null | undefined>(undefined);
  const [drill, setDrill] = useState<OracleDrill | null>(null);
  // 2026-12-18 (D7): tikte (aynı içerikli yeni range) veri kalır; geç gelen
  // eski yanıt yenisini ezmez. Gerçek değişimde eskisi gibi Spinner.
  const sig = rangeSig(range);
  useEffect(() => { setData(undefined); }, [instance, sig]);
  useEffect(() => {
    let live = true;
    const { from, to } = timeRangeToNs(range);
    api.redisMetrics(instance, from, to)
      .then(r => { if (live) setData(r ?? null); })
      .catch(() => { if (live) setData(null); });
    return () => { live = false; };
  }, [instance, range]);
  return (
    <div style={{
      marginTop: 6, marginBottom: 14, padding: 12, borderRadius: 6,
      background: 'rgba(220,38,38,0.05)',
      border: '1px solid rgba(220,38,38,0.25)',
    }}>
      <PanelHeader engineLabel="Redis receiver" instance={instance} range={range}
        status={data?.status} color="#dc2626"
        extraBadge={data?.role && data.role !== 'unknown' ? data.role : undefined} />
      {data === undefined && <Spinner />}
      {data === null && <PanelErr />}
      {data && (
        <>
          <DegradedBand reason={data.degradedReason} />
          <div style={{
            display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(140px, 1fr))',
            gap: 8, marginBottom: 12,
          }}>
            <Stat label="Clients" value={fmtNum(data.clients.connected)}
              sub={data.clients.blocked > 0 ? `${fmtNum(data.clients.blocked)} blocked` : undefined}
              onClick={() => setDrill({ metric: 'redis.clients.connected', label: 'Clients connected' })} />
            <Stat label="Memory used" value={bytes(data.memory.usedBytes, lang)}
              sub={data.memory.maxBytes > 0 ? `${fmtPct(data.memory.usagePct, 1)} of max` : undefined}
              tone={data.memory.usagePct >= 90 ? 'err' : data.memory.usagePct >= 75 ? 'warn' : 'ok'}
              onClick={() => setDrill({ metric: 'redis.memory.used', label: 'Memory used', unit: 'bytes' })} />
            <Stat label="Fragmentation" value={fmtFixed(data.memory.fragmentationRatio, 2)}
              tone={data.memory.fragmentationRatio > 1.5 ? 'warn'
                  : data.memory.fragmentationRatio > 5 ? 'err' : 'ok'}
              onClick={() => setDrill({ metric: 'redis.memory.fragmentation_ratio', label: 'Memory fragmentation ratio' })} />
            <Stat label="Commands/s" value={fmtNum(data.commandsPerSec)}
              onClick={() => setDrill({ metric: 'redis.commands', label: 'Commands', unit: '/s' })} />
            <Stat label="Hit rate" value={fmtPct(data.hitRatePct, 1)}
              tone={data.hitRatePct < 90 ? 'warn' : 'ok'}
              onClick={() => setDrill({ metric: 'redis.keyspace.hits', label: 'Keyspace hits' })} />
            <Stat label="Keys evicted/s" value={fmtFixed(data.keysEvictedPerSec, 2)}
              tone={data.keysEvictedPerSec > 0.5 ? 'warn' : undefined}
              onClick={() => setDrill({ metric: 'redis.keys.evicted', label: 'Keys evicted', unit: '/s' })} />
            <Stat label="Keys expired/s" value={fmtNum(data.keysExpiredPerSec)}
              onClick={() => setDrill({ metric: 'redis.keys.expired', label: 'Keys expired', unit: '/s' })} />
            <Stat label="Net in/s" value={fmtBytes(data.netInputBytesPerSec)}
              onClick={() => setDrill({ metric: 'redis.net.input', label: 'Net input', unit: 'B' })} />
            <Stat label="Net out/s" value={fmtBytes(data.netOutputBytesPerSec)}
              onClick={() => setDrill({ metric: 'redis.net.output', label: 'Net output', unit: 'B' })} />
            <Stat label="Repl lag" value={bytes(data.replicationLagBytes, lang)}
              tone={data.replicationLagBytes > 64 * 1024 * 1024 ? 'warn' : 'ok'}
              onClick={() => setDrill({ metric: 'redis.replication.replica_offset', label: 'Replication lag', unit: 'bytes' })} />
            <Stat label="Slowlog" value={fmtNum(data.slowlogEntries)}
              tone={data.slowlogEntries > 100 ? 'warn' : undefined}
              onClick={() => setDrill({ metric: 'redis.slowlog.length', label: 'Slowlog entries' })} />
            <Stat label="Conn rejected/s" value={fmtFixed(data.connectionsRejectedPerSec, 2)}
              tone={data.connectionsRejectedPerSec > 0 ? 'err' : 'ok'}
              onClick={() => setDrill({ metric: 'redis.connections.rejected', label: 'Connections rejected', unit: '/s' })} />
            <Stat label="Memory RSS" value={bytes(data.memory.rssBytes, lang)}
              onClick={() => setDrill({ metric: 'redis.memory.rss', label: 'Memory RSS', unit: 'bytes' })} />
            <Stat label="Peak memory" value={bytes(data.memory.peakBytes, lang)}
              onClick={() => setDrill({ metric: 'redis.memory.peak', label: 'Peak memory', unit: 'bytes' })} />
            <Stat label="Lua memory" value={bytes(data.memory.luaBytes, lang)}
              onClick={() => setDrill({ metric: 'redis.memory.lua', label: 'Lua memory', unit: 'bytes' })} />
            <Stat label="Unsaved changes" value={fmtNum(data.changesSinceLastSave)}
              sub="since last save"
              tone={data.changesSinceLastSave > 10000 ? 'warn' : undefined}
              onClick={() => setDrill({ metric: 'redis.rdb.changes_since_last_save', label: 'Changes since last save' })} />
            <Stat label="Uptime" value={fmtDuration(data.uptimeSec)}
              onClick={() => setDrill({ metric: 'redis.uptime', label: 'Uptime', unit: 's' })} />
            <Stat label="Max client in-buf" value={bytes(data.clients.maxInputBufferBytes, lang)}
              onClick={() => setDrill({ metric: 'redis.clients.max_input_buffer', label: 'Max client input buffer', unit: 'bytes' })} />
            <Stat label="Max client out-buf" value={bytes(data.clients.maxOutputBufferBytes, lang)}
              onClick={() => setDrill({ metric: 'redis.clients.max_output_buffer', label: 'Max client output buffer', unit: 'bytes' })} />
          </div>
          {data.keyspaces.length > 0 && (
            <div>
              <SubHeader label={`Keyspaces (${data.keyspaces.length})`} />
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6 }}>
                {[...data.keyspaces].sort((a, b) => b.keys - a.keys).map(k => (
                  <Chip key={k.name} className="mono"
                    onClick={() => setDrill({
                      metric: 'redis.db.keys',
                      label: `Keyspace ${k.name}`,
                      filters: [{ k: 'db', op: '=', v: [k.name] }],
                    })}>
                    <span style={{ fontWeight: 600 }}>{k.name}</span>
                    {' '}<span style={{ color: 'var(--text2)' }}>{fmtNum(k.keys)} keys</span>
                    {k.expires > 0 && (
                      <span style={{ color: 'var(--text3)' }}> · {fmtNum(k.expires)} expires</span>
                    )}
                  </Chip>
                ))}
              </div>
            </div>
          )}
        </>
      )}
      {drill && (
        <OracleMetricDrillModal drill={drill} range={range} instance={instance} engine="redis" onClose={() => setDrill(null)} onZoom={onZoom} onZoomReset={onZoomReset} />
      )}
    </div>
  );
}
