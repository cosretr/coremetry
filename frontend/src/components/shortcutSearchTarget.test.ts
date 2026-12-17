// `/` kısayolunun hedefi — UX denetimi E5 / Ö31 (v0.9.951).
//
// ORİJİNAL BELİRTİ: /traces'te `/` basınca imleç servis picker'ına değil
// "Trace ID…" kutusuna düşüyordu. Operatör servis aramak isterken
// trace-id kutusunda buluyordu kendini — belgelenmiş davranışın
// regresyonu.
//
// KÖK NEDEN ÖZELLİKLE SİNSİ: mekanizma v0.5.454'te TAM BU VAKA için
// yazılmıştı ve GlobalShortcuts'ın yorumu bunu kelimesi kelimesine
// söylüyor ("the Service picker on /traces, not the trace-id lookup
// which is the first DOM input"). Ama `data-shortcut-search` işareti
// /traces'e HİÇ konmamıştı: kod doğru, kablo yok. Yorum bir sözleşme
// gibi okunuyordu, oysa yalnız bir NİYETTİ.

import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';
import { stripTsComments } from '../styles/zLayers.test';

const SRC = join(__dirname, '..');
const read = (rel: string) => readFileSync(join(SRC, rel), 'utf8');

describe('GlobalShortcuts — çözümleme sırası', () => {
  const gs = read('components/GlobalShortcuts.tsx');

  it('AÇIK işaret fallback’ten ÖNCE denenir', () => {
    const opted = gs.indexOf("querySelectorAll<HTMLElement>('[data-shortcut-search]')");
    const fallback = gs.indexOf('input[type="text"]');
    expect(opted).toBeGreaterThan(-1);
    expect(fallback).toBeGreaterThan(-1);
    expect(opted, 'işaret fallback’ten sonra aranırsa opt-in hiçbir işe yaramaz').toBeLessThan(fallback);
  });

  it('fallback checkbox/radio’ya DÜŞMEZ', () => {
    // `input:not([type])` + text/search — bir onay kutusu odaklanırsa
    // `/` görünürde hiçbir şey yapmamış gibi olurdu.
    expect(gs).toMatch(/input\[type="text"\], input\[type="search"\], input:not\(\[type\]\), textarea/);
  });
});

