import { fmtMs, fmtPct, fmtFixed } from '@/lib/utils';
import { useEffect, useMemo, useState, FormEvent } from 'react';
import { burnWinLabel } from './slos/burnWindow'; // v0.10.794
import { Hourglass } from 'lucide-react';
import { Topbar } from '@/components/Topbar';
import { Spinner } from '@/components/Spinner';
import { ServicePicker } from '@/components/ServicePicker';
import { useAuth } from '@/components/AuthProvider';
import { IconSparkles } from '@/components/icons';
import { Button, Field, Modal, Row, SelectField, Stack, useConfirm } from '@/components/ui';
import { useSLOs, useCreateSLO, useDeleteSLO } from '@/lib/queries';
import { api } from '@/lib/api';
import { useQuery } from '@tanstack/react-query';
import { LazyMount } from '@/components/LazyMount'; // v0.10.854
import { useDataTable, DataTableHead, DataTableColgroup, DataTableCell, DataTableState, type ColumnDef, type DataTableStateProps } from '@/components/ui/DataTable';
import type { SLIType, SLORow } from '@/lib/types';
import { PageControls } from '@/components/coremetry/PageControls';
import { readState } from '@/lib/readState';
import { PageShell } from '@/components/coremetry/PageShell';
import { useT, useLang, tf, t, uiT } from '@/lib/i18n';
import { multiplier, fixed } from '@/lib/format/number'; // v0.10.2487
import { AiGeneratedMark } from '@/components/ai/AiGeneratedMark'; // wave 3 — AI içeriği etiketi
import { serverText } from '@/lib/serverText';
import { isUnread } from '@/lib/unreadParts';

// v0.6.44 — sortable columns on /slos. Forecast + 7d trend stay
// non-sortable because their values are loaded asynchronously per
// row (separate /api/slos/{id}/forecast + /burn-series fetches) so
// the SLORow object doesn't carry the numbers needed to compare.

// v0.10.945 (tablo standardı T8) — eylem kolonu `kind: 'actions'`; id/genişlik
// aynı → kayıtlı genişlikler korunur. İçteki `.cell-actions` (flex) düğmeleri
// yerinde tutar.
const SLO_ACTIONS_COL: ColumnDef<SLORow> = { id: 'actions', label: 'Actions', kind: 'actions', width: 186 };

