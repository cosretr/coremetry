// volumeSeries.ts — /traces üst histogramının SAF konfig katmanı (v0.9.843).
//
// Neden ayrı dosya: "hangi seri hangi eksende" bir DÜZEN kararıdır ve
// v0.9.843'te operatör isteğiyle bir kez TAKAS edildi (süre sağdan sola,
// span sayısı soldan sağa — Grafana düzeni). Bir daha sessizce geri
// dönmesin diye eşleme tablo-testli; VolumeChart.tsx TimeChart→uPlot'a
// bağlı olduğundan node ortamındaki vitest onu import edemezdi, bu modül
// ise saf (tip dışında hiçbir çizim bağımlılığı yok).
//
// EKSEN SÖZLEŞMESİ (v0.9.843): SÜRE hep SOL eksende, SAYI hep SAĞ eksende.
// TimeChart sol ekseni fmtLeft ile, sağ ekseni fmtRight ile biçimlendirir —
// yani takasla birlikte biçimlendirici de taşınmak ZORUNDA (sol: ms/s,
// sağ: TimeChart'ın fmtAxisTick kısaltması "30.9M"). VolumeChart bu yüzden
// fmtLeft={fmtVolumeDuration} geçer ve fmtRight vermez.

import type { SpanMetricSeries } from '@/lib/types';
import type { TimeChartSeries } from '@/components/charts/TimeChart';
import { statusColor } from '@/lib/statusColor';
import { t, tf, type Lang, uiT } from '@/lib/i18n';
import { clock } from '@/lib/format/time';
import { fmtTooltipTime } from '@/lib/chartFmt';
import type { PartialBar } from '@/lib/chart/startBars';
import { STRIP_STAT_DEFAULT, stripStatLabel, type StripStat } from './stripStat';
import { fmtMs } from '@/lib/utils';

/** Süre ekseni formatı (v0.9.73; v0.9.843'e dek SAĞ eksendeydi, artık SOL):
 *  <1000ms ms, aksi s. "3100 ms" gibi okunmaz büyük değerleri "3.1s" yapar;
 *  küçük gecikmelerde tam sayı ms okunur. Değer+birim şablonu → her birim
 *  dalı testli (v0.6.36 birim-karışımı disiplini). */
export function fmtVolumeDuration(v: number): string {
  return fmtMs(v);
}

export interface VolumeChartConfig {
  /** unix saniye, artan — paylaşılan x ekseni. */
  times: number[];
  series: TimeChartSeries[];
  /** v0.10.2480 — çubuk ve çizgi kovalarının GERÇEK genişliği (sn); başlık
   *  (volumeBucketCaption) ikisini de buradan yazar. Önce `bucketMin`
   *  (dakikaya yuvarlanmış, tabanı 1) vardı: 10 sn'lik çubuklar "1m bucket"
   *  okunuyordu (operator-reported, prod). */
  barStepSec: number;
  lineStepSec: number;
}

/** buildVolumeSeries — count/errors/p50 serilerini TimeChart konfigine çevirir.
 *  Çizim sırası = üst üste binme sırası: tam bar (accent) önce, hata payı
 *  (kırmızı) üstüne — böylece her barın DİBİNDE okunur; p50 çizgisi en son. */
/** v0.10.268 — çubuk etiketi: servis seçiliyken giriş span'i = istek ≈ trace
 *  ("traces"); servissiz pencerede her hop sayılır ("requests"). SAF. */
export function volumeUnitLabel(serviceScoped: boolean): string {
  return serviceScoped ? 'traces' : 'requests';
}

/** v0.10.513 — üçüncü seri artık seçilebilir istatistik (p50/p95/p99,
 *  varsayılan p95, stripStat.ts); seri anahtarı `rt`, etiket istatistiği söyler. */
