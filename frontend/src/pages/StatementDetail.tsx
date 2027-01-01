import { useMemo, useState } from 'react';
import { DEFAULT_RANGE_PRESET } from '@/lib/useUrlRange';
import { Button } from '@/components/ui/Button';
import { StatementAlertModal } from './alerts/StatementAlertModal';
import { useAuth } from '@/components/AuthProvider';
import { Link, useSearchParams } from 'react-router';
import { backHref } from '@/lib/navHref';
import { Topbar } from '@/components/Topbar';
import { Spinner, Empty } from '@/components/Spinner';
import { PageShell } from '@/components/coremetry/PageShell';
import { usePageZoomRange } from '@/lib/chart/usePageZoomRange';
import { timeRangeToNs } from '@/lib/utils';
import { useDBStmtDetail } from '@/lib/queries';
import { decodeStmtParam } from '@/pages/slowqueries/stmtParam';
import {
  StmtText, StmtSummarySection, StmtTrendSection,
  StmtCallersSection, StmtExemplarsSection, StmtTracesPivotRow,
} from '@/pages/slowqueries/stmtDetailSections';
import { stmtShortId } from '@/lib/filterQuery';
import type { DBStmtDetail } from '@/lib/types';
import { t, tf, useLang } from '@/lib/i18n';
import { QueryErrorInline } from '@/components/QueryError';
import { failedParts } from '@/lib/unreadParts';

