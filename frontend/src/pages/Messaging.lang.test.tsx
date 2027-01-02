// @vitest-environment jsdom
//
// v0.10.2306 — pin: arayüz dili İngilizceyken Messaging listesi (Kafka şeridi,
// Topics / Consumers görünümü, tavan şeridi, hata), topic sayfası (bağlantısız
// adres, Overview / Consumers / Traces sekmeleri, uçtan uca gecikme,
// operasyon ve span adı tabloları) ve servis Messaging sekmesi (panel
// başlıkları lib/kafkaMetrics'ten) bilinen Türkçe metin ÇİZMEZ (metin + title /
// aria-label / placeholder); Türkçe arayüzde metin aynen.
import '@/test/pageJsdom'; // statik sayfa import'undan ÖNCE (matchMedia modül kapsamında)
import { describe, it, expect, afterEach, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act, type ReactNode } from 'react';
import { BrowserRouter } from 'react-router';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';
import MessagingPage from './Messaging';
import MessagingTopicPage from './MessagingTopic';
import { ServiceMessagingTab } from './service/ServiceMessagingTab';
import { kafkaPanels, kafkaSectionTitle, KAFKA_SECTIONS } from '@/lib/kafkaMetrics';
import { kafkaTopicPanels } from '@/lib/kafkaTopicMetrics';
import { t } from '@/lib/i18n';
import { CALLER_ROWS_CAP, servicePodCount } from './messaging/servicePodCount';
import { opLabelTR, opMissingTitle, OP_MISSING_LABEL, OP_MISSING_TITLE } from '@/features/dependencies/msgOperations';

const m = vi.hoisted(() => ({ lang: 'en' as 'en' | 'tr', kafka: true, overviewFail: false, detailCalls: 0, role: 'viewer', vmError: '', vmCalls: 0 }));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => m.lang }));
// Tembel grafik yerine başlığı: panel adları da dil taramasına girsin (2027-01-02, başlık grafiğin içinde).
vi.mock('@/components/MultiLineChart', () => ({ MultiLineChart: ({ title }: { title?: string }) => <div>{title}</div> }));
vi.mock('@/lib/api', () => {
  const series = [{ groupKey: ['topic="topic-1"', 'service_name="svc-a"', 'client_id="c1"', 'host_name="pod-1"', 'partition="0"'], points: [{ time: 1, value: 12000 }, { time: 61, value: 12000 }] }];
  const caller = (role: string) => ({ service: 'svc-a', pod: 'pod-1', role, spanCount: 10, errorCount: 1, errorRate: 10, avgDurationMs: 4, p50DurationMs: 3, p95DurationMs: 5, p99DurationMs: 6 });
  const stub: Record<string, (...a: unknown[]) => Promise<unknown>> = {
    httpMetricsPromql: () => { m.vmCalls++; return m.vmError ? Promise.reject(new Error(m.vmError)) : Promise.resolve(m.kafka ? series : []); },
    messaging: () => (m.overviewFail ? Promise.reject(new Error('CH 500')) : Promise.resolve({
      rows: [{ system: 'kafka', cluster: 'cluster-1', destination: 'topic-1', spanCount: 100, errorCount: 2, errorRate: 2, avgDurationMs: 3, p99DurationMs: 9, callers: [] }],
      rowsCapped: true, rowLimit: 200,
    })),
    messagingDetail: () => { m.detailCalls++; return Promise.resolve({
      system: 'kafka', cluster: 'cluster-1', destination: 'topic-1', spanCount: 100, errorCount: 2, errorRate: 2, avgDurationMs: 3, p99DurationMs: 9,
      callers: [caller('producer'), caller('consumer'), caller('internal')], topOps: [{ statement: '', count: 3, avgDurationMs: 2 }, { statement: 'topic-1 publish', count: 5, avgDurationMs: 1, operation: 'publish' }],
      operations: [{ operation: '', spanCount: 3, errorCount: 1, errorRate: 33, avgDurationMs: 1, p50DurationMs: 1, p95DurationMs: 2, p99DurationMs: 3 }],
      e2e: { count: 4, p50Ms: 5, p95Ms: 9, p99Ms: 12, series: [{ timeS: 1, count: 2, avgMs: 4 }], slowestLagMs: 12, slowestConsumerTraceId: 'abc', slowestProducerTraceId: 'def' },
    }); },
    messagingClients: () => Promise.resolve({ available: true, blocks: [], note: '' }),
    savedViews: () => Promise.resolve([]),
    getPreference: (k: unknown) => Promise.resolve({ key: k, model: null }),
  };
  return {
    api: new Proxy({}, { get: (_t, k: string) => stub[k] ?? (() => Promise.resolve(null)) }),
    isCanceled: () => false,
  };
});
vi.mock('@/components/AuthProvider', () => ({
  useAuth: () => ({ user: { username: 'op', role: 'viewer' }, loading: false }),
  useAuthRole: () => m.role,
}));

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;

