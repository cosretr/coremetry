import {
  useCallback, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore,
  type MouseEvent as ReactMouseEvent, type PointerEvent as ReactPointerEvent, type ReactNode, type RefObject,
} from 'react';
import { useNavigate, useSearchParams } from 'react-router';
import { moveColumnOnto, orderColumnsByModel, type ColumnModel } from '@/lib/columnModel';
import { hiddenChanged } from '@/lib/columnsMenu';
import { EMPTY_SELECTION, toggleRow, rangeSelect, selectAll, pruneSelection, type SelectionState } from '@/lib/rowSelection';
import { useTableNav, type TableNav } from '@/lib/useTableNav';
import { useShortcuts } from '@/lib/keyboard';
import { useIsNarrow } from '@/lib/useNarrow';
import { useDensity } from '@/lib/useDensity';
import { useWidthClass } from '@/lib/useWidthClass';
import {
  FALLBACK_METRICS, cellPadX, dragFloorPx, getFontsVersion, readTableMetrics, resolveColumnFlags, subscribeFonts,
  type TableMetrics, type WidthClass,
} from '@/lib/columnType';
import {
  buildTypedFitInputs, columnLayoutSig, computeSortedRows, defaultPriority, fitColumnWidths, fitFloor, fitTypedColumnWidths, formatSortParam,
  hiddenCellCss, parseSortParam, fitKeepingSorted, pickFlexColumn, sortedPriority, readClassWidths, readPersistedHidden, readPersistedUnhidden, effectiveUserHidden, readPersistedShown, readPersistedWidths, resolveToggle, sortIdKnown, visibleColumns,
  writeClassLayout,
  type DataTableColumn, type FitResult, type SortState,
  stickyLeftOffsets,
} from '@/lib/dataTable';
import { getItem, setItem, dtSortKey, dtWidthKey } from '@/lib/storage';
import { rowClickHandlers } from '@/lib/utils';
import { currentLang, headText, useT, uiT, type Lang } from '@/lib/i18n';
import type { CellTone, ColumnDef } from './types';
import { DataTableHeadMenu } from './HeadMenu';
import { DEFAULT_W } from './rowHeight';

// DataTable — Coremetry's shared sortable + column-resizable table
// primitive (v0.7.53). Project principle: EVERY data table is
// column-sortable AND column-resizable. Adoption is three lines:
//
//   const dt = useDataTable({ storageKey: 'slowqueries', columns, rows,
//                             initialSort: { id: 'totalMs', dir: 'desc' } });
//   <table {...dt.tableProps}>
//     <DataTableColgroup dt={dt} leading={[36]} />
//     <DataTableHead dt={dt} leading={<th style={{ width: 36 }} />} />
//     <tbody>{dt.sortedRows.map(renderRow)}</tbody>
//   </table>
//
// v0.10.939 (tablo standardı dilim 2) — hücre ve satır sözleşmesi:
//   • `dt.tableProps` = `{ className: 'dt' }` — satır içi `{ tableLayout:
//     'fixed', width: '100%' }` yazımının (125 site) sınıf karşılığı (T10).
//   • Kolon bayrakları (types.ts ColumnDef): `numeric` (td.num), `mono`
//     (kimlik/kod), `tone(row)` (.cell-err/-warn/-muted/-faint),
//     `truncate: 'end'|'middle'|'wrap'`, `kind: 'actions'`. Sayfa sınıf
//     YAZMAZ: `<td {...dt.cellProps(r, 'p95', text)}>` ya da
//     `<DataTableCell dt={dt} col="p95" row={r} value={text} />`
//     (kırpılan dizge değer `title`a gider — T11 "tam değer ipucunda";
//     `numeric` kolonda ipucu YOK, `truncate` açıkça verilmedikçe).
//     v0.10.939 (tablo standardı T7) — argüman sırası TEK: önce satır, sonra
//     kolon — `cellProps(row, colId, value?)` ve `rowLink(row, colId)`.
//     Sabit kolon (`stickyLeft/Right`) sınıfı ve `left` ofseti SAYFADA
//     kalır: leading hücre genişliğini primitif bilmez.
//   • Başlık satırının sağ ucunda ⋯ → "Kolonları sıfırla" (S8,
//     HeadMenu.tsx): başlık satırının üstüne gelince / odakta belirir,
//     etiketin üstüne biner (yer ayırmaz). Sayfa başına sıfırlama düğmesi YOK.
//
// SATIR = BAĞLANTI (T7, `getRowHref`) — gezinen satırın deseni:
//
//   const dt = useDataTable({ …, getRowHref: r => serviceHref(r.name) });
//   <tr {...dt.rowProps(i, r)}>                    // data-row-action + yedek tık
//     <DataTableCell dt={dt} col="name" row={r} value={r.name} />  // <Link>
//     <DataTableCell dt={dt} col="p95" row={r} value={fmtMs(r.p95)} />
//     <td {...dt.cellProps(r, 'links')}><SubjectLink …/></td>       // ownLink
//   </tr>
//
//   • Her düz hücre AYNI href'i taşıyan gerçek `<Link className="row-link">`
//     (`dt.rowLink(row, colId)`): orta tık / ⌘-tık / sağ tık "yeni sekmede
//     aç" tarayıcıdan gelir. Yalnız İLK link hücresi Tab durağı; diğerleri
//     `tabIndex=-1` (satır başına tek durak — Traces'te 8'di). Linkli
//     hücrenin `row-cell` sınıfını (dolgu linke) `<DataTableCell>` basar —
//     `cellProps` basmaz; linki elle çizen sayfa (önerilmez) onu da yazar.
//   • Kendi linkini/düğmesini taşıyan kolon `ownLink: true` (ya da `kind:
//     'actions'`): SARILMAZ — `<a>` içinde `<a>`/`<button>` geçersiz
//     (problemsRowLink.test kuralı).
//   • `rowProps(i, row)` satıra `data-row-action` + YEDEK fare işleyicisi
//     basar (lib/utils `rowClickHandlers` — Services'in yardımcısı, ikinci
//     kopya yok): ownLink/eylem hücresinin BOŞLUĞUNA tık da açar (el imleci
//     yalan söylemez, rowAction.contract ters yön). Etkileşimli bir öğeden
//     (a, button, input, role=button…) gelen tık yedeği tetiklemez; link
//     hücreleri `stopPropagation` taşır — aynı tık iki kez gezinmez.
//   • getRowHref'li tabloda `row` ZORUNLU: verilmezse `dt.sortedRows[i]`
//     varsayılır ve gruplu/süzülmüş/sayfalanmış bir listede bu BAŞKA bir
//     satırın href'idir (sessizce yanlış yere gider). Geliştirmede
//     (import.meta.env.DEV) tablo başına bir kez console.error basılır.
//   • URL-parametreli çekmece (?problem=…) için `rowLinkReplace: true`:
//     linkler ve yedek `replace` ile gezinir (geçmiş sözleşmesi).
//   • Seçim (T2): `selection` verilmiş tabloda seçili satır `rowProps`tan
//     `row-selected` alır (klavye imleciyle AYNI tek seçili görünüm).
//
// Sort is CLIENT-SIDE by default (for the common "fetched array of
// ≤ a few k rows" table). Server-paged tables have two options:
// enable `serverSort` (v0.8.251 — the hook keeps the full sort UX +
// URL/localStorage state but the page forwards `sort` to its fetch;
// Services is the template) or keep their own headers and adopt only
// the resize half (Traces). Sort + width state persist to
// localStorage under the storageKey, so the operator's layout
// survives reloads — same contract as the Traces v0.7.47 cols.

// v0.10.939 (tablo standardı T12) — DEFAULT_W rowHeight.ts'te (DataTableState
// iskeleti aynı değeri okur); burada yalnız alt sınır.
const DEFAULT_MIN = 48;
type ColWidths = Record<string, number>;
// v0.10.1068 — "+N sütun" tetiğinin son görünür başlıkta ayrılan payı (px);
// yalnız bir kolon gizlendiğinde (lib/dataTable.ts fitColumnWidths reservePx).
const HIDDEN_AFFORD_PX = 76;
function lastIsWideActions<T>(cols: ColumnDef<T>[]): boolean {
  const last = cols[cols.length - 1];
  return !!last && last.kind === 'actions' && (last.width ?? 0) >= HIDDEN_AFFORD_PX + 24;
}

/** v0.10.939 (tablo standardı T9/T5) — ton → sınıf. Sınıflar globals.css'te
 *  (.cell-err/.cell-warn v0.10.931, .cell-muted/.cell-faint v0.10.939). */
const TONE_CLASS: Record<CellTone, string> = {
  err: 'cell-err',
  warn: 'cell-warn',
  muted: 'cell-muted',
  faint: 'cell-faint',
};

/** v0.10.939 (tablo standardı T10) — `dt.tableProps`; sabit düzen `table.dt`. */
const TABLE_PROPS = { className: 'dt' } as const;

/** v0.10.939 (tablo standardı T4/T5/T9/T11) — `dt.cellProps` dönüşü (`<td {...}>`). */
export interface CellProps {
  className?: string;
  /** Kırpılan (`truncate` end/middle) hücrenin TAM dizge değeri (T11). */
  title?: string;
}

/** v0.10.939 (tablo standardı T7) — `dt.rowLink` dönüşü: `<Link {...link}>`. */
export interface RowLinkProps {
  to: string;
  className: string;
  /** Satırın İLK link hücresi Tab durağıdır; diğerleri -1 (satır başına tek durak). */
  tabIndex?: -1;
  replace?: boolean;
  /** Satırın yedek tık işleyicisi (rowProps) aynı tıkla ikinci kez gezinmesin. */
  onClick: (e: ReactMouseEvent<HTMLElement>) => void;
}

/** `dt.rowProps(i)` dönüşü — `<tr {...}>`. İşleyiciler yalnız getRowHref'li satırda. */
export interface RowProps {
  'data-row-idx': number;
  'data-table-id': string;
  'data-row-action'?: true;
  className?: string;
  onClick?: (e: ReactMouseEvent<HTMLElement>) => void;
  onAuxClick?: (e: ReactMouseEvent<HTMLElement>) => void;
  onMouseDown?: (e: ReactMouseEvent<HTMLElement>) => void;
}

// v0.10.939 (tablo standardı T7) — satırın yedek işleyicisi `rowClickHandlers`
// (lib/utils) — etkileşimli öğeden (a, button, input, role=button…) gelen
// olayı YOK SAYAN koruma orada, Services/TracesResult/OperationsTable ile
// ORTAK (ikinci kopya yok). Link hücresi tıkını yine kendisi durdurur:
// VirtualTable'ın korumasız `onRowClick`i de aynı tıkla ikinci kez gezinmesin.
const stopRowClick = (e: ReactMouseEvent<HTMLElement>) => e.stopPropagation();

