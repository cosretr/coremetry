// corePanelEntry — lazy-yükleme giriş noktası (v0.9.708).
//
// Overview (ve gelecekteki sayfalar) CorePanel'i React.lazy ile buradan
// alır. spanSeriesToFrames de BURADA çağrılır: sayfa @grafana/data'ya
// statik bağlansaydı lazy'nin amacı boşa düşer, vendor yine şişerdi
// (ölçüldü: 35 KB → 1 MB). Sayfa yalnız ham SpanMetricSeries geçirir.

import { CorePanel, type CorePanelProps } from './CorePanel';
import { spanSeriesToFrames } from '@/lib/chart/dataFrame';
import { seriesMagnitude, stackItemOrder } from '@/lib/chart/stacking';
import { currentLang, tf } from '@/lib/i18n';
import type { SpanMetricSeries } from '@/lib/types';

export interface CorePanelWithFramesProps
  extends Omit<CorePanelProps, 'data'> {
  series: SpanMetricSeries[];
  unit?: string;
  seriesName?: string;
}

export function CorePanelWithFrames({ series, unit, seriesName, ...rest }: CorePanelWithFramesProps) {
  return (
    <CorePanel {...rest} data={{
      state: 'ready',
      frames: spanSeriesToFrames(series, { unit, name: seriesName }),
    }} />
  );
}

// ── v0.9.717 (dalga-2) — ÇOK SERİLİ giriş ────────────────────────────────
//
// Overview RED kartları birden çok adlandırılmış seri + ROL taşır
// (OK=success yeşil, Errors=error kırmızı — seriesRole vitrini). Tek-seri
// giriş (üstte) pilot panel için aynen duruyor; bu ek, dalga-2
// dönüşümlerinin ortak kapısı.
export interface CorePanelMultiItem {
  series: SpanMetricSeries[];
  name: string;
  role?: 'data' | 'error' | 'success' | 'muted';
  // v0.9.744 (Explore v2) — bu item'ın ilk frame'ine bağlı ◆ listesi.
  exemplars?: import('@/lib/chart/overlays').ChartExemplar[];
  // v0.9.793 — bu item KESİKLİ çizilsin. Ghost (önceki-dönem) kanalıyla AYNI
  // CorePanel prop'una (dashed[]) iner; fark yalnız kimin işaretlediği:
  // ghost'u CorePanelMulti kendi işaretler, bunu ÇAĞIRAN işaretler.
  // İlk tüketici Explore'un formül paneli — "bu seri ölçülmedi, HESAPLANDI"
  // ayrımı QueryPanel rozetinde (kesikli kenarlık) zaten kurulu bir dil.
  dashed?: boolean;
  // v0.10.968 — bu item'ın AÇIK çizgi rengi (verilmezse rolün adı-hash
  // rengi). Trace › Metrics karşılaştırması çakışmasız atamayı
  // (seriesColorsFor) buradan geçirir: iki pod aynı hash yuvasına düşünce
  // aynı renkte çizilmesin. Ghost item'lar rengi almaz (soluk rolde kalır).
  color?: string;
  // v0.10.2443 (Runtime kartları) — SAĞ EKSEN: item'ın frame'leri ikinci
  // ölçeğe biner (CorePanel.rightAxis). `unit` item'a özgü birim (panelin
  // `unit`'ini ezer) — sağ eksen serisi çoğu zaman başka birimdedir (ms).
  axis?: 'right';
  unit?: string;
  // v0.10.2443 — ALT–ÜST BANT kenarı: 'lo' ve 'hi' işaretli İLK item'ların
  // ilk frame'leri arası doldurulur (CorePanel.fillBetween). İkisi de
  // yoksa bant yok.
  band?: 'lo' | 'hi';
  /** Çizgi kalınlığı (px); verilmezse 1.5. */
  width?: number;
  // v0.10.2490 — hayalet adı ZATEN "önceki pencere · 24h" diyorsa "(önceki)"
  // eki basılmaz (Overview toplam hayaleti; lejantta çift "önceki" olmasın).
  ghostNameAsIs?: boolean;
  // v0.9.799 — emphasis KALDIRILDI (v0.9.798'de eklenmişti). Tek
  // tüketicisi Overview'ın "Toplam" item'ıydı; operatör o çizgiyi büyük
  // grafiklerden geri aldırınca kanal tüketicisiz kaldı ve CorePanel
  // tarafıyla birlikte silindi — yarım kablo bırakmıyoruz.
}

export interface CorePanelMultiProps extends Omit<CorePanelProps, 'data' | 'roles' | 'dashed' | 'colors' | 'widths' | 'rightAxis' | 'fillBetween'> {
  items: CorePanelMultiItem[];
  unit?: string;
  // v0.9.764 — önceki-dönem hayaleti: zamanları ÇAĞIRAN kaydırmış
  // (bugünün eksenine bindirilmiş) seriler; kesikli + soluk çizilir,
  // adları "(önceki)" ekiyle lejantta.
  ghostItems?: CorePanelMultiItem[];
  // v0.9.748 (operatör: "yüklenirken 'aralığı genişlet' çıkıyor") —
  // sorgu sürerken boş items "veri yok" boş-durumuna düşmesin; loading
  // true iken Spinner'lı yükleme durumu çizilir.
  loading?: boolean;
  // v0.9.774 — HATA ve BOŞ kanalları. PanelData'nın 'error'/'empty'
  // varyantları v0.9.704'ten beri tipte ve render dalları CorePanel'de
  // hazırdı ama HİÇBİR çağıran onları üretemiyordu: çok-serili giriş
  // yalnız loading/ready kurabiliyordu. Sonuç, başarısız bir sorgunun
  // "Bu aralıkta çizilecek nokta yok · Aralığı genişletmeyi deneyin"
  // yazması — yanlış teşhis, yanlış eylem.
  //
  // İkisi de PRİMİTİF (string): CorePanel'e giden prop kimliği her
  // render'da değişip config'i yıkmasın (v0.9.704 destroy/recreate dersi).
  // Verilmezse davranış bayt-bayt bugünküdür.
  error?: string;
  emptyReason?: string;
  emptyHint?: string;
}

