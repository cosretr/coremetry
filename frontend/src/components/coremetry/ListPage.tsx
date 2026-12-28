// coremetry/ListPage — liste sayfası şablonu (liste şablonu FAZ 2; onaylı mockup
// docs/frontend/mockups/liste-sablonu.html, yuva eşlemesi docs/frontend/list-page-audit.md §5.1).
//
// BİLEŞİM, yeni kabuk değil: PageShell (`#content`) + FilterBar (→ PageControls: yapışkan sınıf,
// `--controls-h`, ≤640px katlama) + MoreFilters. Sıra ve hiza BURADA belirlenir, sayfada değil:
//   üst                 header (isteğe bağlı, FAZ 4 K7: kapsam sekmeleri) — PageShell içinde satırdan önce
//   filtre satırı SOL   search → filters → "Diğer filtreler" (içerik satırın altında, tam genişlik)
//   filtre satırı SAĞ   saved → actions → primaryAction (en sağda, tek)
//   satır altı          belowControls (isteğe bağlı, FAZ 4 Traces: Geri al + hızlı süzgeç satırı)
//   tablo üstü    SOL   resultInfo                 SAĞ  viewOptions
//                       (bulkBar verilirse şeridin YERİNE o — seçim varken toplu eylem çubuğu, K24)
//   gövde               children (tablo + Pager)
//
// Sağ küme FilterBar'ın `actions` yuvasından PageControls'ün eylem yuvasına (`.pc-actions`) gider:
// tek `margin-left: auto` ile sağa yaslanır, birlikte sarar ve ≤640px'te panelin DIŞINDA kendi
// satırında kalır — ana düğme dar ekranda da görünür (eski `data-pc-pin` emsali). FilterBar'ın
// `saved` yuvası kullanılmıyor: o yuva sol akışta durur (sağa yaslanmaz) ve dar ekranda panele
// katlanır. FilterBar API'si DONUK; çipsiz sayfa için boş çip listesi verilir.
//
// Yuva sarmalayıcıları `display: contents` (`data-lp-slot`): satırın akışına kutu eklemez, yalnız
// sırayı ve testin bulacağı işareti taşır. Arama sarmalayıcısı `data-pc-lead`: ≤640px'te ana
// yüzeyde kalan çocuk her zaman arama (PageControls hasLeadMark).
//
// Alan boyu tek: satırdaki metin kutusu ve native select 32 px — sayfa select'e `size="sm"`, shadcn
// Input'a `FIELD_SM` verir (coremetry/Field/fieldSurface; Input varsayılanı 36 px). Arama yuvası
// Combobox tabanlı seçicinin (ServicePicker …) girdisini burada 32 px'e çeker (`input[role=combobox]`;
// taban kuralı yükseklik yazmıyor, ≈28 px): atomu değiştirmek Topbar ortam kutusunu ve şablon dışı
// sayfaları da büyütürdü (FAZ 2 ekleri E1). Seçici sınıf adı taşımaz: `.cb-wrap` yazılsaydı utilities
// katmanında eski sınıf adı olarak sayılır, bundle:check R5 çakışma kapısı düşerdi.
//
// `/` kısayolu: arama yuvası `data-shortcut-search` taşır (GlobalShortcuts önce bu işareti arar);
// işaretsiz sayfada yedek yol DOM'daki ilk metin kutusunu, yani Topbar ortam kutusunu seçiyordu
// (FAZ 2 ekleri E2). ListPage'i çizen dosya `useDataTable`'a `searchRef` vermez: o ikinci bir `/`
// kaydı açar ve bu işareti ölü bırakır (shortcutSearchTarget.test C3).
import type { ReactNode } from 'react';
import { PageShell } from './PageShell';
import { FilterBar, type FilterChip } from './FilterBar';
import { MoreFilters } from './MoreFilters';
import { useSadeShell } from '@/lib/useSadeShell';