export function buildVolumeSeries(
  count: SpanMetricSeries[] | null,
  errors: SpanMetricSeries[] | null,
  latency: SpanMetricSeries[] | null,
  unit: string = 'traces',
  stat: StripStat = STRIP_STAT_DEFAULT,
  // v0.10.2477 — ince çizgi ızgarası: sunucu serileri lineStepSec adımında
  // döndürür (linePoints), çubuklar barStepSec'e toplanır. Verilmezse eski
  // tek-ızgara davranışı (her seri aynı kovada).
  grid?: { lineStepSec: number; barStepSec: number },
  // 2027-01-01 (operatör onayı) — seçili aralık (unix sn): ızgara onu BÜTÜN
  // kovalarla kaplar, satırı olmayan çubuk 0 olur. Yalnız `grid` ile.
  // `cut` = sunucu yalnız en yeni kayıtları saydı: ilk kayıttan öncesi 0 değil, BİLİNMİYOR (null).
  // `now` = verinin geldiği an (unix sn): dolmamış çizgi kovası çizilmez.
  win?: { from: number; to: number; cut?: boolean; now?: number } | null,
): VolumeChartConfig {
  const cPts = count?.[0]?.points ?? [];
  if (!cPts.length || (win && grid && !cPts.some(p => p.value > 0))) return { times: [], series: [], barStepSec: 0, lineStepSec: 0 };
  let t: number[];
  let total: (number | null | undefined)[];
  let err: (number | null | undefined)[];
  let rtLine: (number | null)[];
  let barSec: number;
  let lineSec: number;
  const fine = grid && grid.lineStepSec > 0
    ? buildFineVolume(cPts, errors?.[0]?.points ?? [], latency?.[0]?.points ?? [], grid.lineStepSec, stripBarStep(grid.barStepSec, grid.lineStepSec), win)
    : null;
  if (fine && grid) {
    t = fine.times; total = fine.total; err = fine.err; rtLine = fine.rt;
    barSec = stripBarStep(grid.barStepSec, grid.lineStepSec);
    lineSec = grid.lineStepSec;
  } else {
    const eMap = new Map((errors?.[0]?.points ?? []).map(p => [p.time, p.value]));
    const pMap = new Map((latency?.[0]?.points ?? []).map(p => [p.time, p.value]));
    t = cPts.map(p => Math.round(p.time / 1e9)); // ns → unix sec
    total = cPts.map(p => p.value);
    err = cPts.map(p => Math.min(eMap.get(p.time) ?? 0, p.value));
    // v0.9.73 — çizgi GAP'li: örnek olmayan (ya da 0 dönen) bucket'ta null →
    // çizgi tabana çakmaz, gerçek boşluk gösterir. Eski `?? 0` her boş
    // bucket'ı 0ms'e çekip sahte iniş-çıkış üretiyordu.
    rtLine = cPts.map(p => {
      const v = pMap.get(p.time);
      return v && v > 0 ? v : null;
    });
    // En küçük aralık: seyrek seride ilk iki nokta arası kova boyu değildir (çubuk ve eksen ondan çizilir).
    barSec = lineSec = t.length > 1 ? Math.min(...t.slice(1).map((v, i) => v - t[i])) : 0;
  }
  if (win?.now) rtLine = dropFillingPoint(t, rtLine, lineSec, win.now);
  // v0.10.2477 (operator-reported: "süre çizgisi … bazen net göstermiyor,
  // Dynatrace daha iyi çiziyor") — v0.10.322'nin 5 kovalık hareketli
  // ortalaması KALDIRILDI: kısa sıçramaları siliyor, hiçbir kovanın değeri
  // olmayan noktalar çiziyordu. Çizgi artık ham kova değeri; zikzağı ince
  // ızgara + ortalama varsayılanı (p99 değil) taşır. Kayıt: DECISIONS.
  // v0.10.656 (operatör: "süre solda, adet sağda") — SÜRE çizgisi SOL
  // eksende, SAYIM çubukları SAĞ eksende (v0.9.843 Grafana düzeni geri;
  // v0.10.268'in Dynatrace takası geri alındı). Biçimlendirici eksenle
  // birlikte taşınır (VolumeChart fmtLeft). Tek kaynak: aşağıdaki axis alanı. Seriler giriş span'ı (server/consumer) kapsamlı
  // (Traces.tsx şerit filtresi) — istek ≈ trace.
  const series: TimeChartSeries[] = [
    // v0.9.843 — bar'lar SAĞ eksende (span sayısı).
    { key: 'total', label: uiT(`trc.vol.u.${unit}`), data: total, color: 'var(--accent)', type: 'bar', axis: 'left' },
    { key: 'error', label: uiT(`trc.vol.uErr.${unit}`), data: err, color: statusColor('error'), type: 'bar', axis: 'left' },
    // v0.9.73 — kalın çizgi + nokta: seyrek p50 örnekleri artık okunur.
    // v0.9.843 — süre SOL eksende (Grafana düzeni). v0.10.1180 (operatör): SAYIM sol, SÜRE SAĞ.
    { key: 'rt', label: uiT('ui.m.responseTime', { a: stripStatLabel(stat) }) /* v0.10.663 (operatör): "5-kova ort." ibaresi kalktı; yumuşatma penceresi ipucuda değil, davranışta */, data: rtLine, color: 'var(--orange)', type: 'line', axis: 'right', width: 2, pointsShow: t.length < 20,
      // v0.10.2480 (operator-reported) — boş kova çizgiyi KIRAR (tek-kova
      // köprüsü yok); yalıtık örnek nokta olarak görünür. Çizgi yalnız gerçek
      // kova değerlerinden geçer.
      strictGaps: true },
  ];
  return { times: t, series, barStepSec: barSec, lineStepSec: lineSec };
}

