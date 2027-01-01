import { useEffect, useMemo } from 'react';
import { dbFilterRoot } from '@/lib/pivotHref';
import { spanChartHref } from '@/pages/explore/spanChartHref';
import { DEFAULT_RANGE_PRESET } from '@/lib/useUrlRange';
import { Link, useSearchParams } from 'react-router';
import { navHref } from '@/lib/navHref';
import { useQuery } from '@tanstack/react-query';
import { Topbar } from '@/components/Topbar';
import { Spinner, Empty } from '@/components/Spinner';
import { api } from '@/lib/api';
import { useSecondTrend } from '@/lib/secondTrend';
import { useUrlEnv } from '@/lib/useUrlEnv';
import { usePageZoomRange } from '@/lib/chart/usePageZoomRange';
import { timeRangeToNs } from '@/lib/utils';
import { stmtDetailHref } from '@/pages/slowqueries/stmtParam';
import { useStmtParamRedirect } from '@/pages/slowqueries/useStmtParamRedirect';
import { parseDatabasePageRef, DATABASE_ERRORS_ANCHOR } from '@/pages/databases/databaseParam';
import {
  DatabaseIdentityHeader, DatabaseSignalStrip, DatabaseTrendCards,
  DatabaseCallersSection, DatabaseStatementsSection, DatabaseEnginePanels,
} from '@/pages/databases/detailSections';
import { DB_STMT_LENS_SERVER_SORT, type DbStmtLens } from '@/pages/databases/detailSections';
import { DatabaseProblemsSection } from '@/pages/databases/DatabaseProblemsSection';
import { urlSpec, zParam, z, useUrlParams } from '@/lib/urlSchema';
import { DatabaseErrorsSection } from '@/pages/databases/DatabaseErrorsSection';
import type { DBDetail, SlowQueryRow } from '@/lib/types';
import { PageShell } from '@/components/coremetry/PageShell';
import { useLang, useT } from '@/lib/i18n';
import { failedParts, isUnread } from '@/lib/unreadParts';
import { readErrorMessage } from '@/lib/readError';
import { QueryErrorInline } from '@/components/QueryError';

// 2026-12-18 (Databases tur 2, madde 4) — ifade kartının merceği URL'de
// (?stmtLens=errors|p99; varsayılan "total" yazılmaz): paylaşılan bağlantı
// aynı görünümü açar.
const DB_DETAIL_URL_SPEC = urlSpec({
  stmtLens: zParam<DbStmtLens>(z.enum(['total', 'errors', 'p99']), 'total'),
});

