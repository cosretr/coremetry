// @vitest-environment jsdom
//
// v0.9.1359 — CI kırmızıydı, lokal yeşildi. Bu dosya `sessionStorage`/
// `localStorage` KULLANIYOR ve vitest.config.ts ortamı bilinçli `node`
// (2000+ saf test jsdom bedelini ödemesin; dosya başına opt-in). Node 25
// bu global'leri yerleşik taşıyor, CI'ın Node 22.si TAŞIMIYOR — yani test
// lokalde ÇALIŞMA ZAMANI SÜRÜMÜ sayesinde geçiyordu, kendi hakkıyla değil.
// jsdom onları sürümden bağımsız sağlar.
import { describe, it, expect } from 'vitest';
import { t } from './i18n';
import {
  SERVICE_COLS, DEFAULT_SERVICES_SORT,
  sanitizeServicesSort, decodeLegacyServicesSort, serviceColumns, serviceColLabel,
} from './servicesTable';

// v0.8.251 — /services moved its hand-rolled server-sort header onto the
// shared DataTable primitive's serverSort mode. These pin the two page-side
// contracts the migration must not drift on:
//  • decodeLegacyServicesSort — pre-v0.8.251 shared links used the backend's
//    own `?sort=&dir=` pair; the bridge must keep decoding them (old links
//    must not break) while new writes go to `s_services`.
//  • sanitizeServicesSort — the primitive persists sort ids in localStorage
//    + the URL, so a stale/unknown id must never leak into the backend's
//    ORDER BY.

describe('SERVICE_COLS — server-sort column contract', () => {
  // 2026-12-18 — p50 (operatör: Services'e P50) Avg ile P99 arasına girdi;
  // backend servicesSortExpr / servicesAggSortExpr 'p50' anahtarını tanır.
  it('keeps the exact pre-migration ?sort= keys (+ p99Delta v0.9.1111, lastSeen v0.9.1317, p50 2026-12-18)', () => {
    // 2026-12-18 (operatör onaylı mockup services-kolonlar.html) — problems
    // adın hemen ardında; lastDeploy + team sonda; lastSeen en sona (mockup
    // sırası; varsayılan gizli). Pin bu yüzden güncellendi.
    expect(SERVICE_COLS.map(c => c.id))
      .toEqual(['name', 'problems', 'spanCount', 'errorRate', 'avg', 'p50', 'p99', 'p99Delta', 'apdex', 'lastDeploy', 'team', 'lastSeen']);
  });
  it('keeps the pre-migration natural directions (NATURAL_DIR parity)', () => {
    // name alphabetical asc; apdex asc (worst services first); the
    // volume/latency columns default desc (biggest first); p99Delta
    // desc = the most-worsened service first (v0.9.1111). lastSeen has
    // no natural direction that matters — it is not click-sortable.
    const dirs = Object.fromEntries(SERVICE_COLS.map(c => [c.id, c.naturalDir ?? 'desc']));
    expect(dirs).toEqual({
      name: 'asc', spanCount: 'desc', errorRate: 'desc',
      avg: 'desc', p50: 'desc', p99: 'desc', p99Delta: 'desc', apdex: 'asc',
      lastSeen: 'desc', problems: 'desc', lastDeploy: 'desc', team: 'desc',
    });
  });

  // v0.9.1317 — this used to assert `every(c => !!c.sortValue)`. The fear it
  // encoded was never "all columns must be sortable" for its own sake; it was
  // that a column whose id the BACKEND cannot turn into an ORDER BY must not
  // look sortable, because servicesAggSortExpr's whitelist silently falls
  // through to `spans DESC` and the operator gets a table that claims one
  // ordering and serves another. So the assertion is narrowed rather than
  // dropped: the sortable set must be exactly the backend's key set, and
  // lastSeen — joined in Go AFTER pagination, absent from service_summary_5m
  // — must stay out of it.
  // v0.10.2631 (operator: every column must sort) — lastSeen joined the set:
  // its order is built server-side over the whole matching universe by
  // /api/services-metric-rank (services_last_seen_sort.go), not by CH.
  // 2026-12-18 — problems sıralanır (sunucu, services_problem_sort.go);
  // lastDeploy ve team sıralanmaz (onaylı mockup).
  const BACKEND_SORT_KEYS = ['name', 'problems', 'spanCount', 'errorRate', 'avg', 'p50', 'p99', 'p99Delta', 'apdex', 'lastSeen'];

  it('marks exactly the backend-sortable columns click-sortable (sortValue present)', () => {
    expect(SERVICE_COLS.filter(c => !!c.sortValue).map(c => c.id)).toEqual(BACKEND_SORT_KEYS);
  });
  // v0.10.2631'de "her sütun sıralanır"dı; 2026-12-18 onaylı mockup iki
  // sıralanmayan sütun ekledi (Son deploy, Takım). Kalan sözleşme: o ikisi
  // dışında her sütun sıralanır, ve ikisi sunucuya asla gitmez.
  it('makes every Services column sortable except lastDeploy and team (2026-12-18)', () => {
    expect(SERVICE_COLS.filter(c => !c.sortValue).map(c => c.id)).toEqual(['lastDeploy', 'team']);
    expect(sanitizeServicesSort({ id: 'lastSeen', dir: 'asc' })).toEqual({ sort: 'lastSeen', dir: 'asc' });
    expect(sanitizeServicesSort({ id: 'problems', dir: 'asc' })).toEqual({ sort: 'problems', dir: 'asc' });
    expect(sanitizeServicesSort({ id: 'lastDeploy', dir: 'desc' })).toEqual({ sort: 'spanCount', dir: 'desc' });
    expect(sanitizeServicesSort({ id: 'team', dir: 'desc' })).toEqual({ sort: 'spanCount', dir: 'desc' });
  });
});