/** dropFillingPoint — SAF (operator-reported 2027-01-02: "sonunda süre yukarı zıplıyor"). Yeni başlamış
 *  kovada birkaç istek olur; onların süresi çizgiyi ve ekseni zıplatır. Dolana kadar çizilmez;
 *  tek örnek oysa kalır (grafik süresiz kalmasın). */
function dropFillingPoint(times: number[], line: (number | null)[], stepSec: number, nowSec: number): (number | null)[] {
  const filling = (i: number) => times[i] <= nowSec && times[i] + stepSec > nowSec;
  if (!line.some((v, i) => v != null && !filling(i))) return line;
  return line.map((v, i) => (filling(i) ? null : v));
}

/** fmtStepShort — SAF (v0.10.2480): kova genişliği (sn) → "10s" / "10 sn",
 *  "1m" / "1 dk", "2h" / "2 sa", "1d" / "1 g". Tam bölünmeyen değer bir alt
 *  birimde kalır (90 → "90s"), yuvarlanıp yalan söylemez. */
export function fmtStepShort(sec: number, lang: Lang = 'tr'): string {
  const s = Math.max(0, Math.round(sec));
  const [n, unit]: [number, string] = s >= 86400 && s % 86400 === 0 ? [s / 86400, 'trc.vol.day']
    : s >= 3600 && s % 3600 === 0 ? [s / 3600, 'trc.vol.hour']
    : s >= 60 && s % 60 === 0 ? [s / 60, 'trc.vol.min']
    : [s, 'trc.vol.sec'];
  return `${n}${t(unit, lang)}`;
}

/** volumeBucketCaption — SAF (v0.10.2480, operator-reported: başlık "requests /
 *  1m bucket" derken çubuklar 10 sn idi). Başlık çubuk ve çizgi kovasının
 *  GERÇEK boyunu yazar; ikisi farklıysa ikisini de: "istek / 1 dk · süre /
 *  20 sn". Boş grafikte (0) yalnız sürükle ipucu. */
export function volumeBucketCaption(unit: string, barStepSec: number, lineStepSec: number, lang: Lang = 'tr'): string {
  const drag = t('trc.vol.drag', lang);
  if (!(barStepSec > 0)) return drag;
  const u = unit === 'requests' || unit === 'traces' || unit === 'spans' ? t(`trc.vol.u.${unit}`, lang) : unit;
  const bars = `${u} / ${fmtStepShort(barStepSec, lang)}`;
  if (!(lineStepSec > 0) || lineStepSec === barStepSec) return `${bars} ${t('trc.vol.bucket', lang)} · ${drag}`;
  return `${bars} · ${t('trc.vol.dur', lang)} / ${fmtStepShort(lineStepSec, lang)} · ${drag}`;
}