let root: Root | null = null;
let host: HTMLDivElement | null = null;
const settle = () => act(async () => { await new Promise(r => setTimeout(r, 30)); });
async function mount(url: string, node: ReactNode) {
  window.history.replaceState(null, '', url);
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(<QueryClientProvider client={qc}><BrowserRouter><ConfirmProvider>{node}</ConfirmProvider></BrowserRouter></QueryClientProvider>);
  });
  await settle(); await settle();
}
function close() {
  act(() => { root?.unmount(); });
  host?.remove(); root = null; host = null;
  document.body.innerHTML = '';
}
function snap(): string {
  const c = document.body.cloneNode(true) as HTMLElement;
  c.querySelectorAll('[lang="tr"]').forEach(n => n.remove());
  const attrs = [...c.querySelectorAll('[title],[aria-label],[placeholder]')]
    .flatMap(e => ['title', 'aria-label', 'placeholder'].map(a => e.getAttribute(a) ?? ''));
  return [c.textContent ?? '', ...attrs].join('\n');
}

const TOPIC = '/messaging/topic?system=kafka&cluster=cluster-1&destination=topic-1&range=1h';
const DRAWER = encodeURIComponent('kafka|cluster-1|topic-1');
async function all(): Promise<{ text: string; html: string }> {
  const out: string[] = []; const html: string[] = [];
  const take = () => { out.push(snap()); html.push(document.body.innerHTML); close(); };
  m.kafka = true; m.overviewFail = false;
  await mount('/messaging', <MessagingPage />); take();
  await mount('/messaging?view=consumers', <MessagingPage />); take();
  await mount(`/messaging?destination=${DRAWER}`, <MessagingPage />); take(); // 2026-12-19 (M8) — satır çekmecesi
  m.overviewFail = true;
  await mount('/messaging', <MessagingPage />); take();
  m.overviewFail = false;
  await mount('/messaging/topic', <MessagingTopicPage />); take();
  await mount(TOPIC, <MessagingTopicPage />); take();
  await mount(`${TOPIC}&tab=consumers`, <MessagingTopicPage />); take();
  await mount(`${TOPIC}&tab=producers`, <MessagingTopicPage />); take();
  await mount(`${TOPIC}&tab=traces`, <MessagingTopicPage />); take();
  await mount('/service', <ServiceMessagingTab service="svc-a" range={{ preset: '1h' }} />); await openSections(); take();
  m.kafka = false;
  await mount(TOPIC, <MessagingTopicPage />); take();
  await mount('/service', <ServiceMessagingTab service="svc-a" range={{ preset: '1h' }} />); await openSections(); take();
  m.kafka = true;
  return { text: out.join('\n'), html: html.join('\n') };
}

// 2027-01-02 — Ayrıntı, Diğer ve kaynak notu kapalı gelir; metinleri de taransın.
async function openSections() {
  await act(async () => { document.querySelectorAll<HTMLButtonElement>('button.btn-disclose[aria-expanded="false"]').forEach(b => b.click()); });
}

afterEach(() => { close(); m.lang = 'en'; });

const TR_CHARS = /[çğıöşüÇĞİÖŞÜ]/;
const TR_WORDS = /\b(satır|yok|metrik|pencere|sekme|servis|Kaynak|istemci|Hepsi|alarmı|aşıldı|korele|adları|Operasyon)\b/;
// Paylaşılan bileşenlerin kendi etiketleri bu dilimin kapsamı dışında (raporlandı).
// v0.10.2311 — DependenciesTable ipuçları ve 'Pod detayı' artık İngilizce (muafiyet kalktı).
const SHARED = ['Tablo seçenekleri', "Türkçe'ye geç", 'Servis'];