// /database — the full-page database detail (v0.9.840).
//
// WHY A PAGE. The /databases row used to expand into an inline drawer
// squeezed under the table, which is where the caller table, the
// wait/lock strip, the engine panel AND the statement list all had to
// share one 12px-padded cell. Operator's call, same as /endpoint the
// version before: the row click navigates.
//
// NO NEW BACKEND. Every read here already existed behind the drawer:
// /api/databases/detail (the v0.9.821 identity TRIPLE), /trends, the
// four engine panels and /slow-queries. The trends read is the
// page-wide one the table also issues — same params, so React Query
// serves this page from the same cache entry rather than adding a
// per-row parameter to a shared endpoint.
// v0.10.1095 — o son cümle ARTIK GEÇERSİZ: grafikler kendi ucundan
// (/api/databases/detail/trend, ≤ 3 sa → 1 dk kova). Paylaşılan uç
// tablonun 5 dk rozet ızgarasına bağlı kaldığı için parametre eklenmedi;
// yeni uç kimlik üçlüsüyle PK önekinde süzer.
//
// NO WAITS & LOCKS (v0.9.846, operator's call; v0.9.852'de TAMAMEN
// SÖKÜLDÜ). The wait/lock strip read /api/databases/waitlock, which is
// fed by the OpenTelemetry database receivers' engine metric families —
// and this install does not ingest them. The panel therefore had exactly
// two states, both content-free: an empty strip, or a paragraph
// explaining that the engine has no such metric family. A cell that can
// only ever explain its own emptiness is worth less than the table that
// took its place. v0.9.846'da bileşen, "DetailDrawer hâlâ mount ediyor"
// gerekçesiyle bırakılmıştı; o dal ÇALIŞMA ZAMANINDA ERİŞİLEMEZDİ
// (/databases artık onRowNavigate veriyor, satır tıklaması çekmece
// açmıyor; /messaging ise kind="queue"). v0.9.852: uç + chstore okuyucusu
// + tip + istemci metodu + bileşen gitti; geri dönüş git geçmişinden.
//
// IDENTITY (v0.9.821, the trap): a row is (system, instance, dbName),
// never the printed label. When dbName is empty the page says "every
// database on this instance" out loud, because the drawer's hardest-won
// lesson was that a silent scope reads as a narrow one.
//
// KABUK / GÖVDE AYRIMI (v0.9.1366). Bu dosya artık yalnız KABUK: veriyi
// çeker, `?stmt=` açılış parametresini sahiplenir, bölümleri dizer.
// Gövde `pages/databases/detailSections.tsx`te — `pages/endpoints/`
// ikizinin kardeşi. Ayrımın gerekçesi ve "çekmece + sayfa aynı anda"
// kararı o dosyanın başlığında yazılı; özeti: db tarafında çekmece
// v0.9.840'ta emekli oldu (DetailDrawer'ın `kind='db'` dalı çalışma
// zamanında erişilemez — HEAD'de yeniden ölçüldü), o yüzden ikisi aynı
// anda AÇILAMAZ; bölümler yine de kabuk hakkında hiçbir şey bilmiyor ki
// gerekirse iki ayrı kabuğa sarılabilsinler.
export default function DatabaseDetailPage() {
  const lang = useLang();
  const tn = useT(); // v0.10.2486 dilim 2 — Topbar başlığı katalogdan
  const [params] = useSearchParams();
  const search = params.toString();
  const refObj = useMemo(() => parseDatabasePageRef(search), [search]);
  const [env] = useUrlEnv();
  const { range, setRange, handleZoom, handleZoomReset } = usePageZoomRange(DEFAULT_RANGE_PRESET);
  const { from, to } = useMemo(() => timeRangeToNs(range), [range]);
  const xRange = useMemo(() => ({ from: from / 1e9, to: to / 1e9 }), [from, to]);

  const system = refObj?.system ?? '';
  const instance = refObj?.instance ?? '';
  const dbName = refObj?.dbName ?? '';

  const detailQ = useQuery({
    queryKey: ['database-detail', system, instance, dbName, from, to],
    queryFn: () => api.databaseDetail(system, instance, dbName, from, to),
    enabled: !!refObj,
    staleTime: 30_000,
  });

  // v0.10.1095 — üç grafik artık TEK veritabanının trend ucundan
  // (/api/databases/detail/trend): ≤ 3 sa pencerede 1 dk kova
  // (db_summary_1m), üstünde 5 dk. Eskiden filo geneli /api/databases/trends
  // yükü çekilip bu kimliğe süzülüyordu (tablonun sıcak cache'i) — ama o uç
  // 5 dk ızgarada kalmak zorunda (tablonun rozet kuralı), 10 dakikalık bir
  // olay tek nokta oluyordu. staleTime = sunucu TTL'i (30 sn).
  const trendQ = useQuery({
    queryKey: ['database-detail-trend', system, instance, dbName, from, to],
    queryFn: ({ signal }) => api.dbDetailTrend(system, instance, dbName, from, to, signal),
    enabled: !!refObj,
    staleTime: 30_000,
  });

  // ≤ 10 dk: istek ve hata çizgisi 1 saniyelik (lib/secondTrend.ts); boşsa üstteki seri kalır.
  const seconds = useSecondTrend(refObj ? { kind: 'db', system, instance, dbName } : null, from, to);

  const [{ stmtLens }, setDetailParams] = useUrlParams(DB_DETAIL_URL_SPEC);
  const stmtsQ = useQuery({
    queryKey: ['database-statements', system, dbName, from, to],
    queryFn: () => api.slowQueries({
      from, to,
      db_system: system || undefined,
      db_name: dbName || undefined,
      limit: 10,
    }),
    enabled: !!refObj && stmtLens === 'total',
    staleTime: 30_000,
  });
  // 2026-12-18 (tur 2, madde 4) — Hata / P99 merceği: AYNI ön-toplam okuması
  // (db_statement_summary_5m, /api/databases/statements) sunucuda o anahtara
  // göre sıralı ilk 10. Yeni ham span okuması yok; yalnız mercek seçilince.
  const lensQ = useQuery({
    queryKey: ['database-statements-lens', system, dbName, from, to, stmtLens],
    queryFn: () => api.dbStatements({
      from, to,
      db_system: system || undefined,
      db_name: dbName || undefined,
      limit: 10,
      sort: stmtLens === 'total' ? undefined : DB_STMT_LENS_SERVER_SORT[stmtLens],
      dir: 'desc',
    }),
    enabled: !!refObj && stmtLens !== 'total',
    staleTime: 30_000,
  });
  const stmtRead = stmtLens === 'total'
    ? { rows: stmtsQ.data, pending: stmtsQ.isPending, error: stmtsQ.isError, err: stmtsQ.error, retry: stmtsQ.refetch }
    : { rows: lensQ.data?.rows, pending: lensQ.isPending, error: lensQ.isError, err: lensQ.error, retry: lensQ.refetch };

  // v0.10.1083 — `#db-errors` çapası (db-health Problem'inin "Hata kırılımı"
  // pivotu): hata kartı detay yükü geldikten SONRA DOM'a girer, tarayıcı
  // kendiliğinden kaydırmaz (Service.tsx #deploys emsali).
  const detailReady = detailQ.isSuccess;
  useEffect(() => {
    if (!detailReady || window.location.hash !== `#${DATABASE_ERRORS_ANCHOR}`) return;
    const raf = requestAnimationFrame(() => {
      document.getElementById(DATABASE_ERRORS_ANCHOR)?.scrollIntoView({ behavior: 'smooth', block: 'start' });
    });
    return () => cancelAnimationFrame(raf);
  }, [detailReady]);

  // Eski `?stmt=` linkleri (yer imi / paylaşılmış URL) sayfaya taşınır.
  useStmtParamRedirect(range);
  // v0.9.1374 — çekmece emekli, satır tıklaması sayfaya gidiyor.
  // 2026-12-18 (D4) — adres bölüme iner; satır gerçek link olur.
  const stmtHref = (r: SlowQueryRow): string | null =>
    (r.stmtHash ? stmtDetailHref({ hash: r.stmtHash, system: r.dbSystem }, range) : null);

  if (!refObj) {
    return (
      <>
        <Topbar title={tn('page.database')} />
        <PageShell>
          <Empty icon="⚠" title={tn('dbDetail.noRef')}>
            {tn('dbDetail.noRefBody')}
            {' '}<Link to={navHref('/databases', search)}>{tn('dbDetail.backList')} →</Link>
          </Empty>
        </PageShell>
      </>
    );
  }

  const d: DBDetail | null | undefined =
    detailQ.isPending ? undefined : detailQ.isError ? null : detailQ.data;
  const unread = failedParts(d?.failed, { prior: tn('unread.prior') }, detailQ.refetch, lang);

  return (
    <>
      <Topbar title={tn('page.database')} range={range} onRangeChange={setRange} />
      <PageShell>
        <div style={{ fontSize: 11.5, color: 'var(--text3)', marginBottom: 8 }}>
          {/* v0.9.1320 — geri/kırıntı linkleri pencereyi ve env'i TAŞIR.
              Bare bir `/databases` linki, olay penceresiyle bu sayfaya
              inen operatörü sticky pencereye düşürüyordu; bir geri
              linkinin bağlamı değiştirmesi, geri linki olmaktan çıkması
              demek (Pod.tsx:206-209, v0.9.965). */}
          <Link to={navHref('/databases', search)}>{tn('nav.databases')}</Link> › {tn('dbDetail.crumb')}
        </div>

        {/* v0.10.19 (F0.8) — adres kapsamı detay yükünden geliyor; `d`
            henüz yokken beyan da yok (ölçüm olmadan iddia olmaz). */}
        <DatabaseIdentityHeader refObj={refObj} env={env} range={range}
          physicalAddrs={d?.physicalAddrs} />

        {d === undefined && <Spinner />}
        {d === null && (
          <Empty icon="⚠" title={tn('dbDetail.failed')}>
            {readErrorMessage(detailQ.error, lang, false, true)}
            {' '}<Link to={navHref('/databases', search)}>{tn('dbDetail.backList')} →</Link>
          </Empty>
        )}

        {d && (
          <>
            {unread && <QueryErrorInline {...unread} />}
            <DatabaseSignalStrip d={d} refObj={refObj} range={range} />

            {/* Üç seri — tek veritabanının trend ucundan; başlık kova
                genişliğini söyler (1 dk / 5 dk, v0.10.1095). */}
            <DatabaseTrendCards trend={trendQ.data} seconds={seconds} pending={trendQ.isPending} xRange={xRange}
              error={isUnread(trendQ) ? readErrorMessage(trendQ.error, lang, false, true) : undefined}
              exploreHref={aggs => spanChartHref({ aggs, root: dbFilterRoot(refObj), range })}
              onZoom={handleZoom} onZoomReset={handleZoomReset} />

            <div style={{
              display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(340px, 1fr))',
              gap: 12,
            }}>
              <DatabaseCallersSection callers={d.callers ?? []} failed={d.failed?.includes('callers')} onRetry={detailQ.refetch} range={range} env={env} refObj={refObj} />

              {/* TOP STATEMENTS — v0.9.846 moved up into the grid, taking
                  the cell "Waits & locks" used to hold. The operator does
                  not ingest DB engine metrics, so the wait/lock strip had
                  no data to draw and its whole cell was a permanent
                  explanation of why it was empty. The statement list is
                  the answer the page is actually asked for, so it moves
                  next to "Who calls this": who hits this DB, and with
                  what. The ?stmt= click-through is unchanged.

                  The Service column is dropped here and NOT lost: in a
                  340px-min cell it would have starved the statement text,
                  which is the column being read. It rides in the row's
                  title alongside the sample statement. */}
              <DatabaseStatementsSection
                refObj={refObj}
                rows={stmtRead.rows}
                pending={stmtRead.pending}
                error={stmtRead.error}
                errorMessage={stmtRead.err instanceof Error ? stmtRead.err.message : undefined}
                onRetry={() => { void stmtRead.retry(); }}
                lens={stmtLens}
                onLensChange={l => setDetailParams({ stmtLens: l })}
                hrefOf={stmtHref} />
            </div>

            {/* v0.10.1019 — bu veritabanının problemleri (Dynatrace varlık
                sayfasındaki Problems kartının karşılığı). */}
            {/* v0.10.1020 — hangi hata: başarısız çağrılar hata koduna /
                exception tipine göre (Dynatrace hata analizi karşılığı). */}
            <div id={DATABASE_ERRORS_ANCHOR} style={{ marginTop: 12 }}>
              <DatabaseErrorsSection refObj={refObj} range={range} fromNs={from} toNs={to} />
            </div>

            <div style={{ marginTop: 12 }}>
              <DatabaseProblemsSection refObj={refObj} range={range} />
            </div>

            <DatabaseEnginePanels refObj={refObj} range={range}
              onZoom={handleZoom} onZoomReset={handleZoomReset} />
          </>
        )}

      </PageShell>
    </>
  );
}
