import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { resolve, join, relative, sep } from 'node:path';
import { stripTsComments } from './zLayers.test';

// i18nLeakRatchet + topbarTitleRatchet — v0.10.2486 (entity tutarlılık
// denetimi dilim 2, docs/frontend/entity-coherence-audit.md §1.3 + §5.3).
//
// (a) i18nLeak — katalog dışı sabit metin, denetimin M7 tanımıyla birebir:
//     yalnız `.tsx`; JSX metni `>\s*(…harf{2,}…)\s*<` + `(title|placeholder|
//     aria-label|label|ariaLabel|emptyMessage|header)="…harf…"`; `=>`, `&&`,
//     `||`, ` = ` içeren ya da `.`/`(` ile başlayan aday atılır. TR = Türkçe
//     harf ya da TR durak sözcüğü, değilse EN. Sezgisel: `ERROR`, `config.yaml`
//     gibi kod sabitleri de sayılır.
//     İstisna: `// i18n-exempt: <neden>` (JSX içinde `{/* i18n-exempt: <neden> */}`) yorumu kendi satırını ve bir sonraki
//     satırı muaf tutar (anahtar gerekçedir, satır numarası değil).
// (b) topbarTitle — M10 `<Topbar title=…>` içinde sabit metin: `title="…"`,
//     şablon dizgesinin `${}` dışındaki harfleri, `|| '…'` yedeği. Hedef 0.
//
// Kapsam: src/**/*.tsx; HARİÇ *.test.*, *.stories.*, components/shadcn/**
// (üretilen), testdata/, /design (pages/Design.tsx + pages/design/**).
// Yorumlar sayımdan önce ayıklanır (stripTsComments). Yönetim kümesi (ADMIN:
// pages/(Admin*|System|Settings|Users).tsx + pages/(admin*|settings|system)/**;
// karar A6: /users yönetim, /ai ürün) çevrilmez — sayılır, TOTAL'i yalnız
// rapor/aşağı yönlü, dosya tavanı yok, hedef dışı.
//
// Ürün dosyası başına tavan (CEIL) + TOTAL_TR / TOTAL_EN; listede olmayan
// ürün dosyasının tavanı 0. YALNIZ AŞAĞI: sayı düşünce tavan aynı commit'te
// ölçülene iner. Tabanlar dilim 2 SONUNDA ölçüldü.
// Yeniden ölçüm: I18N_RATCHET_PRINT=1 npx vitest run src/styles/i18nLeakRatchet.test.ts
const SRC = resolve(__dirname, '..');

const L = 'A-Za-zÇĞİÖŞÜçğıöşü';
const JSX_RE = new RegExp(`>\\s*([^<>{}\\n]*[${L}]{2,}[^<>{}\\n]*?)\\s*<`, 'g');
const ATTR_RE = new RegExp(`(?<![\\w-])(?:title|placeholder|aria-label|label|ariaLabel|emptyMessage|header)="([^"\\n]*[${L}][^"\\n]*)"`, 'g');
const TR_RE = /[çğıöşüÇĞİÖŞÜ]|\b(?:ve|bir|için|yok|değil|olarak|ile|bu|şu|gibi|kadar|sonra|önce|daha|var|yalnız|tüm|hiç)\b/;
const ADMIN_RE = /^pages\/(?:(?:Admin\w*|System|Settings|Users)\.tsx$|(?:admin\w*|settings|system)\/)/;
const EXCLUDE = /^(components\/shadcn\/|pages\/Design\.tsx$|pages\/design\/)|(^|\/)testdata\//;
const EXEMPT_RE = /(?:\/\/|\/\*)\s*i18n-exempt:\s*\S/;

export function isCandidate(s: string): boolean {
  const v = s.trim();
  if (!v) return false;
  if (/=>|&&|\|\|| = /.test(v)) return false;
  if (v.startsWith('.') || v.startsWith('(')) return false;
  return true;
}
export const langOf = (s: string): 'tr' | 'en' => (TR_RE.test(s) ? 'tr' : 'en');