/** volumeAxis — eksenin iki ucu (unix sn): ilk çubuğun başı, son çubuğun sonu. SAF. */
export function volumeAxis(times: readonly number[], barStepSec: number): { from: number; to: number } | null {
  if (times.length === 0 || !(barStepSec > 0)) return null;
  const last = times[times.length - 1];
  return { from: times[0], to: times[0] + (Math.floor((last - times[0]) / barStepSec) + 1) * barStepSec };
}

/** volumeTipTime — ipucunun zaman satırı: çubuğun aralığı ("01.01.2027 10:00 - 10:02");
 *  dolmamış çubukta ne kadarının geçtiği de yazar. SAF. */
export function volumeTipTime(startSec: number, barStepSec: number, partial: PartialBar | null, lang: Lang): string {
  const res = barStepSec % 60 === 0 ? 60 : 1; // dakikaya bölünmeyen çubukta saniye de yazılır
  const endSec = startSec + barStepSec;
  const sameDay = new Date(startSec * 1000).toDateString() === new Date(endSec * 1000).toDateString();
  const end = !sameDay ? fmtTooltipTime(endSec, res) : res === 60 ? clock(endSec * 1000).slice(0, 5) : clock(endSec * 1000);
  const span = `${fmtTooltipTime(startSec, res)} - ${end}`;
  if (partial?.startSec !== startSec) return span;
  return `${span} · ${tf('trc.vol.filling', lang, { n: fmtStepShort(partial.filledSec, lang), of: fmtStepShort(barStepSec, lang) })}`;
}

/** stripBarStep — SAF (v0.10.2477): çubuk adımı = istenen çubuk adımını
 *  karşılayan, çizgi adımının EN KÜÇÜK katı. Kat olması şart: her ince kova
 *  tam bir çubuğa düşer, toplama kayıpsız (sayımlar toplanabilir). */
export function stripBarStep(desiredBarSec: number, lineStepSec: number): number {
  if (!(lineStepSec > 0)) return Math.max(1, desiredBarSec);
  return Math.max(1, Math.ceil(Math.max(desiredBarSec, lineStepSec) / lineStepSec)) * lineStepSec;
}

/** v0.10.2477 — ince ızgara güvenlik tavanı (sunucu ≤240 çizgi noktası verir). */
const STRIP_GRID_MAX = 4000;

/** buildFineVolume — v0.10.2477: çizgi kendi (ince) adımında, çubuklar çubuk
 *  adımında; ikisi tek x ızgarasında (çizgi adımı). Çubuk serisi yalnız çubuk
 *  başı indekslerinde değer taşır, aradakiler `undefined` — uPlot sütun
 *  genişliğini dolu (undefined olmayan) komşulardan ölçer, çubuk çubuk
 *  genişliğinde çizilir. Çizgi: örnek yok / 0 → null (boşluk; sıfıra
 *  enterpolasyon yok, yumuşatma yok). */