describe('Services default view (2026-12-18 mockup)', () => {
  it('default visible order and default-hidden set', () => {
    const hidden = SERVICE_COLS.filter(c => c.defaultHidden).map(c => c.id);
    expect(hidden).toEqual([]); // operatör 2026-12-29: Team ve Last seen açık gelir
    expect(serviceColumns(true).filter(c => !c.defaultHidden).map(c => c.id))
      .toEqual(['name', 'problems', 'spanCount', 'errorRate', 'avg', 'p50', 'p99', 'p99Delta', 'apdex', 'lastDeploy', 'team', 'lastSeen']);
  });
  it('labels in both languages', () => {
    expect(serviceColLabel('problems', 'tr')).toBe('Problem');
    expect(serviceColLabel('problems', 'en')).toBe('Problems');
    expect(serviceColLabel('lastDeploy', 'tr')).toBe('Son deploy');
    expect(serviceColLabel('lastDeploy', 'en')).toBe('Last deploy');
    expect(serviceColLabel('team', 'tr')).toBe('Takım');
    expect(serviceColLabel('team', 'en')).toBe('Team');
    expect(serviceColumns(false, 'tr').find(c => c.id === 'team')?.label).toBe('Takım');
    expect(serviceColumns(false, 'tr')).toBe(serviceColumns(false, 'tr')); // kimlik sabit
  });
  // 2026-12-19 (audit S4, D1 a) — hata sütunu kaynağını yazar; iki ad katalogda.
  it('error column names its source (span share vs metric 5xx)', () => {
    expect(serviceColLabel('errorRate', 'tr')).toBe('Hatalı span %');
    expect(serviceColLabel('errorRate', 'en')).toBe('Error span %');
    expect(serviceColLabel('errorRate', 'tr', true)).toBe('Hata % (5xx)');
    expect(serviceColumns(false, 'en', true).find(c => c.id === 'errorRate')?.label).toBe('Error % (5xx)');
    expect(serviceColumns(false, 'en', false).find(c => c.id === 'errorRate')?.label).toBe('Error span %');
    expect(t('err.name.span', 'tr')).toBe('Hatalı span payı (4xx dahil)');
    expect(t('err.name.metric', 'tr')).toBe('Hata oranı (5xx, metrik)');
    expect(t('err.name.span', 'en')).toBe('Error span share (incl. 4xx)');
    expect(t('err.name.metric', 'en')).toBe('Error rate (5xx, metric)');
  });
});

describe('decodeLegacyServicesSort — old ?sort=&dir= link bridge', () => {
  it('decodes a full legacy pair', () => {
    expect(decodeLegacyServicesSort('?sort=p99&dir=asc')).toEqual({ id: 'p99', dir: 'asc' });
    expect(decodeLegacyServicesSort('?sort=name&dir=desc')).toEqual({ id: 'name', dir: 'desc' });
  });
  it('falls back to the column natural direction when dir is missing', () => {
    expect(decodeLegacyServicesSort('?sort=spanCount')).toEqual({ id: 'spanCount', dir: 'desc' });
    expect(decodeLegacyServicesSort('?sort=apdex')).toEqual({ id: 'apdex', dir: 'asc' });
    expect(decodeLegacyServicesSort('?sort=p50')).toEqual({ id: 'p50', dir: 'desc' });
  });
  it('falls back to the column natural direction when dir is malformed', () => {
    expect(decodeLegacyServicesSort('?sort=errorRate&dir=down')).toEqual({ id: 'errorRate', dir: 'desc' });
    expect(decodeLegacyServicesSort('?sort=name&dir=')).toEqual({ id: 'name', dir: 'asc' });
  });
  it('returns null when the legacy param is absent or names an unknown column', () => {
    expect(decodeLegacyServicesSort('')).toBeNull();
    expect(decodeLegacyServicesSort('?range=30m&cluster=prod')).toBeNull();
    expect(decodeLegacyServicesSort('?sort=bogusCol&dir=asc')).toBeNull();
  });
  it('decodes the lifecycle column now that it is sortable (v0.10.2631)', () => {
    expect(decodeLegacyServicesSort('?sort=lastSeen&dir=asc')).toEqual({ id: 'lastSeen', dir: 'asc' });
  });
  it('coexists with unrelated params on the same URL', () => {
    expect(decodeLegacyServicesSort('?cluster=prod&sort=avg&dir=asc&range=1h'))
      .toEqual({ id: 'avg', dir: 'asc' });
  });
});