describe('/traces — işaret KONULDU (Ö31 kapandı)', () => {
  const traces = read('pages/Traces.tsx');
  // Filtre çubuğu FAZ 3 — süzgeç satırı pages/traces/TracesFilterRow'da; `/`
  // hedefi Servis YUVASININ tetiği (düğme). GlobalShortcuts düğme hedefini
  // odaklar ve açar → odak yuvanın arama kutusuna iner.
  const row = read('pages/traces/TracesFilterRow.tsx');

  it('Servis yuvası `/` hedefi olarak işaretli', () => {
    expect(row).toMatch(/<FilterSlot data-pc-lead data-shortcut-search data-tour="traces-service"/);
  });

  it('GlobalShortcuts düğme hedefini odaklar ve açar', () => {
    const gs = read('components/GlobalShortcuts.tsx');
    expect(gs).toMatch(/if \(!target && el\.matches\('button'\) && SELECT_VISIBLE\(el\)\) \{\s*el\.focus\(\);\s*el\.click\(\);/);
  });

  // v0.10.1423 — eski premise ("Trace ID kutusu DOM'da ÖNCE") kutuyla
  // birlikte kalktı. İşaret yine de durur: `/` hedefi DOM sırasına değil
  // açık işarete bağlı (SavedViewsBar ya da ileride eklenen bir kutu
  // picker'ın önüne düşerse fallback yine yanlış kutuyu seçerdi).
  it('Trace ID kutusu yok; sayfada TEK `/` hedefi servis picker', () => {
    expect(traces).not.toContain('Trace ID veya function_id…');
    expect(traces).not.toMatch(/className="trace-lookup"/);
    expect((traces.match(/shortcutSearch\b/g) ?? []).length).toBe(0);
    expect((stripTsComments(row).match(/data-shortcut-search\b/g) ?? []).length).toBe(1);
  });
});

// Liste şablonu FAZ 2 ekleri E2 — /services'te `/` Topbar'ın "All environments" kutusuna
// iniyordu: ListPage arama yuvası işaretsizdi, yedek yol DOM'daki ilk metin kutusunu (Topbar)
// seçiyordu. Davranış çivisi ListPage.shortcut.test.tsx'te (Topbar ortam kutusu + şablon
// birlikte mount); burada kablo.
describe('ListPage — arama yuvası `/` hedefi', () => {
  const lp = read('components/coremetry/ListPage.tsx');

  it('arama yuvası data-shortcut-search taşır (ListPage\'e geçen her sayfa kazanır)', () => {
    expect(stripTsComments(lp)).toMatch(/data-lp-slot="search"[^>]*data-shortcut-search=""/);
  });

  it('Topbar arama kutusunda `/` ipucu YOK — `/` o kutuya hiçbir sayfada gitmiyor', () => {
    const tb = stripTsComments(read('components/TopbarSearch.tsx'));
    expect(tb).not.toMatch(/tb-search-kbd"[^>]*>\/</);
    expect(tb, '⌘K ipucu kalır: kutu paleti açar').toMatch(/tb-search-kbd"[^>]*>⌘K</);
  });
});

// v0.9.1024 — KABLO BİR KATMAN AŞAĞI İNDİ. ServicePicker artık kendi
// <input>'unu çizmiyor; ev Combobox'ını basıyor ve bayrağı ona
// devrediyor. Kapı bu yüzden İKİ halkayı da ölçmek zorunda:
// picker → atom (bayrak geçiyor mu) ve atom → DOM (nitelik basılıyor
// mu). Yalnız eskisini (picker'ın içinde ham nitelik) arasaydı, kapı
// taşımadan sonra ölçmeyi bırakır ve "yeşil" kalırdı — kapsamın göçte
// erimesi, bu depoda tekrar eden bir sınıf.
describe('ServicePicker → Combobox — opt-in kablosu', () => {
  const sp = read('components/ServicePicker.tsx');
  const cb = read('components/Combobox.tsx');

  it('picker bayrağı atoma DEVREDİYOR', () => {
    expect(sp).toMatch(/shortcutSearch=\{shortcutSearch\}/);
  });

  it('atom bayrağı input’a data-shortcut-search olarak basar', () => {
    expect(cb).toMatch(/shortcutSearch \? \{ 'data-shortcut-search': '' \}/);
  });

  it('bayraksız alan işaret TAŞIMAZ — sayfa başına tek hedef', () => {
    // Koşulsuz basmak, bir sayfadaki HER picker'ı hedef yapardı ve
    // querySelectorAll ilkini seçerdi: yine DOM sırası kumarı.
    expect(cb).not.toMatch(/data-shortcut-search=""/);
    expect(cb).toMatch(/\.\.\.\(shortcutSearch \?/);
  });
});

// ─── v0.9.1003 · C3 — `/` sahipliği tek olmalı ────────────────────────
//
// ORİJİNAL BELİRTİ (etkileşim denetimi C3): yukarıdaki düzeltme
// gemideyken bile /traces'te `/` YANLIŞ kutuya iniyordu — bu kez
// "Min ms" SAYI kutusuna. Yukarıdaki üç describe hepsi YEŞİLDİ:
// işaret konmuştu, ServicePicker onu basıyordu, çözümleme sırası
// doğruydu. Kapı, kusuru yapısal olarak göremiyordu çünkü yalnız
// KAYNAK METNİ kontrol ediyordu, ÇAKIŞMAYI değil.
//
// KÖK NEDEN: `useDataTable`, `onOpen` + `searchRef` birlikte
// verildiğinde İKİNCİ bir `/` bindingi kaydediyor
// (DataTable.tsx:213). İki kaydın da `scope`u yok, dolayısıyla
// `navScope.pickOwner` "yığının tepesi = en son kaydolan" diyor:
// GlobalShortcuts AppShell'de sayfadan ÖNCE mount olduğu için sayfa
// mount'unda gelen DataTable kaydı DAİMA kazanıyor. Yani bir sayfa
// hem açık işaret hem `searchRef` taşıyorsa, açık işaret ÖLÜ demektir.
//
// Bu yüzden kural bir SAYFA içi çakışma kuralı: aynı dosyada hem
// `/` işareti (`data-shortcut-search` / `shortcutSearch`) hem de
// `useDataTable`a giden bir `searchRef` bulunamaz.
describe('C3 — bir dosyada `/` için TEK sahip', () => {
  // İki geçerli yazılış da sayılır: `searchRef: ref` (Traces'in eski
  // hâli) VE kısayol `searchRef,` (Endpoints/Inbox/Dashboards/
  // OperationsTable bugün böyle yazıyor). Yalnız ilkini arasaydım
  // kapı, ikinci yazılışa geçen her dosyayı sessizce ölçmeyi bırakırdı.
  // `<ListPage` da işaret sayılır: şablonun arama yuvası `data-shortcut-search` taşır (FAZ 2
  // ekleri E2), yani ListPage'i çizen sayfa `/`'un sahibidir — aynı dosyada searchRef yasak.
  const MARK = /data-shortcut-search|(?<![\w.])shortcutSearch(?![\w])|<ListPage\b/;
  const REF = /(?<![\w.])searchRef\s*[,:]/;

  function walk(dir: string, out: string[] = []): string[] {
    for (const e of readdirSync(dir, { withFileTypes: true })) {
      if (e.name === 'node_modules' || e.name === 'dist') continue;
      const p = join(dir, e.name);
      if (e.isDirectory()) walk(p, out);
      else if (/\.tsx?$/.test(e.name) && !/\.test\.tsx?$/.test(e.name)) out.push(p);
    }
    return out;
  }

  // Yorumları SOYARAK tara: bu dosyanın kendi düzyazısı, PageControls'un
  // açıklaması ve Traces'in "bu satır geri gelirse" uyarısı hepsi iki
  // dizeyi de anıyor. Soymadan yazılmış bir çakışma taraması, kuralı
  // AÇIKLAYAN her yorumu ihlal sanardı.
  const files = walk(SRC).map(p => ({ p, src: stripTsComments(readFileSync(p, 'utf8')) }));
  const marked = files.filter(f => MARK.test(f.src)).map(f => f.p);
  const refs = files.filter(f => REF.test(f.src)).map(f => f.p);

  it('tarama gerçekten bir şey buluyor', () => {
    // Sağlık assert'i: iki sinyalden biri sıfıra düşerse kapı kör
    // koşuyor demektir. Eşikler bugünkü sayıların (8 / 5) altında
    // tutuldu ki normal dalgalanma testi kırmızıya çevirmesin.
    expect(marked.length).toBeGreaterThanOrEqual(6);
    // Liste şablonu FAZ 4: Endpoints ve Inbox ListPage'e geçip searchRef'i bıraktı (bugün 3 dosya).
    expect(refs.length).toBeGreaterThanOrEqual(3);
  });

  it('hiçbir dosya hem açık işaret hem searchRef taşımıyor', () => {
    const both = files.filter(f => MARK.test(f.src) && REF.test(f.src)).map(f => f.p);
    expect(both, 'searchRef ikinci bir `/` kaydı doğurur ve açık işareti ölü bırakır').toEqual([]);
  });
});