export function CorePanelMulti({
  items, unit, loading, ghostItems, error, emptyReason, emptyHint, viz, ...rest
}: CorePanelMultiProps) {
  if (loading) return <CorePanel {...rest} viz={viz} data={{ state: 'loading' }} />;
  // Sıra ÖNEMLİ: hata boşluğu kapsar (başarısız sorgunun serisi de yok).
  if (error) return <CorePanel {...rest} viz={viz} data={{ state: 'error', message: error }} />;
  if (emptyReason) {
    return <CorePanel {...rest} viz={viz} data={{ state: 'empty', reason: emptyReason, hint: emptyHint }} />;
  }
  // v0.9.850 — YIĞIN AİLESİNDE katman sırası: ağır ALTTA.
  //
  // Eski SVG motoru (DashboardViz) yığılmış panelleri toplam büyüklüğe göre
  // sıralayıp ağırı tabana koyuyordu; v2'ye geçişte (v0.9.796/808) bu
  // taşınmadı ve paneller sorgu sırasını korur oldu. Yığının alt kenarı düz
  // olduğu için ALTTAKİ katman en kolay okunandır — en büyük katman oraya
  // gelmeli, ince olanlar dalgalı tabana otursun.
  //
  // Yalnız 'stacked' + 'stacked-bars'. line/bars/area'da katman kavramı yok,
  // sıra lejant sırasıdır ve onu bozmak operatörün kurduğu düzeni (A,B,C)
  // sebepsiz karıştırırdı. Karar SAF ve tablo-testli (lib/chart/stacking).
  //
  // Renkler ETKİLENMEZ: CorePanel seri rengini ADDAN türetir, indeksten
  // değil — sıralama palete dokunmaz.
  const stackedFamily = viz === 'stacked' || viz === 'stacked-bars';
  const order = stackItemOrder(
    items.map(it => it.series.reduce((a, s) => a + seriesMagnitude(s.points), 0)),
    stackedFamily);
  const ordered = stackedFamily ? order.map(i => items[i]) : items;
  // TEK geçiş: frames + rol hizası birlikte (çifte dönüşüm = çifte
  // display-processor kurulumu olurdu).
  const frames: ReturnType<typeof spanSeriesToFrames> = [];
  const roles: NonNullable<CorePanelProps['roles']> = [];
  const exemplars: NonNullable<CorePanelProps['exemplars']> = [];
  // v0.9.793 — kesikli işaretler frame'lerle BİRLİKTE toplanır (ayrı bir
  // ikinci geçiş ghost/normal item sayılarını yeniden türetmek zorunda
  // kalırdı; iki sayaç = bir gün kayan hizalama).
  const dashed: boolean[] = [];
  // v0.10.968 — açık renkler frame'lerle AYNI geçişte (hizalama tek sayaçta).
  const colors: (string | undefined)[] = [];
  const widths: (number | undefined)[] = [];
  // v0.10.2443 — sağ eksen işaretleri + bant kenarları AYNI geçişte.
  const right: boolean[] = [];
  let anyRight = false;
  let bandLo = -1;
  let bandHi = -1;
  let anyEx = false;
  let anyDash = false;
  let anyColor = false;
  for (const it of ordered) {
    const fs = spanSeriesToFrames(it.series, { unit: it.unit ?? unit, name: it.name });
    if (fs.length > 0) {
      if (it.band === 'lo' && bandLo < 0) bandLo = frames.length;
      if (it.band === 'hi' && bandHi < 0) bandHi = frames.length;
    }
    frames.push(...fs);
    for (let i = 0; i < fs.length; i++) {
      right.push(it.axis === 'right');
      if (it.axis === 'right') anyRight = true;
      roles.push(it.role ?? 'data');
      // ◆'lar item'ın İLK frame'ine biner (Explore: item = tek seri).
      exemplars.push(i === 0 ? it.exemplars : undefined);
      if (i === 0 && it.exemplars?.length) anyEx = true;
      dashed.push(!!it.dashed);
      if (it.dashed) anyDash = true;
      colors.push(it.color);
      if (it.color) anyColor = true;
      widths.push(it.width);
    }
  }
  for (const g of ghostItems ?? []) {
    const fs = spanSeriesToFrames(g.series, { unit, name: g.ghostNameAsIs ? g.name : tf('ui.g.previous', currentLang(), { n: g.name }) });
    frames.push(...fs);
    for (let i = 0; i < fs.length; i++) {
      right.push(false);
      roles.push('muted');
      exemplars.push(undefined);
      dashed.push(true);
      anyDash = true;
      colors.push(undefined);
    }
  }
  return <CorePanel {...rest} viz={viz} roles={roles} exemplars={anyEx ? exemplars : undefined}
    dashed={anyDash ? dashed : undefined}
    colors={anyColor ? colors : undefined}
    widths={widths.some(w => w != null) ? widths : undefined}
    rightAxis={anyRight ? right : undefined}
    fillBetween={bandLo >= 0 && bandHi >= 0 ? [bandLo, bandHi] : undefined}
    data={{ state: 'ready', frames }} />;
}