export default function SLOsPage() {
  const lang = useLang();
  const tn = useT(); // v0.10.2486 dilim 2 — Topbar başlığı katalogdan
  const confirm = useConfirm();
  const { user } = useAuth();
  const [showNew, setShowNew] = useState(false);
  const [showAuto, setShowAuto] = useState(false);
  const isAdmin = user?.role === 'admin' || user?.role === 'editor';

  // useSLOs polls every 60s + auto-invalidates on
  // create/delete via the hook's onSuccess.
  const slosQ = useSLOs();
  const items = slosQ.isLoading ? undefined : slosQ.isError ? null : slosQ.data ?? [];
  const deleteSLO = useDeleteSLO();

  // Shared sortable + resizable table. Columns built per-render so the
  // SLI header reflects the window + the admin actions column appears
  // only for editors/admins. Numeric accessors preserve the prior
  // sort semantics; null status (no telemetry yet) sinks to the bottom.
  const windowDays = items && items.length > 0 ? items[0].windowDays : 0;
  const sloCols = useMemo<ColumnDef<SLORow>[]>(() => [
    { id: 'name',     label: 'Name',        sortValue: o => o.name?.toLowerCase() ?? '',    naturalDir: 'asc', width: 220 },
    { id: 'service',  label: 'Service',     sortValue: o => o.service?.toLowerCase() ?? '', naturalDir: 'asc', width: 150, minWidth: 116, mono: true, truncate: 'middle' },
    { id: 'target',   label: 'Target',      sortValue: o => o.target,                       naturalDir: 'desc', numeric: true, width: 96, minWidth: 84 },
    // v0.10.954 — başlık artık yükleniyor/boşken de görünür: pencere satırdan
    // okunuyor, satır yokken "SLI (0d)" yalan olurdu → yalnız "SLI".
    { id: 'sli',      label: windowDays ? uiT('ui.m.sliD', { a: windowDays }) : 'SLI', sortValue: o => o.status?.sli ?? null,  naturalDir: 'desc', numeric: true, width: 110, minWidth: 104 },
    { id: 'budget',   label: 'Budget left', sortValue: o => o.status?.budgetRemaining ?? null, naturalDir: 'desc', width: 130, minWidth: 110 },
    // v0.10.2487 — "Burn rate" jargonu (§1.4) katalogdan
    { id: 'burn',     label: tn('slo.col.burn'),   sortValue: o => o.status?.burnRate ?? null,      naturalDir: 'desc', width: 110, keepWidth: true, priority: 3 },
    { id: 'forecast', label: 'Forecast',    width: 120, keepWidth: true, priority: 4 },
    { id: 'trend',    label: '7d trend',    width: 100, keepWidth: true, priority: 4 },
    // v0.10.801 — sıra: ihlal (0) → olay yok (0.5) → sağlıklı (1); durum yoksa null.
    { id: 'status',   label: 'Status',      sortValue: o => (o.status ? (o.status.noData ? 0.5 : o.status.healthy ? 1 : 0) : null), naturalDir: 'desc', width: 110, minWidth: 92, priority: 1 },
    ...(isAdmin ? [SLO_ACTIONS_COL] : []),
  ], [windowDays, isAdmin, tn]);

  const dt = useDataTable<SLORow>({
    storageKey: 'slos',
    columns: sloCols,
    rows: items ?? [],
    initialSort: { id: 'name', dir: 'asc' },
  });
  // v0.10.954 — tablo standardı T12: yükleniyor / hata / boş tablonun
  // İÇİNDE, başlık durur. Tri-state aynı (v0.9.858: hata ≠ hiç SLO yok);
  // ↻ aynı refetch.
  const rs = readState(items);
  const tableState: Omit<DataTableStateProps<SLORow>, 'dt'> =
    rs === 'loading' ? { kind: 'loading' }
    : rs === 'error' ? { kind: 'error', error: slosQ.error, noRange: true, onRetry: () => void slosQ.refetch() }
    : {
        kind: 'empty',
        message: t(isAdmin ? 'ui.g.noSLOsDefinedCreateOne' : 'ui.g.noSLOsDefinedAskAn', lang),
        detail: isAdmin && (
          <Row gap={2}>
            <Button variant="secondary" onClick={() => setShowAuto(true)}
              title={uiT('ui.m.scanRecentTelemetryAndProposeBaseline')}>
              <IconSparkles size={13} /> {uiT('ui.m.autoCreate')}
            </Button>
            <Button variant="primary" onClick={() => setShowNew(true)}>{uiT('ui.m.newSlo')}</Button>
          </Row>
        ),
      };

  const onDelete = async (id: string, name: string) => {
    if (!await confirm({
      title: t('ui.g.deleteThisSLO', lang),
      body: <><b>{name}</b>: {t('ui.f.sloDelete', lang)}</>,
      confirmLabel: t('ui.g.deleteSLO', lang),
      danger: true,
    })) return;
    await deleteSLO.mutateAsync(id);
  };

  return (
    <>
      <Topbar title={tn('nav.slos')} />
      <PageShell>
        {/* v0.10.1319 K1 — eylemler sağ kümede, md boy (eski size="sm" +
            satır-içi marginLeft kalktı; hizayı `.pc-actions` veriyor). */}
        <PageControls sticky
          actions={isAdmin && (
            <>
              <Button variant="secondary" onClick={() => setShowAuto(true)}
                title={uiT('ui.m.scanRecentTelemetryAndProposeBaseline')}>
                <IconSparkles size={13} /> {uiT('ui.m.autoCreate')}
              </Button>
              <Button variant="primary" onClick={() => setShowNew(true)}>{uiT('ui.m.newSlo')}</Button>
            </>
          )}>
          <span style={{ color: 'var(--text2)', fontSize: 12 }}>
            {uiT('ui.m.serviceLevelObjectivesTrackAvailabilityA')}
          </span>
        </PageControls>

        {/* v0.9.858 (UX denetimi K6) — hata dalı "No SLOs defined"e
            eziliyordu: yüklenemeyen SLO listesi hiç tanımlanmamış gibi
            okunuyordu. v0.10.954 — hata satırı artık tablonun içinde. */}
        <div className="table-wrap">
          <table {...dt.tableProps}>
            <DataTableColgroup dt={dt} />
            <DataTableHead dt={dt} />
            <tbody>
              {dt.sortedRows.length === 0 ? <DataTableState dt={dt} {...tableState} /> : dt.sortedRows.map(o => (
                // v0.10.854 (scale-audit 🔴) — >100 satırda content-visibility (ev kuralı).
                <tr key={o.id} className={dt.sortedRows.length > 100 ? 'cv-row' : undefined}>
                  <DataTableCell dt={dt} col="name" row={o}>
                    <div style={{ fontWeight: 600 }}>{o.name}</div>
                    <div style={{ fontSize: 11, color: 'var(--text3)' }}>
                      {o.sliType === 'latency'
                        ? uiT('ui.m.latencyMs', { a: o.thresholdMs })
                        : uiT('ui.m.availability')}
                      {o.operation && <> · op=<code>{o.operation}</code></>}
                    </div>
                  </DataTableCell>
                  <DataTableCell dt={dt} col="service" row={o} value={o.service} />
                  <DataTableCell dt={dt} col="target" row={o} value={fmtPct(o.target * 100, 2)} />
                  <DataTableCell dt={dt} col="sli" row={o} title={serverText(o.status?.hint, o.status?.hintMsg, lang)}>
                    {/* v0.10.801 — olaysız pencere %100 değil "—"; ipucu varsa ⚠ (title). */}
                    {o.status && !o.status.noData ? fmtPct(o.status.sli * 100, 3) : '—'}
                    {o.status?.hint && !o.status.noData && <span className="badge b-warn" style={{ marginLeft: 6, fontSize: 10 }}>{t('ui.t.definition', lang)}</span>}
                  </DataTableCell>
                  <DataTableCell dt={dt} col="budget" row={o} className="mono">
                    {o.status && !o.status.noData ? <BudgetBar value={o.status.budgetRemaining} /> : '—'}
                  </DataTableCell>
                  <DataTableCell dt={dt} col="burn" row={o} className="mono">
                    {o.status && !o.status.noData ? <BurnBadge rate={o.status.burnRate} /> : '—'}
                  </DataTableCell>
                  {/* v0.10.854 (scale-audit 🔴) — satır başına iki istek yalnız GÖRÜNÜR
                      satırda (LazyMount); autocreate ≤200 SLO × 2 = 400 istek/yükleme idi. */}
                  <DataTableCell dt={dt} col="forecast" row={o}>
                    <LazyMount compact minHeight={18}><ForecastChip sloId={o.id} /></LazyMount>
                  </DataTableCell>
                  <DataTableCell dt={dt} col="trend" row={o}>
                    <LazyMount compact minHeight={18}><BurnSparkline sloId={o.id} /></LazyMount>
                  </DataTableCell>
                  <DataTableCell dt={dt} col="status" row={o}>
                    {/* v0.10.801 — Honeycomb "No Events": olaysız SLO ne sağlıklı ne ihlal. */}
                    {o.status?.noData
                      ? <span className="badge b-gray" title={serverText(o.status.hint, o.status.hintMsg, lang)}>{t('ui.t.noEvents', lang)}</span>
                      // Durumu okunamayan SLO "ihlal" değildir.
                      // i18n-exempt: kod (koşullu ifade), kullanıcı metni değil
                      : !o.status ? (o.statusFailed ? <span className="badge b-gray" title={t('unread.statusFailed', lang)}>{t('unread.value', lang)}</span> : '—')
                      : o.status.healthy
                        // v0.10.929 (K5) — sağlıklı SLO nötr; renk yalnız Breached'te.
                        ? <span className="badge b-gray">{uiT('ui.m.healthy')}</span>
                        : <span className="badge b-err">{uiT('ui.m.breached')}</span>}
                  </DataTableCell>
                  {isAdmin && (
                    <DataTableCell dt={dt} col="actions" row={o}><div className="cell-actions">
                      <BurnExplainButton sloId={o.id} />
                      <Button variant="ghost-danger" size="sm" loading={deleteSLO.isPending}
                        onClick={() => void onDelete(o.id, o.name)}>{uiT('ui.m.delete')}</Button>
                    </div>
                    </DataTableCell>
                  )}
                </tr>
              ))}
            </tbody>
          </table>
        </div>

        {showNew && isAdmin && (
          <NewSLOModal
            onClose={() => setShowNew(false)}
            onCreated={() => setShowNew(false)} />
        )}
        {showAuto && isAdmin && (
          <AutoSLOModal onClose={() => setShowAuto(false)} onCreated={() => {
            setShowAuto(false);
            slosQ.refetch();
          }} />
        )}
      </PageShell>
    </>
  );
}