describe('Messaging / topic / servis Messaging sekmesi — İngilizce arayüz (v0.10.2306)', () => {
  it('Türkçe metin yok', async () => {
    const r = await all();
    const bad = r.text.split('\n').filter(l => !SHARED.includes(l) && (TR_CHARS.test(l) || TR_WORDS.test(l)));
    expect(bad).toEqual([]);
    for (const en of ['Click a row → publishers', 'To inspect consumers from the entry-point view', '⚠ Only the 200 busiest destinations',
      'Lag ≥ 1,000', 'behind', 'Last poll', 'VictoriaMetrics · end of window', 'The list could not be read.',
      'No topic in this link', 'The address does not carry ', 'Back to the Messaging list →', ' › topic detail', 'Trace side (span)',
      'Consumers · span · 1 service, 1 pod', 'Producers · span · 1 service, 1 pod', ' · other clients ', 'The series has a single bucket', '4 correlated pairs', 'slowest ',
      'Operations · 1 rows', 'No operation name', 'Span names · 2 rows', '(empty)', 'Lag 12K, limit 10,000',
      'Source: VictoriaMetrics, Kafka client metrics labelled ', 'No Kafka client metric', 'No Kafka client metric for this service',
      'Overview', 'Health', 'Highest consumer lag', 'Producer buffer usage %', 'Charts are per client (client_id)',
    ]) expect(r.text, en).toContain(en);
  });

  it('saf yardımcılar: lang verilmezse Türkçe aynen; EN her panel katalogda', () => {
    expect(opLabelTR('')).toBe('Operasyon adı yok');
    expect(opLabelTR(' ', 'en')).toBe('No operation name');
    expect([OP_MISSING_LABEL, OP_MISSING_TITLE, opMissingTitle()]).toEqual(['Operasyon adı yok', 'Servis operasyon adını göndermiyor: SDK messaging.operation.type/.name/.operation yaymıyor', 'Servis operasyon adını göndermiyor: SDK messaging.operation.type/.name/.operation yaymıyor']);
    expect(KAFKA_SECTIONS.map(s => kafkaSectionTitle(s.id))).toEqual(['Genel bakış', 'Sağlık', 'Ayrıntı', 'Diğer pano panelleri']);
    const tr = kafkaPanels({ service: 'svc-a' });
    const en = kafkaPanels({ service: 'svc-a' }, 'en');
    expect(tr.find(p => p.id === 'lag')!.title).toBe('Consumer lag (en kötü partition)');
    expect(en.map(p => p.id)).toEqual(tr.map(p => p.id));
    expect(en.flatMap(p => p.queries.map(q => q.expr))).toEqual(tr.flatMap(p => p.queries.map(q => q.expr)));
    for (const p of [...en, ...kafkaTopicPanels('topic-1', undefined, 'en')]) {
      for (const s of [p.title, p.hint, ...p.queries.map(q => q.legend)]) {
        expect(s, p.id).not.toMatch(/^k(afka|topic)\.|[çğıöşüÇĞİÖŞÜ]|\bhata\b/);
      }
    }
    expect(kafkaTopicPanels('topic-1').find(p => p.id === 'errors_by_client')!.queries[0].legend).toBe('hata - {{service_name}} / {{client_id}}');
  });
});

describe('Messaging / topic / servis Messaging sekmesi — Türkçe arayüzde metin aynen (v0.10.2306)', () => {
  it('bilinen Türkçe metin', async () => {
    m.lang = 'tr';
    const r = await all();
    for (const tr of ["Satıra tıkla → yayıncılar, tüketiciler ve uçtan uca gecikme; trace'ler için satırdaki destination bağlantısını kullan.",
      "Consumer'ları giriş-noktası görünümünde incelemek için", '⚠ Yalnız en yoğun 200 destination gösteriliyor', 'Lag ≥ 1.000', 'geride',
      'Son poll', 'VictoriaMetrics · pencere sonu', 'Liste okunamadı.', 'Bu linkte topic yok', 'Adres ', 'Messaging listesine dön →',
      ' › topic detayı', 'Trace tarafı (span)', 'Tüketiciler · span · 1 servis, 1 pod', ' · diğer istemci ', '◌ Seri tek kovada', '4 korele çift',
      'Operasyonlar · 1 satır', 'Operasyon adı yok', 'Span adları · 2 satır', '(boş)', 'sınır 10.000',
      "etiketli Kafka istemci metrikleri. Bağlantı, broker gecikmesi ve rebalance topic'e değil istemciye aittir — servis satırından Servis › Metrik › Mesajlaşma görünümünde.",
      'Kafka istemci metriği yok', 'Bu servis için Kafka istemci metriği yok', 'Genel bakış', 'Sağlık', 'En yüksek consumer lag',
      'Producer buffer doluluğu %', 'Grafikler istemci (client_id) başınadır',
    ]) expect(r.text, tr).toContain(tr);
  });
});