function buildFineVolume(
  cPts: { time: number; value: number }[],
  ePts: { time: number; value: number }[],
  lPts: { time: number; value: number }[],
  lineStepSec: number,
  barStepSec: number,
  win?: { from: number; to: number; cut?: boolean } | null,
): { times: number[]; total: (number | null | undefined)[]; err: (number | null | undefined)[]; rt: (number | null)[] } | null {
  const lineNs = lineStepSec * 1e9;
  const barNs = barStepSec * 1e9;
  let lo = Infinity, hi = -Infinity;
  for (const p of cPts) { lo = Math.min(lo, p.time); hi = Math.max(hi, p.time); }
  for (const p of lPts) { if (p.value > 0) { lo = Math.min(lo, p.time); hi = Math.max(hi, p.time); } }
  if (win) lo = Math.min(lo, win.from * 1e9);
  const first = Math.floor(lo / barNs) * barNs;
  // Pencereli: son çubuk da tam boy (bitişi = eksenin sonu).
  const n = win
    ? Math.round((Math.max(Math.ceil(win.to * 1e9 / barNs), Math.floor(hi / barNs) + 1) * barNs - first) / lineNs)
    : Math.floor((hi - first) / lineNs) + 1;
  if (!(n > 0) || n > STRIP_GRID_MAX) return null;
  const times = Array.from({ length: n }, (_, i) => Math.round((first + i * lineNs) / 1e9));
  const total: (number | null | undefined)[] = new Array(n).fill(undefined);
  const err: (number | null | undefined)[] = new Array(n).fill(undefined);
  const rt: (number | null)[] = new Array(n).fill(null);
  if (win) for (let i = 0; i < n; i += Math.round(barNs / lineNs)) total[i] = 0;
  const barIdx = (t: number) => Math.round((Math.floor(t / barNs) * barNs - first) / lineNs);
  for (const p of cPts) { const i = barIdx(p.time); total[i] = (total[i] ?? 0) + p.value; }
  for (const p of ePts) { const i = barIdx(p.time); if (i >= 0 && i < n) err[i] = (err[i] ?? 0) + p.value; }
  if (win?.cut) for (let i = 0; i < n && !total[i]; i++) if (total[i] === 0) total[i] = null;
  for (let i = 0; i < n; i++) {
    if (total[i] === null) err[i] = null;
    else if (total[i] !== undefined) err[i] = Math.min(err[i] ?? 0, total[i] as number);
    else err[i] = undefined;
  }
  for (const p of lPts) {
    const i = Math.round((p.time - first) / lineNs);
    if (i >= 0 && i < n && p.value > 0) rt[i] = p.value;
  }
  return { times, total, err, rt };
}

// ── v0.10.323 (operatör, prod: db.statement ~ … filtresinde şerit boş) ──
// Şerit v0.10.268'den beri GİRİŞ span'ı (server/consumer) kapsamlı: istek ≈
// trace. Ama operatörün filtresi tablo tarafında TRACE düzeyinde uygulanır
// ("trace'in HERHANGİ bir span'i eşleşir"), şeritte ise aynı span'de AND'lenir.
// db.statement / messaging.* gibi alanlar giriş span'ında YAŞAMAZ → şerit
// "sıfır", tablo dolu. Çözüm dürüst ve ucuz: filtre giriş span'ında
// yaşamayan bir alanı hedefliyorsa (ya da serbest metin araması varsa) şerit
// EŞLEŞEN SPAN'LERİ sayar (kind kısıtı kalkar) ve bunu etikette söyler:
// birim "spans", medyan o span'lerin süresi (db.statement için = sorgunun
// kendi gecikmesi). Trace düzeyine çevirmek (aday id kümesi) prod ölçeğinde
// ikinci bir tam tarama olurdu; bilinçli yapılmadı.
export type StripScope = 'entry' | 'spans';

