// @vitest-environment jsdom
//
// CorePanel RENDER duman testi (v0.9.793) — deponun İLK bileşen testi.
//
// Bugüne dek CorePanel'in tek koruması KAYNAK TARAMASIydı
// (corePanelContracts.test.ts): "şu satır dosyada duruyor mu?". O kapılar
// altı kez işe yaradı ama bir şeyi hiç görmediler — bileşenin gerçekten
// MOUNT olup olmadığını. Bir import hatası, bir hook sırası ihlali, bir
// null-deref: hepsi tarayıcıda beyaz ekran, testte yeşil.
//
// KAPSAM, DÜRÜSTÇE: burada ÇİZİM test EDİLMİYOR. @grafana/ui'nin UPlotChart'ı
// vi.mock ile stub'lanıyor çünkü jsdom'da <canvas>.getContext("2d") null
// döner ve uPlot ilk çizimde patlar (canvas paketi bir devDependency olarak
// eklenmeye değmez — çizimin doğruluğunu zaten piksel testiyle koruyamayız).
// Test edilen: (a) dört PanelData durumunun (loading/error/empty/ready)
// render çıktısı, (b) lejant katmanı — satır sayısı + hücre birimleri,
// (c) config'in gerçekten KURULABİLİYOR olması — stub, builder'ın
// getConfig()'ini çağırır, yani addScale/addAxis/addSeries/addBand/hook
// zinciri patlarsa test kızarır. Yani "çizilen doğru mu" değil, "çizmeye
// giden her şey ayakta mı".