// 2026-12-18 (Messaging tur 1): M10 — şerit karosu kaynağını adlandırır (sekme
// "Topics" span sayısı, karo metrik etiketi); M9 — topic sayfası süre ve yüzdeyi
// listeyle aynı lib/format biçimiyle yazar (ham "1.0ms" / "2.00 %" yok).
describe('Messaging tur 1 — şerit adı (M10) ve topic sayfası biçimi (M9)', () => {
  it('EN: karo "Kafka topics (metric)", ipucu pencereye bağlı olmadığını söyler', async () => {
    await mount('/messaging', <MessagingPage />);
    const tile = [...document.querySelectorAll('.msg-kafka-strip > div')][0];
    expect(tile?.textContent).toContain('Kafka topics (metric)');
    expect(tile?.getAttribute('title')).toContain('not bound to the selected window');
  });
  it('TR: karo "Kafka topic (metrik)"', async () => {
    m.lang = 'tr';
    await mount('/messaging', <MessagingPage />);
    const tile = [...document.querySelectorAll('.msg-kafka-strip > div')][0];
    expect(tile?.textContent).toContain('Kafka topic (metrik)');
    expect(tile?.getAttribute('title')).toContain('seçili pencereye');
  });
  it('topic sayfası: lib/format süre + yüzde, ham toFixed biçimi yok', async () => {
    await mount(`${TOPIC}&tab=traces`, <MessagingTopicPage />);
    const text = document.body.textContent ?? '';
    expect(text).toContain('errors 2%');
    expect(text).toContain('p95 9 ms');
    expect(text).not.toMatch(/\d\.0ms|\d\.00%|\d\.00 %/);
    close();
    m.lang = 'tr';
    await mount(`${TOPIC}&tab=traces`, <MessagingTopicPage />);
    expect(document.body.textContent ?? '').toContain('hata %2');
  });
});

// 2026-12-19 (Messaging tur 2, M8) — kalan sabit metin katalogda: liste (sekmeler,
// kıyas, şerit, hata), topic sayfası (kırıntı, Traces bağlantısı, span başlığı),
// satır çekmecesi (eylemler, karolar, uçtan uca, çağıran tabloları), Kafka tabloları.
// EN arayüzde Türkçe yok (yukarıdaki tarama çekmeceyi de kapsıyor); TR arayüzde Türkçe.
describe('Messaging tur 2 — M8 katalog (TR + EN)', () => {
  it('EN: yeni yüzey metinleri İngilizce', async () => {
    const r = await all();
    for (const en of ['Topics', 'Compare vs prior', 'Produce/s', 'Consume/s', 'Send errors/s',
      'Messaging › topic detail', 'Traces →', 'producers 1 service, 1 pod · consumers 1 service, 1 pod',
      'View traces →', 'Failed traces (2) →', 'Errors', 'Err rate', 'End-to-end latency · produce → consume',
      '4 correlated pairs', 'Publishers · 1 row', 'Consumers · 1 row', 'Other clients · 1', 'Top 2 operations', '→ traces',
      'Partitions', 'Producers', 'Lag',
    ]) expect(r.text, en).toContain(en);
    expect(r.text).not.toMatch(/Hatalı trace|Yayıncılar|Uçtan uca gecikme · üretim|Tüketiciler/);
  });
  it('TR: yeni yüzey metinleri Türkçe', async () => {
    m.lang = 'tr';
    const r = await all();
    // Kafka metrik karoları (Produce/s, Consume/s, Send errors/s) topic sayfasındaki karoyla aynı ortak anahtar (ktopic.p.*), iki dilde aynı.
    for (const tr of ["Topic'ler", 'Önceki pencereyle kıyasla', 'Produce/s', 'Tüketiciler',
      'Mesajlaşma › topic detayı', "Trace'ler →", 'üretici 1 servis, 1 pod · tüketici 1 servis, 1 pod',
      "Trace'leri gör →", "Hatalı trace'ler (2) →", 'Hata oranı', 'Uçtan uca gecikme · üretim → tüketim',
      'Yayıncılar · 1 satır', 'Tüketiciler · 1 satır', 'Diğer istemciler · 1', 'En yoğun 2 operasyon', "→ trace'ler",
      'Partition', 'Üreticiler',
    ]) expect(r.text, tr).toContain(tr);
    for (const en of ['View traces →', 'Failed traces', 'Publishers ·', 'Top 2 operations',
      'correlated pair']) expect(r.text, en).not.toContain(en);
    // Satırlar VARKEN yenileme hatası kutusu (bu sahte ağda çizilmiyor) ve çekmece hata satırı: katalogda iki dil.
    expect([t('msg.errTitle', 'tr'), t('msg.errTitle', 'en'), t('dd.failed', 'tr'), t('dd.failed', 'en')])
      .toEqual(['Mesajlaşma özeti yüklenemedi', "Couldn't load messaging overview", 'Detay sorgusu başarısız.', 'Detail query failed.']);
  });
  it('açıklama paragrafı yok, HelpTip var (iki dilde)', async () => {
    for (const lang of ['en', 'tr'] as const) {
      m.lang = lang;
      await mount('/messaging', <MessagingPage />);
      const tip = document.querySelector('[data-testid="msg-help"]');
      expect(tip, lang).toBeTruthy();
      expect(tip!.getAttribute('aria-label')).toContain(lang === 'en' ? 'derived from spans carrying messaging.system' : 'messaging.system taşıyan span');
      const text = document.body.textContent ?? '';
      expect(text).not.toContain('Every queue / topic');
      expect(text).not.toContain('Platform servislerinin');
      close();
    }
  });
});