export interface ListPageProps {
  /** Filtre satırının üstü (FAZ 4, K7: Endpoints HTTP/RPC sekmeleri). Verilmezse DOM bugünküyle aynı. */
  header?: ReactNode;
  /** Arama (seçici ya da kutu) — filtre satırının ilk elemanı; ≤640px'te katlanmaz. */
  search: ReactNode;
  /** Sık kullanılan süzgeçler — aramanın sağında. */
  filters?: ReactNode;
  /** `filters` içindeki ETKİN süzgeç sayısı. ≤640px'te o süzgeçler katlanır; düğme "Filtreler (2 etkin)"
   *  yazar (moreFilters.activeCount eklenir). Verilmezse düğme bugünkü gibi alan sayısını yazar. */
  filtersActive?: number;
  /** "Diğer filtreler": tetik süzgeçlerin sağında, içerik satırın altında. Etkin süzgeç varsa açık gelir. */
  moreFilters?: { activeCount: number; content: ReactNode; label?: string };
  /** Kayıtlı görünümler (SavedViewsBar compact) — sağ kümenin başı. */
  saved?: ReactNode;
  /** İkincil düğmeler — kayıtlı görünümler ile ana düğme arası. */
  actions?: ReactNode;
  /** Tek ana düğme — filtre satırının en sağı. */
  primaryAction?: ReactNode;
  /** Filtre satırının hemen altı, tablo üstünden önce (FAZ 4 Traces: Geri al bildirimi + hızlı
   *  süzgeç satırı çubuğa bitişik kalır). `controls={false}` iken çizilmez. Verilmezse DOM aynı. */
  belowControls?: ReactNode;
  /** Sonuç sayısı — tablo üstü sol. */
  resultInfo?: ReactNode;
  /** Görünüm seçimi / kıyas / kolonlar — tablo üstü sağ. */
  viewOptions?: ReactNode;
  /** Toplu eylem çubuğu (liste şablonu K24 (a), Problemler): verilirse tablo üstü şeridinin
   *  (resultInfo + viewOptions) YERİNE çizilir; sayfa yalnız seçim varken verir, seçim boşalınca
   *  şerit geri gelir. Verilmezse DOM aynı. */
  bulkBar?: ReactNode;
  /** false → PageShell (`#content`) çizilmez; aynı çocuklar aynı sırada, kabı sayfa kurar (FAZ 4
   *  Inbox: detay açıkken gizli ama mount'lu `.page-body` kuyruğu, çift `#content` olmasın). Varsayılan true. */
  shell?: boolean;
  /** false → filtre satırı çizilmez (ör. ilk yükleme ve okuma hatası). Varsayılan true. */
  controls?: boolean;
  /** Yalnız sade kabukta: tablo üstü + gövde tek kartta (stil styles/sadeShell.css). false → gövde
   *  kendi kartlarını çizer (Databases: iki bölüm, iki kart). Klasik kabukta DOM aynı. */
  card?: boolean;
  /** Tablo + sayfalayıcı. */
  children: ReactNode;
}

const NO_CHIPS: FilterChip[] = [];
const noop = () => {};
const has = (n: ReactNode) => n != null && n !== false && n !== '';

export function ListPage({
  header, search, filters, filtersActive, moreFilters, saved, actions, primaryAction, belowControls, resultInfo, viewOptions, bulkBar,
  shell = true, controls = true, card = true, children,
}: ListPageProps) {
  const sade = useSadeShell();
  // Dizi (Fragment değil): PageControls `Children.toArray` ile çocukları tek tek görür —
  // lead seçimi ve ≤640px paneli yuva başına çalışır.
  const left = [
    <div key="search" data-lp-slot="search" data-pc-lead data-shortcut-search=""
      className="contents [&_input[role=combobox]]:h-8">{search}</div>,
    has(filters) && <div key="filters" data-lp-slot="filters" className="contents"
      data-pc-active={filtersActive === undefined ? undefined : filtersActive + (moreFilters?.activeCount ?? 0)}>{filters}</div>,
    moreFilters && (
      <MoreFilters key="more" inline activeCount={moreFilters.activeCount} label={moreFilters.label}>
        <div data-lp-slot="moreFilters" className="flex flex-wrap items-center gap-2">{moreFilters.content}</div>
      </MoreFilters>
    ),
  ];
  const right = (has(saved) || has(actions) || has(primaryAction)) ? (
    <>
      {has(saved) && <div data-lp-slot="saved" className="contents">{saved}</div>}
      {has(actions) && <div data-lp-slot="actions" className="contents">{actions}</div>}
      {has(primaryAction) && <div data-lp-slot="primaryAction" className="contents">{primaryAction}</div>}
    </>
  ) : undefined;
  const tableTop = has(resultInfo) || has(viewOptions);

  const body = (
    <>
      {has(bulkBar) ? (
        <div data-lp-zone="tableTop" data-lp-slot="bulkBar">{bulkBar}</div>
      ) : tableTop && (
        <div data-lp-zone="tableTop" className="mb-2 flex flex-wrap items-center gap-2 text-[length:var(--fs-sm)] text-(--text2)">
          <div data-lp-slot="resultInfo" className="flex min-w-0 items-center gap-1.5">{resultInfo}</div>
          {has(viewOptions) && (
            <div data-lp-slot="viewOptions" className="ml-auto flex items-center gap-2">{viewOptions}</div>
          )}
        </div>
      )}
      {children}
    </>
  );

  // Kabuk (`#content`) filtre satırından ÖNCE yazılır: pageControls testi kabuk kabını kaynak
  // sırasıyla arar; `shell={false}` iken kabı çağıran sayfa kurar (Inbox `.page-body`).
  const wrap = (body: ReactNode) => (shell ? <PageShell>{body}</PageShell> : body);
  return (wrap(
    <>
      {has(header) && <div data-lp-slot="header" className="contents">{header}</div>}
      {controls && (
        <FilterBar sticky chips={NO_CHIPS} onChange={noop} actions={right}>
          {left}
        </FilterBar>
      )}
      {controls && has(belowControls) && <div data-lp-slot="belowControls" className="contents">{belowControls}</div>}
      {sade ? <section data-lp-zone={card ? 'card' : 'cards'}>{body}</section> : body}
    </>,
  ));
}