// /databases/statement — the full-page statement detail (v0.9.1374).
//
// WHY A PAGE. Operator, on prod v0.9.1369: "Bak top statements çekmece
// açıyor bir satır üzerine basınca." The row click opened a 620px
// right-side drawer, and that drawer had to hold the statement SQL, a
// six-tile summary, three sparkline rows, a six-column caller table and
// the exemplar pivots. Every one of those wants width; a drawer is the
// one surface that has none to give.
//
// Same move, same reason, one page-conversion later than its siblings:
// /endpoint (v0.9.8xx) and /database (v0.9.840) both retired their
// drawers for exactly this. The statement drawer was the last one left
// in the databases family, which is why the operator kept meeting it
// after the /database conversion looked finished.
//
// NO NEW BACKEND. One /api/databases/statements/detail read — the same
// one the drawer issued, same params, same React Query key, so a click
// through from a warm catalog is served from cache.
//
// URL CONTRACT UNCHANGED. `?stmt=<hash>|<system>` (encodeStmtParam) and
// `?stmtcmp=1` are read here verbatim, so every link that already
// existed — including ones an operator has in a bookmark — resolves to
// the same statement class. Only the DESTINATION moved; the identity
// grammar did not.
export default function StatementDetailPage() {
  const lang = useLang();
  const [params, setParams] = useSearchParams();
  const search = params.toString();
  const refObj = useMemo(() => decodeStmtParam(params.get('stmt')), [params]);
  const { range, setRange, handleZoom, handleZoomReset } = usePageZoomRange(DEFAULT_RANGE_PRESET);
  const { from, to } = useMemo(() => timeRangeToNs(range), [range]);

  // Compare toggle rides the URL (house rule §4): ?stmtcmp=1,
  // replace:true, foreign params preserved.
  const compare = params.get('stmtcmp') === '1';
  // v0.10.331 — alarm kuralı modalı; yalnız yazma rolü görür (viewer salt-okur).
  const { user } = useAuth();
  const canEditRules = user?.role === 'admin' || user?.role === 'editor';
  const [alertOpen, setAlertOpen] = useState(false);
  const setCompare = (v: boolean) => setParams(prev => {
    const next = new URLSearchParams(prev);
    if (v) next.set('stmtcmp', '1'); else next.delete('stmtcmp');
    return next;
  }, { replace: true });

  // `null` = sorma. Hook'un kendi sözleşmesi bu (params !== null →
  // enabled); geçersiz bir deep-link'te boş hash ile istek atmak,
  // backend'e kesin 400 olan bir soruyu sordurmak olurdu.
  const detailQ = useDBStmtDetail(refObj ? {
    hash: refObj.hash,
    ...(refObj.system ? { system: refObj.system } : {}),
    from, to,
    ...(compare ? { compare: 'prior' as const } : {}),
  } : null);
  const detail: DBStmtDetail | null | undefined =
    !refObj ? null : detailQ.isPending ? undefined : detailQ.isError ? null : detailQ.data;

  const unread = failedParts(detail?.failed, { prior: t('unread.prior', lang), baseline: t('unread.baseline', lang) }, detailQ.refetch, lang);

  if (!refObj) {
    return (
      <>
        <Topbar title={t('page.statement', lang)} />
        <PageShell>
          <Empty icon="⚠" title={t('stmtD.noRef', lang)}>
            {t('stmtD.noRefA', lang)} <code>stmt</code> {t('stmtD.noRefB', lang)}
            {' '}<Link to={backHref('/databases', search)}>{t('stmtD.backDb', lang)}</Link>
          </Empty>
        </PageShell>
      </>
    );
  }

  const dbSystem = detail?.summary?.dbSystem || '';
  const dbName = detail?.summary?.dbName || '';

  return (
    <>
      <Topbar title={t('page.statement', lang)} range={range} onRangeChange={setRange} />
      <PageShell>
        {/* Geri/kırıntı linkleri pencereyi ve env'i TAŞIR (v0.9.1320
            kuralı): bir geri linkinin bağlamı değiştirmesi, geri linki
            olmaktan çıkması demek. */}
        <div style={{ fontSize: 11.5, color: 'var(--text3)', marginBottom: 8 }}>
          <Link to={backHref('/databases', search)}>{t('nav.databases', lang)}</Link>
          {' › '}
          {/* v0.10.1525 (operatör) — "Top statements" değil: liste eşiksiz, sayfalı. */}
          <Link to={backHref('/databases/slow-queries', search)}>{t('stmt.allStatements', lang)}</Link>
          {' › '}{t('stmtD.crumb', lang)}
        </div>

        <div style={{
          display: 'flex', alignItems: 'center', gap: 8,
          flexWrap: 'wrap', marginBottom: 12,
        }}>
          <span className="badge b-gray mono" style={{ fontSize: 10 }}>{dbSystem || 'db'}</span>
          {dbName && dbName !== 'default' && (
            <span className="badge b-info mono" style={{ fontSize: 10 }}
              title={t('stmtD.dbNameTip', lang)}>
              {dbName}
            </span>
          )}
          <span style={{ fontSize: 15, fontWeight: 600 }}>{t('stmtD.title', lang)}</span>
          <span className="mono" style={{ fontSize: 10, color: 'var(--text3)' }}
            title={tf('stmtD.hashTip', lang, { hash: refObj.hash })}>
            #{stmtShortId(refObj.hash)}
          </span>
          {/* 2026-12-31 — sağ grup kardeş detay sayfalarıyla aynı sırada: Alarm oluştur, sonra
              trace düğmeleri; Trace'ler en sağda. */}
          <div className="stmt-pivots">
            {/* v0.10.331 — bu ifade için hedefli alarm kuralı (editör/admin).
                v0.10.516 (operatör: "Alarm oluştur yazısı çok küçük") — xs → sm. */}
            {canEditRules && (
              <Button variant="secondary" size="sm" onClick={() => setAlertOpen(true)}
                title={t('stmtD.alarmTip', lang)}>
                {t('stmtD.alarm', lang)}
              </Button>
            )}
            {/* v0.10.1093 — sınıfın tüm trace'leri (operatör: "traces alanı
                yok"). Kimlik URL'den; detail yüklenirken de tıklanabilir.
                v0.10.1530 (operatör: "sağ üst köşede Alarm oluştur'da buton
                olarak gözüksün") — başlık satırında, düğme olarak, sağa yaslı. */}
            <StmtTracesPivotRow hash={refObj.hash} system={refObj.system || undefined}
              range={range} callers={detail?.callers} errors={detail?.summary?.errors} />
          </div>
        </div>

        <StmtText
          statement={detail?.statement || ''}
          sample={detail?.summary?.sampleStatement || ''} />
        {alertOpen && (
          <StatementAlertModal open onClose={() => setAlertOpen(false)}
            target={{ kind: 'db_statement', dbSystem: dbSystem || refObj.system || '', dbName: dbName === 'default' ? '' : dbName, stmtHash: refObj.hash, sample: (detail?.statement || detail?.summary?.sampleStatement || '').slice(0, 300) }} />
        )}

        {/* Kıyas özet karolarını, trendi ve çağıranları birlikte etkiler: üçünün de üstünde. */}
        <div className="row row-end">
          <label style={{
            fontSize: 11, display: 'flex', alignItems: 'center', gap: 4,
            cursor: 'pointer', whiteSpace: 'nowrap',
          }}
            title={t('stmtD.compareTip', lang)}>
            <input type="checkbox" checked={compare}
              onChange={e => setCompare(e.target.checked)} />
            {t('stmtD.vsPrior', lang)}
          </label>
        </div>

        {detail === undefined && <Spinner />}
        {detail === null && (
          <Empty icon="⚠" title={t('ep.detailFailed', lang)}>
            {t('stmtD.failedBody', lang)}
            {' '}<Link to={backHref('/databases/slow-queries', search)}>{t('stmtD.backCatalog', lang)}</Link>
          </Empty>
        )}

        {detail && (
          <>
            {unread && <QueryErrorInline {...unread} />}
            <StmtSummarySection detail={detail} compare={compare} />
            {/* v0.10.1058 — standart zaman grafiği; brush sayfanın
                ?range='ini yazar (URL tek doğruluk kaynağı). */}
            <StmtTrendSection detail={detail} compare={compare}
              onZoom={handleZoom} onZoomReset={handleZoomReset} />
            <StmtCallersSection detail={detail} compare={compare} range={range} />
            <StmtExemplarsSection detail={detail} range={range} />
          </>
        )}
      </PageShell>
    </>
  );
}