// v0.10.730 (operator-reported, prod: "operation name olarak bir sorgu
// seçince Traces'taki histogram hiç gelmiyor" — name = "INSERT
// paku01_prd.AHS_DOSYA", tablo dolu, şerit 0) — `name` / `span.name`
// ENTRY_KEYS'ten ÇIKARILDI.
//
// Neden yanlıştı: liste bu anahtarları HER span'de eşler, giriş span'ı ise
// yalnız server/consumer. Bir span ADI her kind'da yaşar — DB istemci
// span'inin adı "INSERT <tablo>", Kafka üreticisininki topic. Ad giriş
// span'ine AİT OLDUĞUNU garanti etmez; ettiğini varsaymak v0.10.323'ün
// db.statement olayının birebir ikizini üretti (kind kısıtı AND'lenince
// eşleşme sıfır, grafik boş, tablo dolu).
//
// Kabul edilen bedel: adı giriş span'ine ait olan durumda (GET /api/x)
// şerit artık o adı taşıyan TÜM span'leri sayar — çağıranın istemci
// span'i aynı adı taşıyorsa sayı bir miktar büyür. Servis seçiliyken
// (yaygın hâl) ikisi aynı serviste olmadığı için fark yok; boş grafik
// ise her hâlde toplam kayıptı. Kapsam etikette görünür ("spans") ve
// ipucu neyi saydığını yazar.
//
// v0.10.1006 (operator-reported, prod: `function_code = …` çipinde tablo dolu,
// şerit "No traces in view to bucket", 0 istek) — `channel_code` /
// `function_code` / `function_id` ENTRY_KEYS'ten ÇIKARILDI.
//
// Neden yanlıştı: bu iş kimliklerini giriş span'i TAŞIMIYOR. Prod'da fonksiyon
// kodunu yalnız log-yayın span'leri (MQ producer) taşıyor — operatörün
// trace'inde 12 span'in 4'ü; kök HTTP span'inde yok. Üçü aynı yayın mesajının
// alanları, aynı span'lerde yaşıyorlar. Giriş span'inde olduklarını VARSAYMAK
// kind kısıtını AND'leyip grafiği boşaltıyordu — db.statement (v0.10.323) ve
// name (v0.10.730) olaylarının üçüncü ikizi.
//
// Kabul edilen bedel aynı: şerit bu çiplerde eşleşen SPAN'leri sayar (bir
// trace birkaç yayın span'i taşıyorsa sayı trace sayısından büyük), birim
// "spans" ve ipucu neyi saydığını yazar. Boş grafik toplam kayıptı.
/** Giriş span'ında yaşayan anahtarlar / önekler — bunlar şeridi giriş kapsamında tutar. */
const ENTRY_KEYS = new Set(['service.name', 'kind', 'status_code', 'status', 'cluster', 'deployment.environment',
  'span.kind']);
const ENTRY_PREFIXES = ['http.', 'url.', 'server.', 'k8s.', 'resource.', 'host.', 'service.', 'deployment.', 'telemetry.', 'process.', 'os.', 'container.', 'cloud.'];

export function isEntrySpanKey(key: string): boolean {
  const k = key.trim().toLowerCase();
  if (ENTRY_KEYS.has(k)) return true;
  return ENTRY_PREFIXES.some(p => k.startsWith(p));
}

/** stripScope — filtreler + serbest metin → şerit kapsamı. SAF. */
export function stripScope(filters: { k: string }[], search: string): StripScope {
  if (search.trim()) return 'spans';
  return filters.every(f => isEntrySpanKey(f.k)) ? 'entry' : 'spans';
}

/**
 * stripRootOnly — v0.10.1008 (operator-reported, prod: `function_code` çipi +
 * Root → liste de şerit de boş). Şeridin Root bayrağı "kök span" yüklemini
 * çiple AYNI span'de AND'ler; çip giriş span'inde yaşamıyorsa (spans kapsamı)
 * eşleşme sıfırdır. O kapsamda şerit zaten eşleşen span'leri sayıyor — Root
 * bayrağı gönderilmez (liste kökü trace düzeyinde ayrıca doğrular). Giriş
 * kapsamında bayrak aynen gider (v0.10.484). SAF.
 */
export function stripRootOnly(scope: StripScope, rootOnly: boolean): boolean {
  return scope === 'entry' && rootOnly;
}

/**
 * volumeEmptyNote — v0.10.1011: şerit boşken yazılan cümle. SAF.
 *
 * Operator-reported (prod): `function_code` çipi + Errors → liste dolu (v0.10.1010,
 * hata trace düzeyinde), şerit "No traces in view to bucket". Şerit spans
 * kapsamında Errors'u çiple AYNI span'de arar ("süzgece uyan span hatalı mı");
 * fonksiyon kodunu taşıyan span'ler hata vermediği için sayım GERÇEKTEN sıfır.
 * Hata başka span'de — bunu grafiğe çevirmek trace düzeyinde bir kesişim serisi
 * ister (pahalı; bilinçli yapılmadı). Çıplak "No traces" ise listeyle çelişen
 * bir yalandı: boş durum artık nedenini ve ne yapılacağını söyler.
 *
 * v0.10.1082 (operator-reported, prod: "Error seçildiğinde histogram gelmiyor")
 * — Errors + span-düzeyi çip artık /api/traces/error-histogram'dan okunur ve
 * listeyle AYNI kümeyi sayar (Traces.tsx errorStripEligible); o yolda boş şerit
 * = boş liste, cümle YALAN olurdu. Cümle yalnız DOĞRU olduğu hâlde kalır:
 * metric-batch yolu (span düzeyi — ör. serbest metin araması + Errors), birim
 * "spans", Errors açık VE liste dolu. Liste boşken neden "başka span" olsun.
 */