// 2026-12-19 (Messaging tur 2, M3) — span detayı (/api/messaging/detail: ham
// TopOps + e2e taraması) yalnız onu gösteren sekmede istenir.
describe('Messaging tur 2 — M3 topic sayfası detay kapısı', () => {
  const tabBtn = (name: string) => [...document.querySelectorAll<HTMLElement>('[role="tab"]')]
    .find(el => el.textContent?.trim().startsWith(name));
  it('Overview açılışı detay istemez; başka sekme bir kez ister; geri dönüş yeniden istemez', async () => {
    m.detailCalls = 0;
    await mount(TOPIC, <MessagingTopicPage />);
    expect(m.detailCalls).toBe(0);
    expect(document.body.textContent).not.toContain('Trace side (span)');
    await act(async () => { tabBtn('Consumers')!.click(); }); await settle();
    expect(m.detailCalls).toBe(1);
    expect(document.body.textContent).toContain('Consumers · span · 1 service, 1 pod');
    await act(async () => { tabBtn('Traces')!.click(); }); await settle();
    await act(async () => { tabBtn('Overview')!.click(); }); await settle();
    await act(async () => { tabBtn('Producers')!.click(); }); await settle();
    expect(m.detailCalls).toBe(1);
  });
  it('span sekmesiyle açılan adres detayı hemen ister', async () => {
    m.detailCalls = 0;
    await mount(`${TOPIC}&tab=traces`, <MessagingTopicPage />);
    expect(m.detailCalls).toBe(1);
  });
});

// 2026-12-19 (Messaging tur 2, M7) — topic sayfasının iki Traces geçişi (başlık
// bağlantısı + span adı satırı) topic'in cluster'ını taşır; "(default)" taşımaz.
describe('Messaging tur 2 — M7 Traces geçişinde cluster', () => {
  const groupsOf = (a: HTMLAnchorElement) => {
    const g = new URL(a.href, 'http://x').searchParams.get('filterGroup');
    return (g ? JSON.parse(g).groups : []) as Array<{ filters: Array<{ k: string; v: string[] }> }>;
  };
  const clusterVals = (a: HTMLAnchorElement) => groupsOf(a).flatMap(g => g.filters)
    .filter(f => f.k === 'server.address').map(f => f.v[0]);
  it('başlık ve span adı bağlantısı cluster-1 ile daralır', async () => {
    await mount(`${TOPIC}&tab=traces`, <MessagingTopicPage />);
    const head = document.querySelector<HTMLAnchorElement>('a.mtp-id-act')!;
    const row = document.querySelector<HTMLAnchorElement>('a.mtp-row-link')!;
    for (const a of [head, row]) {
      expect(a.getAttribute('href')).toContain('/traces');
      expect(groupsOf(a)).toHaveLength(4);
      expect(clusterVals(a)).toContain('cluster-1');
    }
  });
  it('satır çekmecesinin View traces / Failed traces bağlantıları da cluster taşır', async () => {
    await mount(`/messaging?destination=${DRAWER}`, <MessagingPage />);
    const links = [...document.querySelectorAll<HTMLAnchorElement>('a.ud-pill')].filter(a => a.getAttribute('href')?.startsWith('/traces'));
    expect(links.length).toBe(2);
    for (const a of links) expect(clusterVals(a)).toContain('cluster-1');
  });
  it("'(default)' cluster'lı topic: cluster daraltması yok", async () => {
    await mount('/messaging/topic?system=kafka&cluster=%28default%29&destination=topic-1&range=1h&tab=traces', <MessagingTopicPage />);
    const head = document.querySelector<HTMLAnchorElement>('a.mtp-id-act')!;
    expect(groupsOf(head)).toHaveLength(1);
    expect(clusterVals(head)).toEqual([]);
  });
});

