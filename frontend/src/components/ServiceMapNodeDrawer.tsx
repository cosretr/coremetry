import { useQuery } from '@tanstack/react-query';
import { Link } from 'react-router';
import { Drawer } from '@/components/ui';
import { Spinner, Empty } from '@/components/Spinner';
import { api } from '@/lib/api';
import { tracesPivotHref } from '@/lib/pivotHref';
import { logsHref } from '@/lib/logsUrl';
import { windowRangeParam } from '@/lib/urlState';
import { fmtNum, fmtFixed, fmtMs, fmtPct } from '@/lib/utils';
import { serviceInboxHref } from '@/lib/inboxHref'; // v0.10.1508 — şeritle aynı servis kapsamı
import { useIncidentsEnabled } from '@/components/AuthProvider'; // v0.10.1827
import type { TimeRange } from '@/lib/types';
import { HEALTH_BADGE, healthFromServer } from '@/components/coremetry/HealthDot';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { useLang, useT } from '@/lib/i18n';
import { QueryErrorInline } from '@/components/QueryError';
import { readErrorMessage } from '@/lib/readError';
import { failedParts } from '@/lib/unreadParts';

// ServiceMapNodeDrawer — v0.9.1112 (Faz 5 "harita salt görselden giriş
// kapısına"). Odaklı düğüme ikinci tık bu çekmeceyi açar: pencerenin
// RED değerleri + sinyallere pivotlar, haritadan ayrılmadan.
//
// ES-cost sözleşmesi: fetch YALNIZ açılışta (tek /api/services okuması,
// name= daraltılmış, 30s stale) — liste üstünde prefetch yok, poll yok.
// Kabuk ui/Drawer (overlay/Esc/✕ tek evden, InboxTriageDrawer emsali).
export function ServiceMapNodeDrawer({ service, range, fromNs, toNs, onClose }: {
  service: string;
  range: TimeRange;
  fromNs: number;
  toNs: number;
  onClose: () => void;
}) {
  const tn = useT();
  const lang = useLang();
  const incidentsOn = useIncidentsEnabled();
  const q = useQuery({
    queryKey: ['servicemap', 'node-red', service, fromNs, toNs],
    // name= substring eşleşmesi — birebir satırı istemci seçer (name'in
    // başka adların içinde geçtiği kurulumda ilk satıra güvenilmez).
    queryFn: async () => {
      const r = await api.servicesPage({ from: fromNs, to: toNs }, { name: service, limit: 50 });
      const row = r?.services.find(s => s.name === service);
      return row ? { ...row, failed: r?.failed } : null;
    },
    staleTime: 30_000,
  });
  const s = q.data;
  const win = { fromNs, toNs };
  const unread = failedParts(s?.failed, { problems: tn('unread.problemCounts') }, q.refetch, lang);

  return (
    <Drawer onClose={onClose} width={420} header={
      <>
        {/* v0.10.2488 (dilim 4, A2) — rozet tonu tek sağlık tanımından (HEALTH_BADGE;
            sunucu `health` yalnız açık Problem'den). GREEN nötr (K5). */}
        {s?.health && (
          <span className={`badge ${HEALTH_BADGE[healthFromServer(s.health) ?? 'ok']}`}
            style={{ fontSize: 10 }} title={s.healthReason}>
            {s.health.toUpperCase()}
          </span>
        )}
        <EntityLink to={{ kind: 'service', name: service, opts: { range } }} style={{ fontWeight: 700, fontSize: 14 }}>
          {service}
        </EntityLink>
      </>
    }>
      <div style={{ paddingTop: 10 }}>
        {q.isLoading && <Spinner />}
        {q.isError && !s && <QueryErrorInline text={readErrorMessage(q.error, lang, false, true)} onRetry={() => { void q.refetch(); }} />}
        {!q.isLoading && !q.isError && !s && (
          <Empty icon="⬡" title={tn('rt.noData')}>
            {tn('smap.node.noData')}
          </Empty>
        )}
        {s && (
          <>
            {unread && <QueryErrorInline {...unread} />}
            <div style={{
              display: 'grid', gridTemplateColumns: 'auto 1fr', gap: '6px 14px',
              fontSize: 12, marginBottom: 14,
            }}>
              <span style={{ color: 'var(--text3)' }}>{tn('tracesP.col.spans')}</span>
              <span className="mono">{fmtNum(s.spanCount)}</span>
              <span style={{ color: 'var(--text3)' }}>{tn('smap.node.errRate')}</span>
              {/* v0.10.929 (K5) — %0 hata sağlıklı: düz --text3 metin (Services ErrRateValue emsali). */}
              <span className="mono">
                {s.errorRate > 0
                  ? <span className={`badge b-${s.errorRate > 5 ? 'err' : 'warn'}`}>{fmtPct(s.errorRate, 2)}</span>
                  : <span style={{ color: 'var(--text3)' }}>{fmtPct(s.errorRate, 2)}</span>}
              </span>
              <span style={{ color: 'var(--text3)' }}>{tn('tracesP.agg.avg')}</span>
              <span className="mono">{fmtMs(s.avgDurationMs)}</span>
              <span style={{ color: 'var(--text3)' }}>P99</span>
              <span className="mono">{fmtMs(s.p99DurationMs)}</span>
              <span style={{ color: 'var(--text3)' }}>Apdex</span>
              <span className="mono">{fmtFixed(s.apdex, 2)}</span>
              {(s.openProblems ?? 0) > 0 && (
                <>
                  <span style={{ color: 'var(--text3)' }}>{tn('alertsP.col.problems')}</span>
                  <span>
                    <Link className="badge b-err" style={{ textDecoration: 'none' }}
                      to={serviceInboxHref(service, incidentsOn)}
                      title={tn('smap.node.problemsTitle')}>
                      {s.openProblems}
                    </Link>
                  </span>
                </>
              )}
            </div>
            <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
              <Link className="sec" style={{ textDecoration: 'none' }}
                to={logsHref({ window: win, service })}
                title={tn('smap.node.logsTitle')}>
                {tn('nav.logs')}
              </Link>
              <Link className="sec" style={{ textDecoration: 'none' }}
                to={tracesPivotHref({ window: win, service, hasError: true })}
                title={tn('smap.node.errTracesTitle')}>
                {tn('pd.box.errTraces')}
              </Link>
              <Link className="sec" style={{ textDecoration: 'none' }}
                to={`/endpoints?service=${encodeURIComponent(service)}&range=${encodeURIComponent(windowRangeParam(win))}`}
                title={tn('smap.node.endpointsTitle')}>
                {tn('trio.list.endpoint')}
              </Link>
            </div>
          </>
        )}
      </div>
    </Drawer>
  );
}