export interface DataTable<T> {
  // v0.9.928 — tablonun kimliği. `rowProps` zaten satıra basıyordu ama
  // BAŞLIK tıkı (sıralama) hiçbir kimlik taşımıyordu: j/k arbitrajı
  // "operatör bu tabloyla etkileşti" sinyalini kaçırıyordu. DataTableHead
  // aynı damgayı `<thead>`e basmak için buradan okuyor.
  storageKey: string;
  // v0.10.939 — ColumnDef (DataTableColumn'un ADDİTİF genişlemesi): hücre
  // bayrakları (mono/tone/truncate/kind) buradan okunur.
  columns: ColumnDef<T>[];
  // v0.9.988 (D6) — `<colgroup>`/`<thead>`de gerçekten çizilen kolonlar:
  // `headerHidden` düşmüş, dar ekranda `mobileHide` de düşmüş. Bir
  // kolonu `mobileHide` işaretleyen sayfa GÖVDE hücresini de buradan
  // (ya da `narrow`dan) sürmek zorunda — yoksa hücreler kayar.
  visibleColumns: ColumnDef<T>[];
  // Telefon genişliği (<640px, D2'nin eşiğiyle aynı). Gövde hücresini
  // kolon dizisinden sürmeyen tablolar için ham kanca.
  narrow: boolean;
  sortedRows: T[];
  sort: SortState;
  toggleSort: (id: string) => void;
  setSort: (s: SortState) => void;
  colWidths: Record<string, number>;
  startResize: (id: string, e: ReactPointerEvent) => void;
  /** v0.10.249 — klavye/programatik genişlik değişimi (minWidth kelepçeli). */
  resizeBy: (id: string, deltaPx: number) => void;
  resetLayout: () => void;
  // Keyboard nav (UX#4). Always present; inert (selected = -1, no key
  // bindings) unless the caller supplied onOpen. Spread `rowProps(i)` on each
  // <tr> for data-row-idx + the .row-selected accent.
  nav: TableNav<T>;
  // v0.10.933 (tablo standardı T2) — `data-row-action` yalnız onOpen verilmiş
  // tabloda: satır açılabilir, imleç + hover globals.css'ten bu işaretle gelir.
  // v0.10.939 (T7) — getRowHref'li tabloda href'i olan satır da işaret alır
  // ve YEDEK fare işleyicisi taşır (ownLink/eylem hücresinin boşluğu).
  // `row`: `index` dt.sortedRows'taki sıradır; gruplu/süzülmüş bir listede
  // satırı AÇIKÇA verin (ServicePodsTable gibi). v0.10.939 (T7) —
  // getRowHref'li tabloda `row` verilmezse geliştirmede console.error.
  // v0.10.939 (T2) — seçim API'si satırı seçili sayıyorsa `row-selected`.
  rowProps: (index: number, row?: T) => RowProps;
  // v0.10.249 (DataTable dilim 4) — ADDİTİF. Seçenek verilmediğinde
  // bugünkü davranış bayt-bayt aynı (109 çağrı yeri).
  /** Bildirilen kolonların tamamı (columnModel gizlemiş olsa da). */
  allColumns: ColumnDef<T>[];
  /** Satır seçimi (selection verilmişse); yoksa null. */
  selection: DataTableSelection<T> | null;
  /** Sunucu sayfalama demeti (server verilmişse); j son satırda onPage(page+1). */
  server: DataTableServer | null;
  /** Satır = link (v0.10.216); VirtualTable ownLink olmayan hücreyi sarar. */
  getRowHref: ((row: T) => string | null) | null;
  /** v0.10.939 (T10) — `<table {...dt.tableProps}>`: sabit düzen + tam genişlik (`table.dt`). */
  tableProps: { className: string };
  /** v0.10.939 (T4/T5/T8/T9/T11) — hücre sınıfı + kırpılan değerin `title`ı.
   *  `value` yalnız DİZGE ise ipucu olur (`numeric` kolonda yalnız `truncate`
   *  açıkça verilmişse); bilinmeyen kolon → `{}`. Argüman sırası `rowLink` ile
   *  aynı: önce satır. `row-cell` BASMAZ — linki çizen `<DataTableCell>` basar. */
  cellProps: (row: T, colId: string, value?: unknown) => CellProps;
  /** v0.10.939 (T7) — hücrenin satır linki; getRowHref yok / href null /
   *  ownLink / actions kolonu → null. */
  rowLink: (row: T, colId: string) => RowLinkProps | null;
  // ── v0.10.1068 — bütçeli sığdırma + kolon önceliği ──────────────────────
  /** Kaba sığdırmanın sonucu (DataTableColgroup kabı ölçünce); ölçüm yoksa null. */
  fit: FitResult | null;
  /** Kaba sığmadığı için gizlenen kolonlar (`priority`). Başlık ve `<col>`
   *  basılmaz; GÖVDE hücresini sayfa yine basar — primitif onu CSS ile
   *  gizler (DataTableColgroup `hideCss`). Sayfa hücre ATLAMAZ: atlarsa
   *  satırın hücre sayısı tutmaz ve gizleme o satırda uygulanmaz. */
  hiddenColumnIds: ReadonlySet<string>;
  /** `visibleColumns` eksi gizlenenler: `<col>`/`<th>`/durum satırı colSpan'ı. */
  shownColumns: ColumnDef<T>[];
  /** Operatörün "+N sütun"dan geri açtığı kolonlar (kalıcı). */
  forcedShown: ReadonlySet<string>;
  /** Gizlenen kolonu geri aç (true) / otomatiğe bırak (false). */
  setColumnShown: (id: string, shown: boolean) => void;
  /** DataTableColgroup'un ölçüm kanalı: kap genişliği + leading/trailing px. */
  reportLayout: (containerPx: number, fixedPx: number) => void;
  // ── liste şablonu FAZ 3 — kolon türü (lib/columnType.ts) ────────────────
  /** Görünür kolonlardan en az biri türlü: tür tabanlı sığdırma + sınıf
   *  bazlı genişlik kaydı. false iken bu bloktaki hiçbir şey davranışı değiştirmez. */
  typed: boolean;
  /** DataTableColgroup'un font/dolgu kanalı (yalnız türlü tabloda çağrılır). */
  reportMetrics: (m: TableMetrics) => void;
  /** Sığmadığı için gizlenenler (yalnız fit; "+N sütun" bunu sayar). */
  fitHidden: ReadonlySet<string>;
  /** Operatörün "Kolonlar ▾"dan gizlediği kolonlar (türlü tablo; kalıcı). */
  userHidden: ReadonlySet<string>;
  /** 2026-12-18 — `defaultHidden` kolonlar (türlü tablo): sıfırlama düğmesi
   *  userHidden bu kümeye eşitken "değişiklik yok" sayar. */
  defaultHidden: ReadonlySet<string>;
  /** Kolonu gizle (true) / göster (false). Kimlik kolonu reddedilir; türsüz tabloda etkisiz. */
  setColumnHidden: (id: string, hidden: boolean) => void;
  /** v0.10.1516 — kolon sırası (yalnız `reorderable` + columnModel.onChange
   *  verilmiş tabloda; diğer tablolarda null ve başlık sürüklenmez). */
  reorder: DataTableReorder | null;
}

// v0.10.1516 (/traces sütun sırası) — sürükle-bırak + sıfırlama sözleşmesi.
// Sıra columnModel'de yaşar (sayfa sahibi: URL/LS/sunucu tercihi); primitif
// yalnız değişikliği `columnModel.onChange`a iletir. Sabit kolonlar
// (`stickyLeft` ve `kind: 'actions'`) taşınmaz ve hedef olmaz.
export interface DataTableReorder {
  canMove: (id: string) => boolean;
  /** `id`yi `targetId`nin konumuna taşır (moveColumnOnto). */
  moveOnto: (id: string, targetId: string) => void;
  /** Sıra bildirilen kolon sırasına eşit mi. */
  isDefault: boolean;
  /** Bildirilen kolon sırasına döner (gizli küme korunur). */
  reset: () => void;
}

export interface DataTableSelection<T> {
  ids: ReadonlySet<string>;
  isSelected: (row: T) => boolean;
  toggle: (row: T) => void;
  range: (row: T) => void;
  all: () => void;
  clear: () => void;
  mode: 'single' | 'multi';
  getRowId: (row: T) => string;
}

export interface DataTableServer {
  page: number;
  pageSize: number;
  hasMore: boolean;
  onPage: (p: number) => void;
  onSort?: (s: SortState) => void;
}

function localizeHeads<T>(cols: ColumnDef<T>[], lang: Lang): ColumnDef<T>[] {
  let changed = false;
  const out = cols.map(c => {
    const label = typeof c.label === 'string' ? headText(c.label, lang) : c.label;
    if (label === c.label) return c;
    changed = true;
    return { ...c, label };
  });
  return changed ? out : cols;
}