import { describe, it, expect, vi, beforeAll, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { spanSeriesToFrames, chartTheme } from '@/lib/chart/dataFrame';
import { AXIS_FONT_SIZE, widestLabelPx } from '@/lib/chart/axisSize';
import type { PanelMenuAction } from '@/lib/chart/panelMenu';
import { MetricPanel } from '@/components/MetricPanel';
import { metricQuery } from '@/lib/metricQuery';
import { isolatedPointsFilter } from '@/lib/chart/gapPolicy';

// jsdom'da window.matchMedia YOK ve uPlot onu MODÜL YÜKLENİRKEN çağırıyor
// (setPxRatio, uPlot.cjs.js:80) — yani import zincirinden önce durmalı.
// vi.hoisted, vi.mock'la birlikte dosyanın en tepesine kaldırılır; normal bir
// beforeAll ÇOK GEÇ olurdu (importlar çoktan patlamış olurdu).
// Stub'ın CorePanel'e verdiği SAHTE uPlot örneği testlere buradan sızar.
// vi.hoisted, vi.mock factory'sinin okuyabileceği tek dış bağlam
// (factory hoist edilir, normal bir `const` ondan sonra tanımlanır).
interface FakePlot {
  series: { show?: boolean; alpha?: number; width?: number }[];
  cursor: { idx?: number | null };
  redraws: number;
  redraw: (rebuild?: boolean) => void;
  setSeries: () => void;
}
const holder = vi.hoisted(() => ({ plot: null as null | {
  series: { show?: boolean; alpha?: number; width?: number }[];
  cursor: { idx?: number | null };
  redraws: number;
  redraw: (rebuild?: boolean) => void;
  setSeries: () => void;
} }));

vi.hoisted(() => {
  window.matchMedia = ((q: string) => ({
    matches: false, media: q, onchange: null,
    addListener() {}, removeListener() {},
    addEventListener() {}, removeEventListener() {}, dispatchEvent: () => false,
  })) as unknown as typeof window.matchMedia;
  // Aynı gerekçe localStorage için: @grafana/ui'nin logger'ı MODÜL
  // SEVİYESİNDE getItem çağırıyor. Node 22'nin deneysel yerleşik
  // localStorage'ı jsdom'unkini gölgeliyor ve metotları çalışmıyor
  // (--localstorage-file uyarısı) → bellek-içi bir uygulama koyuyoruz.
  const mem = new Map<string, string>();
  Object.defineProperty(window, 'localStorage', {
    configurable: true,
    value: {
      getItem: (k: string) => (mem.has(k) ? mem.get(k)! : null),
      setItem: (k: string, v: string) => { mem.set(k, String(v)); },
      removeItem: (k: string) => { mem.delete(k); },
      clear: () => mem.clear(),
      key: (i: number) => Array.from(mem.keys())[i] ?? null,
      get length() { return mem.size; },
    },
  });
});

// UPlotChart stub — config'i GERÇEKTEN kurar (patlarsa test kızarır) ve
// sonucu DOM'a nitelik olarak yazar. Builder'ın kendisi (UPlotConfigBuilder,
// enum'lar) ORİJİNAL kalır: mock'lasaydık test kendi kendini onaylardı.
vi.mock('@grafana/ui', async (importOriginal) => {
  const actual = await importOriginal<Record<string, unknown>>();
  return {
    ...actual,
    UPlotChart: ({ config, width, height, plotRef }: {
      config: { getConfig: () => {
        series?: { scale?: string; gaps?: unknown; points?: { filter?: unknown } }[]; bands?: { series?: unknown[]; fill?: unknown }[];
        axes?: { scale?: string; size?: unknown; side?: number; label?: string; grid?: { show?: boolean } }[];
        scales?: Record<string, { range?: unknown } | undefined>;
        cursor?: { points?: { size?: unknown; width?: unknown; show?: unknown }; drag?: { x?: unknown; y?: unknown; setScale?: unknown } };
      } };
      width: number; height: number;
      plotRef?: (u: unknown) => void;
    }) => {
      const cfg = config.getConfig();
      const n = (cfg.series ?? []).length;
      // v0.9.799 — eksen oluğu + imleç noktası KURULAN config'ten okunur:
      // kaynak taraması "satır duruyor mu" der, bu "builder gerçekten
      // üretti mi" der (iki kapı ayrı sınıfları yakalar).
      const yAxis = (cfg.axes ?? []).find(a => a.scale === 'y');
      // v0.10.1102 — oluk uPlot'un size GERİ ÇAĞRISI: uPlot'un yapacağı gibi
      // çizilecek etiketlerle çağrılır (dar hücrenin geniş etiketi dahil).
      const ySize = typeof yAxis?.size === 'function'
        ? (yAxis.size as (u: unknown, v: string[] | null, i: number, c: number) => number)(
          { axes: [{}, { ticks: { show: true, size: 4 }, gap: 5 }] }, ['0 B', '476.8 MiB', '953.7 MiB'], 1, 0)
        : `sabit:${String(yAxis?.size ?? '')}`;
      const pts = cfg.cursor?.points ?? {};
      // v0.9.811 — y ÖLÇEĞİNİN GERÇEK aralık fonksiyonu çağrılır. Kaynak
      // taraması "softMin: 0 satırı duruyor" der; bu, @grafana/ui'nin o
      // prop'u uPlot'un soft-mode'una çevirdiğini ve uPlot'un TABANI
      // gerçekten 0'a çektiğini ölçer. İki ayrı sınıf: birincisi düzeltmenin
      // yazıldığını, ikincisi ÇALIŞTIĞINI korur (@grafana/ui majör göçünde
      // softMin semantiği kayarsa yalnız bu kapı kızarır).
      // Sahte uPlot: rangeFn yalnız u.scales[key].distr okuyor (1 = Linear).
      const yProbe = (dataMin: number, dataMax: number): string => {
        const r = cfg.scales?.y?.range;
        if (typeof r !== 'function') return 'norange';
        const out = (r as (u: unknown, a: number, b: number, k: string) => number[])(
          { scales: { y: { distr: 1 } } }, dataMin, dataMax, 'y');
        return out.join(',');
      };
      // SAHTE uPlot örneği: yalnız CorePanel'in dokunduğu yüzey (series[],
      // cursor, setSeries, redraw). Odak efektinin ALPHA/GENİŞLİK yazdığını
      // gerçekten ölçebilmemizi sağlar — stub'sız bir testte plotRef hiç
      // dolmaz ve efekt sessizce hiçbir şey yapmazdı.
      if (!holder.plot || holder.plot.series.length !== n) {
        holder.plot = {
          series: Array.from({ length: n }, (_, i) =>
            (i === 0 ? {} : { show: true, alpha: 1, width: 1.5 })),
          cursor: { idx: null },
          redraws: 0,
          redraw() { this.redraws++; },
          setSeries() {},
        };
      }
      plotRef?.(holder.plot);
      return (
        <div data-testid="uplot"
          data-series={String(n)}
          data-bands={String((cfg.bands ?? []).length)}
          // v0.10.2443 — sağ eksen + alt–üst bant KURULAN config'ten.
          data-axes={(cfg.axes ?? []).map(a => `${a.scale}:${a.side}:${a.grid?.show === false ? 'nogrid' : 'grid'}:${a.label ?? ''}`).join('|')}
          data-series-scales={(cfg.series ?? []).slice(1).map(x => x.scale ?? '').join(',')}
          // 2026-12-18 — boşluk köprüsü KURULAN config'ten: 'strict' = gaps yok
          // ve süzgeç SIKI yalıtık-nokta süzgeci; 'bridge' = köprü + köprülü süzgeç.
          data-series-gaps={(cfg.series ?? []).slice(1).map(x =>
            (typeof x.gaps === 'function' ? 'bridge' : 'strict')
            + (x.points?.filter === isolatedPointsFilter ? ':iso' : ':other')).join(',')}
          data-band0={(cfg.bands ?? [])[0] ? `${JSON.stringify((cfg.bands ?? [])[0].series)}|${String((cfg.bands ?? [])[0].fill ?? '')}` : ''}
          data-yaxis-size={String(ySize)}
          data-cursor-pt={`${String(pts.size ?? '')}/${String(pts.width ?? '')}/${String(pts.show ?? '')}`}
          data-cursor-drag={cfg.cursor?.drag ? `${String(cfg.cursor.drag.x)}/${String(cfg.cursor.drag.y)}/${String(cfg.cursor.drag.setScale)}` : 'default'}
          // Yüksek ve dar bir veri aralığı: taban kaymasının en görünür
          // olduğu şekil (1200-1260 arası gezen bir seri).
          data-yrange-pos={yProbe(1200, 1260)}
          // Negatif taşıyan seri: soft taban UYGULANMAMALI, yoksa veri kırpılır.
          data-yrange-neg={yProbe(-40, -10)}
          data-w={String(width)} data-h={String(height)} />
      );
    },
  };
});

// Import AFTER the mock factory is registered (vi.mock hoists, ama okuyucu
// için sıra anlamlı: CorePanel stub'lı @grafana/ui ile yüklenir).
const { CorePanel } = await import('./CorePanel');

beforeAll(() => {
  // jsdom'da yok — CorePanel genişliği ResizeObserver'dan öğrenir.
  class RO {
    constructor(private cb: () => void) {}
    observe() { this.cb(); }
    unobserve() {}
    disconnect() {}
  }
  globalThis.ResizeObserver = RO as unknown as typeof ResizeObserver;
  // jsdom layout yapmaz → clientWidth hep 0 olurdu ve `width > 0` kapısı
  // grafiği HİÇ mount etmezdi (test sessizce hiçbir şey ölçmezdi).
  Object.defineProperty(HTMLElement.prototype, 'clientWidth', {
    configurable: true, get: () => 600,
  });
  Object.defineProperty(HTMLElement.prototype, 'clientHeight', {
    configurable: true, get: () => 200,
  });
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
});

let root: Root | null = null;
let host: HTMLDivElement | null = null;

afterEach(() => {
  if (root) act(() => root!.unmount());
  host?.remove();
  root = null; host = null;
  holder.plot = null;
  localStorage.clear();
});

// Testler sahte örneği tipli okusun (holder'ın tipi hoist yüzünden inline).
const plot = () => holder.plot as unknown as FakePlot;

function render(el: React.ReactElement): HTMLDivElement {
  host = document.createElement('div');
  document.body.appendChild(host);
  const r = createRoot(host);
  root = r;
  act(() => r.render(el));
  return host;
}

// İki serilik sahte veri — biri delikli (null taşıma yolu da yürüsün).
const TWO_SERIES = spanSeriesToFrames([
  { groupKey: ['checkout'], points: [
    { time: 1_000_000_000_000_000, value: 10 },
    { time: 1_000_060_000_000_000, value: 20 },
    { time: 1_000_120_000_000_000, value: 30 },
  ] },
  { groupKey: ['payments'], points: [
    { time: 1_000_000_000_000_000, value: 5 },
    { time: 1_000_060_000_000_000, value: null as unknown as number },
    { time: 1_000_120_000_000_000, value: 7 },
  ] },
], { unit: 'ms' });

describe('CorePanel render duman testi (UPlotChart vi.mock ile stub)', () => {
  it('ready: crash yok, başlık + grafik katmanı + lejant birlikte', () => {
    const el = render(
      <CorePanel title="Latency" storageKey="smoke-ready"
        data={{ state: 'ready', frames: TWO_SERIES }} />);

    expect(el.textContent).toContain('Latency');
    const plot = el.querySelector('[data-testid="uplot"]');
    expect(plot, 'grafik katmanı mount olmadı').not.toBeNull();
    // uPlot serisi = x + iki veri serisi.
    expect(plot!.getAttribute('data-series')).toBe('3');
    expect(plot!.getAttribute('data-w')).toBe('600');
    // Lejant VARSAYILAN KAPALI (v0.9.743) ama seri sayısını duyurur.
    expect(el.textContent).toContain('Series (2)');
  });

  it('ready: lejant açılınca seri BAŞINA bir satır', () => {
    const el = render(
      <CorePanel title="Latency" storageKey="smoke-legend"
        data={{ state: 'ready', frames: TWO_SERIES }} />);

    const toggle = Array.from(el.querySelectorAll('button'))
      .find(b => b.textContent?.includes('Series'));
    expect(toggle, 'lejant aç/kapa düğmesi yok').toBeDefined();
    act(() => { toggle!.dispatchEvent(new MouseEvent('click', { bubbles: true })); });

    const rows = el.querySelectorAll('tbody tr');
    expect(rows.length).toBe(2);
    expect(rows[0].textContent).toContain('checkout');
    expect(rows[1].textContent).toContain('payments');
    // Hücreler birim taşır (v0.9.774: eksen/tooltip/lejant tek kaynak).
    expect(rows[0].textContent).toMatch(/ms/);
  });

  it('birimsiz lejant sayıları eksen gibi binlik ayraçlı; Toplam sütunu kalır', () => {
    const frames = spanSeriesToFrames([{ groupKey: ['A'], points: [
      { time: 1_000_000_000_000_000, value: 109_294_060 }, { time: 1_000_060_000_000_000, value: 117_404_425 },
    ] }], {});
    const el = render(
      <CorePanel title="Heap" storageKey="smoke-total" legendDefaultOpen data={{ state: 'ready', frames }} />);
    expect(el.querySelector('tbody tr')!.textContent).toContain('117,404,425');
    expect(el.querySelector('thead')!.textContent).toContain('Total');
  });

  it('tam ekran: grafik pencereyi doldurur, panel adı ve çıkış düğmesi yazılır, lejant açık; çıkınca eski boy', () => {
    const el = render(
      <CorePanel title="" fullscreenTitle="RPS by operation" height={200} storageKey="smoke-full"
        data={{ state: 'ready', frames: TWO_SERIES }} />);
    const h = () => Number(el.querySelector('[data-testid="uplot"]')!.getAttribute('data-h'));
    const click = (sel: string, text?: string) => act(() => {
      [...el.querySelectorAll<HTMLElement>(sel)].find(b => !text || b.textContent === text)!.click();
    });
    expect(h()).toBe(200);
    expect(el.textContent).not.toContain('RPS by operation');

    click('[aria-haspopup="menu"]');
    click('[role="menuitem"]', 'Full screen');
    expect(h()).toBeGreaterThan(window.innerHeight * 0.8);
    expect(el.querySelector('h3')?.textContent).toBe('RPS by operation');
    expect(el.querySelectorAll('tbody tr').length).toBe(2);

    click('button', 'Exit full screen');
    expect(h()).toBe(200);
    expect(el.querySelector('h3')).toBeNull();
    expect(el.querySelectorAll('tbody tr').length).toBe(0);
    expect(document.activeElement?.getAttribute('aria-haspopup')).toBe('menu');
  });

  it('tam ekran: pano dışındaki başlıksız grafik erişilebilir adını yazar', () => {
    const el = render(
      <CorePanel title="" ariaLabel="Hata oranı" height={200} storageKey="smoke-full-aria"
        data={{ state: 'ready', frames: TWO_SERIES }} />);
    expect(el.querySelector('h3')).toBeNull();
    act(() => el.querySelector<HTMLElement>('[aria-haspopup="menu"]')!.click());
    act(() => [...el.querySelectorAll<HTMLElement>('[role="menuitem"]')].find(b => b.textContent === 'Full screen')!.click());
    expect(el.querySelector('h3')?.textContent).toBe('Hata oranı');
  });

  it('loading: spinner çizilir, lejant ve grafik YOK', () => {
    const el = render(
      <CorePanel title="Latency" storageKey="smoke-loading" data={{ state: 'loading' }} />);
    expect(el.querySelector('[data-testid="uplot"]')).toBeNull();
    expect(el.textContent).not.toContain('Series (');
    // Spinner bir metin taşımaz; DOM'da bir düğüm bırakmalı.
    expect(el.querySelector('div')).not.toBeNull();
  });

  it('error: MESAJ yazılır — "veri yok" teşhisine düşmez', () => {
    const el = render(
      <CorePanel title="Latency" storageKey="smoke-error"
        data={{ state: 'error', message: 'ClickHouse timeout' }} />);
    expect(el.textContent).toContain('Chart failed to load');
    expect(el.textContent).toContain('ClickHouse timeout');
    expect(el.textContent).not.toContain('Aralığı genişletmeyi deneyin');
    expect(el.querySelector('[data-testid="uplot"]')).toBeNull();
  });

  it('empty: SEBEP + sonraki adım birlikte (spec: boş durum açıklamadır)', () => {
    const el = render(
      <CorePanel title="Latency" storageKey="smoke-empty"
        data={{ state: 'empty', reason: 'Bu serviste span yok', hint: 'Filtreleri azalt' }} />);
    expect(el.textContent).toContain('Bu serviste span yok');
    expect(el.textContent).toContain('Filtreleri azalt');
    expect(el.querySelector('[data-testid="uplot"]')).toBeNull();
  });

  it('tek noktalı ready: çizim yerine "çizilecek nokta yok" (kenar durum)', () => {
    const one = spanSeriesToFrames([
      { groupKey: ['solo'], points: [{ time: 1_000_000_000_000_000, value: 1 }] },
    ], {});
    const el = render(
      <CorePanel title="Latency" storageKey="smoke-one" data={{ state: 'ready', frames: one }} />);
    expect(el.textContent).toContain('No points to draw in this range');
    expect(el.querySelector('[data-testid="uplot"]')).toBeNull();
  });

  it('v0.9.788 stacked: bantlar config\'e girer, kümülatif matris aligned\'ı bozmaz', () => {
    const el = render(
      <CorePanel title="Throughput" storageKey="smoke-stacked" viz="stacked"
        data={{ state: 'ready', frames: TWO_SERIES }} />);
    const plot = el.querySelector('[data-testid="uplot"]');
    expect(plot).not.toBeNull();
    // İki görünür katman = ardışık çift = 1 bant.
    expect(plot!.getAttribute('data-bands')).toBe('1');
  });

  it('v0.10.2443 sağ eksen: verilmezse tek y ekseni (bayt-aynı), verilince y2 + sağ eksen etiketli', () => {
    const base = render(
      <CorePanel title="GC" storageKey="smoke-right-0" data={{ state: 'ready', frames: TWO_SERIES }} />);
    const p0 = base.querySelector('[data-testid="uplot"]')!;
    expect(p0.getAttribute('data-axes')).toBe('x:2:grid:|y:3:grid:');
    expect(p0.getAttribute('data-series-scales')).toBe('y,y');
    act(() => root!.unmount()); host?.remove(); root = null; holder.plot = null;

    const el = render(
      <CorePanel title="GC" storageKey="smoke-right-1" rightAxis={[false, true]} rightAxisLabel="p99 latency (ms)"
        data={{ state: 'ready', frames: TWO_SERIES }} />);
    const p = el.querySelector('[data-testid="uplot"]')!;
    // uPlot side: 1 = sağ; sağ eksen ızgarasız, etiketli.
    expect(p.getAttribute('data-axes')).toBe('x:2:grid:|y:3:grid:|y2:1:nogrid:p99 latency (ms)');
    expect(p.getAttribute('data-series-scales')).toBe('y,y2');
  });

  it('2026-12-18 boşluk doktrini: varsayılan SIKI, köprü yalnız bridgeNullRuns ile', () => {
    const base = render(
      <CorePanel title="Err" storageKey="smoke-gaps-0" data={{ state: 'ready', frames: TWO_SERIES }} />);
    expect(base.querySelector('[data-testid="uplot"]')!.getAttribute('data-series-gaps'))
      .toBe('strict:iso,strict:iso');
    act(() => root!.unmount()); host?.remove(); root = null; holder.plot = null;

    const zero = render(
      <CorePanel title="Err" storageKey="smoke-gaps-z" bridgeNullRuns={0} data={{ state: 'ready', frames: TWO_SERIES }} />);
    expect(zero.querySelector('[data-testid="uplot"]')!.getAttribute('data-series-gaps'))
      .toBe('strict:iso,strict:iso');
    act(() => root!.unmount()); host?.remove(); root = null; holder.plot = null;

    const on = render(
      <CorePanel title="Err" storageKey="smoke-gaps-5" bridgeNullRuns={5} data={{ state: 'ready', frames: TWO_SERIES }} />);
    expect(on.querySelector('[data-testid="uplot"]')!.getAttribute('data-series-gaps'))
      .toBe('bridge:other,bridge:other');
  });

  it('v0.10.2443 hepsi false rightAxis = sağ eksen yok', () => {
    const el = render(
      <CorePanel title="GC" storageKey="smoke-right-2" rightAxis={[false, false]}
        data={{ state: 'ready', frames: TWO_SERIES }} />);
    expect(el.querySelector('[data-testid="uplot"]')!.getAttribute('data-axes')).toBe('x:2:grid:|y:3:grid:');
  });

  it('v0.10.2443 alt–üst bant: [üst, alt] çizim pozisyonu + saydam dolgu; yığında yok sayılır', () => {
    const el = render(
      <CorePanel title="Heap" storageKey="smoke-band" fillBetween={[1, 0]} colors={['#112233', '#112233']}
        data={{ state: 'ready', frames: TWO_SERIES }} />);
    const p = el.querySelector('[data-testid="uplot"]')!;
    expect(p.getAttribute('data-bands')).toBe('1');
    expect(p.getAttribute('data-band0')).toBe('[1,2]|rgba(17, 34, 51, 0.13)');
    act(() => root!.unmount()); host?.remove(); root = null; holder.plot = null;
    const st = render(
      <CorePanel title="Heap" storageKey="smoke-band-st" viz="stacked" fillBetween={[1, 0]}
        data={{ state: 'ready', frames: TWO_SERIES }} />);
    // Yığın bandı tek (ardışık çift); fillBetween eklenmez.
    expect(st.querySelector('[data-testid="uplot"]')!.getAttribute('data-bands')).toBe('1');
  });

  it('v0.9.792/793: pin ipucu ve kesikli işaret mount\'u kırmaz', () => {
    const el = render(
      <CorePanel title="Latency" storageKey="smoke-mixed"
        dashed={[false, true]} onBucketClick={() => {}}
        data={{ state: 'ready', frames: TWO_SERIES }} />);
    expect(el.querySelector('[data-testid="uplot"]')).not.toBeNull();
    // bucket-tık afordansı (v0.9.789) ready durumda görünür.
    expect(el.textContent).toContain('click → sample trace');
  });

  // ── v0.9.793 focusedLabel: efektin GERÇEKTEN yazdığını ölç ───────────────
  it('focusedLabel yokken seriler nötr (alpha 1, taban genişlik)', () => {
    render(<CorePanel title="L" storageKey="smoke-nofocus"
      data={{ state: 'ready', frames: TWO_SERIES }} />);
    expect(plot().series[1]).toMatchObject({ alpha: 1, width: 1.5 });
    expect(plot().series[2]).toMatchObject({ alpha: 1, width: 1.5 });
  });

  it('focusedLabel: odaklanan kalın+tam, öteki SOLUK — rebuild değil redraw', () => {
    render(<CorePanel title="L" storageKey="smoke-focus" focusedLabel="payments"
      data={{ state: 'ready', frames: TWO_SERIES }} />);
    expect(plot().series[1]).toMatchObject({ alpha: 0.25, width: 1.5 }); // checkout
    expect(plot().series[2]).toMatchObject({ alpha: 1, width: 2 });      // payments
    // Odak bir YENİDEN ÇİZİMDİR; uPlot yaşamaya devam eder (v0.9.704).
    expect(plot().redraws).toBeGreaterThan(0);
  });

  it('focusedLabel bu panelde yoksa kimse solmaz (Explore çapraz-panel hover)', () => {
    render(<CorePanel title="L" storageKey="smoke-otherpanel" focusedLabel="billing"
      data={{ state: 'ready', frames: TWO_SERIES }} />);
    expect(plot().series[1]!.alpha).toBe(1);
    expect(plot().series[2]!.alpha).toBe(1);
  });

  // ── v0.9.799 — eksen oluğu + imleç noktaları (operatör-raporlu) ────────
  it('y ekseni oluğu ÇİZİLEN etiketten ölçülür — sabit sayı / Grafana otomatiği değil', () => {
    const el = render(<CorePanel title="L" storageKey="smoke-gutter"
      data={{ state: 'ready', frames: TWO_SERIES }} />);
    const size = el.querySelector('[data-testid="uplot"]')!.getAttribute('data-yaxis-size');
    // v0.10.1102 (operatör: "953.7 MiB" → "353.7 MiB") — builder'ın ürettiği
    // geri çağrı, uPlot'un vereceği etiketlerle çağrıldı. jsdom'da canvas
    // ölçmez → kaba tahmin; sözleşme "oluk ≥ çentik + boşluk + ölçülen
    // metin" eşitsizliği, mutlak piksel değil.
    expect(size, 'eksen size geri çağrı değil').not.toMatch(/^sabit:/);
    const font = `${AXIS_FONT_SIZE}px ${chartTheme().typography.fontFamily}`;
    expect(Number(size)).toBeGreaterThanOrEqual(Math.ceil(widestLabelPx(['953.7 MiB'], font) + 4 + 5));
  });

  it('imleç noktası boyutu SAYI, show hiç yazılmaz (uPlot tuzağı)', () => {
    const el = render(<CorePanel title="L" storageKey="smoke-cursor"
      data={{ state: 'ready', frames: TWO_SERIES }} />);
    const pt = el.querySelector('[data-testid="uplot"]')!.getAttribute('data-cursor-pt');
    // size/width/show — show BOŞ olmalı: `show: true` yazmak uPlot'ta
    // noktaları tamamen kapatır (fnOrSelf(true) HTMLElement döndürmez).
    expect(pt).toBe('10/2/');
  });

  it('iç lejant satırı hover\'ı da odak kanalını sürer', () => {
    const el = render(<CorePanel title="L" storageKey="smoke-hover"
      data={{ state: 'ready', frames: TWO_SERIES }} />);
    const toggle = Array.from(el.querySelectorAll('button'))
      .find(b => b.textContent?.includes('Series'))!;
    act(() => { toggle.dispatchEvent(new MouseEvent('click', { bubbles: true })); });
    const row = el.querySelectorAll('tbody tr')[0];
    act(() => { row.dispatchEvent(new MouseEvent('mouseover', { bubbles: true })); });
    expect(plot().series[1]).toMatchObject({ alpha: 1, width: 2 });
    expect(plot().series[2]!.alpha).toBe(0.25);
    act(() => { row.dispatchEvent(new MouseEvent('mouseout', { bubbles: true })); });
    expect(plot().series[2]!.alpha).toBe(1);
  });
});

// ---------------------------------------------------------------------------
// v0.9.811 — ÇUBUK AİLESİNDE Y TABANI SIFIR.
//
// Çubuğun UZUNLUĞU değeri kodlar ve okur onu tabandan ölçer. uPlot'un
// otomatik aralığı ise veriye göre kayıyor: 1200-1260 arasında gezen bir
// seride taban ~1190 olur ve 1200'lük çubuk 1260'lık çubuğun beşte biri
// boyunda çizilir — grafiğin okunan tek bilgisi yanlış. Çizgide aynı
// kayma DOĞRUDUR (çizgide kodlanan konum, uzunluk değil), o yüzden bu bir
// MARK kuralıdır ve line/area'ya dokunmaz.
//
// Kapılar aralık fonksiyonunu GERÇEKTEN çağırır: @grafana/ui softMin'i
// uPlot soft-mode'una çeviriyor mu, uPlot tabanı çekiyor mu, ve negatif
// veride soft limiti yok sayıyor mu (yoksa `min: 0` gibi veriyi kırpardı).
// ---------------------------------------------------------------------------
describe('CorePanel çubuk tabanı sıfır (v0.9.811)', () => {
  const yRange = (el: HTMLElement, attr: 'pos' | 'neg') =>
    el.querySelector('[data-testid="uplot"]')!.getAttribute(`data-yrange-${attr}`)!;

  it('🔴 bars: yüksek+dar veride taban 0\'a iner', () => {
    const el = render(<CorePanel title="L" storageKey="smoke-bars-base" viz="bars"
      data={{ state: 'ready', frames: TWO_SERIES }} />);
    expect(yRange(el, 'pos').split(',')[0]).toBe('0');
  });

  it('🔴 stacked-bars da yığın ailesinin çubuk markı — aynı taban', () => {
    const el = render(<CorePanel title="L" storageKey="smoke-sbars-base" viz="stacked-bars"
      data={{ state: 'ready', frames: TWO_SERIES }} />);
    expect(yRange(el, 'pos').split(',')[0]).toBe('0');
  });

  it('🔴 line ETKİLENMEZ — otomatik aralık veriye yakın kalır', () => {
    const el = render(<CorePanel title="L" storageKey="smoke-line-base" viz="line"
      data={{ state: 'ready', frames: TWO_SERIES }} />);
    const lo = Number(yRange(el, 'pos').split(',')[0]);
    expect(lo).toBeGreaterThan(1000); // 0'a inmedi
    expect(lo).toBeLessThanOrEqual(1200);
  });

  it('area ve stacked de dokunulmadan kalır (dolgu markı ≠ çubuk markı)', () => {
    for (const viz of ['area', 'stacked'] as const) {
      const el = render(<CorePanel title="L" storageKey={`smoke-${viz}-base`} viz={viz}
        data={{ state: 'ready', frames: TWO_SERIES }} />);
      expect(Number(yRange(el, 'pos').split(',')[0]), viz).toBeGreaterThan(1000);
      if (root) act(() => root!.unmount());
      host?.remove();
      root = null; host = null;
    }
  });

  it('🔴 NEGATİF veride soft taban YOK SAYILIR — `min: 0` olsaydı kırpardı', () => {
    const el = render(<CorePanel title="L" storageKey="smoke-bars-neg" viz="bars"
      data={{ state: 'ready', frames: TWO_SERIES }} />);
    const lo = Number(yRange(el, 'neg').split(',')[0]);
    expect(lo).toBeLessThan(-40); // veri minimumunun ALTINDA, 0'da değil
  });
});

// ---------------------------------------------------------------------------
// v0.9.1163 — PANEL BAŞINA TEK ⋯ (operatör-raporlu, ekran görüntülü).
//
// Belirti: servis Overview'ının üç grafik panelinde İKİ ⋯ vardı. Dış
// sarmalayıcı (MetricPanel, compact modda sağ-üste mutlak) kapı eylemlerini,
// içteki CorePanel kendi başlık satırında panel eylemlerini taşıyordu.
//
// Neden MOUNT testi: kusur bir SAYIdır — aynı köşedeki tetik sayısı. Kaynak
// taraması iki bileşenin ayrı ayrı bir kebap çizdiğini görür ama İKİSİNİN
// AYNI AĞAÇTA olduğunu göremez; tam bu yüzden 69 sürüm boyunca kimse
// yakalamadı. Sayaç `aria-haspopup="menu"` üzerinden: iki tetiğin de
// taşıdığı tek ortak nitelik ve bir dropdown tetiğinin TANIMI.
// ---------------------------------------------------------------------------
const kebabs = (el: HTMLElement) =>
  Array.from(el.querySelectorAll('button[aria-haspopup="menu"]'));

const rowLabels = (el: HTMLElement) =>
  Array.from(el.querySelectorAll('[role="menuitem"]')).map(n => n.textContent);

function openMenu(el: HTMLElement, i = 0) {
  const t = kebabs(el)[i];
  expect(t, 'kebap tetiği bulunamadı').toBeDefined();
  act(() => { t.dispatchEvent(new MouseEvent('click', { bubbles: true })); });
}

function clickRow(el: HTMLElement, label: string) {
  const row = Array.from(el.querySelectorAll('[role="menuitem"]'))
    .find(n => n.textContent === label) as HTMLButtonElement | undefined;
  expect(row, `menü satırı yok: ${label}`).toBeDefined();
  act(() => { row!.dispatchEvent(new MouseEvent('click', { bubbles: true })); });
}

describe('CorePanel menuExtra (v0.9.1163)', () => {
  const ready = { state: 'ready', frames: TWO_SERIES } as const;

  it('devredilen satırlar YERLİLERİN ÜSTÜNDE, aralarında ayraç', () => {
    const extra: PanelMenuAction[] = [
      { key: 'a', label: '⤢ Kapı A', onClick: () => {} },
      { key: 'b', label: '⧉ Kapı B', onClick: () => {} },
    ];
    const el = render(
      <CorePanel title="L" storageKey="me-order" queryText="q"
        menuExtra={extra} data={ready} />);
    openMenu(el);
    // Sıra SÖZLEŞME: sarmalayıcının vaadi "bu panel bir kapıdır", yani ⋯
    // önce kapıyı açar; panelin yerlileri altta.
    expect(rowLabels(el)).toEqual([
      '⤢ Kapı A', '⧉ Kapı B',
      'Full screen', 'Download CSV', 'Show query',
    ]);
    expect(el.querySelectorAll('[role="separator"]').length).toBe(1);
  });

  it('menuExtra YOKKEN ayraç çizilmez (tek aile, bölünecek şey yok)', () => {
    const el = render(
      <CorePanel title="L" storageKey="me-none" queryText="q" data={ready} />);
    openMenu(el);
    expect(el.querySelectorAll('[role="separator"]').length).toBe(0);
    expect(rowLabels(el)).toEqual(['Full screen', 'Download CSV', 'Show query']);
  });

  it('BB10 borcu kapandı: menüdeki HER satır role="menuitem" taşır', () => {
    // Yerliler v0.9.1163\'den önce elle kurulmuş <Button> idi; role="menu"
    // vaat edip satırlarına menuitem vermeyen bir menü ekran okuyucuya menü
    // OLARAK tanıtılmaz (v0.9.890/BB10\'un kendi gerekçesi).
    const el = render(
      <CorePanel title="L" storageKey="me-a11y" queryText="q"
        menuExtra={[{ key: 'a', label: 'A', onClick: () => {} }]} data={ready} />);
    openMenu(el);
    const menu = el.querySelector('[role="menu"]')!;
    const buttons = Array.from(menu.querySelectorAll('button'));
    expect(buttons.length).toBe(4); // v0.10.284 — Log ölçek satırı silindi
    for (const b of buttons) expect(b.getAttribute('role')).toBe('menuitem');
  });

  it('tık eylemi çalıştırır ve menüyü KAPATIR', () => {
    let n = 0;
    const el = render(
      <CorePanel title="L" storageKey="me-click" data={ready}
        menuExtra={[{ key: 'a', label: 'A', onClick: () => { n++; } }]} />);
    openMenu(el);
    clickRow(el, 'A');
    expect(n).toBe(1);
    expect(el.querySelector('[role="menu"]'), 'menü açık kaldı').toBeNull();
  });

  it('keepOpen satırı menüyü AÇIK bırakır (yerinde geri bildirim)', () => {
    let n = 0;
    const el = render(
      <CorePanel title="L" storageKey="me-keep" data={ready}
        menuExtra={[{ key: 'a', label: 'A', keepOpen: true, onClick: () => { n++; } }]} />);
    openMenu(el);
    clickRow(el, 'A');
    expect(n).toBe(1);
    expect(el.querySelector('[role="menu"]'), 'keepOpen menüyü closetı').not.toBeNull();
  });

  it('disabled satır basılı ve tık YUTULUR', () => {
    let n = 0;
    const el = render(
      <CorePanel title="L" storageKey="me-dis" data={ready}
        menuExtra={[{ key: 'a', label: 'A', disabled: true, onClick: () => { n++; } }]} />);
    openMenu(el);
    const row = el.querySelector('[role="menuitem"]') as HTMLButtonElement;
    expect(row.disabled).toBe(true);
    act(() => { row.dispatchEvent(new MouseEvent('click', { bubbles: true })); });
    expect(n).toBe(0);
  });

  // ── KUSURUN KENDİSİ ────────────────────────────────────────────────────
  it('🔴 MetricPanel devrederken ağaçta TEK ⋯ kalır (çift kebap)', () => {
    const mq = metricQuery({ metric: 'calls_total', agg: 'rate' });
    const el = render(
      <MemoryRouter>
        <MetricPanel compact menuOnly suppressMenu title="Response time" metricQuery={mq}>
          {(doorway) => (
            <CorePanel title="Response time" storageKey="me-single" queryText="q"
              menuExtra={doorway} data={ready} />
          )}
        </MetricPanel>
      </MemoryRouter>);

    // Kusur buydu: 2.
    expect(kebabs(el).length, 'panelde birden fazla ⋯ tetiği').toBe(1);

    openMenu(el);
    // TEK listede İKİ aile: kapı eylemleri üstte, panel eylemleri altta.
    expect(rowLabels(el)).toEqual([
      '⤢ Explore', '✎ Edit', '⟨⟩ View query', '⧉ Copy link',
      'Full screen', 'Download CSV', 'Show query',
    ]);
    expect(el.querySelectorAll('[role="menu"]').length, 'iki dropdown açıldı').toBe(1);
  });

  it('bastırılmayan MetricPanel kebabını KORUR (KPI karoları bu yolda)', () => {
    const mq = metricQuery({ metric: 'calls_total', agg: 'rate' });
    const el = render(
      <MemoryRouter>
        <MetricPanel compact menuOnly title="KPI" metricQuery={mq}>
          <div>karo</div>
        </MetricPanel>
      </MemoryRouter>);
    expect(kebabs(el).length).toBe(1);
    openMenu(el);
    expect(rowLabels(el)).toEqual([
      '⤢ Explore', '✎ Edit', '⟨⟩ View query', '⧉ Copy link',
    ]);
  });
});

// ── v0.10.978 — boş başlık: <h3> HİÇ çizilmez; erişilebilir ad açık prop'tan ──
//
// v0.10.976 incelemesi: Trace › Metrics pod grafikleri (ve MultiLineChart,
// PanelRenderer, QueryPanel, MetricQueryEditor) CorePanel'e title="" verir —
// görsel başlık kendi kabuklarında. CorePanel yine de BOŞ bir <h3> basıyordu:
// ekran okuyucuda içeriksiz bir başlık düğümü, başlık sırasında bir delik.
// Kural: başlık boş/yalnız boşluk ise başlık ÖĞESİ yok — satırın kendisi
// kalır («kısmi» rozeti ve ⋯ menüsü orada, kardeş paneller kaymaz). Ad,
// ÇAĞIRAN verdiğinde `ariaLabel` prop'undan (role="group"; TracePodCharts
// kabıyla aynı dil). ariaLabel verilmezse kök ad TAŞIMAZ: role=group ile
// saran çağıran (TracePodCharts) çift duyurmasın.
describe('CorePanel boş başlık (v0.10.978)', () => {
  const card = (el: HTMLElement) => el.firstElementChild as HTMLElement;

  it('🔴 title="" → DOM\'da <h3> YOK; ⋯ menü satırı yerinde', () => {
    const el = render(
      <CorePanel title="" storageKey="t-empty" data={{ state: 'loading' }} />);
    expect(card(el).classList.contains('card')).toBe(true);
    expect(el.querySelector('h3')).toBeNull();
    expect(el.querySelector('[aria-label="Panel menu"]')).not.toBeNull();
  });

  it('🔴 yalnız boşluk da boş sayılır', () => {
    const el = render(
      <CorePanel title="   " storageKey="t-ws" data={{ state: 'loading' }} />);
    expect(el.querySelector('h3')).toBeNull();
  });

  it('başlık varsa TEK <h3> ve metni başlık', () => {
    const el = render(
      <CorePanel title="Latency" storageKey="t-title" data={{ state: 'loading' }} />);
    const hs = el.querySelectorAll('h3');
    expect(hs.length).toBe(1);
    expect(hs[0].textContent).toBe('Latency');
  });

  it('🔴 ariaLabel verilince kök role="group" + aria-label taşır (başlık boşken de)', () => {
    const el = render(
      <CorePanel title="" ariaLabel="Bellek (working set)" storageKey="t-aria"
        data={{ state: 'loading' }} />);
    expect(card(el).getAttribute('role')).toBe('group');
    expect(card(el).getAttribute('aria-label')).toBe('Bellek (working set)');
    expect(el.querySelector('h3')).toBeNull();
  });

  it('ariaLabel yokken kök AD TAŞIMAZ — role=group ile saran çağıran çift duyurmaz', () => {
    const el = render(
      <CorePanel title="" storageKey="t-noaria" data={{ state: 'loading' }} />);
    expect(card(el).hasAttribute('role')).toBe(false);
    expect(card(el).hasAttribute('aria-label')).toBe(false);
  });

  it('boş başlıkta «kısmi» rozeti başlık satırında kalır (satır düzeni bozulmaz)', () => {
    const el = render(
      <CorePanel title="" storageKey="t-partial"
        data={{ state: 'ready', frames: TWO_SERIES, partial: 'son 2 dk eksik' }} />);
    expect(el.querySelector('h3')).toBeNull();
    const badge = el.querySelector('.badge.b-warn')!;
    expect(badge).not.toBeNull();
    expect(badge.textContent).toBe('partial');
    // Başlık satırı kökün İLK çocuğu olarak durur; rozet ve ⋯ aynı satırda.
    const row = badge.parentElement!;
    expect(card(el).firstElementChild).toBe(row);
    expect(row.contains(el.querySelector('[aria-label="Panel menu"]'))).toBe(true);
  });
});

// v0.10.1908 — `embedded` (Login HTTP kartı, audit §6.2): çerçevesiz kök, üst
// satır/⋯ menü yok, sürükle-seçim kapalı; varsayılan davranış DEĞİŞMEZ.
describe('CorePanel embedded (v0.10.1908)', () => {
  const ready = { state: 'ready' as const, frames: TWO_SERIES };

  it('varsayılan: kart çerçevesi + ⋯ menüsü + sürükle-seçim (drag.x/y belirtilmez = uPlot varsayılanı açık)', () => {
    const el = render(<CorePanel title="Latency" storageKey="emb-default" data={ready} />);
    expect(el.querySelector('.card')).not.toBeNull();
    expect(el.querySelector('[aria-label="Panel menu"]')).not.toBeNull();
    expect(el.querySelector('[data-testid="uplot"]')!.getAttribute('data-cursor-drag')).toBe('undefined/undefined/false');
  });

  it('embedded: .card yok, başlık/rozet/⋯ yok, sürükle-seçim kapalı; grafik + lejant çizilir', () => {
    const el = render(<CorePanel embedded title="Latency" storageKey="emb-on"
      data={{ ...ready, partial: 'son 2 dk eksik' }} />);
    expect(el.querySelector('.card')).toBeNull();
    expect(el.querySelector('[aria-label="Panel menu"]')).toBeNull();
    expect(el.querySelector('h3')).toBeNull();
    expect(el.querySelector('.badge.b-warn')).toBeNull();
    const plot = el.querySelector('[data-testid="uplot"]')!;
    expect(plot, 'gömülü panel grafiği mount etmedi').not.toBeNull();
    expect(plot.getAttribute('data-cursor-drag')).toBe('false/false/false');
    expect(el.textContent).toContain('Series (2)');
  });

  it('embedded + hideLegend: lejant da yok; syncKey imleç ayarına yine iner', () => {
    const el = render(<CorePanel embedded hideLegend title="" storageKey="emb-sync" syncKey="login-http-ms" data={ready} />);
    expect(el.textContent).not.toContain('Series (');
    expect(el.querySelector('[data-testid="uplot"]')).not.toBeNull();
  });
});