// v0.10.2314 — Türkçe metinler katalogda (trc.vol.*); `lang` varsayılanı 'tr' (TR aynı).
export function volumeEmptyNote(unit: string, hasError: boolean, listNonEmpty: boolean, errorStrip: boolean, lang: Lang = 'tr'): string {
  if (!errorStrip && listNonEmpty && unit === 'spans' && hasError) {
    return t('trc.vol.errElsewhere', lang);
  }
  return t('trc.vol.empty', lang);
}

/**
 * stripReadState — SAF (2026-12-18, operator-reported, prod): one env +
 * Errors only → list full, strip "No traces in view to bucket." with
 * REQUESTS 0. The error-histogram call was failing on the server and the
 * page's catch set the series to null — which was drawn exactly like an
 * empty answer. null = no answer yet, `failed` = the request failed; only
 * an answered strip ('ok') may show zeros as data.
 */
export type StripReadState = 'loading' | 'failed' | 'ok';
export function stripReadState(vol: { failed?: boolean } | null | undefined): StripReadState {
  if (!vol) return 'loading';
  return vol.failed ? 'failed' : 'ok';
}

/** stripStateNote — SAF: the strip's text when it has no answer ('ok' → undefined). */
export function stripStateNote(st: StripReadState, lang: Lang = 'tr'): string | undefined {
  if (st === 'loading') return t('trc.vol.loading', lang);
  if (st === 'failed') return t('trc.vol.failed', lang);
  return undefined;
}

/** errorStripUnit — v0.10.1082: Errors şeridinin birimi sunucu kipinden. SAF. */
export function errorStripUnit(mode: 'span' | 'trace' | 'chip'): string {
  return mode === 'span' ? 'spans' : 'traces';
}

/** errorStripHint — v0.10.1082: Errors şeridinin neyi saydığı (başlık ipucu). SAF.
 *  v0.10.1101 — scopeOnly: çipsiz Errors (yalnız servis / ortam / küme). */
export function errorStripHint(mode: 'span' | 'trace' | 'chip', capped: boolean, scopeOnly = false, lang: Lang = 'tr'): string {
  // v0.10.1801 — ④: Errors kapalı, servis + ≥2 çip.
  const base = t(mode === 'chip' ? 'trc.vol.hint.chip'
    : scopeOnly ? 'trc.vol.hint.scope'
    : mode === 'trace' ? 'trc.vol.hint.trace'
    : 'trc.vol.hint.span', lang);
  return capped ? base + t('trc.vol.hint.capped', lang) : base;
}

/** Şerit başlığı sayıları (TOTAL · ERRORS · ERR RATE · <stat> AVG). */
export interface StripHeaderStats { total: number; err: number; errRate: number; rtAvg: number }

/**
 * stripHeaderStats — SAF (v0.10.1101; önce Traces.tsx'te satır içiydi): başlık
 * sayıları ŞERİDİN KENDİ cevabından — count / errors / rt aynı uçtan (Errors
 * şeridinde /api/traces/error-histogram, diğerlerinde metric-batch). Başlık ile
 * çubuklar ayrı kaynaktan okuyamaz; Errors şeridinde ikisi de listenin kümesi.
 */
