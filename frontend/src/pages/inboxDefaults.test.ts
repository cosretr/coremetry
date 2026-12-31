import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

// v0.9.659 — operatör: "Problems sayfasında P1 P2 exceptions default
// listelensin."
//
// Bu bir KARAR TERSİ: v0.9.487'de operatör "defaultta sadece P1'ler
// gözüksün" demişti. Kararın arkasındaki olay kayıtlı — tek servisten 12
// dakikada 11.260 olay üreten bir exception P2 görünüyordu ve varsayılan
// görünümde HİÇ çıkmıyordu (v0.9.627).

// v0.10.2170 (Problems S10) — süzgeç sabitleri inbox/inboxFilters.ts'te.
const src = ['./Inbox.tsx', './inbox/inboxFilters.ts']
  .map(f => readFileSync(resolve(__dirname, f), 'utf8')).join('\n');

// arr — `const NAME[: type] = ['a','b']` dizisini okur.
//
// Tip açıklaması TUZAK: `const KIND_DEFAULT: readonly InboxKind[] = [...]`
// içinde ilk `[` tipe ait. Ve bulunamayınca indexOf -1 döndürüp dosyanın
// İLK dizisini okutuyordu — sessizce makul görünen yanlış bir cevap,
// yani testin en tehlikeli hâli. Artık regex `= [` sonrasını alıyor ve
// eşleşme yoksa PATLIYOR.
function arr(name: string): string[] {
  const m = new RegExp(`const ${name}[^=]*=\\s*\\[([^\\]]*)\\]`).exec(src);
  if (!m) throw new Error(`${name} bulunamadı — sabit yeniden adlandırılmış olabilir`);
  return m[1].split(',').map(s => s.trim().replace(/['"]/g, '')).filter(Boolean);
}

describe('test yardımcısı', () => {
  it('eşleşme yoksa PATLIYOR, sessizce yanlış dizi okumuyor', () => {
    expect(() => arr('YOK_BOYLE_BIR_SABIT')).toThrow();
  });
});

// v0.10.1014 — operatör: "Problems sekmesinde bütün hepsi gelsin, hangisi
// gerçek problem hangisi değil zamanla öğretelim." Üç önceki kararın TERSİ
// (v0.9.487 yalnız P1 → v0.9.659 P1+P2; v0.9.328 yalnız exception; v0.9.443
// HTTP hataları kapalı): gürültü varsayılan süzgeçle gizlenmez, operatör
// işaretleyerek öğretir. Bu testler yeni varsayılanı çiviliyor — eskiye dönüş
// yine operatör kararı ister.
describe('Problems varsayılan görünümü', () => {
  // v0.10.1081 — operatör: "Problems sayfasında sadece P1'ler gözüksün ve
  // first seen'e göre sıralı olsun". v0.10.1014'ün öncelik yarısının tersi;
  // tür varsayılanı HER ŞEY kalır. İstek düzeyi Inbox.rowOpen.test.tsx'te.
  // v0.10.2196 — operatör 2026-11-15: P1, P2 ve P3 birlikte (1081'in tersi).
  it('öncelik varsayılanı: P1 + P2 + P3', () => {
    expect(arr('PRIO_DEFAULT')).toEqual(['P1', 'P2', 'P3']);
    expect(arr('PRIO_ALL')).toEqual(['P1', 'P2', 'P3']);
  });

  // v0.10.2122 (Problems sadeleştirme S2, operatör onaylı mockup) — ilk görülme
  // yerine öncelik; aynı öncelikte en eski önce (sunucu eşitlik kırıcısı).
  it('sıralama varsayılanı: öncelik (en eski önce sunucuda); kişisel kayıt okunmaz', () => {
    expect(src).toContain("const SORT_DEFAULT = { id: 'priority', dir: 'desc' as const };");
    expect(src).toContain('initialSort: SORT_DEFAULT,');
    expect(src).toContain('persistSort: false,');
  });

  // v0.10.2479 — operatör: "Çok fazla problem ürüyor, gerçek problemler
  // olsun isterim." v0.10.1014 "bütün hepsi gelsin, zamanla öğretelim"
  // kararının TERSİ (zincir: v0.10.1796 problem+anomaly+incident →
  // v0.10.2399 hepsi → v0.10.2431 exception kapalı). Varsayılan yalnız gerçek
  // problemler: Problem + incident. Anomali / HTTP hatası / exception çipleri
  // sayılarıyla kalır, tek tıkla açılır; ?kind= linkleri aynen.
  it('tür varsayılanı: yalnız Problem + olay (anomali, HTTP hatası, exception çipte)', () => {
    expect(arr('KIND_DEFAULT')).toEqual(['problem', 'exception', 'anomaly', 'incident']); // v0.10.2616 httperror kapalı
    expect(arr('KIND_ALL')).toEqual(['problem', 'exception', 'httperror', 'anomaly', 'incident']);
  });

  // v0.10.1827 — Incidents emekliyken (operatör kararı 2026-11-05) incident
  // türü sözlükten ve varsayılandan çıkar; sayfa kabuk bayrağına göre seçer.
  it('Incidents emekliyken tür varsayılanı: yalnız Problem; incident çipi yok', () => {
    expect(arr('KIND_DEFAULT_RETIRED')).toEqual(['problem', 'exception', 'anomaly']); // v0.10.2616
    expect(arr('KIND_ALL_RETIRED')).toEqual(['problem', 'exception', 'httperror', 'anomaly']);
    expect(src).toContain('const kindAll = incidentsOn ? KIND_ALL : KIND_ALL_RETIRED;');
    expect(src).toContain('incidentsOn ? KIND_DEFAULT : KIND_DEFAULT_RETIRED;');
    // Yeni Problem motoru devredeyken (sunucu ikizi inbox_engine_on.go) yalnız Problem.
    expect(arr('KIND_DEFAULT_ENGINE')).toEqual(['problem']);
    expect(src).toContain('const kindDefault = user?.features?.problemEngine === true ? KIND_DEFAULT_ENGINE');
    expect(src).toContain('options={kindAll.map(k => ({');
  });

  // Ekrandaki açıklama sabit "P1" yazıyordu; varsayılan değişince YALAN
  // söylerdi. Artık sabitten türüyor.
  it('ekrandaki açıklama sabitten türüyor, elle yazılmıyor', () => {
    expect(src).toContain("PRIO_DEFAULT.join(' + ')");
    expect(src).not.toContain('Default view: <b>P1</b>');
  });
});