// v0.10.945 (tablo standardı T1) — öneri önizlemesi kayıt listesi (servis
// başına iki satır, sunucu varsayılanı 30 servis): useDataTable, initialSort
// yok (sunucunun trafik sırası). Hedef ve taban birimi satıra göre değişir
// (ms / %), sıralanmaz; sayılar arayüz fontunda (S2), gerekçe renkle (S3).
type AutoSuggestion = Awaited<ReturnType<typeof api.autocreateSLOs>>['suggestions'][number];
// v0.10.945 — kolonlar sabit + minWidth tabanlı (Rollouts v0.10.205 emsali):
// flex kolonun minWidth'i fit'te yalnız pay ayırır, taban DEĞİL; dar ekranda
// tabanlar kabı aşınca .table-wrap yatay kaydırır, değerler okunur kalır.
// Genişlik toplamı 720 ≤ masaüstü kabı (~724) → fit null, masaüstü aynı.
// Gerekçe serbest metin: dokunmatikte ipucu yok, kırpılmaz sarar (T11);
// hedef/taban kırpılırsa `truncate: 'end'` tam değeri title'a koyar.
const AUTO_COLS: ColumnDef<AutoSuggestion>[] = [
  { id: 'service',  label: 'Service',            sortValue: p => p.service, naturalDir: 'asc', width: 160, minWidth: 120, mono: true },
  { id: 'sli',      label: 'SLI',                sortValue: p => p.sliType, naturalDir: 'asc', width: 100, minWidth: 96 },
  { id: 'target',   label: 'Target / Threshold', numeric: true, width: 150, minWidth: 150, truncate: 'end' },
  { id: 'baseline', label: 'Baseline',           numeric: true, width: 100, minWidth: 96, truncate: 'end', tone: () => 'faint' },
  { id: 'reason',   label: 'Reason',             width: 210, minWidth: 180, truncate: 'wrap', tone: () => 'muted' },
];