export function stripHeaderStats(vol: {
  count: SpanMetricSeries[] | null; errors: SpanMetricSeries[] | null; rt: SpanMetricSeries[] | null;
} | null | undefined): StripHeaderStats {
  const cPts = vol?.count?.[0]?.points ?? [];
  const eMap = new Map((vol?.errors?.[0]?.points ?? []).map(p => [p.time, p.value]));
  let total = 0, err = 0;
  for (const p of cPts) { total += p.value; err += eMap.get(p.time) ?? 0; }
  const rtAvg = weightedStatAvg(vol?.count ?? null, vol?.rt ?? null);
  return { total, err, errRate: total > 0 ? (err / total) * 100 : 0, rtAvg };
}

/** volumeUnitFor — birim etiketi: spans kapsamında "spans", değilse eski kural. */
export function volumeUnitFor(serviceScoped: boolean, scope: StripScope): string {
  return scope === 'spans' ? 'spans' : volumeUnitLabel(serviceScoped);
}

/** volumeHint — başlık ipucu (title); kapsam neyi saydığını söyler. */
export function volumeHint(unit: string, lang: Lang = 'tr'): string {
  return t(unit === 'spans' ? 'trc.vol.unitSpans' : 'trc.vol.unitEntry', lang);
}

/**
 * weightedStatAvg — v0.10.660 (operatör: "P95 max yerine seçilen aralıktaki
 * ortalama"). Seçili istatistiğin (p50/p95/p99) kova serisinin İSTEK-AĞIRLIKLI
 * ortalaması: Σ(stat_i × istek_i) / Σ istek_i. Düz kova ortalaması değil:
 * 3 isteklik gece kovası ile 3M isteklik gündüz kovası eşit sayılmasın.
 * İstatistiği olmayan kova ya da 0 istek ağırlıksız; toplam ağırlık 0 → 0.
 */
export function weightedStatAvg(
  count: SpanMetricSeries[] | null | undefined,
  stat: SpanMetricSeries[] | null | undefined,
): number {
  const sMap = new Map((stat?.[0]?.points ?? []).map(p => [p.time, p.value]));
  let num = 0, den = 0;
  for (const c of count?.[0]?.points ?? []) {
    const v = sMap.get(c.time);
    if (v == null || !Number.isFinite(v) || !(c.value > 0)) continue;
    num += v * c.value;
    den += c.value;
  }
  return den > 0 ? num / den : 0;
}

// ── v0.10.738 (operatör: Problems'tan pivot sonrası pencereyi 6 sa / 24 sa
// yapınca "histogram tek bir bar çıkıyor") ──
// Sebep tasarım gereği: 35 dakikalık bir hata patlaması 24 saatlik pencerede
// 10-30 dk'lık kovalara düşer → 1-2 bar. Kova genişliği piksel bütçesinden
// (v0.9.715 "barlar çok küçülmüş"), inceltmek o kararı geri alırdı. Çözüm
// dürüst bir affordance: veri pencerenin küçük bir kısmına sıkışmışsa şerit
// "veriye sığdır" der ve tık pencereyi o aralığa (sürükle-seçim gibi, zoom
// yığınına) daraltır. SAF.
export interface DataExtent {
  fromSec: number;
  toSec: number;
  /** Sıfır olmayan kovaların pencereye oranı (0..1). */
  fraction: number;
}

export function dataExtent(
  count: SpanMetricSeries[] | null | undefined,
  windowFromSec: number,
  windowToSec: number,
  maxFraction = 0.25,
): DataExtent | null {
  const pts = (count?.[0]?.points ?? []).filter(p => p.value > 0);
  if (pts.length === 0 || windowToSec <= windowFromSec) return null;
  const all = count?.[0]?.points ?? [];
  const stepSec = all.length >= 2 ? Math.max(1, (all[1].time - all[0].time) / 1e9) : 60;
  const first = Math.min(...pts.map(p => p.time)) / 1e9;
  const last = Math.max(...pts.map(p => p.time)) / 1e9 + stepSec;
  const fraction = (last - first) / (windowToSec - windowFromSec);
  if (fraction >= maxFraction) return null;
  const pad = Math.max(stepSec, (last - first) * 0.1);
  return {
    fromSec: Math.max(windowFromSec, first - pad),
    toSec: Math.min(windowToSec, last + pad),
    fraction,
  };
}