describe('sanitizeServicesSort — dt.sort → backend ORDER BY pair', () => {
  it('passes a known column id through with its direction', () => {
    expect(sanitizeServicesSort({ id: 'p99', dir: 'asc' })).toEqual({ sort: 'p99', dir: 'asc' });
    expect(sanitizeServicesSort({ id: 'p50', dir: 'desc' })).toEqual({ sort: 'p50', dir: 'desc' });
  });
  it('falls back to the default PAIR for a stale/unknown id (dir is just as untrusted)', () => {
    // v0.8.259 — operator request: landing sort is span volume, not
    // error rate. The fallback pair follows the default.
    expect(sanitizeServicesSort({ id: 'oldSchemaCol', dir: 'asc' }))
      .toEqual({ sort: 'spanCount', dir: 'desc' });
  });
  it('falls back for a null id (no active sort persisted)', () => {
    expect(sanitizeServicesSort({ id: null, dir: 'asc' }))
      .toEqual({ sort: DEFAULT_SERVICES_SORT.id, dir: DEFAULT_SERVICES_SORT.dir });
  });
  it('passes lastSeen through now that the server can order it (v0.10.2631)', () => {
    // v0.9.1317 dropped it here because servicesAggSortExpr served
    // `spans DESC` under a "Last seen" header. The page now fetches that
    // sort from /api/services-metric-rank (FLEET_SORT_COLS), which orders
    // the whole matching universe by service_seen.
    expect(sanitizeServicesSort({ id: 'lastSeen', dir: 'desc' }))
      .toEqual({ sort: 'lastSeen', dir: 'desc' });
  });
});

// v0.9.1329 — /services başlıkları TEK DİL. v0.9.1317 buraya 'Son görülme'
// koydu ve sayfanın diğer yedi başlığı İngilizceydi; operatör kararı
// İngilizce oldu. Bu gate string eşitliği DEĞİL (kırılgan olurdu, her
// yeniden adlandırma testi kırardı) — Türkçeye ÖZGÜ harf arıyor.
//
// ⚠ İlk yazımı "non-ASCII" idi ve KENDİ TESTİM YAKALADI: 'P99 Δ' (Yunan
// deltası) düştü. Δ meşru bir matematik simgesi, Türkçe değil — yani
// "non-ASCII" ile "Türkçe" aynı şey değil ve fazla geniş bir yüklem
// doğru başlığı suçluyordu. Yüklem artık ç/ğ/ı/İ/ö/ş/ü ailesine bakıyor;
// Δ, µ, ° gibi simgeler serbest.
//
// Kapsam bilinçli olarak yalnız SERVICE_COLS: bu sayfanın başlıkları
// İngilizce, ürünün geri kalanı (Settings, AnomalyTab…) Türkçe ve orada
// aynı kural GEÇERSİZ. Gate'i genişletmek yanlış olur.
const TURKISH_LETTERS = /[çÇğĞıİöÖşŞüÜ]/;

describe('SERVICE_COLS başlık dili', () => {
  it('hiçbir başlıkta Türkçeye özgü harf yok', () => {
    const turkish = SERVICE_COLS
      .filter(c => TURKISH_LETTERS.test(c.label))
      .map(c => `${c.id}: ${c.label}`);
    expect(turkish).toEqual([]);
  });

  it('matematik simgeleri serbest — yüklem fazla geniş değil', () => {
    // Negatif kontrol: gate'in Δ'ya ısırmadığını AÇIKÇA çiviler, yoksa
    // biri onu "non-ASCII" diye geri genişletir ve P99 Δ yine düşer.
    expect(TURKISH_LETTERS.test('P99 Δ')).toBe(false);
    expect(TURKISH_LETTERS.test('Son görülme')).toBe(true);
  });
});