// AutoSLOModal (v0.5.147) walks the operator through dry-run →
// review → commit. Two phases: dry-run lists every (service,
// sliType) pair the autocreate pass proposes with a measured
// baseline + a generated target. Commit re-POSTs with no
// dry_run flag and bulk-writes the non-skipped suggestions.
function AutoSLOModal({ onClose, onCreated }: { onClose: () => void; onCreated: () => void }) {
  const lang = useLang();
  const [running, setRunning] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [preview, setPreview] = useState<Awaited<ReturnType<typeof api.autocreateSLOs>>['suggestions'] | null>(null);
  useEffect(() => {
    setRunning(true);
    api.autocreateSLOs(true)
      .then(d => setPreview(d.suggestions ?? []))
      .catch(e => setError(e instanceof Error ? e.message : String(e)))
      .finally(() => setRunning(false));
  }, []);
  const commit = async () => {
    setRunning(true); setError(null);
    try {
      await api.autocreateSLOs(false);
      onCreated();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setRunning(false);
    }
  };
  const proposed = useMemo(() => (preview ? preview.filter(p => !p.skipped) : []), [preview]);
  const skipped = preview ? preview.filter(p => p.skipped) : [];
  const autoDt = useDataTable<AutoSuggestion>({ storageKey: 'slo-autocreate-preview', columns: AUTO_COLS, rows: proposed });
  // v0.10.954 — tablo standardı T12: önizleme okumasının yükleniyor / hata /
  // boş durumu tablonun İÇİNDE, başlık durur (hata = sunucunun metni).
  // Oluşturma (commit) bir eylem: onun spinner'ı ve hata satırı yukarıda kalır.
  const autoState: Omit<DataTableStateProps<AutoSuggestion>, 'dt'> =
    preview === null ? (error !== null ? { kind: 'error', message: tf('ui.g.suggestionsCouldNotBeRead', lang, { a: error }) } : { kind: 'loading' })
    : { kind: 'empty', message: t('ui.g.noSLOToSuggestEither', lang) };
  return (
    <div role="dialog" style={{
      position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.4)',
      display: 'grid', placeItems: 'center', zIndex: 'var(--z-modal)',
    }}>
      <div style={{
        background: 'var(--bg1)', border: '1px solid var(--border)',
        borderRadius: 8, padding: 16, maxWidth: 760, width: '90%',
        maxHeight: '80vh', overflowY: 'auto',
      }}>
        <div style={{ display: 'flex', alignItems: 'baseline', marginBottom: 8 }}>
          <span style={{ fontSize: 14, fontWeight: 700, display: 'inline-flex', alignItems: 'center', gap: 6 }}>
            <IconSparkles size={14} /> {uiT('ui.m.autoCreateSlos')}
          </span>
          <span style={{ marginLeft: 'auto', fontSize: 11, color: 'var(--text3)' }}>
            {uiT('ui.m.baselineWindowLast7Days')}
          </span>
        </div>
        <div style={{ fontSize: 12, color: 'var(--text2)', marginBottom: 10, lineHeight: 1.5 }}>
          {uiT('ui.m.scansTheTopServicesByRecent')}
        </div>
        {running && preview !== null && <Spinner />}
        {error && preview !== null && (
          <div style={{ color: 'var(--err)', fontSize: 12, marginBottom: 8 }}>{error}</div>
        )}
        <div className="table-wrap is-scroll" style={{ maxHeight: '50vh' }}>
          {/* v0.10.930 — is-scroll: kap kayar ve başlık yapışkan kalır; eskiden
              satırlar 50vh'de kaydırma çubuğu olmadan kesiliyordu. */}
          <table {...autoDt.tableProps}>
            <DataTableColgroup dt={autoDt} />
            <DataTableHead dt={autoDt} />
            <tbody>
              {autoDt.sortedRows.length === 0 ? <DataTableState dt={autoDt} {...autoState} /> : autoDt.sortedRows.map(p => (
                <tr key={`${p.service}|${p.sliType}`}>
                  <DataTableCell dt={autoDt} col="service" row={p} value={p.service} />
                  <DataTableCell dt={autoDt} col="sli" row={p} value={p.sliType} />
                  <DataTableCell dt={autoDt} col="target" row={p} value={p.sliType === 'latency'
                    ? `≤ ${fmtMs(p.thresholdMs)} @ ${fmtPct(p.target * 100, 1)}`
                    : fmtPct(p.target * 100, 2)} />
                  <DataTableCell dt={autoDt} col="baseline" row={p} value={p.sliType === 'latency'
                    ? fmtMs(p.baselineMs)
                    : fmtPct((p.baselineSli ?? 0) * 100, 3)} />
                  <DataTableCell dt={autoDt} col="reason" row={p} value={p.reason} />
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {preview && skipped.length > 0 && (
          <div style={{ marginTop: 10, fontSize: 11, color: 'var(--text3)' }}>
            {uiT('ui.m.slosSkipped', { n: skipped.length })}
          </div>
        )}
        <div style={{ marginTop: 12, display: 'flex', gap: 8 }}>
          <Button variant="secondary" size="sm" onClick={onClose}>{uiT('ui.m.cancel')}</Button>
          <Button variant="primary" size="sm"
            disabled={running || !preview || proposed.length === 0}
            onClick={commit}
            style={{ marginLeft: 'auto' }}
            title={uiT('ui.m.createTheSlosListedAboveExisting')}>
            {uiT('ui.m.createSlos', { n: proposed.length })}
          </Button>
        </div>
      </div>
    </div>
  );
}

function BudgetBar({ value }: { value: number }) {
  const pct = Math.max(0, Math.min(1, value)) * 100;
  // v0.10.929 (K5) — rahat bütçe nötr (--text3); eşikler aynı.
  const color = pct > 50 ? 'var(--text3)' : pct > 20 ? 'var(--warn)' : 'var(--err)';
  return (
    <div title={uiT('ui.m.ofErrorBudgetRemaining', { a: fmtPct(pct, 1) })} style={{
      display: 'inline-block', width: 100, height: 10, position: 'relative',
      background: 'var(--bg)', border: '1px solid var(--border)', borderRadius: 3,
      verticalAlign: 'middle',
    }}>
      <div style={{
        position: 'absolute', left: 0, top: 0, bottom: 0, width: `${pct}%`,
        background: color, borderRadius: 2,
      }} />
    </div>
  );
}

function BurnBadge({ rate }: { rate: number }) {
  const lang = useLang();
  if (!isFinite(rate)) return <span style={{ color: 'var(--text3)' }}>—</span>;
  // v0.10.929 (K5) — normal yanma (≤1×) nötr.
  const cls = rate > 2 ? 'b-err' : rate > 1 ? 'b-warn' : 'b-gray';
  // v0.10.2487 (dilim 3, §1.4) — "burn 1.23×" yerine çarpan + düz ipucu.
  const x = multiplier(rate, lang, 2);
  return <span className={`badge ${cls}`} title={tf('slo.burn.title', lang, { x })}>{x}</span>;
}

// v0.6.30 — forecast chip. Reads /api/slos/{id}/forecast lazily
// per row (server-cached 60s collapses parallel requests across
// rows). Three visual states:
//   • Safe — burn rate ≤ 1, budget grows back. Quiet "OK" pill.
//   • Soft warn — burn rate > 1 but exhaust > 24h away. Amber.
//   • Hard alert — exhaust ≤ 24h OR budget already 0. Red.
// Tooltip carries the projected hours so the operator can pick
// "12h" out of the amber chip's "soon" qualitative read.
function ForecastChip({ sloId }: { sloId: string }) {
  const lang = useLang();
  // v0.10.854 — ham useEffect → useQuery: dedup + staleTime (sunucu TTL 60 s) + sıralamada iptal.
  const forecastQ = useQuery({
    queryKey: ['slo-forecast', sloId],
    queryFn: () => api.sloForecast(sloId),
    staleTime: 60_000,
    // v0.10.873 (inceleme) — LazyMount bir kez mount olunca kalıyor: odak
    // dönüşünde >60 s bayat N×2 çip aynı anda refetch ederdi (global
    // refetchOnWindowFocus). Sekme dönüşü bu çipleri tazelemez; retry yok.
    refetchOnWindowFocus: false,
    retry: false,
  });
  const data = forecastQ.data;
  if (isUnread(forecastQ)) return <span className="cell-warn">{t('trio.e.error', lang)}</span>;
  if (!data) return <span style={{ color: 'var(--text3)' }}>…</span>;
  if (data.safeBurn) {
    // v0.10.929 (K5) — güvenli yanma normal hâl: "OK" nötr rozet.
    return (
      <span className="badge b-gray"
        title={tf('slo.fc.safe', lang, { x: multiplier(data.burnRate, lang, 2) })}>
        OK
      </span>
    );
  }
  const cls = data.willBreachWithin24h ? 'b-err' : 'b-warn';
  const label = fmtHoursToExhaust(data.hoursToExhaust);
  return (
    <span className={`badge ${cls}`}
      title={tf('slo.fc.exhaust', lang, { x: multiplier(data.burnRate, lang, 2), h: fixed(data.hoursToExhaust, 1, lang) })}>
      <Hourglass size={11} strokeWidth={1.75} /> {label}
    </span>
  );
}

function fmtHoursToExhaust(h: number): string {
  if (h <= 0) return uiT('ui.m.breached');
  if (h < 1) return `<${fmtMs(3_600_000)}`;
  if (h < 24) return fmtMs(Math.round(h) * 3_600_000);
  const days = h / 24;
  return fmtMs((days < 7 ? Math.round(days * 10) / 10 : Math.round(days)) * 86_400_000);
}

function NewSLOModal({ onClose, onCreated }: {
  onClose: () => void; onCreated: () => void;
}) {
  const [name, setName] = useState('');
  const [service, setService] = useState('');
  const [sliType, setSliType] = useState<SLIType>('availability');
  const [target, setTarget] = useState('99.0');
  const [windowDays, setWindowDays] = useState('30');
  const [thresholdMs, setThresholdMs] = useState('500');
  const [operation, setOperation] = useState('');
  const [error, setError] = useState<string | null>(null);

  // useCreateSLO handles busy state via isPending and
  // auto-invalidates the SLOs list on success — no manual
  // refresh() in the parent.
  const createSLO = useCreateSLO();
  const busy = createSLO.isPending;

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);
    try {
      await createSLO.mutateAsync({
        name, service, sliType,
        target: parseFloat(target) / 100,
        windowDays: parseInt(windowDays || '30'),
        thresholdMs: sliType === 'latency' ? parseFloat(thresholdMs) : 0,
        operation,
      });
      onCreated();
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      try { setError(JSON.parse(msg.replace(/^HTTP \d+:\s*/, ''))?.error ?? msg); }
      catch { setError(msg); }
    }
  };

  return (
    <Modal
      open={true}
      onClose={onClose}
      title={uiT('ui.m.newSlo2')}
      size="md"
      initialFocus="input[name=name]"
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>{uiT('ui.m.cancel')}</Button>
          <Button variant="primary" type="submit" form="new-slo-form" loading={busy}>{uiT('ui.m.create')}</Button>
        </>
      }>
      <form id="new-slo-form" onSubmit={submit}>
        <Stack gap={3}>
          <Field
            label={uiT('ui.m.name')}
            name="name"
            required
            value={name}
            onChange={e => setName(e.target.value)} />
          <div className="grid-2" style={{ display: 'grid', gap: 12 }}>
            <div className="field">
              <label className="field-label">{uiT('ui.m.service')}</label>
              <ServicePicker value={service} onChange={setService} placeholder={uiT('ui.m.pickAService')} />
            </div>
            <Field
              label={uiT('ui.m.operationOptional')}
              value={operation}
              onChange={e => setOperation(e.target.value)} />
          </div>
          <div className="grid-2" style={{ display: 'grid', gap: 12 }}>
            <SelectField
              label={uiT('ui.m.sliType')}
              value={sliType}
              onChange={e => setSliType(e.target.value as SLIType)}>
              <option value="availability">{uiT('ui.m.availability2')}</option>
              <option value="latency">{uiT('ui.m.latency')}</option>
            </SelectField>
            <Field
              label={uiT('ui.m.windowDays')}
              type="number" min={1} max={365}
              value={windowDays}
              onChange={e => setWindowDays(e.target.value)} />
          </div>
          <div className="grid-2" style={{ display: 'grid', gap: 12 }}>
            <Field
              label={uiT('ui.m.target')}
              hint="e.g. 99.9"
              required type="number" min={0} max={100} step="0.001"
              value={target}
              onChange={e => setTarget(e.target.value)} />
            {sliType === 'latency' && (
              <Field
                label={uiT('ui.m.thresholdMs')}
                required type="number" min={0} step="0.1"
                value={thresholdMs}
                onChange={e => setThresholdMs(e.target.value)} />
            )}
          </div>
          {error && (
            <div style={{ color: 'var(--err)', fontSize: 12 }}>{error}</div>
          )}
        </Stack>
      </form>
    </Modal>
  );
}