// 2027-01-02 — alt sayfa taraması (mesajlaşma maddeleri 2 ve 5).
describe('Kafka metriği yokken topic sayfası', () => {
  const text = () => document.body.textContent ?? '';
  afterEach(() => { m.kafka = true; m.vmError = ''; m.role = 'viewer'; m.lang = 'en'; });
  it('Kafka olmayan kuyrukta Kafka sorulmaz ve uyarı çıkmaz; sekmeler ve span tarafı durur', async () => {
    m.lang = 'tr'; m.kafka = false; m.vmCalls = 0;
    await mount('/messaging/topic?system=ibmmq&cluster=cluster-1&destination=queue-1&range=1h', <MessagingTopicPage />);
    expect(m.vmCalls).toBe(0);
    expect(text()).not.toMatch(/Kafka (istemci|metrik)/);
    expect(document.querySelectorAll('[role="tab"]').length).toBe(4);
    expect(text()).toContain('1 servis, 1 pod');
  });
  it('üç durum ayrı yazılır: metrik yok, okunamadı, ayarlı değil', async () => {
    m.lang = 'tr'; m.kafka = false;
    await mount(TOPIC, <MessagingTopicPage />);
    expect(text()).toContain('Kafka istemci metriği yok');
    expect([...document.querySelectorAll('[aria-label]')].some(e => e.getAttribute('aria-label')!.includes('kafka_producer_record_send_rate'))).toBe(true);
    close();
    m.vmError = 'HTTP 502: bad gateway';
    await mount(TOPIC, <MessagingTopicPage />);
    expect(text()).toContain('Kafka metrikleri okunamadı');
    expect(text()).not.toContain('Kafka istemci metriği yok');
    const before = m.vmCalls;
    await act(async () => { [...document.querySelectorAll('button')].find(b => b.textContent?.includes('Tekrar dene'))!.click(); }); await settle();
    expect(m.vmCalls).toBeGreaterThan(before);
    close();
    m.vmError = 'HTTP 400: {"error":"unsupported request: metricsrc=vm — VictoriaMetrics yapılandırılmamış"}';
    await mount(TOPIC, <MessagingTopicPage />);
    expect(text()).toContain('Metrik kaynağı ayarlı değil');
    expect(text()).not.toContain('metricsrc');
    expect(document.querySelector('a[href="/settings/metrics-backend"]')).toBeNull();
    close();
    m.role = 'admin';
    await mount(TOPIC, <MessagingTopicPage />);
    expect(document.querySelector('a[href="/settings/metrics-backend"]')!.textContent).toBe('Ayarı aç →');
  });
  it('Traces sekmesi: Span adları Operasyonlar tablosundan önce', async () => {
    await mount(`${TOPIC}&tab=traces`, <MessagingTopicPage />);
    expect(text().indexOf('Span names ·')).toBeGreaterThan(-1);
    expect(text().indexOf('Span names ·')).toBeLessThan(text().indexOf('Operations ·'));
  });
});

it('topic başlığındaki tavan sunucunun LIMIT değeriyle aynı', () => {
  const src = readFileSync(resolve(__dirname, '../../../internal/chstore/dependencies.go'), 'utf8');
  const q = src.slice(src.indexOf('GROUP BY service_name, pod, role'));
  expect(Number(/LIMIT (\d+)/.exec(q)![1])).toBe(CALLER_ROWS_CAP);
});
it('servicePodCount: servis ve pod ayrı sayılır, EN tekil', () => {
  const rows = [['a', 'a-1'], ['a', 'a-2'], ['b', 'b-1'], ['b', '']].map(([service, pod]) => ({ service, pod }));
  expect(servicePodCount(rows, 'tr')).toBe('2 servis, 3 pod');
  expect(servicePodCount(rows.slice(0, 1), 'en')).toBe('1 service, 1 pod');
  expect(servicePodCount([], 'tr')).toBe('0 servis');
  // Liste sunucu tavanına dayandıysa sayı kesin değil, alt sınırdır.
  expect(servicePodCount(rows, 'tr', true)).toBe('2+ servis, 3+ pod');
});