/** M7 adayları (metin + 1 tabanlı satır) — yorumlar ayıklanmış kod üzerinde. */
export function leaksAt(src: string): Array<{ text: string; line: number }> {
  const code = stripTsComments(src);
  const exempt = new Set<number>();
  src.split('\n').forEach((ln, i) => { if (EXEMPT_RE.test(ln)) { exempt.add(i); exempt.add(i + 1); } });
  const lineAt = (idx: number) => code.slice(0, idx).split('\n').length - 1;
  const out: Array<{ text: string; line: number }> = [];
  for (const re of [JSX_RE, ATTR_RE]) {
    for (const m of code.matchAll(re)) {
      if (!isCandidate(m[1])) continue;
      const at = (m.index ?? 0) + m[0].indexOf(m[1]);
      const line = lineAt(at);
      if (exempt.has(line)) continue;
      out.push({ text: m[1].trim(), line: line + 1 });
    }
  }
  return out;
}
export const leaks = (src: string): string[] => leaksAt(src).map(x => x.text);

// M10 + "sabit": <Topbar title="…"> ya da title={…} içinde ${} dışı harf / '…' yedeği.
const TOPBAR_RE = /<Topbar\s+title=("[^"]*"|\{)/g;
export function hardTopbarTitles(code: string): number {
  let n = 0;
  for (const m of code.matchAll(TOPBAR_RE)) {
    if (m[1] !== '{') { n++; continue; }
    // { … } gövdesini dengeli parantezle al.
    let depth = 0; let i = (m.index ?? 0) + m[0].length - 1; let body = '';
    for (; i < code.length; i++) {
      const c = code[i];
      if (c === '{') depth++;
      else if (c === '}') { depth--; if (depth === 0) break; }
      body += c;
    }
    const literalText = (body.match(/`[^`]*`|'[^']*'|"[^"]*"/g) ?? [])
      .map(s => s.slice(1, -1).replace(/\$\{[^}]*\}/g, ''))
      .some(s => new RegExp(`[${L}]{2,}`).test(s) && !/^\w+(?:\.\w+)+$/.test(s));
    if (literalText) n++;
  }
  return n;
}

function walk(dir: string, out: string[] = []): string[] {
  for (const e of readdirSync(dir)) {
    const p = join(dir, e);
    if (statSync(p).isDirectory()) walk(p, out);
    else if (p.endsWith('.tsx') && !/\.(test|stories)\./.test(p)) out.push(p);
  }
  return out;
}

const tr = new Map<string, number>();
const en = new Map<string, number>();
const topbar = new Map<string, number>();
for (const p of walk(SRC)) {
  const rel = relative(SRC, p).split(sep).join('/');
  if (EXCLUDE.test(rel)) continue;
  const src = readFileSync(p, 'utf8');
  let a = 0; let b = 0;
  for (const s of leaks(src)) { if (langOf(s) === 'tr') a++; else b++; }
  if (a) tr.set(rel, a);
  if (b) en.set(rel, b);
  const tb = hardTopbarTitles(stripTsComments(src));
  if (tb) topbar.set(rel, tb);
}
const sum = (m: Map<string, number>, admin: boolean) =>
  [...m].reduce((acc, [f, n]) => acc + (ADMIN_RE.test(f) === admin ? n : 0), 0);
const total = (f: string) => (tr.get(f) ?? 0) + (en.get(f) ?? 0);
const productFiles = [...new Set([...tr.keys(), ...en.keys()])].filter(f => !ADMIN_RE.test(f));

const HINT = 'kullanıcıya görünen sabit metni katalog anahtarına taşı (lib/i18n.tr.ts + lib/i18n.en.ts, '
  + 't(key, lang) / useT()); kod sabiti ise satıra `// i18n-exempt: <neden>` ekle';
const HINT_TOPBAR = 'Topbar başlığı katalogdan gelir: title={t(\'nav.x\', lang)} — menü ile aynı anahtar';

if (process.env.I18N_RATCHET_PRINT) {
  const dump = productFiles.sort().map(f => `  '${f}': ${total(f)},`).join('\n');
  console.log(`I18N product TR=${sum(tr, false)} EN=${sum(en, false)} admin TR=${sum(tr, true)} EN=${sum(en, true)}\n${dump}`);
  console.log(`TOPBAR product=${sum(topbar, false)} admin=${sum(topbar, true)}\n${[...topbar].map(([f, n]) => `  ${f}: ${n}`).join('\n')}`);
}

describe('i18nLeakRatchet (denetim M7, yalnız aşağı)', () => {
  it('ürün dosyası başına sabit metin tavanı aşmaz', () => {
    const over = productFiles.filter(f => total(f) > (CEIL[f] ?? 0)).map(f => `${f}: ${total(f)} > ${CEIL[f] ?? 0}`);
    expect(over, `${HINT}\n${over.join('\n')}`).toEqual([]);
  });

  it('TOTAL: ürün TR / EN ayrı; yönetim kümesi hedef dışı (yalnız aşağı)', () => {
    expect(sum(tr, false), HINT).toBeLessThanOrEqual(TOTAL_TR);
    expect(sum(en, false), HINT).toBeLessThanOrEqual(TOTAL_EN);
    expect(sum(tr, true)).toBeLessThanOrEqual(TOTAL_ADMIN_TR);
    expect(sum(en, true)).toBeLessThanOrEqual(TOTAL_ADMIN_EN);
  });

  it('tavan listesi bayatlamaz: tavanlı her dosya ölçülenden büyük tavan taşımaz', () => {
    const stale = Object.entries(CEIL).filter(([f, c]) => total(f) < c).map(([f, c]) => `${f}: ölçülen ${total(f)} < tavan ${c}`);
    const totals = [
      sum(tr, false) < TOTAL_TR && `TOTAL_TR ${TOTAL_TR} → ${sum(tr, false)}`,
      sum(en, false) < TOTAL_EN && `TOTAL_EN ${TOTAL_EN} → ${sum(en, false)}`,
    ].filter(Boolean);
    expect([...stale, ...totals], 'sayı düştü — tavanı aynı commit\'te ölçülene indir').toEqual([]);
  });

  it('desen kaymadı: M7 adayları, dil sınıfı, kapsam', () => {
    expect(leaks('<p>Servis bulunamadı</p>')).toEqual(['Servis bulunamadı']);
    expect(leaks('<b>{x}</b><i>No data</i>')).toEqual(['No data']);
    expect(leaks('<Input placeholder="Search services" />')).toEqual(['Search services']);
    expect(leaks('<p>{a && b}</p>')).toEqual([]);
    expect(leaks('<p>OK</p> // i18n-exempt: protokol kodu')).toEqual([]);
    expect(langOf('Servis yok')).toBe('tr');
    expect(langOf('No data')).toBe('en');
    expect(ADMIN_RE.test('pages/Users.tsx')).toBe(true);
    expect(ADMIN_RE.test('pages/AIObservability.tsx')).toBe(false);
    expect(EXCLUDE.test('pages/Design.tsx')).toBe(true);
  });
});

describe('topbarTitleRatchet (denetim M10, hedef 0)', () => {
  it('ürün ekranında sabit Topbar başlığı yok', () => {
    const prod = [...topbar].filter(([f]) => !ADMIN_RE.test(f)).map(([f, n]) => `${f}: ${n}`);
    expect(prod, `${HINT_TOPBAR}\n${prod.join('\n')}`).toEqual([]);
  });

  it('yönetim kümesi hedef dışı, yalnız aşağı', () => {
    expect(sum(topbar, true)).toBeLessThanOrEqual(TOTAL_TOPBAR_ADMIN);
  });

  it('desen kaymadı', () => {
    expect(hardTopbarTitles('<Topbar title="Services" />')).toBe(1);
    expect(hardTopbarTitles('<Topbar title={`Service · ${svc}`} />')).toBe(1);
    expect(hardTopbarTitles("<Topbar title={draft.title || 'Runbook'} />")).toBe(1);
    expect(hardTopbarTitles("<Topbar title={t('nav.services', lang)} />")).toBe(0);
    expect(hardTopbarTitles('<Topbar title={`${t(\'page.service\', lang)} · ${svc}`} />')).toBe(0);
  });
});

// ── Tabanlar (v0.10.2486, dilim 2 sonu ölçümü) ────────────────────────────
// Aynı tanımla dilim 2 öncesi (v0.10.2485): ürün TR 954 + EN 2317 = 3271, yönetim
// TR 948 + EN 1562; Topbar sabit başlık ürün 53 + yönetim 9. (Denetimin 2103/1138
// TR/EN ayrımı dosya toplamlarıyla tutuyor ama dil sınıfı ters düşmüş — ör.
// PanelEditor 93'ün ~85'i İngilizce; bu test sınıfı yeniden ölçtü.)
const TOTAL_TR = 174; // 2027-01-02 CoSRE yazma kutusu ipucu kataloğa 175 → 174; 2026-12-30 kalan ürün metinleri kataloğa (uiT) 177 → 175; 2026-12-29 sayfalar, lib ve /ai metinleri kataloğa (dilim 2) 268 → 177; 2026-12-29 sayfalardaki sabit Türkçe metinler (dilim 1) kataloğa 509 → 268; 2026-12-29 Logs / Metrics / grafik yazıları kataloğa 688 → 509; 2026-12-29 trace şelalesi + ölçüler kataloğa 693 → 688; 2026-12-29 ısı haritası lejantı kataloğa 695 → 693; 2026-12-28 yarı İngilizce sayfalar kataloğa 725 → 695; Explore sade görünüm (sorgu satırı, seri tablosu, formül kataloğa) 734 → 725; Explore VE / VEYA düğmesi kataloğa 736 → 734; v0.10.2695 (pod JMX kartı kataloğa) 739 → 736; 2026-12-20 dış host tam sayfası (External çekmecesi kalktı, metinler kataloğa) 742 → 741; 2026-12-19 S16 (tek "Logları açıkla": LogsExplain / ServiceLogSummary / LogsAiAnswer / Desenleri anlat kalktı) 752 → 742; 2026-12-19 audit S9 (Logs araç çubuğu + Görünüm ▾ + servis başlığı TR / EN) 768 → 752; 2026-12-18 Databases tur 2 (liste + detay kataloğa) 778 → 768; filtre çubuğu FAZ 4 (Logs) FilterChipRow + FilterChipEditor silindi 783 → 778; 2026-12-16 /services toplam satırı ve Δ kolon ipucu kalktı 784 → 783; 2026-12-14 Infrastructure sekmesi TR / EN 817 → 784; v0.10.2564 HeadMenu + Inbox çipleri 819 → 817; v0.10.2486 dilim 2: 954 → 825; v0.10.2498 Healthcheck düğmesi 825 → 824; v0.10.2529 CoSRE Not/Düzelt 824 → 819
const TOTAL_EN = 485; // 2027-01-02 servis Pod'lar düzeni 486 → 485; 2027-01-02 sorgu ayrıntısı yüzdelik simgeleri muaf 487 → 486; 2027-01-01 node karosu 488 → 487; 2027-01-01 stat kutusu (setValue genel tipi kalktı) 489 → 488; 2027-01-01 okunamadı durumları (koşullu ifade eşleşmeleri muaf) 491 → 489; 2027-01-01 alarm formu (eski önizleme ve ekip alanı kalktı) 496 → 491; 2027-01-01 CoSRE düğmesi kataloğa 497 → 496; 2027-01-01 Problemler listesi düz cümle 500 → 497; 2026-12-31 Loglar yükleme özeti kataloğa 501 → 500; 2026-12-30 kalan ürün metinleri kataloğa (uiT) 1199 → 501; 2026-12-30 ⌘K boş iletisi kataloğa 1200 → 1199; 2026-12-30 ServiceRow hata hücresi ErrRate'e 1201 → 1200; 2026-12-29 sayfalar, lib ve /ai metinleri kataloğa (dilim 2) 1273 → 1201; 2026-12-29 sayfalardaki sabit Türkçe metinler (dilim 1) kataloğa 1282 → 1273; 2026-12-29 Logs / Metrics / grafik yazıları kataloğa 1348 → 1282; 2026-12-29 trace şelalesi + ölçüler kataloğa 1351 → 1348; 2026-12-29 ısı haritası lejantı kataloğa 1353 → 1351; 2026-12-28 yarı İngilizce sayfalar kataloğa (Endpoints, SQL ifadeleri, topoloji) 1541 → 1353; Explore sade görünüm 1554 → 1541; Explore VE / VEYA düğmesi kataloğa 1556 → 1554; metot ekranı (Hotspots metinleri kataloğa) 1561 → 1556; Explore 1. sürüm (panel başlığı ve seri etiketleri kataloğa) 1562 → 1561; v0.10.2721 (servis karosu farkları + Genel boş cümleleri kataloğa) 1568 → 1562; 2026-12-25 /hosts listesi (açıklama paragrafı cümleye, metinler kataloğa) 1572 → 1571; v0.10.2695 (endpoint RED şeridi + span grafikleri + pod JMX kartı kataloğa) 1595 → 1576; v0.10.2690 (cluster namespace kutusu kataloğa) 1599 → 1595; v0.10.2671 (External dilim 4, liste + karolar kataloğa) 1603 → 1599; 2026-12-20 dış host tam sayfası (External çekmecesi kalktı, metinler kataloğa) 1612 → 1605; 2026-12-19 S16 (tek "Logları açıkla") 1615 → 1612; 2026-12-19 audit S9 (Logs araç çubuğu + Görünüm ▾ + servis başlığı TR / EN) 1638 → 1615; 2026-12-19 Messaging tur 2 (liste, topic sayfası, çekmece, Kafka tabloları TR / EN) 1679 → 1638; 2026-12-19 tasarım turu (Endpoints / Databases: grafik kartı alt satırları, yol kaynağı cümlesi kataloğa) 1685 → 1679; 2026-12-18 Databases tur 2 + detay grafikleri + Receiver paneli 1734 → 1685; 2026-12-18 Endpoints tur 2 (detay hata başlığı + Compare ipucu kataloğa) 1736 → 1734; 2026-12-18 Messaging tur 1 (Kafka şeridi topic karosu kataloğa) 1737 → 1736; 2026-12-18 Databases tur 1 (detay ifade kartı alt başlığı kataloğa) 1738 → 1737; 2026-12-18 /services liste kaynağı (env ipucu kataloğa, TR + EN) 1739 → 1738; liste şablonu K27 Problemler satır menüsü (ProblemVerdictRow düğmeleri menüye, satır hücresi yalnız durum) 1740 → 1739; FilterQueryBox silindi 1745 → 1740; dar ekran "Filtreler" düğmesi kataloğa 1746 → 1745; filtre çubuğu FAZ 4 (Logs) FilterChipRow + FilterChipEditor silindi 1750 → 1746; Log Search v2 S2 satır "Çevre loglar" düğmesi kataloğa 1752 → 1750; liste şablonu FAZ 3 (DataTable tip takma adı, 'Record' yanlış pozitifi) 1753 → 1752; services-ui FAZ 3 (sayfa bölündü; tip imzasındaki 'Promise' yanlış pozitifi .ts dosyasına geçti) 1754 → 1753; 2026-12-16 /services toplam satırı, alt şerit metni katalogda 1759 → 1754; 2026-12-16 /hosts çekmecesi kalktı (host entity sayfası) 1765 → 1759; 2026-12-14 Infrastructure sekmesi TR / EN 1777 → 1765; 2026-12-14 Infrastructure tanı cümlesi kataloğa 1778 → 1777; v0.10.2610 metrik sorgu satırı başlıkları 1781 → 1778; v0.10.2609 Explore Configure view 1784 → 1781; v0.10.2564 HeadMenu + Inbox çipleri + deploy sürümü 1787 → 1784; v0.10.2550 CosreChatV2 bağlam satırı şeride 1788 → 1787; v0.10.2544 TraceKiosk yükleme hatası 1789 → 1788; v0.10.2486 dilim 2: 2317 → 1796; v0.10.2490 RuntimeIcons 1796 → 1795; v0.10.2529 CoSRE Not/Düzelt 1795 → 1790, PodRuntimeSection 1790 → 1789
const TOTAL_ADMIN_TR = 923; // + 2 = Ayarlar › Problem motoru "Sorunları kendisi bulsun" kutusu ve ipucu (yönetim ekranı çevrilmez); 2026-12-30 İngilizce arayüzde Türkçe kalan ayar sekmeleri kataloğa 1101 → 921; + 3 = Ayarlar › Branding yeni temalar kutuları (yönetim ekranı çevrilmez); + 6 = Ayarlar › Anomali iki P1 kuralının sayımı ve geçiş anahtarı (yönetim ekranı çevrilmez); + 7 = ClickHouse sayfası Sağlık kontrolü ve sayı kutuları (yönetim ekranı çevrilmez); + 34 = Settings › Agents › Sunucu ekle ve Kurulum (yönetim ekranı çevrilmez); + 7 = Settings › Agents › Sunucu logları kartı (yönetim ekranı çevrilmez); + 2 = v0.10.2703 Settings › API Tokens MCP adresi ve bağlantı komutu başlıkları (yönetim ekranı çevrilmez); + 1 = Konfigler revizyonunda "Yayına girmedi" (yönetim ekranı çevrilmez); + 37 = OpAMP dilim 2a Settings › Agents › Konfigler (katman formu, revizyonlar, onay; yönetim ekranı çevrilmez); + 7 = Ayarlar › Pipeline trace saklama kartı (yönetim ekranı çevrilmez); + 1 = araç dizisi örnekleri dilim 1 Ayarlar › CoSRE › Değerlendirme havuz listesi (yönetim ekranı çevrilmez); + 28 = OpAMP dilim 1d Settings › Agents sekmesi (liste, çekmece, token'lar; yönetim ekranı çevrilmez); + 1 = v0.10.2582 Ayarlar › CoSRE "Ayrıntı devri" anahtarı; + 4 = v0.10.2579 Ayarlar › Bildirim politikası "Varsayılan SLO" bölümü (yönetim ekranı çevrilmez); + 1 = v0.10.2540 Ayarlar › Bildirim politikası "Soru kanalı linki" alanı (yönetim ekranı çevrilmez); + 2 = v0.10.2498 Ayarlar › Branding "yeni görünüm" kutusu (yönetim ekranı çevrilmez); önceki: hedef dışı (yönetim), yalnız aşağı; 948 + 8 = aynı sürümdeki gölge kuralı ayar ekranı (Settings › ML, yönetim ekranı çevrilmez); + 3 = v0.10.2493 Settings › AI SRE errorDetailRead / shadowVerdict anahtarları; + 1 = v0.10.2494 Settings › CoSRE salt-okur dış araç listesi
const TOTAL_ADMIN_EN = 1492; // 2026-12-30 İngilizce arayüzde Türkçe kalan ayar sekmeleri kataloğa 1661 → 1492; + 2 = Ayarlar › Anomali iki P1 kuralının sayımı ve geçiş anahtarı (yönetim ekranı çevrilmez); + 27 = Settings › Agents › Sunucu ekle ve Kurulum (Türkçe harf taşımayan parçalar; yönetim ekranı çevrilmez); + 6 = Settings › Agents › Sunucu logları kartı ve Data retention satırı (Türkçe harf taşımayan parçalar; yönetim ekranı çevrilmez); + 25 = OpAMP dilim 2a Konfigler (Türkçe harf taşımayan kısa etiketler); + 6 = 2026-12-20 Settings › Elastic "Severity fields / numeric scale / error marker fields" (yönetim ekranı çevrilmez); + 1 = QA 2026-12-19 Settings › CoSRE profil formu "Presence penalty" alanı (yönetim ekranı çevrilmez); + 1 = 2026-12-19 Settings › CoSRE profil formu "Max concurrent calls" alanı (yönetim ekranı çevrilmez); + 6 = FAZ 1 sorgu güvenilirliği Admin › ClickHouse "Span metric top-N" paneli (yönetim ekranı çevrilmez); + 12 = OpAMP dilim 1d Settings › Agents sekmesi (OpAMP / Collector / token terimleri; yönetim ekranı çevrilmez); + 3 = v0.10.2579 Ayarlar › Bildirim politikası "Varsayılan SLO" bölümü (yönetim ekranı çevrilmez); + 1 = v0.10.2540 Ayarlar › Bildirim politikası "Soru kanalı linki" alanı yer tutucusu (yönetim ekranı çevrilmez); + 1 = v0.10.2539 Ayarlar › Kod entegrasyonu kayıtlı PAT göster / kopyala (yönetim ekranı çevrilmez); önceki: hedef dışı (yönetim), yalnız aşağı; 1562 + 6 = aynı sürümdeki gölge kuralı ayar ekranı; + 2 = v0.10.2494 Settings › CoSRE salt-okur dış araç listesi (yer tutucu ad)
const TOTAL_TOPBAR_ADMIN = 9; // hedef dışı (Settings 2, System 1, Users 2, settings/UserDetail 4)

const CEIL: Record<string, number> = {
  'components/AuthProvider.tsx': 2,
  'components/Combobox.tsx': 1,
  'components/ContextBar/ContextBar.tsx': 4,
  'components/CopilotChat.tsx': 39,
  'components/CopilotChatGate.tsx': 2,
  'components/CorrelationContextDrawer.tsx': 2,
  'components/DBQueriesPanel.tsx': 2,
  'components/DeployHistoryPanel.tsx': 5,
  'components/FilterBuilder.tsx': 1,
  'components/FlameDiff.tsx': 1,
  'components/LogContextModal.tsx': 1,
  'components/LogPatternsPanel.tsx': 1,
  'components/LogTable.tsx': 3,
  'components/RCAVerdictPanel.tsx': 25,
  'components/RootCausePanel.tsx': 6,
  'components/RootCauseRibbon.tsx': 4,
  'components/ServiceAttentionStrip.tsx': 1,
  'components/ServiceCatalogPill.tsx': 11,
  'components/ServiceMapNodeDrawer.tsx': 1,
  'components/ShortcutsHelp.tsx': 2,
  'components/SpanDetail.tsx': 9,
  'components/SpanK8sSection.tsx': 2,
  'components/Sparkline.tsx': 1,
  'components/TimeRangePicker.tsx': 2,
  'components/TraceWaterfall.tsx': 2,
  'components/Wordmark.tsx': 2,
  'components/ai/ChartsSignalsCard.tsx': 7,
  'components/ai/ChatComposer.tsx': 14,
  'components/ai/ChatContextBar.tsx': 2,
  'components/ai/ChatTopologyCard.tsx': 3,
  'components/ai/ChatTraceList.tsx': 10,
  'components/ai/CodeSourceFooter.tsx': 1,
  'components/ai/CosreCapabilities.tsx': 1,
  'components/ai/CosreMemoryConfirm.tsx': 13,
  'components/ai/CosreMemoryPanel.tsx': 1,
  'components/ai/CosreRuleConfirm.tsx': 4,
  'components/ai/CosreRulesPanel.tsx': 15,
  'components/ai/CosreSidebar.tsx': 13,
  'components/ai/EvidenceCard.tsx': 1,
  'components/ai/EvidenceChips.tsx': 5,
  'components/ai/EvidenceRelevance.tsx': 3,
  'components/ai/ExplainBody.tsx': 1,
  'components/ai/FollowupChips.tsx': 3,
  'components/ai/InsightCard.tsx': 25,
  'components/ai/LogSpikeCard.tsx': 7,
  'components/ai/MetricPanelCard.tsx': 6,
  'components/ai/ModelPicker.tsx': 1,
  'components/ai/NameCompletionPopup.tsx': 2,
  'components/ai/OperationCard.tsx': 8,
  'components/ai/RowExplainCell.tsx': 1,
  'components/ai/ServiceReportCard.tsx': 25,
  'components/ai/TraceExplainNudge.tsx': 6,
  'components/ai/TraceNarrativeBody.tsx': 1,
  'components/ai/useChatHistory.tsx': 4,
  'components/chart/CorePanel.tsx': 1,
  'components/charts/TimeChart.tsx': 1,
  'components/coremetry/Confirm/ConfirmGate.tsx': 1,
  'components/coremetry/ai/FailedTurnsPanel.tsx': 2,
  'components/coremetry/anomalies/MLReplaySheet.tsx': 6,
  'components/coremetry/anomalies/MLSignalEvidence.tsx': 2,
  'components/coremetry/anomalies/UnifiedAnomalies.tsx': 1,
  'components/coremetry/entity/EntityLink.tsx': 2,
  'components/coremetry/logs/FieldSidebar.tsx': 1,
  'components/coremetry/logs/LogQueryInput.tsx': 4,
  'components/coremetry/logs/StackBlock.tsx': 2,
  'components/coremetry/logs/TraceLogsView.tsx': 1,
  'components/coremetry/metrics/FormulaRow.tsx': 2,
  'components/coremetry/metrics/MetricsQLEditor.tsx': 1,
  'components/coremetry/metrics/QueryRow.tsx': 2,
  'components/cosre/conversation/CosreChatV2.tsx': 2,
  'components/cosre/conversation/CosreSheet.tsx': 1,
  'components/cosre/conversation/CosreWelcomeV2.tsx': 1,
  'components/cosre/conversation/MessageList.tsx': 1,
  'components/cosre/conversation/SheetResizeHandle.tsx': 2,
  'components/cosre/conversation/SuggestionChips.tsx': 1,
  'components/dashboard/PanelRenderer.tsx': 5,
  'components/dashboard/VariableEditor.tsx': 4,
  'components/dashboard/VariablesBar.tsx': 2,
  'components/perf/PerfMeter.tsx': 4,
  'components/traces/OracleOperationChip.tsx': 2,
  'components/ui/ConfirmDialog.tsx': 3,
  'components/ui/DataTable/DataTable.tsx': 4,
  'components/ui/DataTable/DataTableCell.tsx': 1,
  'components/ui/EnterHint.tsx': 1,
  'components/ui/RouteSkeleton.tsx': 1,
  'components/viz/TimeSeriesPanel.tsx': 3,
  'features/anomalies/AnomaliesPage.tsx': 1,
  'features/anomalies/AnomalyEventDetail.tsx': 2,
  'features/anomalies/AnomalyStreamsPage.tsx': 1,
  'features/anomalies/AnomalyWindowTable.tsx': 1,
  'features/anomalies/ExceptionPodsPanel.tsx': 7,
  'features/anomalies/ExceptionSampleRow.tsx': 1,
  'features/anomalies/ExternalEvidencePanel.tsx': 3,
  'features/anomalies/HypothesisRuling.tsx': 1,
  'features/anomalies/OracleGroupPanel.tsx': 1,
  'features/anomalies/ProblemInvestigationCards.tsx': 1,
  'features/anomalies/ProblemInvestigationRecommendations.tsx': 3,
  'features/anomalies/RootCauseLabelCard.tsx': 1,
  'features/anomalies/anomalyDetailParts.tsx': 1,
  'features/anomalies/streams.tsx': 3,
  'features/dependencies/panels/MySQLPanel.tsx': 21,
  'features/dependencies/panels/OraclePanel.tsx': 15,
  'features/dependencies/panels/PostgresPanel.tsx': 14,
  'features/dependencies/panels/RedisPanel.tsx': 19,
  'features/dependencies/panels/shared.tsx': 5,
  'main.tsx': 1,
  'pages/Clusters.tsx': 5,
  'pages/CoSRE.tsx': 1,
  'pages/CoSREShared.tsx': 7,
  'pages/Dashboard.tsx': 2,
  'pages/EndpointDetail.tsx': 3,
  'pages/Endpoints.tsx': 7,
  'pages/Events.tsx': 3,
  'pages/Inbox.tsx': 1,
  'pages/Logs.tsx': 3,
  'pages/Monitors.tsx': 7,
  'pages/Pod.tsx': 2,
  'pages/Profiling.tsx': 7,
  'pages/PublicStatus.tsx': 1,
  'pages/PublicTrace.tsx': 2,
  'pages/Rollouts.tsx': 9,
  'pages/RunbookExecution.tsx': 1,
  'pages/Service.tsx': 3,
  'pages/Shift.tsx': 1,
  'pages/Slos.tsx': 2,
  'pages/StatementDetail.tsx': 1,
  'pages/TraceCompare.tsx': 5,
  'pages/TraceKiosk.tsx': 3,
  'pages/Watchers.tsx': 3,
  'pages/ai/CosreQualityPanel.tsx': 1,
  'pages/ai/ExchangesPanel.tsx': 1,
  'pages/ai/SREReplayPanel.tsx': 1,
  'pages/databases/detailSections.tsx': 3,
  'pages/endpoints/MetricModeSections.tsx': 3,
  'pages/endpoints/detailSections.tsx': 2,
  'pages/explore/GroupTable.tsx': 1,
  'pages/explore/QueryPanel.tsx': 3,
  'pages/explore/QueryRow.tsx': 2,
  'pages/explore/TracesResult.tsx': 1,
  'pages/inbox/ProblemSignals.tsx': 2,
  'pages/login/LoginPage.tsx': 1,
  'pages/logs/LogsFilterRow.tsx': 2,
  'pages/logs/LogsQueryBar.tsx': 2,
  'pages/metrics/CodePanel.tsx': 3,
  'pages/metrics/DiscoverTab.tsx': 2,
  'pages/metrics/ResultPanel.tsx': 4,
  'pages/pod/PodContextTables.tsx': 5,
  'pages/pod/PodIdentityLine.tsx': 2,
  'pages/pod/PodMetaRow.tsx': 1,
  'pages/pod/PodServicesTable.tsx': 1,
  'pages/pod/PodTracesTable.tsx': 6,
  'pages/search/ResultRow.tsx': 2,
  'pages/search/SearchDetailDrawer.tsx': 4,
  'pages/service/DownstreamTargetsTable.tsx': 2,
  'pages/service/KafkaTopicPicker.tsx': 3,
  'pages/service/MetricThroughputNote.tsx': 3,
  'pages/service/OperationsTable.tsx': 3,
  'pages/service/PodJmxInline.tsx': 2,
  'pages/service/RuntimeCharts.tsx': 6,
  'pages/service/ServiceHttpMetricsTab.tsx': 2,
  'pages/service/ServiceInfraTab.tsx': 2,
  'pages/service/ServiceKafkaClientsPanel.tsx': 1,
  'pages/service/ServiceMessagingTab.tsx': 5,
  'pages/service/ServicePodsTable.tsx': 2,
  'pages/service/ServiceRuntimeSection.tsx': 1,
  'pages/service/httpMetricsViz.tsx': 1,
  'pages/sre/SreReport.tsx': 1,
  'pages/trace/KioskSpanPanel.tsx': 2,
  'pages/trace/TraceMetricsPanel.tsx': 1,
  'pages/trace/TracePodPanel.tsx': 1,
  'pages/trace/TracePodTable.tsx': 2,
  'pages/traces/ColumnFilter.tsx': 1,
};