export function useDataTable<T>({ storageKey, columns: givenColumns, rows, initialSort, persistSort = true, sortIds, sortUrlKey, sortUrlOmitInitial = false, serverSort, onSortChange, urlSortFallback, onOpen, searchRef, columnModel, reorderable = false, selection: selectionOpt, server, getRowHref, rowLinkReplace = false }: {
  storageKey: string;
  columns: ColumnDef<T>[];
  rows: T[];
  initialSort?: SortState;
  // persistSort (v0.10.669) — false: sıralama localStorage'dan OKUNMAZ ve
  // YAZILMAZ; URL `s_<storageKey>` yine kazanır, oturum içi tıklama çalışır,
  // yeni ziyaret initialSort'a döner. Traces gibi "en yeni önce" anlamı
  // taşıyan tablolar için; genişlikler etkilenmez. Varsayılan true.
  persistSort?: boolean;
  // sortIds (v0.10.831) — SUNUCUNUN/SAYFANIN kabul ettiği sıralama kimlikleri.
  //
  // Verildiğinde `s_<storageKey>`, urlSortFallback ve localStorage
  // basamaklarının KİMLİĞİ doğrulanır; tanınmayan değer bir sonraki basamağa
  // düşer ve en dipte `initialSort` durur. Reddedilen parametre URL'de
  // BIRAKILIR (inceleme kararı 2026-09-20: yeniden yazmak churn'dü) — durum
  // ve başlık okları zaten etkin sıralamayı gösterir.
  //
  // Operatör-bildirimli gerekçe (/traces): bayat bir
  // `?s_traces-list=startTime.desc` tablonun sıralama durumu oluyordu; hiçbir
  // başlık aktif görünmüyor, sayfanın dt.sort → sunucu çevirici efekti
  // tanımadığı kimlikte erken dönüyor ve sunucu kendi varsayılanıyla
  // çekiyordu. Sessiz ıraksama.
  //
  // OPT-IN, çünkü kolon listesi bir kimlik kümesi DEĞİL: /endpoints hook'a
  // yalnız GÖRÜNÜR kolonları verir ve gizli bir kolona göre sıralama bilerek
  // yaşar. Küme verilmeyen 67 tablo bayt bayt eski davranışta kalır.
  sortIds?: readonly string[];
  // sortUrlKey (v0.10.1267) — sıralamanın URL parametre adı (varsayılan
  // `s_<storageKey>`). Aynı mantıksal tabloyu İKİ storageKey'le (ayrı
  // genişlik setleri) çizen bir sayfa (Rollouts v1/v2 kolon seti) tek
  // paylaşılabilir parametrede buluşur ve sayfa sunucu sorgusunu doğrudan
  // URL'den türetir (`?sort=namespace.asc`).
  sortUrlKey?: string;
  // sortUrlOmitInitial (v0.10.1267) — `initialSort`a eşit sıralama URL'ye
  // YAZILMAZ (parametre silinir: varsayılan görünümün linki temiz) ve
  // parametresiz bir URL'ye gelen geri/ileri durumu `initialSort`a döndürür.
  // persistSort:false ile kullanılır (yoksa parametresizlik localStorage
  // demektir ve bu geri dönüş uygulanmaz).
  sortUrlOmitInitial?: boolean;
  /** v0.10.249 — sıra/gizli modeli (lib/columnModel). Genişlik imzası bildirilen kolonlardan. */
  columnModel?: { value: ColumnModel | null; onChange?: (next: ColumnModel) => void };
  // v0.10.1516 — OPT-IN kolon sırası: başlıklar sürüklenebilir (HTML5 DnD),
  // ⋯ menüsüne "Sütun sırasını sıfırla" gelir. columnModel.onChange şart;
  // verilmeyen tablolar bayt bayt eski davranışta. Genişlik imzası
  // (layoutSig) BİLDİRİLEN kolonlardan — sıra değişince genişlikler kalır.
  reorderable?: boolean;
  /** v0.10.249 — satır seçimi; getRowId zorunlu (indeks anahtarı sıralamada kırılır). */
  selection?: { mode: 'single' | 'multi'; getRowId: (row: T) => string; value?: ReadonlySet<string>; onChange?: (ids: ReadonlySet<string>) => void };
  /** v0.10.249 — sunucu sayfalama/sıralama demeti. */
  server?: DataTableServer;
  // v0.10.939 (tablo standardı T7) — satır = gerçek bağlantı. Verilince
  // `dt.rowLink` / `<DataTableCell>` düz hücreleri `<Link class="row-link">`
  // ile sarar, `rowProps` işaret + yedek tık basar (dosya başı deseni).
  getRowHref?: (row: T) => string | null;
  // v0.10.939 (T7) — URL-parametreli çekmece hedefi (?problem=…): linkler ve
  // yedek tık `replace` ile gezinir, geri tuşu çekmece geçmişiyle dolmaz.
  rowLinkReplace?: boolean;
  // serverSort (v0.8.251) — for server-paged tables (Services first): the
  // ORDER BY runs on the backend, so the hook keeps EVERY piece of the sort
  // UX — URL `s_<storageKey>` param, localStorage persistence, header click /
  // arrow semantics, all identical to client mode — but never reorders rows
  // itself: `sortedRows` is the `rows` prop verbatim. The page watches the
  // returned `sort` (or supplies onSortChange) and re-fetches with it. A
  // column still needs `sortValue` to be click-sortable; in this mode the
  // accessor is never invoked — it's the sortable marker + naturalDir carrier.
  serverSort?: boolean;
  // Fired with the new state on every sort change the hook applies — header
  // click, programmatic setSort, or an inbound URL (back/forward) restore.
  // Alternative to watching the returned `sort` in an effect dep; both see
  // the same state.
  onSortChange?: (s: SortState) => void;
  // Back-compat URL bridge: treated as an inbound URL sort when the
  // `s_<storageKey>` param is absent — ranks ABOVE localStorage (a shared
  // link's intent beats the viewer's personal default) but BELOW
  // `s_<storageKey>`. Services feeds decodeLegacyServicesSort() through this
  // so pre-v0.8.251 `?sort=&dir=` links keep landing on the sender's sort.
  urlSortFallback?: SortState | null;
  // When provided, the table gains app-wide keyboard nav: j/k move row
  // selection, Enter/o open the row (calls onOpen), gg/G jump, Esc clears,
  // and "/" focuses searchRef. Omit for a plain display table. (UX#4)
  onOpen?: (row: T, index: number) => void;
  searchRef?: RefObject<HTMLInputElement | null>;
}): DataTable<T> {
  // Sütun başlığı etkin dilde (sözlük `th.<etiket>`); tanımlar tek dilli sabit
  // kalır, sıralama / genişlik kimliği `id`dir. Çevrilen yoksa aynı dizi.
  const headLang = currentLang();
  const declaredColumns = useMemo(() => localizeHeads(givenColumns, headLang), [givenColumns, headLang]);
  const sortLSKey = dtSortKey(storageKey);
  const widthLSKey = dtWidthKey(storageKey);
  // columnModel: görünür sıra buradan; genişlik imzası (layoutSig) ve LS
  // anahtarı BİLDİRİLEN kolonlardan — bir kolonu gizlemek herkesin
  // genişliklerini sıfırlamaz (audit §9).
  const modelValue = columnModel?.value ?? null;
  const columns = useMemo(() => orderColumnsByModel(declaredColumns, modelValue), [declaredColumns, modelValue]);
  // Sort is shareable (UX#3): the URL param `s_<storageKey>` wins so a copied
  // link reproduces the exact sort; else the urlSortFallback bridge (an OLD
  // URL schema decoded by the page — still link intent, so it outranks the
  // viewer's own default); else the operator's personal localStorage default;
  // else initialSort. Namespaced by storageKey so two tables on one page
  // never collide. Writes hit BOTH the URL (replace — no history spam) and
  // localStorage. Widths stay localStorage-only (per-browser ergonomics, not
  // view state worth sharing).
  const [searchParams, setSearchParams] = useSearchParams();
  const urlKey = sortUrlKey ?? `s_${storageKey}`;
  const urlSort = searchParams.get(urlKey);
  // v0.10.831 — `sortIds` OPT-IN ve kimlik BURADA TÜRETİLMEZ.
  //
  // İlk taslak kümeyi `declaredColumns`tan türetiyordu ve bu /endpoints'in
  // yazılı sözleşmesini kırıyordu (Endpoints.tsx:431-434): o sayfa hook'a
  // YALNIZ görünür kolonları veriyor ve gizlenmiş bir kolona göre sıralama
  // BİLEREK yaşıyor ("serverSort forwards the persisted sort id to the fetch
  // regardless of visibility"). Yani kolon listesi "geçerli kimlikler" kümesi
  // DEĞİL; kümeyi ancak sunucunun ne kabul ettiğini bilen SAYFA verebilir.
  const knownSortSig = sortIds ? sortIds.join('|') : '';
  const [sort, setSortState] = useState<SortState>(() =>
    resolveInitialSort(storageKey, urlSort, initialSort, urlSortFallback, persistSort, sortIds));
  // v0.9.695 — kalıcı genişlikler KOLON TANIMINA MÜHÜRLÜ.
  //
  // İmza, yakalandığı kolon kümesiyle uyuşmuyorsa genişlikler atılıyor.
  // Sürümsüz haldeyken bayat bir harita yeni kolon tanımını sessizce
  // eziyordu — v0.9.660'ın Users düzeltmesi tam bu yüzden operatörün
  // ekranına hiç ulaşmadı (gerekçe: lib/dataTable.ts columnLayoutSig).
  const layoutSig = useMemo(() => columnLayoutSig(declaredColumns), [declaredColumns]);
  // liste şablonu FAZ 3 — türlü tabloda genişlik EKRAN SINIFINA göre
  // (byClass[cls] ?? eski widths); durum {cls, widths} çifti: sınıf değişince
  // o sınıf yüklenir, yazım durumun KENDİ sınıfına (çapraz yazım yok).
  // Türsüz tablo bugünkü okumayla aynen.
  const typedTable = useMemo(() => declaredColumns.some(c => c.type), [declaredColumns]);
  const widthCls = useWidthClass();
  const [wstate, setWState] = useState<{ cls: WidthClass; widths: Record<string, number> }>(() => {
    const stored = getItem<unknown>(widthLSKey, null);
    return { cls: widthCls, widths: typedTable ? readClassWidths(stored, layoutSig, widthCls) : readPersistedWidths(stored, layoutSig) };
  });
  const colWidths = wstate.widths;
  const setColWidths = useCallback((f: ColWidths | ((p: ColWidths) => ColWidths)) => {
    setWState(s => ({ cls: s.cls, widths: typeof f === 'function' ? f(s.widths) : f }));
  }, []);
  useLayoutEffect(() => {
    if (!typedTable || wstate.cls === widthCls) return;
    setWState({ cls: widthCls, widths: readClassWidths(getItem<unknown>(widthLSKey, null), layoutSig, widthCls) });
  }, [typedTable, widthCls, wstate.cls, widthLSKey, layoutSig]);
  const [userHiddenArr, setUserHiddenArr] = useState<string[]>(() =>
    (typedTable ? readPersistedHidden(getItem<unknown>(widthLSKey, null), layoutSig) : []));
  // 2026-12-18 — `defaultHidden` kolonlardan operatörün açtıkları (kalıcı).
  const defaultHiddenIds = useMemo(() => declaredColumns.filter(c => c.defaultHidden).map(c => c.id), [declaredColumns]);
  const [unhiddenArr, setUnhiddenArr] = useState<string[]>(() =>
    (typedTable ? readPersistedUnhidden(getItem<unknown>(widthLSKey, null), defaultHiddenIds) : []));
  // Türlü tablo yalnız OPERATÖR EYLEMİYLE yazar (sürükle, sıfırla, göster/gizle).
  const dirtyRef = useRef(false);
  const clearRef = useRef(false);
  const [metrics, setMetrics] = useState<TableMetrics | null>(null);
  const reportMetrics = useCallback((m: TableMetrics) => {
    setMetrics(prev => (prev && prev.family === m.family && prev.monoFamily === m.monoFamily && prev.sizePx === m.sizePx
      && prev.padX === m.padX && prev.fontsV === m.fontsV ? prev : m));
  }, []);
  // v0.10.1068 — "+N sütun"dan geri açılan kolonlar; genişliklerle AYNI
  // anahtarda ve imzada (kolon tanımı değişince birlikte düşer).
  const [forcedShownArr, setForcedShownArr] = useState<string[]>(() =>
    readPersistedShown(getItem<unknown>(widthLSKey, null), layoutSig));

  // v0.10.831 — kalıcılık OPERATÖRÜN EYLEMİNE bağlı, `sort` state'ine değil.
  //
  // Önceden bu bir efektti ve `sort` her değiştiğinde — MOUNT DAHİL —
  // yazıyordu. Üç sessiz sonucu vardı: (a) paylaşılan bir linkin sıralaması
  // ziyaretçinin KİŞİSEL varsayılanını kalıcı olarak eziyordu, (b) bayat bir
  // kimlik doğrulamayla reddedilince kayıt `initialSort`la eziliyordu —
  // self-heal yalnız URL için vardı, localStorage için YOKTU, (c) kayıt
  // "operatör ne seçti" değil "tablo en son ne gösterdi" oluyordu.
  // Artık tek yazıcı `setSort`: başlık tıklaması, klavye ve sayfanın
  // programatik çağrısı (Inbox ön-ayarları) — hepsi gerçek birer eylem.
  const persist = useCallback((s: SortState) => {
    if (persistSort) setItem(sortLSKey, s); // v0.10.669 — persistSort:false yazmaz
  }, [persistSort, sortLSKey]);
  useEffect(() => {
    if (typedTable) return;
    setItem(widthLSKey, { sig: layoutSig, widths: colWidths, ...(forcedShownArr.length ? { shown: forcedShownArr } : {}) });
  }, [typedTable, colWidths, forcedShownArr, widthLSKey, layoutSig]);
  useEffect(() => {
    if (!typedTable || !dirtyRef.current) return;
    dirtyRef.current = false;
    const clear = clearRef.current;
    clearRef.current = false;
    setItem(widthLSKey, writeClassLayout(getItem<unknown>(widthLSKey, null), layoutSig, wstate.cls, wstate.widths, forcedShownArr, userHiddenArr, clear, unhiddenArr));
  }, [typedTable, wstate, forcedShownArr, userHiddenArr, unhiddenArr, widthLSKey, layoutSig]);

  // v0.10.1267 — ilkel değerler: sayfalar initialSort'u satır içi nesne
  // olarak geçebiliyor; nesneyi bağımlılığa koymak setSort'u her render'da
  // yeniden üretirdi.
  const initSortId = initialSort?.id;
  const initSortDir = initialSort?.dir;
  // Apply a sort to state + URL, then notify the page (serverSort pages
  // re-fetch off this — or off the returned `sort`, same thing).
  const setSort = useCallback((s: SortState) => {
    setSortState(s);
    persist(s); // v0.10.831 — kalıcılık yalnız BURADA (gerçek bir eylem)
    setSearchParams(prev => {
      const next = new URLSearchParams(prev);
      // v0.10.1267 — sortUrlOmitInitial: varsayılan sıra URL'ye yazılmaz.
      const isInitial = sortUrlOmitInitial && initSortId !== undefined && s.id === initSortId && s.dir === initSortDir;
      const v = isInitial ? null : formatSortParam(s);
      if (v) next.set(urlKey, v);
      else next.delete(urlKey);
      return next;
    }, { replace: true });
    onSortChange?.(s);
    server?.onSort?.(s);
  }, [setSearchParams, urlKey, onSortChange, server, persist, sortUrlOmitInitial, initSortId, initSortDir]);

  // Back/forward — or an inbound shared link — changes the URL sort: restore
  // it into state. Guarded to fire only on a genuine difference, which also
  // stops a loop with setSort's own write. onSortChange fires here too so a
  // serverSort page that relies on the callback re-fetches on back/forward.
  //
  // v0.10.831 — `sortIds` verilmişse burada da DOĞRULAMA var: mount kapısını
  // geçen bayat bir kimlik geri/ileri ya da gelen bir linkle ikinci kapıdan
  // sızamaz. Reddedilen parametre URL'de OLDUĞU GİBİ BIRAKILIYOR (inceleme
  // kararı 2026-09-20): yeniden yazmak her bayat linkte fazladan bir URL
  // yazımı demekti ve görünen hiçbir şeyi düzeltmiyordu — durum ve başlık
  // zaten doğru. `knownSortSig` bağımlılık: kümeyi sonradan büyüten bir sayfa
  // ilk turda reddettiği geçerli sıralamayı küme gelince SAHİPLENİR.
  // Kalıcılık burada ÇAĞRILMIYOR — gelen bir link operatörün kişisel
  // varsayılanı değildir.
  useEffect(() => {
    // v0.10.1267 — sortUrlOmitInitial + persistSort:false: parametresiz URL
    // = varsayılan sıra (yazarken sildiğimiz değerin okuma ikizi).
    const fromUrl = parseSortParam(urlSort)
      ?? (urlSort === null && sortUrlOmitInitial && !persistSort && initialSort ? initialSort : null);
    const valid = fromUrl && sortIdKnown(fromUrl.id, sortIds) ? fromUrl : null;
    if (valid && (valid.id !== sort.id || valid.dir !== sort.dir)) {
      setSortState(valid);
      onSortChange?.(valid);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [urlSort, knownSortSig]);

  const toggleSort = useCallback((id: string) => {
    // v0.10.939 (tablo standardı T8) — eylem kolonu sıralanmaz; bir
    // `sortValue` unutulmuş olsa bile (sahte sıralanabilir, T3).
    if (columns.find(c => c.id === id)?.kind === 'actions') return;
    // resolveToggle is the pure half (lib/dataTable.ts): null = column
    // unknown / not sortable → no-op, no state write, no callback.
    const next = resolveToggle(columns, sort, id);
    if (next) setSort(next);
  }, [columns, sort, setSort]);

  // v0.9.988 (D6.5) — Pointer Events. `mousedown`/`mousemove`/`mouseup`
  // üçlüsü dokunmatik bir cihazda HİÇ ateşlemez (tarayıcı yalnız bir
  // TAP'in ardından sentetik mouse olayı üretir; sürükleme üretmez).
  // Yani kolon genişliği 68 tablonun hepsinde telefonda/tablette elle
  // düzeltilemiyordu — TraceWaterfall'da v0.9.983'te kapatılan boşluğun
  // paylaşılan katmandaki eşi. Pointer olayları fare + dokunma + kalemi
  // tek yolla kapsıyor, masaüstü davranışı bit bit aynı kalıyor.
  //
  // `pointercancel` de dinleniyor: dokunmada tarayıcı jesti devralırsa
  // (kaydırma, geri-kaydır) `pointerup` GELMEZ ve dinleyiciler sonsuza
  // dek asılı kalırdı.
  const startResize = useCallback((id: string, e: ReactPointerEvent) => {
    e.preventDefault();
    e.stopPropagation();
    const col = columns.find(c => c.id === id);
    const startX = e.clientX;
    // v0.10.1057 — başlangıç EKRANDAKİ genişlik (başlık hücresi ölçülür).
    // Sığdırılmış bir kolon beyanından dar çizilir (Argo tablosunda Health
    // 110 beyan, 90 çizim); beyandan başlamak ilk harekette kolonu aradaki
    // fark kadar zıplatıyordu. Ölçüm yoksa (jsdom, gizli tablo) eski zincir.
    const th = (e.currentTarget as Element | null)?.closest?.('th');
    const drawn = th ? th.getBoundingClientRect().width : 0;
    const startW = drawn > 0 ? Math.round(drawn) : colWidths[id] ?? col?.width ?? DEFAULT_W;
    // FAZ 3 — türlü kırpılmaz kolon tabanının altına sürüklenmez.
    const min = col?.type ? dragFloorPx(col, metrics ?? FALLBACK_METRICS, !!col.sortValue, DEFAULT_MIN) : col?.minWidth ?? DEFAULT_MIN;
    let moved = false;
    const onMove = (ev: PointerEvent) => {
      if (ev.clientX !== startX) moved = true;
      const w = Math.max(min, startW + (ev.clientX - startX));
      dirtyRef.current = true;
      setColWidths(s => ({ ...s, [id]: w }));
    };
    // v0.10.1057 — sürüklemenin ardından gelen TIK yutulur. Bırakma tutamağın
    // dışında ama aynı başlığın içinde olunca tık ortak ataya (`th`) düşüyor
    // ve sıralamayı çeviriyordu: operatör genişletmeye çalışırken tablo
    // yeniden sıralanıyordu (Argo tablosunda tekrarlandı). Yalnız gerçek
    // sürüklemede; düz tık / çift tık (sıfırla) etkilenmez.
    const swallowClick = (ev: MouseEvent) => { ev.stopPropagation(); ev.preventDefault(); };
    const onUp = () => {
      window.removeEventListener('pointermove', onMove);
      window.removeEventListener('pointerup', onUp);
      window.removeEventListener('pointercancel', onUp);
      if (moved) {
        window.addEventListener('click', swallowClick, { capture: true, once: true });
        window.setTimeout(() => window.removeEventListener('click', swallowClick, { capture: true }), 0);
      }
    };
    window.addEventListener('pointermove', onMove);
    window.addEventListener('pointerup', onUp);
    window.addEventListener('pointercancel', onUp);
  }, [columns, colWidths, metrics, setColWidths]);

  const resizeBy = useCallback((id: string, deltaPx: number) => {
    const col = columns.find(c => c.id === id);
    const min = col?.type ? dragFloorPx(col, metrics ?? FALLBACK_METRICS, !!col.sortValue, DEFAULT_MIN) : col?.minWidth ?? DEFAULT_MIN;
    dirtyRef.current = true;
    setColWidths(prev => ({ ...prev, [id]: Math.max(min, (prev[id] ?? Math.max(col?.width ?? DEFAULT_W, col?.headPx ?? 0)) + deltaPx) }));
  }, [columns, metrics, setColWidths]);
  // v0.10.1068 — sıfırlama geri açılan kolonları da otomatiğe bırakır.
  // FAZ 3 — türlü tabloda kullanıcı gizlemesi ve tüm sınıflar da temizlenir.
  const resetLayout = useCallback(() => {
    dirtyRef.current = true;
    clearRef.current = true;
    setColWidths({});
    setForcedShownArr([]);
    setUserHiddenArr(prev => (prev.length ? [] : prev));
    setUnhiddenArr(prev => (prev.length ? [] : prev));
  }, [setColWidths]);
  const setColumnShown = useCallback((id: string, on: boolean) => {
    dirtyRef.current = true;
    setForcedShownArr(prev => (on ? (prev.includes(id) ? prev : [...prev, id]) : prev.filter(x => x !== id)));
  }, []);

  // serverSort mode returns `rows` verbatim (reference-equal) — the
  // backend's ORDER BY already shaped the page; see computeSortedRows.
  const sortedRows = useMemo(
    () => computeSortedRows(rows, columns, sort, !!serverSort),
    [rows, sort, columns, serverSort],
  );

  // App-wide keyboard nav (UX#4). useTableNav owns the selected index + j/k/
  // gg/G/Enter/o/Esc bindings + auto-scroll; inert when onOpen is absent (no
  // bindings) so a plain display table doesn't capture the keys. "/" focuses
  // the page filter when both onOpen + searchRef are supplied.
  // v0.10.249 — sunucu demeti: son satırda j → sonraki sayfa, ilk satırda
  // k → önceki (onPageBoundary v0.9.1018; Traces hiç bağlamamıştı).
  const onPageBoundary = useCallback((dir: 'next' | 'prev') => {
    if (!server) return false;
    if (dir === 'next' && server.hasMore) { server.onPage(server.page + 1); return true; }
    if (dir === 'prev' && server.page > 0) { server.onPage(server.page - 1); return true; }
    return false;
  }, [server]);
  const nav = useTableNav<T>(sortedRows, { onOpen, enabled: !!onOpen, pageId: storageKey, onPageBoundary: server ? onPageBoundary : undefined });
  // v0.10.249 — satır seçimi: kontrollü (value/onChange) ya da iç durum.
  const [selInner, setSelInner] = useState<SelectionState>(EMPTY_SELECTION);
  const selIds = selectionOpt?.value ?? selInner.ids;
  const orderedIds = useMemo(
    () => (selectionOpt ? sortedRows.map(r => selectionOpt.getRowId(r)) : []),
    [sortedRows, selectionOpt],
  );
  const applySel = useCallback((next: SelectionState) => {
    setSelInner(next);
    selectionOpt?.onChange?.(next.ids);
  }, [selectionOpt]);
  useEffect(() => {
    if (!selectionOpt) return;
    const pruned = pruneSelection(selInner, orderedIds);
    if (pruned !== selInner) applySel(pruned);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [orderedIds]);
  const selectionApi = useMemo<DataTableSelection<T> | null>(() => {
    if (!selectionOpt) return null;
    const cur = (): SelectionState => ({ ids: selIds, anchor: selInner.anchor });
    return {
      ids: selIds,
      mode: selectionOpt.mode,
      getRowId: selectionOpt.getRowId,
      isSelected: row => selIds.has(selectionOpt.getRowId(row)),
      toggle: row => applySel(toggleRow(cur(), selectionOpt.getRowId(row), selectionOpt.mode)),
      range: row => applySel(selectionOpt.mode === 'multi'
        ? rangeSelect(cur(), orderedIds, selectionOpt.getRowId(row))
        : toggleRow(cur(), selectionOpt.getRowId(row), 'single')),
      all: () => { if (selectionOpt.mode === 'multi') applySel(selectAll(orderedIds)); },
      clear: () => applySel(EMPTY_SELECTION),
    };
  }, [selectionOpt, selIds, selInner.anchor, orderedIds, applySel]);
  useShortcuts(
    onOpen && searchRef
      ? [{ keys: '/', label: uiT('ui.m.focusFilter'), group: 'Lists', handler: () => searchRef.current?.focus() }]
      : [],
    [onOpen, searchRef, storageKey],
  );
  // v0.9.926 — satır KENDİ tablosunun kimliğini de taşıyor. Oto-kaydırma
  // eskiden `document.querySelector('[data-row-idx=N]')` ile belgedeki
  // İLK eşleşeni buluyordu: iki tablolu bir sayfada j/k bir tabloda
  // seçim yaparken kaydırma DİĞERİNDE oluyordu. Kimliği satıra basmak,
  // sarmalayıcıya basmaktan daha ucuz (sayfaların `<div>`ine dokunmuyor).
  const openable = !!onOpen;
  const navigate = useNavigate();
  // v0.10.939 (tablo standardı T7) — `rowProps(i)` satırsız çağrı uyarısı
  // tablo başına BİR kez (her satır × her render konsolu boğardı).
  const warnedRowArg = useRef(false);
  const rowProps = useCallback(
    (index: number, rowArg?: T): RowProps => {
      /* v0.10.939 (tablo standardı T7) — getRowHref'li tabloda satır AÇIKÇA
         verilmeli: `sortedRows[index]` gruplu/süzülmüş/sayfalanmış listede
         başka bir satırdır ve yedek tık sessizce YANLIŞ href'e gider.
         Geliştirmede sesli (üretim paketinde bu dal yok). */
      if (import.meta.env.DEV && getRowHref && rowArg === undefined && !warnedRowArg.current) {
        warnedRowArg.current = true;
        console.error(`useDataTable(${storageKey}): getRowHref'li tabloda rowProps(i, row) — satırı açıkça verin; `
          + 'rowProps(i) dt.sortedRows[i]\'yi varsayar (gruplu/süzülmüş listede yanlış satır).');
      }
      const row = rowArg !== undefined ? rowArg : sortedRows[index];
      /* v0.10.939 (tablo standardı T2) — TEK seçili görünüm: klavye imleci
         (nav.selected) YA DA seçim API'sinin seçili saydığı satır. */
      const selected = nav.selected === index
        || (selectionApi !== null && row !== undefined && selectionApi.isSelected(row));
      const base: RowProps = {
        'data-row-idx': index,
        'data-table-id': storageKey,
        /* v0.10.933 (tablo standardı T2) — anahtar YALNIZ onOpen'lı tabloda
           basılır: `'data-row-action': undefined` yayılsaydı, yayılım sırası
           satırdaki açık bir işareti (rowClickHandlers vb.) sıfırlayabilirdi. */
        ...(openable ? { 'data-row-action': true as const } : {}),
        className: selected ? 'row-selected' : undefined,
      };
      /* v0.10.939 (tablo standardı T7) — getRowHref'li satır: işaret + YEDEK
         fare işleyicisi, lib/utils `rowClickHandlers`tan (Services'in
         yardımcısı): etkileşimli öğeden gelen olay yok sayılır, ⌘/Ctrl/Shift
         ve orta tık yeni sekme. Link hücreleri kendi tıkını durdurur (rowLink
         onClick); buraya yalnız ownLink/eylem hücresinin boşluğu düşer. */
      const href = getRowHref && row !== undefined ? getRowHref(row) : null;
      if (!href) return base;
      return {
        ...base,
        ...rowClickHandlers(href, () => navigate(href, { replace: rowLinkReplace })),
      };
    },
    [nav, storageKey, openable, sortedRows, getRowHref, navigate, rowLinkReplace, selectionApi],
  );

  // v0.9.988 (D6.1) — dar ekran süzgeci. `narrow` false olduğu sürece
  // liste bugünkü `!headerHidden` süzgeciyle BİREBİR aynı; hiçbir kolon
  // `mobileHide` taşımadığı için bu sürümde telefonda da aynı.
  // v0.10.939 — karar saf çekirdekte (visibleColumns); süzgeç ColumnDef
  // ÖĞELERİNİ korur ki hücre bayrakları tipte kaybolmasın.
  const narrow = useIsNarrow();
  const visible = useMemo(() => {
    const keep = new Set<DataTableColumn<T>>(visibleColumns(columns, narrow));
    return columns.filter(c => keep.has(c));
  }, [columns, narrow]);

  // ── v0.10.939 (tablo standardı dilim 2) — hücre sözleşmesi ─────────────
  // Bayraklar BİLDİRİLEN kolondan okunur (columnModel gizlese de tanım aynı).
  const colById = useMemo(() => new Map(declaredColumns.map(c => [c.id, c])), [declaredColumns]);
  // T7 — satırın TEK Tab durağı: görünür sırada ilk sarılabilir kolon.
  const firstLinkColId = useMemo(
    () => visible.find(c => !c.ownLink && c.kind !== 'actions')?.id ?? null,
    [visible],
  );
  const linkHref = useCallback((row: T, colId: string): string | null => {
    if (!getRowHref) return null;
    const c = colById.get(colId);
    if (!c || c.ownLink || c.kind === 'actions') return null;
    return getRowHref(row) || null;
  }, [getRowHref, colById]);
  const rowLink = useCallback((row: T, colId: string): RowLinkProps | null => {
    const href = linkHref(row, colId);
    if (!href) return null;
    return {
      to: href,
      className: 'row-link',
      ...(colId === firstLinkColId ? {} : { tabIndex: -1 as const }),
      ...(rowLinkReplace ? { replace: true } : {}),
      onClick: stopRowClick,
    };
  }, [linkHref, firstLinkColId, rowLinkReplace]);
  const cellProps = useCallback((row: T, colId: string, value?: unknown): CellProps => {
    const c = colById.get(colId);
    if (!c) return {};
    const actions = c.kind === 'actions';
    // FAZ 3 — türlü kolonda açık bayrak > tür varsayılanı; türsüzde aynen.
    const f = c.type ? resolveColumnFlags(c) : c;
    const trunc = f.truncate ?? 'end';
    const tone = !actions && c.tone ? c.tone(row) : undefined;
    // v0.10.939 (tablo standardı T7) — `row-cell` BURADA YOK: sınıf "dolgu
    // linke" demek ve linki çizen <DataTableCell> basar. cellProps'u elle
    // yayan (linksiz) bir hücre dolgusunu kaybetmesin.
    const className = [
      f.numeric && !actions ? 'num' : '',
      f.mono && !actions ? 'mono' : '',
      tone ? TONE_CLASS[tone] : '',
      trunc === 'wrap' && !actions ? 'cell-wrap' : '',
      // v0.10.939 (tablo standardı T8) — `col-actions` (kolon türü); içteki
      // `.cell-actions` sarmalayıcısı (td > .cell-actions) ayrı bir şey.
      actions ? 'col-actions' : '',
    ].filter(Boolean).join(' ');
    const out: CellProps = {};
    if (className) out.className = className;
    // v0.10.939 (tablo standardı T11) — sayı kırpılmaz (sağa yaslı kısa
    // değer): `numeric` kolonda ipucu yalnız `truncate` AÇIKÇA verilmişse.
    // Kimlik / mono / middle kolonları ipucunu tutar.
    const titled = !f.numeric || f.truncate !== undefined || !!f.mono;
    if (!actions && titled && trunc !== 'wrap' && typeof value === 'string' && value !== '') out.title = value;
    return out;
  }, [colById]);

  // ── v0.10.1068 — bütçeli sığdırma (lib/dataTable.ts "BÜTÇELİ SIĞDIRMA") ──
  // Ölçüm DataTableColgroup'ta (kap ResizeObserver'ı), karar BURADA: başlık
  // (gizlenen <th>, "+N sütun"), colgroup ve durum satırı aynı sonucu okusun.
  const [layout, setLayout] = useState<{ px: number; fixed: number }>({ px: 0, fixed: 0 });
  const reportLayout = useCallback((px: number, fixed: number) => {
    setLayout(prev => (prev.px === px && prev.fixed === fixed ? prev : { px, fixed }));
  }, []);
  const forcedShown = useMemo(() => new Set(forcedShownArr), [forcedShownArr]);
  const typed = useMemo(() => visible.some(c => c.type), [visible]);
  const userHidden = useMemo(
    () => new Set(typed ? effectiveUserHidden(userHiddenArr, defaultHiddenIds, unhiddenArr) : []),
    [typed, userHiddenArr, defaultHiddenIds, unhiddenArr]);
  const defaultHidden = useMemo(() => new Set(typed ? defaultHiddenIds : []), [typed, defaultHiddenIds]);
  // Etkin sıralamanın kolonu sığdıkça gizlenmez (`keep`).
  const fit = useMemo(() => fitKeepingSorted(keep => {
    if (!layout.px) return null; // 0 = ölçüm yok (jsdom, ilk mount): fail-open
    if (typed) {
      // FAZ 3 — tür tabanlı sıra (lib/dataTable.ts fitTypedColumnWidths);
      // kullanıcının gizledikleri sığdırmaya hiç girmez.
      const fitCols = visible.filter(c => !userHidden.has(c.id));
      return fitTypedColumnWidths(
        buildTypedFitInputs(fitCols, colWidths, forcedShown, metrics ?? FALLBACK_METRICS, DEFAULT_W)
          .map(c => ({ ...c, priority: sortedPriority(c.priority, keep && c.id === sort.id) })),
        layout.fixed,
        layout.px,
        lastIsWideActions(fitCols) ? 0 : HIDDEN_AFFORD_PX,
      );
    }
    const flexId = pickFlexColumn(visible, DEFAULT_W);
    return fitColumnWidths(
      visible.map((c, i) => ({
        id: c.id,
        px: colWidths[c.id] ?? (c.flex ? null : Math.max(c.width ?? DEFAULT_W, c.headPx ?? 0)),
        min: Math.min(fitFloor({ ...c, flex: c.flex || c.id === flexId }, DEFAULT_W), colWidths[c.id] ?? Infinity),
        // v0.10.1057 — sürüklenen kolon; v0.10.1068: sığmazsa en son küçülür.
        pinned: colWidths[c.id] != null,
        flex: c.id === flexId && !c.flex,
        priority: sortedPriority(defaultPriority(c, i === 0, c.id === flexId), keep && c.id === sort.id),
        forceShow: forcedShown.has(c.id),
        afford: c.hiddenAffordPx,
      })),
      layout.fixed,
      layout.px,
      // Son kolon geniş bir eylem kolonuysa (etiketsiz başlık) tetik oraya
      // zaten sığar; pay ayrılmaz.
      lastIsWideActions(visible) ? 0 : HIDDEN_AFFORD_PX,
    );
  }, sort.id), [layout, visible, colWidths, forcedShown, typed, userHidden, metrics, sort.id]);
  const fitHidden = useMemo(() => new Set(fit?.hidden ?? []), [fit]);
  // Çizimde gizlenen = sığmayan ∪ kullanıcının gizlediği (türsüzde yalnız sığmayan).
  const hiddenColumnIds = useMemo(
    () => (userHidden.size ? new Set([...fitHidden, ...visible.filter(c => userHidden.has(c.id)).map(c => c.id)]) : fitHidden),
    [fitHidden, userHidden, visible],
  );
  const setColumnHidden = useCallback((id: string, on: boolean) => {
    if (!typed) return;
    const col = visible.find(c => c.id === id);
    // Kimlik (ilk görünür kolon ya da hideable:false) gizlenemez.
    if (on && (!col || visible[0]?.id === id || col.hideable === false)) return;
    dirtyRef.current = true;
    if (col?.defaultHidden) {
      // Varsayılan gizli kolon: seçim `unhidden`da (açık = listede).
      setUnhiddenArr(prev => (on ? prev.filter(x => x !== id) : (prev.includes(id) ? prev : [...prev, id])));
      if (!on) setUserHiddenArr(prev => (prev.includes(id) ? prev.filter(x => x !== id) : prev));
      return;
    }
    setUserHiddenArr(prev => (on ? (prev.includes(id) ? prev : [...prev, id]) : prev.filter(x => x !== id)));
  }, [typed, visible]);
  const shownColumns = useMemo(
    () => (hiddenColumnIds.size ? visible.filter(c => !hiddenColumnIds.has(c.id)) : visible),
    [visible, hiddenColumnIds],
  );

  // v0.10.1516 — sıra sözleşmesi (yalnız opt-in tabloda).
  const onModelChange = columnModel?.onChange;
  const reorder = useMemo<DataTableReorder | null>(() => {
    if (!reorderable || !onModelChange) return null;
    const pinned = new Set(declaredColumns.filter(c => c.stickyLeft || c.kind === 'actions').map(c => c.id));
    const declaredIds = declaredColumns.map(c => c.id);
    const base: ColumnModel = modelValue ?? { v: 1, order: declaredIds, hidden: [], sig: storageKey };
    // Görünür sıra (orderColumnsByModel) + modelde olmayan gizliler sonda.
    const current = [...columns.map(c => c.id), ...base.order.filter(id => !columns.some(c => c.id === id))];
    return {
      canMove: id => !pinned.has(id) && declaredIds.includes(id),
      moveOnto: (id, targetId) => {
        const next = moveColumnOnto(current, id, targetId, pinned);
        if (next !== current) onModelChange({ ...base, order: [...next] });
      },
      isDefault: columns.map(c => c.id).join(',') === declaredIds.filter(id => columns.some(c => c.id === id)).join(','),
      reset: () => onModelChange({ ...base, order: declaredIds }),
    };
  }, [reorderable, onModelChange, declaredColumns, modelValue, columns, storageKey]);

  return {
    storageKey, columns, visibleColumns: visible, narrow, sortedRows, sort, toggleSort, setSort, colWidths, startResize, resizeBy, resetLayout, nav, rowProps,
    allColumns: declaredColumns, selection: selectionApi, server: server ?? null, getRowHref: getRowHref ?? null,
    tableProps: TABLE_PROPS, cellProps, rowLink,
    fit, hiddenColumnIds, shownColumns, forcedShown, setColumnShown, reportLayout, reorder,
    typed, reportMetrics, fitHidden, userHidden, defaultHidden, setColumnHidden,
  };
}

// resolveInitialSort — the precedence the hook restores a sort with, hoisted
// so a page can ask the SAME question before the hook exists.
//
// v0.9.319 — serverSort pages have a chicken-and-egg problem: the fetch needs
// the sort, but the sort lives in a hook that needs the fetched rows. The
// Inbox resolves it by seeding its query state from this function, so the
// first request and the header arrow agree at mount. Duplicating the
// precedence at the call site instead would drift the moment this order
// changes.
//
// Order: URL `s_<storageKey>` (a shared link reproduces the sender's sort) >
// urlSortFallback (an older URL schema the page decoded — still link intent) >
// localStorage (the viewer's personal default) > initialSort.
//
// v0.10.669 — persist=false: localStorage basamağı atlanır (URL > fallback >
// initialSort). Traces "her ziyarette start time desc" için.
// v0.10.831 — `knownSortIds`: SAYFANIN beyan ettiği kabul edilebilir sıralama
// kimlikleri (hook'ta `sortIds` prop'u). Verildiğinde her basamak (URL /
// köprü / localStorage) kimliğe göre DOĞRULANIR ve tanınmayan değer bir
// sonraki basamağa düşer; en sonda sayfanın kendi `initialSort`u durur —
// tablo asla "sırasız" görünmez. Verilmezse davranış bayt bayt eskisi
// (lib/dataTable sortIdKnown). Küme KOLON LİSTESİNDEN TÜRETİLMEZ: /endpoints
// hook'a yalnız görünür kolonları verir ve gizli kolona göre sıralama bilerek
// yaşar (Endpoints.tsx:431-434).
export function resolveInitialSort(
  storageKey: string,
  urlSort: string | null,
  initialSort?: SortState,
  urlSortFallback?: SortState | null,
  persist = true,
  knownSortIds?: readonly string[],
): SortState {
  const fallback = initialSort ?? { id: null, dir: 'desc' };
  const ok = (s: SortState | null | undefined): SortState | null =>
    (s && sortIdKnown(s.id, knownSortIds) ? s : null);
  return ok(parseSortParam(urlSort)) ?? ok(urlSortFallback)
    ?? ok(persist ? getItem<SortState>(dtSortKey(storageKey), fallback) : null)
    ?? fallback;
}

// ColResizeHandle — drop-in resize grip for tables that keep their OWN
// <th>s (e.g. server-sorted Services, non-sortable LogTable) but still
// want the shared column-resize behaviour. The host <th> must be
// position:relative so the absolutely-positioned .col-resize-handle (see
// globals.css) anchors to its right edge. mousedown starts the drag;
// click is stopped so the handle can live inside a sort-on-click <th>
// without triggering a sort. (v0.7.54)
// v0.9.662 — ÇİFT TIK düzeni sıfırlar.
//
// Sürüklenen genişlik localStorage'a yazılıyor ve kalıcı. O genişlik
// tabloyu ekrandan taşırırsa operatörün geri dönüş yolu yoktu — v0.9.660'ta
// Users tablosunda tam bu oldu (kolon 0'a çöktü, tablo taştı). Kurtuluş
// yolu HATANIN YAPILDIĞI yerde duruyor: tutamağın kendisi.
//
// Burada olmasının sebebi kapsam: tutamak TEK paylaşılan bileşen, yani bu
// tek satır useDataTable kullanan HER tabloyu kapsıyor. Sayfa başına buton
// eklemek 40 dosyalık bir süpürme olurdu ve yarısı unutulurdu.
export function ColResizeHandle<T>({ dt, colId }: { dt: DataTable<T>; colId: string }) {
  // v0.9.988 (D6.5) — `onPointerDown`. `touch-action: none` CSS'te
  // (`.col-resize-handle`): onsuz tarayıcı ilk parmak hareketinde
  // jesti KAYDIRMA olarak devralır ve `pointermove`ları kesip
  // `pointercancel` atar — yani olay dinlense bile sürükleme olmaz.
  return <span className="col-resize-handle"
    onPointerDown={e => dt.startResize(colId, e)}
    onDoubleClick={e => { e.stopPropagation(); dt.resetLayout(); }}
    onClick={e => e.stopPropagation()}
    title={uiT('ui.m.dragToResizeDoubleClickTo3')} />;
}

// DataTableColgroup — emits the <colgroup> that makes table-layout:fixed
// respect (and resize) per-column widths. `leading` is the px width of any
// leading non-data columns (expand chevron, checkbox) rendered before the
// managed columns; `trailing` is the same for non-data columns rendered
// after them (actions cell, "+ Add column" manager — v0.8.306).
//
// v0.9.1030 — kaba-sığdırma. `table-layout:fixed` bir tablo, kolon
// genişliklerinin toplamı `width:100%`ü aşarsa yine de büyür; is-fit kap
// masaüstünde `overflow: visible` (D2.1) olduğundan taşma `#content`e
// çıkıp SAYFAYI yatay kaydırıyordu (operatör: /inbox "iframe gibi").
// Kap ResizeObserver ile ölçülür; YALNIZ yatay kaydırmayan kapta
// (getComputedStyle overflowX === 'visible') fitColumnWidths devreye
// girer. Kaydıran kaplar (is-fit dışı geniş tablolar, ≤1024 D2 bandı)
// ve ölçümün olmadığı ortamlar (jsdom) beyan genişlikleriyle AYNEN
// kalır — sığdırma saf çekirdekte, tablo-güdümlü testle.
export function DataTableColgroup<T>({ dt, leading, trailing }: { dt: DataTable<T>; leading?: number[]; trailing?: number[] }) {
  const ref = useRef<HTMLTableColElement | null>(null);
  // v0.10.387 (dış skill denetimi C10) — çağıran satır içi dizi geçiyor
  // (`leading={[24]}`), yani her render yeni referans ve memo hiç isabet
  // etmiyordu; bağımlılık PRİMİTİF toplam (rerender-memo-with-default-value).
  const fixedPx = (leading ?? []).reduce((s, w) => s + w, 0) + (trailing ?? []).reduce((s, w) => s + w, 0);
  const { reportLayout, reportMetrics, typed, narrow } = dt;
  // FAZ 3 — türlü tablonun fontu TABLO öğesinden bir kez okunur (hücre değil);
  // dolgu yoğunluk haritasından. Yoğunluk, dar ekran ya da font yüklenince yeniden.
  const density = useDensity();
  const fontsV = useSyncExternalStore(subscribeFonts, getFontsVersion, () => 0);
  useEffect(() => {
    if (!typed) return;
    const table = ref.current?.closest('table');
    if (table) reportMetrics(readTableMetrics(table, cellPadX(density, narrow), fontsV));
  }, [typed, density, narrow, fontsV, reportMetrics]);
  useEffect(() => {
    // v0.10.357 — Operator-reported (Traces: "sağa sola kaydırma olmasın, bir
    // türlü düzeltemedik"): sanal tablonun kabı `.vt-scroll`, `.table-wrap`
    // değil → closest null → sığdırma sanal tabloda HİÇ devreye girmiyordu;
    // v0.9.1334'ün "muhafaza kaldırıldı" düzeltmesi VirtualTable'a ulaşmadı
    // (tested-but-unreachable sınıfı, ikinci kez). İki kap da ölçülür. Üçüncüsü `.dt-box`: ortak tablonun
    // (coremetry/DataTable) ve kart içinde elle çizilen tabloların çerçevesiz
    // kabı; o yokken bu tablolar hiç sığdırılmıyor, sayfa yana kayıyordu.
    const wrap = ref.current?.closest('.table-wrap, .vt-scroll, .dt-box');
    if (!wrap || typeof ResizeObserver === 'undefined') return;
    // v0.9.1334 — MUHAFAZA KALDIRILDI, sığdırma her kapta ölçülüyor.
    //
    // Eskisi `getComputedStyle(wrap).overflowX !== 'visible'` ise
    // sığdırmayı KAPATIYORDU. O gün (v0.9.1030) doğruydu: sığdırma
    // `is-fit` kaplar için yazılmıştı ve onlar masaüstünde
    // `overflow: visible` taşıyordu. Ama v0.9.1078'de (operatör kararı,
    // yüzen şeritler) `is-fit`in `overflow: visible` kaçışı SÖKÜLDÜ ve
    // artık HER `.table-wrap` `overflow-x: auto` (globals.css:1157).
    // Yani muhafaza o günden beri HER ZAMAN kapatıyor: fitColumnWidths
    // üretimde ULAŞILAMAZ hale geldi. dataTableFit.test.ts saf çekirdeği
    // yeşil tutuyordu — hiçbir şey onun ULAŞILDIĞINI pinlemiyordu.
    //
    // Operatör aynı şikâyeti İKİ KEZ bildirdi: v0.9.1030 ("/inbox iframe
    // gibi") ve 2026-08-24 ("neden sayfa yatayda kayıyor"). İkincisinin
    // sebebi birincinin çaresinin kapatılmasıydı.
    //
    // NİYE GÜVENLİ: fitColumnWidths sığan tabloya DOKUNMUYOR (boş sonuç,
    // beyan genişlikler aynen). Ölçüm yoksa (jsdom, ilk mount) `null`:
    // fail-open.
    //
    // v0.10.1068 — ölçüm HOOK'a raporlanır (dt.reportLayout): sığdırma
    // kararı (genişlikler + gizlenen kolonlar) başlıkla, durum satırıyla ve
    // "+N sütun" tetiğiyle ORTAK olmalı; colgroup'ta kalsaydı başlık
    // gizlenen kolonu bilemezdi.
    // Kabın kendi dolgusu tabloya ait değil (Loglar'da 24 px): düşülmezse taban o kadar aşağı iner.
    const pad = () => { const c = getComputedStyle(wrap); return (parseFloat(c.paddingLeft) || 0) + (parseFloat(c.paddingRight) || 0); };
    const measure = () => reportLayout(wrap.clientWidth - (wrap.clientWidth ? pad() : 0), fixedPx);
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(wrap);
    return () => ro.disconnect();
  }, [reportLayout, fixedPx]);

  // v0.10.1068 — kırpılan hücreye TAM metin ipucu. Taban kural (`tbody td`
  // nowrap + ellipsis) "…" basıyor ama elle çizilen hücrelerin çoğu `title`
  // taşımıyordu: kırpılan değer hiçbir yoldan okunamıyordu. Tek dinleyici
  // tablo başına (her hücreye değil); yalnız GERÇEKTEN kırpılmış ve kendi
  // `title`ı olmayan hücreye yazılır, sığınca geri alınır.
  useEffect(() => {
    const table = ref.current?.closest('table');
    if (!table) return;
    const onOver = (e: Event) => autoTitle(e.target);
    table.addEventListener('mouseover', onOver);
    return () => table.removeEventListener('mouseover', onOver);
  }, []);

  // v0.10.1068 — gizlenen kolonun GÖVDE hücresi. Sayfalar `<td>`leri elle
  // basıyor (~100 tablo); her birine "bu kolon gizli mi" sordurmak yerine
  // primitif, TAM hücre sayılı satırlarda o sıradaki hücreyi CSS ile düşürür
  // (`display: none` hücreyi tablo ızgarasından çıkarır, sonrakiler kayar).
  // `:nth-last-child` eşi satırın hücre SAYISINI da doğrular: colSpan'lı
  // detay / durum satırı ve elle çizilmiş eksik satır etkilenmez. Elle
  // `<thead>` basan (resize-only) tablolarda başlık hücresi de aynı kuralla
  // düşer; DataTableHead gizleneni zaten basmaz.
  const fitId = useId().replace(/[^a-zA-Z0-9_-]/g, '');
  const nLead = (leading ?? []).length;
  const nCells = nLead + dt.visibleColumns.length + (trailing ?? []).length;
  const last = dt.shownColumns[dt.shownColumns.length - 1];
  const lastFlags = last?.type ? resolveColumnFlags(last) : last;
  const padId = dt.fitHidden.size > 0 && last && last.kind !== 'actions' && (lastFlags?.align ?? (lastFlags?.numeric ? 'right' : 'left')) === 'right'
    ? last.id : undefined;
  const hideCss = useMemo(
    () => hiddenCellCss(fitId, nLead, nCells, dt.visibleColumns.map(c => c.id), dt.hiddenColumnIds, padId),
    [fitId, nLead, nCells, dt.visibleColumns, dt.hiddenColumnIds, padId],
  );
  useLayoutEffect(() => {
    if (!hideCss) return;
    const el = document.createElement('style');
    el.setAttribute('data-dt-fit', fitId);
    el.textContent = hideCss;
    document.head.appendChild(el);
    return () => el.remove();
  }, [hideCss, fitId]);

  const fitted = dt.fit;
  return (
    <colgroup ref={ref} data-dt-fit={fitId}>
      {(leading ?? []).map((w, i) => <col key={`lead-${i}`} style={{ width: w }} />)}
      {dt.shownColumns.map(c => {
        // v0.9.542 — flex kolon SÜRÜKLENMEDİYSE 'auto': table-layout:fixed
        // artan genişliği ona verir, diğerleri kendi genişliğinde kalır.
        // Sürüklendiği an colWidths dolar ve sabit genişliğe döner.
        // v0.10.1068 — flex beyan etmemiş tabloda seçilen metin kolonu da
        // küme kaba sığmadığında 'auto' (fitted.auto) olur.
        const w = fitted?.widths[c.id]
          ?? (fitted?.auto === c.id ? 'auto' : undefined)
          ?? dt.colWidths[c.id] ?? (c.flex ? 'auto' : Math.max(c.width ?? DEFAULT_W, c.headPx ?? 0));
        return <col key={c.id} style={{ width: w }} />;
      })}
      {(trailing ?? []).map((w, i) => <col key={`trail-${i}`} style={{ width: w }} />)}
      {/* v0.10.1068 — gizlenen her kolon için sonda 0 px'lik YUVA. Sayfaların
          açılır/detay satırı `colSpan`ı tüm kolonları sayar (ör. 10); yuva
          olmasa ızgara o satır açılınca fazladan 'auto' kolon kazanıyor ve
          esneyen kolonun genişliğini onunla bölüşüyordu (Exceptions: 200 →
          100 px). Normal satırda bu kolonlarda hücre yok (gizlenen hücre
          `display: none`), genişlik 0. */}
      {Array.from({ length: dt.visibleColumns.length - dt.shownColumns.length }, (_, i) => (
        <col key={`hidden-slot-${i}`} data-dt-hidden-slot="" style={{ width: 0 }} />
      ))}
    </colgroup>
  );
}

// autoTitle — kırpılmış hücreye (ya da içindeki satır linkine) tam metni
// `title` olarak yazar; kendi `title`ı olan hücreye dokunmaz.
function autoTitle(target: EventTarget | null) {
  const cell = (target as Element | null)?.closest?.('td, th');
  if (!(cell instanceof HTMLElement)) return;
  if (cell.hasAttribute('title') && !cell.hasAttribute('data-auto-title')) return;
  const inner = cell.firstElementChild as HTMLElement | null;
  const clipped = cell.scrollWidth > cell.clientWidth + 1
    || (!!inner && inner.scrollWidth > inner.clientWidth + 1);
  const text = clipped ? (cell.innerText || cell.textContent || '').trim() : '';
  if (text) {
    cell.setAttribute('title', text);
    cell.setAttribute('data-auto-title', '');
  } else if (cell.hasAttribute('data-auto-title')) {
    cell.removeAttribute('title');
    cell.removeAttribute('data-auto-title');
  }
}

// (ResetLayoutButton — v0.9.660 → v0.10.939 SİLİNDİ. Sayfa başına "Reset
// columns" düğmesi 123 tablonun 18'inde, her birinde başka bir yerdeydi;
// sıfırlama artık DataTableHead'in ⋯ menüsünde, HER tabloda aynı yerde —
// HeadMenu.tsx. Uyum katmanı bırakılmadı.)

// DataTableHead — the full <thead><tr> built from the column defs: each
// sortable column is clickable (▲▼↕ glyph + aria-sort, matching the
// house .sortable/.sorted CSS) and every column gets a right-edge resize
// handle. `leading` slots in any non-data header cells (e.g. expand col);
// `trailing` slots them AFTER the managed columns — the caller owns that
// <th>, so a dropdown affordance (Explore's "+ Add column" manager) isn't
// clipped by the managed cells' overflow:hidden (v0.8.306). `renderLabel`
// lets a caller decorate a header label (e.g. LogTable's hover-×
// remove-column affordance) without touching the pure core's string
// label type.
export function DataTableHead<T>({ dt, leading, trailing, renderLabel, stickyLeftBase = 0 }: {
  dt: DataTable<T>;
  leading?: ReactNode;
  trailing?: ReactNode;
  renderLabel?: (c: DataTable<T>['columns'][number]) => ReactNode;
  // v0.9.1256 — leading (yönetilmeyen) hücrelerin toplam genişliği;
  // sola sabit zincir onların ardından başlar.
  stickyLeftBase?: number;
}) {
  // v0.10.939 (tablo standardı S8) — ⋯ menüsü SON görünür yönetilen başlıkta
  // (yeni hücre yok: kolon genişlikleri + yapışkan başlık aynen). `trailing`
  // verilmiş tabloda o hücre sayfanındır; menü ondan önceki son kolonda
  // durur (dilim 3'te eylem sütunları `kind: 'actions'`e göçünce menü
  // boş başlıklı eylem sütununa, yani satırın sağ ucuna oturur).
  // v0.10.1068 — kaba sığmadığı için gizlenen kolonun başlığı BASILMAZ
  // (gövde hücresini DataTableColgroup'un kuralı düşürür); ⋯ / "+N sütun"
  // son GÖRÜNEN başlıkta.
  const actionsLabel = useT()('trm.col.actions'); // etiketsiz eylem kolonunun adı
  const cols = dt.shownColumns;
  const menuHostId = cols.some(c => c.kind !== 'actions') ? cols[cols.length - 1]?.id : undefined;
  // v0.10.1516 — opt-in sürükle-bırak (dt.reorder). Sürüklenen id + üzerinde
  // durulan hedef; hedef `dt-drop-before|after` çizgisi taşır. Boyut
  // tutamağı / başlıktaki düğme (v0.10.1511 huni, ⋯) üzerinde başlayan bir
  // basış sürükleme BAŞLATMAZ: pointerdown kaynağı yakalanır, dragstart iptal.
  const [drag, setDrag] = useState<{ id: string; over: string | null } | null>(null);
  const noDragRef = useRef(false);
  const ro = dt.reorder;
  const order = cols.map(c => c.id);
  return (
    // v0.9.928 — başlık da tablonun kimliğini taşıyor: bir kolona tıklayıp
    // sıralamak "bu tabloyla çalışıyorum" demektir ve j/k sahipliği o tıkla
    // buraya geçmeli. Kimlik `<thead>`de çünkü tıklar `<th>`ye, glife veya
    // resize tutamağına gelir; `closest()` üçünü de buraya toplar.
    <thead data-table-id={dt.storageKey}>
      <tr>
        {leading}
        {cols.map(c => {
          // v0.10.939 (tablo standardı T8) — eylem kolonu: etiket boş (ad
          // aria-label'da), sıralanmaz, boyutlanmaz, sağa yaslı.
          const actions = c.kind === 'actions';
          const sortable = !!c.sortValue && !actions;
          const active = dt.sort.id === c.id && !actions;
          // FAZ 3 — türlü kolonda hiza/sayı bayrağı türden (açık bayrak kazanır).
          const fl = c.type ? resolveColumnFlags(c) : c;
          const align = actions ? 'right' : fl.align ?? (fl.numeric ? 'right' : 'left');
          const menuHost = c.id === menuHostId;
          // v0.10.939 (tablo standardı T8) — eylem kolonu `col-actions` (td ile aynı).
          const cls = [fl.numeric && !actions ? 'num' : '', sortable ? 'sortable' : '', active ? 'sorted' : '', c.stickyRight ? 'sticky-right' : '', c.stickyLeft ? 'sticky-left' : '', actions ? 'col-actions' : '', menuHost ? 'dt-menu-host' : '',
            // Kayıtlı genişlik varken ⋯ hep görünür: sıfırlanacak bir şey var ve
            // taşan tabloda son başlık kaydırılmış olabilir (eski görünür düğmenin işi).
            menuHost && (Object.keys(dt.colWidths).length > 0 || dt.forcedShown.size > 0 || hiddenChanged(dt.userHidden, dt.defaultHidden)) ? 'dt-menu-host--dirty' : '',
            // v0.10.1068 — gizlenen kolon varken "+N sütun" tetiği hep görünür (yalnız sığmayan).
            menuHost && dt.fitHidden.size > 0 ? 'dt-menu-host--hidden' : '',
            menuHost && dt.fitHidden.size > 0 && c.hiddenAffordPx === 0 ? 'dt-menu-host--short' : '']
            .filter(Boolean).join(' ');
          // v0.10.939 (tablo standardı S8) — ⋯ taşıyan başlığın adı etiketi:
          // yoksa columnheader adı içerikten hesaplanır ve tetiğin
          // aria-label'ı eklenir ("N Tablo seçenekleri"). Tetik kendi adıyla
          // ayrı bir düğme olarak kalır.
          const thLabel = actions
            ? (c.label || actionsLabel)
            : menuHost && typeof c.label === 'string' ? (c.label || actionsLabel) : undefined;
          // v0.9.1256 — sola sabit başlıkların kümülatif left'i (saf
          // çekirdek; resize edilmiş genişlik anında yansır).
          const leftOff = c.stickyLeft
            ? stickyLeftOffsets(dt.shownColumns, { ...dt.colWidths, ...dt.fit?.widths }, DEFAULT_W)[c.id]
            : undefined;
          const movable = !!ro && !actions && ro.canMove(c.id);
          const dropSide = drag && drag.over === c.id && drag.id !== c.id
            ? (order.indexOf(drag.id) > order.indexOf(c.id) ? 'dt-drop-before' : 'dt-drop-after')
            : '';
          const thCls = [cls, movable ? 'dt-reorderable' : '', dropSide].filter(Boolean).join(' ');
          return (
            <th key={c.id}
                className={thCls || undefined}
                draggable={movable || undefined}
                onPointerDownCapture={movable ? (e) => {
                  noDragRef.current = !!(e.target as Element | null)?.closest?.('.col-resize-handle, button, input, .dt-menu');
                } : undefined}
                onDragStart={movable ? (e) => {
                  if (noDragRef.current) { e.preventDefault(); return; }
                  e.dataTransfer.effectAllowed = 'move';
                  e.dataTransfer.setData('text/plain', c.id);
                  setDrag({ id: c.id, over: null });
                } : undefined}
                onDragOver={movable && drag && drag.id !== c.id ? (e) => {
                  e.preventDefault();
                  e.dataTransfer.dropEffect = 'move';
                  if (drag.over !== c.id) setDrag({ id: drag.id, over: c.id });
                } : undefined}
                onDrop={movable && drag ? (e) => {
                  e.preventDefault();
                  ro!.moveOnto(drag.id, c.id);
                  setDrag(null);
                } : undefined}
                onDragEnd={movable ? () => setDrag(null) : undefined}
                aria-label={thLabel}
                onClick={sortable ? () => dt.toggleSort(c.id) : undefined}
                // v0.10.249 — klavye: sıralanabilir başlık odaklanır; Enter/Space
                // sıralar, Shift+←/→ 8 px daraltır/genişletir (audit §9).
                tabIndex={sortable ? 0 : undefined}
                onKeyDown={sortable ? (e) => headKeyDown(e, dt, c.id) : undefined}
                aria-sort={active ? (dt.sort.dir === 'asc' ? 'ascending' : 'descending') : (sortable ? 'none' : undefined)}
                style={{
                  left: leftOff,

                  // v0.9.697 — `position` ARTIK INLINE DEĞİL (globals.css:
                  // `thead th { position: relative }`).
                  //
                  // Operatör-bildirimi: "Kolonların ismi ilk satırın üzerine
                  // denk geliyor." Ölçüm (prod, scrollTop=0): wrap.top=206,
                  // th.top=294 — başlık 87px aşağıda ve 87px tam olarak
                  // --controls-h.
                  //
                  // Buradaki inline 'relative', `.table-wrap.is-fit thead th`
                  // kuralının `position: sticky`'sini eziyordu; ama aynı
                  // kuralın `top: var(--controls-h)`'si SATIR İÇİ DEĞİL, yani
                  // uygulanmaya devam ediyordu. relative + top:87px = başlığı
                  // 87px aşağı KAYDIR ve yerini akışta BOŞ BIRAK → satırlar
                  // yukarı çıkıyor, başlık üstlerine çiziliyor.
                  //
                  // Eski yorum mekanizmayı doğru anlatıp ("inline 'relative'
                  // would win over it") yalnız sticky-right'ı istisna tutmuştu;
                  // yapışkan BAŞLIĞI da ezdiği görülmemişti. Yapışkan bar
                  // olmayan sayfalarda --controls-h tanımsız (top:0) olduğu
                  // için kayma sıfırdı — kusur o yüzden seçici göründü.
                  //
                  // CSS'e taşımak üç varyantı da doğru çözüyor: taban
                  // `thead th` relative (resize tutamağının çapası), `.is-fit`
                  // ve `.sticky-right` daha yüksek özgüllükle sticky'ye
                  // çeviriyor — sticky de konumlanmış bir değer, tutamak yine
                  // çapalanıyor.
                  textAlign: align,
                  overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap',
                  userSelect: 'none',
                }}>
              {/* v0.10.933 (tablo standardı T3) — sayısal (sağa yaslı) kolonda ok
                  etiketin SOLUNDA (boşluk sağa alınır): boştayken görünmez ok
                  yuvası solda kalır, görünen etiket sağa yaslı sayılarla aynı
                  hizada biter. `align` çözümü `numeric`i zaten sağa çeviriyor;
                  servicesTable gibi `align: 'right'` bildiren sayısal kolonlar da
                  kapsanır. Sayısal olmayan kolon değişmedi. */}
              {sortable && align === 'right' && (
                <span className="sort-arrow" style={{ marginLeft: 0, marginRight: 4 }}>{active ? (dt.sort.dir === 'desc' ? '▼' : '▲') : '↕'}</span>
              )}
              {actions ? null : renderLabel ? renderLabel(c) : c.label}
              {sortable && align !== 'right' && (
                <span className="sort-arrow">{active ? (dt.sort.dir === 'desc' ? '▼' : '▲') : '↕'}</span>
              )}
              {/* MK3 (v0.9.919) — elle basılan kopya yerine PAYLAŞILAN
                  tutamak. v0.9.662'nin "çıkmaz sokaktan kurtuluş yolu"
                  (çift tık → resetLayout) `ColResizeHandle`e yazılmıştı
                  ama o bileşenin depoda SIFIR çağrı yeri vardı: her
                  DataTableHead tablosu burada kendi `<span>`ini basıyordu
                  ve o kopyada `onDoubleClick` YOKTU. Yani kurtuluş yolu
                  117 tablonun HİÇBİRİNE ulaşmıyordu — yazılmış,
                  test edilmiş, bağlanmamış (v0.9.660 sınıfı). Tek satır
                  delegasyon hepsini kapsıyor. */}
              {!actions && <ColResizeHandle dt={dt} colId={c.id} />}
              {menuHost && <DataTableHeadMenu dt={dt} />}
            </th>
          );
        })}
        {trailing}
      </tr>
    </thead>
  );
}

// headKeyDown — v0.10.249: başlık klavye sözleşmesi (jsdom testli).
export const HEAD_RESIZE_STEP_PX = 8;
export function headKeyDown<T>(e: { key: string; shiftKey: boolean; preventDefault: () => void; target?: EventTarget | null; currentTarget?: EventTarget | null }, dt: DataTable<T>, colId: string) {
  // v0.10.925 — başlık İÇİNDEKİ bir düğmenin (LogTable kolon-kaldır ×)
  // Enter/Boşluk'u kabarcıklanıp sıralamaya dönüyordu: klavye kolonu
  // kaldıramıyordu. Sıralama yalnız başlığın KENDİSİ odaktayken.
  if ((e.key === 'Enter' || e.key === ' ') && e.target !== e.currentTarget) return;
  if (e.key === 'Enter' || e.key === ' ') {
    e.preventDefault();
    dt.toggleSort(colId);
    return;
  }
  if (e.shiftKey && (e.key === 'ArrowLeft' || e.key === 'ArrowRight')) {
    e.preventDefault();
    dt.resizeBy(colId, e.key === 'ArrowRight' ? HEAD_RESIZE_STEP_PX : -HEAD_RESIZE_STEP_PX);
  }
}