// BurnExplainButton — feeds the SLO's current status + fast
// + slow burn-rate samples to /api/copilot/explain-slo and
// renders the model's verdict inline. Self-hides when the
// copilot isn't configured (same gate the other CopilotExplain
// surfaces use). Operator clicks → modal with budget
// trajectory + recommended first investigation.
function BurnExplainButton({ sloId }: { sloId: string }) {
  const lang = useLang(); // v0.10.2487 — pencere tüketimi düz cümle (§1.4)
  const [enabled, setEnabled] = useState<boolean | null>(null);
  const [busy, setBusy] = useState(false);
  const [open, setOpen] = useState(false);
  const [resp, setResp] = useState<Awaited<ReturnType<typeof api.copilotExplainSLO>> | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    api.copilotConfig().then(c => setEnabled(c.enabled)).catch(() => setEnabled(false));
  }, []);
  if (enabled !== true) return null;

  const run = async () => {
    setBusy(true); setError(null); setResp(null); setOpen(true);
    try {
      const r = await api.copilotExplainSLO(sloId);
      setResp(r);
    } catch (e) {
      setError(e instanceof Error ? e.message : uiT('ui.m.explainFailed'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      <Button variant="accent" size="sm" onClick={run} disabled={busy}
        title={uiT('ui.m.askCopilotWhetherThisSlosBudget')}
        leftIcon={<IconSparkles size={12} />}>
        {uiT('ui.m.explainBurn')}
      </Button>
      {open && (
        <Modal open={open} onClose={() => setOpen(false)} title={uiT('ui.m.sloBurnAnalysis')}>
          {busy && <Spinner />}
          {error && <div style={{ color: 'var(--err)', fontSize: 12 }}>{error}</div>}
          {resp && (
            <div style={{ fontSize: 13, lineHeight: 1.5 }}>
              <div style={{
                display: 'flex', gap: 12, fontSize: 11,
                color: 'var(--text3)', marginBottom: 10,
                fontFamily: 'var(--font-mono)', // v0.10.973 — tablo standardı T5: tek monospace yığını; boy aynı (11px)
              }}>
                {/* v0.10.794 — pencere etiketi sunucudan (evaluator alarmıyla aynı çift);
                    öncesi 5 dk / 1 sa ölçülüp etiketsiz basılıyordu, problemde 1 sa / 6 sa. */}
                <span title={resp.fastRate ? tf('slo.burn.alarm', lang, { x: multiplier(resp.fastRate, lang, 2) }) : undefined}>{tf('slo.burn.fast', lang, { w: burnWinLabel(resp.fastWindowS), x: multiplier(resp.fastBurn, lang, 2) })}</span>
                <span title={resp.slowRate ? tf('slo.burn.alarm', lang, { x: multiplier(resp.slowRate, lang, 2) }) : undefined}>{tf('slo.burn.slow', lang, { w: burnWinLabel(resp.slowWindowS), x: multiplier(resp.slowBurn, lang, 2) })}</span>
                {resp.status && (
                  <>
                    <span>SLI: {fmtPct(resp.status.sli * 100, 3)}</span>
                    <span>{uiT('ui.m.budget')} {fmtPct(resp.status.budgetRemaining * 100, 2)}</span>
                  </>
                )}
              </div>
              <AiGeneratedMark style={{ marginBottom: 4 }} />
              <div style={{ whiteSpace: 'pre-wrap' }}>{resp.explanation}</div>
            </div>
          )}
        </Modal>
      )}
    </>
  );
}

// BurnSparkline — small inline SVG showing the last 7 days of
// burn-rate (one bucket per day). Stroke color is keyed off the
// max burn-rate in the series so an operator scanning the SLO
// list spots "this one's been hot for days" at a glance without
// opening the detail view. Endpoint serves a 60s-cached series
// so even 30 SLOs only hit the chstore once a minute.
function BurnSparkline({ sloId }: { sloId: string }) {
  // v0.10.854 — ham useEffect → useQuery (bkz. ForecastChip).
  const q = useQuery({
    queryKey: ['slo-burn', sloId, 7],
    queryFn: () => api.sloBurnSeries(sloId, 7),
    staleTime: 60_000,
    refetchOnWindowFocus: false, // v0.10.873 — bkz. ForecastChip
    retry: false,
  });
  const series = q.data ? (q.data.series ?? []) : null;
  if (q.isError) return <span style={{ color: 'var(--text3)' }}>—</span>;
  if (!series) return <span style={{ color: 'var(--text3)', fontSize: 11 }}>…</span>;
  if (series.length === 0) return <span style={{ color: 'var(--text3)' }}>—</span>;

  const W = 84, H = 18, PAD = 1;
  const maxRate = series.reduce((m, p) => Math.max(m, p.burnRate), 0);
  // Use 1.0 as the upper anchor so a healthy SLO renders flat near the
  // bottom rather than self-rescaling and looking dramatic.
  const yMax = Math.max(1, maxRate);
  const stepX = series.length > 1 ? (W - PAD * 2) / (series.length - 1) : 0;
  const yOf = (v: number) => H - PAD - (v / yMax) * (H - PAD * 2);
  const path = series.map((p, i) => {
    const x = PAD + i * stepX;
    return `${i === 0 ? 'M' : 'L'} ${x.toFixed(1)} ${yOf(p.burnRate).toFixed(1)}`;
  }).join(' ');
  // v0.10.929 (K5) — sakin çizgi nötr (Services errSparkColor emsali).
  const color = maxRate > 1 ? 'var(--err)' : maxRate > 0.5 ? 'var(--warn)' : 'var(--text3)';
  const tooltip = uiT('ui.m.burn7d', { a: fmtFixed(maxRate, 2) });
  return (
    <svg width={W} height={H} style={{ display: 'block' }}
      role="img" aria-label={tooltip}>
      <title>{tooltip}</title>
      {/* Reference line at burn=1 (budget consumed exactly at allowed rate) */}
      {yMax > 1 && (
        <line x1={0} x2={W} y1={yOf(1)} y2={yOf(1)}
          stroke="var(--border)" strokeWidth={0.5} strokeDasharray="2,2" />
      )}
      <path d={path} fill="none" stroke={color} strokeWidth={1.5}
        strokeLinejoin="round" strokeLinecap="round" />
    </svg>
  );
}

