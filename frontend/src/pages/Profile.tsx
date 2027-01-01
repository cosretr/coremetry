import { Suspense, useEffect, useMemo, useState } from 'react';
import { uiRich } from '@/lib/i18nRich';
import { useNavigate, useSearchParams } from 'react-router';
import { Topbar } from '@/components/Topbar';
import { Spinner, Empty } from '@/components/Spinner';
import { FlameGraph } from '@/components/FlameGraph';
import { FlameDiff } from '@/components/FlameDiff';
import { MethodHotspots } from '@/components/MethodHotspots';
import { BreakdownBar } from '@/components/KindBadge';
import { CopyButton } from '@/components/CopyButton';
import { AIExplainButton } from '@/components/ai/AIExplainButton';
import { IconSparkles } from '@/components/icons';
import { Button } from '@/components/ui/Button';
import { useDataTable, DataTableHead, DataTableColgroup, DataTableCell, DataTableState, type ColumnDef, type DataTableStateProps } from '@/components/ui/DataTable';
import { api } from '@/lib/api';
import { raceGuard } from '@/lib/raceGuard';
import { tsLong, fmtNum, fmtFixed, fmtMs } from '@/lib/utils';
import { diffFlame } from '@/lib/flameDiff';
import type { ProfileDetail, ProfileRow } from '@/lib/types';
import { PageShell } from '@/components/coremetry/PageShell';
import { useT, uiT } from '@/lib/i18n';

// /profile renders one profile's flamegraph by default. When
// the URL carries `?baseline=<id>` we fetch a second profile,
// diff it against the current one frame-by-frame, and render
// the FlameDiff overlay (frames coloured by % change between
// baseline and current). Datadog Continuous Profiling and
// pprof's `pprof -base` both shipped this view as the
// canonical "did the regression I'm investigating land in
// this function?" tool — single biggest profiler navigation
// shortcut after the basic flame.

// v0.9.877 (tutarlılık denetimi MT11) — elle yazılmış <thead> paylaşılan
// primitife taşındı. Kolon kümesi, sıra, etiketler ve hücre içerikleri AYNEN
// korundu; kazanılan sıralama + yeniden boyutlandırma + kalıcı genişlik —
// baseline seçerken "en uzun pencere" ya da "en çok örnek" hangisi diye
// bakmak artık tek tık.
// v0.10.943 (tablo standardı dilim 3) — 11px ikincil hücreler tablo boyunda,
// hiyerarşi renkle (S3); eylem `kind: 'actions'` kolonu, `minWidth = width`
// eski sabit `trailing` genişliğinde kilitler (T8).
const BASELINE_COLS: ColumnDef<ProfileRow>[] = [
  // Zaman mono ve SOLA hizalı kalıyor (numeric:true başlığı sağa iterdi).
  { id: 'when',     label: 'When',       sortValue: p => p.startTime,      width: 170, keepWidth: true, tone: () => 'muted' },
  { id: 'id',       label: 'Profile ID', sortValue: p => p.profileId,      naturalDir: 'asc', width: 180, mono: true, tone: () => 'muted' },
  { id: 'type',     label: 'Type',       sortValue: p => p.profileType,    naturalDir: 'asc', width: 95, keepWidth: true },
  { id: 'host',     label: 'Host',       sortValue: p => p.hostName ?? '', naturalDir: 'asc', flex: true, tone: () => 'muted' },
  { id: 'duration', label: 'Duration',   sortValue: p => p.durationMs,     numeric: true, width: 110 },
  { id: 'samples',  label: 'Samples',    sortValue: p => p.sampleCount,    numeric: true, width: 110 },
  { id: 'actions',  label: 'Actions',    kind: 'actions', width: 180, minWidth: 180 },
];

/** Bu sayının altında yüzdeler rastlantıdır (1 örnekte her satır %100). */
const FEW_SAMPLES = 20;

