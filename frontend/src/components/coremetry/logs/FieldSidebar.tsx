// coremetry/logs/FieldSidebar — v0.10.1853 (Log Search Faz 2 dilim 2.2; audit §6
// "Alan kenar çubuğu", mockup görünüm 1 `aside.side`). components/LogFieldsPanel
// (v0.8.255 Discover rayı) shadcn'e taşındı; davranış aynı, üstüne "İş alanları".
//
// Bölümler (yukarıdan aşağı): alan ara · İş alanları (sabit, en üstte —
// `system_settings['logs_search'].businessFields`; eşlemede çözülen yoksa bölüm
// GİZLİ) · Seçili alanlar (tablo kolonları) · Popüler alanlar (kişinin kullandığı,
// lib/logFieldUsage) · Yüklü satırlarda görülenler · Diğer alanlar.
// 2026-12-31 (Discover düzeni 3, 10, 11, 12): satır sonunda + / − ile tek tıkla
// sütun; liste kesilmişse yazınca sunucuda arama; okunamayan listede sebep +
// "Yeniden dene"; değeri sayılamayan alanda (düz metin) istek yok, yüklü
// satırlardan örnek.
// Satıra tık = üst değerler (yalnız açılınca TEK fieldstats isteği; liste
// boyunca ön-yükleme yok, 60 sn staleTime = sunucu TTL'i — ES-maliyet
// sözleşmesi). Değer satırında + filtrele / − hariç tut; altta kolon ekle,
// ∃ var / yok, daha fazla (20). Pencere toplamı ≥ 200.000 ise ES random_sampler
// (`est`, v0.10.1852) — etiket "~ örneklenmiş (%p) · N değer".
//
// ui/ importu ve tamamen statik satır içi stil YOK (yüzde çubuğunun genişliği
// hesaplanmış değer). Paylaşılan bileşik: servis Logs sekmesi kompakt kipi
// (dilim 3.10) aynısını takacak.
import './fieldSidebar.css';
import { useMemo, useState, type ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { ChevronDown, ChevronRight, Minus, Plus } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import { Input } from '@/components/shadcn/input';
import { StatusBadge } from '@/components/coremetry/StatusBadge';
import { api } from '@/lib/api';
import { isTextFieldType, logFieldGlyph } from '@/lib/logFieldTypes';
import { SHORT_FIELDS } from '@/lib/logFieldAliases';
import { liftBadge } from '@/lib/logFieldLift';
import { fieldStatsEst, fieldSampleLabel } from '@/lib/logFieldSample';
import { getRaw, setRaw } from '@/lib/storage';
import { popularFields, readFieldUse, sampleFieldValues, seenFields } from '@/lib/logFieldUsage';
import { useLogFieldSearch, type LogFieldsStatus } from '@/lib/queries/logs';
import type { LogRow } from '@/lib/types';
import { useMediaQuery, WIDE_QUERY } from '@/lib/useMediaQuery';
import type { ResolvedBusinessField } from '@/lib/logBusinessFields';
import { count } from '@/lib/format/number';
import { percent } from '@/lib/format/percent';
import { t, tf, useLang } from '@/lib/i18n';
import { logColumnIdOf } from '@/lib/logColumnAlias';

const OPEN_KEY = 'logs.fieldsPanel.open';
const LIFT_KEY = 'logs.fieldsPanel.lift'; // v0.10.509 (C5)

/** fieldstats isteğinin dilimi — liste ile aynı süzgeç (Logs.tsx memo'su). */
export interface FieldStatsScope {
  from?: number;
  to?: number;
  fallbackFrom?: number; // karar 11 — traceId + göreli aralık (LogsParams notu)
  fallbackTo?: number;
  service?: string;
  cluster?: string;
  env?: string;
  search?: string;
  pattern?: string;
  team?: string;
  scope?: 'mine'; // v0.10.1855
  severity?: number;
  traceId?: string;
  spanId?: string;
  lang?: 'lucene';
}

// v0.9.452 — backend'in conventionalLogFields listesiyle AYNI adlar
// (internal/logstore/elasticsearch.go): mapping'de VARSA öne çıkar.
const POPULAR_FIELDS: readonly string[] = [
  'kubernetes.container_name', 'openshift.labels.cluster', 'message', 'kubernetes.namespace_name',
  'kubernetes.pod_name', 'backendUrl', 'service_name', 'lastError.message', 'responseCode', 'throwable',
];

// fieldsPanelOpen — v0.10.1501: saklı tercih HER ZAMAN kazanır ('1' açık, '0'
// kapalı); tercih yoksa ≥1280px açık. SAF.
export function fieldsPanelOpen(stored: string | null, wide: boolean): boolean {
  if (stored === '1') return true;
  if (stored === '0') return false;
  return wide;
}

const H5 = 'mx-1 mt-2.5 mb-1 text-[length:var(--fs-xs)] font-semibold text-(--text3)';
const NOTE = 'px-1 text-[length:var(--fs-xs)] text-(--text3)';
const ROW = 'fs-name h-auto justify-start gap-1.5 rounded-sm px-1.5 py-1 font-normal';
const NO_ROWS: readonly LogRow[] = [];

interface FieldActions {
  onToggleColumn: (id: string) => void;
  onPillAdd: (key: string, value: string) => void;
  onPillExclude: (key: string, value: string) => void;
  onExists?: (key: string, negated: boolean) => void;
}

function FieldValues({ field, scope, isColumn, lift, windowTotal, actions, paused, noValues, rows }: {
  field: string;
  /** Eşlemeye göre sayılamaz: istek atılmaz. */
  noValues?: 'text' | 'type';
  rows: readonly LogRow[];
  paused?: boolean;
  scope: FieldStatsScope;
  isColumn: boolean;
  lift: boolean;
  windowTotal?: number;
  actions: FieldActions;
}) {
  const lang = useLang();
  const [size, setSize] = useState<5 | 20>(5);
  // v0.10.1852 — pencere toplamı ≥ 200.000 → `est` (ES random_sampler); lift
  // açıkken sunucu örneklemez, parametre de gitmez.
  const est = lift ? undefined : fieldStatsEst(windowTotal);
  const q = useQuery({
    queryKey: ['logs', 'fieldstats', field, scope, size, lift, est],
    // v0.10.1822 — RQ sinyali: alan kapanınca / süzgeç değişince ES terms agg iptal.
    queryFn: ({ signal }) => api.logsFieldStats({ field, ...scope, ...(size !== 5 ? { size } : {}), ...(lift ? { errorLift: 1 as const } : {}), ...(est !== undefined ? { est } : {}) }, signal),
    staleTime: 60_000,
    retry: 1,
    enabled: !paused && !noValues, // v0.10.1857 — /logs kapsam kapısı (servis seçilmeden ES isteği yok)
  });
  const d = q.data;
  const sampled = fieldSampleLabel(d);
  const none = noValues ?? d?.noValues;
  const examples = none ? sampleFieldValues(rows, field) : [];
  return (
    <div className="mx-0.5 mt-0.5 mb-1.5 grid gap-1 rounded-sm border bg-(--bg2) px-2 pt-1.5 pb-2 text-[length:var(--fs-xs)]" data-testid={`fs-values-${field}`}>
      {none && (
        <div className="grid gap-1 text-(--text3)" data-testid="fs-no-values">
          <span>{t(none === 'text' ? 'logs.x.fsText' : none === 'type' ? 'logs.x.fsNoAgg' : 'logs.x.fsUnknown', lang)}</span>
          <span>{t(examples.length > 0 ? 'logs.x.fsSamples' : 'logs.x.fsNoSamples', lang)}</span>
          {examples.map(v => <span key={v} className="truncate font-mono text-(--text2)" title={v}>{v}</span>)}
        </div>
      )}
      {paused && !none && <div className="text-(--text3)" data-testid="fs-paused">{t('logs.x.fsPaused', lang)}</div>}
      {q.isLoading && <div className="text-(--text3)">{t('logs.x.fsLoading', lang)}</div>}
      {q.isError && <div className="text-status-critical">{t('logs.x.fsError', lang)}</div>}
      {lift && !none && d?.errorLift && (
        <div className="text-(--text3)" title={t('logs.x.liftValuesTitle', lang)}>
          {d.errorLift.degraded
            ? <StatusBadge status="warn" size="sm">{t('logs.x.baselineFailed', lang)}</StatusBadge>
            : <>{tf('logs.x.liftSel', lang, { sel: count(d.errorLift.selectionTotal, lang), base: count(d.errorLift.baselineTotal, lang) })}</>}
        </div>
      )}
      {d?.degraded && <div className="text-status-warn">⚠ {d.reason ?? t('logs.x.slowBackend', lang)} — {t('logs.x.noTopValues', lang)}</div>}
      {d?.partial && (
        <div className="text-status-warn">{t('logs.x.fsPartial', lang)}{d.shardsFailed ? tf('logs.x.shards', lang, { n: d.shardsFailed }) : ''}</div>
      )}
      {d && !none && !d.degraded && d.values.length === 0 && <div className="text-(--text3)">{t('logs.x.fsNoValue', lang)}</div>}
      {/* v0.9.1217 — kapsama: alanın pencere dokümanlarının yüzde kaçında olduğu. */}
      {d && windowTotal != null && windowTotal > 0 && d.total > 0 && !d.sampled && (
        <div className="text-(--text3)">
          {tf('logs.x.ofDocs', lang, { pct: percent(Math.min(100, (d.total / windowTotal) * 100), lang, { from: 'pct', digits: (d.total / windowTotal) * 100 >= 10 ? 0 : 1 }) })}
        </div>
      )}
      {d && d.values.map(v => {
        const pct = d.total > 0 ? (v.count / d.total) * 100 : 0;
        const b = liftBadge(v, !!lift && !!d.errorLift && !d.errorLift.degraded);
        return (
          <div key={v.value} className="grid grid-cols-[minmax(0,1fr)_auto_auto] items-center gap-x-1.5">
            <span className="truncate font-mono" title={v.value}>{v.value}</span>
            <span className="text-(--text3) tabular-nums"
              title={lift && d.errorLift ? tf('logs.x.liftPct', lang, { sel: percent(v.selPct ?? pct, lang, { from: 'pct', digits: 1 }), base: percent(v.basePct ?? 0, lang, { from: 'pct', digits: 1 }) }) : undefined}>
              {d.sampled ? '~' : ''}{percent(pct, lang, { from: 'pct', digits: pct >= 10 ? 0 : 1 })}
              {b.kind !== 'none' && (
                // v0.10.929 (K5) — hatada DAHA AZ görülen değer iyileşme sinyali: nötr.
                <span className="ml-1"><StatusBadge size="sm" status={b.kind === 'up' ? 'critical' : 'unknown'}
                  title={t('logs.x.liftBadge', lang)}>{b.label}</StatusBadge></span>
              )}
            </span>
            <span className="inline-flex gap-0.5">
              <Button size="icon-xs" variant="outline" aria-label={tf('logs.x.filterF', lang, { field, value: v.value })} title={t('logs.x.filter', lang)}
                onClick={() => actions.onPillAdd(field, v.value)}><Plus /></Button>
              <Button size="icon-xs" variant="outline" aria-label={tf('logs.x.excludeF', lang, { field, value: v.value })} title={t('logs.x.exclude', lang)}
                onClick={() => actions.onPillExclude(field, v.value)}><Minus /></Button>
            </span>
            <span className="col-span-3 h-[3px] rounded-sm bg-(--bg3)">
              <span className="block h-[3px] rounded-sm bg-(--accent)" style={{ width: `${Math.max(2, pct)}%` }} />
            </span>
          </div>
        );
      })}
      <div className="mt-1 flex flex-wrap items-center gap-1.5">
        {sampled && (
          <span className="mr-auto text-(--text3)" data-testid="fs-sampled"
            title={t('logs.x.sampledTitle', lang)}>
            {sampled} · {tf('logs.x.nValues', lang, { n: d?.values.length ?? 0 })}
          </span>
        )}
        {d && size === 5 && d.values.length >= 5 && (
          <Button variant="outline" size="xs" onClick={() => setSize(20)}>{t('logs.x.more20', lang)}</Button>
        )}
        {size === 20 && <Button variant="outline" size="xs" onClick={() => setSize(5)}>{t('logs.x.less', lang)}</Button>}
        <Button variant="outline" size="xs" onClick={() => actions.onToggleColumn(field)}>
          {isColumn ? t('logs.x.colRemove', lang) : t('logs.x.colAdd', lang)}
        </Button>
        {actions.onExists && (
          <>
            <Button variant="outline" size="xs" onClick={() => actions.onExists?.(field, false)}
              title={tf('logs.x.existsTitle', lang, { field })}>{t('logs.x.exists', lang)}</Button>
            <Button variant="outline" size="xs" onClick={() => actions.onExists?.(field, true)}
              title={tf('logs.x.notExistsTitle', lang, { field })}>{t('logs.x.notExists', lang)}</Button>
          </>
        )}
      </div>
    </div>
  );
}

export interface FieldSidebarProps extends FieldActions {
  /** Eşlemeden gelen alanlar (/api/logs/fields; CH backend'inde boş). */
  fields: string[];
  /** Eşlemenin gerçek yol sayısı (liste kırpıldıysa "ilk N / M"). */
  fieldsTotal?: number;
  /** Alan → eşleme tipi (glif). */
  types?: Record<string, string>;
  /** Eşlemeye göre üst değeri sayılamayan alanlar (düz metin …). */
  noValues?: readonly string[];
  /** Listenin durumu: yükleniyor, okunamadı (sebep) ve yeniden deneme. */
  status?: LogFieldsStatus;
  /** Tabloda yüklü satırlar — "görülenler" bölümü ve metin alanı örnekleri. */
  rows?: readonly LogRow[];
  /** false → alanın + / − düğmesi çizilmez (Mesaj kaldırılamaz). */
  canToggleColumn?: (id: string) => boolean;
  /** Tablonun etkin dinamik kolonları. */
  columns: string[];
  scope: FieldStatsScope;
  /** Pencere toplamı (kapsama paydası + örnekleme `est`). */
  windowTotal?: number;
  /** v0.10.1853 — çözülmüş iş alanları (lib/logBusinessFields); boşsa bölüm gizli. */
  businessFields?: readonly ResolvedBusinessField[];
  /** v0.10.1857 — sayfa okumaları bekletiliyor (kapsam kapısı): değer isteği atılmaz. */
  paused?: boolean;
  /** v0.10.1900 (Log Search 3.10) — kontrollü açık/kapalı (kompakt kip:
   *  varsayılan KAPALI, alan listesi isteği açılınca). Verilmezse eski
   *  davranış (yerel tercih, geniş ekranda açık). */
  open?: boolean;
  onOpenChange?(open: boolean): void;
  /** 2026-12-31 (/logs Discover düzeni) — aç/kapa düğmesi panelin DIŞINDA:
   *  kapalıyken hiçbir şey çizilmez, açıkken « yok. Arama metni korunur. */
  externalToggle?: boolean;
}

/** Panelin hatırlanan açık/kapalı hâli (tercih yoksa geniş ekranda açık). */
export function useFieldsPanel(): [open: boolean, setOpen: (open: boolean) => void] {
  const wide = useMediaQuery(WIDE_QUERY);
  const [stored, setStored] = useState<string | null>(() => getRaw(OPEN_KEY));
  const setOpen = (open: boolean) => { const v = open ? '1' : '0'; setRaw(OPEN_KEY, v); setStored(v); };
  return [fieldsPanelOpen(stored, wide), setOpen];
}

export function FieldSidebar({
  fields, fieldsTotal, types, columns, scope, windowTotal, businessFields = [], paused,
  noValues, status, rows = NO_ROWS, canToggleColumn,
  onToggleColumn, onPillAdd, onPillExclude, onExists, open: openProp, onOpenChange, externalToggle,
}: FieldSidebarProps) {
  const lang = useLang();
  const [ownOpen, setOwnOpen] = useFieldsPanel();
  const open = openProp ?? ownOpen;
  // v0.10.509 (C5) — "Hatalıyı ayıran": kalıcı; açıkken genişletilen alan için
  // iki fieldstats (hata seçimi + taban). Kapalıyken ek istek yok.
  const [lift, setLift] = useState<boolean>(() => getRaw(LIFT_KEY) === '1');
  const toggleLift = () => setLift(v => { setRaw(LIFT_KEY, v ? '0' : '1'); return !v; });
  const [needle, setNeedle] = useState('');
  const [expanded, setExpanded] = useState<string | null>(null);
  const toggleOpen = () => {
    if (openProp !== undefined) { onOpenChange?.(!openProp); return; } // v0.10.1900 — kontrollü kip
    setOwnOpen(!open);
  };
  const actions: FieldActions = { onToggleColumn, onPillAdd, onPillExclude, onExists };

  const n = needle.trim().toLowerCase();
  const match = (f: string) => !n || f.toLowerCase().includes(n);
  const selectedSet = useMemo(() => new Set(columns), [columns]);
  const business = useMemo(
    () => businessFields.filter(b => match(b.field) || match(b.label)),
    // eslint-disable-next-line react-hooks/exhaustive-deps -- match = needle
    [businessFields, n]);
  const businessSet = useMemo(() => new Set(businessFields.map(b => b.field)), [businessFields]);
  const selected = useMemo(() => columns.filter(f => !businessSet.has(f) && match(f)),
    // eslint-disable-next-line react-hooks/exhaustive-deps -- match = needle
    [columns, businessSet, n]);
  const cut = typeof fieldsTotal === 'number' && fieldsTotal > fields.length;
  const search = useLogFieldSearch(needle, open && cut);
  const found = search.data;
  // Bilinen alanlar: liste + (kesilmişse) aramanın bulduğu.
  const known = useMemo(() => [...new Set([...fields, ...(found?.fields ?? [])])], [fields, found]);
  const typeOf = (f: string) => types?.[f] ?? found?.types?.[f];
  const uncounted = useMemo(() => new Set([...(noValues ?? []), ...(found?.noValues ?? [])]), [noValues, found]);
  // Sayaç bir kez okunur: tıklanan alan o an listede yer değiştirmesin.
  const [use] = useState(readFieldUse);
  const popular = useMemo(() => {
    const set = new Set(known);
    // Kesilmiş listede olmayan alan yine de gerçek olabilir (aramayla bulunup
    // kullanılmış): kişinin sayacındaki ad kabul edilir, kısa adlar hariç.
    const usable = (f: string) => set.has(f) || (cut && Object.hasOwn(use, f) && !Object.hasOwn(SHORT_FIELDS, f.toLowerCase()));
    return popularFields(use, POPULAR_FIELDS, f => usable(f) && !selectedSet.has(f) && !businessSet.has(f)).filter(match);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- match = needle
  }, [use, known, cut, selectedSet, businessSet, n]);
  const seenAll = useMemo(() => seenFields(rows), [rows]);
  const seen = useMemo(() => {
    const pop = new Set(popular);
    return seenAll.filter(f => !selectedSet.has(f) && !businessSet.has(f) && !pop.has(f) && match(f));
    // eslint-disable-next-line react-hooks/exhaustive-deps -- match = needle
  }, [seenAll, popular, selectedSet, businessSet, n]);
  const available = useMemo(() => {
    const above = new Set([...popular, ...seen]);
    return known.filter(f => !selectedSet.has(f) && !businessSet.has(f) && !above.has(f) && match(f));
    // eslint-disable-next-line react-hooks/exhaustive-deps -- match = needle
  }, [known, popular, seen, selectedSet, businessSet, n]);

  if (!open) {
    if (externalToggle) return null;
    return (
      <Button variant="outline" size="xs" onClick={toggleOpen} title={t('logs.x.showFields', lang)}
        className="h-21 w-6 self-start p-0 [writing-mode:vertical-rl]">
        {t('logs.x.fields', lang)}
      </Button>
    );
  }

  const row = (f: string, label?: ReactNode, chosen?: boolean) => {
    const g = logFieldGlyph(typeOf(f));
    const isOpen = expanded === f;
    const isCol = selectedSet.has(logColumnIdOf(f));
    const colLabel = tf(isCol ? 'logs.x.colRemoveF' : 'logs.x.colAddF', lang, { field: f });
    return (
      <div key={f}>
        <div className="fs-row">
        <Button variant="ghost" size="xs" aria-expanded={isOpen} title={tf('logs.x.fieldTitle', lang, { field: f })}
          data-testid={`fs-field-${f}`}
          className={ROW + (isOpen ? ' bg-(--accent-soft)' : '') + (chosen ? ' text-(--accent2)' : ' text-(--text2)')}
          onClick={() => setExpanded(cur => (cur === f ? null : f))}>
          <span className="w-4 flex-none rounded-[3px] border text-center font-mono text-[10px] font-semibold text-(--text3)"
            title={g?.label} aria-label={g?.label}>{g?.glyph ?? '·'}</span>
          <span className="min-w-0 flex-1 truncate text-left font-mono">{label ?? f}</span>
          {isOpen ? <ChevronDown className="text-(--text3)" /> : <ChevronRight className="text-(--text3)" />}
        </Button>
        {(canToggleColumn?.(f) ?? true) && (
          <Button variant="ghost" size="icon-xs" className={isCol ? 'fs-col is-on' : 'fs-col'} aria-label={colLabel} title={colLabel}
            data-testid={`fs-col-${f}`} onClick={() => onToggleColumn(f)}>
            {isCol ? <Minus /> : <Plus />}
          </Button>
        )}
        </div>
        {isOpen && (
          <FieldValues field={f} scope={scope} lift={lift} windowTotal={windowTotal} paused={paused}
            isColumn={isCol} actions={actions} rows={rows}
            noValues={uncounted.has(f) ? (isTextFieldType(typeOf(f)) ? 'text' : 'type') : undefined} />
        )}
      </div>
    );
  };

  const head = (label: string, size: number, title?: string) => (
    <h5 className={H5} title={title}>{label}{size > 0 ? ` (${count(size, lang)})` : ''}</h5>
  );

  return (
    <aside className="ld-fields" aria-label={t('logs.x.fieldsAria', lang)} data-testid="field-sidebar">
      <div className="mb-1.5 flex items-center gap-1.5">
        <Input className="h-7 flex-1 text-[length:var(--fs-sm)] bg-field dark:bg-field" placeholder={t('logs.x.fieldSearchPh', lang)} aria-label={t('logs.x.fieldSearch', lang)}
          value={needle} onChange={e => setNeedle(e.target.value)} />
        <Button variant="outline" size="xs" aria-pressed={lift} onClick={toggleLift}
          className={lift ? 'bg-(--accent-soft) text-(--accent2)' : undefined}
          title={t('logs.x.liftTitle', lang)}>
          {t('logs.x.liftBtn', lang)}
        </Button>
        {!externalToggle && <Button variant="outline" size="icon-xs" aria-label={t('logs.x.hideFields', lang)} title={t('logs.x.hideFields', lang)} onClick={toggleOpen}>«</Button>}
      </div>

      {business.length > 0 && (
        <section aria-label={t('logs.x.bizFields', lang)} data-testid="fs-business">
          <h5 className={H5}>{t('logs.x.bizFields', lang)}</h5>
          {business.map(b => row(b.field, b.label === b.field ? undefined : <>{b.label} <span className="text-(--text3)">· {b.field}</span></>, selectedSet.has(b.field)))}
        </section>
      )}

      {status?.error && (
        <div role="alert" className="mx-1 my-2 grid justify-items-start gap-1.5 text-[length:var(--fs-xs)] text-status-critical"
          data-testid="fs-list-error">
          <span>{t(`logs.x.fieldsErr.${status.error.kind}`, lang)}</span>
          {status.error.message && <span className="max-w-full break-words text-(--text3)">{status.error.message}</span>}
          <Button variant="outline" size="xs" onClick={status.onRetry} disabled={status.loading}>{t('logs.x.fieldsRetry', lang)}</Button>
        </div>
      )}

      {head(t('logs.x.selFields', lang), selected.length)}
      {selected.length === 0 && <div className={NOTE}>—</div>}
      {selected.map(f => row(f, undefined, true))}

      {popular.length > 0 && (
        <section data-testid="fs-popular">
          {head(t('logs.x.popFields', lang), popular.length)}
          {popular.map(f => row(f))}
        </section>
      )}
      {seen.length > 0 && (
        <section data-testid="fs-seen">
          {head(t('logs.x.seenFields', lang), seen.length, t('logs.x.seenTitle', lang))}
          {seen.map(f => row(f))}
        </section>
      )}
      {head(t('logs.x.available', lang), available.length)}
      {fields.length === 0 && !status?.error && (
        <div className={NOTE}>{t(status?.loading ? 'logs.x.fieldsLoading' : 'logs.x.noMapping', lang)}</div>
      )}
      {available.map(f => row(f))}
      {search.loading && <div className={NOTE} role="status">{t('logs.x.fieldsSearching', lang)}</div>}
      {search.failed && (
        <div className={NOTE} role="alert" data-testid="fs-search-error">
          {t('logs.x.fieldsSearchErr', lang)}{' '}
          <Button variant="outline" size="xs" onClick={search.retry}>{t('logs.x.fieldsRetry', lang)}</Button>
        </div>
      )}
      {found && found.matched > found.fields.length && (
        <div className={NOTE + ' pt-1.5'}>
          {tf('logs.x.fieldsMatched', lang, { total: count(found.matched, lang), shown: count(found.fields.length, lang) })}
        </div>
      )}
      {n && !search.loading && !search.failed && fields.length > 0
        && business.length + selected.length + popular.length + seen.length + available.length === 0 && (
        <div className={NOTE}>{t('logs.x.fieldsNoMatch', lang)}</div>
      )}
      {cut && !search.active && (
        <div className={NOTE + ' pt-1.5'}
          title={tf('logs.x.clipped', lang, { total: count(fieldsTotal, lang) })}>
          {tf('logs.x.firstOf', lang, { shown: count(fields.length, lang), total: count(fieldsTotal, lang) })}
        </div>
      )}
    </aside>
  );
}