function ProfileDetailInner() {
  const tn = useT(); // v0.10.2486 dilim 2 — Topbar başlığı katalogdan
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const id = searchParams.get('id') ?? '';
  const baselineId = searchParams.get('baseline') ?? '';

  const [data, setData] = useState<ProfileDetail | null | undefined>(undefined);
  const [baseData, setBaseData] = useState<ProfileDetail | null | undefined>(undefined);
  // Picker state — datalist of recent profiles for the same
  // service. Lazy-loaded on first picker open so the page
  // doesn't fan out a /profiles request for every Profile
  // visit (only the ones where the user wants to compare).
  const [pickerOpen, setPickerOpen] = useState(false);
  // v0.10.954 — tablo standardı T12: üç hâl (undefined = okunuyor, null =
  // okunamadı, [] = yok). Eskiden `[]` hem "henüz gelmedi" hem "gerçekten
  // boş / hata" demekti ve seçici boş sonuçta sonsuza dek "Loading…" derdi.
  const [recentProfiles, setRecentProfiles] = useState<ProfileRow[] | null | undefined>(undefined);

  // v0.9.857 (UX denetimi K7) — Trace.tsx ile aynı yarış deseni; burada iki
  // kopya var (profil + baseline) ve karşılaştırma sayfası olduğu için ikisi
  // arasında hızlı geçiş normal kullanım.
  useEffect(() => {
    if (!id) return;
    setData(undefined);
    const g = raceGuard();
    api.profile(id, g.signal)
      .then(d => { if (g.ok()) setData(d); })
      .catch(() => { if (g.ok()) setData(null); });
    return g.cancel;
  }, [id]);

  useEffect(() => {
    if (!baselineId) { setBaseData(undefined); return; }
    setBaseData(undefined);
    const g = raceGuard();
    api.profile(baselineId, g.signal)
      .then(d => { if (g.ok()) setBaseData(d); })
      .catch(() => { if (g.ok()) setBaseData(null); });
    return g.cancel;
  }, [baselineId]);

  // Build the diff lazily when both flames are present. Memo
  // on the two profile IDs (treating identity-stable inputs
  // as cache key) so a flame zoom on one side doesn't
  // recompute the diff.
  const diff = useMemo(() => {
    if (!data?.flame || !baseData?.flame) return null;
    return diffFlame(data.flame, baseData.flame);
  }, [data, baseData]);

  // Picker fetch: when the operator opens the picker, fetch
  // the last 50 profiles for this service. Skips fetch once a
  // result is in — an empty result is cached for the session
  // too (the list rarely changes within a session).
  // v0.10.954 — koşul "yüklendi mi" (undefined), uzunluk değil: bağımlılık
  // `recentProfiles?.length` iken boş sonuç undefined → 0 geçişinde efekti
  // yeniden koşturup ikinci bir /profiles isteği atıyordu. undefined → [] /
  // null geçişi efekti yine koşturur ama koruma hemen döner (tek istek).
  useEffect(() => {
    if (!pickerOpen || recentProfiles !== undefined || !data) return;
    const svc = data.meta.serviceName;
    const now = Date.now() * 1_000_000;
    const since = now - 24 * 60 * 60 * 1_000_000_000; // last 24h in ns
    api.profiles({ service: svc, from: since, to: now, limit: 50 })
      .then(rows => setRecentProfiles(rows ?? []))
      .catch(() => setRecentProfiles(null));
  }, [pickerOpen, data, recentProfiles]);

  // Aday listesi: kendisiyle diff alınamaz. Filtre JSX'ten çıkıp memoya
  // taşındı — her render'da yeni bir dizi üretmek sortedRows memosunu
  // boşuna geçersiz kılıyordu.
  const baselineRows = useMemo(
    () => (recentProfiles ?? []).filter(p => p.profileId !== id),
    [recentProfiles, id],
  );
  // Varsayılan sıra sunucununkiyle birebir: ListProfiles `ORDER BY
  // start_time DESC` — bir önceki profil (en doğal baseline) en üstte kalır.
  const dt = useDataTable<ProfileRow>({
    storageKey: 'profile-baseline-picker', columns: BASELINE_COLS, rows: baselineRows,
    initialSort: { id: 'when', dir: 'desc' },
  });
  // v0.10.954 — tablo standardı T12: seçici tablosunun durumu tablonun
  // İÇİNDE, başlık durur. Boş = son 24 saatte bu profilden başka aday yok.
  const pickerState: Omit<DataTableStateProps<ProfileRow>, 'dt'> =
    recentProfiles === undefined ? { kind: 'loading' }
    : recentProfiles === null ? { kind: 'error' }
    : { kind: 'empty', message: tn('ui.g.noOtherProfileToCompare') };

  // Sayaç boş ama grafik doluysa (sayısı yazılmamış profil) "örnek yok" denmez.
  const noSamples = !!data && data.meta.sampleCount === 0 && !((data.flame?.value ?? 0) > 0);

  function setBaseline(profileId: string) {
    const next = new URLSearchParams(searchParams);
    if (profileId) next.set('baseline', profileId);
    else next.delete('baseline');
    setSearchParams(next, { replace: true });
    setPickerOpen(false);
  }

  return (
    <>
      <Topbar title={tn('page.profile')} />
      <PageShell>
        <div style={{ marginBottom: 8, display: 'flex', gap: 10, alignItems: 'center', flexWrap: 'wrap' }}>
          <Button variant="secondary" onClick={() => navigate(-1)}>{uiT('ui.m.back2')}</Button>
          {data && (
            <>
              <code style={{ fontSize: 11, color: 'var(--text2)', background: 'var(--bg2)', padding: '2px 6px', borderRadius: 4 }}>
                {data.meta.profileId}
                <CopyButton value={data.meta.profileId} title={uiT('ui.m.copyProfileId')} />
              </code>
              <span className="badge b-info">{data.meta.profileType.toUpperCase()}</span>
              <span style={{ fontSize: 12, color: 'var(--text2)' }}>{data.meta.serviceName}</span>
              <span style={{ fontSize: 12, color: 'var(--text2)' }}>
                {tsLong(data.meta.startTime)} · {data.meta.durationMs > 0 ? uiT('ui.m.sWindow', { a: fmtMs(data.meta.durationMs) }) : '—'}
              </span>
              <span style={{ fontSize: 12, color: 'var(--text3)', marginLeft: 'auto' }}>
                {fmtNum(data.meta.sampleCount)} {uiT('ui.m.samples')}
              </span>
              {data.meta.sampleCount > 0 && data.meta.sampleCount < FEW_SAMPLES && (
                <span className="badge b-warn">{uiT('ui.m.fewSamples')}</span>
              )}
            </>
          )}
        </div>
        {data && (
          /* Operatör, 2026-12-31: CoSRE'ye sor kendi satırında, ilk sırada. */
          <div style={{ marginBottom: 12, display: 'flex', gap: 10, alignItems: 'center', flexWrap: 'wrap' }}>
            <AIExplainButton subject={{ kind: 'profile', id: data.meta.profileId }} emphasis="strong"
              title={tn('ai.askCosreProfileHint')}
              label={<><IconSparkles /> <span>{tn('ai.askCosre')}</span></>} />
            {/* Compare picker — when no baseline is set we
                show "Compare with…" which opens the picker;
                with a baseline set we show the baseline ID
                + a clear button. Same UX shape as the trace
                comparison entry on /trace. */}
            {!baselineId && (
              <Button variant="secondary"
                onClick={() => {
                  // v0.10.954 — hata sonrası yeniden açış: null → undefined;
                  // tablo "okunuyor" gösterir, efekt yeniden çeker (bayat
                  // hata satırı kalmaz).
                  if (recentProfiles === null) setRecentProfiles(undefined);
                  setPickerOpen(o => !o);
                }}>
                {pickerOpen ? uiT('ui.m.cancel') : uiT('ui.m.compareWith')}
              </Button>
            )}
            {baselineId && (
              <span style={{
                display: 'inline-flex', alignItems: 'center', gap: 6,
                fontSize: 11, color: 'var(--text2)',
                background: 'var(--bg2)',
                border: '1px solid var(--border)',
                borderRadius: 4, padding: '2px 8px',
              }}>
                {uiT('ui.m.vsBaseline2')} <code>{baselineId.slice(0, 12)}…</code>
                <Button variant="ghost" size="sm" onClick={() => setBaseline('')}
                  title={uiT('ui.m.clearBaseline')}>✕</Button>
              </span>
            )}
          </div>
        )}

        {/* Picker — datalist of recent profiles for the same
            service. Disabled when baseline already set. The
            entries are sorted by time desc so the previous
            profile (the most natural baseline) is on top. */}
        {pickerOpen && data && (
          <div style={{
            marginBottom: 12, padding: 12,
            background: 'var(--bg1)',
            border: '1px solid var(--border)',
            borderRadius: 8,
          }}>
            <div style={{ fontSize: 12, color: 'var(--text2)', marginBottom: 8 }}>
              {uiRich('ui.m.pickBaselineOf', { a: <b key="s" style={{ color: 'var(--text)' }}>{data.meta.serviceName}</b> })}
            </div>
            <div className="table-wrap">
              <table {...dt.tableProps}>
                <DataTableColgroup dt={dt} />
                <DataTableHead dt={dt} />
                <tbody>
                  {dt.sortedRows.length === 0 ? <DataTableState dt={dt} {...pickerState} /> : dt.sortedRows.map(p => (
                    <tr key={p.profileId}>
                      <DataTableCell dt={dt} col="when" row={p} value={tsLong(p.startTime)} className="mono" />
                      <DataTableCell dt={dt} col="id" row={p} value={`${p.profileId.slice(0, 16)}…`} title={p.profileId} />
                      <DataTableCell dt={dt} col="type" row={p}><span className="badge b-info">{p.profileType.toUpperCase()}</span></DataTableCell>
                      <DataTableCell dt={dt} col="host" row={p} value={p.hostName} />
                      <DataTableCell dt={dt} col="duration" row={p} value={fmtMs(p.durationMs)} />
                      <DataTableCell dt={dt} col="samples" row={p} value={fmtNum(p.sampleCount)} />
                      <DataTableCell dt={dt} col="actions" row={p}>
                        <Button variant="secondary" size="sm"
                          onClick={() => setBaseline(p.profileId)}>
                          {uiT('ui.m.useAsBaseline')}
                        </Button>
                      </DataTableCell>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>
        )}

        {!id && <Empty icon="⚠" title={uiT('ui.m.missingProfileId')} />}
        {id && data === undefined && <Spinner />}
        {id && data === null && <Empty icon="⚠" title={uiT('ui.m.profileNotFoundOrFailedTo')} />}

        {data && noSamples && <p className="cell-warn" style={{ margin: '0 0 10px' }}>{uiT('ui.m.noSamplesInProfile')}</p>}

        {/* Render path:
              • baseline set + both fetched + diff built → FlameDiff
              • baseline set, but baseline still loading → spinner
              • no baseline → regular FlameGraph
            Errors on the baseline side fall back to the
            single-profile flame so the operator at least sees
            the current profile. */}
        {data && data.flame && baselineId && baseData === undefined && <Spinner />}
        {data && data.flame && baselineId && baseData && diff && <FlameDiff root={diff} />}
        {data && data.flame && baselineId && baseData === null && (
          <>
            <div style={{
              fontSize: 12, color: 'var(--err)',
              padding: '8px 12px', marginBottom: 10,
              background: 'var(--bg1)', border: '1px solid var(--border)',
              borderRadius: 6,
            }}>
              {uiT('ui.m.baselineProfileFailedToLoadShowing')}
            </div>
            <FlameGraph root={data.flame} unit={data.unit} />
          </>
        )}
        {/* Breakdown bar — top-line "where did time go" across
            kinds (CPU / Lock / IO / Sleep / GC) for the single
            profile. Renders above the flame so the operator
            sees the suspension story before scanning frames. */}
        {data && data.flame && !baselineId && data.breakdown && (
          <BreakdownBar b={data.breakdown} />
        )}

        {data && data.flame && !baselineId && <FlameGraph root={data.flame} unit={data.unit} />}

        {/* Method Hotspots — Dynatrace-style "which functions
            are heaviest" tabular view aggregated across the
            whole flame. Hidden in baseline-compare mode (diff
            view is the comparison surface there). */}
        {data && data.flame && !baselineId && <MethodHotspots root={data.flame} unit={data.unit} />}
      </PageShell>
    </>
  );
}

export default function ProfilePage() {
  return (
    <Suspense fallback={<Spinner />}>
      <ProfileDetailInner />
    </Suspense>
  );
}
